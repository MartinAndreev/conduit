package acp

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"

	"github.com/MartinAndreev/conduit/internal/fileuri"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

func TestPromptBlocksEncodesImageAndEmbeddedResources(t *testing.T) {
	dir := t.TempDir()
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x00, 0x01}
	pngPath := filepath.Join(dir, "shot.png")
	if err := os.WriteFile(pngPath, pngBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	mdPath := filepath.Join(dir, "spec.md")
	if err := os.WriteFile(mdPath, []byte("# Design\nHello"), 0o600); err != nil {
		t.Fatal(err)
	}
	pdfBytes := []byte("%PDF-1.7\n1 0 obj\n<<>>\nendobj\n")
	pdfPath := filepath.Join(dir, "doc.pdf")
	if err := os.WriteFile(pdfPath, pdfBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	parts := []provider.InputPart{
		{Kind: provider.InputInstruction, Text: "Review these attachments"},
		{Kind: provider.InputArtifactRef, URI: fileuri.FromPath(pngPath), MediaType: "image/png"},
		{Kind: provider.InputArtifactRef, URI: fileuri.FromPath(mdPath), MediaType: "text/markdown"},
		{Kind: provider.InputArtifactRef, URI: fileuri.FromPath(pdfPath), MediaType: "application/pdf"},
	}

	blocks, err := promptBlocks(parts, true, true)
	if err != nil {
		t.Fatalf("promptBlocks failed: %v", err)
	}
	if len(blocks) != 4 {
		t.Fatalf("got %d blocks, want 4", len(blocks))
	}
	if blocks[0].Type != "text" || blocks[0].Text != "Review these attachments" {
		t.Fatalf("block 0 = %+v", blocks[0])
	}
	if blocks[1].Type != "image" || blocks[1].MimeType != "image/png" || blocks[1].Data != base64.StdEncoding.EncodeToString(pngBytes) {
		t.Fatalf("block 1 = %+v, want base64 image block", blocks[1])
	}
	if blocks[2].Type != "resource" || blocks[2].Resource == nil || blocks[2].Resource.Text != "# Design\nHello" || blocks[2].Resource.MimeType != "text/markdown" {
		t.Fatalf("block 2 = %+v, want embedded text resource", blocks[2])
	}
	if blocks[3].Type != "resource" || blocks[3].Resource == nil || blocks[3].Resource.Blob != base64.StdEncoding.EncodeToString(pdfBytes) || blocks[3].Resource.MimeType != "application/pdf" {
		t.Fatalf("block 3 = %+v, want embedded pdf blob resource", blocks[3])
	}

	// Without prompt capabilities, falls back to resource_link cleanly.
	fallback, err := promptBlocks(parts[1:2], false, false)
	if err != nil {
		t.Fatalf("fallback promptBlocks failed: %v", err)
	}
	if len(fallback) != 1 || fallback[0].Type != "resource_link" || fallback[0].MimeType != "image/png" {
		t.Fatalf("fallback block = %+v, want resource_link", fallback)
	}
}
