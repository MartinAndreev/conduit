package plugins

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	domain "github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/plugins/rules"
	"github.com/MartinAndreev/conduit/internal/pluginsinfra"
)

const (
	maxProjectFileBytes  = 32 << 20
	maxProjectReads      = 4
	maxRunningPanelCalls = 32
	panelCallsPerSecond  = 50
	panelCallBurst       = 200
	maxCallIDLength      = 64
)

// callBudget refills with time and pays for the calls of one session.
type callBudget struct {
	left float64
	at   time.Time
}

func newCallBudget(now time.Time) callBudget { return callBudget{left: panelCallBurst, at: now} }

func (b *callBudget) spend(now time.Time) bool {
	b.left = min(panelCallBurst, b.left+max(0, now.Sub(b.at).Seconds())*panelCallsPerSecond)
	b.at = now
	if b.left < 1 {
		return false
	}
	b.left--
	return true
}

type fileReadParams struct {
	Path     string `json:"path"`
	Encoding string `json:"encoding"`
}

type FileReadResult struct {
	Content string `json:"content"`
	Size    int    `json:"size"`
}

type backendCallParams struct {
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	CallID string          `json:"call_id"`
}

type storageParams struct {
	Key   string          `json:"key"`
	Value json.RawMessage `json:"value"`
}

type StorageGetResult struct {
	Value json.RawMessage `json:"value"`
}

// CallPanel runs a command that the daemon handles for a panel.
func (s *Service) CallPanel(ctx context.Context, pluginID, sessionID string, command domain.PanelCommand, params json.RawMessage) (any, error) {
	session, err := s.enterPanelCall(pluginID, sessionID)
	if err != nil {
		return nil, err
	}
	defer s.leavePanelCall(session)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(session.ctx, cancel)()

	result, err := s.runPanelCommand(ctx, cancel, session, command, params)
	if session.ctx.Err() != nil {
		return nil, panelError(PanelSessionEnded, "the panel session has ended")
	}
	return result, err
}

func (s *Service) runPanelCommand(ctx context.Context, cancel context.CancelFunc, session *panelSession, command domain.PanelCommand, params json.RawMessage) (any, error) {
	switch command {
	case domain.CommandFilesRead:
		return panelStep(params, func(p fileReadParams) (any, error) { return s.readForPanel(ctx, session, p) })
	case domain.CommandBackendCall:
		return panelStep(params, func(p backendCallParams) (any, error) { return s.callBackendForPanel(ctx, cancel, session, p) })
	case domain.CommandBackendCancel:
		return panelStep(params, func(p backendCallParams) (any, error) { return nil, s.cancelBackendForPanel(session, p.CallID) })
	case domain.CommandStorageGet:
		return panelStep(params, func(p storageParams) (any, error) {
			value, err := s.readStorage(session, p.Key)
			return StorageGetResult{Value: value}, err
		})
	case domain.CommandStorageSet:
		return panelStep(params, func(p storageParams) (any, error) { return nil, s.writeStorage(session, p) })
	}
	return nil, panelError(PanelUnknownCommand, "%q is not a command of the daemon", command)
}

func panelStep[P any](raw json.RawMessage, step func(P) (any, error)) (any, error) {
	var params P
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &params); err != nil {
			return nil, panelError(PanelInvalidRequest, "the parameters have the wrong form")
		}
	}
	return step(params)
}

// CheckPanel says whether a panel may use a command that the app handles.
func (s *Service) CheckPanel(pluginID, sessionID string, command domain.PanelCommand) error {
	session, err := s.enterPanelCall(pluginID, sessionID)
	if err != nil {
		return err
	}
	defer s.leavePanelCall(session)
	if command != domain.CommandClipboardWrite && command != domain.CommandChatCompose {
		return panelError(PanelUnknownCommand, "%q is not a command to check", command)
	}
	return session.allow(rules.PanelCommandFacts{Command: command})
}

func (s *Service) enterPanelCall(pluginID, sessionID string) (*panelSession, error) {
	var session *panelSession
	err := lockscope.WithMutexLock(&s.mu, func() error {
		found := s.panelSessions[sessionID]
		if found != nil && found.pluginID != pluginID {
			found = nil
		}
		var err error
		if session, err = s.livePanelLocked(found); err != nil {
			return err
		}
		if session.running >= maxRunningPanelCalls || !session.budget.spend(s.now()) {
			return panelError(PanelRateLimited, "too many calls in a short time")
		}
		session.running++
		return nil
	})
	return session, err
}

func (s *Service) leavePanelCall(session *panelSession) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		session.running--
		return nil
	})
}

// allow fills in the rights of the session and applies the rule.
func (session *panelSession) allow(facts rules.PanelCommandFacts) error {
	facts.Permissions = session.manifest.Permissions
	facts.HasProject = session.root != ""
	facts.OpenedFile = session.openedFile
	if session.manifest.Backend != nil {
		facts.Methods = session.manifest.Backend.Methods
	}
	decision := rules.DecidePanelCommand(facts)
	switch decision.Kind {
	case rules.PanelCommandAllowed:
		return nil
	case rules.PanelCommandNotPermitted:
		return panelError(PanelPermissionDenied, "%s", decision.Reason)
	case rules.PanelCommandNotDeclared:
		return panelError(PanelMethodNotDeclared, "%s", decision.Reason)
	case rules.PanelCommandNeedsAProject:
		return panelError(PanelNoProject, "%s", decision.Reason)
	default:
		return panelError(PanelUnknownCommand, "%s", decision.Reason)
	}
}

