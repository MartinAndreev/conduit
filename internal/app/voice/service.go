// Package voice implements Conduit's optional Experimental Voice Mode service
// (CON-29): config persistence, lazy sidecar lifecycle, serialized TTS queue
// with global mute/stop & per-bot permissions, hybrid local-malgo vs remote-PWA
// audio routing, and on-demand sherpa-onnx model downloads.
package voice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/MartinAndreev/conduit/internal/id"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	domain "github.com/MartinAndreev/conduit/internal/voice"
	"github.com/MartinAndreev/conduit/internal/voiceinfra"
)

// SidecarPort abstracts the optional cross-platform speech sidecar process.
type SidecarPort interface {
	SetDataDir(dir string)
	Probe(ctx context.Context, overridePath string) domain.SidecarHealth
	EnsureStarted(ctx context.Context, overridePath string) error
	Stop() error
	Transcribe(ctx context.Context, overridePath string, wavBytes []byte, modelID domain.STTModelID, language string) (domain.TranscribeResult, error)
	Synthesize(ctx context.Context, overridePath, text string, modelID domain.TTSModelID, voiceName string, rate float64) ([]byte, int64, error)
	StartLocalRecord(ctx context.Context, overridePath string) error
	StopLocalRecord(ctx context.Context, overridePath string) ([]byte, error)
	PlayLocalWAV(ctx context.Context, overridePath string, wavBytes []byte) error
	StopLocalPlayback(ctx context.Context) error
}

// DownloaderPort abstracts on-demand sherpa-onnx runtime & model downloads.
type DownloaderPort interface {
	SetDataDir(dir string)
	AnnotateCatalog(specs []domain.ModelSpec) []domain.ModelSpec
	IsInstalled(spec domain.ModelSpec) bool
	Download(ctx context.Context, spec domain.ModelSpec, onProgress voiceinfra.ProgressFunc) error
	Delete(spec domain.ModelSpec) error
	Migrate(ctx context.Context, fromDir, toDir string) error
}

// Config injects persistence, adapters, live event bus, and remote session probe.
type Config struct {
	StatePath            string
	DataDir              string
	Sidecar              SidecarPort
	Downloader           DownloaderPort
	HasActiveRemote      func() bool
	PublishLive          func(kind string, payload any)
	Now                  func() time.Time
	RemoteAckWaitMax     time.Duration
}

// UpdateConfigRequest updates one or more Experimental Voice Mode settings.
type UpdateConfigRequest struct {
	Enabled           *bool               `json:"enabled,omitempty"`
	Muted             *bool               `json:"muted,omitempty"`
	Language          *string             `json:"language,omitempty"`
	STTModel          *domain.STTModelID  `json:"stt_model,omitempty"`
	TTSModelBG        *domain.TTSModelID  `json:"tts_model_bg,omitempty"`
	TTSModelEN        *domain.TTSModelID  `json:"tts_model_en,omitempty"`
	AudioTarget       *domain.AudioTarget `json:"audio_target,omitempty"`
	SpeechRate        *float64            `json:"speech_rate,omitempty"`
	ModelsDir         *string             `json:"models_dir,omitempty"`
	SidecarBinaryPath *string             `json:"sidecar_binary_path,omitempty"`
	AllowAllBots      *bool               `json:"allow_all_bots,omitempty"`
	AllowedBots       map[string]bool     `json:"allowed_bots,omitempty"`
	BotVoices         map[string]string   `json:"bot_voices,omitempty"`
}

// SpeakRequest enqueues one spoken utterance (from conduit_speak MCP or Test button).
type SpeakRequest struct {
	BotID            string
	Text             string
	Language         string
	Voice            string
	RemoteClientHint bool
	LocalClientHint  bool
}

// SpeakResult summarizes the queued or skipped speech result.
type SpeakResult struct {
	UtteranceID string             `json:"utterance_id,omitempty"`
	Status      string             `json:"status"`
	Skipped     bool               `json:"skipped,omitempty"`
	Reason      string             `json:"reason,omitempty"`
	Language    string             `json:"language,omitempty"`
	ModelID     domain.TTSModelID  `json:"model_id,omitempty"`
	Target      domain.AudioTarget `json:"target,omitempty"`
	QueueDepth  int                `json:"queue_depth"`
}

