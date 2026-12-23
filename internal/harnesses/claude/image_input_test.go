package claude

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

func TestClaudeImageAttachmentEncoding(t *testing.T) {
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

	// Image attachment produces Anthropic base64 content blocks.
	imgPath := filepath.Join(t.TempDir(), "shot.png")
	rawBytes := []byte("\x89PNG\r\n\x1a\nconduit-img")
	if err := os.WriteFile(imgPath, rawBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	content, err := messageContent(provider.OperationStartTurn, []provider.InputPart{
		{Kind: provider.InputInstruction, Text: "inspect button"},
		{Kind: provider.InputArtifactRef, URI: "file://" + imgPath, MediaType: "image/png"},
	})
	if err != nil {
		t.Fatalf("image messageContent: %v", err)
	}
	blocks, ok := content.([]claudeContentBlock)
	if !ok || len(blocks) != 2 {
		t.Fatalf("expected 2 claude content blocks, got %T %#v", content, content)
	}
	if blocks[0].Type != "text" || blocks[0].Text != "inspect button" {
		t.Fatalf("unexpected text block: %+v", blocks[0])
	}
	if blocks[1].Type != "image" || blocks[1].Source == nil ||
		blocks[1].Source.Type != "base64" ||
		blocks[1].Source.MediaType != "image/png" ||
		blocks[1].Source.Data != base64.StdEncoding.EncodeToString(rawBytes) {
		t.Fatalf("unexpected image block: %+v", blocks[1])
	}
	if _, err := json.Marshal(blocks); err != nil {
		t.Fatalf("marshal blocks: %v", err)
	}
}
