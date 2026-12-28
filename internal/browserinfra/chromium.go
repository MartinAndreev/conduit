package browserinfra

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	domain "github.com/MartinAndreev/conduit/internal/browser"
	"github.com/MartinAndreev/conduit/internal/browser/rules"
	"github.com/MartinAndreev/conduit/internal/memory/redaction"
	"github.com/MartinAndreev/conduit/internal/process"
)

var devtoolsListeningRe = regexp.MustCompile(`DevTools listening on (ws://\S+)`)

// LaunchOptions configures one isolated Chromium CDP instance.
type LaunchOptions struct {
	BinaryPath string
	ProfileDir string
	Redactor   redaction.Redactor
}

// ChromiumInstance owns one bounded Chromium process tree and its root CDP client.
type ChromiumInstance struct {
	proc       process.Process
	cleanup    *process.CleanupOwner
	cdp        *CDPClient
	profileDir string
	redactor   redaction.Redactor

	mu     sync.Mutex
	closed bool
}

// LaunchChromium starts a headless Chromium instance via internal/process with
// an isolated --user-data-dir and attaches a CDP WebSocket client.
func LaunchChromium(ctx context.Context, opts LaunchOptions) (*ChromiumInstance, error) {
	binPath := strings.TrimSpace(opts.BinaryPath)
	if binPath == "" {
		var err error
		binPath, err = DiscoverChromium()
		if err != nil {
			return nil, err
		}
	}
	if opts.ProfileDir != "" {
		if err := os.MkdirAll(opts.ProfileDir, 0o700); err != nil {
			return nil, fmt.Errorf("create browser profile dir: %w", err)
		}
	}
	redactor := opts.Redactor
	if redactor == nil {
		redactor = redaction.Policy{}
	}

	args := []string{
		"--headless=new",
		"--remote-debugging-port=0",
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-background-networking",
		"--disable-background-timer-throttling",
		"--disable-renderer-backgrounding",
		"--disable-sync",
		"--disable-translate",
		"--disable-dev-shm-usage",
		"--metrics-recording-only",
		"--mute-audio",
		"--hide-scrollbars",
		"--window-size=1280,800",
	}
	if runtime.GOOS == "linux" {
		args = append(args, "--disable-gpu", "--disable-extensions")
		if os.Getenv("CI") != "" {
			args = append(args, "--no-sandbox", "--disable-setuid-sandbox")
		}
	}
	if opts.ProfileDir != "" {
		args = append(args, "--user-data-dir="+opts.ProfileDir)
	}
	args = append(args, "about:blank")

	proc, err := (process.ExecLauncher{}).Start(process.Spec{
		Path: binPath,
		Args: args,
	})
	if err != nil {
		return nil, fmt.Errorf("start chromium: %w", err)
	}

	wsCh := make(chan string, 1)
	stderrTail := make([]string, 0, 16)
	var tailMu sync.Mutex
	drainDone := make(chan struct{})
	var drainWG sync.WaitGroup
	drainWG.Add(2)

	go func() {
		defer drainWG.Done()
		_, _ = io.Copy(io.Discard, proc.Stdout())
	}()
	go func() {
		defer drainWG.Done()
		scanner := bufio.NewScanner(proc.Stderr())
		scanner.Buffer(make([]byte, 64*1024), 512*1024)
		for scanner.Scan() {
			line := scanner.Text()
			if m := devtoolsListeningRe.FindStringSubmatch(line); len(m) == 2 {
				select {
				case wsCh <- m[1]:
				default:
				}
			}
			tailMu.Lock()
			if len(stderrTail) >= 16 {
				stderrTail = stderrTail[1:]
			}
			stderrTail = append(stderrTail, line)
			tailMu.Unlock()
		}
	}()
	go func() {
		drainWG.Wait()
		close(drainDone)
	}()

	cleanup := process.NewCleanupOwnerWithDrain(proc, drainDone)

	waitCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	var wsURL string
	select {
	case wsURL = <-wsCh:
	case <-cleanup.RootDone():
		cleanup.BeginCleanup()
		_, _ = cleanup.Await(context.Background())
		tailMu.Lock()
		msg := strings.Join(stderrTail, " | ")
		tailMu.Unlock()
		return nil, fmt.Errorf("chromium exited before exposing DevTools endpoint: %s", msg)
	case <-waitCtx.Done():
		cleanup.BeginCleanup()
		_, _ = cleanup.Await(context.Background())
		tailMu.Lock()
		msg := strings.Join(stderrTail, " | ")
		tailMu.Unlock()
		if msg != "" {
			return nil, fmt.Errorf("timed out waiting for chromium DevTools endpoint: %w (stderr: %s)", waitCtx.Err(), msg)
		}
		return nil, fmt.Errorf("timed out waiting for chromium DevTools endpoint: %w", waitCtx.Err())
	}

	cdpClient, err := DialCDP(waitCtx, wsURL)
	if err != nil {
		cleanup.BeginCleanup()
		_, _ = cleanup.Await(context.Background())
		return nil, err
	}

	return &ChromiumInstance{
		proc:       proc,
		cleanup:    cleanup,
		cdp:        cdpClient,
		profileDir: opts.ProfileDir,
		redactor:   redactor,
	}, nil
}

// PID returns the root OS PID of the managed Chromium instance, or 0 if unavailable.
func (ci *ChromiumInstance) PID() int {
	if ci == nil || ci.proc == nil {
		return 0
	}
	return ci.proc.PID()
}

// Alive reports whether the Chromium CDP connection is still open.
func (ci *ChromiumInstance) Alive() bool {
	ci.mu.Lock()
	closed := ci.closed
	ci.mu.Unlock()
	if closed {
		return false
	}
	select {
	case <-ci.cdp.Done():
		return false
	case <-ci.cleanup.RootDone():
		return false
	default:
		return true
	}
}

// Close gracefully asks Chromium to exit, kills the entire process tree if
// needed, and reaps the root process cleanly within ctx.
func (ci *ChromiumInstance) Close(ctx context.Context) error {
	ci.mu.Lock()
	if ci.closed {
		ci.mu.Unlock()
		return nil
	}
	ci.closed = true
	ci.mu.Unlock()

	if ci.cdp != nil {
		closeCtx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
		_, _ = ci.cdp.Call(closeCtx, "", "Browser.close", nil)
		cancel()
		_ = ci.cdp.Close()
	}

	ci.cleanup.BeginCleanup()
	if ctx == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
	}
	state, err := ci.cleanup.Await(ctx)
	if err != nil {
		return err
	}
	if state.TreeTerminationErr != nil {
		return state.TreeTerminationErr
	}
	return state.RootResult.ReleaseErr
}

// OpenTab opens a new CDP target tab inside this Chromium instance.
func (ci *ChromiumInstance) OpenTab(
	ctx context.Context,
	tabID domain.TabID,
	initialURL string,
	width, height int,
	onMetaChange func(title, url string, loading, canBack, canForward bool),
) (*CDPTab, error) {
	if !ci.Alive() {
		return nil, errors.New("chromium instance is not running")
	}
	w, h := rules.ClampViewport(width, height)

	rawCreate, err := ci.cdp.Call(ctx, "", "Target.createTarget", map[string]any{
		"url": "about:blank",
	})
	if err != nil {
		return nil, fmt.Errorf("create target: %w", err)
	}
	var createRes struct {
		TargetID string `json:"targetId"`
	}
	if err := json.Unmarshal(rawCreate, &createRes); err != nil || createRes.TargetID == "" {
		return nil, fmt.Errorf("decode create target response: %w", err)
	}

	rawAttach, err := ci.cdp.Call(ctx, "", "Target.attachToTarget", map[string]any{
		"targetId": createRes.TargetID,
		"flatten":  true,
	})
	if err != nil {
		_, _ = ci.cdp.Call(context.Background(), "", "Target.closeTarget", map[string]any{"targetId": createRes.TargetID})
		return nil, fmt.Errorf("attach target: %w", err)
	}
	var attachRes struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(rawAttach, &attachRes); err != nil || attachRes.SessionID == "" {
		_, _ = ci.cdp.Call(context.Background(), "", "Target.closeTarget", map[string]any{"targetId": createRes.TargetID})
		return nil, fmt.Errorf("decode attach target response: %w", err)
	}

	tab := &CDPTab{
		tabID:        tabID,
		targetID:     createRes.TargetID,
		sessionID:    attachRes.SessionID,
		cdp:          ci.cdp,
		redactor:     ci.redactor,
		width:        w,
		height:       h,
		url:          "about:blank",
		title:        "New Tab",
		onMetaChange: onMetaChange,
		subscribers:  make(map[uint64]chan domain.Frame),
		pendingReqs:  make(map[string]int),
	}

	ci.cdp.RegisterSessionHandler(tab.sessionID, tab.handleEvent)

	for _, method := range []string{"Page.enable", "Runtime.enable", "Log.enable", "Network.enable"} {
		if _, err := ci.cdp.Call(ctx, tab.sessionID, method, nil); err != nil {
			_ = tab.Close(context.Background())
			return nil, fmt.Errorf("cdp %s: %w", method, err)
		}
	}
	if err := tab.Resize(ctx, w, h); err != nil {
		_ = tab.Close(context.Background())
		return nil, err
	}

	if initialURL != "" && initialURL != "about:blank" {
		if err := tab.Navigate(ctx, initialURL); err != nil {
			tab.setLastError(err.Error())
			tab.recordInternalError("navigate: " + err.Error())
		}
	}

	return tab, nil
}