type cachedAudio struct {
	id         string
	wav        []byte
	durationMS int64
	createdAt  time.Time
}

const maxCachedUtterances = 16

// Service orchestrates Conduit's Experimental Voice Mode.
type Service struct {
	statePath        string
	defaultDataDir   string
	sidecar          SidecarPort
	downloader       DownloaderPort
	hasActiveRemote  func() bool
	publishLive      func(kind string, payload any)
	now              func() time.Time
	remoteAckWaitMax time.Duration

	mu              sync.Mutex
	cfg             domain.Config
	recording       bool
	activeItem      *domain.Utterance
	activeCancel    context.CancelFunc
	queue           []domain.Utterance
	audioRing       []cachedAudio
	audioByID       map[string]cachedAudio
	remoteAckChs    map[string]chan struct{}
	downloads       map[string]domain.DownloadJob
	lastErr         string
	updatedAt       time.Time
	closed          bool

	wakeCh chan struct{}
	stopCh chan struct{}
	wg     sync.WaitGroup
}

// NewService constructs the voice service, restores persisted config (default
// disabled), and starts the idle queue worker without starting the sidecar.
func NewService(cfg Config) *Service {
	dataDir := strings.TrimSpace(cfg.DataDir)
	if dataDir == "" {
		home, _ := os.UserHomeDir()
		dataDir = filepath.Join(home, ".conduit", "voice")
	}
	sidecar := cfg.Sidecar
	if sidecar == nil {
		sidecar = voiceinfra.NewSidecarManager(dataDir)
	}
	downloader := cfg.Downloader
	if downloader == nil {
		downloader = voiceinfra.NewDownloader(dataDir)
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	ackMax := cfg.RemoteAckWaitMax
	if ackMax <= 0 {
		ackMax = 15 * time.Second
	}

	s := &Service{
		statePath:        strings.TrimSpace(cfg.StatePath),
		defaultDataDir:   dataDir,
		sidecar:          sidecar,
		downloader:       downloader,
		hasActiveRemote:  cfg.HasActiveRemote,
		publishLive:      cfg.PublishLive,
		now:              nowFn,
		remoteAckWaitMax: ackMax,
		cfg:              domain.DefaultConfig(),
		audioByID:        make(map[string]cachedAudio),
		remoteAckChs:     make(map[string]chan struct{}),
		downloads:        make(map[string]domain.DownloadJob),
		updatedAt:        nowFn(),
		wakeCh:           make(chan struct{}, 1),
		stopCh:           make(chan struct{}),
	}
	s.loadPersisted()
	storage := voiceinfra.CheckStorage(s.defaultDataDir, s.cfg.ModelsDir)
	s.downloader.SetDataDir(storage.ActiveDir)
	s.sidecar.SetDataDir(storage.ActiveDir)

	s.wg.Add(1)
	go s.runQueueWorker()
	return s
}

// Status returns the full read model for Settings, Composer, and Mobile PWA.
func (s *Service) Status(ctx context.Context) domain.Status {
	var (
		cfg        domain.Config
		recording  bool
		activeCopy *domain.Utterance
		queueCopy  []domain.Utterance
		downloads  []domain.DownloadJob
		lastErr    string
		updatedAt  time.Time
	)
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		cfg = domain.NormalizeConfig(s.cfg)
		recording = s.recording
		if s.activeItem != nil {
			cp := *s.activeItem
			activeCopy = &cp
		}
		queueCopy = append([]domain.Utterance(nil), s.queue...)
		downloads = make([]domain.DownloadJob, 0, len(s.downloads))
		for _, job := range s.downloads {
			downloads = append(downloads, job)
		}
		lastErr = s.lastErr
		updatedAt = s.updatedAt
		return nil
	})

	storage := voiceinfra.CheckStorage(s.defaultDataDir, cfg.ModelsDir)
	sidecarHealth := s.sidecar.Probe(ctx, cfg.SidecarBinaryPath)
	models := s.downloader.AnnotateCatalog(domain.Catalog())

	return domain.Status{
		Experimental: true,
		Config:       cfg,
		Storage:      storage,
		Sidecar:      sidecarHealth,
		Recording:    recording,
		Speaking:     activeCopy != nil,
		ActiveItem:   activeCopy,
		QueueDepth:   len(queueCopy),
		Queue:        queueCopy,
		LastError:    lastErr,
		Models:       models,
		Downloads:    downloads,
		UpdatedAt:    updatedAt,
	}
}

