package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	appbrowser "github.com/MartinAndreev/conduit/internal/app/browser"
	domain "github.com/MartinAndreev/conduit/internal/browser"
	"github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/mcp/rules"
)

type fakeBrowserPort struct {
	shot          domain.ScreenshotResult
	snapshot      domain.PageSnapshot
	logs          domain.LogsSnapshot
	lastSnapOpts  *domain.PageSnapshotOptions
	lastClickSel  string
	clickErr      error
}

func (f *fakeBrowserPort) ListTabs(context.Context, appbrowser.ListTabsFilter) []domain.Tab {
	return nil
}
func (f *fakeBrowserPort) CreateTab(context.Context, appbrowser.CreateTabRequest) (domain.Tab, error) {
	return domain.Tab{}, nil
}
func (f *fakeBrowserPort) Navigate(context.Context, appbrowser.TabActionScope, string) (domain.Tab, error) {
	return domain.Tab{}, nil
}
func (f *fakeBrowserPort) Back(context.Context, appbrowser.TabActionScope) (domain.Tab, error) {
	return domain.Tab{}, nil
}
func (f *fakeBrowserPort) Forward(context.Context, appbrowser.TabActionScope) (domain.Tab, error) {
	return domain.Tab{}, nil
}
func (f *fakeBrowserPort) Reload(context.Context, appbrowser.TabActionScope) (domain.Tab, error) {
	return domain.Tab{}, nil
}
func (f *fakeBrowserPort) Click(_ context.Context, _ appbrowser.TabActionScope, selector string, _ *float64, _ *float64) (domain.Tab, error) {
	f.lastClickSel = selector
	if f.clickErr != nil {
		return domain.Tab{}, f.clickErr
	}
	return domain.Tab{}, nil
}
func (f *fakeBrowserPort) Type(context.Context, appbrowser.TabActionScope, string, string, bool, bool) (domain.Tab, error) {
	return domain.Tab{}, nil
}
func (f *fakeBrowserPort) Logs(context.Context, appbrowser.TabActionScope, int) (domain.LogsSnapshot, error) {
	return f.logs, nil
}
func (f *fakeBrowserPort) LogsFiltered(context.Context, appbrowser.TabActionScope, int, bool) (domain.LogsSnapshot, error) {
	return f.logs, nil
}
func (f *fakeBrowserPort) Snapshot(_ context.Context, _ appbrowser.TabActionScope, opts domain.PageSnapshotOptions) (domain.PageSnapshot, error) {
	f.lastSnapOpts = &opts
	return f.snapshot, nil
}
func (f *fakeBrowserPort) Screenshot(context.Context, appbrowser.TabActionScope, bool, string) (domain.ScreenshotResult, error) {
	return f.shot, nil
}
func (f *fakeBrowserPort) CloseTab(context.Context, appbrowser.TabActionScope) error {
	return nil
}

func TestBrowserToolsAllowedInGlobalHomeForReviewer(t *testing.T) {
	revPolicy, ok := rules.RolePolicy(rules.RoleReviewer)
	if !ok {
		t.Fatal("missing reviewer policy")
	}
	hasRead := false
	hasControl := false
	for _, cap := range revPolicy.Allowed {
		if cap == rules.CapBrowserRead {
			hasRead = true
		}
		if cap == rules.CapBrowserControl {
			hasControl = true
		}
	}
	if !hasRead || !hasControl {
		t.Fatalf("expected reviewer to have browser.read + browser.control, got %+v", revPolicy.Allowed)
	}

	foundSnapshot := false
	for _, entry := range browserTools() {
		if entry.Spec.Scope != mcp.ToolScopeBotSelf {
			t.Fatalf("browser tool %s expected scope %q, got %q", entry.Spec.Name, mcp.ToolScopeBotSelf, entry.Spec.Scope)
		}
		if entry.Spec.Name == mcp.ToolBrowserSnapshot {
			foundSnapshot = true
		}
	}
	if !foundSnapshot {
		t.Fatal("expected conduit_browser_snapshot to be registered")
	}

	if got := browserProjectID(mcp.SessionLease{}); got != "__global__" {
		t.Fatalf("expected __global__ fallback for global_home lease, got %q", got)
	}
	if got := browserProjectID(mcp.SessionLease{SessionIdentity: mcp.SessionIdentity{ProjectID: "proj-1"}}); got != "proj-1" {
		t.Fatalf("expected proj-1 for project lease, got %q", got)
	}
}

