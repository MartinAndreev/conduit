package approvals

import (
	"encoding/json"
	"fmt"
	"strings"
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
	_ = json.Unmarshal([]byte(canonicalArgsJSON), &fields)

	str := func(keys ...string) string {
		for _, k := range keys {
			if raw, ok := fields[k]; ok {
				if s, ok := raw.(string); ok && strings.TrimSpace(s) != "" {
					return strings.TrimSpace(s)
				}
			}
		}
		return ""
	}

	var summary string
	switch tool {
	case domainmcp.ToolPRComment:
		target := str("pr_id", "pr_url", "number")
		if target != "" {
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
		summary = fmt.Sprintf("Execute %s", strings.TrimSpace(string(tool)))
	}
	return TruncateUTF8Bytes(summary, MaxSummaryBytes)
}

// RenderChatCardNotice formats the durable chat message for a pending approval card.
func RenderChatCardNotice(card ApprovalCard) string {
	var b strings.Builder
	fmt.Fprintf(&b, "[Approval Required: %s] %s\n", card.ID, card.Summary)
	if card.ToolName == ToolHarnessPermission { // Its summary already is the whole request.
		fmt.Fprintf(&b, "Requested by: %s", card.BotID)
	} else {
		fmt.Fprintf(&b, "Tool: %s | Requested by: %s | Binding: %s\n", card.ToolName, card.BotID, card.BindingHash)
		fmt.Fprintf(&b, "Arguments: %s", TruncateUTF8Bytes(card.CanonicalArgsJSON, 1024))
	}
	if strings.TrimSpace(card.AgentRationale) != "" {
		fmt.Fprintf(&b, "\nAgent rationale (untrusted): %s", TruncateUTF8Bytes(card.AgentRationale, 512))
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
		return fmt.Sprintf("[Approval Approved — Connector Unavailable: %s] %s (%s)", card.ID, card.Summary, card.ErrorMessage)
	case StatusFailed:
		return fmt.Sprintf("[Approval Failed: %s] %s (%s)", card.ID, card.Summary, card.ErrorMessage)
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
