package codex

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/MartinAndreev/conduit/internal/harnesses/codex/rules"
	"github.com/MartinAndreev/conduit/internal/harnesses/internal/adaptererror"
	"github.com/MartinAndreev/conduit/internal/harnesses/internal/boundedtext"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

const (
	// requestAnswerTimeout bounds writing one answer to the App Server.
	requestAnswerTimeout = time.Second
	// approvalsReviewerUser keeps Codex from letting its own reviewer model
	// answer instead of the user, which is the default for some accounts.
	approvalsReviewerUser = "user"
	toolApprovalKind      = "mcp_tool_call"
	maxPermissionText     = 4096
)

// approvalRequest holds the fields of all four native approval requests; each
// method fills its own part.
type approvalRequest struct {
	ItemID     string `json:"itemId"`
	ApprovalID string `json:"approvalId"`
	Reason     string `json:"reason"`
	CWD        string `json:"cwd"`

	Command string `json:"command"`
	Kind    string `json:"kind"`
	Network *struct {
		Host     string `json:"host"`
		Protocol string `json:"protocol"`
	} `json:"networkApprovalContext"`

	GrantRoot string `json:"grantRoot"`

	Permissions json.RawMessage `json:"permissions"`

	ServerName string `json:"serverName"`
	Message    string `json:"message"`
	Meta       struct {
		ApprovalKind string          `json:"codex_approval_kind"`
		ToolName     string          `json:"tool_name"`
		ToolParams   json.RawMessage `json:"tool_params"`
	} `json:"_meta"`
}

// pendingApproval holds the native answers of a forwarded request.
type pendingApproval struct {
	requestID   json.RawMessage
	allow, deny any
}

type (
	decisionAnswer struct {
		Decision string `json:"decision"`
	}
	elicitationAnswer struct {
		Action string `json:"action"`
	}
	permissionsAnswer struct {
		Permissions json.RawMessage `json:"permissions"`
		Scope       string          `json:"scope"`
	}
)

// handleServerRequest runs on the reader goroutine. Every request is either
// forwarded to a human or answered here, so Codex never waits for nobody.
func (s *session) handleServerRequest(id json.RawMessage, method string, params json.RawMessage) {
	var request approvalRequest
	readable := json.Unmarshal(params, &request) == nil
	decision := rules.DecideServerRequest(rules.ServerRequestFacts{
		Method: method, AsksPermission: s.asksPermission && readable, ReadOnly: s.readOnly,
		ToolApproval: request.Meta.ApprovalKind == toolApprovalKind,
	})
	switch decision.Kind {
	case rules.ServerRequestAskHuman:
		s.forwardApproval(id, method, request)
	case rules.ServerRequestDecline:
		s.answerRequest(func(ctx context.Context) error {
			_, err := s.rpc.respond(ctx, id, elicitationAnswer{Action: "decline"})
			return err
		})
		s.emit(provider.ProtocolWarningEvent{
			Code:                provider.WarningPermissionAutoRejected,
			Detail:              boundedtext.String(cmp.Or(request.Message, request.ServerName, method)+": "+decision.Reason, maxPermissionText),
			OffendingNativeKind: method,
		})
	default:
		s.emit(provider.ProtocolWarningEvent{
			Code: "unsupported_server_request", Detail: provider.BoundedText{Text: "native server request rejected"},
			OffendingNativeKind: method,
		})
		s.answerRequest(func(ctx context.Context) error {
			return s.rpc.rejectRequest(ctx, id, -32601, "Conduit adapter does not support this server request")
		})
	}
}

func (s *session) answerRequest(send func(context.Context) error) {
	ctx, cancel := context.WithTimeout(context.Background(), requestAnswerTimeout)
	defer cancel()
	_ = send(ctx) // A failed write stops the transport, which reports the loss itself.
}

func (s *session) forwardApproval(id json.RawMessage, method string, request approvalRequest) {
	pending := pendingApproval{requestID: bytes.Clone(id), allow: decisionAnswer{"accept"}, deny: decisionAnswer{"decline"}}
	scope, rationale := provider.PermissionScope{}, request.Reason
	switch method {
	case rules.MethodCommandApproval:
		scope = describeCommandApproval(request, s.workspace)
	case rules.MethodFileChangeApproval:
		scope = describeFileChangeApproval(request, s.fileChanges[request.ItemID])
	case rules.MethodPermissionsApproval:
		scope = describePermissionsApproval(request.Permissions)
		pending.allow = permissionsAnswer{Permissions: request.Permissions, Scope: "turn"}
		pending.deny = permissionsAnswer{Permissions: json.RawMessage(`{}`), Scope: "turn"}
	case rules.MethodElicitation:
		tool := request.ServerName + "/" + request.Meta.ToolName
		scope = provider.PermissionScope{Kind: provider.PermissionScopeMCPTool, Resource: strings.TrimSpace(tool + " " + string(request.Meta.ToolParams))}
		rationale = request.Message
		pending.allow, pending.deny = elicitationAnswer{"accept"}, elicitationAnswer{"decline"}
	}
	permissionID := s.permissions.Add(cmp.Or(request.ApprovalID, request.ItemID), pending)
	s.emit(provider.PermissionRequestedEvent{PermissionID: permissionID, Scope: scope, Rationale: rationale})
}