// UpdateConfig validates, persists, and reconciles Experimental Voice settings.
// Disabling voice mode immediately stops active speech and terminates the sidecar.
func (s *Service) UpdateConfig(ctx context.Context, req UpdateConfigRequest) (domain.Status, error) {
	var (
		next             domain.Config
		wasEnabled       bool
		becameMuted      bool
		becameStopped    bool
		modelsDirChanged bool
		nextStorage      domain.StorageInfo
	)
	if err := lockscope.WithMutexLock(&s.mu, func() error {
		next = domain.NormalizeConfig(s.cfg)
		wasEnabled = next.Enabled
		prevModelsDir := next.ModelsDir
		if req.Enabled != nil {
			next.Enabled = *req.Enabled
		}
		if req.Muted != nil {
			if *req.Muted && !next.Muted {
				becameMuted = true
			}
			next.Muted = *req.Muted
		}
		if req.Language != nil {
			next.Language = *req.Language
		}
		if req.STTModel != nil {
			next.STTModel = *req.STTModel
		}
		if req.TTSModelBG != nil {
			next.TTSModelBG = *req.TTSModelBG
		}
		if req.TTSModelEN != nil {
			next.TTSModelEN = *req.TTSModelEN
		}
		if req.AudioTarget != nil {
			next.AudioTarget = *req.AudioTarget
		}
		if req.SpeechRate != nil {
			next.SpeechRate = *req.SpeechRate
		}
		if req.ModelsDir != nil {
			next.ModelsDir = strings.TrimSpace(*req.ModelsDir)
		}
		if req.SidecarBinaryPath != nil {
			next.SidecarBinaryPath = strings.TrimSpace(*req.SidecarBinaryPath)
		}
		if req.AllowAllBots != nil {
			next.AllowAllBots = *req.AllowAllBots
		}
		if req.AllowedBots != nil {
			next.AllowedBots = req.AllowedBots
		}
		if req.BotVoices != nil {
			next.BotVoices = req.BotVoices
		}
		next = domain.NormalizeConfig(next)
		if err := domain.ValidateConfig(next); err != nil {
			return err
		}
		if next.ModelsDir != prevModelsDir {
			nextStorage = voiceinfra.CheckStorage(s.defaultDataDir, next.ModelsDir)
			if !nextStorage.Available {
				return fmt.Errorf("%w: %s", domain.ErrStorageUnavailable, nextStorage.Warning)
			}
			modelsDirChanged = true
		}
		s.cfg = next
		s.updatedAt = s.now()
		if wasEnabled && !next.Enabled {
			becameStopped = true
		}
		return nil
	}); err != nil {
		return domain.Status{}, err
	}

	s.savePersisted(next)

	if becameMuted || becameStopped || modelsDirChanged {
		s.StopAll(ctx)
	}
	if modelsDirChanged {
		s.downloader.SetDataDir(nextStorage.ActiveDir)
		s.sidecar.SetDataDir(nextStorage.ActiveDir)
	}
	if becameStopped {
		_ = s.sidecar.Stop()
	} else if (!wasEnabled && next.Enabled) || (modelsDirChanged && next.Enabled) {
		// Warm-start sidecar lazily once the user explicitly enables Experimental Voice Mode
		// or switches the models directory so Settings and Composer see updated capabilities.
		_ = s.sidecar.EnsureStarted(ctx, next.SidecarBinaryPath)
	}

	st := s.Status(ctx)
	s.publish("voice.status_updated", st)
	return st, nil
}

