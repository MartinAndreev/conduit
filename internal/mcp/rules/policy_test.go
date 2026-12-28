package rules

import (
	"slices"
	"testing"
	"time"
)

func TestRolePoliciesNeverIncludePRMergeAndCoverAllRoles(t *testing.T) {
	for _, role := range Roles() {
		spec, ok := RolePolicy(role)
		if !ok {
			t.Fatalf("RolePolicy(%q) returned ok=false", role)
		}
		if slices.Contains(spec.Allowed, CapPRMerge) {
			t.Fatalf("RolePolicy(%q) illegally includes CapPRMerge", role)
		}
		if !slices.Contains(spec.Allowed, CapHandoverWrite) {
			t.Fatalf("RolePolicy(%q) should include CapHandoverWrite so role can leave handover checkpoints", role)
		}
		if !slices.Contains(spec.Allowed, CapMemoryRead) || !slices.Contains(spec.Allowed, CapMemoryPropose) {
			t.Fatalf("RolePolicy(%q) missing memory read/propose", role)
		}
	}
	if _, ok := RolePolicy(""); ok {
		t.Fatal("empty role must be rejected")
	}
	if _, ok := RolePolicy("admin"); ok {
		t.Fatal("unknown role must be rejected")
	}

	rev, _ := RolePolicy(RoleReviewer)
	if slices.Contains(rev.Allowed, CapNotesWrite) || slices.Contains(rev.Allowed, CapTodoWrite) {
		t.Fatalf("reviewer must not have notes.write or todo.write: %v", rev.Allowed)
	}
	if !slices.Contains(rev.ApprovalRequired, CapPRComment) {
		t.Fatal("reviewer pr.comment must require approval")
	}
	asst, _ := RolePolicy(RoleAssistant)
	for _, gated := range []Capability{CapPRComment, CapPMWrite, CapWorktreeDelete, CapScheduleWrite} {
		if !slices.Contains(asst.ApprovalRequired, gated) {
			t.Fatalf("assistant %q must require approval", gated)
		}
	}
	for _, immediate := range []Capability{CapThreadSummarize, CapThreadPause, CapCollabPingBot, CapChatDeferTask, CapNotesWrite, CapTodoWrite} {
		if !slices.Contains(asst.Allowed, immediate) {
			t.Fatalf("assistant missing immediate orchestrator capability %q", immediate)
		}
		if slices.Contains(asst.ApprovalRequired, immediate) {
			t.Fatalf("assistant immediate capability %q must not require approval", immediate)
		}
	}
	if slices.Contains(asst.Allowed, CapTerminalExec) {
		t.Fatal("assistant must not have terminal.exec")
	}
}

func TestPluginToolsByRole(t *testing.T) {
	for role, writes := range map[Role]bool{
		RoleArchitect: false, RoleReviewer: false, RoleCoder: true, RoleTester: true, RoleAssistant: true,
	} {
		policy, _ := RolePolicy(role)
		decide := func(capability Capability) CallDecisionKind {
			return DecideMCPCall(MCPCallFacts{
				Now: time.Unix(1, 0), LeaseExpiresAt: time.Unix(2, 0), LeaseFound: true,
				Tool:      ToolSpec{Name: "plugin__acme__x", RequiredCapability: capability, Scope: ToolScopeProject},
				LeaseRole: role, LeaseScopeKind: ScopeProjectThread, LeaseProjectID: "p",
				LeaseAllowedCapabilities: policy.Allowed, LeaseApprovalRequiredCapabilities: policy.ApprovalRequired,
			}).Kind
		}
		want := CallCapabilityDenied
		if writes {
			want = CallApprovalRequired
		}
		if got := decide(CapPluginRead); got != CallAllowed {
			t.Errorf("%s reading: %s", role, got)
		}
		if got := decide(CapPluginWrite); got != want {
			t.Errorf("%s writing: %s, want %s", role, got, want)
		}
	}
}

