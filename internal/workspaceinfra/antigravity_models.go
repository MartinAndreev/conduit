package workspaceinfra

import (
	"bufio"
	"bytes"
	"context"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/MartinAndreev/conduit/internal/app/workspace/queries"
	"github.com/MartinAndreev/conduit/internal/lockscope"
)

const (
	antigravityModelsTTL     = 10 * time.Minute
	antigravityModelsTimeout = 5 * time.Second
	geminiContextWindow      = 1_000_000
)

// antigravityEfforts are the efforts `agy models` appends to a model ID,
// weakest first.
var antigravityEfforts = []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}

// antigravityModels returns the models `agy models` lists. The command asks
// Google and takes about two seconds, so its answer is kept for a while, and
// the last good one is used when it fails.
func (h *HarnessInspector) antigravityModels(ctx context.Context, exe string) []queries.HarnessModelOption {
	now := h.now()
	var known []queries.HarnessModelOption
	fresh := false
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		known = h.cachedAgyModels
		fresh = len(known) > 0 && now.Sub(h.agyModelsAt) < antigravityModelsTTL
		return nil
	})
	if fresh {
		return known
	}
	list := h.AntigravityModels
	if list == nil {
		list = runAntigravityModels
	}
	runCtx, cancel := context.WithTimeout(ctx, antigravityModelsTimeout)
	defer cancel()
	out, err := list(runCtx, exe)
	if err != nil {
		return known
	}
	models := ParseAntigravityModels(out)
	if len(models) == 0 {
		return known
	}
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		h.cachedAgyModels, h.agyModelsAt = models, now
		return nil
	})
	return models
}

func runAntigravityModels(ctx context.Context, exe string) ([]byte, error) {
	return exec.CommandContext(ctx, exe, "models").Output()
}

// ParseAntigravityModels reads `agy models` (recorded on 1.6.7): one
// "<id>\t<name>" line per model and effort, such as
// "gemini-4-neon-xhigh\tGemini Neon (XHigh)". An ACP session takes the model
// and the effort separately, so the lines of one model become one option. A
// model listed without an effort offers no choice of it.
func ParseAntigravityModels(raw []byte) []queries.HarnessModelOption {
	var models []queries.HarnessModelOption
	lines := bufio.NewScanner(bytes.NewReader(raw))
	for lines.Scan() {
		id, label, ok := strings.Cut(lines.Text(), "\t")
		id, label = strings.TrimSpace(id), strings.TrimSpace(label)
		if !ok || id == "" || strings.Contains(id, " ") {
			continue
		}
		effort := ""
		if cut := strings.LastIndex(id, "-"); cut > 0 && slices.Contains(antigravityEfforts, id[cut+1:]) {
			id, effort = id[:cut], id[cut+1:]
			if open := strings.LastIndex(label, " ("); open > 0 {
				label = label[:open]
			}
		}
		index := slices.IndexFunc(models, func(m queries.HarnessModelOption) bool { return m.ID == id })
		if index < 0 {
			if label == "" {
				label = id
			}
			models = append(models, antigravityModel(id, label))
			index = len(models) - 1
		}
		if effort != "" && !slices.Contains(models[index].EffortLevels, effort) {
			models[index].EffortLevels = append(models[index].EffortLevels, effort)
		}
	}
	for i := range models {
		levels := models[i].EffortLevels
		slices.SortFunc(levels, func(a, b string) int {
			return slices.Index(antigravityEfforts, a) - slices.Index(antigravityEfforts, b)
		})
		if slices.Contains(levels, "high") {
			models[i].DefaultEffort = "high"
		}
	}
	return models
}

// fallbackAntigravityModels is used while `agy` cannot be asked.
func fallbackAntigravityModels() []queries.HarnessModelOption {
	models := []queries.HarnessModelOption{
		antigravityModel("gemini-4-neon", "Gemini Neon", "low", "medium", "high", "xhigh"),
		antigravityModel("gemini-4-carbon", "Gemini Carbon", "low", "medium", "high"),
		antigravityModel("gemini-helium", "Gemini Helium", "low", "medium", "high", "xhigh"),
		antigravityModel("gemini-4-hydrogen", "Gemini Hydrogen", "low", "medium", "high", "xhigh"),
	}
	for i := range models {
		models[i].DefaultEffort = "high"
	}
	return models
}

func antigravityModel(id, label string, efforts ...string) queries.HarnessModelOption {
	model := queries.HarnessModelOption{ID: id, Label: label, EffortLevels: append([]string{}, efforts...)}
	if strings.HasPrefix(id, "gemini-") {
		model.ContextWindowTokens = geminiContextWindow
	}
	return model
}
