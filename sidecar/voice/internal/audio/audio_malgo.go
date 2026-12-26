//go:build malgo

package audio

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/MartinAndreev/conduit/sidecar/voice/internal/wav"
	"github.com/gen2brain/malgo"
)

// MalgoIO implements cross-platform local mic capture and WAV playback via miniaudio.
type MalgoIO struct {
	mu           sync.Mutex
	mctx         *malgo.AllocatedContext
	captureDev   *malgo.Device
	captureBuf   bytes.Buffer
	recording    bool
	playCancel   context.CancelFunc
	playDev      *malgo.Device
}

// NewPlatformIO constructs a malgo-backed cross-platform AudioIO.
func NewPlatformIO() (IO, error) {
	mctx, err := malgo.InitContext(nil, malgo.ContextConfig{}, nil)
	if err != nil {
		return nil, fmt.Errorf("init malgo context: %w", err)
	}
	return &MalgoIO{mctx: mctx}, nil
}

func (m *MalgoIO) BackendName() string  { return "malgo (miniaudio)" }
func (m *MalgoIO) MalgoSupported() bool { return true }

func (m *MalgoIO) StartCapture(_ context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.recording {
		return errors.New("recording already in progress")
	}
	m.captureBuf.Reset()

	cfg := malgo.DefaultDeviceConfig(malgo.Capture)
	cfg.Capture.Format = malgo.FormatS16
	cfg.Capture.Channels = 1
	cfg.SampleRate = 16000
	cfg.Alsa.NoMMap = 1

	onRecv := func(_, pInput []byte, _ uint32) {
		m.mu.Lock()
		if m.recording {
			m.captureBuf.Write(pInput)
		}
		m.mu.Unlock()
	}

	dev, err := malgo.InitDevice(m.mctx.Context, cfg, malgo.DeviceCallbacks{Data: onRecv})
	if err != nil {
		return fmt.Errorf("init capture device: %w", err)
	}
	if err := dev.Start(); err != nil {
		dev.Uninit()
		return fmt.Errorf("start capture device: %w", err)
	}
	m.captureDev = dev
	m.recording = true
	return nil
}

func (m *MalgoIO) StopCapture() ([]byte, error) {
	m.mu.Lock()
	if !m.recording || m.captureDev == nil {
		m.mu.Unlock()
		return nil, errors.New("no recording in progress")
	}
	dev := m.captureDev
	m.captureDev = nil
	m.recording = false
	m.mu.Unlock()

	_ = dev.Stop()
	dev.Uninit()

	m.mu.Lock()
	pcm := append([]byte(nil), m.captureBuf.Bytes()...)
	m.captureBuf.Reset()
	m.mu.Unlock()

	return wav.EncodePCM16(pcm, 16000, 1), nil
}

func (m *MalgoIO) PlayWAV(ctx context.Context, wavBytes []byte) error {
	parsed, err := wav.DecodePCM(wavBytes)
	if err != nil {
		return err
	}
	if parsed.BitsPerSample != 16 {
		return fmt.Errorf("unsupported WAV bit depth %d (expected 16)", parsed.BitsPerSample)
	}

	playCtx, cancel := context.WithCancel(ctx)
	m.mu.Lock()
	if m.playCancel != nil {
		m.playCancel()
	}
	m.playCancel = cancel
	m.mu.Unlock()
	defer cancel()

	cfg := malgo.DefaultDeviceConfig(malgo.Playback)
	cfg.Playback.Format = malgo.FormatS16
	cfg.Playback.Channels = uint32(parsed.Channels)
	cfg.SampleRate = parsed.SampleRate
	cfg.Alsa.NoMMap = 1

	var offset int
	doneCh := make(chan struct{}, 1)
	onSend := func(pOutput, _ []byte, _ uint32) {
		if offset >= len(parsed.PCM) {
			clear(pOutput)
			select {
			case doneCh <- struct{}{}:
			default:
			}
			return
		}
		n := copy(pOutput, parsed.PCM[offset:])
		offset += n
		if n < len(pOutput) {
			clear(pOutput[n:])
		}
	}

	dev, err := malgo.InitDevice(m.mctx.Context, cfg, malgo.DeviceCallbacks{Data: onSend})
	if err != nil {
		return fmt.Errorf("init playback device: %w", err)
	}
	m.mu.Lock()
	m.playDev = dev
	m.mu.Unlock()
	defer func() {
		_ = dev.Stop()
		dev.Uninit()
		m.mu.Lock()
		if m.playDev == dev {
			m.playDev = nil
		}
		m.mu.Unlock()
	}()

	if err := dev.Start(); err != nil {
		return fmt.Errorf("start playback device: %w", err)
	}

	timeout := parsed.Duration() + 2*time.Second
	if timeout < 3*time.Second {
		timeout = 3 * time.Second
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case <-doneCh:
		time.Sleep(80 * time.Millisecond) // allow hardware ring buffer drain
		return nil
	case <-playCtx.Done():
		return playCtx.Err()
	case <-timer.C:
		return nil
	}
}

func (m *MalgoIO) StopPlayback() error {
	m.mu.Lock()
	cancel := m.playCancel
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return nil
}

func (m *MalgoIO) Close() error {
	_ = m.StopPlayback()
	m.mu.Lock()
	dev := m.captureDev
	m.captureDev = nil
	m.recording = false
	mctx := m.mctx
	m.mctx = nil
	m.mu.Unlock()
	if dev != nil {
		_ = dev.Stop()
		dev.Uninit()
	}
	if mctx != nil {
		_ = mctx.Uninit()
		mctx.Free()
	}
	return nil
}
