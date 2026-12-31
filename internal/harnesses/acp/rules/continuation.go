package rules

// maxContinuations bounds a model that keeps asking for refused actions.
const maxContinuations = 5

type ContinuationKind string

const (
	ContinueTurn ContinuationKind = "continue"
	EndTurn      ContinuationKind = "end"
)

type ContinuationFacts struct {
	// RefusalEndsTurn is true when the agent drops the turn on a refused
	// permission and does not tell the model.
	RefusalEndsTurn bool
	EndedNormally   bool
	// Refused is true when nothing came from the model after a refusal.
	Refused       bool
	Interrupted   bool
	Continuations int
}

type ContinuationDecision struct {
	Kind   ContinuationKind
	Reason string
}

// DecideContinuation keeps a turn open only when the model never learned that
// its action was refused. A turn the user stopped always ends.
func DecideContinuation(f ContinuationFacts) ContinuationDecision {
	switch {
	case !f.RefusalEndsTurn || !f.EndedNormally || !f.Refused:
		return ContinuationDecision{Kind: EndTurn, Reason: "the turn did not end because of a refusal"}
	case f.Interrupted:
		return ContinuationDecision{Kind: EndTurn, Reason: "the turn was interrupted"}
	case f.Continuations >= maxContinuations:
		return ContinuationDecision{Kind: EndTurn, Reason: "the model keeps asking for refused actions"}
	default:
		return ContinuationDecision{Kind: ContinueTurn, Reason: "the model was not told about the refusal"}
	}
}
