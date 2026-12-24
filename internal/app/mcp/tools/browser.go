package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	appbrowser "github.com/MartinAndreev/conduit/internal/app/browser"
	domain "github.com/MartinAndreev/conduit/internal/browser"
	"github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/mcp/protocol"
)

// BrowserPort is the consumer-side port satisfied by internal/app/browser.Service
// for agent control of Conduit's embedded multi-tab CDP browser.
type BrowserPort interface {
	ListTabs(ctx context.Context, filter appbrowser.ListTabsFilter) []domain.Tab
	CreateTab(ctx context.Context, req appbrowser.CreateTabRequest) (domain.Tab, error)
	Navigate(ctx context.Context, scope appbrowser.TabActionScope, rawURL string) (domain.Tab, error)
	Back(ctx context.Context, scope appbrowser.TabActionScope) (domain.Tab, error)
	Forward(ctx context.Context, scope appbrowser.TabActionScope) (domain.Tab, error)
	Reload(ctx context.Context, scope appbrowser.TabActionScope) (domain.Tab, error)
	Click(ctx context.Context, scope appbrowser.TabActionScope, selector string, x, y *float64) (domain.Tab, error)
	Type(ctx context.Context, scope appbrowser.TabActionScope, selector, text string, clearFirst, submit bool) (domain.Tab, error)
	Logs(ctx context.Context, scope appbrowser.TabActionScope, limit int) (domain.LogsSnapshot, error)
	LogsFiltered(ctx context.Context, scope appbrowser.TabActionScope, limit int, errorsOnly bool) (domain.LogsSnapshot, error)
	Snapshot(ctx context.Context, scope appbrowser.TabActionScope, opts domain.PageSnapshotOptions) (domain.PageSnapshot, error)
	Screenshot(ctx context.Context, scope appbrowser.TabActionScope, fullPage bool, format string) (domain.ScreenshotResult, error)
	CloseTab(ctx context.Context, scope appbrowser.TabActionScope) error
}

