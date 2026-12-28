package voice

import (
	"fmt"
	"runtime"
)

const (
	// SherpaONNXRuntimeVersion pins a known-good cross-platform sherpa-onnx release.
	SherpaONNXRuntimeVersion = "v1.12.23"
	RuntimeModelID           = "sherpa-onnx-runtime"
)

// RuntimeDownloadSpec returns the platform-specific sherpa-onnx CLI runtime
// archive for macOS, Linux, or Windows.
func RuntimeDownloadSpec(goos, goarch string) ModelSpec {
	url, archiveType := runtimeArchiveForPlatform(goos, goarch)
	return ModelSpec{
		ID:          RuntimeModelID,
		Name:        fmt.Sprintf("sherpa-onnx Runtime (%s/%s)", goos, goarch),
		Kind:        ModelKindRuntime,
		Engine:      "sherpa-onnx",
		Languages:   []string{"all"},
		SizeMB:      42,
		Description: "Cross-platform ONNX Runtime speech binaries (STT & TTS) shared by the voice sidecar.",
		DownloadURL: url,
		ArchiveType: archiveType,
		Recommended: true,
	}
}

func runtimeArchiveForPlatform(goos, goarch string) (string, string) {
	base := "https://github.com/k2-fsa/sherpa-onnx/releases/download/" + SherpaONNXRuntimeVersion
	switch goos {
	case "darwin":
		return base + "/sherpa-onnx-" + SherpaONNXRuntimeVersion + "-osx-universal2-shared.tar.bz2", "tar.bz2"
	case "windows":
		return base + "/sherpa-onnx-" + SherpaONNXRuntimeVersion + "-win-x64-shared.tar.bz2", "tar.bz2"
	default:
		if goarch == "arm64" {
			return base + "/sherpa-onnx-" + SherpaONNXRuntimeVersion + "-linux-aarch64-shared.tar.bz2", "tar.bz2"
		}
		return base + "/sherpa-onnx-" + SherpaONNXRuntimeVersion + "-linux-x64-shared.tar.bz2", "tar.bz2"
	}
}

// Catalog returns the canonical list of downloadable runtime + STT + TTS models
// for the current OS/architecture.
func Catalog() []ModelSpec {
	return CatalogForPlatform(runtime.GOOS, runtime.GOARCH)
}

// CatalogForPlatform returns the model catalog for a specific OS/architecture.
func CatalogForPlatform(goos, goarch string) []ModelSpec {
	return []ModelSpec{
		RuntimeDownloadSpec(goos, goarch),
		{
			ID:          string(STTModelParakeetV3),
			Name:        "Parakeet TDT v3 (0.6B INT8)",
			Kind:        ModelKindSTT,
			Engine:      "nemo_transducer",
			Languages:   []string{"bg", "en", "multilingual"},
			SizeMB:      465,
			Description: "Fast multilingual ASR (25 European languages incl. Bulgarian & English with punctuation).",
			DownloadURL: "https://github.com/k2-fsa/sherpa-onnx/releases/download/asr-models/sherpa-onnx-nemo-parakeet-tdt-0.6b-v3-int8.tar.bz2",
			ArchiveType: "tar.bz2",
			Recommended: true,
		},
		{
			ID:          string(STTModelWhisperSmall),
			Name:        "Whisper Small (INT8)",
			Kind:        ModelKindSTT,
			Engine:      "whisper",
			Languages:   []string{"bg", "en", "multilingual"},
			SizeMB:      245,
			Description: "Lightweight Whisper multilingual model for fast CPU dictation.",
			DownloadURL: "https://github.com/k2-fsa/sherpa-onnx/releases/download/asr-models/sherpa-onnx-whisper-small.tar.bz2",
			ArchiveType: "tar.bz2",
		},
		{
			ID:          string(STTModelWhisperTurbo),
			Name:        "Whisper Large v3 Turbo",
			Kind:        ModelKindSTT,
			Engine:      "whisper",
			Languages:   []string{"bg", "en", "multilingual"},
			SizeMB:      537,
			Description: "Fast Whisper Large v3 Turbo for mixed Bulgarian + English technical speech.",
			DownloadURL: "https://github.com/k2-fsa/sherpa-onnx/releases/download/asr-models/sherpa-onnx-whisper-turbo.tar.bz2",
			ArchiveType: "tar.bz2",
		},
		{
			ID:          string(STTModelWhisperLarge3),
			Name:        "Whisper Large v3 (Best BG/EN)",
			Kind:        ModelKindSTT,
			Engine:      "whisper",
			Languages:   []string{"bg", "en", "multilingual"},
			SizeMB:      1018,
			Description: "Highest-accuracy multilingual Whisper Large v3 — ideal for Bulgarian + English dev jargon (recommended on external SSD).",
			DownloadURL: "https://github.com/k2-fsa/sherpa-onnx/releases/download/asr-models/sherpa-onnx-whisper-large-v3.tar.bz2",
			ArchiveType: "tar.bz2",
		},
		{
			ID:          string(STTModelWhisperMedium),
			Name:        "Whisper Medium (Full)",
			Kind:        ModelKindSTT,
			Engine:      "whisper",
			Languages:   []string{"bg", "en", "multilingual"},
			SizeMB:      1841,
			Description: "Full-precision multilingual Whisper Medium (best stored on external SSD).",
			DownloadURL: "https://github.com/k2-fsa/sherpa-onnx/releases/download/asr-models/sherpa-onnx-whisper-medium.tar.bz2",
			ArchiveType: "tar.bz2",
		},
		{
			ID:          string(TTSModelPiperBG),
			Name:        "Bulgarian VITS (Coqui CV)",
			Kind:        ModelKindTTS,
			Engine:      "vits",
			Languages:   []string{"bg"},
			SizeMB:      63,
			Description: "Official sherpa-onnx Bulgarian VITS voice for spoken agent replies.",
			DownloadURL: "https://github.com/k2-fsa/sherpa-onnx/releases/download/tts-models/vits-coqui-bg-cv.tar.bz2",
			ArchiveType: "tar.bz2",
			Recommended: true,
		},
		{
			ID:          string(TTSModelKokoroEN),
			Name:        "Kokoro English (v0.19)",
			Kind:        ModelKindTTS,
			Engine:      "kokoro",
			Languages:   []string{"en"},
			SizeMB:      310,
			Description: "Expressive neural English multi-speaker TTS (Kokoro 82M).",
			DownloadURL: "https://github.com/k2-fsa/sherpa-onnx/releases/download/tts-models/kokoro-en-v0_19.tar.bz2",
			ArchiveType: "tar.bz2",
			Recommended: true,
		},
		{
			ID:          string(TTSModelKokoroMulti),
			Name:        "Kokoro Multi-Lang (v1.1)",
			Kind:        ModelKindTTS,
			Engine:      "kokoro",
			Languages:   []string{"en", "multilingual"},
			SizeMB:      360,
			Description: "Extended Kokoro multi-speaker voice bank with 100+ voices.",
			DownloadURL: "https://github.com/k2-fsa/sherpa-onnx/releases/download/tts-models/kokoro-multi-lang-v1_1.tar.bz2",
			ArchiveType: "tar.bz2",
		},
	}
}

// LookupModel finds one ModelSpec by ID in the current platform catalog.
func LookupModel(id string) (ModelSpec, bool) {
	for _, spec := range Catalog() {
		if spec.ID == id {
			return spec, true
		}
	}
	return ModelSpec{}, false
}
