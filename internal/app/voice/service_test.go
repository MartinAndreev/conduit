package voice

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	domain "github.com/MartinAndreev/conduit/internal/voice"
	"github.com/MartinAndreev/conduit/internal/voiceinfra"
)

type fakeSidecar struct {
	mu               sync.Mutex
	dataDir          string
	started          int
	stopped          int
	playDelay        time.Duration
	activeConcurrent atomic.Int32
	maxConcurrent    atomic.Int32
	playedTexts      []string
	lastSynthText    string
}

func (f *fakeSidecar) SetDataDir(dir string) {
	f.mu.Lock()
	f.dataDir = dir
	f.mu.Unlock()
}

func (f *fakeSidecar) Probe(_ context.Context, _ string) domain.SidecarHealth {
	f.mu.Lock()
	defer f.mu.Unlock()
	return domain.SidecarHealth{BinaryFound: true, Running: f.started > f.stopped, MalgoSupported: true, SherpaAvailable: true}
}

func (f *fakeSidecar) EnsureStarted(_ context.Context, _ string) error {
	f.mu.Lock()
	f.started++
	f.mu.Unlock()
	return nil
}

func (f *fakeSidecar) Stop() error {
	f.mu.Lock()
	f.stopped++
	f.mu.Unlock()
	return nil
}

func (f *fakeSidecar) Transcribe(_ context.Context, _ string, _ []byte, modelID domain.STTModelID, lang string) (domain.TranscribeResult, error) {
	return domain.TranscribeResult{Text: "Здравей от теста", Language: lang, ModelID: modelID, DurationMS: 42}, nil
}

func (f *fakeSidecar) Synthesize(_ context.Context, _, text string, _ domain.TTSModelID, _ string, _ float64) ([]byte, int64, error) {
	f.mu.Lock()
	f.lastSynthText = text
	f.mu.Unlock()
	return append([]byte("RIFF\x24\x00\x00\x00WAVEfmt "), []byte(text)...), 120, nil
}

func (f *fakeSidecar) StartLocalRecord(_ context.Context, _ string) error { return nil }
func (f *fakeSidecar) StopLocalRecord(_ context.Context, _ string) ([]byte, error) {
	return []byte("RIFF\x24\x00\x00\x00WAVEfmt "), nil
}

