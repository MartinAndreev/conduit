// Package rules owns pure, deterministic policy rules for Conduit's durable
// approval cards and notification feed. It performs no I/O, acquires no locks,
// and imports no parent or infrastructure packages (owner -> rules).
package rules

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"

	mcprules "github.com/MartinAndreev/conduit/internal/mcp/rules"
)

// Domain byte bounds shared with Turso schema v6 CHECK constraints.
const (
	MaxIdentityBytes   = 256
	MaxSummaryBytes    = 4096
	MaxArgsJSONBytes   = 64 * 1024
	MaxResultJSONBytes = 64 * 1024
	MaxTitleBytes      = 512
	MaxBodyBytes       = 8 * 1024
	DefaultApprovalTTL = 15 * time.Minute
	MaxApprovalTTL     = 24 * time.Hour
)

// Status describes the durable lifecycle state of one approval card.
type Status string

const (
	StatusPending              Status = "pending"
	StatusExecuting            Status = "executing"
	StatusExecuted             Status = "executed"
	StatusFailed               Status = "failed"
	StatusConnectorUnavailable Status = "connector_unavailable"
	StatusDismissed            Status = "dismissed"
	StatusExpired              Status = "expired"
)

// Statuses returns all supported approval statuses in canonical order.
func Statuses() []Status {
	return []Status{
		StatusPending,
		StatusExecuting,
		StatusExecuted,
		StatusFailed,
		StatusConnectorUnavailable,
		StatusDismissed,
		StatusExpired,
	}
}

// ValidStatus reports whether s is a supported approval status.
func ValidStatus(s Status) bool {
	return slices.Contains(Statuses(), s)
}

// IsApprovedSide reports whether s represents an already-approved state where
// repeated Approve clicks must replay idempotently without re-executing.
func (s Status) IsApprovedSide() bool {
	switch s {
	case StatusExecuting, StatusExecuted, StatusFailed, StatusConnectorUnavailable:
		return true
	default:
		return false
	}
}

// ResolutionAction names a human decision on an approval card.
type ResolutionAction string

const (
	ActionApprove ResolutionAction = "approve"
	ActionDismiss ResolutionAction = "dismiss"
)

// ValidResolutionAction reports whether a is a supported resolution action.
func ValidResolutionAction(a ResolutionAction) bool {
	return a == ActionApprove || a == ActionDismiss
}

// NotificationKind classifies one durable user notification item.
type NotificationKind string

const (
	NotificationApprovalPending       NotificationKind = "approval_pending"
	NotificationApprovalResolved      NotificationKind = "approval_resolved"
	NotificationDeferredTaskTriggered NotificationKind = "deferred_task_triggered"
	NotificationDeferredTaskFailed    NotificationKind = "deferred_task_failed"
	NotificationThreadPaused          NotificationKind = "thread_paused"
)

// NotificationKinds returns all supported notification kinds in canonical order.
func NotificationKinds() []NotificationKind {
	return []NotificationKind{
		NotificationApprovalPending,
		NotificationApprovalResolved,
		NotificationDeferredTaskTriggered,
		NotificationDeferredTaskFailed,
		NotificationThreadPaused,
	}
}

// ValidNotificationKind reports whether k is a supported notification kind.
func ValidNotificationKind(k NotificationKind) bool {
	return slices.Contains(NotificationKinds(), k)
}

// NotificationSeverity classifies UI urgency for one notification item.
type NotificationSeverity string

const (
	SeverityInfo           NotificationSeverity = "info"
	SeverityWarning        NotificationSeverity = "warning"
	SeverityActionRequired NotificationSeverity = "action_required"
)

// NotificationSeverities returns all supported severities in canonical order.
func NotificationSeverities() []NotificationSeverity {
	return []NotificationSeverity{SeverityInfo, SeverityWarning, SeverityActionRequired}
}

// ValidNotificationSeverity reports whether s is a supported severity.
func ValidNotificationSeverity(s NotificationSeverity) bool {
	return slices.Contains(NotificationSeverities(), s)
}

// IsValidBindingHash reports whether h has the canonical "sha256:<64 hex>" shape.
func IsValidBindingHash(h string) bool {
	if len(h) != 71 || !strings.HasPrefix(h, "sha256:") {
		return false
	}
	for i := 7; i < len(h); i++ {
		c := h[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

// ComputeBindingHash computes the canonical approval binding digest matching
// internal/mcp.ComputeApprovalBindingHash.
func ComputeBindingHash(tool mcprules.ToolName, canonicalArgsJSON, projectID, threadID, botID string) string {
	h := sha256.New()
	writeField := func(label, value string) {
		fmt.Fprintf(h, "%s:%d:%s\n", label, len(value), value)
	}
	writeField("tool", string(tool))
	writeField("args", canonicalArgsJSON)
	writeField("project", projectID)
	writeField("thread", threadID)
	writeField("bot", botID)
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}
