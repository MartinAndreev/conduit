package execution

import (
	"strings"

	domainexec "github.com/MartinAndreev/conduit/internal/execution"
	"github.com/MartinAndreev/conduit/internal/execution/dispatch"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

// NativeReserveKind says whether memory admission must reserve budget for
// unproven native context sources.
type NativeReserveKind string

const (
	NativeReserveApply NativeReserveKind = "apply"
	NativeReserveNone  NativeReserveKind = "none"
)

// NativeContextReserveDecision is the decision of DecideNativeContextReserve.
type NativeContextReserveDecision struct {
	Kind   NativeReserveKind
	Reason string
}

// DecideNativeContextReserve applies the 10% native context budget reserve
// whenever any native source in report is neither blocked_verified nor
// observed (including possible, empty/zero reports, and unknown future states).
func DecideNativeContextReserve(report provider.NativeContextReport) NativeContextReserveDecision {
	var unproven []string
	for _, source := range provider.NativeContextSources() {
		state := report.SourceState(source)
		if state != provider.NativeContextBlockedVerified && state != provider.NativeContextObserved {
			unproven = append(unproven, string(source))
		}
	}
	if len(unproven) > 0 {
		return NativeContextReserveDecision{
			Kind:   NativeReserveApply,
			Reason: "native context sources remain unproven (" + strings.Join(unproven, ", ") + "); reserving native context budget",
		}
	}
	return NativeContextReserveDecision{
		Kind:   NativeReserveNone,
		Reason: "no native context source is in state possible or unknown",
	}
}

// MemoryPathKind is the memory input path chosen for a dispatch command.
type MemoryPathKind string

const (
	MemoryPathNone    MemoryPathKind = "none"
	MemoryPathCompose MemoryPathKind = "compose"
	MemoryPathStored  MemoryPathKind = "stored"
	MemoryPathInvalid MemoryPathKind = "invalid"
)

// MemoryDispatchModeFacts describe the requested memory mode and whether the
// intent ID is already recorded.
type MemoryDispatchModeFacts struct {
	Requested     MemoryMode
	ExistingFound bool
}

// MemoryDispatchModeDecision is the decision of DecideMemoryDispatchMode.
type MemoryDispatchModeDecision struct {
	Kind   MemoryPathKind
	Reason string
}

// DecideMemoryDispatchMode chooses how memory enters the dispatch command.
// When MemoryModeCompose targets an intent ID that already exists in storage,
// it switches to MemoryPathStored so the stored manifest is reused verbatim
// rather than recomposed with a different marker.
func DecideMemoryDispatchMode(f MemoryDispatchModeFacts) MemoryDispatchModeDecision {
	switch f.Requested {
	case MemoryModeNone:
		return MemoryDispatchModeDecision{Kind: MemoryPathNone, Reason: "memory composition disabled for this dispatch"}
	case MemoryModeStored:
		return MemoryDispatchModeDecision{Kind: MemoryPathStored, Reason: "caller requested the stored manifest for this intent"}
	case MemoryModeCompose:
		if f.ExistingFound {
			return MemoryDispatchModeDecision{Kind: MemoryPathStored, Reason: "intent id is already recorded; reusing its stored manifest"}
		}
		return MemoryDispatchModeDecision{Kind: MemoryPathCompose, Reason: "new intent requires fresh memory composition"}
	default:
		return MemoryDispatchModeDecision{Kind: MemoryPathInvalid, Reason: "memory mode must be none, compose or stored"}
	}
}

// RecomposeRetryKind decides what to do after a dispatch record attempt.
type RecomposeRetryKind string

const (
	RecomposeStop         RecomposeRetryKind = "stop"
	RecomposeRetry        RecomposeRetryKind = "retry"
	RecomposeExhausted    RecomposeRetryKind = "exhausted"
	RecomposeInvalidFacts RecomposeRetryKind = "invalid_facts"
)

// RecomposeRetryFacts describe the outcome of one compose+dispatch attempt.
type RecomposeRetryFacts struct {
	DispatchResultKind dispatch.ResultKind
	IntentDecisionKind domainexec.IntentDecisionKind
	Attempts           int
	MaxAttempts        int
}

// RecomposeRetryDecision is the decision of DecideRecomposeRetry.
type RecomposeRetryDecision struct {
	Kind   RecomposeRetryKind
	Reason string
}

// DecideRecomposeRetry retries composition only when dispatch refused the
// record specifically with IntentRecompose and the attempt budget allows
// another try. Any other refusal or dispatch result stops immediately.
func DecideRecomposeRetry(f RecomposeRetryFacts) RecomposeRetryDecision {
	if f.Attempts < 1 || f.MaxAttempts < 1 {
		return RecomposeRetryDecision{Kind: RecomposeInvalidFacts, Reason: "attempt count and max attempts must be positive"}
	}
	if f.DispatchResultKind != dispatch.ResultIntentRefused || f.IntentDecisionKind != domainexec.IntentRecompose {
		return RecomposeRetryDecision{Kind: RecomposeStop, Reason: "dispatch did not request manifest recomposition"}
	}
	if f.Attempts >= f.MaxAttempts {
		return RecomposeRetryDecision{Kind: RecomposeExhausted, Reason: "memory records changed before commit on every composition attempt; recompose limit reached"}
	}
	return RecomposeRetryDecision{Kind: RecomposeRetry, Reason: "memory records changed before commit; recomposing context"}
}
