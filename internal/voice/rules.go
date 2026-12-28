package voice

import (
	"fmt"
	"maps"
	"strings"
	"unicode"
	"unicode/utf8"
)

// SpeakDecisionKind classifies the deterministic outcome of DecideSpeak.
type SpeakDecisionKind string

const (
	SpeakAllowed      SpeakDecisionKind = "allowed"
	SpeakSkippedMuted SpeakDecisionKind = "skipped_muted"
	SpeakDenied       SpeakDecisionKind = "denied"
)

// SpeakDecision captures the normalized, policy-checked parameters for one utterance.
type SpeakDecision struct {
	Kind     SpeakDecisionKind
	Language string
	ModelID  TTSModelID
	Voice    string
	Text     string
	Reason   string
	Err      error
}

// NormalizeConfig fills missing defaults and clones mutable maps defensively.
func NormalizeConfig(in Config) Config {
	def := DefaultConfig()
	out := in
	out.Language = normalizeLanguage(out.Language)
	if out.STTModel == "" {
		out.STTModel = def.STTModel
	}
	if out.TTSModelBG == "" || string(out.TTSModelBG) == "vits-piper-bg_BG-dimitar-medium" {
		out.TTSModelBG = def.TTSModelBG
	}
	if out.TTSModelEN == "" {
		out.TTSModelEN = def.TTSModelEN
	}
	if out.AudioTarget == "" {
		out.AudioTarget = def.AudioTarget
	}
	if out.SpeechRate == 0 {
		out.SpeechRate = def.SpeechRate
	}
	out.ModelsDir = strings.TrimSpace(out.ModelsDir)
	out.SidecarBinaryPath = strings.TrimSpace(out.SidecarBinaryPath)
	if out.AllowedBots == nil {
		out.AllowedBots = maps.Clone(def.AllowedBots)
	} else {
		cloned := make(map[string]bool, len(out.AllowedBots))
		for k, v := range out.AllowedBots {
			key := strings.ToLower(strings.TrimSpace(k))
			if key != "" {
				cloned[key] = v
			}
		}
		out.AllowedBots = cloned
	}
	if out.BotVoices == nil {
		out.BotVoices = map[string]string{}
	} else {
		cloned := make(map[string]string, len(out.BotVoices))
		for k, v := range out.BotVoices {
			key := strings.ToLower(strings.TrimSpace(k))
			val := strings.TrimSpace(v)
			if key != "" && val != "" {
				cloned[key] = val
			}
		}
		out.BotVoices = cloned
	}
	return out
}

// ValidateConfig checks bounds and supported enum values for Config.
func ValidateConfig(cfg Config) error {
	switch cfg.Language {
	case "auto", "bg", "en":
	default:
		return fmt.Errorf("%w: unsupported language %q (expected auto, bg, or en)", ErrInvalidConfig, cfg.Language)
	}
	switch cfg.AudioTarget {
	case AudioTargetAuto, AudioTargetLocal, AudioTargetRemote:
	default:
		return fmt.Errorf("%w: unsupported audio_target %q (expected auto, local, or remote)", ErrInvalidConfig, cfg.AudioTarget)
	}
	if cfg.SpeechRate < MinSpeechRate || cfg.SpeechRate > MaxSpeechRate {
		return fmt.Errorf("%w: speech_rate %.2f must be between %.1f and %.1f", ErrInvalidConfig, cfg.SpeechRate, MinSpeechRate, MaxSpeechRate)
	}
	if spec, ok := LookupModel(string(cfg.STTModel)); !ok || spec.Kind != ModelKindSTT {
		return fmt.Errorf("%w: unsupported stt_model %q", ErrInvalidConfig, cfg.STTModel)
	}
	if spec, ok := LookupModel(string(cfg.TTSModelBG)); !ok || spec.Kind != ModelKindTTS {
		return fmt.Errorf("%w: unsupported tts_model_bg %q", ErrInvalidConfig, cfg.TTSModelBG)
	}
	if spec, ok := LookupModel(string(cfg.TTSModelEN)); !ok || spec.Kind != ModelKindTTS {
		return fmt.Errorf("%w: unsupported tts_model_en %q", ErrInvalidConfig, cfg.TTSModelEN)
	}
	return nil
}

