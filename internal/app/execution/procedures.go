package execution

import (
	"context"
	"crypto/rand"
	"fmt"
	"slices"

	domainexec "github.com/MartinAndreev/conduit/internal/execution"
	"github.com/MartinAndreev/conduit/internal/execution/dispatch"
	"github.com/MartinAndreev/conduit/internal/memory"
	"github.com/MartinAndreev/conduit/internal/memory/compose"
	"github.com/MartinAndreev/conduit/internal/memory/render"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

// PreviewContext composes memory for one planned dispatch without writing an
// intent or calling a harness. It derives the native context budget reserve
// from capabilities.NativeContext and accounts for req.Parts as mandatory
// assignment material.
func (s Service) PreviewContext(ctx context.Context, capabilities provider.CapabilitySnapshot, req PreviewRequest) (PreviewResult, error) {
	if s.Composer == nil {
		return PreviewResult{}, fmt.Errorf("%w: composer", ErrMissingPort)
	}
	nativeContext := capabilities.NativeContext
	reserveApplied := DecideNativeContextReserve(nativeContext).Kind == NativeReserveApply
	partial := PreviewResult{NativeContext: nativeContext, NativeReserveApplied: reserveApplied}
	if err := ctx.Err(); err != nil {
		return partial, err
	}
	marker, err := s.newMarker()
	if err != nil {
		return partial, fmt.Errorf("draw memory marker: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return partial, err
	}
	composeReq := compose.Request{
		ProjectID:             req.ProjectID,
		AttemptID:             req.AttemptID,
		Snapshot:              compose.SnapshotRef(req.WorkspaceDir),
		ExplicitRecordIDs:     slices.Clone(req.ExplicitRecordIDs),
		Query:                 req.Query,
		ScanLimit:             req.ScanLimit,
		OtherMandatory:        mandatoryItems(req.Parts, req.Budget.ExtraMandatory),
		ModelLimitKnown:       req.Budget.ModelLimitKnown,
		ModelLimit:            req.Budget.ModelLimit,
		HistoryTokens:         req.Budget.HistoryTokens,
		NativeContextPossible: reserveApplied,
		Marker:                marker,
	}
	composition, err := s.Composer.ComposeContext(ctx, composeReq)
	if err != nil {
		return partial, fmt.Errorf("compose context preview: %w", err)
	}
	partial.Composition = composition
	return partial, nil
}

// StartTurn composes memory (according to req.Memory.Mode) and dispatches one
// StartTurn through s.Dispatcher.
func (s Service) StartTurn(ctx context.Context, session provider.Session, req StartTurnRequest) (DispatchResult, error) {
	if session == nil {
		return DispatchResult{}, ErrNilSession
	}
	if s.Dispatcher == nil {
		return DispatchResult{}, fmt.Errorf("%w: dispatcher", ErrMissingPort)
	}
	command := domainexec.Command{
		IntentID:       req.IntentID,
		Kind:           domainexec.IntentStartTurn,
		SessionID:      req.SessionID,
		Session:        resolveSessionRef(req.Session, session),
		Current:        req.Current,
		ResultContract: req.ResultContract,
		Parts:          slices.Clone(req.Parts),
	}
	return s.execute(ctx, session, command, req.Memory, s.Dispatcher.DispatchStartTurn)
}

// Steer composes memory (according to req.Memory.Mode) and dispatches one
// Steer through s.Dispatcher.
func (s Service) Steer(ctx context.Context, session provider.Session, req SteerRequest) (DispatchResult, error) {
	if session == nil {
		return DispatchResult{}, ErrNilSession
	}
	if s.Dispatcher == nil {
		return DispatchResult{}, fmt.Errorf("%w: dispatcher", ErrMissingPort)
	}
	command := domainexec.Command{
		IntentID:     req.IntentID,
		Kind:         domainexec.IntentSteer,
		SessionID:    req.SessionID,
		Session:      resolveSessionRef(req.Session, session),
		Current:      req.Current,
		New:          req.New,
		ExpectedTurn: req.ExpectedTurn,
		Mode:         req.Mode,
		Parts:        slices.Clone(req.Parts),
	}
	return s.execute(ctx, session, command, req.Memory, s.Dispatcher.DispatchSteer)
}

type dispatchFunc func(context.Context, provider.Session, domainexec.Command) (dispatch.Result, error)

// execute is the shared application flow: inspect session capabilities ->
// validate mode and command shape before any I/O -> decide memory path (with
// optional existing-intent lookup) -> dispatch directly or run the bounded
// compose+dispatch+recompose loop.
func (s Service) execute(ctx context.Context, session provider.Session, base domainexec.Command, memOpts MemoryOptions, send dispatchFunc) (DispatchResult, error) {
	capabilities := session.Capabilities()
	nativeContext := capabilities.NativeContext
	reserveApplied := DecideNativeContextReserve(nativeContext).Kind == NativeReserveApply
	partial := DispatchResult{NativeContext: nativeContext, NativeReserveApplied: reserveApplied}

	preliminary := DecideMemoryDispatchMode(MemoryDispatchModeFacts{Requested: memOpts.Mode})
	if preliminary.Kind == MemoryPathInvalid {
		return partial, fmt.Errorf("%w: %s", ErrInvalidMemoryMode, preliminary.Reason)
	}
	if err := validateBeforeIO(base, preliminary.Kind); err != nil {
		return partial, err
	}
	if err := ctx.Err(); err != nil {
		return partial, err
	}
	pathDecision, err := s.resolveMemoryPath(ctx, base.IntentID, memOpts.Mode)
	if err != nil {
		return partial, err
	}
	switch pathDecision.Kind {
	case MemoryPathNone:
		base.Memory = domainexec.MemoryInput{Kind: domainexec.MemoryInputNone}
		return s.dispatchWithoutCompose(ctx, session, base, nativeContext, reserveApplied, false, send)
	case MemoryPathStored:
		base.Memory = domainexec.MemoryInput{Kind: domainexec.MemoryInputStored}
		return s.dispatchWithoutCompose(ctx, session, base, nativeContext, reserveApplied, true, send)
	case MemoryPathCompose:
		if s.Composer == nil {
			return partial, fmt.Errorf("%w: composer", ErrMissingPort)
		}
		return s.composeAndDispatch(ctx, session, base, memOpts, nativeContext, reserveApplied, send)
	default:
		return partial, fmt.Errorf("%w: %s", ErrInvalidMemoryMode, pathDecision.Reason)
	}
}

// validateBeforeIO validates command shape (identities, revision, parts,
// steer/start fields) before any database lookup or git snapshot I/O.
func validateBeforeIO(base domainexec.Command, path MemoryPathKind) error {
	check := base
	switch path {
	case MemoryPathNone:
		check.Memory = domainexec.MemoryInput{Kind: domainexec.MemoryInputNone}
	case MemoryPathStored:
		check.Memory = domainexec.MemoryInput{Kind: domainexec.MemoryInputStored}
	case MemoryPathCompose:
		check.Memory = domainexec.MemoryInput{Kind: domainexec.MemoryInputComposed}
	}
	return domainexec.ValidateCommand(check)
}

// resolveMemoryPath queries existing intent identity only when MemoryModeCompose
// is requested and an IntentLookup port is wired, then applies DecideMemoryDispatchMode.
func (s Service) resolveMemoryPath(ctx context.Context, id domainexec.IntentID, mode MemoryMode) (MemoryDispatchModeDecision, error) {
	existingFound := false
	if mode == MemoryModeCompose && s.Intents != nil {
		_, found, err := s.Intents.ReadExistingIntent(ctx, id)
		if err != nil {
			return MemoryDispatchModeDecision{}, fmt.Errorf("lookup existing dispatch intent: %w", err)
		}
		existingFound = found
	}
	return DecideMemoryDispatchMode(MemoryDispatchModeFacts{
		Requested:     mode,
		ExistingFound: existingFound,
	}), nil
}

func (s Service) dispatchWithoutCompose(ctx context.Context, session provider.Session, cmd domainexec.Command, nativeContext provider.NativeContextReport, reserveApplied, attemptedStored bool, send dispatchFunc) (DispatchResult, error) {
	if err := ctx.Err(); err != nil {
		return DispatchResult{NativeContext: nativeContext, NativeReserveApplied: reserveApplied}, err
	}
	dispResult, err := send(ctx, session, cmd)
	out := DispatchResult{
		Kind:                 resultKindFromDispatch(dispResult.Kind),
		Reason:               dispResult.Reason,
		NativeContext:        nativeContext,
		NativeReserveApplied: reserveApplied,
		UsedStoredManifest:   attemptedStored && storedManifestUsed(dispResult.Kind),
		Dispatch:             dispResult,
	}
	return out, err
}

// storedManifestUsed reports whether dispatch actually matched and proceeded
// with a stored manifest rather than refusing or failing before matching one.
func storedManifestUsed(kind dispatch.ResultKind) bool {
	switch kind {
	case dispatch.ResultDispatched,
		dispatch.ResultRecordedOutcome,
		dispatch.ResultDeliveryUnknown,
		dispatch.ResultInvalidated,
		dispatch.ResultBindingChanged:
		return true
	default:
		return false
	}
}

// composeAndDispatch runs ComposeContext and dispatch in a bounded loop. Only
// IntentRecompose triggers another attempt, always with a fresh marker and
// fresh composition; every other refusal, outcome or error stops immediately.
func (s Service) composeAndDispatch(ctx context.Context, session provider.Session, base domainexec.Command, memOpts MemoryOptions, nativeContext provider.NativeContextReport, reserveApplied bool, send dispatchFunc) (DispatchResult, error) {
	otherMandatory := mandatoryItems(base.Parts, memOpts.Budget.ExtraMandatory)
	maxAttempts := s.maxRecomposeAttempts()

	for attempt := 1; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return DispatchResult{
				NativeContext:        nativeContext,
				NativeReserveApplied: reserveApplied,
				ComposeAttempts:      attempt - 1,
			}, err
		}
		marker, err := s.newMarker()
		if err != nil {
			return DispatchResult{
				NativeContext:        nativeContext,
				NativeReserveApplied: reserveApplied,
				ComposeAttempts:      attempt - 1,
			}, fmt.Errorf("draw memory marker: %w", err)
		}
		composeReq, composition, err := s.composeOnce(ctx, base, memOpts, otherMandatory, reserveApplied, marker)
		if err != nil {
			return DispatchResult{
				NativeContext:        nativeContext,
				NativeReserveApplied: reserveApplied,
				ComposeAttempts:      attempt,
			}, err
		}
		if composition.Kind != compose.Composed && composition.Kind != compose.ComposedEmpty {
			return DispatchResult{
				Kind:                 ResultCompositionBlocked,
				Reason:               composition.Reason,
				NativeContext:        nativeContext,
				NativeReserveApplied: reserveApplied,
				ComposeAttempts:      attempt,
				Composition:          composition,
			}, nil
		}
		if err := ctx.Err(); err != nil {
			return DispatchResult{
				NativeContext:        nativeContext,
				NativeReserveApplied: reserveApplied,
				ComposeAttempts:      attempt,
				Composition:          composition,
			}, err
		}
		cmd := base
		cmd.Memory = domainexec.MemoryInput{
			Kind:        domainexec.MemoryInputComposed,
			Request:     composeReq,
			Composition: composition,
		}
		dispResult, err := send(ctx, session, cmd)
		out := DispatchResult{
			Kind:                 resultKindFromDispatch(dispResult.Kind),
			Reason:               dispResult.Reason,
			NativeContext:        nativeContext,
			NativeReserveApplied: reserveApplied,
			ComposeAttempts:      attempt,
			Composition:          composition,
			Dispatch:             dispResult,
		}
		if err != nil {
			return out, err
		}
		retry := DecideRecomposeRetry(RecomposeRetryFacts{
			DispatchResultKind: dispResult.Kind,
			IntentDecisionKind: dispResult.Intent.Kind,
			Attempts:           attempt,
			MaxAttempts:        maxAttempts,
		})
		switch retry.Kind {
		case RecomposeRetry:
			continue
		case RecomposeExhausted:
			out.Kind, out.Reason = ResultRecomposeExhausted, retry.Reason
			return out, nil
		case RecomposeStop:
			return out, nil
		default:
			return out, fmt.Errorf("invalid recompose retry decision: %s", retry.Reason)
		}
	}
}