// CDPTab manages one attached Chromium page target, its screencast subscribers,
// and redacted console & network telemetry ring buffers.
type CDPTab struct {
	tabID        domain.TabID
	targetID     string
	sessionID    string
	cdp          *CDPClient
	redactor     redaction.Redactor
	onMetaChange func(title, url string, loading, canBack, canForward bool)

	mu              sync.Mutex
	closed          bool
	mainFrameID     string
	width           int
	height          int
	url             string
	title           string
	loading         bool
	canBack         bool
	canForward      bool
	screencasting   bool
	frameSeq        atomic.Uint64
	lastFrame       *domain.Frame
	nextSubID       uint64
	subscribers     map[uint64]chan domain.Frame
	consoleSeq      uint64
	console         []domain.ConsoleEntry
	consoleErrors   []domain.ConsoleEntry
	networkSeq      uint64
	network         []domain.NetworkEntry
	networkErrors   []domain.NetworkEntry
	pendingReqs     map[string]int // requestId -> index in network slice
	totalRedactions int
	lastError       string
	refCounter      uint64
	activeRefStart  uint64
	activeRefEnd    uint64
}

// checkRefFreshness rejects element refs issued by an older snapshot so a stale
// ref can never silently click or type into a different element.
func (t *CDPTab) checkRefFreshness(selector string) error {
	const prefix = `[data-conduit-ref="e`
	const suffix = `"]`
	if !strings.HasPrefix(selector, prefix) || !strings.HasSuffix(selector, suffix) {
		return nil
	}
	numStr := selector[len(prefix) : len(selector)-len(suffix)]
	var refNum uint64
	for _, ch := range numStr {
		if ch < '0' || ch > '9' {
			return nil
		}
		refNum = refNum*10 + uint64(ch-'0')
	}
	if refNum == 0 {
		return nil
	}
	t.mu.Lock()
	total, start, end := t.refCounter, t.activeRefStart, t.activeRefEnd
	t.mu.Unlock()
	if refNum <= total && (start == 0 || refNum < start || refNum > end) {
		return fmt.Errorf("%w: e%d is from an older snapshot (latest refs: e%d..e%d); call conduit_browser_snapshot again", domain.ErrStaleRef, refNum, start, end)
	}
	return nil
}

// LastError returns the most recent top-level navigation error, if any.
func (t *CDPTab) LastError() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.lastError
}

func (t *CDPTab) setLastError(msg string) {
	clean, _ := rules.RedactText(strings.TrimSpace(msg), t.redactor)
	t.mu.Lock()
	t.lastError = clean
	t.mu.Unlock()
}

// Snapshot returns current tab metadata.
func (t *CDPTab) Snapshot() (title, url string, loading, canBack, canForward bool, width, height int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.title, t.url, t.loading, t.canBack, t.canForward, t.width, t.height
}

// Navigate loads rawURL into this tab.
func (t *CDPTab) Navigate(ctx context.Context, rawURL string) error {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return domain.ErrTabClosed
	}
	t.loading = true
	t.url = rawURL
	t.mu.Unlock()
	t.notifyMeta()

	res, err := t.cdp.Call(ctx, t.sessionID, "Page.navigate", map[string]any{"url": rawURL})
	if err != nil {
		t.mu.Lock()
		t.loading = false
		t.mu.Unlock()
		t.notifyMeta()
		return err
	}
	var navRes struct {
		ErrorText string `json:"errorText"`
	}
	if json.Unmarshal(res, &navRes) == nil && navRes.ErrorText != "" {
		t.mu.Lock()
		t.loading = false
		t.mu.Unlock()
		t.setLastError(navRes.ErrorText)
		t.notifyMeta()
		return errors.New(navRes.ErrorText)
	}
	t.setLastError("")
	t.refreshHistoryAsync()
	return nil
}

// Back navigates one step backward in the tab's history if possible.
func (t *CDPTab) Back(ctx context.Context) error {
	return t.navigateHistoryDelta(ctx, -1)
}

// Forward navigates one step forward in the tab's history if possible.
func (t *CDPTab) Forward(ctx context.Context) error {
	return t.navigateHistoryDelta(ctx, 1)
}