func TestDecideMCPCallMatrixAndPrecedence(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	baseLease := func(role Role) MCPCallFacts {
		rp, _ := RolePolicy(role)
		return MCPCallFacts{
			Now:                               now,
			LeaseFound:                        true,
			LeaseRevoked:                      false,
			LeaseExpiresAt:                    now.Add(time.Hour),
			LeaseRole:                         role,
			LeaseScopeKind:                    ScopeProjectThread,
			LeaseProjectID:                    "proj-a",
			LeaseThreadID:                     "thread-1",
			LeaseWorktreeID:                   "wt-1",
			LeaseAllowedCapabilities:          rp.Allowed,
			LeaseApprovalRequiredCapabilities: rp.ApprovalRequired,
			RequireActiveTurn:                 true,
			ActiveIntentID:                    "intent-1",
		}
	}

	searchTool := ToolSpec{Name: ToolSearchMemory, RequiredCapability: CapMemoryRead, Scope: ToolScopeProject}
	notesWriteTool := ToolSpec{Name: ToolNotesWrite, RequiredCapability: CapNotesWrite, Scope: ToolScopeProject}
	todoUpdateTool := ToolSpec{Name: ToolUpdateTodo, RequiredCapability: CapTodoWrite, Scope: ToolScopeThread}
	handoverTool := ToolSpec{Name: ToolAppendHandover, RequiredCapability: CapHandoverWrite, Scope: ToolScopeThread}
	prCommentTool := ToolSpec{Name: "conduit_pr_comment", RequiredCapability: CapPRComment, Scope: ToolScopeProject, RequiresApproval: true}
	reqApprovalTool := ToolSpec{Name: ToolRequestApproval, RequiredCapability: CapApprovalRequest, Scope: ToolScopeThread}
	soulTool := ToolSpec{Name: ToolUpdateSoul, RequiredCapability: CapBotUpdateSoul, Scope: ToolScopeGlobalHome}
	botMemWriteTool := ToolSpec{Name: ToolUpdateBotMemory, RequiredCapability: CapBotMemoryWrite, Scope: ToolScopeBotSelf}
	prMergeTool := ToolSpec{Name: ToolPRMerge, RequiredCapability: CapPRMerge, Scope: ToolScopeProject, Forbidden: true}

	cases := []struct {
		name string
		edit func() MCPCallFacts
		want CallDecisionKind
	}{
		{
			name: "missing timestamp is invalid",
			edit: func() MCPCallFacts { f := baseLease(RoleCoder); f.Now = time.Time{}; f.Tool = searchTool; return f },
			want: CallInvalidFacts,
		},
		{
			name: "revoked lease denied",
			edit: func() MCPCallFacts { f := baseLease(RoleCoder); f.LeaseRevoked = true; f.Tool = searchTool; return f },
			want: CallSessionRevoked,
		},
		{
			name: "expired lease denied",
			edit: func() MCPCallFacts { f := baseLease(RoleCoder); f.LeaseExpiresAt = now.Add(-time.Second); f.Tool = searchTool; return f },
			want: CallSessionExpired,
		},
		{
			name: "inactive turn denied when required",
			edit: func() MCPCallFacts { f := baseLease(RoleCoder); f.ActiveIntentID = ""; f.Tool = searchTool; return f },
			want: CallTurnInactive,
		},
		{
			name: "PR merge unconditionally forbidden even if injected in allowed capabilities",
			edit: func() MCPCallFacts {
				f := baseLease(RoleAssistant)
				f.LeaseAllowedCapabilities = append(f.LeaseAllowedCapabilities, CapPRMerge)
				f.Tool = prMergeTool
				return f
			},
			want: CallForbiddenTool,
		},
		{
			name: "cross-project request denied",
			edit: func() MCPCallFacts { f := baseLease(RoleCoder); f.Tool = searchTool; f.RequestedProjectID = "proj-b"; return f },
			want: CallCrossProjectDenied,
		},
		{
			name: "global home lease cannot invoke project tool",
			edit: func() MCPCallFacts {
				f := baseLease(RoleAssistant)
				f.LeaseScopeKind = ScopeGlobalHome
				f.LeaseProjectID = ""
				f.LeaseThreadID = ""
				f.Tool = searchTool
				return f
			},
			want: CallCrossProjectDenied,
		},
		{
			name: "project lease can invoke bot-self soul tool",
			edit: func() MCPCallFacts {
				f := baseLease(RoleCoder)
				f.Tool = ToolSpec{Name: ToolUpdateSoul, RequiredCapability: CapBotUpdateSoul, Scope: ToolScopeBotSelf}
				return f
			},
			want: CallAllowed,
		},
		{
			name: "project lease cannot invoke global home soul tool",
			edit: func() MCPCallFacts {
				f := baseLease(RoleCoder)
				f.LeaseAllowedCapabilities = append(f.LeaseAllowedCapabilities, CapBotUpdateSoul)
				f.Tool = soulTool
				return f
			},
			want: CallScopeDenied,
		},
		{
			name: "global home lease can invoke soul tool when granted",
			edit: func() MCPCallFacts {
				f := baseLease(RoleCoder)
				f.LeaseScopeKind = ScopeGlobalHome
				f.LeaseProjectID = ""
				f.LeaseThreadID = ""
				f.LeaseAllowedCapabilities = append(f.LeaseAllowedCapabilities, GlobalHomeCapabilities()...)
				f.Tool = soulTool
				return f
			},
			want: CallAllowed,
		},
		{
			name: "cross-thread request denied",
			edit: func() MCPCallFacts { f := baseLease(RoleCoder); f.Tool = todoUpdateTool; f.RequestedThreadID = "thread-2"; return f },
			want: CallScopeDenied,
		},
		{
			name: "cross-worktree request denied",
			edit: func() MCPCallFacts { f := baseLease(RoleCoder); f.Tool = todoUpdateTool; f.RequestedWorktreeID = "wt-2"; return f },
			want: CallScopeDenied,
		},
		{
			name: "reviewer denied notes write",
			edit: func() MCPCallFacts { f := baseLease(RoleReviewer); f.Tool = notesWriteTool; return f },
			want: CallCapabilityDenied,
		},
		{
			name: "reviewer allowed handover write",
			edit: func() MCPCallFacts { f := baseLease(RoleReviewer); f.Tool = handoverTool; return f },
			want: CallAllowed,
		},
		{
			name: "architect allowed notes write and handover, denied todo update",
			edit: func() MCPCallFacts { f := baseLease(RoleArchitect); f.Tool = todoUpdateTool; return f },
			want: CallCapabilityDenied,
		},
		{
			name: "assistant PR comment requires approval",
			edit: func() MCPCallFacts { f := baseLease(RoleAssistant); f.Tool = prCommentTool; return f },
			want: CallApprovalRequired,
		},
		{
			name: "conduit_request_approval is NOT self-gated behind approval_required",
			edit: func() MCPCallFacts {
				f := baseLease(RoleAssistant)
				f.LeaseApprovalRequiredCapabilities = append(f.LeaseApprovalRequiredCapabilities, CapApprovalRequest)
				f.Tool = reqApprovalTool
				return f
			},
			want: CallAllowed,
		},
		{
			name: "explicit deny overrides role allow",
			edit: func() MCPCallFacts {
				f := baseLease(RoleCoder)
				f.LeaseDeniedCapabilities = []Capability{CapNotesWrite}
				f.Tool = notesWriteTool
				return f
			},
			want: CallCapabilityDenied,
		},
		{
			name: "coder allowed todo update in own thread",
			edit: func() MCPCallFacts {
				f := baseLease(RoleCoder)
				f.Tool = todoUpdateTool
				f.RequestedProjectID = "proj-a"
				f.RequestedThreadID = "thread-1"
				return f
			},
			want: CallAllowed,
		},
		{
			name: "bot_self memory update allowed in project_thread for own project",
			edit: func() MCPCallFacts {
				f := baseLease(RoleCoder)
				f.Tool = botMemWriteTool
				f.RequestedProjectID = "proj-a"
				return f
			},
			want: CallAllowed,
		},
		{
			name: "bot_self memory update denied for another project",
			edit: func() MCPCallFacts {
				f := baseLease(RoleCoder)
				f.Tool = botMemWriteTool
				f.RequestedProjectID = "proj-b"
				return f
			},
			want: CallCrossProjectDenied,
		},
		{
			name: "bot_self memory update allowed in global_home when no project requested",
			edit: func() MCPCallFacts {
				f := baseLease(RoleCoder)
				f.LeaseScopeKind = ScopeGlobalHome
				f.LeaseProjectID = ""
				f.LeaseThreadID = ""
				f.Tool = botMemWriteTool
				return f
			},
			want: CallAllowed,
		},
		{
			name: "bot_self memory update blocked when untrusted repo denies CapBotMemoryWrite",
			edit: func() MCPCallFacts {
				f := baseLease(RoleCoder)
				f.LeaseDeniedCapabilities = []Capability{CapBotMemoryWrite}
				f.Tool = botMemWriteTool
				return f
			},
			want: CallCapabilityDenied,
		},
		{
			name: "assistant terminal exec hard-denied even if injected into allowed capabilities",
			edit: func() MCPCallFacts {
				f := baseLease(RoleAssistant)
				f.LeaseAllowedCapabilities = append(f.LeaseAllowedCapabilities, CapTerminalExec)
				f.Tool = ToolSpec{Name: "conduit_terminal_run", RequiredCapability: CapTerminalExec, Scope: ToolScopeProject}
				return f
			},
			want: CallCapabilityDenied,
		},
		{
			name: "assistant worktree delete requires approval",
			edit: func() MCPCallFacts {
				f := baseLease(RoleAssistant)
				f.Tool = ToolSpec{Name: ToolWorktreeDelete, RequiredCapability: CapWorktreeDelete, Scope: ToolScopeProject, RequiresApproval: true}
				return f
			},
			want: CallApprovalRequired,
		},
		{
			name: "assistant summarize thread allowed immediately",
			edit: func() MCPCallFacts {
				f := baseLease(RoleAssistant)
				f.Tool = ToolSpec{Name: ToolSummarizeThread, RequiredCapability: CapThreadSummarize, Scope: ToolScopeThread}
				return f
			},
			want: CallAllowed,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := DecideMCPCall(tc.edit())
			if got.Kind != tc.want {
				t.Fatalf("got %q (%s), want %q", got.Kind, got.Reason, tc.want)
			}
		})
	}
}