func TestBrowserScreenshotReturnsNativeMCPImageContent(t *testing.T) {
	fake := &fakeBrowserPort{
		shot: domain.ScreenshotResult{
			TabID:          "tab-1",
			URL:            "https://example.com",
			Title:          "Example Domain",
			MimeType:       "image/jpeg",
			DataBase64:     "FAKE_JPEG_BASE64_PAYLOAD",
			ViewportWidth:  1280,
			ViewportHeight: 800,
			CapturedAt:     time.Unix(1700000000, 0).UTC(),
		},
	}

	val, err := execBrowserScreenshot(
		context.Background(),
		Ports{Browser: fake},
		mcp.SessionLease{},
		json.RawMessage(`{"tab_id":"tab-1"}`),
	)
	if err != nil {
		t.Fatalf("execBrowserScreenshot failed: %v", err)
	}
	rich, ok := val.(RichResult)
	if !ok {
		t.Fatalf("expected RichResult, got %T", val)
	}
	metaJSON, err := EncodeBoundedResponse(rich.Metadata)
	if err != nil {
		t.Fatalf("EncodeBoundedResponse(Metadata): %v", err)
	}
	if strings.Contains(metaJSON, "FAKE_JPEG_BASE64_PAYLOAD") || strings.Contains(metaJSON, "data_base64") {
		t.Fatalf("screenshot metadata must not include raw base64: %s", metaJSON)
	}
	if len(rich.Content) != 1 {
		t.Fatalf("expected 1 image content item, got %d", len(rich.Content))
	}
	img := rich.Content[0]
	if img.Type != "image" || img.MimeType != "image/jpeg" || img.Data != "FAKE_JPEG_BASE64_PAYLOAD" {
		t.Fatalf("unexpected image content item: %+v", img)
	}
}

func TestBrowserSnapshotForwardsPaginationAndElementLimits(t *testing.T) {
	fake := &fakeBrowserPort{
		snapshot: domain.PageSnapshot{
			TabID:             "tab-1",
			URL:               "https://example.com",
			Title:             "Example Domain",
			Text:              "chunk 2",
			Offset:            16384,
			TotalChars:        40000,
			NextOffset:        32768,
			Truncated:         true,
			TotalElements:     92,
			ElementsTruncated: true,
			Elements: []domain.InteractiveElement{
				{Tag: "a", Text: "More information...", Href: "https://www.iana.org/domains/example", Selector: "a"},
			},
			ViewportWidth:  1280,
			ViewportHeight: 800,
		},
	}

	val, err := execBrowserSnapshot(
		context.Background(),
		Ports{Browser: fake},
		mcp.SessionLease{},
		json.RawMessage(`{"tab_id":"tab-1","selector":"main","offset":16384,"max_chars":16384,"max_elements":40}`),
	)
	if err != nil {
		t.Fatalf("execBrowserSnapshot failed: %v", err)
	}
	if fake.lastSnapOpts == nil || fake.lastSnapOpts.Offset != 16384 || fake.lastSnapOpts.MaxElements != 40 || fake.lastSnapOpts.Selector != "main" {
		t.Fatalf("snapshot options not forwarded: %+v", fake.lastSnapOpts)
	}
	snap, ok := val.(domain.PageSnapshot)
	if !ok {
		t.Fatalf("expected PageSnapshot, got %T", val)
	}
	if !snap.Truncated || snap.NextOffset != 32768 || !snap.ElementsTruncated || snap.TotalElements != 92 {
		t.Fatalf("unexpected snapshot pagination/elements metadata: %+v", snap)
	}
}

