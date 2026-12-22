package rules

import (
	"encoding/json"
	"strings"
	"time"

	mcprules "github.com/MartinAndreev/conduit/internal/mcp/rules"
)

// CreationDecisionKind classifies DecideApprovalCreation.
type CreationDecisionKind string

const (
	CreateAllowed       CreationDecisionKind = "allowed"
	CreateForbiddenTool CreationDecisionKind = "forbidden_tool"
	CreateInvalidFacts  CreationDecisionKind = "invalid_facts"
)

// ApprovalCreationFacts holds all explicit inputs needed to validate creating
// one durable approval card.
type ApprovalCreationFacts struct {
	ProjectID         string
	ThreadID          string
	BotID             string
	ToolName          mcprules.ToolName
	CanonicalArgsJSON string
	BindingHash       string
	Summary           string
	AgentRationale    string
	CreatedAt         time.Time
	ExpiresAt         time.Time
}

// ApprovalCreationDecision is the typed result of DecideApprovalCreation.
type ApprovalCreationDecision struct {
	Kind   CreationDecisionKind
	Reason string
}

// DecideApprovalCreation validates that an approval request is well-formed,
// hash-bound to its exact action and scope, bounded in size and TTL, and never
// requests an unconditionally forbidden tool such as conduit_pr_merge.
func DecideApprovalCreation(f ApprovalCreationFacts) ApprovalCreationDecision {
	tool := mcprules.ToolName(strings.TrimSpace(string(f.ToolName)))
	if tool == "" {
		return ApprovalCreationDecision{Kind: CreateInvalidFacts, Reason: "tool_name is required"}
	}
	if tool == mcprules.ToolPRMerge {
		return ApprovalCreationDecision{
			Kind:   CreateForbiddenTool,
			Reason: "PR merge is unconditionally forbidden for all bots and cannot be requested via an approval card",
		}
	}
	if strings.TrimSpace(f.ProjectID) == "" || len(f.ProjectID) > MaxIdentityBytes {
		return ApprovalCreationDecision{Kind: CreateInvalidFacts, Reason: "project_id must be 1..256 bytes"}
	}
	if len(f.ThreadID) > MaxIdentityBytes {
		return ApprovalCreationDecision{Kind: CreateInvalidFacts, Reason: "thread_id exceeds maximum length"}
	}
	if strings.TrimSpace(f.BotID) == "" || len(f.BotID) > MaxIdentityBytes {
		return ApprovalCreationDecision{Kind: CreateInvalidFacts, Reason: "bot_id must be 1..256 bytes"}
	}
	if strings.TrimSpace(f.CanonicalArgsJSON) == "" || len(f.CanonicalArgsJSON) > MaxArgsJSONBytes {
		return ApprovalCreationDecision{Kind: CreateInvalidFacts, Reason: "canonical_args_json must be non-empty and within 64 KiB"}
	}
	if !json.Valid([]byte(f.CanonicalArgsJSON)) {
		return ApprovalCreationDecision{Kind: CreateInvalidFacts, Reason: "canonical_args_json must be valid JSON"}
	}
	if !IsValidBindingHash(f.BindingHash) {
		return ApprovalCreationDecision{Kind: CreateInvalidFacts, Reason: "binding_hash must be a canonical sha256 digest"}
	}
	expectedHash := ComputeBindingHash(tool, f.CanonicalArgsJSON, f.ProjectID, f.ThreadID, f.BotID)
	if f.BindingHash != expectedHash {
		return ApprovalCreationDecision{Kind: CreateInvalidFacts, Reason: "binding_hash does not match tool, canonical arguments, and scope"}
	}
	if strings.TrimSpace(f.Summary) == "" || len(f.Summary) > MaxSummaryBytes {
		return ApprovalCreationDecision{Kind: CreateInvalidFacts, Reason: "owner-generated summary must be 1..4096 bytes"}
	}
	if len(f.AgentRationale) > MaxSummaryBytes {
		return ApprovalCreationDecision{Kind: CreateInvalidFacts, Reason: "agent_rationale exceeds 4096 bytes"}
	}
	if f.CreatedAt.IsZero() || f.ExpiresAt.IsZero() || !f.ExpiresAt.After(f.CreatedAt) {
		return ApprovalCreationDecision{Kind: CreateInvalidFacts, Reason: "created_at and a later expires_at are required"}
	}
	if f.ExpiresAt.Sub(f.CreatedAt) > MaxApprovalTTL {
		return ApprovalCreationDecision{Kind: CreateInvalidFacts, Reason: "approval TTL exceeds maximum 24h ceiling"}
	}
	return ApprovalCreationDecision{Kind: CreateAllowed, Reason: "approval card creation authorized"}
}