func TestDecideToolVisibility(t *testing.T) {
	askBot := ToolSpec{Name: ToolAskBot, RequiredCapability: CapCollabAskBot, Scope: ToolScopeThread}
	prMerge := ToolSpec{Name: ToolPRMerge, RequiredCapability: CapPRMerge, Scope: ToolScopeProject, Forbidden: true}

	if d := DecideToolVisibility(ToolVisibilityFacts{
		Tool:                     askBot,
		PortAvailable:            false,
		LeaseScopeKind:           ScopeProjectThread,
		LeaseProjectID:           "p1",
		LeaseThreadID:            "t1",
		LeaseAllowedCapabilities: []Capability{CapCollabAskBot},
	}); d.Kind != VisibilityHidden {
		t.Fatalf("nil port must hide tool, got %v", d)
	}

	if d := DecideToolVisibility(ToolVisibilityFacts{
		Tool:                     askBot,
		PortAvailable:            true,
		LeaseScopeKind:           ScopeProjectThread,
		LeaseProjectID:           "p1",
		LeaseThreadID:            "t1",
		LeaseAllowedCapabilities: []Capability{CapCollabAskBot},
	}); d.Kind != VisibilityShown {
		t.Fatalf("configured allowed tool must be shown, got %v", d)
	}

	if d := DecideToolVisibility(ToolVisibilityFacts{
		Tool:                     prMerge,
		PortAvailable:            true,
		LeaseScopeKind:           ScopeProjectThread,
		LeaseProjectID:           "p1",
		LeaseAllowedCapabilities: []Capability{CapPRMerge},
	}); d.Kind != VisibilityHidden {
		t.Fatalf("forbidden tool must always be hidden, got %v", d)
	}
}

