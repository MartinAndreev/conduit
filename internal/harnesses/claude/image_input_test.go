package claude

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/fileuri"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

func TestClaudeImagePDFAndMarkdownAttachmentEncoding(t *testing.T) {
	caps := claudeCapabilities(provider.ModelSelection{}, "", time.Now())
	if got := caps.SupportFor(provider.CapabilityInputImage); got != provider.SupportSupported {
		t.Fatalf("expected CapabilityInputImage supported, got %s", got)
	}

	// Text-only stays a plain string for wire compatibility.
	textOnly, err := messageContent(provider.OperationStartTurn, []provider.InputPart{
		{Kind: provider.InputInstruction, Text: "hello"},
	})
	if err != nil {
		t.Fatalf("text-only messageContent: %v", err)
	}
	if s, ok := textOnly.(string); !ok || s != "hello" {
		t.Fatalf("expected plain string 'hello', got %T %#v", textOnly, textOnly)
	}

	dir := t.TempDir()
	imgPath := filepath.Join(dir, "shot.png")
	rawImg := []byte("\x89PNG\r\n\x1a\nconduit-img")
	if err := os.WriteFile(imgPath, rawImg, 0o600); err != nil {
		t.Fatal(err)
	}
	pdfPath := filepath.Join(dir, "spec.pdf")
	rawPDF := []byte("%PDF-1.4\n%conduit-pdf")
	if err := os.WriteFile(pdfPath, rawPDF, 0o600); err != nil {
		t.Fatal(err)
	}
	mdPath := filepath.Join(dir, "notes.md")
	if err := os.WriteFile(mdPath, []byte("# Architecture\n\nUse CQRS."), 0o600); err != nil {
		t.Fatal(err)
	}

	content, err := messageContent(provider.OperationStartTurn, []provider.InputPart{
		{Kind: provider.InputInstruction, Text: "review these attachments"},
		{Kind: provider.InputArtifactRef, URI: fileuri.FromPath(imgPath), MediaType: "image/png"},
		{Kind: provider.InputArtifactRef, URI: fileuri.FromPath(pdfPath), MediaType: "application/pdf"},
		{Kind: provider.InputArtifactRef, URI: fileuri.FromPath(mdPath), MediaType: "text/markdown"},
	})
	if err != nil {
		t.Fatalf("multimodal messageContent: %v", err)
	}
	blocks, ok := content.([]claudeContentBlock)
	if !ok || len(blocks) != 4 {
		t.Fatalf("expected 4 claude content blocks, got %T %#v", content, content)
	}
	if blocks[0].Type != "text" || blocks[0].Text != "review these attachments" {
		t.Fatalf("unexpected text block: %+v", blocks[0])
	}
	if blocks[1].Type != "image" || blocks[1].Source == nil || blocks[1].Source.Data != base64.StdEncoding.EncodeToString(rawImg) {
		t.Fatalf("unexpected image block: %+v", blocks[1])
	}
	if blocks[2].Type != "document" || blocks[2].Source == nil || blocks[2].Source.MediaType != "application/pdf" || blocks[2].Source.Data != base64.StdEncoding.EncodeToString(rawPDF) {
		t.Fatalf("unexpected pdf document block: %+v", blocks[2])
	}
	if blocks[3].Type != "text" || !strings.Contains(blocks[3].Text, "Use CQRS.") {
		t.Fatalf("unexpected markdown file block: %+v", blocks[3])
	}
	if _, err := json.Marshal(blocks); err != nil {
		t.Fatalf("marshal blocks: %v", err)
	}
}
