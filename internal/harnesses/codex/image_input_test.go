package codex

import (
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

func TestCodexImageAttachmentEncoding(t *testing.T) {
	caps := codexCapabilities(provider.ModelSelection{}, "", "", time.Now())
	if got := caps.SupportFor(provider.CapabilityInputImage); got != provider.SupportSupported {
		t.Fatalf("expected CapabilityInputImage supported, got %s", got)
	}

	inputs, err := codexInputs([]provider.InputPart{
		{Kind: provider.InputInstruction, Text: "fix alignment"},
		{Kind: provider.InputArtifactRef, URI: "file:///tmp/shot.png", MediaType: "image/png"},
	})
	if err != nil {
		t.Fatalf("codexInputs: %v", err)
	}
	if len(inputs) != 2 {
		t.Fatalf("expected 2 inputs, got %+v", inputs)
	}
	if inputs[0].Type != "text" || inputs[0].Text != "fix alignment" {
		t.Fatalf("unexpected text input: %+v", inputs[0])
	}
	if inputs[1].Type != "localImage" || inputs[1].Path != "/tmp/shot.png" {
		t.Fatalf("unexpected image input: %+v", inputs[1])
	}
}
