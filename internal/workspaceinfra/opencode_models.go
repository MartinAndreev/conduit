package workspaceinfra

import (
	"bufio"
	"bytes"
	"context"
	"os/exec"
	"strings"
	"time"

	"github.com/MartinAndreev/conduit/internal/app/workspace/queries"
	"github.com/MartinAndreev/conduit/internal/lockscope"
)

const (
	openCodeModelsTTL     = 10 * time.Minute
	openCodeModelsTimeout = 10 * time.Second
	openCodeModelsLimit   = 500
)

// openCodeModels returns the models `opencode models` lists. The answer is
// kept for a while, and the last good one is used when the command fails.
// There is no made-up list to fall back to: the models depend on the accounts
// connected in OpenCode, so a guess would offer models that cannot run.
func (h *HarnessInspector) openCodeModels(ctx context.Context, exe string) []queries.HarnessModelOption {
	now := h.now()
	var known []queries.HarnessModelOption
	fresh := false
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		known = h.cachedOCModels
		fresh = len(known) > 0 && now.Sub(h.ocModelsAt) < openCodeModelsTTL
		return nil
	})
	if fresh {
		return known
	}
	list := h.OpenCodeModels
	if list == nil {
		list = runOpenCodeModels
	}
	runCtx, cancel := context.WithTimeout(ctx, openCodeModelsTimeout)
	defer cancel()
	// Plain `opencode models` of 2.x asks a shared background service and fails
	// after 20 s when that cannot start, for example because its port is taken.
	// With --standalone the command needs no service. Versions that do not know
	// the flag refuse it at once and are asked without it.
	for _, args := range [][]string{{"models", "--standalone"}, {"models"}} {
		out, err := list(runCtx, exe, args...)
		if err != nil {
			continue
		}
		if models := ParseOpenCodeModels(out); len(models) > 0 {
			_ = lockscope.WithMutexLock(&h.mu, func() error {
				h.cachedOCModels, h.ocModelsAt = models, now
				return nil
			})
			return models
		}
	}
	return known
}

func runOpenCodeModels(ctx context.Context, exe string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, exe, args...)
	// On Windows opencode is a script: its child can keep the output open after
	// the script itself is stopped.
	cmd.WaitDelay = time.Second
	return cmd.Output()
}

// ParseOpenCodeModels reads `opencode models`: one "<provider>/<model>" per
// line. Everything else, such as help or a notice, is skipped.
func ParseOpenCodeModels(raw []byte) []queries.HarnessModelOption {
	var models []queries.HarnessModelOption
	seen := make(map[string]bool)
	lines := bufio.NewScanner(bytes.NewReader(raw))
	for lines.Scan() && len(models) < openCodeModelsLimit {
		id := strings.TrimSpace(lines.Text())
		providerID, name, ok := strings.Cut(id, "/")
		if !ok || providerID == "" || name == "" || seen[id] ||
			strings.HasPrefix(id, "#") || strings.ContainsAny(id, " \t") {
			continue
		}
		seen[id] = true
		models = append(models, queries.HarnessModelOption{ID: id, Label: id, ProviderID: providerID})
	}
	return models
}
