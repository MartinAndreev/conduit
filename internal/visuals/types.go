// Package visuals defines core domain types and pure validation rules for
// inline chat HTML visuals created via Conduit's MCP server. It performs no
// I/O and acquires no locks.
package visuals

import "time"

const (
	// MaxHTMLBytes caps any single inline chat visual HTML payload (512 KiB).
	MaxHTMLBytes = 512 * 1024
	// MaxTitleLength caps the display title shown on the visual card header.
	MaxTitleLength = 120
	// MaxLocalImageBytes caps any single local image inlined into a visual (8 MiB).
	MaxLocalImageBytes = 8 * 1024 * 1024
	// MaxTotalLocalImageBytes caps the combined size of all inlined local images (16 MiB).
	MaxTotalLocalImageBytes = 16 * 1024 * 1024
	// MaxLocalImageCount caps the number of local images inlined into one visual.
	MaxLocalImageCount = 32
	// MaxVisualsPerMessage caps how many inline visuals render per chat message.
	MaxVisualsPerMessage = 8
)

// Kind classifies the intended presentation category of an inline chat visual.
type Kind string

const (
	KindHTML    Kind = "html"
	KindChart   Kind = "chart"
	KindDiagram Kind = "diagram"
	KindGallery Kind = "gallery"
	KindTable   Kind = "table"
	KindMockup  Kind = "mockup"
)

// Visual is an immutable, persisted inline HTML artifact rendered inside a
// sandboxed chat iframe.
type Visual struct {
	ID             string    `json:"id"`
	Revision       string    `json:"revision"`
	ProjectID      string    `json:"project_id,omitempty"`
	ThreadID       string    `json:"thread_id,omitempty"`
	BotID          string    `json:"bot_id,omitempty"`
	Title          string    `json:"title"`
	Kind           Kind      `json:"kind"`
	HTML           string    `json:"html"`
	HasLocalImages bool      `json:"has_local_images"`
	StaticLinks    []string  `json:"static_links,omitempty"`
	SizeBytes      int       `json:"size_bytes"`
	CreatedAt      time.Time `json:"created_at"`
}

// CreateInput holds normalized candidate fields checked by ValidateCreateInput.
type CreateInput struct {
	Title string
	Kind  Kind
	HTML  string
}
