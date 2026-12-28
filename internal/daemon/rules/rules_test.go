package rules

import (
	"testing"
	"time"
)

func TestDecideLifecycleTransition(t *testing.T) {
	cases := []struct {
		name string
		from string
		to   string
		want LifecycleDecisionKind
	}{
		{"starting to running", "starting", "running", TransitionAllowed},
		{"starting to draining", "starting", "draining", TransitionAllowed},
		{"starting to stopped", "starting", "stopped", TransitionAllowed},
		{"running to draining", "running", "draining", TransitionAllowed},
		{"draining to draining is idempotent", "draining", "draining", TransitionIdempotent},
		{"draining to stopped", "draining", "stopped", TransitionAllowed},
		{"stopped to stopped is idempotent", "stopped", "stopped", TransitionIdempotent},
		{"stopped to draining is idempotent", "stopped", "draining", TransitionIdempotent},
		{"stopped to running rejected", "stopped", "running", TransitionRejected},
		{"running to starting rejected", "running", "starting", TransitionRejected},
		{"draining to running rejected", "draining", "running", TransitionRejected},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := DecideLifecycleTransition(tc.from, tc.to)
			if got.Kind != tc.want {
				t.Fatalf("DecideLifecycleTransition(%q, %q) = %q (%s), want %q", tc.from, tc.to, got.Kind, got.Reason, tc.want)
			}
			if got.Reason == "" {
				t.Fatalf("expected non-empty reason")
			}
		})
	}
}

func TestDecideCursorReplay(t *testing.T) {
	cases := []struct {
		name     string
		facts    CursorReplayFacts
		wantKind CursorReplayKind
		wantCode string
	}{
		{
			name:     "zero cursor starts live",
			facts:    CursorReplayFacts{CurrentInstanceID: "d-1", AfterCursor: 0, HeadCursor: 10, OldestCursor: 1, HasBufferedEvents: true},
			wantKind: ReplayStartLive,
		},
		{
			name:     "cursor equal to head starts live",
			facts:    CursorReplayFacts{CurrentInstanceID: "d-1", RequestedInstanceID: "d-1", AfterCursor: 10, HeadCursor: 10, OldestCursor: 5, HasBufferedEvents: true},
			wantKind: ReplayStartLive,
		},
		{
			name:     "cursor inside buffer replays",
			facts:    CursorReplayFacts{CurrentInstanceID: "d-1", RequestedInstanceID: "d-1", AfterCursor: 4, HeadCursor: 10, OldestCursor: 5, HasBufferedEvents: true},
			wantKind: ReplayFromBuffer,
		},
		{
			name:     "cursor right at oldest minus one replays full buffer",
			facts:    CursorReplayFacts{CurrentInstanceID: "d-1", AfterCursor: 10, HeadCursor: 15, OldestCursor: 11, HasBufferedEvents: true},
			wantKind: ReplayFromBuffer,
		},
		{
			name:     "cursor older than buffer requires resync",
			facts:    CursorReplayFacts{CurrentInstanceID: "d-1", AfterCursor: 3, HeadCursor: 10, OldestCursor: 5, HasBufferedEvents: true},
			wantKind: ReplayResyncRequired,
			wantCode: "cursor_expired",
		},
		{
			name:     "cursor ahead of head requires resync",
			facts:    CursorReplayFacts{CurrentInstanceID: "d-1", AfterCursor: 11, HeadCursor: 10, OldestCursor: 5, HasBufferedEvents: true},
			wantKind: ReplayResyncRequired,
			wantCode: "cursor_ahead_of_head",
		},
		{
			name:     "instance changed requires resync even if after=0",
			facts:    CursorReplayFacts{CurrentInstanceID: "d-2", RequestedInstanceID: "d-1", AfterCursor: 0, HeadCursor: 10, OldestCursor: 1, HasBufferedEvents: true},
			wantKind: ReplayResyncRequired,
			wantCode: "instance_changed",
		},
		{
			name:     "no buffered events with non-zero cursor behind head requires resync",
			facts:    CursorReplayFacts{CurrentInstanceID: "d-1", AfterCursor: 2, HeadCursor: 10, HasBufferedEvents: false},
			wantKind: ReplayResyncRequired,
			wantCode: "cursor_expired",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := DecideCursorReplay(tc.facts)
			if got.Kind != tc.wantKind {
				t.Fatalf("Kind = %q, want %q (reason: %s)", got.Kind, tc.wantKind, got.Reason)
			}
			if tc.wantCode != "" && got.ReasonCode != tc.wantCode {
				t.Fatalf("ReasonCode = %q, want %q", got.ReasonCode, tc.wantCode)
			}
			if got.Reason == "" {
				t.Fatalf("expected non-empty reason")
			}
		})
	}
}

