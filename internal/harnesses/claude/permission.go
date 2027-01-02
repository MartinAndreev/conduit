package claude

import (
	"cmp"
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/MartinAndreev/conduit/internal/harnesses/claude/rules"
	"github.com/MartinAndreev/conduit/internal/harnesses/internal/adaptererror"
	"github.com/MartinAndreev/conduit/internal/harnesses/internal/boundedtext"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

const (
	controlSubtypeCanUseTool = "can_use_tool"
	// controlAnswerTimeout bounds writing one answer to claude's stdin.
	controlAnswerTimeout = time.Second
	// permissionDeniedMessage is what claude reads after a human said no, or
	// nobody answered.
	permissionDeniedMessage = "The user did not allow this action. Do not try it another way; continue without it or explain what you need."
)

// toolPermissionRequest is a can_use_tool control request.
type toolPermissionRequest struct {
	ToolName       string          `json:"tool_name"`
	Input          json.RawMessage `json:"input"`
	BlockedPath    string          `json:"blocked_path"`
	DecisionReason string          `json:"decision_reason"`
	Description    string          `json:"description"`
	ToolUseID      string          `json:"tool_use_id"`
}

// pendingToolPermission is what the answer to a forwarded request needs.
type pendingToolPermission struct {
	requestID string
	input     json.RawMessage
}

// toolPermissionAnswer is the native decision. An allow must repeat the input:
// claude runs exactly what it receives here.
type toolPermissionAnswer struct {
	Behavior     string          `json:"behavior"`
	UpdatedInput json.RawMessage `json:"updatedInput,omitempty"`
	Message      string          `json:"message,omitempty"`
}

// handleToolPermission forwards a can_use_tool request to a human, or refuses
// it visibly when an approval card could not answer it. The request is pending
// from the start, so claude can withdraw it while Conduit learns about the tool.
func (s *session) handleToolPermission(requestID string, raw json.RawMessage) {
	var request toolPermissionRequest
	_ = json.Unmarshal(raw, &request) // An unreadable request names no tool and is refused.
	id := s.permissions.Add(request.ToolUseID, pendingToolPermission{requestID: requestID, input: request.Input})
	if !rules.IsMCPTool(request.ToolName) {
		s.decideToolPermission(id, requestID, request, false)
		return
	}
	s.whetherToolReads(request.ToolName, func(reads bool) {
		if s.permissions.Waits(id) {
			s.decideToolPermission(id, requestID, request, reads)
		}
	})
}

func (s *session) decideToolPermission(id provider.PermissionID, requestID string, request toolPermissionRequest, reads bool) {
	decision := rules.DecideToolPermission(rules.ToolPermissionFacts{
		ToolName: request.ToolName, ReadOnlySession: !s.writable, ReadOnlyTool: reads,
	})
	switch decision.Kind {
	case rules.ToolPermissionAllow:
		if _, waiting := s.permissions.Take(id); waiting {
			s.answerToolPermission(requestID, toolPermissionAnswer{Behavior: "allow", UpdatedInput: request.Input})
		}
		return
	case rules.ToolPermissionRefuse:
		if _, waiting := s.permissions.Take(id); !waiting {
			return
		}
		s.answerToolPermission(requestID, toolPermissionAnswer{Behavior: "deny", Message: decision.Reason})
		s.emit(provider.ProtocolWarningEvent{
			Code:                provider.WarningPermissionAutoRejected,
			Detail:              boundedtext.String(cmp.Or(request.ToolName, "unknown tool")+": "+decision.Reason, maxNativeErrorBytes),
			OffendingNativeKind: "control_request/" + controlSubtypeCanUseTool,
		})
		return
	}
	scope, rationale := describeToolPermission(request)
	s.emit(provider.PermissionRequestedEvent{PermissionID: id, Scope: scope, Rationale: rationale})
}

// handleControlCancel closes a request that claude no longer waits for. claude
// expects no answer to it.
func (s *session) handleControlCancel(requestID string) {
	for _, id := range s.permissions.TakeWhere(func(p pendingToolPermission) bool { return p.requestID == requestID }) {
		s.emit(provider.PermissionWithdrawnEvent{PermissionID: id})
	}
}

func (s *session) answerToolPermission(requestID string, answer toolPermissionAnswer) {
	ctx, cancel := context.WithTimeout(context.Background(), controlAnswerTimeout)
	defer cancel()
	// A failed write stops the transport, which reports the loss itself.
	_, _ = s.transport.answerControlRequest(ctx, requestID, answer)
}

// RespondPermission answers one forwarded can_use_tool request. It allows only
// this one call; no standing rule is ever sent.
func (s *session) RespondPermission(ctx context.Context, response provider.PermissionResponse) (provider.DeliveryReceipt, error) {
	if !s.asksPermission {
		return provider.DeliveryReceipt{}, adaptererror.New(provider.OperationRespondPermission, provider.ErrorCapabilityUnsupported, provider.RemoteEffectNotSent, nil, "this session refuses permission requests without asking")
	}
	pending, found := s.permissions.Take(response.PermissionID)
	if !found {
		return provider.DeliveryReceipt{}, adaptererror.New(provider.OperationRespondPermission, provider.ErrorStaleBinding, provider.RemoteEffectNotSent, nil, "permission request is not pending")
	}
	answer := toolPermissionAnswer{Behavior: "deny", Message: permissionDeniedMessage}
	if response.Decision == provider.PermissionAllowOnce {
		answer = toolPermissionAnswer{Behavior: "allow", UpdatedInput: pending.input}
	}
	if sent, err := s.transport.answerControlRequest(ctx, pending.requestID, answer); err != nil {
		return provider.DeliveryReceipt{}, adaptererror.Delivery(provider.OperationRespondPermission, response.RequestID, sent, err)
	}
	return provider.DeliveryReceipt{
		RequestID: response.RequestID, Disposition: provider.DeliveryTransportAccepted,
		Receipt: provider.ReceiptNone, Targeting: provider.TargetUnknown, ObservedAt: s.config.Now(),
	}, nil
}

// describeToolPermission finds what the call really touches in its input; the
// texts that claude adds are only the rationale.
func describeToolPermission(request toolPermissionRequest) (provider.PermissionScope, string) {
	var input struct {
		Command      string `json:"command"`
		Unsandboxed  bool   `json:"dangerouslyDisableSandbox"`
		FilePath     string `json:"file_path"`
		NotebookPath string `json:"notebook_path"`
		Path         string `json:"path"`
		URL          string `json:"url"`
		Host         string `json:"host"`
		Query        string `json:"query"`
	}
	_ = json.Unmarshal(request.Input, &input) // Input of another shape leaves the fields empty.
	rationale := strings.Join(nonEmpty(request.Description, request.DecisionReason), " — ")
	path := cmp.Or(input.FilePath, input.NotebookPath, input.Path, request.BlockedPath)
	switch {
	case rules.IsMCPTool(request.ToolName):
		return provider.PermissionScope{Kind: provider.PermissionScopeMCPTool, Resource: strings.TrimSpace(request.ToolName + " " + string(request.Input))}, rationale
	case input.Command != "":
		resource := input.Command
		if input.Unsandboxed {
			resource += "\n(outside the sandbox)"
		}
		return provider.PermissionScope{Kind: provider.PermissionScopeProcess, Resource: resource}, rationale
	case input.URL != "" || input.Host != "":
		return provider.PermissionScope{Kind: provider.PermissionScopeNetwork, Resource: cmp.Or(input.URL, input.Host)}, rationale
	case request.ToolName == "WebSearch":
		return provider.PermissionScope{Kind: provider.PermissionScopeNetwork, Resource: "search the web for: " + input.Query}, rationale
	case path != "":
		return provider.PermissionScope{Kind: provider.PermissionScopeFilesystem, Resource: request.ToolName + " " + path}, rationale
	default:
		return provider.PermissionScope{Kind: provider.PermissionScopeOther, Resource: strings.TrimSpace(request.ToolName + " " + string(request.Input))}, rationale
	}
}

func nonEmpty(values ...string) []string {
	var kept []string
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			kept = append(kept, value)
		}
	}
	return kept
}
