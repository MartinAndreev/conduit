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
// selection. Earlier versions saved provider "google" and invented model names
// for Antigravity, which has no provider choice, so those selections could not
// open a session. Every other selection is returned trimmed and unchanged.
func CanonicalModel(harness HarnessID, providerID, modelID string) (provider, model string) {
	provider, model = strings.TrimSpace(providerID), strings.TrimSpace(modelID)
	if harness != Antigravity {
		return provider, model
	}
	if provider == "google" {
		provider = ""
	}
	if current, ok := antigravityModelNames[model]; ok {
		model = current
	}
	return provider, model
}