// MoveStorage migrates installed runtime & speech models to targetDir (safe across
// external volumes), updates models_dir in config, and restarts the sidecar if enabled.
func (s *Service) MoveStorage(ctx context.Context, targetDir string) (domain.Status, error) {
	newModelsDir := strings.TrimSpace(targetDir)

	var (
		cfg        domain.Config
		hasActive  bool
	)
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		cfg = domain.NormalizeConfig(s.cfg)
		for _, job := range s.downloads {
			if job.Status == "downloading" || job.Status == "extracting" {
				hasActive = true
				break
			}
		}
		return nil
	})
	if hasActive {
		return domain.Status{}, fmt.Errorf("%w: wait for active model downloads to finish before moving storage", domain.ErrInvalidConfig)
	}

	oldStorage := voiceinfra.CheckStorage(s.defaultDataDir, cfg.ModelsDir)
	newStorage := voiceinfra.CheckStorage(s.defaultDataDir, newModelsDir)
	if !newStorage.Available {
		return domain.Status{}, fmt.Errorf("%w: %s", domain.ErrStorageUnavailable, newStorage.Warning)
	}

	if oldStorage.ActiveDir != newStorage.ActiveDir {
		s.StopAll(ctx)
		_ = s.sidecar.Stop()
		if oldStorage.Available {
			if err := s.downloader.Migrate(ctx, oldStorage.ActiveDir, newStorage.ActiveDir); err != nil {
				return domain.Status{}, err
			}
		}
	}

	var next domain.Config
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		next = domain.NormalizeConfig(s.cfg)
		next.ModelsDir = newModelsDir
		next = domain.NormalizeConfig(next)
		s.cfg = next
		s.updatedAt = s.now()
		return nil
	})
	s.savePersisted(next)

	s.downloader.SetDataDir(newStorage.ActiveDir)
	s.sidecar.SetDataDir(newStorage.ActiveDir)
	if next.Enabled {
		_ = s.sidecar.EnsureStarted(ctx, next.SidecarBinaryPath)
	}

	st := s.Status(ctx)
	s.publish("voice.status_updated", st)
	return st, nil
}

// DeleteModel removes one installed speech model or runtime from active storage.
func (s *Service) DeleteModel(ctx context.Context, modelID string) (domain.Status, error) {
	spec, ok := domain.LookupModel(strings.TrimSpace(modelID))
	if !ok {
		return domain.Status{}, fmt.Errorf("%w: %s", domain.ErrUnknownModel, modelID)
	}

	var (
		cfg       domain.Config
		dlRunning bool
	)
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		cfg = domain.NormalizeConfig(s.cfg)
		if existing, exists := s.downloads[spec.ID]; exists && (existing.Status == "downloading" || existing.Status == "extracting") {
			dlRunning = true
		}
		return nil
	})
	if dlRunning {
		return domain.Status{}, fmt.Errorf("%w: cannot delete %s while download is in progress", domain.ErrInvalidConfig, spec.ID)
	}

	storage := voiceinfra.CheckStorage(s.defaultDataDir, cfg.ModelsDir)
	if !storage.Available {
		return domain.Status{}, fmt.Errorf("%w: %s", domain.ErrStorageUnavailable, storage.Warning)
	}

	s.StopAll(ctx)
	if err := s.downloader.Delete(spec); err != nil {
		return domain.Status{}, err
	}
	if spec.Kind == domain.ModelKindRuntime {
		_ = s.sidecar.Stop()
	}

	_ = lockscope.WithMutexLock(&s.mu, func() error {
		delete(s.downloads, spec.ID)
		s.updatedAt = s.now()
		return nil
	})

	st := s.Status(ctx)
	s.publish("voice.status_updated", st)
	return st, nil
}

// SetMuted toggles global voice mute and stops active playback when muting.
func (s *Service) SetMuted(ctx context.Context, muted bool) (domain.Status, error) {
	return s.UpdateConfig(ctx, UpdateConfigRequest{Muted: &muted})
}

