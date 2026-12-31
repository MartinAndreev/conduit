package rules

import "testing"

func TestDecideContinuation(t *testing.T) {
	refused := ContinuationFacts{RefusalEndsTurn: true, EndedNormally: true, Refused: true}
	with := func(change func(*ContinuationFacts)) ContinuationFacts {
		facts := refused
		change(&facts)
		return facts
	}
	cases := []struct {
		name  string
		facts ContinuationFacts
		want  ContinuationKind
	}{
		{"refused and dropped", refused, ContinueTurn},
		{"agent tells the model itself", with(func(f *ContinuationFacts) { f.RefusalEndsTurn = false }), EndTurn},
		{"model answered", with(func(f *ContinuationFacts) { f.Refused = false }), EndTurn},
		{"native error or cancel", with(func(f *ContinuationFacts) { f.EndedNormally = false }), EndTurn},
		{"user stopped it", with(func(f *ContinuationFacts) { f.Interrupted = true }), EndTurn},
		{"last allowed", with(func(f *ContinuationFacts) { f.Continuations = maxContinuations - 1 }), ContinueTurn},
		{"keeps asking", with(func(f *ContinuationFacts) { f.Continuations = maxContinuations }), EndTurn},
	}
	for _, tc := range cases {
		if got := DecideContinuation(tc.facts); got.Kind != tc.want {
			t.Errorf("%s: %+v, want %s", tc.name, got, tc.want)
		}
	}
}
