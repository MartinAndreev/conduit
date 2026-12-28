package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	appvisuals "github.com/MartinAndreev/conduit/internal/app/visuals"
	"github.com/MartinAndreev/conduit/internal/mcp"
	domain "github.com/MartinAndreev/conduit/internal/visuals"
)

// VisualsPort is the consumer-side port satisfied by internal/app/visuals.Service
// for rendering rich interactive inline HTML visuals directly inside chat.
type VisualsPort interface {
	Create(ctx context.Context, req appvisuals.CreateRequest) (domain.Visual, error)
}

func visualTools() []ToolEntry {
	return []ToolEntry{
		{
			Spec: mcp.ToolSpec{
				Name: mcp.ToolRenderVisual,
				Description: "Render an interactive inline HTML visual (chart, diagram, gallery, grid, comparison table, report, or UI mockup) directly inside the user's Conduit chat. " +
					"Pass a self-contained HTML document (<= 512 KiB) via `html` (or a workspace-relative `file_path`). " +
					"Style with Conduit's host CSS variables (--background, --foreground, --card, --panel, --border, --muted-foreground, --primary, --accent, --radius, --font-sans, --font-mono, --chart-1..--chart-5) so it adapts to the user's theme and font size. " +
					"Returns a `directive` string (`::conduit-visual{id=\"...\" title=\"...\"}`) that you MUST include on its own line in your final chat reply to embed the visual inline.",
				RequiredCapability: mcp.CapVisualRender,
				Scope:              mcp.ToolScopeBotSelf,
				InputSchema: json.RawMessage(`{
					"type": "object",
					"required": ["title"],
					"properties": {
						"title": {
							"type": "string",
							"minLength": 1,
							"maxLength": 120,
							"description": "Short human-readable title shown in the visual card header."
						},
						"kind": {
							"type": "string",
							"enum": ["html", "chart", "diagram", "gallery", "table", "mockup"],
							"description": "Visual category hint for header icon/metadata. Defaults to html."
						},
						"html": {
							"type": "string",
							"description": "Self-contained HTML markup (up to 512 KiB). May include inline <style>, inline <script>, inline SVG, or CDN libraries (jsdelivr, unpkg, cdnjs, esm.sh) when no local workspace images are referenced."
						},
						"file_path": {
							"type": "string",
							"description": "Optional path to an HTML file inside the workspace to load when html is omitted."
						}
					}
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.Visuals != nil },
			Execute:       execRenderVisual,
		},
	}
}

func execRenderVisual(ctx context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
	if ports.Visuals == nil {
		return nil, mcp.ErrServiceUnavailable
	}
	var args struct {
		Title    string `json:"title"`
		Kind     string `json:"kind"`
		HTML     string `json:"html"`
		FilePath string `json:"file_path"`
	}
	if err := decodeStrictArgs(rawArgs, &args); err != nil {
		return nil, err
	}
	if strings.TrimSpace(args.HTML) == "" && strings.TrimSpace(args.FilePath) == "" {
		return nil, &ToolError{Code: "invalid_arguments", Message: "either html or file_path must be provided"}
	}

	var wsDir string
	if ports.SnapshotRefFor != nil && strings.TrimSpace(lease.ProjectID) != "" {
		wsDir = strings.TrimSpace(string(ports.SnapshotRefFor(lease.ProjectID)))
	}

	vis, err := ports.Visuals.Create(ctx, appvisuals.CreateRequest{
		ProjectID:    lease.ProjectID,
		ThreadID:     lease.ThreadID,
		BotID:        lease.BotID,
		WorkspaceDir: wsDir,
		Title:        args.Title,
		Kind:         domain.Kind(args.Kind),
		HTML:         args.HTML,
		FilePath:     args.FilePath,
	})
	if err != nil {
		if errors.Is(err, appvisuals.ErrInvalidVisual) {
			return nil, &ToolError{Code: "invalid_arguments", Message: err.Error()}
		}
		return nil, err
	}

	directive := domain.FormatDirective(vis.ID, vis.Title)
	return map[string]any{
		"visual_id":        vis.ID,
		"revision":         vis.Revision,
		"title":            vis.Title,
		"kind":             vis.Kind,
		"has_local_images": vis.HasLocalImages,
		"size_bytes":       vis.SizeBytes,
		"directive":        directive,
		"instructions":     "Include the exact `directive` value on its own line in your response so Conduit renders this visual inline in the chat.",
	}, nil
}
