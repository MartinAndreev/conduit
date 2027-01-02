package configuration

import "strings"

// antigravityModelNames maps the model names earlier Conduit versions offered
// for Antigravity to the IDs `agy` accepts (recorded on 1.6.7, 2026-12-31).
// `agy` never listed the names on the left.
var antigravityModelNames = map[string]string{
	"gemini-neon":     "gemini-4-neon",
	"gemini-carbon":   "gemini-4-carbon",
	"gemini-hydrogen": "gemini-4-hydrogen",
}

// CanonicalModel returns the provider and model a harness accepts for a saved
// selection. Antigravity has no provider choice and opens no session with one,
// but earlier versions saved "google", or "anthropic" for a bot made from
// another bot. They also saved invented model names for it. Every other
// selection is returned trimmed and unchanged.
func CanonicalModel(harness HarnessID, providerID, modelID string) (provider, model string) {
	provider, model = strings.TrimSpace(providerID), strings.TrimSpace(modelID)
	if harness != Antigravity {
		return provider, model
	}
	if current, ok := antigravityModelNames[model]; ok {
		model = current
	}
	return "", model
}
