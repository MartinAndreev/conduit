// Package voiceinfra implements the pure-Go infrastructure adapters for
// Conduit's optional Experimental Voice Mode (CON-29): spawning and talking to
// the isolated `conduit-voice-sidecar` loopback child process and downloading
// sherpa-onnx runtime & model archives on demand.
package voiceinfra

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/voice"
)

// SidecarManager supervises the optional `conduit-voice-sidecar` child process.
// It never spawns a process until explicitly requested while voice mode is enabled.
type SidecarManager struct {
	defaultDataDir string
	httpClient     *http.Client

	mu           sync.Mutex
	dataDir      string
	binaryPath   string
	cmd          *exec.Cmd
	baseURL      string
	bearerToken  string
	running      bool
	lastErr      string
	audioBackend string
	malgoOK      bool
	sherpaOK     bool
}

// NewSidecarManager constructs a lazy sidecar manager rooted at dataDir (~/.conduit/voice).
func NewSidecarManager(dataDir string) *SidecarManager {
	return &SidecarManager{
		defaultDataDir: dataDir,
		dataDir:        dataDir,
		httpClient: &http.Client{
			Timeout: 90 * time.Second,
		},
	}
}

// SetDataDir switches the active runtime/models directory passed to the sidecar's
// --data-dir flag. If the directory changed while the sidecar was running, it
// stops the old process so the next call launches with the updated directory.
func (m *SidecarManager) SetDataDir(dir string) {
	clean := strings.TrimSpace(dir)
	if clean == "" {
		clean = m.defaultDataDir
	}
	var needsStop bool
	_ = lockscope.WithMutexLock(&m.mu, func() error {
		if m.dataDir != clean {
			m.dataDir = clean
			m.sherpaOK = false
			needsStop = m.running
		}
		return nil
	})
	if needsStop {
		_ = m.Stop()
	}
}

func (m *SidecarManager) activeDataDir() string {
	var dir string
	_ = lockscope.WithMutexLock(&m.mu, func() error {
		dir = m.dataDir
		return nil
	})
	if dir == "" {
		return m.defaultDataDir
	}
	return dir
}

// Probe returns binary discovery + current sidecar runtime health without starting it.
func (m *SidecarManager) Probe(ctx context.Context, overridePath string) voice.SidecarHealth {
	binPath := m.resolveBinary(overridePath)

	var (
		running bool
		baseURL string
		token   string
		lastErr string
		backend string
		malgoOK bool
		sherpa  bool
	)
	_ = lockscope.WithMutexLock(&m.mu, func() error {
		running = m.running
		baseURL = m.baseURL
		token = m.bearerToken
		lastErr = m.lastErr
		backend = m.audioBackend
		malgoOK = m.malgoOK
		sherpa = m.sherpaOK
		return nil
	})

	if running && baseURL != "" {
		if h, err := m.fetchHealth(ctx, baseURL, token); err == nil {
			backend = h.AudioBackend
			malgoOK = h.MalgoSupported
			sherpa = h.SherpaAvailable
			lastErr = ""
			_ = lockscope.WithMutexLock(&m.mu, func() error {
				m.audioBackend = backend
				m.malgoOK = malgoOK
				m.sherpaOK = sherpa
				m.lastErr = ""
				return nil
			})
		}
	}
	if !sherpa {
		sherpa = RuntimeInstalled(m.activeDataDir())
	}

	return voice.SidecarHealth{
		BinaryFound:     binPath != "",
		BinaryPath:      binPath,
		Running:         running,
		AudioBackend:    backend,
		MalgoSupported:  malgoOK,
		SherpaAvailable: sherpa,
		LastError:       lastErr,
	}
}