// Speak evaluates permissions/mute and enqueues an utterance onto the FIFO queue.
func (s *Service) Speak(ctx context.Context, req SpeakRequest) (SpeakResult, error) {
	var (
		cfg        domain.Config
		queueDepth int
		item       domain.Utterance
	)
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		cfg = domain.NormalizeConfig(s.cfg)
		return nil
	})

	dec := domain.DecideSpeak(cfg, req.BotID, req.Text, req.Language, req.Voice)
	if dec.Kind == domain.SpeakDenied {
		return SpeakResult{}, dec.Err
	}
	if dec.Kind == domain.SpeakSkippedMuted {
		return SpeakResult{
			Status:   "muted",
			Skipped:  true,
			Reason:   dec.Reason,
			Language: dec.Language,
			ModelID:  dec.ModelID,
		}, nil
	}

	target := s.resolveAudioTarget(cfg.AudioTarget, req.RemoteClientHint, req.LocalClientHint)
	uttID, err := id.New("utt")
	if err != nil {
		uttID = fmt.Sprintf("utt_%d", s.now().UnixNano())
	}
	item = domain.Utterance{
		ID:        uttID,
		BotID:     strings.TrimSpace(req.BotID),
		Text:      dec.Text,
		Language:  dec.Language,
		ModelID:   dec.ModelID,
		Voice:     dec.Voice,
		Target:    target,
		Status:    domain.UtteranceQueued,
		AudioURL:  "/api/v1/voice/utterances/" + uttID + "/audio",
		CreatedAt: s.now(),
	}

	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.queue = append(s.queue, item)
		queueDepth = len(s.queue)
		s.updatedAt = s.now()
		return nil
	})

	s.signalWorker()
	s.publish("voice.queue_updated", map[string]any{
		"utterance_id": item.ID,
		"bot_id":       item.BotID,
		"queue_depth":  queueDepth,
		"target":       item.Target,
	})

	return SpeakResult{
		UtteranceID: item.ID,
		Status:      string(domain.UtteranceQueued),
		Language:    item.Language,
		ModelID:     item.ModelID,
		Target:      item.Target,
		QueueDepth:  queueDepth,
	}, nil
}

// StopAll cancels active synthesis/playback, clears queued utterances, and
// broadcasts voice.stopped so remote PWA <audio> stops immediately too.
func (s *Service) StopAll(ctx context.Context) int {
	var (
		cleared int
		cancel  context.CancelFunc
	)
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		cleared = len(s.queue)
		s.queue = nil
		if s.activeCancel != nil {
			cancel = s.activeCancel
			cleared++
		}
		for _, ch := range s.remoteAckChs {
			select {
			case ch <- struct{}{}:
			default:
			}
		}
		s.remoteAckChs = make(map[string]chan struct{})
		s.updatedAt = s.now()
		return nil
	})
	if cancel != nil {
		cancel()
	}
	_ = s.sidecar.StopLocalPlayback(ctx)
	s.publish("voice.stopped", map[string]any{"cleared": cleared})
	return cleared
}

// AckRemoteUtterance lets a remote PWA signal playback completion so the next
// queued utterance starts promptly without waiting for the fallback timeout.
func (s *Service) AckRemoteUtterance(utteranceID string) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if ch, ok := s.remoteAckChs[utteranceID]; ok {
			select {
			case ch <- struct{}{}:
			default:
			}
			delete(s.remoteAckChs, utteranceID)
		}
		return nil
	})
}

// UtteranceAudio returns the cached WAV bytes for one synthesized utterance.
func (s *Service) UtteranceAudio(utteranceID string) ([]byte, int64, error) {
	var (
		entry cachedAudio
		ok    bool
	)
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		entry, ok = s.audioByID[strings.TrimSpace(utteranceID)]
		return nil
	})
	if !ok || len(entry.wav) == 0 {
		return nil, 0, domain.ErrUtteranceNotFound
	}
	return entry.wav, entry.durationMS, nil
}

