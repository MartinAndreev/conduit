package rules

import (
	"net"
	"strings"
)

type ListenDecisionKind string

const (
	ListenAllowed  ListenDecisionKind = "allowed"
	ListenRejected ListenDecisionKind = "rejected"
)

type ListenDecision struct {
	Kind   ListenDecisionKind
	Reason string
}

// DecideListenAddress enforces that the local HTTP/WS listener binds strictly
// to a loopback address (127.0.0.1, ::1, or localhost) in CON-2.
func DecideListenAddress(addr string) ListenDecision {
	trimmed := strings.TrimSpace(addr)
	if trimmed == "" {
		return ListenDecision{Kind: ListenRejected, Reason: "listen address must not be empty"}
	}
	host, port, err := net.SplitHostPort(trimmed)
	if err != nil {
		return ListenDecision{Kind: ListenRejected, Reason: "listen address must use host:port format"}
	}
	if port == "" {
		return ListenDecision{Kind: ListenRejected, Reason: "listen address must include a port (use 0 for ephemeral)"}
	}
	if host == "" {
		return ListenDecision{Kind: ListenRejected, Reason: "wildcard bind address is forbidden; use a loopback host such as 127.0.0.1:0"}
	}
	if strings.EqualFold(host, "localhost") {
		return ListenDecision{Kind: ListenAllowed, Reason: "localhost resolves to loopback"}
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return ListenDecision{Kind: ListenRejected, Reason: "non-IP non-localhost listen host is forbidden for local daemon transport"}
	}
	if !ip.IsLoopback() {
		return ListenDecision{Kind: ListenRejected, Reason: "non-loopback bind address is forbidden; remote listeners are disabled in local mode"}
	}
	return ListenDecision{Kind: ListenAllowed, Reason: "loopback IP address is permitted for local daemon transport"}
}
