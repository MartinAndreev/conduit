package rules

import "testing"

func TestChooseVariant(t *testing.T) {
	offered := []string{"low", "medium", "high"}
	cases := []struct {
		name  string
		facts VariantFacts
		want  string
	}{
		{"offered value is kept", VariantFacts{Requested: "low", OptionAdvertised: true, Offered: offered, Substitutes: []string{"high"}}, "low"},
		{"first offered substitute", VariantFacts{Requested: "max", OptionAdvertised: true, Offered: offered, Substitutes: []string{"xhigh", "high"}}, "high"},
		{"no substitute stays refused", VariantFacts{Requested: "extreme", OptionAdvertised: true, Offered: offered}, "extreme"},
		{"model without effort", VariantFacts{Requested: "high", Optional: true}, ""},
		{"missing option that is required", VariantFacts{Requested: "high"}, "high"},
		{"nothing requested", VariantFacts{OptionAdvertised: true, Offered: offered}, ""},
	}
	for _, tc := range cases {
		if got := ChooseVariant(tc.facts); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}