func (s *Service) readForPanel(ctx context.Context, session *panelSession, params fileReadParams) (any, error) {
	if params.Encoding != "" && params.Encoding != "utf8" && params.Encoding != "base64" {
		return nil, panelError(PanelInvalidRequest, "encoding is utf8 or base64")
	}
	if err := session.allow(rules.PanelCommandFacts{Command: domain.CommandFilesRead, Path: params.Path}); err != nil {
		return nil, err
	}
	select {
	case s.projectReads <- struct{}{}:
		defer func() { <-s.projectReads }()
	case <-ctx.Done():
		return nil, panelError(PanelCancelled, "the call was cancelled")
	}
	raw, err := pluginsinfra.ReadProjectFile(ctx, session.root, params.Path, maxProjectFileBytes)
	switch {
	case errors.Is(err, pluginsinfra.ErrProjectFileInvalid):
		return nil, panelError(PanelInvalidRequest, "%v", err)
	case errors.Is(err, pluginsinfra.ErrProjectFileProtected):
		return nil, panelError(PanelFileProtected, "%v", err)
	case errors.Is(err, pluginsinfra.ErrProjectFileMissing):
		return nil, panelError(PanelFileNotFound, "%v", err)
	case errors.Is(err, pluginsinfra.ErrProjectFileTooLarge):
		return nil, panelError(PanelTooLarge, "%v", err)
	case err != nil:
		return nil, panelError(PanelInternal, "%v", err)
	}
	if params.Encoding == "base64" {
		return FileReadResult{Content: base64.StdEncoding.EncodeToString(raw), Size: len(raw)}, nil
	}
	if !utf8.Valid(raw) {
		return nil, panelError(PanelFileNotText, "the file is not UTF-8 text; read it with the encoding base64")
	}
	return FileReadResult{Content: string(raw), Size: len(raw)}, nil
}

func (s *Service) callBackendForPanel(ctx context.Context, cancel context.CancelFunc, session *panelSession, params backendCallParams) (any, error) {
	if err := session.allow(rules.PanelCommandFacts{Command: domain.CommandBackendCall, Method: params.Method}); err != nil {
		return nil, err
	}
	if len(params.CallID) > maxCallIDLength {
		return nil, panelError(PanelInvalidRequest, "call_id is too long")
	}
	if params.CallID != "" {
		if err := s.rememberBackendCall(session, params.CallID, cancel); err != nil {
			return nil, err
		}
		defer s.forgetBackendCall(session, params.CallID)
	}
	methods := session.manifest.Backend.Methods
	method := methods[slices.IndexFunc(methods, func(m domain.MethodSpec) bool { return m.Name == params.Method })]
	if method.TimeoutMS > 0 {
		var stop context.CancelFunc
		ctx, stop = context.WithTimeout(ctx, time.Duration(method.TimeoutMS)*time.Millisecond)
		defer stop()
	}
	host, err := s.hostOf(session.pluginID)
	if err != nil {
		return nil, panelError(PanelBackendUnavailable, "the backend of the plugin is not running")
	}
	var result json.RawMessage
	err = host.Call(ctx, method.Name, params.Params, &result)
	switch {
	case err == nil:
		return result, nil
	case errors.Is(err, context.DeadlineExceeded):
		return nil, panelError(PanelTimedOut, "%s took too long", method.Name)
	case errors.Is(err, context.Canceled):
		return nil, panelError(PanelCancelled, "the call was cancelled")
	case errors.Is(err, domain.ErrPluginNotRunning), errors.Is(err, domain.ErrPluginCrashed):
		return nil, panelError(PanelBackendUnavailable, "the backend of the plugin is not running")
	}
	return nil, panelError(PanelBackendFailed, "%v", err)
}

func (s *Service) rememberBackendCall(session *panelSession, callID string, cancel context.CancelFunc) error {
	return lockscope.WithMutexLock(&s.mu, func() error {
		if _, taken := session.backends[callID]; taken {
			return panelError(PanelInvalidRequest, "call_id is already in use")
		}
		session.backends[callID] = cancel
		return nil
	})
}

func (s *Service) forgetBackendCall(session *panelSession, callID string) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		delete(session.backends, callID)
		return nil
	})
}

func (s *Service) cancelBackendForPanel(session *panelSession, callID string) error {
	return lockscope.WithMutexLock(&s.mu, func() error {
		if cancel, ok := session.backends[callID]; ok {
			cancel()
		}
		return nil
	})
}

func (s *Service) readStorage(session *panelSession, key string) (json.RawMessage, error) {
	if s.storage == nil {
		return nil, panelError(PanelStorageUnavailable, "there is no place for plugin data")
	}
	value, err := s.storage.Get(session.pluginID, key)
	return value, storageError(err)
}

func (s *Service) writeStorage(session *panelSession, params storageParams) error {
	if s.storage == nil {
		return panelError(PanelStorageUnavailable, "there is no place for plugin data")
	}
	return storageError(s.storage.Set(session.pluginID, params.Key, params.Value))
}

func storageError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, pluginsinfra.ErrStorageLimit):
		return panelError(PanelTooLarge, "%v", err)
	}
	return panelError(PanelStorageUnavailable, "%v", err)
}
