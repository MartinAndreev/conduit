package codex

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/fileuri"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
	"github.com/MartinAndreev/conduit/internal/testtemp"
)

func TestCodexImagePDFAndMarkdownAttachmentEncoding(t *testing.T) {
	caps := codexCapabilities(provider.ModelSelection{}, "", "", time.Now())
	if got := caps.SupportFor(provider.CapabilityInputImage); got != provider.SupportSupported {
		t.Fatalf("expected CapabilityInputImage supported, got %s", got)
	}

	dir := t.TempDir()
	mdPath := filepath.Join(dir, "plan.md")
	if err := os.WriteFile(mdPath, []byte("# Plan\n- Step 1"), 0o600); err != nil {
		t.Fatal(err)
	}

	inputs, err := codexInputs([]provider.InputPart{
		{Kind: provider.InputInstruction, Text: "fix alignment"},
		{Kind: provider.InputArtifactRef, URI: fileuri.FromPath(testtemp.Abs("/tmp/shot.png")), MediaType: "image/png"},
		{Kind: provider.InputArtifactRef, URI: fileuri.FromPath(mdPath), MediaType: "text/markdown"},
		{Kind: provider.InputArtifactRef, URI: fileuri.FromPath(testtemp.Abs("/tmp/design.pdf")), MediaType: "application/pdf"},
	})
	if err != nil {
		t.Fatalf("codexInputs: %v", err)
	}
	if len(inputs) != 4 {
		t.Fatalf("expected 4 inputs, got %+v", inputs)
	}
	if inputs[1].Type != "localImage" || inputs[1].Path != testtemp.Abs("/tmp/shot.png") {
		t.Fatalf("unexpected image input: %+v", inputs[1])
	}
	if inputs[2].Type != "text" || !strings.Contains(inputs[2].Text, "# Plan") {
		t.Fatalf("unexpected markdown input: %+v", inputs[2])
	}
	if inputs[3].Type != "text" || !strings.Contains(inputs[3].Text, testtemp.Abs("/tmp/design.pdf")) {
		t.Fatalf("unexpected pdf ref input: %+v", inputs[3])
	}
}