func TestDecideSessionAuth(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	valid := SessionAuthFacts{
		LeaseFound:        true,
		LeaseRevoked:      false,
		Now:               now,
		LeaseExpiresAt:    now.Add(time.Minute),
		PeerUIDVerified:   true,
		PeerUIDMatches:    true,
		PeerPIDRequired:   true,
		PeerPIDAuthorized: true,
		ExpectedToken:     "secret-token-123",
		PresentedToken:    "secret-token-123",
		ActiveAuthConns:   0,
		MaxAuthConns:      4,
	}
	if d := DecideSessionAuth(valid); d.Kind != SessionAuthAllowed {
		t.Fatalf("valid auth rejected: %v", d)
	}

	badPID := valid
	badPID.PeerPIDAuthorized = false
	if d := DecideSessionAuth(badPID); d.Kind != SessionAuthPeerDenied {
		t.Fatalf("unauthorized peer PID should be denied, got %v", d)
	}

	badTok := valid
	badTok.PresentedToken = "wrong-token"
	if d := DecideSessionAuth(badTok); d.Kind != SessionAuthTokenMismatch {
		t.Fatalf("wrong token should be rejected, got %v", d)
	}

	full := valid
	full.ActiveAuthConns = 4
	if d := DecideSessionAuth(full); d.Kind != SessionAuthCapacityDenied {
		t.Fatalf("connection cap should deny 5th auth conn, got %v", d)
	}
}
