package rules

type ShutdownDecisionKind string

const (
	ShutdownClean      ShutdownDecisionKind = "clean"
	ShutdownIncomplete ShutdownDecisionKind = "incomplete"
)

type ShutdownFacts struct {
	PendingProcesses int
	HTTPDrainFailed  bool
	CleanupFailed    bool
	ArtifactFailed   bool
	LockFailed       bool
}

type ShutdownDecision struct {
	Kind   ShutdownDecisionKind
	Reason string
}

// DecideShutdownOutcome classifies whether bounded daemon teardown completed
// cleanly or left unconfirmed resources/errors that callers must observe.
func DecideShutdownOutcome(f ShutdownFacts) ShutdownDecision {
	if f.PendingProcesses > 0 {
		return ShutdownDecision{
			Kind:   ShutdownIncomplete,
			Reason: "one or more owned process cleanups did not confirm before shutdown deadline",
		}
	}
	if f.CleanupFailed {
		return ShutdownDecision{
			Kind:   ShutdownIncomplete,
			Reason: "process cleanup reported errors during shutdown",
		}
	}
	if f.HTTPDrainFailed {
		return ShutdownDecision{
			Kind:   ShutdownIncomplete,
			Reason: "HTTP/WebSocket listeners did not drain cleanly before shutdown deadline",
		}
	}
	if f.ArtifactFailed || f.LockFailed {
		return ShutdownDecision{
			Kind:   ShutdownIncomplete,
			Reason: "runtime descriptor, socket, or single-writer lock cleanup failed",
		}
	}
	return ShutdownDecision{
		Kind:   ShutdownClean,
		Reason: "all listeners, owned processes, runtime files, and locks closed cleanly",
	}
}
