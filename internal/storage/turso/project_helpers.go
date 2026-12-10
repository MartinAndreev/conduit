package turso

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	jet "github.com/go-jet/jet/v2/sqlite"
)

// Project-state reader errors follow the same safety invariant as memory
// errors: they never carry stored IDs or text values.
var (
	ErrInvalidProjectStateTimestamp = errors.New("stored project state time is not a valid timestamp")
	ErrUndecodableProjectStateRow   = errors.New("stored project state row cannot be decoded")
)

// withImmediateWrite runs operation inside a BEGIN IMMEDIATE transaction on a
// pinned connection, rolling back explicitly on failure or failed COMMIT.
func withImmediateWrite(ctx context.Context, db *sql.DB, purpose string, operation func(*sql.Conn) error) error {
	return withMemoryWrite(ctx, db, purpose, operation)
}

// withReadSnapshot executes read inside a transaction that is always rolled
// back so multi-query reads observe one consistent state.
func withReadSnapshot(ctx context.Context, db *sql.DB, action string, read func(*sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("%s: begin read: %w", action, err)
	}
	if err := read(tx); err != nil {
		return errors.Join(fmt.Errorf("%s: %w", action, err), rollbackRead(tx))
	}
	if err := rollbackRead(tx); err != nil {
		return fmt.Errorf("%s: %w", action, err)
	}
	return nil
}

func optionalStringPtr(value string) *string {
	if value == "" {
		return nil
	}
	v := value
	return &v
}

func optionalTimePtr(value *time.Time) *string {
	if value == nil {
		return nil
	}
	formatted := formatStoredTime(*value)
	return &formatted
}

func parseProjectStateTime(raw, field string) (time.Time, error) {
	parsed, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return time.Time{}, fmt.Errorf("%s: %w", field, ErrInvalidProjectStateTimestamp)
	}
	return parsed.UTC(), nil
}

func parseOptionalProjectStateTime(raw sql.NullString, field string) (*time.Time, error) {
	if !raw.Valid {
		return nil, nil
	}
	parsed, err := parseProjectStateTime(raw.String, field)
	if err != nil {
		return nil, err
	}
	return &parsed, nil
}

func boolToInt64(v bool) int64 {
	if v {
		return 1
	}
	return 0
}

func selectProjections(p []jet.Projection) jet.SelectStatement {
	return jet.SELECT(p[0], p[1:]...)
}
