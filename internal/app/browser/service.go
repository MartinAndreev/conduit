// Package browser implements the application service coordinating multi-tab
// Chromium CDP sessions, profile isolation, redacted console/network capture,
// and bounded Chromium process cleanup.
package browser

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	domain "github.com/MartinAndreev/conduit/internal/browser"
	"github.com/MartinAndreev/conduit/internal/browser/rules"
	"github.com/MartinAndreev/conduit/internal/browserinfra"
	"github.com/MartinAndreev/conduit/internal/id"
	"github.com/MartinAndreev/conduit/internal/memory/redaction"
)

// Config injects runtime paths, redaction policy, and live event publishing.
type Config struct {
	DataDir        string
	BinaryPath     string
	Redactor       redaction.Redactor
	PublishLive    func(kind string, payload any)
	Now            func() time.Time
}

// CreateTabRequest opens a new browser tab in an isolated project/thread profile.
type CreateTabRequest struct {
	ProjectID      string
	ThreadID       string
	IsolateThread  bool
	URL            string
	Width          int
	Height         int
	SharedWithBots *bool
	Actor          domain.Actor
}

// ListTabsFilter narrows listed browser tabs by project/thread.
type ListTabsFilter struct {
	ProjectID string
	ThreadID  string
	Actor     domain.Actor
}

// TabActionScope carries authorization context for bot vs human actions.
type TabActionScope struct {
	TabID     domain.TabID
	ProjectID string
	Actor     domain.Actor
}

type managedTab struct {
	meta   domain.Tab
	handle *browserinfra.CDPTab
}

// Service owns all active isolated Chromium instances and multi-tab CDP sessions.
type Service struct {
	dataDir     string
	binaryPath  string
	redactor    redaction.Redactor
	publishLive func(kind string, payload any)
	now         func() time.Time

	mu        sync.Mutex
	closed    bool
	instances map[string]*browserinfra.ChromiumInstance // profileKey -> bounded Chromium
	tabs      map[domain.TabID]*managedTab
}

// NewService constructs a Browser application service.
func NewService(cfg Config) *Service {
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	redactor := cfg.Redactor
	if redactor == nil {
		redactor = redaction.Policy{}
	}
	return &Service{
		dataDir:     cfg.DataDir,
		binaryPath:  cfg.BinaryPath,
		redactor:    redactor,
		publishLive: cfg.PublishLive,
		now:         now,
		instances:   make(map[string]*browserinfra.ChromiumInstance),
		tabs:        make(map[domain.TabID]*managedTab),
	}
}