func browserTools() []ToolEntry {
	return []ToolEntry{
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolBrowserTabs,
				Description:        "List active embedded CDP browser tabs shared with bots.",
				RequiredCapability: mcp.CapBrowserRead,
				Scope:              mcp.ToolScopeBotSelf,
				InputSchema: json.RawMessage(`{
					"type": "object",
					"properties": {}
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.Browser != nil },
			Execute:       execBrowserTabs,
		},
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolBrowserOpen,
				Description:        "Open a new embedded CDP browser tab at a local dev URL or external HTTPS site.",
				RequiredCapability: mcp.CapBrowserControl,
				Scope:              mcp.ToolScopeBotSelf,
				InputSchema: json.RawMessage(`{
					"type": "object",
					"properties": {
						"url": {"type": "string", "description": "URL to open (e.g. http://localhost:5173 or https://example.com). Defaults to about:blank."},
						"width": {"type": "integer", "minimum": 320, "maximum": 3840},
						"height": {"type": "integer", "minimum": 240, "maximum": 2160}
					}
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.Browser != nil },
			Execute:       execBrowserOpen,
		},
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolBrowserNavigate,
				Description:        "Navigate an embedded browser tab to a URL, or trigger back/forward/reload.",
				RequiredCapability: mcp.CapBrowserControl,
				Scope:              mcp.ToolScopeBotSelf,
				InputSchema: json.RawMessage(`{
					"type": "object",
					"required": ["tab_id"],
					"properties": {
						"tab_id": {"type": "string"},
						"url": {"type": "string", "description": "Target HTTP/HTTPS URL."},
						"action": {"type": "string", "enum": ["back", "forward", "reload"], "description": "Optional history/reload action instead of navigating to a new URL."}
					}
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.Browser != nil },
			Execute:       execBrowserNavigate,
		},
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolBrowserClick,
				Description:        "Click an element in an embedded browser tab by element ref (from conduit_browser_snapshot), unique CSS selector, or viewport x/y coordinates. Fails closed if a CSS selector matches multiple elements.",
				RequiredCapability: mcp.CapBrowserControl,
				Scope:              mcp.ToolScopeBotSelf,
				InputSchema: json.RawMessage(`{
					"type": "object",
					"required": ["tab_id"],
					"properties": {
						"tab_id": {"type": "string"},
						"ref": {"type": "string", "description": "Element ref from conduit_browser_snapshot (e.g. e12). Preferred over raw CSS selectors."},
						"selector": {"type": "string", "description": "Unique CSS selector to scroll into view and click."},
						"x": {"type": "number", "description": "Viewport X coordinate (used when ref and selector are omitted)."},
						"y": {"type": "number", "description": "Viewport Y coordinate (used when ref and selector are omitted)."}
					}
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.Browser != nil },
			Execute:       execBrowserClick,
		},
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolBrowserType,
				Description:        "Type text into an element matching an element ref (from conduit_browser_snapshot), unique CSS selector, or the focused element in an embedded browser tab. Fails closed if a CSS selector matches multiple elements.",
				RequiredCapability: mcp.CapBrowserControl,
				Scope:              mcp.ToolScopeBotSelf,
				InputSchema: json.RawMessage(`{
					"type": "object",
					"required": ["tab_id", "text"],
					"properties": {
						"tab_id": {"type": "string"},
						"ref": {"type": "string", "description": "Optional element ref from conduit_browser_snapshot (e.g. e4) to focus before typing."},
						"selector": {"type": "string", "description": "Optional unique CSS selector to focus before typing."},
						"text": {"type": "string"},
						"clear": {"type": "boolean", "description": "Clear existing input value before typing."},
						"submit": {"type": "boolean", "description": "Press Enter after typing and wait briefly for navigation to settle."}
					}
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.Browser != nil },
			Execute:       execBrowserType,
		},
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolBrowserLogs,
				Description:        "Read redacted console messages and network request/response logs from an embedded browser tab (headers omitted by default to keep output compact).",
				RequiredCapability: mcp.CapBrowserRead,
				Scope:              mcp.ToolScopeBotSelf,
				InputSchema: json.RawMessage(`{
					"type": "object",
					"required": ["tab_id"],
					"properties": {
						"tab_id": {"type": "string"},
						"limit": {"type": "integer", "minimum": 1, "maximum": 250},
						"errors_only": {"type": "boolean", "description": "Return only console errors/warnings and failed or HTTP >=400 network requests."},
						"include_headers": {"type": "boolean", "description": "Include redacted request/response headers on network entries (default false)."}
					}
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.Browser != nil },
			Execute:       execBrowserLogs,
		},
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolBrowserSnapshot,
				Description:        "Read visible text (with offset pagination for large pages/diffs), optional HTML, and visible interactive elements (main content prioritized) with CSS selectors from an embedded browser tab.",
				RequiredCapability: mcp.CapBrowserRead,
				Scope:              mcp.ToolScopeBotSelf,
				InputSchema: json.RawMessage(`{
					"type": "object",
					"required": ["tab_id"],
					"properties": {
						"tab_id": {"type": "string"},
						"selector": {"type": "string", "description": "Optional CSS selector to scope text/DOM extraction (e.g. main, article)."},
						"include_html": {"type": "boolean", "description": "Include bounded outerHTML (up to 16 KiB). Defaults to false."},
						"max_chars": {"type": "integer", "minimum": 256, "maximum": 32768, "description": "Maximum text characters per chunk (default 16384)."},
						"offset": {"type": "integer", "minimum": 0, "description": "Character offset into page text for paginating large pages/diffs (use next_offset from prior response)."},
						"max_elements": {"type": "integer", "minimum": 1, "maximum": 150, "description": "Maximum visible interactive elements to return (default 60)."}
					}
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.Browser != nil },
			Execute:       execBrowserSnapshot,
		},
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolBrowserScreenshot,
				Description:        "Capture a visual screenshot of an embedded browser tab (returned as a native MCP image block plus URL and viewport metadata).",
				RequiredCapability: mcp.CapBrowserRead,
				Scope:              mcp.ToolScopeBotSelf,
				InputSchema: json.RawMessage(`{
					"type": "object",
					"required": ["tab_id"],
					"properties": {
						"tab_id": {"type": "string"},
						"full_page": {"type": "boolean"}
					}
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.Browser != nil },
			Execute:       execBrowserScreenshot,
		},
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolBrowserClose,
				Description:        "Close an embedded browser tab.",
				RequiredCapability: mcp.CapBrowserControl,
				Scope:              mcp.ToolScopeBotSelf,
				InputSchema: json.RawMessage(`{
					"type": "object",
					"required": ["tab_id"],
					"properties": {
						"tab_id": {"type": "string"}
					}
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.Browser != nil },
			Execute:       execBrowserClose,
		},
	}
}

func execBrowserTabs(ctx context.Context, ports Ports, lease mcp.SessionLease, _ json.RawMessage) (any, error) {
	tabs := ports.Browser.ListTabs(ctx, appbrowser.ListTabsFilter{
		ProjectID: browserProjectID(lease),
		Actor:     domain.ActorBot,
	})
	return map[string]any{"tabs": tabs, "count": len(tabs)}, nil
}

func execBrowserOpen(ctx context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
	var args struct {
		URL    string `json:"url"`
		Width  int    `json:"width"`
		Height int    `json:"height"`
	}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return nil, &ToolError{Code: "invalid_arguments", Message: err.Error()}
		}
	}
	shared := true
	tab, err := ports.Browser.CreateTab(ctx, appbrowser.CreateTabRequest{
		ProjectID:      browserProjectID(lease),
		ThreadID:       lease.ThreadID,
		URL:            args.URL,
		Width:          args.Width,
		Height:         args.Height,
		SharedWithBots: &shared,
		Actor:          domain.ActorBot,
	})
	if err != nil {
		return nil, mapBrowserToolErr(err)
	}
	return map[string]any{"tab": tab}, nil
}

func execBrowserNavigate(ctx context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
	var args struct {
		TabID  string `json:"tab_id"`
		URL    string `json:"url"`
		Action string `json:"action"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, &ToolError{Code: "invalid_arguments", Message: err.Error()}
	}
	scope := botBrowserScope(lease, args.TabID)
	if scope.TabID == "" {
		return nil, &ToolError{Code: "invalid_arguments", Message: "tab_id is required"}
	}
	var (
		tab domain.Tab
		err error
	)
	switch strings.ToLower(strings.TrimSpace(args.Action)) {
	case "back":
		tab, err = ports.Browser.Back(ctx, scope)
	case "forward":
		tab, err = ports.Browser.Forward(ctx, scope)
	case "reload":
		tab, err = ports.Browser.Reload(ctx, scope)
	default:
		if strings.TrimSpace(args.URL) == "" {
			return nil, &ToolError{Code: "invalid_arguments", Message: "url or action is required"}
		}
		tab, err = ports.Browser.Navigate(ctx, scope, args.URL)
	}
	if err != nil {
		return nil, mapBrowserToolErr(err)
	}
	return map[string]any{"tab": tab}, nil
}

func resolveRefOrSelector(ref, selector string) (string, error) {
	if r := strings.TrimSpace(ref); r != "" {
		for _, ch := range r {
			if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_' || ch == '-') {
				return "", &ToolError{Code: "invalid_arguments", Message: "invalid element ref format"}
			}
		}
		return `[data-conduit-ref="` + r + `"]`, nil
	}
	return strings.TrimSpace(selector), nil
}

