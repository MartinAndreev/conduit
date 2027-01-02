package rules

import "strings"

// DecideNativeModelID returns the model ID OpenCode knows inside its provider.
// `opencode models` lists "provider/model", and Conduit saves that whole name
// next to the provider. OpenCode then refuses "provider/provider/model" with
// "Model unavailable" (recorded on 2.7.0, 2027-01-02). Only one leading provider
// is removed, so "openrouter/openrouter/auto" stays "openrouter/auto".
func DecideNativeModelID(providerID, modelID string) string {
	modelID = strings.TrimSpace(modelID)
	if native, ok := strings.CutPrefix(modelID, strings.TrimSpace(providerID)+"/"); ok && native != "" {
		return native
	}
	return modelID
}