// Transcribe converts an uploaded WAV payload (e.g. from Tailscale Mobile PWA)
// into text using the configured sherpa-onnx STT model.
func (s *Service) Transcribe(ctx context.Context, wavBytes []byte, language string) (domain.TranscribeResult, error) {
	cfg, err := s.requireEnabledConfig()
	if err != nil {
		return domain.TranscribeResult{}, err
	}
	if len(wavBytes) == 0 || len(wavBytes) > domain.MaxAudioUploadBytes {
		return domain.TranscribeResult{}, domain.ErrInvalidAudio
	}
	lang := strings.TrimSpace(language)
	if lang == "" {
		lang = cfg.Language
	}
	return s.sidecar.Transcribe(ctx, cfg.SidecarBinaryPath, wavBytes, cfg.STTModel, lang)
}

// Synthesize renders one text phrase into WAV bytes directly (for Settings test
// or remote preview) without bypassing the Experimental enabled guard.
func (s *Service) Synthesize(ctx context.Context, text, language, voiceName string) ([]byte, int64, error) {
	cfg, err := s.requireEnabledConfig()
	if err != nil {
		return nil, 0, err
	}
	dec := domain.DecideSpeak(cfg, "system", text, language, voiceName)
	if dec.Kind == domain.SpeakDenied {
		return nil, 0, dec.Err
	}
	return s.sidecar.Synthesize(ctx, cfg.SidecarBinaryPath, dec.Text, dec.ModelID, dec.Voice, cfg.SpeechRate)
}

// StartLocalDictation begins local microphone capture via the sidecar's malgo backend.
func (s *Service) StartLocalDictation(ctx context.Context) error {
	cfg, err := s.requireEnabledConfig()
	if err != nil {
		return err
	}
	if err := lockscope.WithMutexLock(&s.mu, func() error {
		if s.recording {
			return domain.ErrRecordingInProgress
		}
		return nil
	}); err != nil {
		return err
	}
	if err := s.sidecar.StartLocalRecord(ctx, cfg.SidecarBinaryPath); err != nil {
		return err
	}
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.recording = true
		s.updatedAt = s.now()
		return nil
	})
	s.publish("voice.recording_changed", map[string]any{"recording": true})
	return nil
}

// StopLocalDictation stops local malgo capture and transcribes the captured audio.
func (s *Service) StopLocalDictation(ctx context.Context, language string) (domain.TranscribeResult, error) {
	cfg, err := s.requireEnabledConfig()
	if err != nil {
		return domain.TranscribeResult{}, err
	}
	var wasRecording bool
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		wasRecording = s.recording
		s.recording = false
		s.updatedAt = s.now()
		return nil
	})
	if !wasRecording {
		return domain.TranscribeResult{}, domain.ErrNotRecording
	}
	s.publish("voice.recording_changed", map[string]any{"recording": false})

	wavBytes, err := s.sidecar.StopLocalRecord(ctx, cfg.SidecarBinaryPath)
	if err != nil {
		return domain.TranscribeResult{}, err
	}
	lang := strings.TrimSpace(language)
	if lang == "" {
		lang = cfg.Language
	}
	return s.sidecar.Transcribe(ctx, cfg.SidecarBinaryPath, wavBytes, cfg.STTModel, lang)
}