func execBrowserClick(ctx context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
	var args struct {
		TabID    string   `json:"tab_id"`
		Ref      string   `json:"ref"`
		Selector string   `json:"selector"`
		X        *float64 `json:"x"`
		Y        *float64 `json:"y"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, &ToolError{Code: "invalid_arguments", Message: err.Error()}
	}
	scope := botBrowserScope(lease, args.TabID)
	if scope.TabID == "" {
		return nil, &ToolError{Code: "invalid_arguments", Message: "tab_id is required"}
	}
	sel, err := resolveRefOrSelector(args.Ref, args.Selector)
	if err != nil {
		return nil, err
	}
	tab, err := ports.Browser.Click(ctx, scope, sel, args.X, args.Y)
	if err != nil {
		return nil, mapBrowserToolErr(err)
	}
	return map[string]any{"tab": tab}, nil
}

func execBrowserType(ctx context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
	var args struct {
		TabID    string `json:"tab_id"`
		Ref      string `json:"ref"`
		Selector string `json:"selector"`
		Text     string `json:"text"`
		Clear    bool   `json:"clear"`
		Submit   bool   `json:"submit"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, &ToolError{Code: "invalid_arguments", Message: err.Error()}
	}
	scope := botBrowserScope(lease, args.TabID)
	if scope.TabID == "" {
		return nil, &ToolError{Code: "invalid_arguments", Message: "tab_id is required"}
	}
	sel, err := resolveRefOrSelector(args.Ref, args.Selector)
	if err != nil {
		return nil, err
	}
	tab, err := ports.Browser.Type(ctx, scope, sel, args.Text, args.Clear, args.Submit)
	if err != nil {
		return nil, mapBrowserToolErr(err)
	}
	return map[string]any{"tab": tab}, nil
}

