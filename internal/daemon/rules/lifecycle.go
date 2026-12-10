// Package rules contains pure, deterministic policy decisions for daemon
// lifecycle transitions, authentication, cursor replay, and shutdown outcomes.
package rules

type LifecycleDecisionKind string

const (
	TransitionAllowed    LifecycleDecisionKind = "allowed"
	TransitionIdempotent LifecycleDecisionKind = "idempotent"
	TransitionRejected   LifecycleDecisionKind = "rejected"
)

type LifecycleDecision struct {
	Kind   LifecycleDecisionKind
	Reason string
}

// DecideLifecycleTransition validates daemon state transitions without I/O.
func DecideLifecycleTransition(from, to string) LifecycleDecision {
	switch from {
	case "starting":
		switch to {
		case "running":
			return LifecycleDecision{Kind: TransitionAllowed, Reason: "daemon listeners and runtime descriptor are ready"}
		case "draining":
			return LifecycleDecision{Kind: TransitionAllowed, Reason: "daemon startup cancelled or failed; draining resources"}
		case "stopped":
			return LifecycleDecision{Kind: TransitionAllowed, Reason: "daemon stopped before entering running state"}
		}
	case "running":
		switch to {
		case "draining":
			return LifecycleDecision{Kind: TransitionAllowed, Reason: "graceful shutdown requested"}
		}
	case "draining":
		switch to {
		case "draining":
			return LifecycleDecision{Kind: TransitionIdempotent, Reason: "daemon is already draining"}
		case "stopped":
			return LifecycleDecision{Kind: TransitionAllowed, Reason: "daemon drain completed"}
		}
	case "stopped":
		if to == "stopped" || to == "draining" {
			return LifecycleDecision{Kind: TransitionIdempotent, Reason: "daemon is already stopped"}
		}
	}
	return LifecycleDecision{Kind: TransitionRejected, Reason: "transition from " + from + " to " + to + " is not permitted"}
}