// DetectLanguage infers "bg" vs "en" based on Cyrillic vs Latin letter counts.
func DetectLanguage(text string) string {
	var cyrillic, latin int
	for _, r := range text {
		if !unicode.IsLetter(r) {
			continue
		}
		if unicode.In(r, unicode.Cyrillic) {
			cyrillic++
		} else if unicode.In(r, unicode.Latin) {
			latin++
		}
	}
	if cyrillic > 0 && cyrillic*2 >= latin {
		return "bg"
	}
	return "en"
}

// IsBotAllowedToSpeak reports whether botID may invoke conduit_speak under cfg.
// System/test utterances (empty botID or "system") bypass per-bot checks.
func IsBotAllowedToSpeak(cfg Config, botID string) bool {
	id := strings.ToLower(strings.TrimSpace(botID))
	if id == "" || id == "system" {
		return true
	}
	if cfg.AllowAllBots {
		if explicit, ok := cfg.AllowedBots[id]; ok {
			return explicit
		}
		return true
	}
	return cfg.AllowedBots[id]
}

// DecideSpeak evaluates enabled state, per-bot permissions, global mute,
// language selection, and voice routing for one TTS request.
func DecideSpeak(cfg Config, botID, rawText, requestedLang, requestedVoice string) SpeakDecision {
	cfg = NormalizeConfig(cfg)
	if !cfg.Enabled {
		return SpeakDecision{
			Kind:   SpeakDenied,
			Reason: ErrVoiceDisabled.Error(),
			Err:    ErrVoiceDisabled,
		}
	}
	text := strings.TrimSpace(rawText)
	if text == "" {
		return SpeakDecision{
			Kind:   SpeakDenied,
			Reason: "text is empty",
			Err:    fmt.Errorf("%w: text is required", ErrInvalidText),
		}
	}
	if utf8.RuneCountInString(text) > MaxSpeakTextRunes {
		return SpeakDecision{
			Kind:   SpeakDenied,
			Reason: fmt.Sprintf("text exceeds %d characters", MaxSpeakTextRunes),
			Err:    fmt.Errorf("%w: exceeds %d characters", ErrInvalidText, MaxSpeakTextRunes),
		}
	}
	if !IsBotAllowedToSpeak(cfg, botID) {
		return SpeakDecision{
			Kind:   SpeakDenied,
			Reason: fmt.Sprintf("bot %q does not have voice permission", botID),
			Err:    fmt.Errorf("%w: %s", ErrBotSpeakDenied, botID),
		}
	}

	lang := normalizeLanguage(requestedLang)
	if lang == "auto" {
		if cfg.Language != "auto" {
			lang = cfg.Language
		} else {
			lang = DetectLanguage(text)
		}
	}
	modelID := cfg.TTSModelEN
	if lang == "bg" {
		modelID = cfg.TTSModelBG
	}

	voiceName := strings.TrimSpace(requestedVoice)
	if voiceName == "" {
		voiceName = cfg.BotVoices[strings.ToLower(strings.TrimSpace(botID))]
	}

	if cfg.Muted {
		return SpeakDecision{
			Kind:     SpeakSkippedMuted,
			Language: lang,
			ModelID:  modelID,
			Voice:    voiceName,
			Text:     text,
			Reason:   "voice output is globally muted",
		}
	}

	return SpeakDecision{
		Kind:     SpeakAllowed,
		Language: lang,
		ModelID:  modelID,
		Voice:    voiceName,
		Text:     text,
		Reason:   "allowed",
	}
}

func normalizeLanguage(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "bg", "bg-bg", "bulgarian":
		return "bg"
	case "en", "en-us", "en-gb", "english":
		return "en"
	default:
		return "auto"
	}
}