func execBrowserLogs(ctx context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
	var args struct {
		TabID          string `json:"tab_id"`
		Limit          int    `json:"limit"`
		ErrorsOnly     bool   `json:"errors_only"`
		IncludeHeaders bool   `json:"include_headers"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, &ToolError{Code: "invalid_arguments", Message: err.Error()}
	}
	scope := botBrowserScope(lease, args.TabID)
	if scope.TabID == "" {
		return nil, &ToolError{Code: "invalid_arguments", Message: "tab_id is required"}
	}
	snap, err := ports.Browser.LogsFiltered(ctx, scope, args.Limit, args.ErrorsOnly)
	if err != nil {
		return nil, mapBrowserToolErr(err)
	}
	if args.ErrorsOnly {
		filteredConsole := make([]domain.ConsoleEntry, 0, len(snap.Console))
		for _, c := range snap.Console {
			lvl := strings.ToLower(strings.TrimSpace(c.Level))
			if lvl == "error" || lvl == "warning" {
				filteredConsole = append(filteredConsole, c)
			}
		}
		snap.Console = filteredConsole

		filteredNet := make([]domain.NetworkEntry, 0, len(snap.Network))
		for _, n := range snap.Network {
			if n.Failed || n.Status >= 400 {
				filteredNet = append(filteredNet, n)
			}
		}
		snap.Network = filteredNet
	}
	if !args.IncludeHeaders && len(snap.Network) > 0 {
		trimmed := make([]domain.NetworkEntry, len(snap.Network))
		for i, n := range snap.Network {
			n.Headers = nil
			trimmed[i] = n
		}
		snap.Network = trimmed
	}
	return snap, nil
}

func execBrowserSnapshot(ctx context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
	var args struct {
		TabID       string `json:"tab_id"`
		Selector    string `json:"selector"`
		IncludeHTML bool   `json:"include_html"`
		MaxChars    int    `json:"max_chars"`
		Offset      int    `json:"offset"`
		MaxElements int    `json:"max_elements"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, &ToolError{Code: "invalid_arguments", Message: err.Error()}
	}
	scope := botBrowserScope(lease, args.TabID)
	if scope.TabID == "" {
		return nil, &ToolError{Code: "invalid_arguments", Message: "tab_id is required"}
	}
	snap, err := ports.Browser.Snapshot(ctx, scope, domain.PageSnapshotOptions{
		Selector:    args.Selector,
		IncludeHTML: args.IncludeHTML,
		MaxChars:    args.MaxChars,
		Offset:      args.Offset,
		MaxElements: args.MaxElements,
	})
	if err != nil {
		return nil, mapBrowserToolErr(err)
	}
	return snap, nil
}

