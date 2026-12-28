//go:build !malgo

package audio

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"sync"
)

// FallbackIO runs when the sidecar is built without `-tags malgo` (for CGo-free
// unit tests or headless Linux environments). Playback still works via standard
// OS audio utilities where available, while local mic capture requires the
// `malgo` build tag (or browser/PWA MediaRecorder upload via /v1/transcribe).
type FallbackIO struct {
	mu         sync.Mutex
	playCancel context.CancelFunc
}

// NewPlatformIO constructs the CGo-free fallback AudioIO.
func NewPlatformIO() (IO, error) {
	return &FallbackIO{}, nil
}

func (f *FallbackIO) BackendName() string  { return "os-fallback (build with -tags malgo for local mic)" }
func (f *FallbackIO) MalgoSupported() bool { return false }

func (f *FallbackIO) StartCapture(_ context.Context) error {
	return errors.New("local desktop mic capture requires conduit-voice-sidecar built with -tags malgo (run scripts/build-voice-sidecar.sh), or use browser/PWA dictation")
}

func (f *FallbackIO) StopCapture() ([]byte, error) {
	return nil, errors.New("no recording in progress")
}

func (f *FallbackIO) PlayWAV(ctx context.Context, wavBytes []byte) error {
	tmp, err := os.CreateTemp("", "conduit-voice-*.wav")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }()
	if _, err := tmp.Write(wavBytes); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}

	playCtx, cancel := context.WithCancel(ctx)
	f.mu.Lock()
	if f.playCancel != nil {
		f.playCancel()
	}
	f.playCancel = cancel
	f.mu.Unlock()
	defer cancel()

	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.CommandContext(playCtx, "afplay", tmpPath)
	case "linux":
		if _, err := exec.LookPath("aplay"); err == nil {
			cmd = exec.CommandContext(playCtx, "aplay", "-q", tmpPath)
		} else if _, err := exec.LookPath("paplay"); err == nil {
			cmd = exec.CommandContext(playCtx, "paplay", tmpPath)
		} else {
			return errors.New("no audio player found (install aplay/paplay or build sidecar with -tags malgo)")
		}
	case "windows":
		cmd = exec.CommandContext(playCtx, "powershell", "-NoProfile", "-Command",
			fmt.Sprintf("(New-Object Media.SoundPlayer '%s').PlaySync()", tmpPath))
	default:
		return fmt.Errorf("unsupported OS %s for fallback audio playback", runtime.GOOS)
	}
	return cmd.Run()
}

func (f *FallbackIO) StopPlayback() error {
	f.mu.Lock()
	cancel := f.playCancel
	f.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return nil
}

func (f *FallbackIO) Close() error {
	return f.StopPlayback()
}
