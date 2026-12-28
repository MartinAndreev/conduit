// Package voice defines the pure domain vocabulary, model catalog, configuration
// rules, language detection, and typed errors for Conduit's optional
// Experimental Voice Mode (CON-29). It performs no I/O and imports no
// infrastructure packages.
package voice

import (
	"errors"
	"time"
)

// STTModelID identifies a supported speech-to-text model in sherpa-onnx.
type STTModelID string

const (
	STTModelParakeetV3    STTModelID = "parakeet-tdt-0.6b-v3-int8"
	STTModelWhisperSmall  STTModelID = "whisper-small"
	STTModelWhisperTurbo  STTModelID = "whisper-turbo"
	STTModelWhisperMedium STTModelID = "whisper-medium"
	STTModelWhisperLarge3 STTModelID = "whisper-large-v3"
)

// TTSModelID identifies a supported text-to-speech model in sherpa-onnx.
type TTSModelID string

const (
	TTSModelPiperBG     TTSModelID = "vits-coqui-bg-cv"
	TTSModelKokoroEN    TTSModelID = "kokoro-en-v0_19"
	TTSModelKokoroMulti TTSModelID = "kokoro-multi-lang-v1_1"
)

// AudioTarget determines where TTS audio is played and where local dictation runs.
type AudioTarget string

const (
	AudioTargetAuto   AudioTarget = "auto"
	AudioTargetLocal  AudioTarget = "local"
	AudioTargetRemote AudioTarget = "remote"
)

// ModelKind distinguishes STT models, TTS models, and the sherpa-onnx runtime.
type ModelKind string

const (
	ModelKindRuntime ModelKind = "runtime"
	ModelKindSTT     ModelKind = "stt"
	ModelKindTTS     ModelKind = "tts"
)

// UtteranceStatus tracks one queued speech item through synthesis and playback.
type UtteranceStatus string

const (
	UtteranceQueued       UtteranceStatus = "queued"
	UtteranceSynthesizing UtteranceStatus = "synthesizing"
	UtterancePlaying      UtteranceStatus = "playing"
	UtteranceCompleted    UtteranceStatus = "completed"
	UtteranceCancelled    UtteranceStatus = "cancelled"
	UtteranceFailed       UtteranceStatus = "failed"
)

var (
	ErrVoiceDisabled       = errors.New("experimental voice mode is disabled; enable it in Settings -> Experimental -> Voice")
	ErrBotSpeakDenied      = errors.New("bot is not permitted to use conduit_speak; enable it in Settings -> Experimental -> Voice")
	ErrInvalidConfig       = errors.New("invalid voice configuration")
	ErrInvalidText         = errors.New("speech text must be non-empty and within length limits")
	ErrInvalidAudio        = errors.New("audio payload is empty or invalid")
	ErrSidecarUnavailable  = errors.New("conduit speech sidecar is not installed or unavailable")
	ErrModelNotInstalled   = errors.New("required speech model is not downloaded yet")
	ErrUnknownModel        = errors.New("unknown speech model or runtime id")
	ErrUtteranceNotFound   = errors.New("voice utterance audio not found or expired")
	ErrRecordingInProgress = errors.New("microphone recording is already in progress")
	ErrNotRecording        = errors.New("no microphone recording is currently active")
	ErrStorageUnavailable  = errors.New("configured voice models directory is not mounted or accessible")
)

const (
	// MaxSpeakTextRunes bounds one conduit_speak utterance so bots do not lock
	// the audio queue with multi-page monologues.
	MaxSpeakTextRunes = 2000
	// MaxAudioUploadBytes caps one STT audio upload (16 MiB, ~8+ min at 16kHz PCM16).
	MaxAudioUploadBytes = 16 * 1024 * 1024
	MinSpeechRate       = 0.5
	MaxSpeechRate       = 2.0
)

// Config holds persisted Experimental Voice Mode settings.
// Enabled is always false by default until the user explicitly opts in.
type Config struct {
	Enabled           bool              `json:"enabled"`
	Muted             bool              `json:"muted"`
	Language          string            `json:"language"`
	STTModel          STTModelID        `json:"stt_model"`
	TTSModelBG        TTSModelID        `json:"tts_model_bg"`
	TTSModelEN        TTSModelID        `json:"tts_model_en"`
	AudioTarget       AudioTarget       `json:"audio_target"`
	SpeechRate        float64           `json:"speech_rate"`
	ModelsDir         string            `json:"models_dir,omitempty"`
	SidecarBinaryPath string            `json:"sidecar_binary_path,omitempty"`
	AllowAllBots      bool              `json:"allow_all_bots"`
	AllowedBots       map[string]bool   `json:"allowed_bots"`
	BotVoices         map[string]string `json:"bot_voices"`
}

