package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/MartinAndreev/conduit/internal/fileuri"
	"github.com/MartinAndreev/conduit/internal/harnesses/codex/rules"
	"io"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/MartinAndreev/conduit/internal/harnesses/internal/adaptererror"
	"github.com/MartinAndreev/conduit/internal/harnesses/internal/eventstream"
	"github.com/MartinAndreev/conduit/internal/harnesses/internal/pendingpermission"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	processruntime "github.com/MartinAndreev/conduit/internal/process"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

type pendingSteer struct {
	request provider.SteerRequest
}

type session struct {
	config       Config
	ref          provider.SessionRef
	model        provider.ModelSelection
	contract     provider.ResultContractNegotiation
	capabilities provider.CapabilitySnapshot
	process      processruntime.Process
	rpc          *rpcClient
	broker       *eventstream.Broker
	workspace    string
	// asksPermission forwards approval requests to a human; permissions holds
	// the ones that wait for an answer.
	asksPermission bool
	readOnly       bool
	permissions    pendingpermission.Set[pendingApproval]
	// fileChanges holds the paths of started patches by item ID. Only the
	// transport's reader goroutine uses it.
	fileChanges map[string][]string
	// launchHash is the launch configuration hash of this session's App Server.
	launchHash string

	mu           sync.Mutex
	nativeThread string
	state        provider.SessionState
	active       provider.Optional[provider.TurnRef]
	assignment   provider.AssignmentRef
	turnPending  bool
	steerPending *pendingSteer
	closing      bool
	closeResult  provider.CloseSessionResult
	closeDone    chan struct{}
	closeOnce    sync.Once
	// usage tracks Codex's thread-wide token totals and the active turn's
	// baseline; reroutedModel attributes usage after model/rerouted.
	usage         usageTracker
	reroutedModel provider.Optional[provider.ModelSelection]
	exitResult    processruntime.Result
	exitDone      chan struct{}
	exitOnce      sync.Once
	// lossKillOnce guards the single group kill after an unexpected stop;
	// lossKilled and lossKillErr (under mu) record its outcome, which Close
	// uses when finalization refuses its own kill.
	lossKillOnce sync.Once
	lossKilled   bool
	lossKillErr  error
	// rootExited is set (under mu) once the App Server root's exit was observed.
	rootExited bool

	eventMu      sync.Mutex
	eventSeq     uint64
	textMu       sync.Mutex
	textVersions map[string]uint64
	textBytes    map[string]uint64
	warnMu       sync.Mutex
	warnedNative map[string]struct{}
}

func (s *session) Ref() provider.SessionRef { return s.ref }

// RootPID reports the spawned `codex app-server` process ID for MCP peer-PID binding.
func (s *session) RootPID() int { return s.process.PID() }

func (s *session) Capabilities() provider.CapabilitySnapshot { return s.capabilities }

