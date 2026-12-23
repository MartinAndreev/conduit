package opencode

import (
	"testing"

	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

func TestOpenCodeImagePDFAndMarkdownAttachmentSplitting(t *testing.T) {
	text, files := splitOpenCodeParts([]provider.InputPart{
		{Kind: provider.InputInstruction, Text: "check layout"},
		{Kind: provider.InputArtifactRef, URI: "file:///tmp/shot.png", MediaType: "image/png"},
		{Kind: provider.InputArtifactRef, URI: "file:///tmp/spec.pdf", MediaType: "application/pdf"},
		{Kind: provider.InputArtifactRef, URI: "file:///tmp/notes.md", MediaType: "text/markdown"},
	})
	if text != "check layout" {
		t.Fatalf("expected text 'check layout', got %q", text)
	}
	if len(files) != 3 || files[0] != "/tmp/shot.png" || files[1] != "/tmp/spec.pdf" || files[2] != "/tmp/notes.md" {
		t.Fatalf("expected all 3 attached files passed via --file, got %+v", files)
	}
}
