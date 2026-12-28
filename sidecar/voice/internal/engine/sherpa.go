// Package engine invokes the cross-platform sherpa-onnx offline STT and TTS
// runtimes installed under <dataDir>/runtime and <dataDir>/models.
package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// SherpaEngine locates installed sherpa-onnx binaries and model files and runs
// pure Transcribe(wav) -> text and Synthesize(text) -> wav operations.
type SherpaEngine struct {
	DataDir string
}

// Available reports whether the sherpa-onnx offline ASR/TTS binaries exist.
func (e *SherpaEngine) Available() bool {
	_, sttErr := e.findBinary("sherpa-onnx-offline")
	_, ttsErr := e.findBinary("sherpa-onnx-offline-tts")
	return sttErr == nil || ttsErr == nil
}

// Transcribe converts a 16kHz PCM WAV buffer into text using the requested model.
func (e *SherpaEngine) Transcribe(ctx context.Context, wavBytes []byte, modelID, language string) (string, error) {
	binPath, err := e.findBinary("sherpa-onnx-offline")
	if err != nil {
		return "", fmt.Errorf("sherpa-onnx-offline runtime not installed: %w", err)
	}
	modelDir := filepath.Join(e.DataDir, "models", modelID)
	args, err := BuildSTTArgs(modelDir, modelID, language)
	if err != nil {
		return "", err
	}
	workDir := modelWorkDir(modelDir)

	tmp, err := os.CreateTemp("", "conduit-stt-*.wav")
	if err != nil {
		return "", err
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }()
	if _, err := tmp.Write(wavBytes); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}

	args = append(args, tmpPath)
	cmd := exec.CommandContext(ctx, binPath, args...)
	if workDir != "" {
		cmd.Dir = workDir
	}
	cmd.Env = e.runtimeEnv(binPath)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("sherpa-onnx-offline failed: %w (%s)", err, summarizeStderr(stderr.String()))
	}
	return ParseSherpaSTTOutput(stdout.String() + "\n" + stderr.String()), nil
}

// Synthesize renders text into PCM16 WAV bytes using the requested Piper or Kokoro model.
func (e *SherpaEngine) Synthesize(ctx context.Context, text, modelID, voice string, speechRate float64) ([]byte, error) {
	binPath, err := e.findBinary("sherpa-onnx-offline-tts")
	if err != nil {
		return nil, fmt.Errorf("sherpa-onnx-offline-tts runtime not installed: %w", err)
	}
	modelDir := filepath.Join(e.DataDir, "models", modelID)
	workDir := modelWorkDir(modelDir)
	outFile, err := os.CreateTemp("", "conduit-tts-*.wav")
	if err != nil {
		return nil, err
	}
	outPath := outFile.Name()
	_ = outFile.Close()
	defer func() { _ = os.Remove(outPath) }()

	args, err := BuildTTSArgs(modelDir, modelID, voice, speechRate, outPath, text)
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, binPath, args...)
	if workDir != "" {
		cmd.Dir = workDir
	}
	cmd.Env = e.runtimeEnv(binPath)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("sherpa-onnx-offline-tts failed: %w (%s)", err, summarizeStderr(stderr.String()))
	}
	wavBytes, err := os.ReadFile(outPath)
	if err != nil {
		return nil, fmt.Errorf("read synthesized wav: %w", err)
	}
	if len(wavBytes) < 44 {
		return nil, errors.New("sherpa-onnx-offline-tts produced empty WAV output")
	}
	return wavBytes, nil
}