// ResolutionDecisionKind classifies DecideApprovalResolution.
type ResolutionDecisionKind string

const (
	ResolveApproveExecute   ResolutionDecisionKind = "approve_execute"
	ResolveDismiss          ResolutionDecisionKind = "dismiss"
	ResolveIdempotentReplay ResolutionDecisionKind = "idempotent_replay"
	ResolveExpired          ResolutionDecisionKind = "expired"
	ResolveConflict         ResolutionDecisionKind = "conflict"
	ResolveHashMismatch     ResolutionDecisionKind = "hash_mismatch"
	ResolveInvalidFacts     ResolutionDecisionKind = "invalid_facts"
)

// ApprovalResolutionFacts holds all explicit facts for evaluating one 1-click
// Approve or Dismiss attempt against a stored approval card.
type ApprovalResolutionFacts struct {
	Action              ResolutionAction
	Now                 time.Time
	StoredStatus        Status
	StoredBindingHash   string
	StoredVersion       int64
	ExpiresAt           time.Time
	ExpectedBindingHash string
	ExpectedVersion     int64
}

// ApprovalResolutionDecision is the typed outcome of DecideApprovalResolution.
type ApprovalResolutionDecision struct {
	Kind   ResolutionDecisionKind
	Reason string
}

// DecideApprovalResolution evaluates a human 1-click Approve or Dismiss request
// with strict reconnect idempotency and hash-binding verification:
//   - Repeated Approve on executing/executed/failed/connector_unavailable replays
//     idempotently (never executes an external side effect twice).
//   - Repeated Dismiss on dismissed replays idempotently.
//   - Expired pending cards never execute and report ResolveExpired.
//   - Cross-transitions (approving a dismissed card, dismissing an approved card)
//     and optimistic version mismatches return ResolveConflict.
func DecideApprovalResolution(f ApprovalResolutionFacts) ApprovalResolutionDecision {
	if !ValidResolutionAction(f.Action) || !ValidStatus(f.StoredStatus) || f.Now.IsZero() {
		return ApprovalResolutionDecision{Kind: ResolveInvalidFacts, Reason: "valid action, stored status, and timestamp are required"}
	}
	if !IsValidBindingHash(f.StoredBindingHash) {
		return ApprovalResolutionDecision{Kind: ResolveInvalidFacts, Reason: "stored approval card has invalid binding_hash"}
	}
	if f.ExpectedBindingHash != "" && f.ExpectedBindingHash != f.StoredBindingHash {
		return ApprovalResolutionDecision{Kind: ResolveHashMismatch, Reason: "expected binding_hash does not match stored approval card"}
	}

	// Idempotent reconnect replay takes precedence over stale expected_version
	// when the card has already reached the caller's intended resolution side.
	switch f.Action {
	case ActionApprove:
		if f.StoredStatus.IsApprovedSide() {
			return ApprovalResolutionDecision{
				Kind:   ResolveIdempotentReplay,
				Reason: "approval card was already approved; returning recorded outcome without re-executing",
			}
		}
		if f.StoredStatus == StatusDismissed {
			return ApprovalResolutionDecision{
				Kind:   ResolveConflict,
				Reason: "approval card was already dismissed and cannot be approved",
			}
		}
	case ActionDismiss:
		if f.StoredStatus == StatusDismissed {
			return ApprovalResolutionDecision{
				Kind:   ResolveIdempotentReplay,
				Reason: "approval card was already dismissed",
			}
		}
		if f.StoredStatus.IsApprovedSide() {
			return ApprovalResolutionDecision{
				Kind:   ResolveConflict,
				Reason: "approval card was already approved and cannot be dismissed",
			}
		}
	}

	if f.StoredStatus == StatusExpired {
		return ApprovalResolutionDecision{Kind: ResolveExpired, Reason: "approval card has already expired"}
	}
	if f.StoredStatus != StatusPending {
		return ApprovalResolutionDecision{Kind: ResolveConflict, Reason: "approval card is not pending"}
	}
	if !f.ExpiresAt.IsZero() && f.Now.After(f.ExpiresAt) {
		return ApprovalResolutionDecision{Kind: ResolveExpired, Reason: "approval card expired before human decision"}
	}
	if f.ExpectedVersion > 0 && f.ExpectedVersion != f.StoredVersion {
		return ApprovalResolutionDecision{Kind: ResolveConflict, Reason: "approval card version changed concurrently"}
	}

	if f.Action == ActionApprove {
		return ApprovalResolutionDecision{Kind: ResolveApproveExecute, Reason: "approval card verified and eligible for single execution"}
	}
	return ApprovalResolutionDecision{Kind: ResolveDismiss, Reason: "approval card eligible for dismissal"}
}