// withdrawResolvedRequest closes a request that Codex no longer waits for, for
// example because the turn ended. After Conduit's own answer nothing is left to
// close.
func (s *session) withdrawResolvedRequest(raw json.RawMessage) {
	var resolved struct {
		RequestID json.RawMessage `json:"requestId"`
	}
	if json.Unmarshal(raw, &resolved) != nil {
		return
	}
	for _, id := range s.permissions.TakeWhere(func(p pendingApproval) bool { return bytes.Equal(p.requestID, resolved.RequestID) }) {
		s.emit(provider.PermissionWithdrawnEvent{PermissionID: id})
	}
}

// RespondPermission answers one forwarded request, only for this one time.
func (s *session) RespondPermission(ctx context.Context, response provider.PermissionResponse) (provider.DeliveryReceipt, error) {
	if !s.asksPermission {
		return provider.DeliveryReceipt{}, adaptererror.New(provider.OperationRespondPermission, provider.ErrorCapabilityUnsupported, provider.RemoteEffectNotSent, nil, "this session refuses permission requests without asking")
	}
	pending, found := s.permissions.Take(response.PermissionID)
	if !found {
		return provider.DeliveryReceipt{}, adaptererror.New(provider.OperationRespondPermission, provider.ErrorStaleBinding, provider.RemoteEffectNotSent, nil, "permission request is not pending")
	}
	answer := pending.deny
	if response.Decision == provider.PermissionAllowOnce {
		answer = pending.allow
	}
	if sent, err := s.rpc.respond(ctx, pending.requestID, answer); err != nil {
		return provider.DeliveryReceipt{}, adaptererror.Delivery(provider.OperationRespondPermission, response.RequestID, sent, err)
	}
	return provider.DeliveryReceipt{
		RequestID: response.RequestID, Disposition: provider.DeliveryTransportAccepted,
		Receipt: provider.ReceiptNone, Targeting: provider.TargetUnknown, ObservedAt: s.config.Now(),
	}, nil
}

func describeCommandApproval(request approvalRequest, workspace string) provider.PermissionScope {
	if request.Network != nil {
		address := request.Network.Host
		if request.Network.Protocol != "" {
			address = request.Network.Protocol + "://" + address
		}
		return provider.PermissionScope{Kind: provider.PermissionScopeNetwork, Resource: address}
	}
	resource := request.Command
	if request.Kind == "writeStdin" {
		resource = "send input to a running command: " + resource
	}
	if request.CWD != "" && request.CWD != workspace {
		resource += "\n(in " + request.CWD + ")"
	}
	return provider.PermissionScope{Kind: provider.PermissionScopeProcess, Resource: resource}
}

func describeFileChangeApproval(request approvalRequest, paths []string) provider.PermissionScope {
	resource := strings.Join(paths, ", ")
	if request.GrantRoot != "" {
		resource = strings.TrimSpace(resource + "\n(and later writes under " + request.GrantRoot + ")")
	}
	return provider.PermissionScope{Kind: provider.PermissionScopeFilesystem, Resource: resource}
}

// describePermissionsApproval lists the extra rights a whole turn would get. A
// part that it cannot read is shown raw, never left out.
func describePermissionsApproval(raw json.RawMessage) provider.PermissionScope {
	var profile struct {
		FileSystem *struct {
			Entries []struct {
				Access string          `json:"access"`
				Path   json.RawMessage `json:"path"`
			} `json:"entries"`
			Read  []string `json:"read"`
			Write []string `json:"write"`
		} `json:"fileSystem"`
		Network *struct {
			Enabled bool `json:"enabled"`
		} `json:"network"`
	}
	const until = " (until the end of this turn)"
	if json.Unmarshal(raw, &profile) != nil {
		return provider.PermissionScope{Kind: provider.PermissionScopeOther, Resource: string(raw) + until}
	}
	var rights []string
	kind := provider.PermissionScopeOther
	if fs := profile.FileSystem; fs != nil {
		kind = provider.PermissionScopeFilesystem
		for _, entry := range fs.Entries {
			var target struct {
				Path    string `json:"path"`
				Pattern string `json:"pattern"`
			}
			_ = json.Unmarshal(entry.Path, &target) // A special path has neither field and is shown raw.
			rights = append(rights, entry.Access+" "+cmp.Or(target.Path, target.Pattern, string(entry.Path)))
		}
		if len(fs.Entries) == 0 { // Older form of the same rights.
			for _, path := range fs.Read {
				rights = append(rights, "read "+path)
			}
			for _, path := range fs.Write {
				rights = append(rights, "write "+path)
			}
		}
	}
	if profile.Network != nil && profile.Network.Enabled {
		if profile.FileSystem == nil {
			kind = provider.PermissionScopeNetwork
		}
		rights = append(rights, "use the network without limits")
	}
	if len(rights) == 0 {
		return provider.PermissionScope{Kind: provider.PermissionScopeOther, Resource: string(raw) + until}
	}
	return provider.PermissionScope{Kind: kind, Resource: strings.Join(rights, ", ") + until}
}
