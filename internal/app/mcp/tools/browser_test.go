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
	shot     domain.ScreenshotResult
	snapshot domain.PageSnapshot
}

func (f fakeBrowserPort) ListTabs(context.Context, appbrowser.ListTabsFilter) []domain.Tab {
	return nil
}
func (f fakeBrowserPort) CreateTab(context.Context, appbrowser.CreateTabRequest) (domain.Tab, error) {
	return domain.Tab{}, nil
}
func (f fakeBrowserPort) Navigate(context.Context, appbrowser.TabActionScope, string) (domain.Tab, error) {
	return domain.Tab{}, nil
}
func (f fakeBrowserPort) Back(context.Context, appbrowser.TabActionScope) (domain.Tab, error) {
	return domain.Tab{}, nil
}
func (f fakeBrowserPort) Forward(context.Context, appbrowser.TabActionScope) (domain.Tab, error) {
	return domain.Tab{}, nil
}
func (f fakeBrowserPort) Reload(context.Context, appbrowser.TabActionScope) (domain.Tab, error) {
	return domain.Tab{}, nil
}
func (f fakeBrowserPort) Click(context.Context, appbrowser.TabActionScope, string, *float64, *float64) (domain.Tab, error) {
	return domain.Tab{}, nil
}
func (f fakeBrowserPort) Type(context.Context, appbrowser.TabActionScope, string, string, bool, bool) (domain.Tab, error) {
	return domain.Tab{}, nil
}
func (f fakeBrowserPort) Logs(context.Context, appbrowser.TabActionScope, int) (domain.LogsSnapshot, error) {
	return domain.LogsSnapshot{}, nil
}
func (f fakeBrowserPort) Snapshot(context.Context, appbrowser.TabActionScope, string, bool, int) (domain.PageSnapshot, error) {
	return f.snapshot, nil
}
func (f fakeBrowserPort) Screenshot(context.Context, appbrowser.TabActionScope, bool, string) (domain.ScreenshotResult, error) {
	return f.shot, nil
}
func (f fakeBrowserPort) CloseTab(context.Context, appbrowser.TabActionScope) error {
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
	fake := fakeBrowserPort{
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

func TestBrowserSnapshotReturnsTextAndElements(t *testing.T) {
	fake := fakeBrowserPort{
		snapshot: domain.PageSnapshot{
			TabID: "tab-1",
			URL:   "https://example.com",
			Title: "Example Domain",
			Text:  "Example Domain\nThis domain is for use in illustrative examples.",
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
		json.RawMessage(`{"tab_id":"tab-1"}`),
	)
	if err != nil {
		t.Fatalf("execBrowserSnapshot failed: %v", err)
	}
	snap, ok := val.(domain.PageSnapshot)
	if !ok {
		t.Fatalf("expected PageSnapshot, got %T", val)
	}
	if !strings.Contains(snap.Text, "Example Domain") || len(snap.Elements) != 1 {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}
}