func (s Service) composeOnce(ctx context.Context, base domainexec.Command, memOpts MemoryOptions, otherMandatory []memory.MandatoryItem, reserveApplied bool, marker render.Marker) (compose.Request, compose.Composition, error) {
	req := compose.Request{
		ProjectID:             string(base.Current.ProjectID),
		AttemptID:             string(base.Current.AttemptID),
		Snapshot:              compose.SnapshotRef(memOpts.WorkspaceDir),
		ExplicitRecordIDs:     slices.Clone(memOpts.ExplicitRecordIDs),
		Query:                 memOpts.Query,
		ScanLimit:             memOpts.ScanLimit,
		OtherMandatory:        slices.Clone(otherMandatory),
		ModelLimitKnown:       memOpts.Budget.ModelLimitKnown,
		ModelLimit:            memOpts.Budget.ModelLimit,
		HistoryTokens:         memOpts.Budget.HistoryTokens,
		NativeContextPossible: reserveApplied,
		Marker:                marker,
	}
	composition, err := s.Composer.ComposeContext(ctx, req)
	if err != nil {
		return compose.Request{}, compose.Composition{}, fmt.Errorf("compose context: %w", err)
	}
	return req, composition, nil
}

func resolveSessionRef(explicit provider.SessionRef, session provider.Session) provider.SessionRef {
	if explicit != (provider.SessionRef{}) {
		return explicit
	}
	return session.Ref()
}

