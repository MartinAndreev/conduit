package approvals

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
)

// ToolHarnessPermission is the reserved card tool name for a permission request
// that comes from the harness itself (run a command, reach the network, touch a
// file outside the workspace) rather than from a Conduit MCP tool.
const ToolHarnessPermission = domainmcp.ToolName("conduit_harness_permission")

// HarnessPermissionSummary says in one line what a harness asks to do. A
// resource that does not fit is visibly cut, so nobody approves a hidden tail.
func HarnessPermissionSummary(scopeKind, resource string) string {
	verb := "Allow action"
	switch scopeKind {
	case "process":
		verb = "Run command"
	case "filesystem":
		verb = "Access files"
	case "network":
		verb = "Access network"
	case "mcp_tool":
		verb = "Use tool"
	}
	resource = strings.TrimSpace(resource)
	if resource == "" {
		return verb + " (the harness gave no details)"
	}
	const maxResourceBytes = MaxSummaryBytes - 256
	if cut := TruncateUTF8Bytes(resource, maxResourceBytes); len(cut) < len(resource) {
		resource = fmt.Sprintf("%s … [cut, %d more bytes]", cut, len(resource)-len(cut))
	}
	return verb + ": " + resource
}

// BuildOwnerCardSummary deterministically generates a human-facing approval
// card summary strictly from ToolName and owner-canonicalized CanonicalArgsJSON,
// never from untrusted AgentRationale.
func BuildOwnerCardSummary(tool domainmcp.ToolName, canonicalArgsJSON string) string {
	var fields map[string]any
	dec := json.NewDecoder(strings.NewReader(canonicalArgsJSON))
	dec.UseNumber()
	_ = dec.Decode(&fields)

	str := func(keys ...string) string {
		for _, k := range keys {
			raw, ok := fields[k]
			if !ok {
				continue
			}
			switch v := raw.(type) {
			case string:
				if s := SanitizeInlineDisplay(v); s != "" {
					return s
				}
			case json.Number:
				if s := strings.TrimSpace(v.String()); s != "" {
					return s
				}
			}
		}
		return ""
	}

	var summary string
	switch tool {
	case domainmcp.ToolPRComment:
		// Match pullrequests/service.go execution order: numeric `number` takes
		// precedence over string `pr_id`/`pr_url`.
		target := str("number", "pr_id", "pr_url")
		if target != "" {
			if !strings.HasPrefix(target, "#") && !strings.Contains(target, "/") {
				target = "#" + target
			}
			summary = fmt.Sprintf("Post PR comment on %s", target)
		} else {
			summary = "Post PR comment"
		}
	case domainmcp.ToolPMUpdate:
		provider := str("provider")
		issue := str("issue_id", "ticket_id")
		action := str("action")
		parts := []string{"Update PM issue"}
		if provider != "" {
			parts = append(parts, "("+provider+")")
		}
		if issue != "" {
			parts = append(parts, issue)
		}
		if action != "" {
			parts = append(parts, "["+action+"]")
		}
		summary = strings.Join(parts, " ")
	case domainmcp.ToolWorktreeDelete:
		wt := str("worktree_id", "branch", "path")
		if wt != "" {
			summary = fmt.Sprintf("Delete worktree %s", wt)
		} else {
			summary = "Delete worktree"
		}
	case domainmcp.ToolScheduleEdit:
		sched := str("schedule_id", "name")
		action := str("action")
		if sched != "" && action != "" {
			summary = fmt.Sprintf("Edit global schedule %s (%s)", sched, action)
		} else if sched != "" {
			summary = fmt.Sprintf("Edit global schedule %s", sched)
		} else {
			summary = "Edit global schedule"
		}
	case ToolHarnessPermission:
		summary = HarnessPermissionSummary(str("scope_kind"), str("resource"))
	default:
		summary = fmt.Sprintf("Execute %s", SanitizeInlineDisplay(string(tool)))
	}
	return TruncateUTF8Bytes(SanitizeInlineDisplay(summary), MaxSummaryBytes)
}

// SanitizeInlineDisplay collapses line breaks/tabs to single spaces and strips
// control, bidi override, and zero-width runes so untrusted bot-supplied fields
// cannot spoof extra lines or reorder approval text.
func SanitizeInlineDisplay(s string) string {
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	prevSpace := false
	for _, r := range s {
		if r == '\r' || r == '\n' || r == '\t' || r == ' ' {
			if !prevSpace {
				b.WriteByte(' ')
				prevSpace = true
			}
			continue
		}
		if unicode.IsControl(r) || isBidiOrZeroWidth(r) {
			continue
		}
		b.WriteRune(r)
		prevSpace = false
	}
	return strings.TrimSpace(b.String())
}

