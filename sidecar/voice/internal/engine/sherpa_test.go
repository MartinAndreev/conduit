package engine

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestParseSherpaSTTOutput(t *testing.T) {
	raw := `
/tmp/conduit-stt-123.wav
{"text": "  Здравей Conduit, пусни go test. ", "timestamps": [], "tokens": []}
----
num threads: 4
Elapsed seconds: 0.42 s
Real time factor (RTF): 0.14
`
	if got := ParseSherpaSTTOutput(raw); got != "Здравей Conduit, пусни go test." {
		t.Fatalf("ParseSherpaSTTOutput = %q", got)
	}
}

func TestBuildSTTAndTTSArgs(t *testing.T) {
	dir := t.TempDir()

	// Parakeet TDT v3 layout
	pkDir := filepath.Join(dir, "parakeet")
	_ = os.MkdirAll(pkDir, 0o755)
	for _, f := range []string{"encoder.int8.onnx", "decoder.int8.onnx", "joiner.int8.onnx", "tokens.txt"} {
		_ = os.WriteFile(filepath.Join(pkDir, f), []byte("x"), 0o644)
	}
	args, err := BuildSTTArgs(pkDir, "parakeet-tdt-0.6b-v3-int8", "bg")
	if err != nil {
		t.Fatalf("BuildSTTArgs parakeet: %v", err)
	}
	if !slices.Contains(args, "--model-type=nemo_transducer") {
		t.Fatalf("expected --model-type=nemo_transducer in %v", args)
	}

	// Piper Bulgarian layout
	piperDir := filepath.Join(dir, "piper")
	_ = os.MkdirAll(filepath.Join(piperDir, "espeak-ng-data"), 0o755)
	for _, f := range []string{"bg_BG-dimitar-medium.onnx", "tokens.txt"} {
		_ = os.WriteFile(filepath.Join(piperDir, f), []byte("x"), 0o644)
	}
	ttsArgs, err := BuildTTSArgs(piperDir, "vits-piper-bg_BG-dimitar-medium", "", 1.0, "/tmp/out.wav", "Здравей")
	if err != nil {
		t.Fatalf("BuildTTSArgs piper: %v", err)
	}
	if ttsArgs[len(ttsArgs)-1] != "Здравей" {
		t.Fatalf("expected text as final arg, got %v", ttsArgs)
	}
}
