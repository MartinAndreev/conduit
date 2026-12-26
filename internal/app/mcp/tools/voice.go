package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	appvoice "github.com/MartinAndreev/conduit/internal/app/voice"
	"github.com/MartinAndreev/conduit/internal/mcp"
	domainvoice "github.com/MartinAndreev/conduit/internal/voice"
)

// VoicePort is the consumer-side port for conduit_speak (CON-29).
type VoicePort interface {
	Speak(ctx context.Context, req appvoice.SpeakRequest) (appvoice.SpeakResult, error)
}

func voiceTools() []ToolEntry {
	return []ToolEntry{
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolSpeak,
				Description:        "Speak a concise status update or answer aloud via Conduit's Experimental Voice Mode (serialized queue, respects global mute and per-bot permissions). Automatically routes Bulgarian text to Piper and English text to Kokoro, playing locally or on an active remote mobile PWA.",
				RequiredCapability: mcp.CapVoiceSpeak,
				Scope:              mcp.ToolScopeBotSelf,
				InputSchema: json.RawMessage(`{
					"type": "object",
					"properties": {
						"text": { "type": "string", "description": "Short natural-language message to speak aloud (max 2000 chars)." },
						"language": { "type": "string", "enum": ["auto", "bg", "en"], "description": "Optional language override (defaults to auto-detection)." },
						"voice": { "type": "string", "description": "Optional speaker/voice override (e.g. Kokoro speaker id)." }
					},
					"required": ["text"],
					"additionalProperties": false
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.Voice != nil },
			Execute: func(ctx context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
				var args struct {
					Text     string `json:"text"`
					Language string `json:"language"`
					Voice    string `json:"voice"`
				}
				if err := json.Unmarshal(rawArgs, &args); err != nil {
					return nil, &ToolError{Code: "invalid_arguments", Message: "failed to parse conduit_speak arguments"}
				}
				text := strings.TrimSpace(args.Text)
				if text == "" {
					return nil, &ToolError{Code: "invalid_arguments", Message: "text is required"}
				}
				res, err := ports.Voice.Speak(ctx, appvoice.SpeakRequest{
					BotID:    lease.BotID,
					Text:     text,
					Language: args.Language,
					Voice:    args.Voice,
				})
				if err != nil {
					switch {
					case errors.Is(err, domainvoice.ErrVoiceDisabled):
						return nil, &ToolError{Code: "voice_disabled", Message: err.Error()}
					case errors.Is(err, domainvoice.ErrBotSpeakDenied):
						return nil, &ToolError{Code: "bot_speak_denied", Message: err.Error()}
					case errors.Is(err, domainvoice.ErrInvalidText):
						return nil, &ToolError{Code: "invalid_arguments", Message: err.Error()}
					default:
						return nil, &ToolError{Code: "voice_error", Message: err.Error()}
					}
				}
				return res, nil
			},
		},
	}
}
