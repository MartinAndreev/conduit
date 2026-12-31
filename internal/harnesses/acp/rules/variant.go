package rules

import "slices"

type VariantFacts struct {
	// Requested is the reasoning effort the caller asked for.
	Requested string
	// OptionAdvertised is true when the selected model has an effort option.
	OptionAdvertised bool
	// Optional is true when the harness has models without an effort option,
	// so a missing option is expected and not a failure.
	Optional bool
	// Offered lists the values the option has for the selected model.
	Offered []string
	// Substitutes are the values that may stand in for Requested, best first.
	Substitutes []string
}

// ChooseVariant returns the effort to request from the agent; empty keeps the
// agent's default. Without an acceptable substitute it returns the requested
// value, which DecideSessionSetting then refuses.
func ChooseVariant(f VariantFacts) string {
	if !f.OptionAdvertised {
		if f.Optional {
			return ""
		}
		return f.Requested
	}
	if slices.Contains(f.Offered, f.Requested) {
		return f.Requested
	}
	for _, substitute := range f.Substitutes {
		if slices.Contains(f.Offered, substitute) {
			return substitute
		}
	}
	return f.Requested
}