// mandatoryItems counts the tokens of every non-memory input part and appends
// any extra mandatory items supplied by the caller.
func mandatoryItems(parts []provider.InputPart, extra []memory.MandatoryItem) []memory.MandatoryItem {
	items := make([]memory.MandatoryItem, 0, len(parts)+len(extra))
	for i, part := range parts {
		tokens := memory.EstimateTokens(part.Text) + memory.EstimateTokens(part.URI)
		if tokens > 0 {
			items = append(items, memory.MandatoryItem{
				ID:     fmt.Sprintf("input_part:%d", i+1),
				Tokens: tokens,
			})
		}
	}
	items = append(items, extra...)
	return items
}

func resultKindFromDispatch(kind dispatch.ResultKind) ResultKind {
	switch kind {
	case dispatch.ResultDispatched:
		return ResultDispatched
	case dispatch.ResultRecordedOutcome:
		return ResultRecordedOutcome
	case dispatch.ResultDeliveryUnknown:
		return ResultDeliveryUnknown
	case dispatch.ResultInvalidated:
		return ResultInvalidated
	case dispatch.ResultBindingChanged:
		return ResultBindingChanged
	case dispatch.ResultManifestRefused:
		return ResultManifestRefused
	case dispatch.ResultIntentRefused:
		return ResultIntentRefused
	default:
		return ResultKind(kind)
	}
}

func (s Service) newMarker() (render.Marker, error) {
	if s.NewMarker != nil {
		return s.NewMarker()
	}
	return render.NewMarker(rand.Reader)
}

func (s Service) maxRecomposeAttempts() int {
	if s.MaxRecomposeAttempts > 0 {
		return s.MaxRecomposeAttempts
	}
	return DefaultMaxRecomposeAttempts
}
