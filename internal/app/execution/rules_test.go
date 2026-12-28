package execution

import (
	"strings"
	"testing"

	domainexec "github.com/MartinAndreev/conduit/internal/execution"
	"github.com/MartinAndreev/conduit/internal/execution/dispatch"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

func TestDecideNativeContextReserve(t *testing.T) {
	allBlocked := provider.NewNativeContextReport(
		func(provider.NativeContextSource) provider.NativeContextDecision {
			return provider.NativeContextDecision{Kind: provider.NativeContextBlockedVerified, Reason: "blocked"}
		},
		provider.ProtectedPathsDecision{Kind: provider.ProtectedPathsEnforced, Reason: "enforced"},
	)
	mixedObservedBlocked := provider.NewNativeContextReport(
		func(source provider.NativeContextSource) provider.NativeContextDecision {
			if source == provider.NativeContextInstructions {
				return provider.NativeContextDecision{Kind: provider.NativeContextObserved, Reason: "project instructions observed"}
			}
			return provider.NativeContextDecision{Kind: provider.NativeContextBlockedVerified, Reason: "blocked"}
		},
		provider.ProtectedPathsDecision{Kind: provider.ProtectedPathsUnknown, Reason: "unknown"},
	)
	onePossible := provider.NewNativeContextReport(
		func(source provider.NativeContextSource) provider.NativeContextDecision {
			if source == provider.NativeContextHooks {
				return provider.NativeContextDecision{Kind: provider.NativeContextPossible, Reason: "hooks unproven"}
			}
			return provider.NativeContextDecision{Kind: provider.NativeContextBlockedVerified, Reason: "blocked"}
		},
		provider.ProtectedPathsDecision{Kind: provider.ProtectedPathsEnforced, Reason: "enforced"},
	)
	unknownFutureState := provider.NewNativeContextReport(
		func(source provider.NativeContextSource) provider.NativeContextDecision {
			if source == provider.NativeContextMCP {
				return provider.NativeContextDecision{Kind: provider.NativeContextState("future_unproven"), Reason: "unrecognized"}
			}
			return provider.NativeContextDecision{Kind: provider.NativeContextBlockedVerified, Reason: "blocked"}
		},
		provider.ProtectedPathsDecision{Kind: provider.ProtectedPathsEnforced, Reason: "enforced"},
	)

	cases := []struct {
		name       string
		report     provider.NativeContextReport
		want       NativeReserveKind
		wantSubstr string
	}{
		{"zero report defaults to possible", provider.NativeContextReport{}, NativeReserveApply, "memory"},
		{"all blocked verified", allBlocked, NativeReserveNone, ""},
		{"observed and blocked without possible", mixedObservedBlocked, NativeReserveNone, ""},
		{"single possible source reserves budget", onePossible, NativeReserveApply, "hooks"},
		{"unknown future state fails closed and reserves budget", unknownFutureState, NativeReserveApply, "mcp"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := DecideNativeContextReserve(tc.report)
			if got.Kind != tc.want {
				t.Fatalf("Kind = %q, want %q (reason: %s)", got.Kind, tc.want, got.Reason)
			}
			if got.Reason == "" {
				t.Fatal("Reason must be non-empty")
			}
			if tc.wantSubstr != "" && !strings.Contains(got.Reason, tc.wantSubstr) {
				t.Fatalf("Reason = %q, want substring %q", got.Reason, tc.wantSubstr)
			}
		})
	}
}

func TestDecideMemoryDispatchMode(t *testing.T) {
	cases := []struct {
		name  string
		facts MemoryDispatchModeFacts
		want  MemoryPathKind
	}{
		{"none new", MemoryDispatchModeFacts{Requested: MemoryModeNone, ExistingFound: false}, MemoryPathNone},
		{"none existing", MemoryDispatchModeFacts{Requested: MemoryModeNone, ExistingFound: true}, MemoryPathNone},
		{"stored new", MemoryDispatchModeFacts{Requested: MemoryModeStored, ExistingFound: false}, MemoryPathStored},
		{"stored existing", MemoryDispatchModeFacts{Requested: MemoryModeStored, ExistingFound: true}, MemoryPathStored},
		{"compose new", MemoryDispatchModeFacts{Requested: MemoryModeCompose, ExistingFound: false}, MemoryPathCompose},
		{"compose existing switches to stored", MemoryDispatchModeFacts{Requested: MemoryModeCompose, ExistingFound: true}, MemoryPathStored},
		{"empty mode invalid", MemoryDispatchModeFacts{Requested: ""}, MemoryPathInvalid},
		{"unknown mode invalid", MemoryDispatchModeFacts{Requested: MemoryMode("bogus")}, MemoryPathInvalid},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := DecideMemoryDispatchMode(tc.facts)
			if got.Kind != tc.want {
				t.Fatalf("Kind = %q, want %q (reason: %s)", got.Kind, tc.want, got.Reason)
			}
			if got.Reason == "" {
				t.Fatal("Reason must be non-empty")
			}
		})
	}
}

func TestDecideRecomposeRetry(t *testing.T) {
	cases := []struct {
		name  string
		facts RecomposeRetryFacts
		want  RecomposeRetryKind
	}{
		{
			name:  "zero attempts invalid",
			facts: RecomposeRetryFacts{DispatchResultKind: dispatch.ResultIntentRefused, IntentDecisionKind: domainexec.IntentRecompose, Attempts: 0, MaxAttempts: 3},
			want:  RecomposeInvalidFacts,
		},
		{
			name:  "zero max attempts invalid",
			facts: RecomposeRetryFacts{DispatchResultKind: dispatch.ResultIntentRefused, IntentDecisionKind: domainexec.IntentRecompose, Attempts: 1, MaxAttempts: 0},
			want:  RecomposeInvalidFacts,
		},
		{
			name:  "dispatched stops",
			facts: RecomposeRetryFacts{DispatchResultKind: dispatch.ResultDispatched, Attempts: 1, MaxAttempts: 3},
			want:  RecomposeStop,
		},
		{
			name:  "other intent refusal stops",
			facts: RecomposeRetryFacts{DispatchResultKind: dispatch.ResultIntentRefused, IntentDecisionKind: domainexec.IntentStaleRevision, Attempts: 1, MaxAttempts: 3},
			want:  RecomposeStop,
		},
		{
			name:  "recompose below limit retries",
			facts: RecomposeRetryFacts{DispatchResultKind: dispatch.ResultIntentRefused, IntentDecisionKind: domainexec.IntentRecompose, Attempts: 2, MaxAttempts: 3},
			want:  RecomposeRetry,
		},
		{
			name:  "recompose at limit exhausts",
			facts: RecomposeRetryFacts{DispatchResultKind: dispatch.ResultIntentRefused, IntentDecisionKind: domainexec.IntentRecompose, Attempts: 3, MaxAttempts: 3},
			want:  RecomposeExhausted,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := DecideRecomposeRetry(tc.facts)
			if got.Kind != tc.want {
				t.Fatalf("Kind = %q, want %q (reason: %s)", got.Kind, tc.want, got.Reason)
			}
			if got.Reason == "" {
				t.Fatal("Reason must be non-empty")
			}
		})
	}
}
