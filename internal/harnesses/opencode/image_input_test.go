package opencode

import (
	"testing"

	"github.com/MartinAndreev/conduit/internal/fileuri"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
	"github.com/MartinAndreev/conduit/internal/testtemp"
)

func TestOpenCodeImagePDFAndMarkdownAttachmentSplitting(t *testing.T) {
	text, files := splitOpenCodeParts([]provider.InputPart{
		{Kind: provider.InputInstruction, Text: "check layout"},
		{Kind: provider.InputArtifactRef, URI: fileuri.FromPath(testtemp.Abs("/tmp/shot.png")), MediaType: "image/png"},
		{Kind: provider.InputArtifactRef, URI: fileuri.FromPath(testtemp.Abs("/tmp/spec.pdf")), MediaType: "application/pdf"},
		{Kind: provider.InputArtifactRef, URI: fileuri.FromPath(testtemp.Abs("/tmp/notes.md")), MediaType: "text/markdown"},
	})
	if text != "check layout" {
		t.Fatalf("expected text 'check layout', got %q", text)
	}
	if len(files) != 3 || files[0] != testtemp.Abs("/tmp/shot.png") || files[1] != testtemp.Abs("/tmp/spec.pdf") || files[2] != testtemp.Abs("/tmp/notes.md") {
		t.Fatalf("expected all 3 attached files passed via --file, got %+v", files)
	}
}