// StartModelDownload starts an asynchronous download of one catalog runtime or model.
func (s *Service) StartModelDownload(modelID string) (domain.DownloadJob, error) {
	spec, ok := domain.LookupModel(strings.TrimSpace(modelID))
	if !ok {
		return domain.DownloadJob{}, fmt.Errorf("%w: %s", domain.ErrUnknownModel, modelID)
	}
	var cfg domain.Config
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		cfg = domain.NormalizeConfig(s.cfg)
		return nil
	})
	storage := voiceinfra.CheckStorage(s.defaultDataDir, cfg.ModelsDir)
	if !storage.Available {
		return domain.DownloadJob{}, fmt.Errorf("%w: %s", domain.ErrStorageUnavailable, storage.Warning)
	}
	var job domain.DownloadJob
	var alreadyRunning bool
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if existing, exists := s.downloads[spec.ID]; exists && (existing.Status == "downloading" || existing.Status == "extracting") {
			job = existing
			alreadyRunning = true
			return nil
		}
		job = domain.DownloadJob{
			ModelID:   spec.ID,
			Status:    "downloading",
			UpdatedAt: s.now(),
		}
		s.downloads[spec.ID] = job
		return nil
	})
	if alreadyRunning {
		return job, nil
	}
	s.publish("voice.download_progress", job)

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		dlCtx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
		defer cancel()
		err := s.downloader.Download(dlCtx, spec, func(status string, downloaded, total int64, pct int) {
			next := domain.DownloadJob{
				ModelID:         spec.ID,
				Status:          status,
				BytesDownloaded: downloaded,
				TotalBytes:      total,
				Percent:         pct,
				UpdatedAt:       s.now(),
			}
			_ = lockscope.WithMutexLock(&s.mu, func() error {
				s.downloads[spec.ID] = next
				return nil
			})
			s.publish("voice.download_progress", next)
		})
		if err != nil {
			failed := domain.DownloadJob{
				ModelID:   spec.ID,
				Status:    "failed",
				Error:     err.Error(),
				UpdatedAt: s.now(),
			}
			_ = lockscope.WithMutexLock(&s.mu, func() error {
				s.downloads[spec.ID] = failed
				return nil
			})
			s.publish("voice.download_progress", failed)
		}
	}()
	return job, nil
}

// Close stops active playback, terminates the sidecar, and exits background workers.
func (s *Service) Close() error {
	var alreadyClosed bool
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if s.closed {
			alreadyClosed = true
			return nil
		}
		s.closed = true
		return nil
	})
	if alreadyClosed {
		return nil
	}
	s.StopAll(context.Background())
	close(s.stopCh)
	s.wg.Wait()
	return s.sidecar.Stop()
}

func (s *Service) runQueueWorker() {
	defer s.wg.Done()
	for {
		item, cfg, ok := s.popNextUtterance()
		if !ok {
			select {
			case <-s.stopCh:
				return
			case <-s.wakeCh:
				continue
			}
		}
		s.processUtterance(item, cfg)
	}
}

func (s *Service) popNextUtterance() (domain.Utterance, domain.Config, bool) {
	var (
		item domain.Utterance
		cfg  domain.Config
		ok   bool
	)
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if len(s.queue) == 0 {
			return nil
		}
		item = s.queue[0]
		s.queue = s.queue[1:]
		cfg = domain.NormalizeConfig(s.cfg)
		ok = true
		return nil
	})
	return item, cfg, ok
}