func (t *CDPTab) navigateHistoryDelta(ctx context.Context, delta int) error {
	raw, err := t.cdp.Call(ctx, t.sessionID, "Page.getNavigationHistory", nil)
	if err != nil {
		return err
	}
	var hist struct {
		CurrentIndex int `json:"currentIndex"`
		Entries      []struct {
			ID    int    `json:"id"`
			URL   string `json:"url"`
			Title string `json:"title"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(raw, &hist); err != nil {
		return err
	}
	target := hist.CurrentIndex + delta
	if target < 0 || target >= len(hist.Entries) {
		return nil
	}
	entry := hist.Entries[target]
	_, err = t.cdp.Call(ctx, t.sessionID, "Page.navigateToHistoryEntry", map[string]any{
		"entryId": entry.ID,
	})
	if err == nil {
		t.mu.Lock()
		t.url = entry.URL
		if entry.Title != "" {
			t.title = entry.Title
		}
		t.canBack = target > 0
		t.canForward = target < len(hist.Entries)-1
		t.mu.Unlock()
		t.notifyMeta()
	}
	return err
}

// Reload reloads the active page in this tab.
func (t *CDPTab) Reload(ctx context.Context) error {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return domain.ErrTabClosed
	}
	t.loading = true
	t.mu.Unlock()
	t.notifyMeta()
	_, err := t.cdp.Call(ctx, t.sessionID, "Page.reload", map[string]any{"ignoreCache": false})
	return err
}

// ClearBrowsingData clears cookies and HTTP cache for this browser profile via CDP.
func (t *CDPTab) ClearBrowsingData(ctx context.Context) error {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return domain.ErrTabClosed
	}
	t.mu.Unlock()
	_, err1 := t.cdp.Call(ctx, t.sessionID, "Network.clearBrowserCookies", nil)
	_, err2 := t.cdp.Call(ctx, t.sessionID, "Network.clearBrowserCache", nil)
	return errors.Join(err1, err2)
}

// Resize updates the emulated Chromium viewport dimensions and restarts
// screencast if active so frames match the new aspect ratio.
func (t *CDPTab) Resize(ctx context.Context, width, height int) error {
	w, h := rules.ClampViewport(width, height)
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return domain.ErrTabClosed
	}
	t.width = w
	t.height = h
	wasScreencasting := t.screencasting
	t.mu.Unlock()

	_, err := t.cdp.Call(ctx, t.sessionID, "Emulation.setDeviceMetricsOverride", map[string]any{
		"width":             w,
		"height":            h,
		"deviceScaleFactor": 2,
		"mobile":            false,
	})
	if err != nil {
		return err
	}
	if wasScreencasting {
		_, _ = t.cdp.Call(ctx, t.sessionID, "Page.stopScreencast", nil)
		_ = t.startScreencast(ctx, w, h)
		go t.emitBootstrapFrame()
	}
	t.notifyMeta()
	return nil
}

// DispatchInput forwards a mouse, wheel, or keyboard event to Chromium via CDP.
func (t *CDPTab) DispatchInput(ctx context.Context, ev domain.InputEvent) error {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return domain.ErrTabClosed
	}
	t.mu.Unlock()

	btn := ev.Button
	if btn == "" {
		btn = "left"
	}
	clicks := ev.ClickCount
	if clicks <= 0 {
		clicks = 1
	}

	switch ev.Kind {
	case "mouse_move":
		return t.cdp.Send(ctx, t.sessionID, "Input.dispatchMouseEvent", map[string]any{
			"type":      "mouseMoved",
			"x":         ev.X,
			"y":         ev.Y,
			"modifiers": ev.Modifiers,
		})
	case "mouse_down":
		_, err := t.cdp.Call(ctx, t.sessionID, "Input.dispatchMouseEvent", map[string]any{
			"type":       "mousePressed",
			"x":          ev.X,
			"y":          ev.Y,
			"button":     btn,
			"buttons":    1,
			"clickCount": clicks,
			"modifiers":  ev.Modifiers,
		})
		return err
	case "mouse_up":
		_, err := t.cdp.Call(ctx, t.sessionID, "Input.dispatchMouseEvent", map[string]any{
			"type":       "mouseReleased",
			"x":          ev.X,
			"y":          ev.Y,
			"button":     btn,
			"clickCount": clicks,
			"modifiers":  ev.Modifiers,
		})
		return err
	case "wheel":
		return t.cdp.Send(ctx, t.sessionID, "Input.dispatchMouseEvent", map[string]any{
			"type":      "mouseWheel",
			"x":         ev.X,
			"y":         ev.Y,
			"deltaX":    ev.DeltaX,
			"deltaY":    ev.DeltaY,
			"modifiers": ev.Modifiers,
		})
	case "text":
		if ev.Text == "" {
			return nil
		}
		_, err := t.cdp.Call(ctx, t.sessionID, "Input.insertText", map[string]any{
			"text": ev.Text,
		})
		return err
	case "key_down", "key_up":
		cdpType := "keyDown"
		if ev.Kind == "key_up" {
			cdpType = "keyUp"
		}
		params := map[string]any{
			"type":      cdpType,
			"key":       ev.Key,
			"code":      ev.Code,
			"modifiers": ev.Modifiers,
		}
		if vk := virtualKeyCode(ev.Key); vk > 0 {
			params["windowsVirtualKeyCode"] = vk
			params["nativeVirtualKeyCode"] = vk
		}
		if cdpType == "keyDown" && ev.Text != "" {
			params["text"] = ev.Text
		}
		_, err := t.cdp.Call(ctx, t.sessionID, "Input.dispatchKeyEvent", params)
		return err
	default:
		return fmt.Errorf("unsupported input kind %q", ev.Kind)
	}
}

// ClickSelector scrolls the first matching CSS selector into view and clicks it
// using real CDP mouse events, falling back to DOM el.click() only if the
// headless compositor drops the synthetic mouse event.
func (t *CDPTab) ClickSelector(ctx context.Context, selector string) error {
	if err := t.checkRefFreshness(selector); err != nil {
		return err
	}
	_, _ = t.cdp.Call(ctx, t.sessionID, "Page.bringToFront", nil)
	selJSON, _ := json.Marshal(selector)
	expr := fmt.Sprintf(`(() => {
		const matches = document.querySelectorAll(%s);
		if (matches.length === 0) return { status: 'not_found' };
		if (matches.length > 1) return { status: 'ambiguous', count: matches.length };
		const el = matches[0];
		el.scrollIntoView({ block: 'center', inline: 'center', behavior: 'instant' });
		const r = el.getBoundingClientRect();
		window.__conduitLastClickHit = false;
		el.addEventListener('click', () => { window.__conduitLastClickHit = true; }, { once: true, capture: true });
		return { status: 'ok', x: r.left + r.width / 2, y: r.top + r.height / 2, tag: el.tagName };
	})()`, string(selJSON))

	raw, err := t.evalRaw(ctx, expr)
	if err != nil {
		return err
	}
	var pt struct {
		Status string  `json:"status"`
		Count  int     `json:"count"`
		X      float64 `json:"x"`
		Y      float64 `json:"y"`
	}
	if err := json.Unmarshal(raw, &pt); err != nil {
		return err
	}
	switch pt.Status {
	case "not_found":
		return fmt.Errorf("%w: %s", domain.ErrSelectorNotFound, selector)
	case "ambiguous":
		return fmt.Errorf("%w: %q matched %d elements (pass a unique selector or ref from conduit_browser_snapshot)", domain.ErrAmbiguousSelector, selector, pt.Count)
	case "ok":
	default:
		return fmt.Errorf("%w: %s", domain.ErrSelectorNotFound, selector)
	}
	_ = t.DispatchInput(ctx, domain.InputEvent{Kind: "mouse_move", X: pt.X, Y: pt.Y})
	if err := t.DispatchInput(ctx, domain.InputEvent{Kind: "mouse_down", X: pt.X, Y: pt.Y, Button: "left", ClickCount: 1}); err != nil {
		return err
	}
	if err := t.DispatchInput(ctx, domain.InputEvent{Kind: "mouse_up", X: pt.X, Y: pt.Y, Button: "left", ClickCount: 1}); err != nil {
		return err
	}
	// If the headless compositor dropped the mouse event (e.g. unfocused Linux headless tab),
	// fall back to a single DOM click without double-firing.
	fallbackExpr := fmt.Sprintf(`(() => {
		if (window.__conduitLastClickHit) return true;
		const el = document.querySelector(%s);
		if (el && typeof el.click === 'function') { el.click(); return true; }
		return false;
	})()`, string(selJSON))
	_, _ = t.evalRaw(ctx, fallbackExpr)
	return nil
}

// TypeSelector focuses an input/editable element matching selector (or types
// into the active element if selector is empty), inserts text, and optionally
// presses Enter.
func (t *CDPTab) TypeSelector(ctx context.Context, selector, text string, clearFirst, submit bool) error {
	_, _ = t.cdp.Call(ctx, t.sessionID, "Page.bringToFront", nil)
	if strings.TrimSpace(selector) != "" {
		if err := t.checkRefFreshness(selector); err != nil {
			return err
		}
		selJSON, _ := json.Marshal(selector)
		clearFlag := "false"
		if clearFirst {
			clearFlag = "true"
		}
		expr := fmt.Sprintf(`(() => {
			const matches = document.querySelectorAll(%s);
			if (matches.length === 0) return { status: 'not_found' };
			if (matches.length > 1) return { status: 'ambiguous', count: matches.length };
			const el = matches[0];
			el.scrollIntoView({ block: 'center', inline: 'center', behavior: 'instant' });
			el.focus();
			if (%s && 'value' in el) {
				el.value = '';
				el.dispatchEvent(new Event('input', { bubbles: true }));
			}
			return { status: 'ok' };
		})()`, string(selJSON), clearFlag)
		raw, err := t.evalRaw(ctx, expr)
		if err != nil {
			return err
		}
		var res struct {
			Status string `json:"status"`
			Count  int    `json:"count"`
		}
		if err := json.Unmarshal(raw, &res); err != nil {
			return err
		}
		switch res.Status {
		case "ambiguous":
			return fmt.Errorf("%w: %q matched %d elements (pass a unique selector or ref from conduit_browser_snapshot)", domain.ErrAmbiguousSelector, selector, res.Count)
		case "ok":
		default:
			return fmt.Errorf("%w: %s", domain.ErrSelectorNotFound, selector)
		}
	}
	if text != "" {
		if err := t.DispatchInput(ctx, domain.InputEvent{Kind: "text", Text: text}); err != nil {
			return err
		}
	}
	if submit {
		t.mu.Lock()
		prevURL := t.url
		t.mu.Unlock()
		_ = t.DispatchInput(ctx, domain.InputEvent{Kind: "key_down", Key: "Enter", Code: "Enter", Text: "\r"})
		_ = t.DispatchInput(ctx, domain.InputEvent{Kind: "key_up", Key: "Enter", Code: "Enter"})
		t.WaitForPostActionNavigation(ctx, prevURL, 3*time.Second)
	}
	return nil
}

// WaitForPostActionNavigation waits briefly after a click or Enter submit to
// detect whether the action triggered a page navigation, and if so waits up to
// maxWait for loading to settle and refreshes the tab's live URL and title.
func (t *CDPTab) WaitForPostActionNavigation(ctx context.Context, prevURL string, maxWait time.Duration) {
	if maxWait <= 0 {
		maxWait = 3 * time.Second
	}
	detectDeadline := time.Now().Add(250 * time.Millisecond)
	navDetected := false
	for time.Now().Before(detectDeadline) {
		t.mu.Lock()
		loading := t.loading
		curURL := t.url
		closed := t.closed
		t.mu.Unlock()
		if closed {
			return
		}
		if loading || (prevURL != "" && curURL != prevURL) {
			navDetected = true
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(30 * time.Millisecond):
		}
	}
	if !navDetected {
		return
	}

	settleDeadline := time.Now().Add(maxWait)
	for time.Now().Before(settleDeadline) {
		t.mu.Lock()
		loading := t.loading
		closed := t.closed
		t.mu.Unlock()
		if closed || !loading {
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(50 * time.Millisecond):
		}
	}

	// Pull fresh location.href and document.title so SPA / form navigations
	// never return stale metadata even before Page.frameNavigated arrives.
	if raw, err := t.evalRaw(ctx, `({url: String(location.href || ''), title: String(document.title || '')})`); err == nil {
		var meta struct {
			URL   string `json:"url"`
			Title string `json:"title"`
		}
		if json.Unmarshal(raw, &meta) == nil && meta.URL != "" {
			cleanURL, _ := rules.RedactURL(meta.URL, t.redactor)
			t.mu.Lock()
			t.url = cleanURL
			if strings.TrimSpace(meta.Title) != "" {
				t.title = meta.Title
			} else if cleanURL != "" && cleanURL != "about:blank" {
				t.title = cleanURL
			}
			t.mu.Unlock()
		}
	}
}

// HitTest inspects the DOM element at viewport (x, y) for right-click menu actions.
func (t *CDPTab) HitTest(ctx context.Context, x, y float64) (domain.HitTestResult, error) {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return domain.HitTestResult{}, domain.ErrTabClosed
	}
	t.mu.Unlock()

	expr := fmt.Sprintf(`(() => {
		const el = document.elementFromPoint(%f, %f);
		const sel = (window.getSelection && window.getSelection().toString()) || '';
		if (!el) return { selection_text: sel };
		const link = el.closest ? el.closest('a[href]') : null;
		const tag = (el.tagName || '').toLowerCase();
		const isEditable = tag === 'input' || tag === 'textarea' || Boolean(el.isContentEditable);
		let selector = tag;
		if (el.id) selector += '#' + el.id;
		else if (typeof el.className === 'string' && el.className.trim()) {
			selector += '.' + el.className.trim().split(/\s+/).slice(0, 2).join('.');
		}
		return {
			tag_name: tag,
			selector,
			link_url: link && link.href ? link.href : '',
			selection_text: sel.slice(0, 2048),
			is_editable: isEditable
		};
	})()`, x, y)

	raw, err := t.evalRaw(ctx, expr)
	if err != nil {
		return domain.HitTestResult{}, err
	}
	var out domain.HitTestResult
	if err := json.Unmarshal(raw, &out); err != nil {
		return domain.HitTestResult{}, err
	}
	if out.LinkURL != "" {
		out.LinkURL, _ = rules.RedactURL(out.LinkURL, t.redactor)
	}
	return out, nil
}

// InspectElement extracts rich, redacted DOM metadata (stable CSS selector,
// DOM path, HTML snippet, computed styles, bounding rect) at viewport (x, y)
// for Annotate Mode / Element Picker (CON-14).
func (t *CDPTab) InspectElement(ctx context.Context, x, y float64) (domain.ElementInspection, error) {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return domain.ElementInspection{}, domain.ErrTabClosed
	}
	vw, vh, curURL, title := t.width, t.height, t.url, t.title
	t.mu.Unlock()

	expr := fmt.Sprintf(`(() => {
		const el = document.elementFromPoint(%f, %f);
		if (!el) return null;
		const cssEsc = (s) => (window.CSS && CSS.escape) ? CSS.escape(s) : String(s).replace(/([^a-zA-Z0-9_-])/g, '\\$1');
		const segFor = (node) => {
			const tag = (node.tagName || '').toLowerCase();
			if (node.id) return '#' + cssEsc(node.id);
			const tidAttr = node.getAttribute ? (node.getAttribute('data-testid') ? 'data-testid' : (node.getAttribute('data-test-id') ? 'data-test-id' : '')) : '';
			if (tidAttr) {
				const testId = node.getAttribute(tidAttr);
				return tag + '[' + tidAttr + '="' + testId.replace(/\\/g, '\\\\').replace(/"/g, '\\"') + '"]';
			}
			let s = tag;
			if (typeof node.className === 'string' && node.className.trim()) {
				const cls = node.className.trim().split(/\s+/).filter(Boolean).slice(0, 2);
				if (cls.length) s += '.' + cls.map(cssEsc).join('.');
			}
			const parent = node.parentElement;
			if (parent) {
				const siblings = Array.from(parent.children).filter(c => c.tagName === node.tagName);
				if (siblings.length > 1) s += ':nth-of-type(' + (siblings.indexOf(node) + 1) + ')';
			}
			return s;
		};
		const parts = [];
		let cur = el;
		while (cur && cur.nodeType === 1 && parts.length < 6) {
			const seg = segFor(cur);
			parts.unshift(seg);
			if (seg.startsWith('#') || seg.includes('data-testid')) break;
			cur = cur.parentElement;
		}
		const r = el.getBoundingClientRect();
		const cs = window.getComputedStyle(el);
		const html = (el.outerHTML || '').replace(/\s+/g, ' ').slice(0, 420);
		return {
			tag_name: (el.tagName || '').toLowerCase(),
			selector: parts.join(' > '),
			dom_path: parts.join(' > '),
			html_snippet: html,
			computed_styles: {
				display: cs.display,
				position: cs.position,
				color: cs.color,
				backgroundColor: cs.backgroundColor,
				fontSize: cs.fontSize,
				fontFamily: (cs.fontFamily || '').split(',')[0].trim(),
				padding: cs.padding,
				margin: cs.margin,
			},
			rect: { x: r.left, y: r.top, width: r.width, height: r.height },
			pin_x: %f,
			pin_y: %f,
			viewport_width: window.innerWidth || %d,
			viewport_height: window.innerHeight || %d,
		};
	})()`, x, y, x, y, vw, vh)

	raw, err := t.evalRaw(ctx, expr)
	if err != nil {
		return domain.ElementInspection{}, err
	}
	if len(raw) == 0 || string(raw) == "null" {
		return domain.ElementInspection{}, domain.ErrSelectorNotFound
	}
	var out domain.ElementInspection
	if err := json.Unmarshal(raw, &out); err != nil {
		return domain.ElementInspection{}, err
	}
	cleanURL, n1 := rules.RedactURL(curURL, t.redactor)
	cleanHTML, n2 := rules.RedactText(out.HTMLSnippet, t.redactor)
	out.URL = cleanURL
	out.Title = title
	out.HTMLSnippet = cleanHTML
	out.RedactionCount = n1 + n2
	return out, nil
}

// Evaluate runs a JavaScript expression in the tab and returns the redacted value.
func (t *CDPTab) Evaluate(ctx context.Context, expression string) (string, int, error) {
	raw, err := t.evalRaw(ctx, expression)
	if err != nil {
		return "", 0, err
	}
	clean, count := rules.RedactText(string(raw), t.redactor)
	return clean, count, nil
}

func (t *CDPTab) evalRaw(ctx context.Context, expression string) (json.RawMessage, error) {
	raw, err := t.cdp.Call(ctx, t.sessionID, "Runtime.evaluate", map[string]any{
		"expression":    expression,
		"returnByValue": true,
		"awaitPromise":  true,
	})
	if err != nil {
		return nil, err
	}
	var resp struct {
		Result struct {
			Type        string          `json:"type"`
			Value       json.RawMessage `json:"value"`
			Description string          `json:"description"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text string `json:"text"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	if resp.ExceptionDetails != nil {
		return nil, errors.New(resp.ExceptionDetails.Text)
	}
	if len(resp.Result.Value) == 0 {
		return json.RawMessage("null"), nil
	}
	return resp.Result.Value, nil
}

// PageSnapshot extracts redacted visible page text (with offset pagination),
// optional HTML, and prioritized visible interactive elements (main content
// first, hidden elements excluded) from the current document or selector.
func (t *CDPTab) PageSnapshot(ctx context.Context, opts domain.PageSnapshotOptions) (domain.PageSnapshot, error) {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return domain.PageSnapshot{}, domain.ErrTabClosed
	}
	w, h, u, title := t.width, t.height, t.url, t.title
	startRef := t.refCounter + 1
	t.mu.Unlock()

	maxTextBytes := opts.MaxChars
	if maxTextBytes <= 0 {
		maxTextBytes = 16 * 1024
	}
	if maxTextBytes > 32*1024 {
		maxTextBytes = 32 * 1024
	}
	offset := opts.Offset
	if offset < 0 {
		offset = 0
	}
	maxElements := opts.MaxElements
	if maxElements <= 0 {
		maxElements = 60
	}
	if maxElements > 150 {
		maxElements = 150
	}

	selJSON, _ := json.Marshal(strings.TrimSpace(opts.Selector))
	expr := fmt.Sprintf(`(() => {
		const sel = %s;
		const includeHTML = %v;
		const maxChars = %d;
		const offset = %d;
		const maxElements = %d;
		const startRef = %d;
		const root = sel ? document.querySelector(sel) : (document.body || document.documentElement);
		if (sel && !root) return { not_found: true };
		const esc = (s) => (window.CSS && CSS.escape) ? CSS.escape(s) : String(s).replace(/([!"#$%%&'()*+,./:;<=>?@[\\\]^`+"`"+`{|}~])/g, '\\$1');
		const isUnique = (cand) => {
			if (!cand) return false;
			try { return document.querySelectorAll(cand).length === 1; } catch (_) { return false; }
		};
		const buildSel = (el, ref) => {
			if (!el || el.nodeType !== 1) return '';
			const tag = el.tagName.toLowerCase();
			if (el.id) {
				const byId = '#' + esc(el.id);
				if (isUnique(byId)) return byId;
			}
			for (const attr of ['data-testid', 'data-test-id', 'aria-label', 'name']) {
				const v = el.getAttribute(attr);
				if (v && v.length <= 120) {
					const cand = tag + '[' + attr + '="' + v.replace(/\\/g, '\\\\').replace(/"/g, '\\"') + '"]';
					if (isUnique(cand)) return cand;
				}
			}
			if (tag === 'a') {
				const rawHref = el.getAttribute('href');
				if (rawHref && rawHref.length <= 240) {
					const cand = 'a[href="' + rawHref.replace(/\\/g, '\\\\').replace(/"/g, '\\"') + '"]';
					if (isUnique(cand)) return cand;
				}
			}
			const parts = [];
			let cur = el;
			while (cur && cur.nodeType === 1 && cur !== document.documentElement) {
				let seg = cur.tagName.toLowerCase();
				if (cur.id) {
					parts.unshift('#' + esc(cur.id));
					const joined = parts.join(' > ');
					if (isUnique(joined)) return joined;
					break;
				}
				const parent = cur.parentElement;
				if (parent) {
					const siblings = Array.from(parent.children).filter((c) => c.tagName === cur.tagName);
					if (siblings.length > 1) seg += ':nth-of-type(' + (siblings.indexOf(cur) + 1) + ')';
				}
				parts.unshift(seg);
				const joined = parts.join(' > ');
				if (isUnique(joined)) return joined;
				cur = parent;
			}
			return '[data-conduit-ref="' + ref + '"]';
		};
		const classifyVisibility = (el) => {
			if (!el || el.nodeType !== 1) return 'skip';
			if (el.closest('[hidden], [aria-hidden="true"]')) return 'hidden';
			const tag = el.tagName.toLowerCase();
			const inputType = tag === 'input' ? String(el.getAttribute('type') || 'text').toLowerCase() : '';
			if (tag === 'input' && inputType === 'hidden') return 'skip';
			const rect = el.getBoundingClientRect();
			const cs = window.getComputedStyle(el);
			if (!cs || cs.display === 'none' || cs.visibility === 'hidden') return 'hidden';
			const opacityZero = parseFloat(cs.opacity || '1') === 0;
			// Styled checkboxes and radios commonly use opacity:0 over a styled label/::after.
			if (opacityZero && (inputType === 'checkbox' || inputType === 'radio') && (rect.width > 0 || rect.height > 0)) {
				return 'visible';
			}
			if (opacityZero || rect.width <= 0 || rect.height <= 0) return 'hidden';
			return 'visible';
		};
		const rawText = root ? String(root.innerText || root.textContent || '') : '';
		const cleanText = rawText.replace(/\n{3,}/g, '\n\n').trim();
		const totalChars = cleanText.length;
		const safeOffset = Math.min(offset, totalChars);
		const text = cleanText.slice(safeOffset, safeOffset + maxChars);
		const nextOffset = safeOffset + text.length;
		const truncated = nextOffset < totalChars;
		let html = '';
		if (includeHTML && root) {
			const rawHTML = String(root.outerHTML || '');
			html = rawHTML.length > 16384 ? rawHTML.slice(0, 16384) : rawHTML;
		}
		for (const stale of document.querySelectorAll('[data-conduit-ref]')) {
			stale.removeAttribute('data-conduit-ref');
		}
		const primary = [];
		const secondary = [];
		const chrome = [];
		const hiddenBucket = [];
		if (root) {
			const nodes = root.querySelectorAll('a[href], button, input, textarea, select, [role="button"], [role="link"], [role="tab"], [role="checkbox"]');
			const vw = window.innerWidth || 1280;
			const vh = window.innerHeight || 800;
			for (const el of nodes) {
				const vis = classifyVisibility(el);
				if (vis === 'skip') continue;
				const rect = el.getBoundingClientRect();
				const tag = el.tagName.toLowerCase();
				const inputType = tag === 'input' ? String(el.getAttribute('type') || 'text').toLowerCase() : '';
				let label = String(el.innerText || el.getAttribute('aria-label') || el.getAttribute('title') || el.value || '').replace(/\s+/g, ' ').trim().slice(0, 120);
				if (!label && el.id) {
					const lbl = document.querySelector('label[for="' + esc(el.id) + '"]');
					if (lbl) label = String(lbl.innerText || '').replace(/\s+/g, ' ').trim().slice(0, 120);
				}
				if (!label && (inputType === 'checkbox' || inputType === 'radio' || tag === 'button')) {
					const parentText = el.parentElement ? String(el.parentElement.innerText || '').replace(/\s+/g, ' ').trim().slice(0, 80) : '';
					if (parentText) label = parentText;
				}
				const href = tag === 'a' ? String(el.href || '').slice(0, 240) : '';
				const isCheckable = (tag === 'input' && (inputType === 'checkbox' || inputType === 'radio')) || el.getAttribute('role') === 'checkbox';
				let rowCtx = '';
				const container = el.closest('li, tr, [role="listitem"], [role="row"], article');
				if (container) {
					const rawCtx = String(container.innerText || '').replace(/\s+/g, ' ').trim().slice(0, 100);
					if (rawCtx && rawCtx !== label) rowCtx = rawCtx;
				}
				const entry = {
					el,
					tag,
					role: String(el.getAttribute('role') || ''),
					text: label,
					context: rowCtx,
					href,
					placeholder: String(el.getAttribute('placeholder') || '').slice(0, 80),
					input_type: inputType,
					checked: isCheckable ? Boolean(el.checked || el.getAttribute('aria-checked') === 'true') : undefined,
					hidden: vis === 'hidden',
				};
				if (vis === 'hidden') {
					hiddenBucket.push(entry);
					continue;
				}
				const inChrome = Boolean(el.closest('header, nav, footer, [role="navigation"], [role="banner"]'));
				const inMain = !inChrome && Boolean(el.closest('main, [role="main"], article, [role="dialog"], section'));
				const inViewport = rect.bottom >= 0 && rect.top <= vh && rect.right >= 0 && rect.left <= vw;
				if (inMain) {
					primary.push(entry);
				} else if (!inChrome && inViewport) {
					secondary.push(entry);
				} else {
					chrome.push(entry);
				}
			}
		}
		const ranked = primary.concat(secondary, chrome, hiddenBucket);
		const totalElements = ranked.length;
		const chosen = ranked.slice(0, maxElements);
		const elements = chosen.map((entry, idx) => {
			const ref = 'e' + (startRef + idx);
			entry.el.setAttribute('data-conduit-ref', ref);
			const out = {
				ref,
				tag: entry.tag,
				role: entry.role,
				text: entry.text,
				context: entry.context,
				href: entry.href,
				placeholder: entry.placeholder,
				input_type: entry.input_type,
				hidden: entry.hidden,
				selector: buildSel(entry.el, ref),
			};
			if (entry.checked !== undefined) out.checked = entry.checked;
			return out;
		});
		const elementsTruncated = totalElements > elements.length;
		return {
			url: String(location.href || ''),
			title: String(document.title || ''),
			text,
			html,
			offset: safeOffset,
			total_chars: totalChars,
			next_offset: truncated ? nextOffset : 0,
			truncated,
			elements,
			total_elements: totalElements,
			elements_truncated: elementsTruncated,
		};
	})()`, string(selJSON), opts.IncludeHTML, maxTextBytes, offset, maxElements, startRef)

	raw, err := t.evalRaw(ctx, expr)
	if err != nil {
		return domain.PageSnapshot{}, err
	}
	var parsed struct {
		NotFound          bool                        `json:"not_found"`
		URL               string                      `json:"url"`
		Title             string                      `json:"title"`
		Text              string                      `json:"text"`
		HTML              string                      `json:"html"`
		Offset            int                         `json:"offset"`
		TotalChars        int                         `json:"total_chars"`
		NextOffset        int                         `json:"next_offset"`
		Truncated         bool                        `json:"truncated"`
		Elements          []domain.InteractiveElement `json:"elements"`
		TotalElements     int                         `json:"total_elements"`
		ElementsTruncated bool                        `json:"elements_truncated"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return domain.PageSnapshot{}, err
	}
	if parsed.NotFound {
		return domain.PageSnapshot{}, fmt.Errorf("%w: %s", domain.ErrSelectorNotFound, opts.Selector)
	}

	if n := uint64(len(parsed.Elements)); n > 0 {
		t.mu.Lock()
		endRef := startRef + n - 1
		if endRef > t.refCounter {
			t.refCounter = endRef
		}
		t.activeRefStart = startRef
		t.activeRefEnd = endRef
		t.mu.Unlock()
	} else {
		t.mu.Lock()
		t.activeRefStart = 0
		t.activeRefEnd = 0
		t.mu.Unlock()
	}

	pageURL := parsed.URL
	if strings.TrimSpace(pageURL) == "" {
		pageURL = u
	}
	cleanURL, _ := rules.RedactURL(pageURL, t.redactor)
	pageTitle := strings.TrimSpace(parsed.Title)
	if pageTitle == "" {
		if cleanURL != "" && cleanURL != "about:blank" {
			pageTitle = cleanURL
		} else {
			pageTitle = title
		}
	}
	cleanText := parsed.Text
	cleanHTML := parsed.HTML
	if t.redactor != nil {
		cleanText = t.redactor.Redact(cleanText).Text
		if cleanHTML != "" {
			cleanHTML = t.redactor.Redact(cleanHTML).Text
		}
		for i := range parsed.Elements {
			if parsed.Elements[i].Href != "" {
				parsed.Elements[i].Href, _ = rules.RedactURL(parsed.Elements[i].Href, t.redactor)
			}
			if parsed.Elements[i].Text != "" {
				parsed.Elements[i].Text = t.redactor.Redact(parsed.Elements[i].Text).Text
			}
			if parsed.Elements[i].Context != "" {
				parsed.Elements[i].Context = t.redactor.Redact(parsed.Elements[i].Context).Text
			}
		}
	}

	return domain.PageSnapshot{
		TabID:             t.tabID,
		URL:               cleanURL,
		Title:             pageTitle,
		Text:              cleanText,
		HTML:              cleanHTML,
		Offset:            parsed.Offset,
		TotalChars:        parsed.TotalChars,
		NextOffset:        parsed.NextOffset,
		Truncated:         parsed.Truncated,
		Elements:          parsed.Elements,
		TotalElements:     parsed.TotalElements,
		ElementsTruncated: parsed.ElementsTruncated,
		ViewportWidth:     w,
		ViewportHeight:    h,
		CapturedAt:        time.Now().UTC(),
	}, nil
}

// Screenshot captures a PNG (default) or JPEG screenshot of the tab viewport (or full page).
func (t *CDPTab) Screenshot(ctx context.Context, fullPage bool, format string) (domain.ScreenshotResult, error) {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return domain.ScreenshotResult{}, domain.ErrTabClosed
	}
	w, h, u, title := t.width, t.height, t.url, t.title
	t.mu.Unlock()

	if format != "jpeg" {
		format = "png"
	}
	params := map[string]any{
		"format":      format,
		"fromSurface": true,
	}
	if format == "jpeg" {
		params["quality"] = 72
	}
	if fullPage {
		params["captureBeyondViewport"] = true
	}
	// Ensure background tabs activate their compositor surface before capture
	// (prevents Page.captureScreenshot from stalling under --headless=new).
	var raw json.RawMessage
	var err error
	for attempt := 0; attempt < 8; attempt++ {
		if t.targetID != "" {
			_, _ = t.cdp.Call(ctx, "", "Target.activateTarget", map[string]any{"targetId": t.targetID})
		}
		_, _ = t.cdp.Call(ctx, t.sessionID, "Page.bringToFront", nil)
		raw, err = t.cdp.Call(ctx, t.sessionID, "Page.captureScreenshot", params)
		if err == nil || !isTransientPageNotAttachedErr(err) {
			break
		}
		select {
		case <-ctx.Done():
			return domain.ScreenshotResult{}, ctx.Err()
		case <-time.After(150 * time.Millisecond):
		}
	}
	if err != nil {
		return domain.ScreenshotResult{}, err
	}
	var res struct {
		Data string `json:"data"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return domain.ScreenshotResult{}, err
	}
	cleanURL, _ := rules.RedactURL(u, t.redactor)
	return domain.ScreenshotResult{
		TabID:          t.tabID,
		URL:            cleanURL,
		Title:          title,
		MimeType:       "image/" + format,
		DataBase64:     res.Data,
		ViewportWidth:  w,
		ViewportHeight: h,
		CapturedAt:     time.Now().UTC(),
	}, nil
}

// Logs returns a defensive copy of redacted console and network telemetry.
func (t *CDPTab) Logs(limit int) domain.LogsSnapshot {
	return t.LogsFiltered(limit, false)
}

// LogsFiltered returns redacted console and network telemetry. When errorsOnly
// is true, it reads from the dedicated error/warning buffers so high-volume
// 200 OK traffic never evicts earlier 4xx/5xx/failed requests or console errors.
func (t *CDPTab) LogsFiltered(limit int, errorsOnly bool) domain.LogsSnapshot {
	t.mu.Lock()
	defer t.mu.Unlock()
	if limit <= 0 || limit > rules.MaxLogEntries {
		limit = 100
	}
	consoleSrc := t.console
	networkSrc := t.network
	if errorsOnly {
		consoleSrc = t.consoleErrors
		networkSrc = t.networkErrors
	}
	cStart := 0
	if len(consoleSrc) > limit {
		cStart = len(consoleSrc) - limit
	}
	nStart := 0
	if len(networkSrc) > limit {
		nStart = len(networkSrc) - limit
	}
	consoleCopy := make([]domain.ConsoleEntry, len(consoleSrc)-cStart)
	copy(consoleCopy, consoleSrc[cStart:])
	networkCopy := make([]domain.NetworkEntry, len(networkSrc)-nStart)
	copy(networkCopy, networkSrc[nStart:])
	cleanURL, _ := rules.RedactURL(t.url, t.redactor)
	return domain.LogsSnapshot{
		TabID:           t.tabID,
		URL:             cleanURL,
		Console:         consoleCopy,
		Network:         networkCopy,
		TotalRedactions: t.totalRedactions,
	}
}

// SubscribeFrames attaches a live screencast consumer and starts CDP screencast
// on the first subscriber. Returns the frame channel and an unsubscribe func.
func (t *CDPTab) SubscribeFrames(ctx context.Context) (<-chan domain.Frame, func(), error) {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return nil, nil, domain.ErrTabClosed
	}
	t.nextSubID++
	subID := t.nextSubID
	ch := make(chan domain.Frame, 4)
	if t.lastFrame != nil {
		ch <- *t.lastFrame
	}
	t.subscribers[subID] = ch
	needStart := !t.screencasting
	w, h := t.width, t.height
	if needStart {
		t.screencasting = true
	}
	t.mu.Unlock()

	if needStart {
		if err := t.startScreencast(ctx, w, h); err != nil {
			t.mu.Lock()
			delete(t.subscribers, subID)
			if len(t.subscribers) == 0 {
				t.screencasting = false
			}
			t.mu.Unlock()
			return nil, nil, err
		}
		// Trigger an immediate initial screenshot frame if the page is static (e.g. about:blank).
		go t.emitBootstrapFrame()
	}

	unsub := func() {
		t.mu.Lock()
		delete(t.subscribers, subID)
		needStop := len(t.subscribers) == 0 && t.screencasting && !t.closed
		if needStop {
			t.screencasting = false
		}
		t.mu.Unlock()
		if needStop {
			stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_, _ = t.cdp.Call(stopCtx, t.sessionID, "Page.stopScreencast", nil)
		}
	}
	return ch, unsub, nil
}

func isTransientPageNotAttachedErr(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(strings.ToLower(err.Error()), "not attached to an active page")
}

func (t *CDPTab) startScreencast(ctx context.Context, width, height int) error {
	params := map[string]any{
		"format":        "jpeg",
		"quality":       90,
		"maxWidth":      width * 2,
		"maxHeight":     height * 2,
		"everyNthFrame": 1,
	}
	var lastErr error
	// Headless Chromium can transiently return "Not attached to an active page"
	// during a cross-process RenderFrameHost swap or immediately after switching
	// focus back from another tab. Activate the target and retry briefly.
	for attempt := 0; attempt < 12; attempt++ {
		if t.targetID != "" {
			_, _ = t.cdp.Call(ctx, "", "Target.activateTarget", map[string]any{"targetId": t.targetID})
		}
		_, _ = t.cdp.Call(ctx, t.sessionID, "Page.bringToFront", nil)
		// Stream high-quality 2x JPEG during active motion/resize for low latency,
		// paired with lossless PNG settle frames on load/resize completion.
		_, err := t.cdp.Call(ctx, t.sessionID, "Page.startScreencast", params)
		if err == nil {
			return nil
		}
		lastErr = err
		if !isTransientPageNotAttachedErr(err) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(150 * time.Millisecond):
		}
	}
	return lastErr
}

func (t *CDPTab) emitBootstrapFrame() {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	raw, err := t.cdp.Call(ctx, t.sessionID, "Page.captureScreenshot", map[string]any{
		"format":      "png",
		"fromSurface": true,
	})
	if err != nil {
		return
	}
	var res struct {
		Data string `json:"data"`
	}
	if json.Unmarshal(raw, &res) != nil || res.Data == "" {
		return
	}
	t.mu.Lock()
	w, h := t.width, t.height
	t.mu.Unlock()
	t.broadcastFrame(domain.Frame{
		TabID:     t.tabID,
		Seq:       t.frameSeq.Add(1),
		MimeType:  "image/png",
		Data:      res.Data,
		Width:     w,
		Height:    h,
		Timestamp: time.Now().UTC(),
	})
}

func (t *CDPTab) broadcastFrame(frame domain.Frame) {
	t.mu.Lock()
	t.lastFrame = &frame
	for _, ch := range t.subscribers {
		select {
		case ch <- frame:
		default:
			// Drop stale frame so slow clients stay at head of stream.
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- frame:
			default:
			}
		}
	}
	t.mu.Unlock()
}

// Close closes the CDP page target and releases all subscriber channels.
func (t *CDPTab) Close(ctx context.Context) error {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return nil
	}
	t.closed = true
	t.screencasting = false
	for id, ch := range t.subscribers {
		close(ch)
		delete(t.subscribers, id)
	}
	t.mu.Unlock()

	t.cdp.RegisterSessionHandler(t.sessionID, nil)
	if ctx == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
	}
	_, err := t.cdp.Call(ctx, "", "Target.closeTarget", map[string]any{"targetId": t.targetID})
	return err
}

func (t *CDPTab) handleEvent(method string, params json.RawMessage) {
	switch method {
	case "Page.screencastFrame":
		var ev struct {
			Data      string `json:"data"`
			SessionID int    `json:"sessionId"`
			Metadata  struct {
				DeviceWidth  float64 `json:"deviceWidth"`
				DeviceHeight float64 `json:"deviceHeight"`
			} `json:"metadata"`
		}
		if json.Unmarshal(params, &ev) != nil {
			return
		}
		go func(ackID int) {
			ackCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_, _ = t.cdp.Call(ackCtx, t.sessionID, "Page.screencastFrameAck", map[string]any{"sessionId": ackID})
		}(ev.SessionID)

		t.mu.Lock()
		// Always report the tab's CSS logical viewport dimensions so client
		// pointer coordinates map 1:1 to Input.dispatchMouseEvent regardless of DPR.
		w, h := t.width, t.height
		t.mu.Unlock()

		t.broadcastFrame(domain.Frame{
			TabID:     t.tabID,
			Seq:       t.frameSeq.Add(1),
			MimeType:  "image/jpeg",
			Data:      ev.Data,
			Width:     w,
			Height:    h,
			Timestamp: time.Now().UTC(),
		})

	case "Page.frameStartedLoading":
		var ev struct {
			FrameID string `json:"frameId"`
		}
		if json.Unmarshal(params, &ev) != nil {
			return
		}
		t.mu.Lock()
		isMain := t.mainFrameID == "" || ev.FrameID == t.mainFrameID
		if isMain {
			t.loading = true
		}
		t.mu.Unlock()
		if isMain {
			t.notifyMeta()
		}

	case "Page.loadEventFired":
		t.mu.Lock()
		t.loading = false
		wasScreencasting := t.screencasting
		t.mu.Unlock()
		t.notifyMeta()
		t.refreshHistoryAsync()
		if wasScreencasting {
			go t.emitBootstrapFrame()
		}

	case "Page.frameStoppedLoading":
		var ev struct {
			FrameID string `json:"frameId"`
		}
		if json.Unmarshal(params, &ev) != nil {
			return
		}
		t.mu.Lock()
		isMain := t.mainFrameID == "" || ev.FrameID == t.mainFrameID
		wasScreencasting := t.screencasting
		if isMain {
			t.loading = false
		}
		t.mu.Unlock()
		if isMain {
			t.notifyMeta()
			t.refreshHistoryAsync()
			if wasScreencasting {
				go t.emitBootstrapFrame()
			}
		}

	case "Page.navigatedWithinDocument":
		var ev struct {
			FrameID string `json:"frameId"`
			URL     string `json:"url"`
		}
		if json.Unmarshal(params, &ev) == nil && ev.URL != "" {
			t.mu.Lock()
			isMain := t.mainFrameID == "" || ev.FrameID == t.mainFrameID
			if isMain {
				t.url = ev.URL
				t.loading = false
			}
			t.mu.Unlock()
			if isMain {
				t.notifyMeta()
				t.refreshHistoryAsync()
			}
		}

	case "Page.frameNavigated":
		var ev struct {
			Frame struct {
				ID       string `json:"id"`
				ParentID string `json:"parentId"`
				URL      string `json:"url"`
			} `json:"frame"`
		}
		if json.Unmarshal(params, &ev) == nil && ev.Frame.ParentID == "" && ev.Frame.URL != "" {
			t.mu.Lock()
			if ev.Frame.ID != "" {
				t.mainFrameID = ev.Frame.ID
			}
			t.url = ev.Frame.URL
			t.mu.Unlock()
			t.refreshHistoryAsync()
		}

	case "Runtime.consoleAPICalled":
		var ev struct {
			Type string `json:"type"`
			Args []struct {
				Type        string          `json:"type"`
				Value       json.RawMessage `json:"value"`
				Description string          `json:"description"`
			} `json:"args"`
			StackTrace *struct {
				CallFrames []struct {
					URL        string `json:"url"`
					LineNumber int    `json:"lineNumber"`
				} `json:"callFrames"`
			} `json:"stackTrace"`
		}
		if json.Unmarshal(params, &ev) != nil {
			return
		}
		parts := make([]string, 0, len(ev.Args))
		for _, a := range ev.Args {
			if a.Description != "" {
				parts = append(parts, a.Description)
			} else if len(a.Value) > 0 {
				var s string
				if json.Unmarshal(a.Value, &s) == nil {
					parts = append(parts, s)
				} else {
					parts = append(parts, string(a.Value))
				}
			}
		}
		rawText := strings.Join(parts, " ")
		cleanText, count := rules.RedactText(rawText, t.redactor)
		srcURL := ""
		lineNo := 0
		if ev.StackTrace != nil && len(ev.StackTrace.CallFrames) > 0 {
			srcURL, _ = rules.RedactURL(ev.StackTrace.CallFrames[0].URL, t.redactor)
			lineNo = ev.StackTrace.CallFrames[0].LineNumber + 1
		}
		t.appendConsole(domain.ConsoleEntry{
			Level:          normalizeConsoleLevel(ev.Type),
			Text:           cleanText,
			Source:         "console",
			URL:            srcURL,
			LineNumber:     lineNo,
			RedactionCount: count,
			Timestamp:      time.Now().UTC(),
		})

	case "Log.entryAdded":
		var ev struct {
			Entry struct {
				Source     string `json:"source"`
				Level      string `json:"level"`
				Text       string `json:"text"`
				URL        string `json:"url"`
				LineNumber int    `json:"lineNumber"`
			} `json:"entry"`
		}
		if json.Unmarshal(params, &ev) != nil {
			return
		}
		cleanText, count := rules.RedactText(ev.Entry.Text, t.redactor)
		cleanURL, urlCount := rules.RedactURL(ev.Entry.URL, t.redactor)
		t.appendConsole(domain.ConsoleEntry{
			Level:          normalizeConsoleLevel(ev.Entry.Level),
			Text:           cleanText,
			Source:         ev.Entry.Source,
			URL:            cleanURL,
			LineNumber:     ev.Entry.LineNumber,
			RedactionCount: count + urlCount,
			Timestamp:      time.Now().UTC(),
		})

	case "Network.requestWillBeSent":
		var ev struct {
			RequestID string `json:"requestId"`
			Type      string `json:"type"`
			Request   struct {
				URL     string            `json:"url"`
				Method  string            `json:"method"`
				Headers map[string]string `json:"headers"`
			} `json:"request"`
		}
		if json.Unmarshal(params, &ev) != nil || ev.RequestID == "" {
			return
		}
		cleanURL, uCount := rules.RedactURL(ev.Request.URL, t.redactor)
		cleanHeaders, hCount := rules.RedactHeaders(ev.Request.Headers, t.redactor)
		t.recordNetworkRequest(domain.NetworkEntry{
			RequestID:      ev.RequestID,
			Method:         ev.Request.Method,
			URL:            cleanURL,
			ResourceType:   ev.Type,
			Headers:        cleanHeaders,
			RedactionCount: uCount + hCount,
			Timestamp:      time.Now().UTC(),
		})

	case "Network.responseReceived":
		var ev struct {
			RequestID string `json:"requestId"`
			Response  struct {
				URL        string            `json:"url"`
				Status     int               `json:"status"`
				StatusText string            `json:"statusText"`
				MimeType   string            `json:"mimeType"`
				Headers    map[string]string `json:"headers"`
			} `json:"response"`
		}
		if json.Unmarshal(params, &ev) != nil || ev.RequestID == "" {
			return
		}
		cleanHeaders, hCount := rules.RedactHeaders(ev.Response.Headers, t.redactor)
		t.updateNetworkResponse(ev.RequestID, ev.Response.Status, ev.Response.StatusText, ev.Response.MimeType, cleanHeaders, hCount)

	case "Network.loadingFailed":
		var ev struct {
			RequestID string `json:"requestId"`
			ErrorText string `json:"errorText"`
		}
		if json.Unmarshal(params, &ev) != nil || ev.RequestID == "" {
			return
		}
		t.markNetworkFailed(ev.RequestID, ev.ErrorText)
	}
}

func (t *CDPTab) refreshHistoryAsync() {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		raw, err := t.cdp.Call(ctx, t.sessionID, "Page.getNavigationHistory", nil)
		if err != nil {
			return
		}
		var hist struct {
			CurrentIndex int `json:"currentIndex"`
			Entries      []struct {
				URL   string `json:"url"`
				Title string `json:"title"`
			} `json:"entries"`
		}
		if json.Unmarshal(raw, &hist) != nil || hist.CurrentIndex < 0 || hist.CurrentIndex >= len(hist.Entries) {
			return
		}
		cur := hist.Entries[hist.CurrentIndex]
		t.mu.Lock()
		if cur.URL != "" {
			t.url = cur.URL
		}
		if strings.TrimSpace(cur.Title) != "" {
			t.title = cur.Title
		} else if cur.URL != "" && cur.URL != "about:blank" {
			cleanURL, _ := rules.RedactURL(cur.URL, t.redactor)
			t.title = cleanURL
		}
		t.canBack = hist.CurrentIndex > 0
		t.canForward = hist.CurrentIndex < len(hist.Entries)-1
		t.mu.Unlock()
		t.notifyMeta()
	}()
}

func (t *CDPTab) notifyMeta() {
	if t.onMetaChange == nil {
		return
	}
	t.mu.Lock()
	title, u, loading, back, fwd := t.title, t.url, t.loading, t.canBack, t.canForward
	t.mu.Unlock()
	t.onMetaChange(title, u, loading, back, fwd)
}

func (t *CDPTab) recordInternalError(msg string) {
	clean, count := rules.RedactText(msg, t.redactor)
	t.appendConsole(domain.ConsoleEntry{
		Level:          "error",
		Text:           clean,
		Source:         "browser",
		RedactionCount: count,
		Timestamp:      time.Now().UTC(),
	})
}

func (t *CDPTab) appendConsole(entry domain.ConsoleEntry) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.consoleSeq++
	entry.Seq = t.consoleSeq
	t.totalRedactions += entry.RedactionCount
	if len(t.console) >= rules.MaxLogEntries {
		t.console = t.console[1:]
	}
	t.console = append(t.console, entry)
	if entry.Level == "error" || entry.Level == "warning" {
		if len(t.consoleErrors) >= rules.MaxLogEntries {
			t.consoleErrors = t.consoleErrors[1:]
		}
		t.consoleErrors = append(t.consoleErrors, entry)
	}
}

func (t *CDPTab) recordNetworkErrorLocked(entry domain.NetworkEntry) {
	for i := len(t.networkErrors) - 1; i >= 0; i-- {
		if t.networkErrors[i].RequestID == entry.RequestID {
			t.networkErrors[i] = entry
			return
		}
	}
	if len(t.networkErrors) >= rules.MaxLogEntries {
		t.networkErrors = t.networkErrors[1:]
	}
	t.networkErrors = append(t.networkErrors, entry)
}

func (t *CDPTab) recordNetworkRequest(entry domain.NetworkEntry) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.networkSeq++
	entry.Seq = t.networkSeq
	t.totalRedactions += entry.RedactionCount
	if len(t.network) >= rules.MaxLogEntries {
		// Evict oldest and shift index map
		t.network = t.network[1:]
		newMap := make(map[string]int, len(t.network))
		for i, item := range t.network {
			newMap[item.RequestID] = i
		}
		t.pendingReqs = newMap
	}
	t.pendingReqs[entry.RequestID] = len(t.network)
	t.network = append(t.network, entry)
}

func (t *CDPTab) updateNetworkResponse(reqID string, status int, statusText, mimeType string, respHeaders map[string]string, redactions int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	idx, ok := t.pendingReqs[reqID]
	if !ok || idx < 0 || idx >= len(t.network) {
		return
	}
	entry := &t.network[idx]
	entry.Status = status
	entry.StatusText = statusText
	entry.MimeType = mimeType
	entry.RedactionCount += redactions
	t.totalRedactions += redactions
	if len(respHeaders) > 0 {
		if entry.Headers == nil {
			entry.Headers = make(map[string]string, len(respHeaders))
		}
		for k, v := range respHeaders {
			entry.Headers["resp:"+k] = v
		}
	}
	if status >= 400 {
		t.recordNetworkErrorLocked(*entry)
	}
}

func (t *CDPTab) markNetworkFailed(reqID, errText string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	idx, ok := t.pendingReqs[reqID]
	if !ok || idx < 0 || idx >= len(t.network) {
		return
	}
	t.network[idx].Failed = true
	t.network[idx].ErrorText = errText
	t.recordNetworkErrorLocked(t.network[idx])
}

func normalizeConsoleLevel(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "warning", "warn":
		return "warning"
	case "error", "assert":
		return "error"
	case "info":
		return "info"
	case "debug", "trace":
		return "debug"
	default:
		return "log"
	}
}

func virtualKeyCode(key string) int {
	switch key {
	case "Backspace":
		return 8
	case "Tab":
		return 9
	case "Enter":
		return 13
	case "Escape":
		return 27
	case " ":
		return 32
	case "PageUp":
		return 33
	case "PageDown":
		return 34
	case "End":
		return 35
	case "Home":
		return 36
	case "ArrowLeft":
		return 37
	case "ArrowUp":
		return 38
	case "ArrowRight":
		return 39
	case "ArrowDown":
		return 40
	case "Delete":
		return 46
	default:
		return 0
	}
}
