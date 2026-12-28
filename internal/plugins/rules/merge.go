package rules

import (
	"errors"
	"fmt"
	"strings"

	"github.com/MartinAndreev/conduit/internal/plugins"
)

// MergeDecisionKind classifies the pure human-only merge authorization rule outcome.
type MergeDecisionKind string

const (
	MergeAllowed MergeDecisionKind = "allowed"
	MergeDenied  MergeDecisionKind = "denied"
)

// MergeDecision is the typed policy outcome for PR/MR merge authorization.
type MergeDecision struct {
	Kind   MergeDecisionKind
	Reason string
	Err    error
}

// EvaluateMergeAuthorization enforces Spec 020's hard invariant as a pure
// typed Kind/Reason decision: neither bots nor automations may ever merge a PR/MR.
func EvaluateMergeAuthorization(req plugins.MergePullRequestRequest) MergeDecision {
	if req.Actor != plugins.ActorHuman {
		return MergeDecision{
			Kind:   MergeDenied,
			Reason: fmt.Sprintf("actor %q is not human", req.Actor),
			Err:    fmt.Errorf("%w: actor=%q", plugins.ErrHumanMergeRequired, req.Actor),
		}
	}
	if strings.TrimSpace(req.Repo) == "" || req.Number <= 0 {
		err := errors.New("merge request requires valid repo and pull request number")
		return MergeDecision{Kind: MergeDenied, Reason: err.Error(), Err: err}
	}
	switch strings.ToLower(strings.TrimSpace(req.Method)) {
	case "", "merge", "squash", "rebase":
		return MergeDecision{Kind: MergeAllowed, Reason: "explicit human merge authorized"}
	default:
		err := fmt.Errorf("unsupported merge method %q", req.Method)
		return MergeDecision{Kind: MergeDenied, Reason: err.Error(), Err: err}
	}
}

// DecideMergeAuthorization maps EvaluateMergeAuthorization to an error for
// procedure-boundary callers.
func DecideMergeAuthorization(req plugins.MergePullRequestRequest) error {
	dec := EvaluateMergeAuthorization(req)
	if dec.Kind != MergeAllowed {
		return dec.Err
	}
	return nil
}