func execBrowserScreenshot(ctx context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
	var args struct {
		TabID    string `json:"tab_id"`
		FullPage bool   `json:"full_page"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, &ToolError{Code: "invalid_arguments", Message: err.Error()}
	}
	scope := botBrowserScope(lease, args.TabID)
	if scope.TabID == "" {
		return nil, &ToolError{Code: "invalid_arguments", Message: "tab_id is required"}
	}
	shot, err := ports.Browser.Screenshot(ctx, scope, args.FullPage, "jpeg")
	if err != nil {
		return nil, mapBrowserToolErr(err)
	}
	mimeType := shot.MimeType
	if mimeType == "" {
		mimeType = "image/jpeg"
	}
	return RichResult{
		Metadata: map[string]any{
			"tab_id":          shot.TabID,
			"url":             shot.URL,
			"title":           shot.Title,
			"mime_type":       mimeType,
			"viewport_width":  shot.ViewportWidth,
			"viewport_height": shot.ViewportHeight,
			"captured_at":     shot.CapturedAt,
		},
		Content: []protocol.ContentItem{
			{
				Type:     "image",
				Data:     shot.DataBase64,
				MimeType: mimeType,
			},
		},
	}, nil
}

func execBrowserClose(ctx context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
	var args struct {
		TabID string `json:"tab_id"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, &ToolError{Code: "invalid_arguments", Message: err.Error()}
	}
	scope := botBrowserScope(lease, args.TabID)
	if scope.TabID == "" {
		return nil, &ToolError{Code: "invalid_arguments", Message: "tab_id is required"}
	}
	if err := ports.Browser.CloseTab(ctx, scope); err != nil {
		return nil, mapBrowserToolErr(err)
	}
	return map[string]any{"closed": true, "tab_id": scope.TabID}, nil
}

func browserProjectID(lease mcp.SessionLease) string {
	if pid := strings.TrimSpace(lease.ProjectID); pid != "" {
		return pid
	}
	return "__global__"
}

func botBrowserScope(lease mcp.SessionLease, tabID string) appbrowser.TabActionScope {
	return appbrowser.TabActionScope{
		TabID:     domain.TabID(strings.TrimSpace(tabID)),
		ProjectID: browserProjectID(lease),
		Actor:     domain.ActorBot,
	}
}

func mapBrowserToolErr(err error) error {
	switch {
	case errors.Is(err, domain.ErrTabNotFound):
		return &ToolError{Code: "tab_not_found", Message: err.Error()}
	case errors.Is(err, domain.ErrInvalidURL):
		return &ToolError{Code: "invalid_url", Message: err.Error()}
	case errors.Is(err, domain.ErrPermissionDenied):
		return &ToolError{Code: "permission_denied", Message: err.Error()}
	case errors.Is(err, domain.ErrSelectorNotFound):
		return &ToolError{Code: "selector_not_found", Message: err.Error()}
	case errors.Is(err, domain.ErrAmbiguousSelector):
		return &ToolError{Code: "ambiguous_selector", Message: err.Error()}
	case errors.Is(err, domain.ErrStaleRef):
		return &ToolError{Code: "stale_ref", Message: err.Error()}
	case errors.Is(err, domain.ErrTabLimitReached):
		return &ToolError{Code: "tab_limit_reached", Message: err.Error()}
	case errors.Is(err, domain.ErrBrowserNotFound):
		return &ToolError{Code: "browser_not_found", Message: err.Error()}
	default:
		return &ToolError{Code: "browser_error", Message: err.Error()}
	}
}
