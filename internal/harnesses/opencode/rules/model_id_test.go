package rules

import "testing"

func TestDecideNativeModelID(t *testing.T) {
	for _, tc := range []struct{ provider, model, want string }{
		{"opencode-go", "opencode-go/deepseek-v4.1-flash", "deepseek-v4.1-flash"},
		{"opencode-go", "deepseek-v4.1-flash", "deepseek-v4.1-flash"},
		{"opencode", "opencode-go/deepseek-v4.1-flash", "opencode-go/deepseek-v4.1-flash"},
		{"openrouter", "openrouter/z-ai/glm-5", "z-ai/glm-5"},
		{"openrouter", "z-ai/glm-5", "z-ai/glm-5"},
		{"openrouter", "openrouter/openrouter/auto", "openrouter/auto"},
		{"google", "google/", "google/"},
	} {
		if got := DecideNativeModelID(tc.provider, tc.model); got != tc.want {
			t.Errorf("DecideNativeModelID(%q, %q) = %q; want %q", tc.provider, tc.model, got, tc.want)
		}
	}
}
