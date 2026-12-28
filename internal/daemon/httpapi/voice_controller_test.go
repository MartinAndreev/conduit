package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	appvoice "github.com/MartinAndreev/conduit/internal/app/voice"
	"github.com/MartinAndreev/conduit/internal/daemon/httpapi"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/lock"
	domainvoice "github.com/MartinAndreev/conduit/internal/voice"
	"github.com/MartinAndreev/conduit/internal/voiceinfra"
)

type stubVoiceSidecar struct{}

func (stubVoiceSidecar) SetDataDir(_ string) {}
func (stubVoiceSidecar) Probe(_ context.Context, _ string) domainvoice.SidecarHealth {
	return domainvoice.SidecarHealth{BinaryFound: true, MalgoSupported: true, SherpaAvailable: true}
}
func (stubVoiceSidecar) EnsureStarted(_ context.Context, _ string) error { return nil }
func (stubVoiceSidecar) Stop() error                                     { return nil }
func (stubVoiceSidecar) Transcribe(_ context.Context, _ string, _ []byte, modelID domainvoice.STTModelID, lang string) (domainvoice.TranscribeResult, error) {
	return domainvoice.TranscribeResult{Text: "тест", Language: lang, ModelID: modelID, DurationMS: 12}, nil
}
func (stubVoiceSidecar) Synthesize(_ context.Context, _, _ string, _ domainvoice.TTSModelID, _ string, _ float64) ([]byte, int64, error) {
	return []byte("RIFF\x24\x00\x00\x00WAVEfmt "), 100, nil
}
func (stubVoiceSidecar) StartLocalRecord(_ context.Context, _ string) error { return nil }
func (stubVoiceSidecar) StopLocalRecord(_ context.Context, _ string) ([]byte, error) {
	return []byte("RIFF\x24\x00\x00\x00WAVEfmt "), nil
}
func (stubVoiceSidecar) PlayLocalWAV(_ context.Context, _ string, _ []byte) error { return nil }
func (stubVoiceSidecar) StopLocalPlayback(_ context.Context) error                { return nil }

type stubVoiceDownloader struct{}

func (stubVoiceDownloader) SetDataDir(_ string) {}
func (stubVoiceDownloader) AnnotateCatalog(specs []domainvoice.ModelSpec) []domainvoice.ModelSpec {
	return specs
}
func (stubVoiceDownloader) IsInstalled(_ domainvoice.ModelSpec) bool { return true }
func (stubVoiceDownloader) Download(_ context.Context, _ domainvoice.ModelSpec, _ voiceinfra.ProgressFunc) error {
	return nil
}
func (stubVoiceDownloader) Delete(_ domainvoice.ModelSpec) error                 { return nil }
func (stubVoiceDownloader) Migrate(_ context.Context, _, _ string) error         { return nil }

func TestVoiceEndpointsRequireOptInAndWorkWhenEnabled(t *testing.T) {
	homeDir := shortHomeDir(t, "conduit-voice-")
	paths, err := lock.ResolvePaths(context.Background(), func() (string, error) { return homeDir, nil })
	if err != nil {
		t.Fatalf("ResolvePaths: %v", err)
	}
	voiceSvc := appvoice.NewService(appvoice.Config{
		StatePath:  filepath.Join(homeDir, "voice.json"),
		Sidecar:    stubVoiceSidecar{},
		Downloader: stubVoiceDownloader{},
	})
	defer func() { _ = voiceSvc.Close() }()

	svc, err := appdaemon.New(appdaemon.Config{
		Locker: realLocker{paths: paths},
		Voice:  voiceSvc,
	})
	if err != nil {
		t.Fatalf("daemon.New: %v", err)
	}
	srv := httpapi.NewServer(svc, httpapi.Options{})
	h := srv.Handler()
	tok := svc.RuntimeInfo().AuthToken

	// 1. Disabled by default -> status shows enabled=false, transcribe returns 409 voice_disabled.
	reqStatus := httptest.NewRequest(http.MethodGet, "/api/v1/voice/status", nil)
	reqStatus.Header.Set("Authorization", "Bearer "+tok)
	recStatus := httptest.NewRecorder()
	h.ServeHTTP(recStatus, reqStatus)
	if recStatus.Code != http.StatusOK {
		t.Fatalf("GET /voice/status = %d, want 200", recStatus.Code)
	}
	var st domainvoice.Status
	if err := json.Unmarshal(recStatus.Body.Bytes(), &st); err != nil {
		t.Fatalf("unmarshal status: %v", err)
	}
	if st.Config.Enabled || !st.Experimental {
		t.Fatalf("expected experimental=true enabled=false, got %+v", st)
	}

	reqDisabled := httptest.NewRequest(http.MethodPost, "/api/v1/voice/transcribe", bytes.NewReader([]byte("RIFF")))
	reqDisabled.Header.Set("Authorization", "Bearer "+tok)
	recDisabled := httptest.NewRecorder()
	h.ServeHTTP(recDisabled, reqDisabled)
	if recDisabled.Code != http.StatusConflict {
		t.Fatalf("POST /voice/transcribe when disabled = %d, want 409", recDisabled.Code)
	}

	// 2. Enable Experimental Voice Mode -> transcribe works cleanly.
	reqEnable := httptest.NewRequest(http.MethodPut, "/api/v1/voice/config", bytes.NewBufferString(`{"enabled":true,"language":"bg"}`))
	reqEnable.Header.Set("Authorization", "Bearer "+tok)
	recEnable := httptest.NewRecorder()
	h.ServeHTTP(recEnable, reqEnable)
	if recEnable.Code != http.StatusOK {
		t.Fatalf("PUT /voice/config = %d (%s), want 200", recEnable.Code, recEnable.Body.String())
	}

	reqSTT := httptest.NewRequest(http.MethodPost, "/api/v1/voice/transcribe", bytes.NewReader([]byte("RIFF\x24\x00\x00\x00WAVEfmt ")))
	reqSTT.Header.Set("Authorization", "Bearer "+tok)
	recSTT := httptest.NewRecorder()
	h.ServeHTTP(recSTT, reqSTT)
	if recSTT.Code != http.StatusOK {
		t.Fatalf("POST /voice/transcribe = %d (%s), want 200", recSTT.Code, recSTT.Body.String())
	}

	// 3. Move storage & delete model endpoints work on valid paths/models.
	targetDir := filepath.Join(t.TempDir(), "voice-models")
	moveBody, _ := json.Marshal(map[string]string{"models_dir": targetDir})
	reqMove := httptest.NewRequest(http.MethodPost, "/api/v1/voice/storage/move", bytes.NewReader(moveBody))
	reqMove.Header.Set("Authorization", "Bearer "+tok)
	recMove := httptest.NewRecorder()
	h.ServeHTTP(recMove, reqMove)
	if recMove.Code != http.StatusOK {
		t.Fatalf("POST /voice/storage/move = %d (%s), want 200", recMove.Code, recMove.Body.String())
	}

	reqDel := httptest.NewRequest(http.MethodDelete, "/api/v1/voice/models/whisper-large-v3", nil)
	reqDel.Header.Set("Authorization", "Bearer "+tok)
	recDel := httptest.NewRecorder()
	h.ServeHTTP(recDel, reqDel)
	if recDel.Code != http.StatusOK {
		t.Fatalf("DELETE /voice/models/whisper-large-v3 = %d (%s), want 200", recDel.Code, recDel.Body.String())
	}
}