func TestBrowserLogsFiltersErrorsAndStripsHeadersByDefault(t *testing.T) {
	fake := &fakeBrowserPort{
		logs: domain.LogsSnapshot{
			TabID: "tab-1",
			URL:   "https://github.com/example/repo/pull/1",
			Console: []domain.ConsoleEntry{
				{Level: "info", Text: "loaded"},
				{Level: "error", Text: "boom"},
			},
			Network: []domain.NetworkEntry{
				{Method: "GET", URL: "https://github.com/ok", Status: 200, Headers: map[string]string{"x-huge": "value"}},
				{Method: "POST", URL: "https://github.com/fail", Status: 500, Headers: map[string]string{"x-err": "trace"}},
			},
		},
	}

	// Default: strips bulky headers, keeps all entries.
	val, err := execBrowserLogs(context.Background(), Ports{Browser: fake}, mcp.SessionLease{}, json.RawMessage(`{"tab_id":"tab-1"}`))
	if err != nil {
		t.Fatalf("execBrowserLogs default failed: %v", err)
	}
	snap := val.(domain.LogsSnapshot)
	if len(snap.Network) != 2 || len(snap.Console) != 2 {
		t.Fatalf("expected all entries by default, got console=%d net=%d", len(snap.Console), len(snap.Network))
	}
	if snap.Network[0].Headers != nil || snap.Network[1].Headers != nil {
		t.Fatalf("expected headers stripped by default, got %+v", snap.Network)
	}

	// errors_only=true + include_headers=true: only error/500 with headers preserved.
	val, err = execBrowserLogs(context.Background(), Ports{Browser: fake}, mcp.SessionLease{}, json.RawMessage(`{"tab_id":"tab-1","errors_only":true,"include_headers":true}`))
	if err != nil {
		t.Fatalf("execBrowserLogs errors_only failed: %v", err)
	}
	errSnap := val.(domain.LogsSnapshot)
	if len(errSnap.Console) != 1 || errSnap.Console[0].Level != "error" {
		t.Fatalf("expected only error console entry, got %+v", errSnap.Console)
	}
	if len(errSnap.Network) != 1 || errSnap.Network[0].Status != 500 || errSnap.Network[0].Headers["x-err"] != "trace" {
		t.Fatalf("expected only 500 network entry with headers, got %+v", errSnap.Network)
	}
}

func TestBrowserClickResolvesElementRefAndMapsAmbiguousSelector(t *testing.T) {
	fake := &fakeBrowserPort{}
	if _, err := execBrowserClick(context.Background(), Ports{Browser: fake}, mcp.SessionLease{}, json.RawMessage(`{"tab_id":"tab-1","ref":"e12"}`)); err != nil {
		t.Fatalf("execBrowserClick(ref) failed: %v", err)
	}
	if fake.lastClickSel != `[data-conduit-ref="e12"]` {
		t.Fatalf("expected ref e12 to resolve to [data-conduit-ref=\"e12\"], got %q", fake.lastClickSel)
	}

	fake.clickErr = domain.ErrAmbiguousSelector
	_, err := execBrowserClick(context.Background(), Ports{Browser: fake}, mcp.SessionLease{}, json.RawMessage(`{"tab_id":"tab-1","selector":"a"}`))
	toolErr, ok := err.(*ToolError)
	if !ok || toolErr.Code != "ambiguous_selector" {
		t.Fatalf("expected ambiguous_selector ToolError, got %#v", err)
	}

	fake.clickErr = domain.ErrStaleRef
	_, err = execBrowserClick(context.Background(), Ports{Browser: fake}, mcp.SessionLease{}, json.RawMessage(`{"tab_id":"tab-1","ref":"e11"}`))
	toolErr, ok = err.(*ToolError)
	if !ok || toolErr.Code != "stale_ref" {
		t.Fatalf("expected stale_ref ToolError, got %#v", err)
	}
}
