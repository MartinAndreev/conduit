package plugins

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	domain "github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/plugins/rules"
	"github.com/MartinAndreev/conduit/internal/pluginsinfra"
	"github.com/MartinAndreev/conduit/internal/pluginsinfra/panelbundle"
)

const (
	// Windows that close without a word leave sessions behind, so the oldest
	// ones give way instead of blocking new ones.
	maxPanelSessions          = 128
	maxPanelSessionsPerPlugin = 32
	maxPanelAssetBytes        = 64 << 20
	maxCachedBundles          = 16
)

type PanelErrorCode string

const (
	PanelSessionEnded       PanelErrorCode = "session_ended"
	PanelNotFound           PanelErrorCode = "panel_not_found"
	PanelPluginDisabled     PanelErrorCode = "plugin_disabled"
	PanelInvalidRequest     PanelErrorCode = "invalid_request"
	PanelUnknownCommand     PanelErrorCode = "unknown_command"
	PanelPermissionDenied   PanelErrorCode = "permission_denied"
	PanelMethodNotDeclared  PanelErrorCode = "method_not_declared"
	PanelNoProject          PanelErrorCode = "no_project"
	PanelFileProtected      PanelErrorCode = "file_protected"
	PanelFileNotFound       PanelErrorCode = "file_not_found"
	PanelFileNotText        PanelErrorCode = "file_not_text"
	PanelFileTypeRefused    PanelErrorCode = "file_type_refused"
	PanelTooLarge           PanelErrorCode = "too_large"
	PanelRateLimited        PanelErrorCode = "rate_limited"
	PanelStorageUnavailable PanelErrorCode = "storage_unavailable"
	PanelBackendUnavailable PanelErrorCode = "backend_unavailable"
	PanelBackendFailed      PanelErrorCode = "backend_error"
	PanelCancelled          PanelErrorCode = "cancelled"
	PanelTimedOut           PanelErrorCode = "timeout"
	PanelInternal           PanelErrorCode = "internal_error"
)

// PanelError is an answer for a panel. Authors handle the code.
type PanelError struct {
	Code    PanelErrorCode
	Message string
}

func (e *PanelError) Error() string { return e.Message }

func panelError(code PanelErrorCode, format string, args ...any) *PanelError {
	return &PanelError{Code: code, Message: fmt.Sprintf(format, args...)}
}

// panelSession is one open panel. Its own files stay those of one content hash
// until it ends. Service.mu guards the fields that change.
type panelSession struct {
	id         string
	ticketHash [sha256.Size]byte
	pluginID   string
	manifest   domain.Manifest
	view       domain.PanelView
	files      *pluginsinfra.PluginFiles
	root       string
	openedFile string
	openedAt   time.Time
	ctx        context.Context
	end        context.CancelFunc

	loaded   bool
	usedAt   time.Time
	running  int
	budget   callBudget
	backends map[string]context.CancelFunc
}

// OpenPanelRequest asks for a session. Root is the folder that the caller
// resolved from ProjectID and WorktreeID. Path is the file a human opened.
type OpenPanelRequest struct {
	PluginID   string
	PanelID    string
	RendererID string
	ProjectID  string
	WorktreeID string
	Root       string
	Path       string
}

// OpenedPanel holds the only copy of the ticket.
type OpenedPanel struct {
	SessionID   string
	Ticket      string
	Page        string
	ExpiresAt   time.Time
	Kind        domain.PanelKind
	Methods     []domain.MethodSpec
	Permissions []domain.Permission
}

// OpenPanel starts a session for a plugin that is on and approved with exactly
// the files that are in its folder now.
func (s *Service) OpenPanel(ctx context.Context, req OpenPanelRequest) (OpenedPanel, error) {
	item, files, err := s.checkedFiles(ctx, req.PluginID)
	if err != nil {
		return OpenedPanel{}, err
	}
	view, found := item.Manifest.FindView(req.PanelID, req.RendererID)
	if !found {
		return OpenedPanel{}, panelError(PanelNotFound, "the plugin has no such panel")
	}
	switch decision := rules.DecidePanelOpen(rules.PanelOpenFacts{
		View: view, ProjectID: req.ProjectID, WorktreeID: req.WorktreeID, OpenedFile: req.Path,
	}); decision.Kind {
	case rules.PanelOpenInvalid:
		return OpenedPanel{}, panelError(PanelInvalidRequest, "%s", decision.Reason)
	case rules.PanelOpenProtected:
		return OpenedPanel{}, panelError(PanelFileProtected, "%s", decision.Reason)
	case rules.PanelOpenWrongType:
		return OpenedPanel{}, panelError(PanelFileTypeRefused, "%s", decision.Reason)
	}

	ticket := randomToken()
	now := s.now()
	session := &panelSession{
		id: randomToken(), ticketHash: sha256.Sum256([]byte(ticket)), pluginID: req.PluginID, manifest: item.Manifest, view: view,
		files: files, root: req.Root, openedFile: req.Path, openedAt: now, usedAt: now,
		budget: newCallBudget(now), backends: map[string]context.CancelFunc{},
	}
	session.ctx, session.end = context.WithCancel(s.ctx)
	if err := lockscope.WithMutexLock(&s.mu, func() error {
		if decision := s.decidePanelLocked(session); decision.Kind != rules.PanelSessionLive {
			return panelError(PanelSessionEnded, "%s", decision.Reason)
		}
		s.endPanelsLocked()
		s.makeRoomForPanelLocked(req.PluginID)
		s.panelSessions[session.id] = session
		return nil
	}); err != nil {
		session.end()
		return OpenedPanel{}, err
	}

	page := panelbundle.EntryAddress(view.Entry)
	if view.Kind == domain.PanelComponents {
		page = panelbundle.FramePage
	}
	out := OpenedPanel{
		SessionID: session.id, Ticket: ticket, Page: page, ExpiresAt: now.Add(rules.PanelTicketLifetime), Kind: view.Kind,
		Methods: []domain.MethodSpec{}, Permissions: append([]domain.Permission{}, item.Manifest.Permissions...),
	}
	if item.Manifest.Backend != nil {
		out.Methods = append(out.Methods, item.Manifest.Backend.Methods...)
	}
	return out, nil
}

