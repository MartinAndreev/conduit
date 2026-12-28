package opencode

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/MartinAndreev/conduit/internal/harnesses/internal/adaptererror"
	"github.com/MartinAndreev/conduit/internal/harnesses/internal/boundedtext"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

// permissionDeniedMessage is what the model reads after a human said no, or
// nobody answered. Without a message OpenCode would stop the whole turn.
const permissionDeniedMessage = "The user did not allow this action. Do not try it another way; continue without it or explain what you need."

// openPermissionGate puts the gate between the run client and the server.
func (s *session) openPermissionGate() error {
	gate, err := newPermissionGate(s.endpoint.URL, s.forwardPermission)
	if err != nil {
		return err
	}
	s.gate = gate
	return nil
}

func (s *session) closePermissionGate() {
	if s.gate != nil {
		s.gate.close()
	}
}

// runEndpoint is where the `opencode run` client connects.
func (s *session) runEndpoint() ServerEndpoint {
	if s.gate == nil {
		return s.endpoint
	}
	return ServerEndpoint{URL: s.gate.url, password: s.endpoint.password}
}

func (s *session) forwardPermission(request nativePermission) {
	id := s.permissions.Add(s.redact(request.ID), request)
	scope, rationale := describePermission(request)
	scope.Resource = s.redact(scope.Resource)
	s.emit(provider.PermissionRequestedEvent{
		PermissionID: id, Scope: scope,
		Rationale: boundedtext.String(s.redact(rationale), s.config.MaxTextBytes).Text,
	})
}

// RespondPermission answers one forwarded request, only for this one time.
func (s *session) RespondPermission(ctx context.Context, response provider.PermissionResponse) (provider.DeliveryReceipt, error) {
	if s.gate == nil {
		return provider.DeliveryReceipt{}, adaptererror.NewWithDetail(provider.OperationRespondPermission, provider.ErrorCapabilityUnsupported, provider.RemoteEffectNotSent, "this session refuses permission requests without asking", nil)
	}
	request, found := s.permissions.Take(response.PermissionID)
	if !found {
		return provider.DeliveryReceipt{}, adaptererror.NewWithDetail(provider.OperationRespondPermission, provider.ErrorStaleBinding, provider.RemoteEffectNotSent, "permission request is not pending", nil)
	}
	allow := response.Decision == provider.PermissionAllowOnce
	decision, message := "reject", permissionDeniedMessage
	if allow {
		decision, message = "once", ""
	}
	sent, err := s.gate.answer(ctx, request, decision, message)
	if errors.Is(err, errPermissionNotPending) {
		return provider.DeliveryReceipt{}, adaptererror.NewWithDetail(provider.OperationRespondPermission, provider.ErrorStaleBinding, provider.RemoteEffectNotSent, err.Error(), err)
	}
	if err != nil {
		return provider.DeliveryReceipt{}, adaptererror.Delivery(provider.OperationRespondPermission, response.RequestID, sent, err)
	}
	if !allow {
		s.withdrawRejectedTogether(ctx, request)
	}
	return provider.DeliveryReceipt{
		RequestID: response.RequestID, Disposition: provider.DeliveryTransportAccepted,
		Receipt: provider.ReceiptNone, Targeting: provider.TargetUnknown, ObservedAt: s.config.Now(),
	}, nil
}

// withdrawRejectedTogether closes the requests that OpenCode dropped with a
// rejected one: it rejects all parallel calls of the same message at once.
func (s *session) withdrawRejectedTogether(ctx context.Context, rejected nativePermission) {
	open, err := s.gate.pending(ctx, rejected)
	if err != nil {
		return // Unknown is not withdrawn; the cards still end with the turn.
	}
	for _, id := range s.permissions.TakeWhere(func(p nativePermission) bool {
		_, waiting := open[p.ID]
		return p.SessionID == rejected.SessionID && !waiting
	}) {
		s.emit(provider.PermissionWithdrawnEvent{PermissionID: id})
	}
}

// describePermission shows the tool call itself; the resources of the request
// are often only a directory pattern.
func describePermission(request nativePermission) (provider.PermissionScope, string) {
	var input struct {
		Command string `json:"command"`
		URL     string `json:"url"`
		Query   string `json:"query"`
	}
	_ = json.Unmarshal(request.toolInput, &input) // Input of another shape leaves the fields empty.
	var paths map[string]json.RawMessage
	_ = json.Unmarshal(request.toolInput, &paths)
	resources := strings.Join(request.Resources, ", ")
	switch {
	case request.Action == "webfetch":
		return provider.PermissionScope{Kind: provider.PermissionScopeNetwork, Resource: cmp.Or(resources, input.URL)}, request.Message
	case request.Action == "websearch":
		return provider.PermissionScope{Kind: provider.PermissionScopeNetwork, Resource: "search the web for: " + cmp.Or(resources, input.Query)}, request.Message
	case input.Command != "":
		resource := input.Command
		if request.Action == "external_directory" {
			resource += "\n(reaches outside the workspace: " + resources + ")"
		}
		return provider.PermissionScope{Kind: provider.PermissionScopeProcess, Resource: resource}, request.Message
	case request.Action == "external_directory":
		target := strings.TrimSpace(request.toolName + " " + cmp.Or(toolFilePath(paths), resources))
		return provider.PermissionScope{Kind: provider.PermissionScopeFilesystem, Resource: target}, request.Message
	default:
		return provider.PermissionScope{Kind: provider.PermissionScopeOther, Resource: strings.TrimSpace(request.Action + " " + resources)}, request.Message
	}
}
