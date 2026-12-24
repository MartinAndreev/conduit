// Package browser defines core domain identities, snapshots, redacted telemetry
// entries, input events, and typed errors for Conduit's embedded CDP browser.
// It performs no I/O and depends strictly inward on internal/browser/rules.
package browser

import (
	"errors"
	"time"

	"github.com/MartinAndreev/conduit/internal/browser/rules"
)

// TabID uniquely identifies one browser tab managed by the daemon.
type TabID string

// SessionStatus represents the lifecycle state of a browser tab.
type SessionStatus string

const (
	StatusStarting SessionStatus = "starting"
	StatusReady    SessionStatus = "ready"
	StatusClosed   SessionStatus = "closed"
	StatusError    SessionStatus = "error"
)

// Actor identifies whether a browser action originated from a human or bot.
type Actor string

const (
	ActorHuman Actor = "human"
	ActorBot   Actor = "bot"
)

// Tab captures the immutable snapshot of an embedded browser tab.
type Tab struct {
	ID             TabID         `json:"id"`
	ProjectID      string        `json:"project_id"`
	ThreadID       string        `json:"thread_id,omitempty"`
	ProfileKey     string        `json:"profile_key"`
	Title          string        `json:"title"`
	URL            string        `json:"url"`
	Status         SessionStatus `json:"status"`
	LastError      string        `json:"last_error,omitempty"`
	Loading        bool          `json:"loading"`
	CanGoBack      bool          `json:"can_go_back"`
	CanGoForward   bool          `json:"can_go_forward"`
	ViewportWidth  int           `json:"viewport_width"`
	ViewportHeight int           `json:"viewport_height"`
	SharedWithBots bool          `json:"shared_with_bots"`
	CreatedAt      time.Time     `json:"created_at"`
	UpdatedAt      time.Time     `json:"updated_at"`
}

// Frame carries one live CDP screencast JPEG frame for streaming to the GUI.
type Frame struct {
	TabID     TabID     `json:"tab_id"`
	Seq       uint64    `json:"seq"`
	MimeType  string    `json:"mime_type"`
	Data      string    `json:"data"` // base64 JPEG
	Width     int       `json:"width"`
	Height    int       `json:"height"`
	Timestamp time.Time `json:"timestamp"`
}

// ConsoleEntry is a single redacted console/runtime log line from a tab.
type ConsoleEntry struct {
	Seq            uint64    `json:"seq"`
	Level          string    `json:"level"` // log, info, warning, error, debug
	Text           string    `json:"text"`
	Source         string    `json:"source,omitempty"`
	URL            string    `json:"url,omitempty"`
	LineNumber     int       `json:"line_number,omitempty"`
	RedactionCount int       `json:"redaction_count,omitempty"`
	Timestamp      time.Time `json:"timestamp"`
}

// NetworkEntry is a single redacted network request/response summary from a tab.
type NetworkEntry struct {
	Seq            uint64            `json:"seq"`
	RequestID      string            `json:"request_id"`
	Method         string            `json:"method"`
	URL            string            `json:"url"`
	ResourceType   string            `json:"resource_type,omitempty"`
	Status         int               `json:"status,omitempty"`
	StatusText     string            `json:"status_text,omitempty"`
	MimeType       string            `json:"mime_type,omitempty"`
	Failed         bool              `json:"failed,omitempty"`
	ErrorText      string            `json:"error_text,omitempty"`
	DurationMS     int64             `json:"duration_ms,omitempty"`
	Headers        map[string]string `json:"headers,omitempty"`
	RedactionCount int               `json:"redaction_count,omitempty"`
	Timestamp      time.Time         `json:"timestamp"`
}

// InputEvent represents a human mouse, wheel, or keyboard event forwarded via CDP.
type InputEvent struct {
	Kind      string  `json:"kind"` // mouse_move, mouse_down, mouse_up, wheel, key_down, key_up, text
	X         float64 `json:"x,omitempty"`
	Y         float64 `json:"y,omitempty"`
	Button    string  `json:"button,omitempty"` // left, middle, right
	ClickCount int    `json:"click_count,omitempty"`
	DeltaX    float64 `json:"delta_x,omitempty"`
	DeltaY    float64 `json:"delta_y,omitempty"`
	Key       string  `json:"key,omitempty"`
	Code      string  `json:"code,omitempty"`
	Text      string  `json:"text,omitempty"`
	Modifiers int     `json:"modifiers,omitempty"` // CDP bitmask: Alt=1, Ctrl=2, Meta=4, Shift=8
}

// ScreenshotResult contains a captured PNG image and tab metadata.
type ScreenshotResult struct {
	TabID          TabID     `json:"tab_id"`
	URL            string    `json:"url"`
	Title          string    `json:"title"`
	MimeType       string    `json:"mime_type"`
	DataBase64     string    `json:"data_base64"`
	ViewportWidth  int       `json:"viewport_width"`
	ViewportHeight int       `json:"viewport_height"`
	CapturedAt     time.Time `json:"captured_at"`
}