// CreateTab launches (or reuses) the isolated Chromium instance for the project
// profile and opens a new tab navigated to req.URL.
func (s *Service) CreateTab(ctx context.Context, req CreateTabRequest) (domain.Tab, error) {
	projectID := strings.TrimSpace(req.ProjectID)
	if projectID == "" {
		projectID = "default"
	}
	normalizedURL, ok := rules.NormalizeURL(req.URL)
	if !ok {
		return domain.Tab{}, fmt.Errorf("%w: %q", domain.ErrInvalidURL, req.URL)
	}
	w, h := rules.ClampViewport(req.Width, req.Height)

	profileThread := ""
	if req.IsolateThread {
		profileThread = req.ThreadID
	}
	profileKey := rules.ProfileKey(projectID, profileThread)

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return domain.Tab{}, errors.New("browser service is shutting down")
	}
	openCount := 0
	for _, mt := range s.tabs {
		if mt.meta.ProjectID == projectID && mt.meta.Status != domain.StatusClosed {
			openCount++
		}
	}
	if openCount >= rules.MaxTabsPerProject {
		s.mu.Unlock()
		return domain.Tab{}, domain.ErrTabLimitReached
	}
	inst := s.instances[profileKey]
	if inst != nil && !inst.Alive() {
		delete(s.instances, profileKey)
		inst = nil
	}
	s.mu.Unlock()

	if inst == nil {
		profileDir := ""
		if s.dataDir != "" {
			profileDir = filepath.Join(s.dataDir, "browser-profiles", profileKey)
		}
		launched, err := browserinfra.LaunchChromium(ctx, browserinfra.LaunchOptions{
			BinaryPath: s.binaryPath,
			ProfileDir: profileDir,
			Redactor:   s.redactor,
		})
		if err != nil {
			return domain.Tab{}, err
		}

		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			_ = launched.Close(context.Background())
			return domain.Tab{}, errors.New("browser service is shutting down")
		}
		if existing := s.instances[profileKey]; existing != nil && existing.Alive() {
			s.mu.Unlock()
			_ = launched.Close(context.Background())
			inst = existing
		} else {
			s.instances[profileKey] = launched
			s.mu.Unlock()
			inst = launched
		}
	}

	rawTabID, err := id.New("btab")
	if err != nil {
		return domain.Tab{}, fmt.Errorf("generate browser tab id: %w", err)
	}
	tabID := domain.TabID(rawTabID)
	shared := true
	if req.SharedWithBots != nil {
		shared = *req.SharedWithBots
	}
	now := s.now().UTC()
	meta := domain.Tab{
		ID:             tabID,
		ProjectID:      projectID,
		ThreadID:       strings.TrimSpace(req.ThreadID),
		ProfileKey:     profileKey,
		Title:          "New Tab",
		URL:            normalizedURL,
		Status:         domain.StatusReady,
		ViewportWidth:  w,
		ViewportHeight: h,
		SharedWithBots: shared,
		CreatedAt:      now,
		UpdatedAt:      now,
	}

	handle, err := inst.OpenTab(ctx, tabID, normalizedURL, w, h, func(title, u string, loading, canBack, canForward bool) {
		s.updateTabMeta(tabID, title, u, loading, canBack, canForward)
	})
	if err != nil {
		return domain.Tab{}, err
	}
	if navErr := handle.LastError(); navErr != "" {
		if req.Actor == domain.ActorBot {
			_ = handle.Close(context.Background())
			return domain.Tab{}, errors.New(navErr)
		}
		meta.Status = domain.StatusError
		meta.LastError = navErr
	}
	title, curURL, loading, canBack, canForward, vw, vh := handle.Snapshot()
	meta.Title = title
	meta.URL = curURL
	meta.Loading = loading
	meta.CanGoBack = canBack
	meta.CanGoForward = canForward
	meta.ViewportWidth = vw
	meta.ViewportHeight = vh

	s.mu.Lock()
	s.tabs[tabID] = &managedTab{meta: meta, handle: handle}
	s.mu.Unlock()

	s.emit("browser.tabs_updated", map[string]any{
		"project_id": projectID,
		"tab_id":     tabID,
	})
	return meta, nil
}

// InstanceSnapshot reports one live isolated Chromium process and its open tabs
// for Resource Monitor inspection.
type InstanceSnapshot struct {
	ProfileKey string
	PID        int
	Tabs       []domain.Tab
}

// SnapshotInstances returns all live isolated Chromium instances and their tabs.
func (s *Service) SnapshotInstances() []InstanceSnapshot {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	tabsByProfile := make(map[string][]domain.Tab, len(s.instances))
	for _, mt := range s.tabs {
		if mt.meta.Status == domain.StatusClosed {
			continue
		}
		tabsByProfile[mt.meta.ProfileKey] = append(tabsByProfile[mt.meta.ProfileKey], mt.meta)
	}

	out := make([]InstanceSnapshot, 0, len(s.instances))
	for key, inst := range s.instances {
		if inst == nil || !inst.Alive() {
			continue
		}
		out = append(out, InstanceSnapshot{
			ProfileKey: key,
			PID:        inst.PID(),
			Tabs:       tabsByProfile[key],
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ProfileKey < out[j].ProfileKey })
	return out
}

// ListTabs returns active browser tabs matching filter ordered by creation time.
func (s *Service) ListTabs(_ context.Context, filter ListTabsFilter) []domain.Tab {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]domain.Tab, 0, len(s.tabs))
	for _, mt := range s.tabs {
		if filter.ProjectID != "" && mt.meta.ProjectID != filter.ProjectID {
			continue
		}
		if filter.ThreadID != "" && mt.meta.ThreadID != "" && mt.meta.ThreadID != filter.ThreadID {
			continue
		}
		if filter.Actor == domain.ActorBot && !mt.meta.SharedWithBots {
			continue
		}
		out = append(out, mt.meta)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out
}