func isBidiOrZeroWidth(r rune) bool {
	switch {
	case r >= 0x202A && r <= 0x202E: // LRE, RLE, PDF, LRO, RLO
		return true
	case r >= 0x2066 && r <= 0x2069: // LRI, RLI, FSI, PDI
		return true
	case r == 0x200B || r == 0x200C || r == 0x200D || r == 0x200E || r == 0x200F || r == 0x061C || r == 0xFEFF:
		return true
	default:
		return false
	}
}

// FormatArgsForDisplay re-encodes canonical JSON with SetEscapeHTML(false) and
// UseNumber() so shell operators like &&, <, and > display cleanly without
// mutating the stored CanonicalArgsJSON or its hash binding.
func FormatArgsForDisplay(canonicalArgsJSON string) string {
	trimmed := strings.TrimSpace(canonicalArgsJSON)
	if trimmed == "" {
		return "{}"
	}
	var parsed any
	dec := json.NewDecoder(strings.NewReader(trimmed))
	dec.UseNumber()
	if err := dec.Decode(&parsed); err != nil {
		return SanitizeInlineDisplay(trimmed)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(parsed); err != nil {
		return SanitizeInlineDisplay(trimmed)
	}
	return strings.TrimSuffix(buf.String(), "\n")
}

// RenderChatCardNotice formats the durable chat message for a pending approval card.
func RenderChatCardNotice(card ApprovalCard) string {
	var b strings.Builder
	summary := SanitizeInlineDisplay(card.Summary)
	fmt.Fprintf(&b, "[Approval Required: %s] %s\n", card.ID, summary)
	if card.ToolName == ToolHarnessPermission { // Its summary already is the whole request.
		fmt.Fprintf(&b, "Requested by: %s", card.BotID)
	} else {
		fmt.Fprintf(&b, "Tool: %s | Requested by: %s | Binding: %s\n", card.ToolName, card.BotID, card.BindingHash)
		displayArgs := FormatArgsForDisplay(card.CanonicalArgsJSON)
		if len(displayArgs) > 1024 {
			displayArgs = TruncateUTF8Bytes(displayArgs, 1024) + " … (truncated)"
		}
		fmt.Fprintf(&b, "Arguments: %s", displayArgs)
	}
	if rat := SanitizeInlineDisplay(card.AgentRationale); rat != "" {
		if len(rat) > 512 {
			rat = TruncateUTF8Bytes(rat, 512) + " … (truncated)"
		}
		fmt.Fprintf(&b, "\nAgent rationale (untrusted): %s", rat)
	}
	return b.String()
}

// RenderResolutionChatNotice formats the durable chat message posted after a card
// is approved or dismissed.
func RenderResolutionChatNotice(card ApprovalCard) string {
	switch card.Status {
	case StatusExecuted:
		return fmt.Sprintf("[Approval Executed: %s] %s (approved by %s)", card.ID, card.Summary, card.DecidedBy)
	case StatusConnectorUnavailable:
		return fmt.Sprintf("[Approval Approved — Connector Unavailable: %s] %s (error text of the tool: %s)", card.ID, card.Summary, SanitizeInlineDisplay(card.ErrorMessage))
	case StatusFailed:
		return fmt.Sprintf("[Approval Failed: %s] %s (error text of the tool: %s)", card.ID, card.Summary, SanitizeInlineDisplay(card.ErrorMessage))
	case StatusExpired:
		return fmt.Sprintf("[Approval Expired: %s] %s (not answered while the bot was waiting)", card.ID, card.Summary)
	case StatusDismissed:
		if strings.TrimSpace(card.DismissReason) != "" {
			return fmt.Sprintf("[Approval Dismissed: %s] %s — %s", card.ID, card.Summary, card.DismissReason)
		}
		return fmt.Sprintf("[Approval Dismissed: %s] %s", card.ID, card.Summary)
	default:
		return fmt.Sprintf("[Approval %s: %s] %s", card.Status, card.ID, card.Summary)
	}
}

// TruncateUTF8Bytes trims s to at most maxBytes on a valid UTF-8 boundary.
func TruncateUTF8Bytes(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}