func (s *session) initialize(ctx context.Context, request provider.OpenSessionRequest) error {
	initialized, sent, err := s.rpc.call(ctx, "initialize", struct {
		ClientInfo struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"clientInfo"`
		Capabilities struct {
			ExperimentalAPI bool `json:"experimentalApi"`
		} `json:"capabilities"`
	}{
		ClientInfo: struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		}{Name: initializeClientName, Version: adapterVersion},
		Capabilities: struct {
			ExperimentalAPI bool `json:"experimentalApi"`
		}{ExperimentalAPI: true},
	}, nil)
	if err != nil {
		return adaptererror.Delivery(provider.OperationOpenSession, request.RequestID, sent, err)
	}
	s.recordInitializeEvidence(request.Model, initialized)
	if sent, err := s.rpc.notify(ctx, "initialized", struct{}{}); err != nil {
		return adaptererror.Delivery(provider.OperationOpenSession, request.RequestID, sent, err)
	}
	// No sandbox parameter: it would override the launch permission profile.
	params := struct {
		CWD                   string   `json:"cwd"`
		Model                 string   `json:"model,omitempty"`
		ApprovalPolicy        any      `json:"approvalPolicy"`
		ApprovalsReviewer     string   `json:"approvalsReviewer,omitempty"`
		Ephemeral             bool     `json:"ephemeral"`
		RuntimeWorkspaceRoots []string `json:"runtimeWorkspaceRoots"`
	}{
		CWD: request.Workspace.Path, Model: request.Model.ModelID,
		ApprovalPolicy: string(s.config.Approval), Ephemeral: s.config.Ephemeral,
		RuntimeWorkspaceRoots: []string{request.Workspace.Path},
	}
	if s.asksPermission {
		params.ApprovalPolicy, params.ApprovalsReviewer = string(ApprovalOnRequest), approvalsReviewerUser
	}
	if s.asksPermission && s.readOnly {
		params.ApprovalPolicy = onlyMCPApprovals{}
	}
	result, sent, err := s.rpc.call(ctx, "thread/start", params, nil)
	if refused := (*rpcError)(nil); s.asksPermission && s.readOnly && errors.As(err, &refused) {
		// A Codex without this policy refuses tools that are not read-only.
		params.ApprovalPolicy, params.ApprovalsReviewer = string(s.config.Approval), ""
		result, sent, err = s.rpc.call(ctx, "thread/start", params, nil)
	}
	if err != nil {
		return adaptererror.Delivery(provider.OperationOpenSession, request.RequestID, sent, err)
	}
	var opened struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	if err := json.Unmarshal(result, &opened); err != nil || opened.Thread.ID == "" {
		return adaptererror.New(provider.OperationOpenSession, provider.ErrorProtocolViolation, provider.RemoteEffectAccepted, err, "thread/start returned no thread ID")
	}
	var previous provider.SessionState
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.nativeThread = opened.Thread.ID
		previous = s.state
		s.state = provider.SessionOpen
		return nil
	})
	s.emit(provider.SessionStateEvent{Previous: previous, Current: provider.SessionOpen, NativeStatus: "thread_started"})
	return nil
}

// recordInitializeEvidence rebuilds the capability snapshot with the Codex
// version from the initialize reply, as the Claude adapter does with
// claude_code_version. An unreadable reply leaves the version empty, which
// keeps every evidence-backed state unclaimed rather than failing the open.
func (s *session) recordInitializeEvidence(model provider.ModelSelection, raw json.RawMessage) {
	var response struct {
		UserAgent string `json:"userAgent"`
	}
	_ = json.Unmarshal(raw, &response)
	s.capabilities = codexCapabilities(model, harnessVersionFromUserAgent(response.UserAgent), s.launchHash, s.config.Now())
}

// initializeClientName is the clientInfo.name sent in initialize. Codex
// 0.155.1 uses it as the product of the userAgent it returns.
const initializeClientName = "conduit"

// harnessVersionFromUserAgent extracts the bare Codex version from the
// initialize userAgent. Codex 0.155.1 sends "<client name>/<version> (<os>;
// <arch>) <terminal> (<client name>; <client version>)", e.g.
// "conduit/0.155.1 (Mac OS ...)". The product must be exactly this adapter's
// client name. Only the version is kept, matching the format the evidence
// tables use ("0.155.1"), like the Claude adapter's claude_code_version.
// Anything else yields "", which matches no evidence.
func harnessVersionFromUserAgent(userAgent string) string {
	product, _, _ := strings.Cut(userAgent, " ")
	version, ok := strings.CutPrefix(product, initializeClientName+"/")
	if !ok {
		return ""
	}
	if version == "" || version[0] < '0' || version[0] > '9' {
		return ""
	}
	for _, r := range version {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '.' || r == '-' || r == '+') {
			return ""
		}
	}
	return version
}

func (s *session) Events(_ context.Context, cursor provider.EventCursor) (provider.EventStream, error) {
	if cursor.AdapterCursor != "" {
		return nil, adaptererror.New(provider.OperationSubscribeEvents, provider.ErrorCapabilityUnsupported, provider.RemoteEffectNotSent, nil, "native replay is unsupported")
	}
	stream, err := s.broker.Subscribe()
	if err != nil {
		return nil, adaptererror.New(provider.OperationSubscribeEvents, provider.ErrorProtocolViolation, provider.RemoteEffectNotSent, err, "event subscription failed")
	}
	return stream, nil
}

func (s *session) ObserveState(ctx context.Context, request provider.ObserveStateRequest) (provider.SessionSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return provider.SessionSnapshot{}, adaptererror.Delivery(provider.OperationObserveState, "", false, err)
	}
	if err := s.checkSessionReference(provider.OperationObserveState, request.Session); err != nil {
		return provider.SessionSnapshot{}, err
	}
	var snapshot provider.SessionSnapshot
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		snapshot = provider.SessionSnapshot{
			Knowledge: provider.SnapshotPartial, SessionState: s.state,
			ActiveTurn: s.active, Native: provider.NativeIDs{Session: provider.Some(provider.NativeSessionID(s.nativeThread))},
		}
		return nil
	})
	snapshot.ObservedAt = s.config.Now()
	return snapshot, nil
}

func (s *session) StartTurn(ctx context.Context, request provider.StartTurnRequest) (provider.StartTurnResult, error) {
	if err := ctx.Err(); err != nil {
		return provider.StartTurnResult{}, adaptererror.Delivery(provider.OperationStartTurn, request.RequestID, false, err)
	}
	actual, err := negotiateResultContract(request.ResultContract)
	if err != nil {
		return provider.StartTurnResult{}, err
	}
	inputs, err := codexInputs(request.Input)
	if err != nil {
		return provider.StartTurnResult{}, err
	}
	var threadID string
	err = lockscope.WithMutexLock(&s.mu, func() error {
		release := request.ReleaseUnresolvedSteer
		decision := rules.DecideStartTurn(rules.StartTurnFacts{
			Closing: s.closing, TurnPending: s.turnPending, ActiveTurn: s.active.Present,
			SessionMatches:                request.Session == s.ref,
			AssignmentIdentityMatches:     request.Assignment.SameIdentity(s.assignment),
			SteerUnresolved:               s.steerPending != nil,
			ReleaseRequested:              release.Present,
			ReleaseMatchesUnresolvedSteer: release.Present && s.steerPending != nil && s.steerPending.request.MessageID == release.Value,
		})
		switch decision.Kind {
		case rules.StartTurnClosing:
			return adaptererror.New(provider.OperationStartTurn, provider.ErrorSessionLost, provider.RemoteEffectNotSent, nil, decision.Reason)
		case rules.StartTurnOccupied, rules.StartTurnReleaseNothingUnresolved, rules.StartTurnReleaseMismatch:
			return adaptererror.New(provider.OperationStartTurn, provider.ErrorStaleBinding, provider.RemoteEffectNotSent, nil, decision.Reason)
		case rules.StartTurnBindingDiffers:
			return adaptererror.New(provider.OperationStartTurn, provider.ErrorStaleBinding, provider.RemoteEffectNotSent, nil, decision.Reason)
		}
		s.turnPending = true
		threadID = s.nativeThread
		return nil
	})
	if err != nil {
		return provider.StartTurnResult{}, err
	}

	effort := strings.TrimSpace(s.model.Variant)
	if effort == "" || strings.EqualFold(effort, "default") {
		effort = string(s.config.Reasoning)
	}
	serviceTier := strings.ToLower(strings.TrimSpace(s.model.SpeedMode))
	switch serviceTier {
	case "", "standard", "off", "default":
		serviceTier = ""
	case "ultrafast":
		serviceTier = "fast"
	}
	params := struct {
		ThreadID     string          `json:"threadId"`
		Input        []nativeInput   `json:"input"`
		Model        string          `json:"model,omitempty"`
		Effort       string          `json:"effort,omitempty"`
		ServiceTier  string          `json:"serviceTier,omitempty"`
		OutputSchema json.RawMessage `json:"outputSchema,omitempty"`
	}{ThreadID: threadID, Input: inputs, Model: s.model.ModelID, Effort: effort, ServiceTier: serviceTier}
	if actual == provider.SchemaNative {
		params.OutputSchema = request.ResultContract.Schema
	}
	// The reply is committed on the reader goroutine so turn/started and item
	// notifications that immediately follow it correlate with the new turn.
	var committed turnStartCommit
	commit := func(reply rpcResponse) {
		if reply.err == nil {
			committed = s.commitTurnStart(request, actual, reply.result)
		}
	}
	late := func(reply rpcResponse) { s.reconcileLateTurn(request, reply, committed) }
	_, sent, callErr := s.rpc.callCommitting(ctx, "turn/start", params, commit, late)
	if callErr != nil {
		return provider.StartTurnResult{}, s.handleTurnStartDeliveryFailure(request, sent, callErr)
	}
	if !committed.done {
		return provider.StartTurnResult{}, adaptererror.New(provider.OperationStartTurn, provider.ErrorProtocolViolation, provider.RemoteEffectAccepted, nil, "turn/start reply was not committed")
	}
	if committed.err != nil {
		return provider.StartTurnResult{}, committed.err
	}
	return s.turnStartResult(request, actual, committed.turn), nil
}

type nativeInput struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
	Path string `json:"path,omitempty"`
}

const maxCodexInlineFileBytes = 64 * 1024

func codexInputs(parts []provider.InputPart) ([]nativeInput, error) {
	result := make([]nativeInput, 0, len(parts))
	for _, part := range parts {
		switch part.Kind {
		case provider.InputInstruction, provider.InputContext:
			result = append(result, nativeInput{Type: "text", Text: part.Text})
		case provider.InputArtifactRef:
			localPath := strings.TrimSpace(part.URI)
			if fileuri.Is(localPath) {
				path, ok := fileuri.ToPath(localPath)
				if !ok {
					return nil, adaptererror.New(provider.OperationStartTurn, provider.ErrorDeliveryRejected, provider.RemoteEffectNotSent, nil, "invalid attachment file URI")
				}
				localPath = path
			}
			if localPath == "" {
				return nil, adaptererror.New(provider.OperationStartTurn, provider.ErrorDeliveryRejected, provider.RemoteEffectNotSent, nil, "attachment path is empty")
			}
			mediaType := strings.ToLower(strings.TrimSpace(part.MediaType))
			if strings.HasPrefix(mediaType, "image/") {
				result = append(result, nativeInput{Type: "localImage", Path: localPath})
				continue
			}
			if f, err := os.Open(localPath); err == nil {
				raw, readErr := io.ReadAll(io.LimitReader(f, maxCodexInlineFileBytes+1))
				_ = f.Close()
				if readErr == nil && len(raw) > 0 && len(raw) <= maxCodexInlineFileBytes && utf8.Valid(raw) {
					result = append(result, nativeInput{
						Type: "text",
						Text: fmt.Sprintf("<<<CONDUIT_FILE path=%q media_type=%q>>>\n%s\n<<<END_CONDUIT_FILE>>>", localPath, mediaType, string(raw)),
					})
					continue
				}
			}
			result = append(result, nativeInput{
				Type: "text",
				Text: fmt.Sprintf("[Attached file: %s (media_type=%s)]", localPath, mediaType),
			})
		default:
			return nil, adaptererror.New(provider.OperationStartTurn, provider.ErrorCapabilityUnsupported, provider.RemoteEffectNotSent, nil, "only text instruction/context and file/image inputs are supported")
		}
	}
	return result, nil
}

// turnStartCommit is written by the reader goroutine before the reply reaches
// the waiting caller or late callback; both read it only after that handoff.
type turnStartCommit struct {
	done bool
	turn provider.TurnRef
	err  error
}

// commitTurnStart binds the native turn while the reader is positioned right
// after its reply. An invalid reply releases the reservation.
func (s *session) commitTurnStart(request provider.StartTurnRequest, actual provider.SchemaEnforcement, result json.RawMessage) turnStartCommit {
	var started struct {
		Turn struct {
			ID string `json:"id"`
		} `json:"turn"`
	}
	if err := json.Unmarshal(result, &started); err != nil || started.Turn.ID == "" {
		s.releaseTurnStartReservation()
		return turnStartCommit{done: true, err: adaptererror.New(provider.OperationStartTurn, provider.ErrorProtocolViolation, provider.RemoteEffectAccepted, err, "turn/start returned no turn ID")}
	}
	turn := provider.TurnRef{AdapterTurnID: provider.AdapterTurnID(started.Turn.ID)}
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.turnPending = false
		s.active = provider.Some(turn)
		// The usage baseline is captured in the same critical section in which
		// the turn becomes active, so no thread total is attributed to the
		// wrong side of the boundary. Each turn/start names the configured
		// model again, so a reroute of an earlier turn no longer applies.
		s.usage.beginTurn()
		s.reroutedModel = provider.None[provider.ModelSelection]()
		s.assignment = request.Assignment
		s.contract = provider.ResultContractNegotiation{Contract: request.ResultContract, Actual: actual}
		return nil
	})
	return turnStartCommit{done: true, turn: turn}
}

func (s *session) turnStartResult(request provider.StartTurnRequest, actual provider.SchemaEnforcement, turn provider.TurnRef) provider.StartTurnResult {
	var thread string
	_ = lockscope.WithMutexLock(&s.mu, func() error { thread = s.nativeThread; return nil })
	return provider.StartTurnResult{
		Turn: turn, Assignment: request.Assignment, TargetingStrength: provider.TargetNativeTurnID,
		ResultEnforcement: actual,
		Native:            provider.NativeIDs{Session: provider.Some(provider.NativeSessionID(thread)), Turn: provider.Some(provider.NativeTurnID(turn.AdapterTurnID))},
	}
}

// reconcileLateTurn reports the outcome of a start whose caller stopped
// waiting. A successful reply was already committed on the reader goroutine.
func (s *session) reconcileLateTurn(request provider.StartTurnRequest, reply rpcResponse, committed turnStartCommit) {
	if reply.err != nil {
		failure := classifyDeliveryFailure(provider.OperationStartTurn, request.RequestID, true, reply.err)
		if failure.NativeRejected {
			s.releaseTurnStartReservation()
			s.emit(provider.ProtocolWarningEvent{Code: "late_turn_start_rejected", Detail: provider.BoundedText{Text: "late turn/start response rejected"}})
			return
		}
		s.emit(provider.ProtocolWarningEvent{Code: "turn_start_delivery_unknown", Detail: provider.BoundedText{Text: "turn/start transport ended before reconciliation"}})
		return
	}
	if committed.err != nil {
		s.emit(provider.ProtocolWarningEvent{Code: "late_turn_start_invalid", Detail: provider.BoundedText{Text: "late turn/start response was invalid"}})
	}
}

func (s *session) AnswerQuestion(context.Context, provider.QuestionAnswer) (provider.DeliveryReceipt, error) {
	return provider.DeliveryReceipt{}, adaptererror.New(provider.OperationAnswerQuestion, provider.ErrorCapabilityUnknown, provider.RemoteEffectNotSent, nil, "question round-trip is not fixture-backed")
}

func (s *session) InterruptTurn(ctx context.Context, request provider.InterruptRequest) (provider.InterruptResult, error) {
	if err := ctx.Err(); err != nil {
		return provider.InterruptResult{}, adaptererror.Delivery(provider.OperationInterruptTurn, request.RequestID, false, err)
	}
	var threadID, turnID string
	err := lockscope.WithMutexLock(&s.mu, func() error {
		if request.Session != s.ref || !s.active.Present || s.active.Value != request.ExpectedActiveTurn || request.Assignment != s.assignment {
			return adaptererror.New(provider.OperationInterruptTurn, provider.ErrorStaleBinding, provider.RemoteEffectNotSent, nil, "interrupt target differs from active binding")
		}
		threadID = s.nativeThread
		turnID = string(s.active.Value.AdapterTurnID)
		return nil
	})
	if err != nil {
		return provider.InterruptResult{}, err
	}
	params := struct {
		ThreadID string `json:"threadId"`
		TurnID   string `json:"turnId"`
	}{ThreadID: threadID, TurnID: turnID}
	_, sent, err := s.rpc.call(ctx, "turn/interrupt", params, nil)
	if err != nil {
		return provider.InterruptResult{}, adaptererror.Delivery(provider.OperationInterruptTurn, request.RequestID, sent, err)
	}
	s.emit(provider.TurnStateEvent{Previous: provider.TurnActive, Current: provider.TurnInterruptRequested})
	return provider.InterruptResult{
		StopOutcome: provider.StopUnknown, ObservedUsability: provider.SessionUsabilityUnknown,
		Quiescence: provider.QuiescenceUnknown,
	}, nil
}

func (s *session) Close(ctx context.Context, request provider.CloseSessionRequest) (provider.CloseSessionResult, error) {
	if err := ctx.Err(); err != nil {
		return provider.CloseSessionResult{}, adaptererror.Delivery(provider.OperationCloseSession, request.RequestID, false, err)
	}
	var previous provider.SessionState
	err := lockscope.WithMutexLock(&s.mu, func() error {
		decision := rules.DecideClose(rules.CloseFacts{
			SessionMatches:         request.Session == s.ref,
			Closing:                s.closing,
			RequireQuiescent:       request.Policy == provider.CloseRequireQuiescent,
			ActiveOrUnresolvedWork: s.active.Present || s.turnPending || s.steerPending != nil,
			ExplicitDetach:         request.Policy == provider.CloseExplicitDetach,
		})
		switch decision.Kind {
		case rules.CloseSessionDiffers, rules.CloseWorkUnresolved:
			return adaptererror.New(provider.OperationCloseSession, provider.ErrorStaleBinding, provider.RemoteEffectNotSent, nil, decision.Reason)
		case rules.CloseAlreadyClosing:
			return adaptererror.New(provider.OperationCloseSession, provider.ErrorSessionLost, provider.RemoteEffectNotSent, nil, decision.Reason)
		case rules.CloseDetachUnsupported:
			return adaptererror.New(provider.OperationCloseSession, provider.ErrorCapabilityUnsupported, provider.RemoteEffectNotSent, nil, decision.Reason)
		}
		s.closing = true
		previous = s.state
		s.state = provider.SessionClosing
		return nil
	})
	if err != nil {
		return provider.CloseSessionResult{}, err
	}
	s.emit(provider.SessionStateEvent{Previous: previous, Current: provider.SessionClosing})
	_ = s.rpc.closeInput()
	_ = s.process.Interrupt()
	go s.terminateOwnedProcess()
	select {
	case <-s.closeDone:
		var result provider.CloseSessionResult
		_ = lockscope.WithMutexLock(&s.mu, func() error { result = s.closeResult; return nil })
		return result, nil
	case <-ctx.Done():
		return provider.CloseSessionResult{}, adaptererror.Delivery(provider.OperationCloseSession, request.RequestID, true, ctx.Err())
	}
}

func (s *session) terminateOwnedProcess() {
	reaped := false
	select {
	case <-s.exitDone:
		reaped = true
	case <-time.After(s.config.CloseGrace):
	}

	// A reaped root process is not proof that descendants in its owned process
	// group are gone. On supported platforms, always terminate the group. On
	// unsupported platforms, KillTree still terminates the root process only.
	termination := rules.DecideOwnedProcessTermination(reaped, s.process.TreeKillSupported())
	killAttempted := termination.Kind == rules.OwnedProcessKillRequired
	var killErr error
	if killAttempted {
		killErr = s.closeKillOutcome(s.process.KillTree())
	}
	if !reaped {
		select {
		case <-s.exitDone:
			reaped = true
		case <-time.After(s.config.CloseGrace):
		}
	}
	// Close is the last signaller: Finalize runs unconditionally (it owns the
	// eventual release even when this bounded wait ends first), and only it,
	// not Wait, establishes the reap.
	released := processruntime.FinalizeWithin(s.process, s.config.CloseGrace) == nil
	reaped = reaped && released

	result := provider.CloseSessionResult{HandleClosed: true, ExecutionState: provider.ExecutionUnknown}
	// Preserve the original evidence-read and cause-check short circuit order.
	treeKillSupported := reaped && s.process.TreeKillSupported()
	killConfirmed := treeKillSupported && killAttempted && processruntime.KillConfirmed(killErr)
	quiescence := rules.DecideQuiescence(rules.QuiescenceFacts{
		RootReaped:        reaped,
		TreeKillSupported: treeKillSupported,
		KillAttempted:     killAttempted,
		KillConfirmed:     killConfirmed,
	})
	if quiescence.Kind == rules.QuiescenceConfirmed {
		result.ExecutionState = provider.ExecutionNone
		result.ResourcesReleased = true
	}
	var previous provider.SessionState
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		previous = s.state
		s.state = provider.SessionClosed
		s.active = provider.None[provider.TurnRef]()
		s.closeResult = result
		return nil
	})
	s.emit(provider.SessionStateEvent{Previous: previous, Current: provider.SessionClosed})
	s.broker.Finish(nil)
	s.closeOnce.Do(func() { close(s.closeDone) })
}

// abortOpen hands the App Server of a failed open to one retained cleanup
// owner (stdin close, group kill, pipe close, root reap and reader drain) and
// waits for it within what remains of the caller's context, at most
// CloseGrace. It returns cause with any cleanup failure joined; when the wait
// ends first, the joined CleanupPendingError keeps the owner observable.
func (s *session) abortOpen(ctx context.Context, cause error) error {
	_ = lockscope.WithMutexLock(&s.mu, func() error { s.closing = true; return nil })
	// A loss path that already killed and ended signalling hands its kill
	// outcome to the owner, whose own kill finalization then refuses.
	var options []processruntime.CleanupOption
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if s.lossKilled {
			options = append(options, processruntime.WithPriorKill(s.lossKillErr))
		}
		return nil
	})
	owner := processruntime.NewCleanupOwnerWithDrain(s.process, s.rpc.readersDone, options...)
	owner.BeginCleanup()
	waitCtx, cancel := context.WithTimeout(ctx, s.config.CloseGrace)
	defer cancel()
	state, waitErr := owner.Await(waitCtx)
	s.broker.Finish(io.EOF)
	if waitErr != nil {
		return withCleanupFailure(cause, &CleanupPendingError{Owner: owner, Cause: waitErr})
	}
	return withCleanupFailure(cause, errors.Join(state.TreeTerminationErr, state.PipeCloseErr, state.StdinCloseErr, state.RootResult.ReleaseErr))
}

// CleanupPendingError reports that an aborted open returned before its owned
// App Server was fully cleaned up. Owner keeps the cleanup observable: Done
// closes on completion and Latest reports its state. Cause is the ended wait.
type CleanupPendingError struct {
	Owner *processruntime.CleanupOwner
	Cause error
}

func (e *CleanupPendingError) Error() string { return "owned App Server cleanup is still pending" }
func (e *CleanupPendingError) Unwrap() error { return e.Cause }

// withCleanupFailure joins a cleanup failure into the open failure's cause
// while keeping the open failure's public classification.
func withCleanupFailure(cause, cleanup error) error {
	if cleanup == nil {
		return cause
	}
	var providerErr *provider.ProviderError
	if errors.As(cause, &providerErr) {
		joined := *providerErr
		joined.Cause = errors.Join(providerErr.Cause, cleanup)
		return &joined
	}
	return errors.Join(cause, cleanup)
}

// observeProcessExit reacts to the App Server root's exit as soon as it is
// reaped, even while a descendant still holds stdout or stderr open
// (process.Wait would block on those pipes). Group termination and stream
// finalization are separate: an unexpected exit kills the group at once,
// which ends the pipes; the loss is published only after the reader routed
// every line it already received (turn/completed, usage, a final answer),
// bounded by CloseGrace, so it follows those events. The full Wait result is
// recorded and exitDone closes once Wait returned.
func (s *session) observeProcessExit() {
	rootExited, rootResult := processruntime.ObserveRootExit(s.process)
	<-rootExited
	closing := false
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.rootExited = true
		closing = s.closing
		return nil
	})
	if !closing {
		s.killOnLoss()
		timer := time.NewTimer(s.config.CloseGrace)
		select {
		case <-s.rpc.routed:
		case <-timer.C:
		}
		timer.Stop()
	}
	var loss sessionLoss
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		loss = s.markLostLocked()
		return nil
	})
	s.handleUnexpectedStop(loss, "app_server_process_exit",
		adaptererror.New(provider.OperationReceiveEvent, provider.ErrorSessionLost, provider.RemoteEffectUnknown, rootResult().Err, "App Server process exited"))
	// An unexpected exit ends signalling with the loss kill: finalization is
	// registered now, independently of Wait, which a descendant outside the
	// group can block. Close or a failed open finalizes what it shuts down.
	if !loss.closing {
		processruntime.RequestFinalize(s.process)
	}
	result := s.process.Wait()
	s.exitOnce.Do(func() {
		_ = lockscope.WithMutexLock(&s.mu, func() error {
			s.exitResult = result
			return nil
		})
		close(s.exitDone)
	})
}

// handleTransportClosed reports a stopped JSON-RPC transport (reader EOF or
// error such as an oversized line, or a failed write). The adapter can no longer
// observe or control the App Server, so the session is lost and the owned
// process is terminated instead of silently blocking on a full stdout pipe.
// After a root exit, observeProcessExit owns the loss publication.
func (s *session) handleTransportClosed(cause error) {
	var loss sessionLoss
	rootExited := false
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		rootExited = s.rootExited
		if !rootExited {
			loss = s.markLostLocked()
		}
		return nil
	})
	if rootExited {
		return
	}
	s.handleUnexpectedStop(loss, "app_server_transport_closed",
		adaptererror.New(provider.OperationReceiveEvent, provider.ErrorSessionLost, provider.RemoteEffectUnknown, cause, "App Server transport closed"))
}

// sessionLoss is the outcome of markLostLocked: whether this caller performed
// the state transition and whether Close or a failed open owns cleanup.
type sessionLoss struct {
	published bool
	previous  provider.SessionState
	closing   bool
}

// markLostLocked moves an open session to SessionLost once; s.mu must be held.
// A closing session is not marked lost: its close or abort owns the outcome.
func (s *session) markLostLocked() sessionLoss {
	loss := sessionLoss{closing: s.closing}
	if s.closing || s.state == provider.SessionLost {
		return loss
	}
	loss.previous = s.state
	s.state = provider.SessionLost
	loss.published = true
	return loss
}

// handleUnexpectedStop is the single cleanup owner for an unexpected App
// Server exit and a transport failure, whichever is observed first. State
// publication is deduplicated by markLostLocked; the group kill is a separate
// obligation that runs once, because a root that exited on its own does not
// prove that its descendants are gone.
func (s *session) handleUnexpectedStop(loss sessionLoss, nativeStatus string, terminal error) {
	if loss.published {
		s.emit(provider.SessionStateEvent{Previous: loss.previous, Current: provider.SessionLost, NativeStatus: nativeStatus})
		s.broker.Finish(terminal)
	}
	if !loss.closing {
		s.killOnLoss()
	}
}

func (s *session) emit(body provider.EventBody) {
	s.emitEvent(func(_ eventBinding) (provider.EventBody, bool) { return body, true })
}

// emitEvent serializes all event construction/publication. The mandatory body
// builder and envelope consume one immutable binding snapshot, never two reads.
func (s *session) emitEvent(buildBody func(eventBinding) (provider.EventBody, bool)) {
	var idErr error
	err := lockscope.WithMutexLock(&s.eventMu, func() error {
		binding := s.snapshotEventBinding()
		body, publish := buildBody(binding)
		if !publish {
			return nil
		}
		var eventID string
		eventID, idErr = s.config.NewID("codex-event")
		if idErr != nil {
			return idErr
		}
		s.eventSeq++
		envelope := provider.EventEnvelope{
			EventID: provider.EventID(eventID), Session: s.ref,
			Turn: binding.Turn, Assignment: binding.Assignment, AdapterSeq: s.eventSeq,
			Native: binding.Native, ObservedAt: s.config.Now(),
		}
		event, err := provider.NewProviderEvent(envelope, body)
		if err != nil {
			return err
		}
		return s.broker.Publish(event)
	})
	if idErr != nil {
		s.handleEventIDFailure(idErr)
		return
	}
	if err != nil {
		_ = s.process.KillTree()
	}
}

// handleEventIDFailure marks the local observation session lost, ends its event
// stream and stops the owned process after all event/session locks are released.
func (s *session) handleEventIDFailure(cause error) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if !s.closing {
			s.state = provider.SessionLost
		}
		return nil
	})
	s.broker.Finish(adaptererror.New(provider.OperationReceiveEvent, provider.ErrorProtocolViolation, provider.RemoteEffectUnknown, cause, "could not allocate event ID"))
	_ = s.process.KillTree()
}

func optionalAssignment(assignment provider.AssignmentRef, unresolved bool) provider.Optional[provider.AssignmentRef] {
	if unresolved {
		return provider.None[provider.AssignmentRef]()
	}
	return provider.Some(assignment)
}

var _ provider.Session = (*session)(nil)

// handleTurnStartDeliveryFailure clears a proven rejection/unsent start. A sent
// transport failure retains the pending start for late native reconciliation.
func (s *session) handleTurnStartDeliveryFailure(request provider.StartTurnRequest, sent bool, cause error) error {
	failure := classifyDeliveryFailure(provider.OperationStartTurn, request.RequestID, sent, cause)
	if failure.NativeRejected || !sent {
		s.releaseTurnStartReservation()
	}
	return failure.Err
}

func (s *session) releaseTurnStartReservation() {
	_ = lockscope.WithMutexLock(&s.mu, func() error { s.turnPending = false; return nil })
}

// killOnLoss sends the single group kill after an unexpected stop and records
// its outcome for Close's termination accounting.
func (s *session) killOnLoss() {
	s.lossKillOnce.Do(func() {
		err := s.process.KillTree()
		_ = lockscope.WithMutexLock(&s.mu, func() error {
			s.lossKilled = true
			s.lossKillErr = err
			return nil
		})
	})
}

// closeKillOutcome is the termination evidence of Close's kill. When
// finalization refused it (the loss path ended signalling first), the loss
// kill's own outcome stands; a refusal without one confirms nothing.
func (s *session) closeKillOutcome(killErr error) error {
	if !errors.Is(killErr, processruntime.ErrSignalsFinalized) {
		return killErr
	}
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if s.lossKilled {
			killErr = s.lossKillErr
		}
		return nil
	})
	return killErr
}
