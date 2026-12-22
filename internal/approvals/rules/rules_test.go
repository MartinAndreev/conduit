package rules

import (
	"testing"
	"time"

	mcprules "github.com/MartinAndreev/conduit/internal/mcp/rules"
)

func TestDecideApprovalCreation(t *testing.T) {
	now := time.Date(2026, 12, 22, 18, 0, 0, 0, time.UTC)
	args := `{"body":"LGTM","pr_id":"42"}`
	validHash := ComputeBindingHash(mcprules.ToolPRComment, args, "proj-1", "thread-1", "assistant")

	valid := ApprovalCreationFacts{
		ProjectID:         "proj-1",
		ThreadID:          "thread-1",
		BotID:             "assistant",
		ToolName:          mcprules.ToolPRComment,
		CanonicalArgsJSON: args,
		BindingHash:       validHash,
		Summary:           "Post PR comment on #42",
		CreatedAt:         now,
		ExpiresAt:         now.Add(15 * time.Minute),
	}
	if d := DecideApprovalCreation(valid); d.Kind != CreateAllowed {
		t.Fatalf("expected CreateAllowed, got %+v", d)
	}

	// PR merge is unconditionally forbidden even via approval card.
	merge := valid
	merge.ToolName = mcprules.ToolPRMerge
	merge.BindingHash = ComputeBindingHash(mcprules.ToolPRMerge, args, "proj-1", "thread-1", "assistant")
	if d := DecideApprovalCreation(merge); d.Kind != CreateForbiddenTool {
		t.Fatalf("expected CreateForbiddenTool for conduit_pr_merge, got %+v", d)
	}

	// Tampered args fail hash binding verification.
	tampered := valid
	tampered.CanonicalArgsJSON = `{"body":"DROP ALL","pr_id":"42"}`
	if d := DecideApprovalCreation(tampered); d.Kind != CreateInvalidFacts {
		t.Fatalf("expected CreateInvalidFacts on hash mismatch, got %+v", d)
	}

	// Excessive TTL rejected.
	tooLong := valid
	tooLong.ExpiresAt = now.Add(48 * time.Hour)
	if d := DecideApprovalCreation(tooLong); d.Kind != CreateInvalidFacts {
		t.Fatalf("expected CreateInvalidFacts for >24h TTL, got %+v", d)
	}
}

func TestDecideApprovalResolutionIdempotencyAndSafety(t *testing.T) {
	now := time.Date(2026, 12, 22, 18, 5, 0, 0, time.UTC)
	hash := ComputeBindingHash(mcprules.ToolPRComment, `{"pr_id":"42"}`, "proj-1", "thread-1", "assistant")

	cases := []struct {
		name  string
		facts ApprovalResolutionFacts
		want  ResolutionDecisionKind
	}{
		{
			name: "pending card approves cleanly",
			facts: ApprovalResolutionFacts{
				Action:              ActionApprove,
				Now:                 now,
				StoredStatus:        StatusPending,
				StoredBindingHash:   hash,
				StoredVersion:       1,
				ExpiresAt:           now.Add(10 * time.Minute),
				ExpectedBindingHash: hash,
				ExpectedVersion:     1,
			},
			want: ResolveApproveExecute,
		},
		{
			name: "pending card dismisses cleanly",
			facts: ApprovalResolutionFacts{
				Action:            ActionDismiss,
				Now:               now,
				StoredStatus:      StatusPending,
				StoredBindingHash: hash,
				StoredVersion:     1,
				ExpiresAt:         now.Add(10 * time.Minute),
			},
			want: ResolveDismiss,
		},
		{
			name: "reconnect retry on executed card is idempotent even with old expected_version",
			facts: ApprovalResolutionFacts{
				Action:            ActionApprove,
				Now:               now,
				StoredStatus:      StatusExecuted,
				StoredBindingHash: hash,
				StoredVersion:     3,
				ExpiresAt:         now.Add(-time.Hour),
				ExpectedVersion:   1,
			},
			want: ResolveIdempotentReplay,
		},
		{
			name: "reconnect retry on executing card is idempotent (never double-executes)",
			facts: ApprovalResolutionFacts{
				Action:            ActionApprove,
				Now:               now,
				StoredStatus:      StatusExecuting,
				StoredBindingHash: hash,
				StoredVersion:     2,
				ExpiresAt:         now.Add(10 * time.Minute),
			},
			want: ResolveIdempotentReplay,
		},
		{
			name: "reconnect retry on connector_unavailable card is idempotent",
			facts: ApprovalResolutionFacts{
				Action:            ActionApprove,
				Now:               now,
				StoredStatus:      StatusConnectorUnavailable,
				StoredBindingHash: hash,
				StoredVersion:     3,
				ExpiresAt:         now.Add(10 * time.Minute),
			},
			want: ResolveIdempotentReplay,
		},
		{
			name: "reconnect retry on failed card is idempotent",
			facts: ApprovalResolutionFacts{
				Action:            ActionApprove,
				Now:               now,
				StoredStatus:      StatusFailed,
				StoredBindingHash: hash,
				StoredVersion:     3,
				ExpiresAt:         now.Add(10 * time.Minute),
			},
			want: ResolveIdempotentReplay,
		},
		{
			name: "repeated dismiss on dismissed card is idempotent",
			facts: ApprovalResolutionFacts{
				Action:            ActionDismiss,
				Now:               now,
				StoredStatus:      StatusDismissed,
				StoredBindingHash: hash,
				StoredVersion:     2,
			},
			want: ResolveIdempotentReplay,
		},
		{
			name: "expired pending card refused on approve",
			facts: ApprovalResolutionFacts{
				Action:            ActionApprove,
				Now:               now,
				StoredStatus:      StatusPending,
				StoredBindingHash: hash,
				StoredVersion:     1,
				ExpiresAt:         now.Add(-time.Second),
			},
			want: ResolveExpired,
		},
		{
			name: "approving dismissed card returns conflict",
			facts: ApprovalResolutionFacts{
				Action:            ActionApprove,
				Now:               now,
				StoredStatus:      StatusDismissed,
				StoredBindingHash: hash,
				StoredVersion:     2,
			},
			want: ResolveConflict,
		},
		{
			name: "dismissing executed card returns conflict",
			facts: ApprovalResolutionFacts{
				Action:            ActionDismiss,
				Now:               now,
				StoredStatus:      StatusExecuted,
				StoredBindingHash: hash,
				StoredVersion:     3,
			},
			want: ResolveConflict,
		},
		{
			name: "wrong binding hash rejected",
			facts: ApprovalResolutionFacts{
				Action:              ActionApprove,
				Now:                 now,
				StoredStatus:        StatusPending,
				StoredBindingHash:   hash,
				StoredVersion:       1,
				ExpiresAt:           now.Add(10 * time.Minute),
				ExpectedBindingHash: "sha256:0000000000000000000000000000000000000000000000000000000000000000",
			},
			want: ResolveHashMismatch,
		},
		{
			name: "stale expected_version on pending card returns conflict",
			facts: ApprovalResolutionFacts{
				Action:            ActionApprove,
				Now:               now,
				StoredStatus:      StatusPending,
				StoredBindingHash: hash,
				StoredVersion:     2,
				ExpiresAt:         now.Add(10 * time.Minute),
				ExpectedVersion:   1,
			},
			want: ResolveConflict,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := DecideApprovalResolution(tc.facts)
			if got.Kind != tc.want {
				t.Fatalf("got %q (%s), want %q", got.Kind, got.Reason, tc.want)
			}
		})
	}
}
