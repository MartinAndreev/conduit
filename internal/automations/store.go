package automations

import (
	"context"
	"time"
)

// Store persists CON-20 event-driven automation rules, execution audit logs,
// and the global automations pause state in Turso.
type Store interface {
	UpsertRule(ctx context.Context, rule Rule) (Rule, error)
	GetRule(ctx context.Context, id string) (Rule, bool, error)
	ListRules(ctx context.Context, projectID string) ([]Rule, error)
	DeleteRule(ctx context.Context, id string) (bool, error)

	RecordExecution(ctx context.Context, exec Execution) (Execution, error)
	ListExecutions(ctx context.Context, ruleID string, limit int) ([]Execution, error)
	RecentRuleEntityStats(ctx context.Context, ruleID, entityKey string, since time.Time) (count int, lastAt *time.Time, err error)

	GetGlobalPaused(ctx context.Context) (bool, error)
	SetGlobalPaused(ctx context.Context, paused bool) error
}