// GetTab returns the snapshot for one tab.
func (s *Service) GetTab(_ context.Context, scope TabActionScope) (domain.Tab, error) {
	mt, err := s.resolveTab(scope)
	if err != nil {
		return domain.Tab{}, err
	}
	s.mu.Lock()
	snap := mt.meta
	s.mu.Unlock()
	return snap, nil
}

// Navigate loads a new URL into an existing tab.
func (s *Service) Navigate(ctx context.Context, scope TabActionScope, rawURL string) (domain.Tab, error) {
	normalized, ok := rules.NormalizeURL(rawURL)
	if !ok {
		return domain.Tab{}, fmt.Errorf("%w: %q", domain.ErrInvalidURL, rawURL)
	}
	mt, err := s.resolveTab(scope)
	if err != nil {
		return domain.Tab{}, err
	}
	if err := mt.handle.Navigate(ctx, normalized); err != nil {
		return domain.Tab{}, err
	}
	return s.syncTabSnapshot(mt), nil
}

// Back navigates backward in tab history.
func (s *Service) Back(ctx context.Context, scope TabActionScope) (domain.Tab, error) {
	mt, err := s.resolveTab(scope)
	if err != nil {
		return domain.Tab{}, err
	}
	if err := mt.handle.Back(ctx); err != nil {
		return domain.Tab{}, err
	}
	return s.syncTabSnapshot(mt), nil
}

// Forward navigates forward in tab history.
func (s *Service) Forward(ctx context.Context, scope TabActionScope) (domain.Tab, error) {
	mt, err := s.resolveTab(scope)
	if err != nil {
		return domain.Tab{}, err
	}
	if err := mt.handle.Forward(ctx); err != nil {
		return domain.Tab{}, err
	}
	return s.syncTabSnapshot(mt), nil
}

// Reload reloads the active tab.
func (s *Service) Reload(ctx context.Context, scope TabActionScope) (domain.Tab, error) {
	mt, err := s.resolveTab(scope)
	if err != nil {
		return domain.Tab{}, err
	}
	if err := mt.handle.Reload(ctx); err != nil {
		return domain.Tab{}, err
	}
	return s.syncTabSnapshot(mt), nil
}

// ClearBrowsingData clears cookies and cache for the tab's Chromium profile.
func (s *Service) ClearBrowsingData(ctx context.Context, scope TabActionScope) error {
	mt, err := s.resolveTab(scope)
	if err != nil {
		return err
	}
	return mt.handle.ClearBrowsingData(ctx)
}

// Resize adjusts the tab's Chromium viewport.
func (s *Service) Resize(ctx context.Context, scope TabActionScope, width, height int) (domain.Tab, error) {
	mt, err := s.resolveTab(scope)
	if err != nil {
		return domain.Tab{}, err
	}
	if err := mt.handle.Resize(ctx, width, height); err != nil {
		return domain.Tab{}, err
	}
	return s.syncTabSnapshot(mt), nil
}

// DispatchInput forwards a mouse/wheel/keyboard event to the tab.
func (s *Service) DispatchInput(ctx context.Context, scope TabActionScope, ev domain.InputEvent) error {
	mt, err := s.resolveTab(scope)
	if err != nil {
		return err
	}
	return mt.handle.DispatchInput(ctx, ev)
}

// Click clicks either a CSS selector or x/y coordinates inside the tab.
func (s *Service) Click(ctx context.Context, scope TabActionScope, selector string, x, y *float64) (domain.Tab, error) {
	mt, err := s.resolveTab(scope)
	if err != nil {
		return domain.Tab{}, err
	}
	_, prevURL, _, _, _, _, _ := mt.handle.Snapshot()
	if strings.TrimSpace(selector) != "" {
		if err := mt.handle.ClickSelector(ctx, selector); err != nil {
			return domain.Tab{}, err
		}
	} else if x != nil && y != nil {
		_ = mt.handle.DispatchInput(ctx, domain.InputEvent{Kind: "mouse_move", X: *x, Y: *y})
		if err := mt.handle.DispatchInput(ctx, domain.InputEvent{Kind: "mouse_down", X: *x, Y: *y, Button: "left", ClickCount: 1}); err != nil {
			return domain.Tab{}, err
		}
		if err := mt.handle.DispatchInput(ctx, domain.InputEvent{Kind: "mouse_up", X: *x, Y: *y, Button: "left", ClickCount: 1}); err != nil {
			return domain.Tab{}, err
		}
	} else {
		return domain.Tab{}, errors.New("either selector or x/y coordinates is required")
	}
	mt.handle.WaitForPostActionNavigation(ctx, prevURL, 3*time.Second)
	return s.syncTabSnapshot(mt), nil
}