func (s *Service) processUtterance(item domain.Utterance, cfg domain.Config) {
	if !cfg.Enabled || cfg.Muted {
		return
	}
	uttCtx, cancel := context.WithCancel(context.Background())
	defer cancel()

	item.Status = domain.UtteranceSynthesizing
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		cp := item
		s.activeItem = &cp
		s.activeCancel = cancel
		s.updatedAt = s.now()
		return nil
	})
	s.publish("voice.speaking_started", item)

	defer func() {
		_ = lockscope.WithMutexLock(&s.mu, func() error {
			s.activeItem = nil
			s.activeCancel = nil
			delete(s.remoteAckChs, item.ID)
			if item.Status == domain.UtteranceFailed && item.Error != "" {
				s.lastErr = item.Error
			} else if item.Status == domain.UtteranceCompleted {
				s.lastErr = ""
			}
			s.updatedAt = s.now()
			return nil
		})
		s.publish("voice.speaking_finished", item)
	}()

	wavBytes, durMS, err := s.sidecar.Synthesize(uttCtx, cfg.SidecarBinaryPath, item.Text, item.ModelID, item.Voice, cfg.SpeechRate)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			item.Status = domain.UtteranceCancelled
		} else {
			item.Status = domain.UtteranceFailed
			item.Error = err.Error()
		}
		return
	}

	item.DurationMS = durMS
	item.Status = domain.UtterancePlaying
	s.storeCachedAudio(item.ID, wavBytes, durMS)

	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if s.activeItem != nil && s.activeItem.ID == item.ID {
			cp := item
			s.activeItem = &cp
		}
		return nil
	})

	if item.Target == domain.AudioTargetRemote {
		ackCh := make(chan struct{}, 1)
		_ = lockscope.WithMutexLock(&s.mu, func() error {
			s.remoteAckChs[item.ID] = ackCh
			return nil
		})
		s.publish("voice.utterance_ready", item)

		waitDur := time.Duration(durMS)*time.Millisecond + 800*time.Millisecond
		if waitDur < 1200*time.Millisecond {
			waitDur = 1200 * time.Millisecond
		}
		if waitDur > s.remoteAckWaitMax {
			waitDur = s.remoteAckWaitMax
		}
		timer := time.NewTimer(waitDur)
		defer timer.Stop()
		select {
		case <-ackCh:
			item.Status = domain.UtteranceCompleted
		case <-timer.C:
			item.Status = domain.UtteranceCompleted
		case <-uttCtx.Done():
			item.Status = domain.UtteranceCancelled
		case <-s.stopCh:
			item.Status = domain.UtteranceCancelled
		}
		return
	}

	if err := s.sidecar.PlayLocalWAV(uttCtx, cfg.SidecarBinaryPath, wavBytes); err != nil {
		if errors.Is(err, context.Canceled) {
			item.Status = domain.UtteranceCancelled
		} else {
			item.Status = domain.UtteranceFailed
			item.Error = err.Error()
		}
		return
	}
	item.Status = domain.UtteranceCompleted
}

func (s *Service) storeCachedAudio(utteranceID string, wav []byte, durMS int64) {
	entry := cachedAudio{
		id:         utteranceID,
		wav:        wav,
		durationMS: durMS,
		createdAt:  s.now(),
	}
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.audioRing = append(s.audioRing, entry)
		s.audioByID[utteranceID] = entry
		for len(s.audioRing) > maxCachedUtterances {
			evicted := s.audioRing[0]
			s.audioRing = s.audioRing[1:]
			delete(s.audioByID, evicted.id)
		}
		return nil
	})
}

func (s *Service) resolveAudioTarget(configured domain.AudioTarget, remoteHint, localHint bool) domain.AudioTarget {
	switch configured {
	case domain.AudioTargetLocal:
		return domain.AudioTargetLocal
	case domain.AudioTargetRemote:
		return domain.AudioTargetRemote
	default:
		if remoteHint {
			return domain.AudioTargetRemote
		}
		if localHint {
			return domain.AudioTargetLocal
		}
		if s.hasActiveRemote != nil && s.hasActiveRemote() {
			return domain.AudioTargetRemote
		}
		return domain.AudioTargetLocal
	}
}

func (s *Service) requireEnabledConfig() (domain.Config, error) {
	var cfg domain.Config
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		cfg = domain.NormalizeConfig(s.cfg)
		return nil
	})
	if !cfg.Enabled {
		return domain.Config{}, domain.ErrVoiceDisabled
	}
	return cfg, nil
}

func (s *Service) signalWorker() {
	select {
	case s.wakeCh <- struct{}{}:
	default:
	}
}

func (s *Service) publish(kind string, payload any) {
	if s.publishLive != nil {
		s.publishLive(kind, payload)
	}
}

func (s *Service) loadPersisted() {
	if s.statePath == "" {
		return
	}
	raw, err := os.ReadFile(s.statePath)
	if err != nil {
		return
	}
	var loaded domain.Config
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return
	}
	loaded = domain.NormalizeConfig(loaded)
	if err := domain.ValidateConfig(loaded); err != nil {
		return
	}
	s.cfg = loaded
}

func (s *Service) savePersisted(cfg domain.Config) {
	if s.statePath == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(s.statePath), 0o700)
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.statePath), ".voice-config-*.tmp")
	if err != nil {
		return
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return
	}
	_ = os.Chmod(tmpPath, 0o600)
	_ = os.Rename(tmpPath, s.statePath)
}
