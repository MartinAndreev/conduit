// Package execution owns the application procedures that compose project
// memory for a turn or steer, hand it to durable dispatch, and run bounded
// single-turn session lifecycles: PreviewContext, StartTurn, Steer,
// Runner.RunTurn and Runner.RunMemoryAudit.
//
// Storage transactions stay in internal/execution/dispatch and memory
// reading/hashing stay in internal/memory/compose and internal/memoryinfra.
// Interactive mid-turn Steer from CLI, independent verification, human
// acceptance and operational intent recovery remain separate work under spec
// 003.
package execution

import (
	"context"
	"errors"

	domainexec "github.com/MartinAndreev/conduit/internal/execution"
	"github.com/MartinAndreev/conduit/internal/execution/dispatch"
	"github.com/MartinAndreev/conduit/internal/memory"
	"github.com/MartinAndreev/conduit/internal/memory/compose"
	"github.com/MartinAndreev/conduit/internal/memory/render"
	"github.com/MartinAndreev/conduit/internal/sessions"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

// DefaultMaxRecomposeAttempts is the total number of compose+record attempts
// made when memory records change before manifest commit (Decision A3).
const DefaultMaxRecomposeAttempts = 3

var (
	// ErrMissingPort reports a required service dependency that was not wired.
	ErrMissingPort = errors.New("app execution: required port is missing")
	// ErrNilSession reports a dispatch call without a provider session.
	ErrNilSession = errors.New("app execution: provider session is required")
	// ErrInvalidMemoryMode reports an unknown or empty MemoryMode.
	ErrInvalidMemoryMode = errors.New("app execution: unknown memory mode")
)

// ContextComposer composes project memory for one dispatch request.
// *compose.Composer satisfies this port.
type ContextComposer interface {
	ComposeContext(ctx context.Context, req compose.Request) (compose.Composition, error)
}

// TurnDispatcher records, claims, sends and settles one turn or steer intent.
// dispatch.Service satisfies this port.
type TurnDispatcher interface {
	DispatchStartTurn(ctx context.Context, session provider.Session, command domainexec.Command) (dispatch.Result, error)
	DispatchSteer(ctx context.Context, session provider.Session, command domainexec.Command) (dispatch.Result, error)
}

// IntentLookup reads whether an intent ID is already recorded so a repeated
// command with MemoryModeCompose reuses its stored manifest instead of
// recomposing with a new marker. *turso.Store satisfies this port.
type IntentLookup interface {
	ReadExistingIntent(ctx context.Context, id domainexec.IntentID) (domainexec.ExistingIntent, bool, error)
}

// Service exposes the memory-aware dispatch procedures.
type Service struct {
	Composer   ContextComposer
	Dispatcher TurnDispatcher
	// Intents is optional. When set, MemoryModeCompose checks whether IntentID
	// is already recorded before composing and switches repeated IDs to
	// execution.MemoryInputStored.
	Intents IntentLookup
	// NewMarker draws one boundary marker per manifest composition. When nil,
	// render.NewMarker(crypto/rand.Reader) is used.
	NewMarker func() (render.Marker, error)
	// MaxRecomposeAttempts bounds compose+record attempts on IntentRecompose.
	// Zero or negative means DefaultMaxRecomposeAttempts.
	MaxRecomposeAttempts int
}

// MemoryMode selects how project memory enters a dispatch command.
type MemoryMode string

const (
	// MemoryModeNone dispatches without composing or repeating a manifest.
	MemoryModeNone MemoryMode = "none"
	// MemoryModeCompose composes memory from the workspace and store, or
	// repeats the stored manifest when Intents finds an existing IntentID.
	MemoryModeCompose MemoryMode = "compose"
	// MemoryModeStored repeats an already-recorded intent's stored manifest
	// without recomposing.
	MemoryModeStored MemoryMode = "stored"
)

// BudgetInput carries model and history budget facts for memory admission.
type BudgetInput struct {
	ModelLimitKnown bool
	ModelLimit      int64
	HistoryTokens   int64
	// ExtraMandatory holds mandatory token counts beyond req.Parts (for
	// example an external system prompt or spec accounted for elsewhere).
	ExtraMandatory []memory.MandatoryItem
}

// MemoryOptions configure memory composition for one dispatch.
type MemoryOptions struct {
	Mode              MemoryMode
	WorkspaceDir      string
	ExplicitRecordIDs []string
	Query             string
	ScanLimit         int
	Budget            BudgetInput
}

// PreviewRequest describes a read-only memory composition preview ("what the
// agent will receive") without recording an intent or calling a harness.
type PreviewRequest struct {
	ProjectID         string
	AttemptID         string
	WorkspaceDir      string
	ExplicitRecordIDs []string
	Query             string
	ScanLimit         int
	Parts             []provider.InputPart
	Budget            BudgetInput
}

// PreviewResult is the read-only outcome of PreviewContext.
type PreviewResult struct {
	Composition          compose.Composition
	NativeContext        provider.NativeContextReport
	NativeReserveApplied bool
}

// StartTurnRequest is one application-level StartTurn command.
type StartTurnRequest struct {
	IntentID       domainexec.IntentID
	SessionID      sessions.ID
	Session        provider.SessionRef
	Current        provider.AssignmentRef
	ResultContract provider.ResultContractRef
	Parts          []provider.InputPart
	Memory         MemoryOptions
}

// SteerRequest is one application-level Steer command.
type SteerRequest struct {
	IntentID     domainexec.IntentID
	SessionID    sessions.ID
	Session      provider.SessionRef
	Current      provider.AssignmentRef
	New          provider.AssignmentRef
	ExpectedTurn provider.TurnRef
	Mode         provider.DeliveryMode
	Parts        []provider.InputPart
	Memory       MemoryOptions
}

// ResultKind is the outcome of StartTurn or Steer.
type ResultKind string

const (
	ResultDispatched         ResultKind = "dispatched"
	ResultRecordedOutcome    ResultKind = "recorded_outcome"
	ResultDeliveryUnknown    ResultKind = "delivery_unknown"
	ResultInvalidated        ResultKind = "invalidated"
	ResultBindingChanged     ResultKind = "binding_changed"
	ResultManifestRefused    ResultKind = "manifest_refused"
	ResultIntentRefused      ResultKind = "intent_refused"
	ResultCompositionBlocked ResultKind = "composition_blocked"
	ResultRecomposeExhausted ResultKind = "recompose_exhausted"
)

// DispatchResult combines the memory composition facts, native context report
// observed from the session, and the durable dispatch outcome.
type DispatchResult struct {
	Kind                 ResultKind
	Reason               string
	NativeContext        provider.NativeContextReport
	NativeReserveApplied bool
	UsedStoredManifest   bool
	ComposeAttempts      int
	Composition          compose.Composition
	Dispatch             dispatch.Result
}