// BuildSTTArgs resolves model files inside modelDir and constructs CLI flags
// for Parakeet TDT v3 or Whisper models.
func BuildSTTArgs(modelDir, modelID, language string) ([]string, error) {
	if _, err := os.Stat(modelDir); err != nil {
		return nil, fmt.Errorf("speech model %q is not installed at %s", modelID, modelDir)
	}
	tokens := findFirstFile(modelDir, func(name string) bool { return strings.HasSuffix(name, "tokens.txt") })
	if tokens == "" {
		return nil, fmt.Errorf("model %q missing tokens.txt", modelID)
	}

	lowerID := strings.ToLower(modelID)
	if strings.Contains(lowerID, "whisper") {
		encoder := findPreferredONNX(modelDir, "encoder")
		decoder := findPreferredONNX(modelDir, "decoder")
		if encoder == "" || decoder == "" {
			return nil, fmt.Errorf("whisper model %q missing encoder/decoder onnx files", modelID)
		}
		args := []string{
			"--whisper-encoder=" + encoder,
			"--whisper-decoder=" + decoder,
			"--tokens=" + tokens,
			"--whisper-task=transcribe",
			"--num-threads=4",
		}
		if language == "bg" || language == "en" {
			args = append(args, "--whisper-language="+language)
		}
		return args, nil
	}

	// Parakeet TDT v3 (NeMo Transducer)
	encoder := findPreferredONNX(modelDir, "encoder")
	decoder := findPreferredONNX(modelDir, "decoder")
	joiner := findPreferredONNX(modelDir, "joiner")
	if encoder == "" || decoder == "" || joiner == "" {
		return nil, fmt.Errorf("transducer model %q missing encoder/decoder/joiner onnx files", modelID)
	}
	return []string{
		"--encoder=" + encoder,
		"--decoder=" + decoder,
		"--joiner=" + joiner,
		"--tokens=" + tokens,
		"--model-type=nemo_transducer",
		"--num-threads=4",
	}, nil
}

// BuildTTSArgs resolves model files inside modelDir and constructs CLI flags
// for Piper VITS or Kokoro TTS models.
func BuildTTSArgs(modelDir, modelID, voice string, speechRate float64, outPath, text string) ([]string, error) {
	if _, err := os.Stat(modelDir); err != nil {
		return nil, fmt.Errorf("TTS model %q is not installed at %s", modelID, modelDir)
	}
	tokens := findFirstFile(modelDir, func(name string) bool { return strings.HasSuffix(name, "tokens.txt") })
	if tokens == "" {
		return nil, fmt.Errorf("TTS model %q missing tokens.txt", modelID)
	}
	espeakDir := findDirNamed(modelDir, "espeak-ng-data")
	if speechRate <= 0 {
		speechRate = 1.0
	}

	lowerID := strings.ToLower(modelID)
	if strings.Contains(lowerID, "kokoro") {
		modelFile := findFirstFile(modelDir, func(name string) bool { return strings.HasSuffix(name, ".onnx") })
		voicesFile := findFirstFile(modelDir, func(name string) bool { return strings.HasSuffix(name, "voices.bin") })
		if modelFile == "" || voicesFile == "" {
			return nil, fmt.Errorf("kokoro model %q missing model.onnx or voices.bin", modelID)
		}
		args := []string{
			"--kokoro-model=" + modelFile,
			"--kokoro-voices=" + voicesFile,
			"--kokoro-tokens=" + tokens,
			fmt.Sprintf("--kokoro-length-scale=%.2f", 1.0/speechRate),
			"--output-filename=" + outPath,
			"--num-threads=4",
		}
		if espeakDir != "" {
			args = append(args, "--kokoro-data-dir="+espeakDir)
		}
		if sid := strings.TrimSpace(voice); sid != "" {
			args = append(args, "--sid="+sid)
		}
		return append(args, text), nil
	}

	// Piper VITS (including Bulgarian vits-piper-bg_BG-dimitar-medium)
	modelFile := findFirstFile(modelDir, func(name string) bool { return strings.HasSuffix(name, ".onnx") })
	if modelFile == "" {
		return nil, fmt.Errorf("piper model %q missing .onnx file", modelID)
	}
	args := []string{
		"--vits-model=" + modelFile,
		"--vits-tokens=" + tokens,
		fmt.Sprintf("--vits-length-scale=%.2f", 1.0/speechRate),
		"--output-filename=" + outPath,
		"--num-threads=4",
	}
	if espeakDir != "" {
		args = append(args, "--vits-data-dir="+espeakDir)
	}
	if sid := strings.TrimSpace(voice); sid != "" {
		args = append(args, "--sid="+sid)
	}
	return append(args, text), nil
}

