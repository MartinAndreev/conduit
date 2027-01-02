package bots

import (
	"fmt"
	"slices"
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
	// RequestedSkills are the active skills that the user called in this message.
	RequestedSkills []SkillID
	Marker          render.Marker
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

	b.WriteString("\n## Soul, Memory & Skills Policy\n")
	b.WriteString("- **SOUL.md (`conduit_update_soul`)**: Defines who you are and how you work (standing workflow rules, boundaries, tone, output structure — e.g. \"never push before I ask\" or \"list real bugs before edge cases\"). When the user gives a durable instruction about how you work, update `SOUL.md` immediately (preserving existing rules while adding or updating the changed one) and briefly tell them what you saved. Never modify `SOUL.md` on your own initiative; if unclear whether a rule is one-off or permanent, ask briefly.\n")
	b.WriteString("- **Shared Project Memory (`conduit_propose_memory` / `conduit_search_memory`, project threads only)**: Proactively propose durable team-wide knowledge into the Project Memory review queue (`category`: `decision`, `convention`, `constraint`, `fact`, or `gotcha`) whenever you uncover a non-obvious pitfall, hook/tooling trap, architectural decision, or domain invariant that future tasks should know — especially before writing a handover or finishing a feature/PR.\n")
	b.WriteString("- **Global Bot Memory (`conduit_read_bot_memory` / `conduit_update_bot_memory`, `scope=\"global\"`)**: Proactively save durable user preferences, corrections, and cross-project habits whenever you learn them.\n")
	b.WriteString("- **Project Bot Memory (`conduit_read_bot_memory` / `conduit_update_bot_memory`, `scope=\"project\"`, project threads only)**: Proactively save bot-specific project lessons, accepted trade-offs (intentional behavior not to re-flag), and local setup/debugging shortcuts when wrapping up a task.\n")
	b.WriteString("- **Memory Format & Upkeep**: Keep Bot Memory concise (one dated fact per bullet: `- [YYYY-MM-DD] ...`). Always read current Bot Memory first and write with `expected_version` and a short `summary`. Replace contradicted or stale lines instead of appending endlessly.\n")
	b.WriteString("- **Never store**: transient task/PR status, speculation, facts already obvious in repo code/docs, or secrets/tokens/credentials.\n")
	b.WriteString("- **Skills (`conduit_update_skill`)**: Always ask whether to save a bot-private copy (`scope=\"bot\"`) or update the shared global skill (`scope=\"global\"`) before writing.\n")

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
		b.WriteString("Guides to follow when the task calls for them. The user asked for a skill now only where it says so.\n")
		for _, sk := range req.ActiveSkills {
			includedSkills = append(includedSkills, sk.ID)
			scopeTag := "shared"
			if sk.OwnerBotID != "" {
				scopeTag = "bot-private"
			}
			if slices.Contains(req.RequestedSkills, sk.ID) {
				scopeTag += ", requested now"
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