// Type focuses selector (optional) and inserts text into the tab.
func (s *Service) Type(ctx context.Context, scope TabActionScope, selector, text string, clearFirst, submit bool) (domain.Tab, error) {
	mt, err := s.resolveTab(scope)
	if err != nil {
		return domain.Tab{}, err
	}
	if err := mt.handle.TypeSelector(ctx, selector, text, clearFirst, submit); err != nil {
		return domain.Tab{}, err
	}
	return s.syncTabSnapshot(mt), nil
}

// Evaluate executes JavaScript in the tab and returns the redacted value.
func (s *Service) Evaluate(ctx context.Context, scope TabActionScope, expression string) (string, int, error) {
	mt, err := s.resolveTab(scope)
	if err != nil {
		return "", 0, err
	}
	return mt.handle.Evaluate(ctx, expression)
}

// HitTest inspects the DOM element at viewport (x, y) for context menu actions.
func (s *Service) HitTest(ctx context.Context, scope TabActionScope, x, y float64) (domain.HitTestResult, error) {
	mt, err := s.resolveTab(scope)
	if err != nil {
		return domain.HitTestResult{}, err
	}
	return mt.handle.HitTest(ctx, x, y)
}

// InspectElement extracts full redacted DOM/style/geometry context at (x, y)
// for Annotate Mode / Element Picker (CON-14).
func (s *Service) InspectElement(ctx context.Context, scope TabActionScope, x, y float64) (domain.ElementInspection, error) {
	mt, err := s.resolveTab(scope)
	if err != nil {
		return domain.ElementInspection{}, err
	}
	return mt.handle.InspectElement(ctx, x, y)
}

// Snapshot extracts redacted visible page text (with offset pagination),
// optional HTML, and prioritized visible interactive elements with CSS selectors.
func (s *Service) Snapshot(ctx context.Context, scope TabActionScope, opts domain.PageSnapshotOptions) (domain.PageSnapshot, error) {
	mt, err := s.resolveTab(scope)
	if err != nil {
		return domain.PageSnapshot{}, err
	}
	return mt.handle.PageSnapshot(ctx, opts)
}

// Screenshot captures a PNG or JPEG screenshot of the tab.
func (s *Service) Screenshot(ctx context.Context, scope TabActionScope, fullPage bool, format string) (domain.ScreenshotResult, error) {
	mt, err := s.resolveTab(scope)
	if err != nil {
		return domain.ScreenshotResult{}, err
	}
	return mt.handle.Screenshot(ctx, fullPage, format)
}

// Logs returns redacted console and network telemetry for the tab.
func (s *Service) Logs(_ context.Context, scope TabActionScope, limit int) (domain.LogsSnapshot, error) {
	mt, err := s.resolveTab(scope)
	if err != nil {
		return domain.LogsSnapshot{}, err
	}
	return mt.handle.Logs(limit), nil
}

// LogsFiltered returns redacted console and network telemetry; when errorsOnly
// is true, preserved error/warning buffers are returned so 4xx/5xx/failed
// requests are never lost behind high-volume 200 OK traffic.
func (s *Service) LogsFiltered(_ context.Context, scope TabActionScope, limit int, errorsOnly bool) (domain.LogsSnapshot, error) {
	mt, err := s.resolveTab(scope)
	if err != nil {
		return domain.LogsSnapshot{}, err
	}
	return mt.handle.LogsFiltered(limit, errorsOnly), nil
}

// SubscribeFrames starts streaming live JPEG screencast frames for the tab.
func (s *Service) SubscribeFrames(ctx context.Context, scope TabActionScope) (<-chan domain.Frame, func(), error) {
	mt, err := s.resolveTab(scope)
	if err != nil {
		return nil, nil, err
	}
	return mt.handle.SubscribeFrames(ctx)
}

