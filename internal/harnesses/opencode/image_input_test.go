package opencode

import (
	"testing"

	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

func TestOpenCodeImageAttachmentSplitting(t *testing.T) {
	text, files := splitOpenCodeParts([]provider.InputPart{
		{Kind: provider.InputInstruction, Text: "check layout"},
		{Kind: provider.InputArtifactRef, URI: "file:///tmp/shot.png", MediaType: "image/png"},
	})
	if text != "check layout" {
		t.Fatalf("expected text 'check layout', got %q", text)
	}
	if len(files) != 1 || files[0] != "/tmp/shot.png" {
		t.Fatalf("expected image file /tmp/shot.png, got %+v", files)
	}
}
