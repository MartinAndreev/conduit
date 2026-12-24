package schedules

import (
	"context"
	"time"
)

// Store is the durable persistence port for scheduled tasks and run history (Turso v9).
type Store interface {
	CreateSchedule(ctx context.Context, task ScheduledTask) (ScheduledTask, error)
	GetSchedule(ctx context.Context, id string) (ScheduledTask, error)
	ListSchedules(ctx context.Context, filter ScheduleFilter) ([]ScheduledTask, error)
	UpdateSchedule(ctx context.Context, task ScheduledTask, expectedVersion int64) (ScheduledTask, error)
	DeleteSchedule(ctx context.Context, id string) error

	CreateRun(ctx context.Context, run ScheduleRun) (ScheduleRun, error)
	FinishRun(ctx context.Context, run ScheduleRun) (ScheduleRun, error)
	ListRuns(ctx context.Context, filter RunFilter) ([]ScheduleRun, error)

	// RecordHeartbeat persists the scheduler's last observed wall-clock tick so
	// wake/restart detection knows accurately how long the daemon was asleep.
	ReadLastHeartbeat(ctx context.Context) (time.Time, bool, error)
	WriteLastHeartbeat(ctx context.Context, ts time.Time) error
}