// CloseTab closes one tab and shuts down its Chromium instance if no tabs
// remain for that profile, guaranteeing bounded resource cleanup.
func (s *Service) CloseTab(ctx context.Context, scope TabActionScope) error {
	mt, err := s.resolveTab(scope)
	if err != nil {
		return err
	}
	profileKey := mt.meta.ProfileKey
	projectID := mt.meta.ProjectID

	s.mu.Lock()
	delete(s.tabs, scope.TabID)
	remainingForProfile := 0
	for _, other := range s.tabs {
		if other.meta.ProfileKey == profileKey {
			remainingForProfile++
		}
	}
	var orphanInst *browserinfra.ChromiumInstance
	if remainingForProfile == 0 {
		orphanInst = s.instances[profileKey]
		delete(s.instances, profileKey)
	}
	s.mu.Unlock()

	closeErr := mt.handle.Close(ctx)
	var instErr error
	if orphanInst != nil {
		instErr = orphanInst.Close(ctx)
	}
	s.emit("browser.tabs_updated", map[string]any{
		"project_id": projectID,
		"tab_id":     scope.TabID,
		"closed":     true,
	})
	return errors.Join(closeErr, instErr)
}

// ActiveInstanceCount reports the number of currently running Chromium processes.
func (s *Service) ActiveInstanceCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.instances)
}

// Shutdown closes all tabs and terminates + reaps every Chromium process tree.
func (s *Service) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	s.closed = true
	tabs := make([]*managedTab, 0, len(s.tabs))
	for id, mt := range s.tabs {
		tabs = append(tabs, mt)
		delete(s.tabs, id)
	}
	insts := make([]*browserinfra.ChromiumInstance, 0, len(s.instances))
	for k, inst := range s.instances {
		insts = append(insts, inst)
		delete(s.instances, k)
	}
	s.mu.Unlock()

	var errs []error
	for _, mt := range tabs {
		if err := mt.handle.Close(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	for _, inst := range insts {
		if err := inst.Close(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (s *Service) resolveTab(scope TabActionScope) (*managedTab, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	mt, ok := s.tabs[scope.TabID]
	if !ok {
		return nil, domain.ErrTabNotFound
	}
	if scope.Actor == domain.ActorBot {
		if !mt.meta.SharedWithBots {
			return nil, domain.ErrPermissionDenied
		}
		if scope.ProjectID != "" && mt.meta.ProjectID != scope.ProjectID {
			return nil, domain.ErrPermissionDenied
		}
	}
	return mt, nil
}

func (s *Service) syncTabSnapshot(mt *managedTab) domain.Tab {
	title, u, loading, canBack, canForward, vw, vh := mt.handle.Snapshot()
	s.mu.Lock()
	mt.meta.Title = title
	mt.meta.URL = u
	mt.meta.Loading = loading
	mt.meta.CanGoBack = canBack
	mt.meta.CanGoForward = canForward
	mt.meta.ViewportWidth = vw
	mt.meta.ViewportHeight = vh
	mt.meta.UpdatedAt = s.now().UTC()
	snap := mt.meta
	s.mu.Unlock()
	return snap
}

func (s *Service) updateTabMeta(tabID domain.TabID, title, u string, loading, canBack, canForward bool) {
	s.mu.Lock()
	mt, ok := s.tabs[tabID]
	if !ok {
		s.mu.Unlock()
		return
	}
	changed := mt.meta.Title != title ||
		mt.meta.URL != u ||
		mt.meta.Loading != loading ||
		mt.meta.CanGoBack != canBack ||
		mt.meta.CanGoForward != canForward
	mt.meta.Title = title
	mt.meta.URL = u
	mt.meta.Loading = loading
	mt.meta.CanGoBack = canBack
	mt.meta.CanGoForward = canForward
	mt.meta.UpdatedAt = s.now().UTC()
	projectID := mt.meta.ProjectID
	s.mu.Unlock()

	if changed {
		s.emit("browser.tabs_updated", map[string]any{
			"project_id": projectID,
			"tab_id":     tabID,
		})
	}
}

func (s *Service) emit(kind string, payload any) {
	if s.publishLive != nil {
		s.publishLive(kind, payload)
	}
}