func TestDecideBearerAuth(t *testing.T) {
	cases := []struct {
		name  string
		facts BearerAuthFacts
		want  AuthDecisionKind
	}{
		{"valid bearer", BearerAuthFacts{ExpectedToken: "secret-token", AuthorizationHeader: "Bearer secret-token"}, AuthAllowed},
		{"case insensitive bearer prefix", BearerAuthFacts{ExpectedToken: "secret-token", AuthorizationHeader: "bearer secret-token"}, AuthAllowed},
		{"missing header", BearerAuthFacts{ExpectedToken: "secret-token", AuthorizationHeader: ""}, AuthDenied},
		{"wrong scheme", BearerAuthFacts{ExpectedToken: "secret-token", AuthorizationHeader: "Basic secret-token"}, AuthDenied},
		{"wrong token", BearerAuthFacts{ExpectedToken: "secret-token", AuthorizationHeader: "Bearer wrong-token"}, AuthDenied},
		{"empty expected token", BearerAuthFacts{ExpectedToken: "", AuthorizationHeader: "Bearer anything"}, AuthDenied},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := DecideBearerAuth(tc.facts)
			if got.Kind != tc.want {
				t.Fatalf("Kind = %q, want %q (%s)", got.Kind, tc.want, got.Reason)
			}
		})
	}
}

func TestDecideTicketAuth(t *testing.T) {
	now := time.Date(2026, 12, 9, 20, 0, 0, 0, time.UTC)
	cases := []struct {
		name  string
		facts TicketAuthFacts
		want  AuthDecisionKind
	}{
		{"valid ticket", TicketAuthFacts{TicketProvided: true, Found: true, Now: now, ExpiresAt: now.Add(30 * time.Second)}, AuthAllowed},
		{"missing ticket", TicketAuthFacts{TicketProvided: false}, AuthDenied},
		{"unknown ticket", TicketAuthFacts{TicketProvided: true, Found: false}, AuthDenied},
		{"already used ticket", TicketAuthFacts{TicketProvided: true, Found: true, Used: true, Now: now, ExpiresAt: now.Add(30 * time.Second)}, AuthTicketUsed},
		{"expired ticket", TicketAuthFacts{TicketProvided: true, Found: true, Now: now.Add(time.Minute), ExpiresAt: now.Add(30 * time.Second)}, AuthTicketExpired},
		{"zero expiry rejected", TicketAuthFacts{TicketProvided: true, Found: true, Now: now}, AuthTicketExpired},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := DecideTicketAuth(tc.facts)
			if got.Kind != tc.want {
				t.Fatalf("Kind = %q, want %q (%s)", got.Kind, tc.want, got.Reason)
			}
		})
	}
}

func TestDecideListenAddress(t *testing.T) {
	cases := []struct {
		addr string
		want ListenDecisionKind
	}{
		{"127.0.0.1:0", ListenAllowed},
		{"127.0.0.1:8080", ListenAllowed},
		{"[::1]:0", ListenAllowed},
		{"localhost:0", ListenAllowed},
		{"0.0.0.0:8080", ListenRejected},
		{":8080", ListenRejected},
		{"[::]:8080", ListenRejected},
		{"192.168.1.10:8080", ListenRejected},
		{"example.com:8080", ListenRejected},
		{"", ListenRejected},
		{"127.0.0.1", ListenRejected},
	}
	for _, tc := range cases {
		t.Run(tc.addr, func(t *testing.T) {
			got := DecideListenAddress(tc.addr)
			if got.Kind != tc.want {
				t.Fatalf("DecideListenAddress(%q) = %q (%s), want %q", tc.addr, got.Kind, got.Reason, tc.want)
			}
		})
	}
}

func TestDecideShutdownOutcome(t *testing.T) {
	cases := []struct {
		name  string
		facts ShutdownFacts
		want  ShutdownDecisionKind
	}{
		{"clean", ShutdownFacts{}, ShutdownClean},
		{"pending processes", ShutdownFacts{PendingProcesses: 1}, ShutdownIncomplete},
		{"cleanup error", ShutdownFacts{CleanupFailed: true}, ShutdownIncomplete},
		{"http drain error", ShutdownFacts{HTTPDrainFailed: true}, ShutdownIncomplete},
		{"artifact error", ShutdownFacts{ArtifactFailed: true}, ShutdownIncomplete},
		{"lock release error", ShutdownFacts{LockFailed: true}, ShutdownIncomplete},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := DecideShutdownOutcome(tc.facts)
			if got.Kind != tc.want {
				t.Fatalf("Kind = %q, want %q (%s)", got.Kind, tc.want, got.Reason)
			}
		})
	}
}