// ParseSherpaSTTOutput extracts the transcribed text from sherpa-onnx-offline output.
func ParseSherpaSTTOutput(raw string) string {
	lines := strings.Split(raw, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if strings.HasPrefix(line, "{") && strings.Contains(line, `"text"`) {
			var payload struct {
				Text string `json:"text"`
			}
			if err := json.Unmarshal([]byte(line), &payload); err == nil && strings.TrimSpace(payload.Text) != "" {
				return strings.TrimSpace(payload.Text)
			}
		}
	}
	// Fallback: non-diagnostic last non-empty line.
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" || strings.HasPrefix(line, "/") || strings.Contains(line, "Elapsed seconds") || strings.Contains(line, "RTF") || strings.HasPrefix(line, "----") {
			continue
		}
		return line
	}
	return ""
}

func (e *SherpaEngine) findBinary(name string) (string, error) {
	exe := name
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	runtimeDir := filepath.Join(e.DataDir, "runtime")
	if found := findFirstFile(runtimeDir, func(n string) bool { return filepath.Base(n) == exe }); found != "" {
		return found, nil
	}
	if p, err := exec.LookPath(exe); err == nil {
		return p, nil
	}
	return "", fmt.Errorf("%s not found in %s or PATH", exe, runtimeDir)
}

func (e *SherpaEngine) runtimeEnv(binPath string) []string {
	env := os.Environ()
	binDir := filepath.Dir(binPath)
	libDir := filepath.Clean(filepath.Join(binDir, "..", "lib"))
	switch runtime.GOOS {
	case "darwin":
		env = append(env, "DYLD_LIBRARY_PATH="+libDir+":"+binDir+":"+os.Getenv("DYLD_LIBRARY_PATH"))
	case "linux":
		env = append(env, "LD_LIBRARY_PATH="+libDir+":"+binDir+":"+os.Getenv("LD_LIBRARY_PATH"))
	case "windows":
		env = append(env, "PATH="+libDir+";"+binDir+";"+os.Getenv("PATH"))
	}
	return env
}

func findPreferredONNX(root, token string) string {
	var int8Match, fallback string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		base := strings.ToLower(d.Name())
		if !strings.HasSuffix(base, ".onnx") || !strings.Contains(base, token) {
			return nil
		}
		if strings.Contains(base, "int8") {
			int8Match = p
		} else if fallback == "" {
			fallback = p
		}
		return nil
	})
	if int8Match != "" {
		return int8Match
	}
	return fallback
}

func findFirstFile(root string, match func(path string) bool) string {
	var found string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || found != "" {
			return nil
		}
		if match(p) {
			found = p
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

func findDirNamed(root, name string) string {
	var found string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() || found != "" {
			return nil
		}
		if d.Name() == name {
			found = p
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

// modelWorkDir returns the directory containing the model's .onnx files so
// ONNX Runtime resolves external .weights files (e.g. Parakeet encoder.int8.weights).
func modelWorkDir(modelRoot string) string {
	if p := findFirstFile(modelRoot, func(name string) bool { return strings.HasSuffix(strings.ToLower(name), ".onnx") }); p != "" {
		return filepath.Dir(p)
	}
	return modelRoot
}

func summarizeStderr(raw string) string {
	lines := strings.Split(strings.TrimSpace(raw), "\n")
	var kept []string
	for _, line := range lines {
		l := strings.TrimSpace(line)
		if l == "" || strings.HasPrefix(l, "OfflineRecognizerConfig(") || strings.HasPrefix(l, "OfflineTtsConfig(") {
			continue
		}
		kept = append(kept, l)
	}
	if len(kept) > 4 {
		kept = kept[len(kept)-4:]
	}
	if len(kept) == 0 {
		return "see sidecar logs"
	}
	return strings.Join(kept, " | ")
}