// LogsSnapshot groups redacted console and network telemetry for a tab.
type LogsSnapshot struct {
	TabID           TabID          `json:"tab_id"`
	URL             string         `json:"url"`
	Console         []ConsoleEntry `json:"console"`
	Network         []NetworkEntry `json:"network"`
	TotalRedactions int            `json:"total_redactions"`
}

// HitTestResult describes the DOM element under a viewport coordinate for
// contextual right-click actions (and future element inspection).
type HitTestResult struct {
	TagName       string `json:"tag_name,omitempty"`
	Selector      string `json:"selector,omitempty"`
	LinkURL       string `json:"link_url,omitempty"`
	SelectionText string `json:"selection_text,omitempty"`
	IsEditable    bool   `json:"is_editable,omitempty"`
}

// ElementRect holds CSS pixel geometry of a picked DOM element.
type ElementRect struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// ElementInspection carries redacted DOM, style, and viewport context captured
// by Annotate Mode / Element Picker (Spec 019 / CON-14).
type ElementInspection struct {
	URL            string            `json:"url"`
	Title          string            `json:"title,omitempty"`
	TagName        string            `json:"tag_name"`
	Selector       string            `json:"selector"`
	DOMPath        string            `json:"dom_path"`
	HTMLSnippet    string            `json:"html_snippet"`
	ComputedStyles map[string]string `json:"computed_styles,omitempty"`
	Rect           ElementRect       `json:"rect"`
	PinX           float64           `json:"pin_x"`
	PinY           float64           `json:"pin_y"`
	ViewportWidth  int               `json:"viewport_width"`
	ViewportHeight int               `json:"viewport_height"`
	RedactionCount int               `json:"redaction_count,omitempty"`
}

// InteractiveElement summarizes a visible link, button, or form control on a page
// with a stable CSS selector so bots can inspect and interact reliably.
type InteractiveElement struct {
	Ref         string `json:"ref,omitempty"`
	Tag         string `json:"tag"`
	Role        string `json:"role,omitempty"`
	Text        string `json:"text,omitempty"`
	Context     string `json:"context,omitempty"`
	Href        string `json:"href,omitempty"`
	Placeholder string `json:"placeholder,omitempty"`
	InputType   string `json:"input_type,omitempty"`
	Checked     *bool  `json:"checked,omitempty"`
	Hidden      bool   `json:"hidden,omitempty"`
	Selector    string `json:"selector"`
}

// PageSnapshotOptions configures bounded text pagination, optional HTML, and
// interactive element limits for PageSnapshot.
type PageSnapshotOptions struct {
	Selector    string
	IncludeHTML bool
	MaxChars    int
	Offset      int
	MaxElements int
}

// PageSnapshot captures redacted visible text, optional HTML, and interactive
// elements for an embedded browser tab (used by conduit_browser_snapshot).
type PageSnapshot struct {
	TabID             TabID                `json:"tab_id"`
	URL               string               `json:"url"`
	Title             string               `json:"title,omitempty"`
	Text              string               `json:"text"`
	HTML              string               `json:"html,omitempty"`
	Offset            int                  `json:"offset"`
	TotalChars        int                  `json:"total_chars"`
	NextOffset        int                  `json:"next_offset,omitempty"`
	Truncated         bool                 `json:"truncated,omitempty"`
	Elements          []InteractiveElement `json:"elements,omitempty"`
	TotalElements     int                  `json:"total_elements"`
	ElementsTruncated bool                 `json:"elements_truncated,omitempty"`
	ViewportWidth     int                  `json:"viewport_width"`
	ViewportHeight    int                  `json:"viewport_height"`
	CapturedAt        time.Time            `json:"captured_at"`
}

// Re-export rule constants and helpers so consumers depend on internal/browser.
const (
	DefaultViewportWidth  = rules.DefaultViewportWidth
	DefaultViewportHeight = rules.DefaultViewportHeight
	MaxTabsPerProject     = rules.MaxTabsPerProject
	MaxLogEntries         = rules.MaxLogEntries
)

var (
	ErrTabNotFound       = errors.New("browser tab not found")
	ErrTabClosed         = errors.New("browser tab is closed")
	ErrBrowserNotFound   = errors.New("chromium/chrome executable not found")
	ErrInvalidURL        = errors.New("invalid or disallowed browser url")
	ErrTabLimitReached   = errors.New("maximum open browser tabs reached for project")
	ErrPermissionDenied   = errors.New("browser tab access denied")
	ErrSelectorNotFound   = errors.New("element not found for selector")
	ErrAmbiguousSelector  = errors.New("selector matched multiple elements")
	ErrStaleRef           = errors.New("element ref is stale from a previous snapshot")
	ErrBrowserUnavailable = errors.New("embedded browser service is not configured")
)