// EnsureStarted lazily launches conduit-voice-sidecar if not already running.
func (m *SidecarManager) EnsureStarted(ctx context.Context, overridePath string) error {
	var already bool
	_ = lockscope.WithMutexLock(&m.mu, func() error {
		already = m.running && m.baseURL != ""
		return nil
	})
	if already {
		return nil
	}

	binPath := m.resolveBinary(overridePath)
	if binPath == "" {
		err := fmt.Errorf("%w: build it with scripts/build-voice-sidecar.sh or set sidecar_binary_path", voice.ErrSidecarUnavailable)
		_ = lockscope.WithMutexLock(&m.mu, func() error {
			m.lastErr = err.Error()
			return nil
		})
		return err
	}

	dataDir := m.activeDataDir()
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return fmt.Errorf("create voice data dir: %w", err)
	}

	cmd := exec.Command(binPath, "--listen", "127.0.0.1:0", "--data-dir", dataDir)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("sidecar stdout pipe: %w", err)
	}
	var stderrBuf bytes.Buffer
	cmd.Stderr = &stderrBuf

	if err := cmd.Start(); err != nil {
		_ = lockscope.WithMutexLock(&m.mu, func() error {
			m.lastErr = err.Error()
			return nil
		})
		return fmt.Errorf("%w: start %s: %v", voice.ErrSidecarUnavailable, binPath, err)
	}

	type readyMsg struct {
		url   string
		token string
		err   error
	}
	readyCh := make(chan readyMsg, 1)
	go func() {
		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if strings.HasPrefix(line, "conduit-voice-sidecar ready ") {
				var u, tok string
				for _, field := range strings.Fields(line) {
					if strings.HasPrefix(field, "url=") {
						u = strings.TrimPrefix(field, "url=")
					} else if strings.HasPrefix(field, "token=") {
						tok = strings.TrimPrefix(field, "token=")
					}
				}
				if u != "" && tok != "" {
					readyCh <- readyMsg{url: u, token: tok}
					return
				}
			}
		}
		readyCh <- readyMsg{err: fmt.Errorf("sidecar exited before ready handshake: %s", strings.TrimSpace(stderrBuf.String()))}
	}()

	startCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	select {
	case msg := <-readyCh:
		if msg.err != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			_ = lockscope.WithMutexLock(&m.mu, func() error {
				m.lastErr = msg.err.Error()
				return nil
			})
			return fmt.Errorf("%w: %v", voice.ErrSidecarUnavailable, msg.err)
		}
		_ = lockscope.WithMutexLock(&m.mu, func() error {
			m.cmd = cmd
			m.binaryPath = binPath
			m.baseURL = msg.url
			m.bearerToken = msg.token
			m.running = true
			m.lastErr = ""
			return nil
		})
		go m.watchProcess(cmd)
		_ = m.Probe(startCtx, overridePath)
		return nil
	case <-startCtx.Done():
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		err := fmt.Errorf("%w: timed out waiting for sidecar ready handshake", voice.ErrSidecarUnavailable)
		_ = lockscope.WithMutexLock(&m.mu, func() error {
			m.lastErr = err.Error()
			return nil
		})
		return err
	}
}

func (m *SidecarManager) watchProcess(cmd *exec.Cmd) {
	waitErr := cmd.Wait()
	_ = lockscope.WithMutexLock(&m.mu, func() error {
		if m.cmd == cmd {
			m.cmd = nil
			m.running = false
			m.baseURL = ""
			m.bearerToken = ""
			if waitErr != nil {
				m.lastErr = waitErr.Error()
			}
		}
		return nil
	})
}

// Stop terminates the sidecar process cleanly if running.
func (m *SidecarManager) Stop() error {
	var cmd *exec.Cmd
	_ = lockscope.WithMutexLock(&m.mu, func() error {
		cmd = m.cmd
		m.cmd = nil
		m.running = false
		m.baseURL = ""
		m.bearerToken = ""
		return nil
	})
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	_ = cmd.Process.Signal(os.Interrupt)
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		_ = cmd.Process.Kill()
	}
	return nil
}

