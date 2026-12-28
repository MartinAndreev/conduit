package rules

// ThreadStatusFacts describe the local session lifecycle when a native
// thread/status/changed observation (idle or active) arrives.
type ThreadStatusFacts struct {
	// Closing is true once Close reserved shutdown of the owned App Server.
	Closing bool
	// Ended is true when the local session is already lost or closed.
	Ended bool
	// Idle is true for an idle status, false for an active one.
	Idle bool
	// TurnActive is true until turn/completed ends the local turn.
	TurnActive bool
}

type ThreadStatusKind string

const (
	ThreadStatusApply             ThreadStatusKind = "apply"
	ThreadStatusIgnoredWhileEnded ThreadStatusKind = "ignored_while_ended"
	// ThreadStatusIgnoredDuringTurn leaves the end of the turn to turn/completed.
	ThreadStatusIgnoredDuringTurn ThreadStatusKind = "ignored_during_turn"
)

type ThreadStatusDecision struct {
	Kind   ThreadStatusKind
	Reason string
}

// DecideThreadStatusTransition answers whether a native idle/active thread
// status may replace the local session state. A late native status cannot
// reopen a session that is closing, closed or lost: those transitions are owned
// by Close and transport/process loss, not by App Server status reports.
// Codex 0.180 reports idle just before turn/completed; taking it for the end of
// observation would lose the turn's result and its answer.
func DecideThreadStatusTransition(f ThreadStatusFacts) ThreadStatusDecision {
	if f.Closing || f.Ended {
		return ThreadStatusDecision{
			Kind:   ThreadStatusIgnoredWhileEnded,
			Reason: "native thread status cannot overwrite a closing, closed or lost session",
		}
	}
	if f.Idle && f.TurnActive {
		return ThreadStatusDecision{
			Kind:   ThreadStatusIgnoredDuringTurn,
			Reason: "turn/completed ends the active turn, not an idle thread status",
		}
	}
	return ThreadStatusDecision{
		Kind:   ThreadStatusApply,
		Reason: "native thread status updates an open session",
	}
}
