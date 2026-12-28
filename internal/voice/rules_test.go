package voice

import (
	"errors"
	"strings"
	"testing"
)

func TestDefaultConfigIsDisabledAndValid(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Enabled {
		t.Fatal("Experimental Voice Mode must be disabled by default")
	}
	if err := ValidateConfig(cfg); err != nil {
		t.Fatalf("DefaultConfig should validate cleanly: %v", err)
	}
}

func TestDetectLanguageBulgarianAndMixedDevJargon(t *testing.T) {
	cases := []struct {
		text string
		want string
	}{
		{"Здравей, PR-ът мина успешно и CI е зелен.", "bg"},
		{"Пуснах go test и vitest, всичко мина.", "bg"},
		{"The pull request checks are green and ready to merge.", "en"},
		{"Fix handler.go and run npm run build", "en"},
	}
	for _, tc := range cases {
		if got := DetectLanguage(tc.text); got != tc.want {
			t.Errorf("DetectLanguage(%q) = %q, want %q", tc.text, got, tc.want)
		}
	}
}

func TestDecideSpeakEnforcesDisabledPermissionsMuteAndModelRouting(t *testing.T) {
	cfg := DefaultConfig()

	// 1. Disabled by default -> ErrVoiceDisabled.
	dec := DecideSpeak(cfg, "assistant", "Hello", "auto", "")
	if dec.Kind != SpeakDenied || !errors.Is(dec.Err, ErrVoiceDisabled) {
		t.Fatalf("expected ErrVoiceDisabled when disabled, got %+v", dec)
	}

	// 2. Enabled, unauthorized bot -> ErrBotSpeakDenied.
	cfg.Enabled = true
	dec = DecideSpeak(cfg, "coder", "Done refactoring", "auto", "")
	if dec.Kind != SpeakDenied || !errors.Is(dec.Err, ErrBotSpeakDenied) {
		t.Fatalf("expected ErrBotSpeakDenied for coder, got %+v", dec)
	}

	// 3. Enabled, authorized assistant with Bulgarian text -> Piper BG.
	dec = DecideSpeak(cfg, "assistant", "Задачата приключи успешно.", "auto", "")
	if dec.Kind != SpeakAllowed || dec.Language != "bg" || dec.ModelID != TTSModelPiperBG {
		t.Fatalf("expected Piper BG for Bulgarian text, got %+v", dec)
	}

	// 4. Enabled, authorized assistant with English text -> Kokoro EN + per-bot voice.
	cfg.BotVoices["assistant"] = "af_heart"
	dec = DecideSpeak(cfg, "assistant", "Build succeeded.", "auto", "")
	if dec.Kind != SpeakAllowed || dec.Language != "en" || dec.ModelID != TTSModelKokoroEN || dec.Voice != "af_heart" {
		t.Fatalf("expected Kokoro EN with af_heart, got %+v", dec)
	}

	// 5. Global mute -> SpeakSkippedMuted.
	cfg.Muted = true
	dec = DecideSpeak(cfg, "assistant", "Muted message", "en", "")
	if dec.Kind != SpeakSkippedMuted {
		t.Fatalf("expected SpeakSkippedMuted when muted, got %+v", dec)
	}

	// 6. Oversized text -> ErrInvalidText.
	cfg.Muted = false
	dec = DecideSpeak(cfg, "assistant", strings.Repeat("a", MaxSpeakTextRunes+1), "en", "")
	if dec.Kind != SpeakDenied || !errors.Is(dec.Err, ErrInvalidText) {
		t.Fatalf("expected ErrInvalidText for oversized utterance, got %+v", dec)
	}
}