// checkedFiles reads the folder of a plugin again and lets the approval rules
// decide about what is there now.
func (s *Service) checkedFiles(ctx context.Context, pluginID string) (pluginsinfra.DiscoveredPlugin, *pluginsinfra.PluginFiles, error) {
	fail := func(err error) (pluginsinfra.DiscoveredPlugin, *pluginsinfra.PluginFiles, error) {
		return pluginsinfra.DiscoveredPlugin{}, nil, err
	}
	current, err := s.find(pluginID)
	if err != nil {
		return fail(err)
	}
	if current.Source == domain.SourceBuiltin {
		return fail(panelError(PanelNotFound, "the plugin has no panels"))
	}
	if err := s.usable(pluginID); err != nil {
		return fail(err)
	}
	item, files, err := pluginsinfra.LoadPluginFiles(ctx, current.BaseDir, current.Source)
	if err != nil {
		return fail(err)
	}
	if item.Manifest.ID != pluginID {
		return fail(fmt.Errorf("%w: %s is now %s", ErrPluginChanged, pluginID, item.Manifest.ID))
	}
	var change hostChange
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if mp, ok := s.plugins[pluginID]; ok && mp.discovered.BaseDir == item.BaseDir {
			change = s.applyLocked(item)
		}
		return nil
	})
	s.stopReplaced(ctx, change)
	s.saveWithdrawals()
	if change.start {
		s.startDiscovered(ctx, pluginID)
	}
	if err := s.usable(pluginID); err != nil {
		if errors.Is(err, ErrPluginUntrusted) {
			s.emit("plugin.updated", pluginID, "approval_required")
		}
		return fail(err)
	}
	return item, files, nil
}

func (s *Service) usable(pluginID string) error {
	return lockscope.WithMutexLock(&s.mu, func() error {
		mp, ok := s.plugins[pluginID]
		switch {
		case !ok:
			return fmt.Errorf("%w: %s", ErrPluginNotFound, pluginID)
		case !mp.decision.MayRun():
			return fmt.Errorf("%w: %s", ErrPluginUntrusted, pluginID)
		case !mp.enabled:
			return panelError(PanelPluginDisabled, "the plugin is turned off")
		}
		return nil
	})
}

func (s *Service) decidePanelLocked(session *panelSession) rules.PanelSessionDecision {
	now := s.now()
	facts := rules.PanelSessionFacts{Loaded: session.loaded, SinceOpened: now.Sub(session.openedAt), SinceUsed: now.Sub(session.usedAt)}
	if mp, ok := s.plugins[session.pluginID]; ok {
		facts.PluginKnown = true
		facts.PluginEnabled = mp.enabled
		facts.PluginMayRun = mp.decision.MayRun()
		facts.SameContent = mp.discovered.ContentHash == session.files.ContentHash()
	}
	return rules.DecidePanelSession(facts)
}

// endPanelsLocked runs after every change of a plugin and ends the sessions
// that must not go on. An ended session never comes back.
func (s *Service) endPanelsLocked() {
	for _, session := range s.panelSessions {
		if s.decidePanelLocked(session).Kind != rules.PanelSessionLive {
			s.endPanelLocked(session)
		}
	}
}

func (s *Service) endPanelLocked(session *panelSession) {
	delete(s.panelSessions, session.id)
	session.end()
}

func (s *Service) makeRoomForPanelLocked(pluginID string) {
	var all, same []*panelSession
	for _, session := range s.panelSessions {
		all = append(all, session)
		if session.pluginID == pluginID {
			same = append(same, session)
		}
	}
	oldest := func(sessions []*panelSession) *panelSession {
		return slices.MinFunc(sessions, func(a, b *panelSession) int { return a.usedAt.Compare(b.usedAt) })
	}
	switch {
	case len(same) >= maxPanelSessionsPerPlugin:
		s.endPanelLocked(oldest(same))
	case len(all) >= maxPanelSessions:
		s.endPanelLocked(oldest(all))
	}
}

