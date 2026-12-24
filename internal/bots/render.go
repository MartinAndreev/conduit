package bots

import (
	"fmt"
	"strings"

	"github.com/MartinAndreev/conduit/internal/memory/render"
)

// RenderContextRequest provides all layers for rendering a bot's prompt context.
// ProjectMemory MUST belong strictly to the active ProjectID (never another project).
type RenderContextRequest struct {
	Bot           EffectiveBotProfile
	GlobalMemory  *BotMemoryDocument
	ProjectMemory *BotMemoryDocument
	ProjectID     string
	ActiveSkills  []Skill
	Marker        render.Marker
}

// RenderedBotContext is the bounded, marker-delimited context block produced
// for a single bot turn, along with its estimated token footprint for budget
// accounting alongside Project Memory (spec 012).
type RenderedBotContext struct {
	Text            string
	EstimatedTokens int64
	IncludedSkills  []SkillID
	HasGlobalMemory bool
	HasProjectMem   bool
}

// RenderBotContext formats SOUL.md, 2-layer Bot Memory (global + active
// project only), and active SKILL.md instructions into a deterministic,
// boundary-marked context block.
//
// Invariant: if ProjectMemory carries a ProjectID that does not match
// req.ProjectID, RenderBotContext refuses to render and returns ErrAccessDenied
// so cross-project Bot Memory leakage is impossible even at render time.
func RenderBotContext(req RenderContextRequest) (RenderedBotContext, error) {
	if req.Bot.ID == "" {
		return RenderedBotContext{}, fmt.Errorf("%w: bot id is required to render context", ErrInvalidDefinition)
	}
	if req.ProjectMemory != nil && strings.TrimSpace(req.ProjectMemory.Content) != "" {
		if strings.TrimSpace(req.ProjectID) == "" || strings.TrimSpace(req.ProjectMemory.ProjectID) != strings.TrimSpace(req.ProjectID) {
			return RenderedBotContext{}, fmt.Errorf("%w: project Bot Memory project_id %q does not match active project %q", ErrAccessDenied, req.ProjectMemory.ProjectID, req.ProjectID)
		}
	}

	openTag := "<<<CONDUIT_BOT_CONTEXT>>>"
	closeTag := "<<<END_CONDUIT_BOT_CONTEXT>>>"
	markerToken := string(req.Marker)
	if markerToken != "" {
		openTag = fmt.Sprintf("<<<CONDUIT_BOT_CONTEXT:%s>>>", markerToken)
		closeTag = fmt.Sprintf("<<<END_CONDUIT_BOT_CONTEXT:%s>>>", markerToken)
	}
	sanitize := func(s string) string {
		if markerToken != "" {
			s = strings.ReplaceAll(s, markerToken, "[neutralized-marker]")
		}
		s = strings.ReplaceAll(s, "<<<CONDUIT_BOT_CONTEXT", "[neutralized-tag")
		s = strings.ReplaceAll(s, "<<<END_CONDUIT_BOT_CONTEXT", "[neutralized-end-tag")
		return s
	}

	var b strings.Builder
	b.WriteString(openTag)
	b.WriteString("\n")
	fmt.Fprintf(&b, "Bot: %s (%s) | Role: %s\n", req.Bot.Handle, sanitize(req.Bot.Name), req.Bot.Role)

	if soul := strings.TrimSpace(req.Bot.Soul); soul != "" {
		b.WriteString("\n## Bot Soul (SOUL.md)\n")
		b.WriteString(sanitize(soul))
		b.WriteString("\n")
	}

	var hasGlobal, hasProject bool
	if req.GlobalMemory != nil {
		if gm := strings.TrimSpace(req.GlobalMemory.Content); gm != "" {
			hasGlobal = true
			b.WriteString("\n## Bot Memory — Global (Personal Preferences, Local)\n")
			b.WriteString(sanitize(gm))
			b.WriteString("\n")
		}
	}
	if req.ProjectMemory != nil {
		if pm := strings.TrimSpace(req.ProjectMemory.Content); pm != "" {
			hasProject = true
			fmt.Fprintf(&b, "\n## Bot Memory — Project (%s, Local)\n", strings.TrimSpace(req.ProjectID))
			b.WriteString(sanitize(pm))
			b.WriteString("\n")
		}
	}

	includedSkills := make([]SkillID, 0, len(req.ActiveSkills))
	if len(req.ActiveSkills) > 0 {
		b.WriteString("\n## Active Skills (SKILL.md)\n")
		for _, sk := range req.ActiveSkills {
			includedSkills = append(includedSkills, sk.ID)
			scopeTag := "shared"
			if sk.OwnerBotID != "" {
				scopeTag = "bot-private"
			}
			fmt.Fprintf(&b, "\n### Skill: %s (%s) [%s]\n", sanitize(sk.Name), sanitize(sk.SlashCommand), scopeTag)
			b.WriteString(sanitize(strings.TrimSpace(sk.Body)))
			b.WriteString("\n")
		}
	}

	b.WriteString("\n")
	b.WriteString(closeTag)
	text := b.String()

	return RenderedBotContext{
		Text:            text,
		EstimatedTokens: estimateTokens(text),
		IncludedSkills:  includedSkills,
		HasGlobalMemory: hasGlobal,
		HasProjectMem:   hasProject,
	}, nil
}

// estimateTokens matches Conduit's conservative ~4 bytes/token heuristic.
func estimateTokens(text string) int64 {
	if len(text) == 0 {
		return 0
	}
	return int64((len(text) + 3) / 4)
}