func (f *fakeSidecar) PlayLocalWAV(ctx context.Context, _ string, wavBytes []byte) error {
	cur := f.activeConcurrent.Add(1)
	for {
		prev := f.maxConcurrent.Load()
		if cur <= prev || f.maxConcurrent.CompareAndSwap(prev, cur) {
			break
		}
	}
	defer f.activeConcurrent.Add(-1)

	if f.playDelay > 0 {
		select {
		case <-time.After(f.playDelay):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	f.mu.Lock()
	f.playedTexts = append(f.playedTexts, string(wavBytes))
	f.mu.Unlock()
	return nil
}

func (f *fakeSidecar) StopLocalPlayback(_ context.Context) error { return nil }

type fakeDownloader struct {
	mu          sync.Mutex
	dataDir     string
	deletedIDs  []string
	migratedSrc string
	migratedDst string
}

func (f *fakeDownloader) SetDataDir(dir string) {
	f.mu.Lock()
	f.dataDir = dir
	f.mu.Unlock()
}
func (f *fakeDownloader) AnnotateCatalog(specs []domain.ModelSpec) []domain.ModelSpec { return specs }
func (f *fakeDownloader) IsInstalled(_ domain.ModelSpec) bool                         { return true }
func (f *fakeDownloader) Download(_ context.Context, _ domain.ModelSpec, _ voiceinfra.ProgressFunc) error {
	return nil
}
func (f *fakeDownloader) Delete(spec domain.ModelSpec) error {
	f.mu.Lock()
	f.deletedIDs = append(f.deletedIDs, spec.ID)
	f.mu.Unlock()
	return nil
}
func (f *fakeDownloader) Migrate(_ context.Context, fromDir, toDir string) error {
	f.mu.Lock()
	f.migratedSrc = fromDir
	f.migratedDst = toDir
	f.mu.Unlock()
	return nil
}

func TestDisabledByDefaultAndSerializedQueueAndRemoteRouting(t *testing.T) {
	sidecar := &fakeSidecar{playDelay: 40 * time.Millisecond}
	var eventsMu sync.Mutex
	var events []string
	var remoteActive bool

	svc := NewService(Config{
		StatePath:        filepath.Join(t.TempDir(), "voice-config.json"),
		DataDir:          t.TempDir(),
		Sidecar:          sidecar,
		Downloader:       &fakeDownloader{},
		HasActiveRemote:  func() bool { return remoteActive },
		RemoteAckWaitMax: 150 * time.Millisecond,
		PublishLive: func(kind string, _ any) {
			eventsMu.Lock()
			events = append(events, kind)
			eventsMu.Unlock()
		},
	})
	defer func() { _ = svc.Close() }()

	// 1. Disabled by default: sidecar never started, Speak/Transcribe return ErrVoiceDisabled.
	if sidecar.started != 0 {
		t.Fatalf("sidecar must not start while disabled, started=%d", sidecar.started)
	}
	if _, err := svc.Speak(context.Background(), SpeakRequest{BotID: "assistant", Text: "Hello"}); !errors.Is(err, domain.ErrVoiceDisabled) {
		t.Fatalf("expected ErrVoiceDisabled, got %v", err)
	}
	if _, err := svc.Transcribe(context.Background(), []byte("wav"), "bg"); !errors.Is(err, domain.ErrVoiceDisabled) {
		t.Fatalf("expected ErrVoiceDisabled on Transcribe, got %v", err)
	}

	// 2. Enable Experimental Voice Mode.
	enabled := true
	if _, err := svc.UpdateConfig(context.Background(), UpdateConfigRequest{Enabled: &enabled}); err != nil {
		t.Fatalf("UpdateConfig enable: %v", err)
	}

	// 3. Unauthorized bot denied.
	if _, err := svc.Speak(context.Background(), SpeakRequest{BotID: "coder", Text: "Test"}); !errors.Is(err, domain.ErrBotSpeakDenied) {
		t.Fatalf("expected ErrBotSpeakDenied for coder, got %v", err)
	}

	// 4. Enqueue two rapid utterances -> serialized strictly (maxConcurrent == 1).
	if _, err := svc.Speak(context.Background(), SpeakRequest{BotID: "assistant", Text: "First message"}); err != nil {
		t.Fatalf("Speak 1: %v", err)
	}
	if _, err := svc.Speak(context.Background(), SpeakRequest{BotID: "assistant", Text: "Second message"}); err != nil {
		t.Fatalf("Speak 2: %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		sidecar.mu.Lock()
		n := len(sidecar.playedTexts)
		sidecar.mu.Unlock()
		if n >= 2 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if sidecar.maxConcurrent.Load() != 1 {
		t.Fatalf("expected serialized playback maxConcurrent=1, got %d", sidecar.maxConcurrent.Load())
	}

	// 5. Remote routing publishes voice.utterance_ready and caches WAV audio for PWA fetch.
	remoteActive = true
	res, err := svc.Speak(context.Background(), SpeakRequest{BotID: "assistant", Text: "Здравей на телефона"})
	if err != nil {
		t.Fatalf("Speak remote: %v", err)
	}
	if res.Target != domain.AudioTargetRemote || res.Language != "bg" {
		t.Fatalf("expected remote target + bg language, got %+v", res)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if wav, _, err := svc.UtteranceAudio(res.UtteranceID); err == nil && len(wav) > 0 {
			svc.AckRemoteUtterance(res.UtteranceID)
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if _, _, err := svc.UtteranceAudio(res.UtteranceID); err != nil {
		t.Fatalf("expected cached remote WAV audio, got %v", err)
	}

	// 6. Global mute skips cleanly.
	if _, err := svc.SetMuted(context.Background(), true); err != nil {
		t.Fatalf("SetMuted: %v", err)
	}
	mutedRes, err := svc.Speak(context.Background(), SpeakRequest{BotID: "assistant", Text: "Should be skipped"})
	if err != nil || !mutedRes.Skipped {
		t.Fatalf("expected muted skip, got res=%+v err=%v", mutedRes, err)
	}
}

func TestCustomModelsDirMoveAndDeleteModel(t *testing.T) {
	defaultDir := t.TempDir()
	customDir := filepath.Join(t.TempDir(), "external-voice")
	sidecar := &fakeSidecar{}
	dl := &fakeDownloader{}

	svc := NewService(Config{
		StatePath:  filepath.Join(t.TempDir(), "voice-config.json"),
		DataDir:    defaultDir,
		Sidecar:    sidecar,
		Downloader: dl,
	})
	defer func() { _ = svc.Close() }()

	st := svc.Status(context.Background())
	if st.Storage.Custom || !st.Storage.Available || st.Storage.ActiveDir != defaultDir {
		t.Fatalf("unexpected default storage: %+v", st.Storage)
	}

	// Move storage to customDir -> migrates, updates config & adapters.
	moved, err := svc.MoveStorage(context.Background(), customDir)
	if err != nil {
		t.Fatalf("MoveStorage: %v", err)
	}
	if !moved.Storage.Custom || moved.Storage.ActiveDir != customDir || moved.Config.ModelsDir != customDir {
		t.Fatalf("unexpected moved storage: %+v config=%+v", moved.Storage, moved.Config)
	}
	if dl.migratedSrc != defaultDir || dl.migratedDst != customDir {
		t.Fatalf("expected Migrate(%s -> %s), got (%s -> %s)", defaultDir, customDir, dl.migratedSrc, dl.migratedDst)
	}
	if sidecar.dataDir != customDir || dl.dataDir != customDir {
		t.Fatalf("expected adapters updated to %s, got sidecar=%s dl=%s", customDir, sidecar.dataDir, dl.dataDir)
	}

	// Delete a model -> invokes downloader.Delete.
	if _, err := svc.DeleteModel(context.Background(), string(domain.STTModelWhisperLarge3)); err != nil {
		t.Fatalf("DeleteModel: %v", err)
	}
	if len(dl.deletedIDs) != 1 || dl.deletedIDs[0] != string(domain.STTModelWhisperLarge3) {
		t.Fatalf("expected whisper-large-v3 deleted, got %v", dl.deletedIDs)
	}

	// Reset back to default via UpdateConfig with empty models_dir.
	empty := ""
	reset, err := svc.UpdateConfig(context.Background(), UpdateConfigRequest{ModelsDir: &empty})
	if err != nil {
		t.Fatalf("UpdateConfig reset models_dir: %v", err)
	}
	if reset.Storage.Custom || reset.Storage.ActiveDir != defaultDir {
		t.Fatalf("expected reset to default dir, got %+v", reset.Storage)
	}
}