// ClosePanel ends a session. Closing one that already ended is fine.
func (s *Service) ClosePanel(pluginID, sessionID string) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if session, ok := s.panelSessions[sessionID]; ok && session.pluginID == pluginID {
			s.endPanelLocked(session)
		}
		return nil
	})
}

// livePanelLocked returns the session if its plugin may still be used.
func (s *Service) livePanelLocked(session *panelSession) (*panelSession, error) {
	if session == nil {
		return nil, panelError(PanelSessionEnded, "the panel session has ended")
	}
	if decision := s.decidePanelLocked(session); decision.Kind != rules.PanelSessionLive {
		s.endPanelLocked(session)
		return nil, panelError(PanelSessionEnded, "%s", decision.Reason)
	}
	session.usedAt = s.now()
	return session, nil
}

// PanelPlace is the address where the browser sees the files of a session.
// BasePath ends with a slash.
type PanelPlace struct {
	Host     string
	BasePath string
}

// PanelAsset is one file for the browser. Policy is its Content-Security-Policy.
type PanelAsset struct {
	Name    string
	Content []byte
	Policy  string
}

// PanelAsset returns a file for the holder of a ticket.
func (s *Service) PanelAsset(ticket, name string, place PanelPlace) (PanelAsset, error) {
	var session *panelSession
	if err := lockscope.WithMutexLock(&s.mu, func() error {
		hash := sha256.Sum256([]byte(ticket))
		for _, candidate := range s.panelSessions {
			if candidate.ticketHash == hash {
				session = candidate
			}
		}
		var err error
		if session, err = s.livePanelLocked(session); err != nil {
			return err
		}
		session.loaded = true
		return nil
	}); err != nil {
		return PanelAsset{}, err
	}

	nonce := panelbundle.NewNonce()
	if session.view.Kind == domain.PanelComponents {
		return s.panelFrame(session, name, nonce)
	}
	policy, err := panelbundle.PagePolicy(panelbundle.PagePlugin, nonce, place.Host, place.BasePath)
	if err != nil {
		return PanelAsset{}, panelError(PanelInvalidRequest, "%v", err)
	}
	asset := PanelAsset{Name: name, Policy: policy}
	if name == panelbundle.HTMLRuntime {
		asset.Content, asset.Policy = panelbundle.HTMLRuntimeModule(), panelbundle.StaticPolicy
		return asset, nil
	}
	if name == panelbundle.EntryAddress(session.view.Entry) {
		name = session.view.Entry
	}
	content, err := s.panelFile(session, name)
	if err != nil {
		return PanelAsset{}, err
	}
	if !panelbundle.IsPage(name) {
		asset.Policy = panelbundle.StaticPolicy
	}
	asset.Content = panelbundle.PrepareAsset(name, content, place.BasePath, nonce)
	return asset, nil
}

func (s *Service) panelFrame(session *panelSession, name, nonce string) (PanelAsset, error) {
	if name != panelbundle.FramePage {
		return PanelAsset{}, panelError(PanelFileNotFound, "no such file")
	}
	policy, err := panelbundle.PagePolicy(panelbundle.PageFrame, nonce, "", "")
	if err != nil {
		return PanelAsset{}, err
	}
	bundle := s.panelBundles.get(session.files, session.view.Entry)
	if bundle.Stale {
		s.endPanel(session)
	}
	return PanelAsset{Name: name, Content: panelbundle.Frame(bundle, nonce), Policy: policy}, nil
}

func (s *Service) panelFile(session *panelSession, name string) ([]byte, error) {
	missing := panelError(PanelFileNotFound, "no such file")
	found, ok := session.files.Resolve(name)
	if !ok {
		return nil, missing
	}
	for _, candidate := range []string{name, found} {
		if rules.DecidePanelAsset(candidate).Kind != rules.PanelAssetAllowed {
			return nil, missing
		}
	}
	content, err := session.files.Read(found, maxPanelAssetBytes)
	switch {
	case errors.Is(err, pluginsinfra.ErrPluginFileChanged):
		s.endPanel(session)
		return nil, panelError(PanelSessionEnded, "the plugin has new files")
	case errors.Is(err, pluginsinfra.ErrPluginFileTooLarge):
		return nil, panelError(PanelTooLarge, "the file is over %d MB", maxPanelAssetBytes>>20)
	case err != nil:
		return nil, missing
	}
	return content, nil
}

func (s *Service) endPanel(session *panelSession) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.endPanelLocked(session)
		return nil
	})
}

// RemoveStorage deletes what the panels of a plugin saved. The uninstaller
// calls it after the plugin is gone.
func (s *Service) RemoveStorage(pluginID string) error {
	if s.storage == nil {
		return nil
	}
	return s.storage.Remove(pluginID)
}

func randomToken() string {
	var raw [32]byte
	_, _ = rand.Read(raw[:])
	return base64.RawURLEncoding.EncodeToString(raw[:])
}
