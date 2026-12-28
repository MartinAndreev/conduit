package rules

import (
	"crypto/subtle"
	"strings"
	"time"
)

type AuthDecisionKind string

const (
	AuthAllowed       AuthDecisionKind = "allowed"
	AuthDenied        AuthDecisionKind = "denied"
	AuthTicketExpired AuthDecisionKind = "ticket_expired"
	AuthTicketUsed    AuthDecisionKind = "ticket_used"
)

type AuthDecision struct {
	Kind   AuthDecisionKind
	Reason string
}

type BearerAuthFacts struct {
	ExpectedToken       string
	AuthorizationHeader string
}

// DecideBearerAuth validates an HTTP Authorization header against the daemon's
// per-instance bearer token using constant-time byte comparison.
func DecideBearerAuth(f BearerAuthFacts) AuthDecision {
	if f.ExpectedToken == "" {
		return AuthDecision{Kind: AuthDenied, Reason: "daemon auth token is unconfigured"}
	}
	header := strings.TrimSpace(f.AuthorizationHeader)
	if header == "" {
		return AuthDecision{Kind: AuthDenied, Reason: "missing authorization header"}
	}
	const prefix = "Bearer "
	if len(header) <= len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return AuthDecision{Kind: AuthDenied, Reason: "authorization header must use Bearer scheme"}
	}
	presented := strings.TrimSpace(header[len(prefix):])
	if subtle.ConstantTimeCompare([]byte(presented), []byte(f.ExpectedToken)) != 1 {
		return AuthDecision{Kind: AuthDenied, Reason: "bearer token does not match active daemon instance"}
	}
	return AuthDecision{Kind: AuthAllowed, Reason: "bearer token matches active daemon instance"}
}

type TicketAuthFacts struct {
	TicketProvided bool
	Found          bool
	Used           bool
	Now            time.Time
	ExpiresAt      time.Time
}

// DecideTicketAuth validates a single-use short-lived WebSocket ticket.
func DecideTicketAuth(f TicketAuthFacts) AuthDecision {
	if !f.TicketProvided {
		return AuthDecision{Kind: AuthDenied, Reason: "missing websocket ticket"}
	}
	if !f.Found {
		return AuthDecision{Kind: AuthDenied, Reason: "websocket ticket is unknown"}
	}
	if f.Used {
		return AuthDecision{Kind: AuthTicketUsed, Reason: "websocket ticket has already been consumed"}
	}
	if f.ExpiresAt.IsZero() || f.Now.After(f.ExpiresAt) {
		return AuthDecision{Kind: AuthTicketExpired, Reason: "websocket ticket has expired"}
	}
	return AuthDecision{Kind: AuthAllowed, Reason: "websocket ticket is valid for single use"}
}