// DefaultConfig returns the safe disabled-by-default Experimental Voice config.
func DefaultConfig() Config {
	return Config{
		Enabled:      false,
		Muted:        false,
		Language:     "auto",
		STTModel:     STTModelParakeetV3,
		TTSModelBG:   TTSModelPiperBG,
		TTSModelEN:   TTSModelKokoroEN,
		AudioTarget:  AudioTargetAuto,
		SpeechRate:   1.0,
		AllowAllBots: false,
		AllowedBots: map[string]bool{
			"assistant": true,
		},
		BotVoices: map[string]string{},
	}
}

// ModelSpec describes one downloadable sherpa-onnx runtime or speech model.
type ModelSpec struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Kind         ModelKind `json:"kind"`
	Engine       string    `json:"engine"`
	Languages    []string  `json:"languages"`
	SizeMB       int       `json:"size_mb"`
	Description  string    `json:"description"`
	DownloadURL  string    `json:"download_url"`
	ArchiveType  string    `json:"archive_type"` // "tar.bz2" | "tar.gz" | "zip"
	Recommended  bool      `json:"recommended,omitempty"`
	Installed    bool      `json:"installed"`
	InstallPath  string    `json:"install_path,omitempty"`
}

// DownloadJob tracks an in-progress or recently completed model/runtime download.
type DownloadJob struct {
	ModelID         string    `json:"model_id"`
	Status          string    `json:"status"` // "downloading" | "extracting" | "completed" | "failed"
	BytesDownloaded int64     `json:"bytes_downloaded"`
	TotalBytes      int64     `json:"total_bytes"`
	Percent         int       `json:"percent"`
	Error           string    `json:"error,omitempty"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// SidecarHealth summarizes the optional speech sidecar binary and runtime state.
type SidecarHealth struct {
	BinaryFound     bool   `json:"binary_found"`
	BinaryPath      string `json:"binary_path,omitempty"`
	Running         bool   `json:"running"`
	AudioBackend    string `json:"audio_backend,omitempty"`
	MalgoSupported  bool   `json:"malgo_supported"`
	SherpaAvailable bool   `json:"sherpa_available"`
	LastError       string `json:"last_error,omitempty"`
}

// Utterance represents one queued or currently playing TTS item.
type Utterance struct {
	ID             string          `json:"id"`
	BotID          string          `json:"bot_id"`
	Text           string          `json:"text"`
	Language       string          `json:"language"`
	ModelID        TTSModelID      `json:"model_id"`
	Voice          string          `json:"voice,omitempty"`
	Target         AudioTarget     `json:"target"`
	Status         UtteranceStatus `json:"status"`
	AudioURL       string          `json:"audio_url,omitempty"`
	DurationMS     int64           `json:"duration_ms,omitempty"`
	Error          string          `json:"error,omitempty"`
	CreatedAt      time.Time       `json:"created_at"`
}

// StorageInfo reports where voice runtime & models are stored and whether
// the configured directory (e.g. an external SSD) is currently mounted.
type StorageInfo struct {
	DefaultDir string `json:"default_dir"`
	ActiveDir  string `json:"active_dir"`
	Custom     bool   `json:"custom"`
	Available  bool   `json:"available"`
	Warning    string `json:"warning,omitempty"`
}

// Status is the wire read model for GET/PUT /api/v1/voice/status and WS events.
type Status struct {
	Experimental   bool          `json:"experimental"`
	Config         Config        `json:"config"`
	Storage        StorageInfo   `json:"storage"`
	Sidecar        SidecarHealth `json:"sidecar"`
	Recording      bool          `json:"recording"`
	Speaking       bool          `json:"speaking"`
	ActiveItem     *Utterance    `json:"active_item,omitempty"`
	QueueDepth     int           `json:"queue_depth"`
	Queue          []Utterance   `json:"queue"`
	LastError      string        `json:"last_error,omitempty"`
	Models         []ModelSpec   `json:"models"`
	Downloads      []DownloadJob `json:"downloads"`
	UpdatedAt      time.Time     `json:"updated_at"`
}

// TranscribeResult is returned by local dictation stop and remote STT upload.
type TranscribeResult struct {
	Text       string     `json:"text"`
	Language   string     `json:"language"`
	ModelID    STTModelID `json:"model_id"`
	DurationMS int64      `json:"duration_ms"`
}
