package configuration

import "testing"

func TestCanonicalModel(t *testing.T) {
	cases := []struct {
		harness                                  HarnessID
		provider, model, wantProvider, wantModel string
	}{
		{Antigravity, "google", "gemini-neon", "", "gemini-4-neon"},
		{Antigravity, "", " gemini-carbon ", "", "gemini-4-carbon"},
		{Antigravity, "google", "gemini-hydrogen", "", "gemini-4-hydrogen"},
		{Antigravity, "google", "gemini-helium", "", "gemini-helium"},
		{Antigravity, "openai", "gemini-4-neon", "openai", "gemini-4-neon"},
		{OpenCode, "google", "gemini-neon", "google", "gemini-neon"},
	}
	for _, tc := range cases {
		provider, model := CanonicalModel(tc.harness, tc.provider, tc.model)
		if provider != tc.wantProvider || model != tc.wantModel {
			t.Errorf("CanonicalModel(%s, %q, %q) = %q, %q; want %q, %q",
				tc.harness, tc.provider, tc.model, provider, model, tc.wantProvider, tc.wantModel)
		}
	}
}