// Transcribe sends PCM16 WAV bytes to the sidecar's sherpa-onnx STT endpoint.
func (m *SidecarManager) Transcribe(ctx context.Context, overridePath string, wavBytes []byte, modelID voice.STTModelID, language string) (voice.TranscribeResult, error) {
	if err := m.EnsureStarted(ctx, overridePath); err != nil {
		return voice.TranscribeResult{}, err
	}
	baseURL, token := m.endpoint()
	q := url.Values{}
	q.Set("model", string(modelID))
	if language != "" && language != "auto" {
		q.Set("language", language)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/v1/transcribe?"+q.Encode(), bytes.NewReader(wavBytes))
	if err != nil {
		return voice.TranscribeResult{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "audio/wav")

	resp, err := m.httpClient.Do(req)
	if err != nil {
		return voice.TranscribeResult{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return voice.TranscribeResult{}, decodeSidecarError(resp.Body, resp.StatusCode)
	}
	var out voice.TranscribeResult
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return voice.TranscribeResult{}, err
	}
	if out.ModelID == "" {
		out.ModelID = modelID
	}
	return out, nil
}

// Synthesize asks the sidecar to render text into PCM16 WAV bytes.
func (m *SidecarManager) Synthesize(ctx context.Context, overridePath, text string, modelID voice.TTSModelID, voiceName string, rate float64) ([]byte, int64, error) {
	if err := m.EnsureStarted(ctx, overridePath); err != nil {
		return nil, 0, err
	}
	baseURL, token := m.endpoint()
	body, _ := json.Marshal(map[string]any{
		"text":        text,
		"model_id":    string(modelID),
		"voice":       voiceName,
		"speech_rate": rate,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/v1/synthesize", bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := m.httpClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, 0, decodeSidecarError(resp.Body, resp.StatusCode)
	}
	wavBytes, err := io.ReadAll(io.LimitReader(resp.Body, 32*1024*1024))
	if err != nil {
		return nil, 0, err
	}
	durMS, _ := strconv.ParseInt(resp.Header.Get("X-Conduit-Duration-MS"), 10, 64)
	return wavBytes, durMS, nil
}

// StartLocalRecord begins microphone capture on the local machine via malgo.
func (m *SidecarManager) StartLocalRecord(ctx context.Context, overridePath string) error {
	if err := m.EnsureStarted(ctx, overridePath); err != nil {
		return err
	}
	baseURL, token := m.endpoint()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/v1/record/start", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return decodeSidecarError(resp.Body, resp.StatusCode)
	}
	return nil
}

// StopLocalRecord stops local malgo capture and returns the captured 16kHz PCM16 WAV bytes.
func (m *SidecarManager) StopLocalRecord(ctx context.Context, overridePath string) ([]byte, error) {
	if err := m.EnsureStarted(ctx, overridePath); err != nil {
		return nil, err
	}
	baseURL, token := m.endpoint()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/v1/record/stop", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, decodeSidecarError(resp.Body, resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, voice.MaxAudioUploadBytes))
}

// PlayLocalWAV streams WAV bytes to the sidecar's local malgo audio playback.
func (m *SidecarManager) PlayLocalWAV(ctx context.Context, overridePath string, wavBytes []byte) error {
	if err := m.EnsureStarted(ctx, overridePath); err != nil {
		return err
	}
	baseURL, token := m.endpoint()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/v1/play", bytes.NewReader(wavBytes))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "audio/wav")
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return decodeSidecarError(resp.Body, resp.StatusCode)
	}
	return nil
}

// StopLocalPlayback immediately halts active local speaker playback on the sidecar.
func (m *SidecarManager) StopLocalPlayback(ctx context.Context) error {
	baseURL, token := m.endpoint()
	if baseURL == "" {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/v1/stop", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	return nil
}

func (m *SidecarManager) endpoint() (string, string) {
	var u, tok string
	_ = lockscope.WithMutexLock(&m.mu, func() error {
		u = m.baseURL
		tok = m.bearerToken
		return nil
	})
	return u, tok
}

type sidecarHealthWire struct {
	AudioBackend    string `json:"audio_backend"`
	MalgoSupported  bool   `json:"malgo_supported"`
	SherpaAvailable bool   `json:"sherpa_available"`
}

func (m *SidecarManager) fetchHealth(ctx context.Context, baseURL, token string) (sidecarHealthWire, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/health", nil)
	if err != nil {
		return sidecarHealthWire{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return sidecarHealthWire{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return sidecarHealthWire{}, fmt.Errorf("sidecar health HTTP %d", resp.StatusCode)
	}
	var out sidecarHealthWire
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return sidecarHealthWire{}, err
	}
	return out, nil
}

func (m *SidecarManager) resolveBinary(overridePath string) string {
	exeName := "conduit-voice-sidecar"
	if runtime.GOOS == "windows" {
		exeName += ".exe"
	}
	candidates := []string{}
	if p := strings.TrimSpace(overridePath); p != "" {
		candidates = append(candidates, p)
	}
	candidates = append(candidates, filepath.Join(m.defaultDataDir, "bin", exeName))
	if activeDir := m.activeDataDir(); activeDir != "" && activeDir != m.defaultDataDir {
		candidates = append(candidates, filepath.Join(activeDir, "bin", exeName))
	}
	if self, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(self), exeName))
	}
	for _, cand := range candidates {
		if info, err := os.Stat(cand); err == nil && !info.IsDir() {
			return cand
		}
	}
	if p, err := exec.LookPath(exeName); err == nil {
		return p
	}
	return ""
}

func decodeSidecarError(body io.Reader, status int) error {
	raw, _ := io.ReadAll(io.LimitReader(body, 8192))
	var payload struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(raw, &payload) == nil && strings.TrimSpace(payload.Error) != "" {
		return errors.New(strings.TrimSpace(payload.Error))
	}
	msg := strings.TrimSpace(string(raw))
	if msg == "" {
		return fmt.Errorf("sidecar HTTP %d", status)
	}
	return fmt.Errorf("sidecar HTTP %d: %s", status, msg)
}
