package rules

import "testing"

func TestDecideSchemaMigration(t *testing.T) {
	for name, tc := range map[string]struct {
		facts    SchemaMigrationFacts
		want     SchemaMigrationKind
		wantFrom int
		wantTo   int
	}{
		"current v2":              {SchemaMigrationFacts{StoredVersion: "2", CurrentVersion: "2"}, SchemaMigrationCurrent, 2, 2},
		"current v3":              {SchemaMigrationFacts{StoredVersion: "3", CurrentVersion: "3"}, SchemaMigrationCurrent, 3, 3},
		"v1 to v2":                {SchemaMigrationFacts{StoredVersion: "1", CurrentVersion: "2"}, SchemaMigrationMigrate, 1, 2},
		"v1 to v3":                {SchemaMigrationFacts{StoredVersion: "1", CurrentVersion: "3"}, SchemaMigrationMigrate, 1, 3},
		"v2 to v3":                {SchemaMigrationFacts{StoredVersion: "2", CurrentVersion: "3"}, SchemaMigrationMigrate, 2, 3},
		"future v4":               {SchemaMigrationFacts{StoredVersion: "4", CurrentVersion: "3"}, SchemaMigrationFuture, 4, 3},
		"v1 build on v2":          {SchemaMigrationFacts{StoredVersion: "2", CurrentVersion: "1"}, SchemaMigrationFuture, 2, 1},
		"v2 build on v3":          {SchemaMigrationFacts{StoredVersion: "3", CurrentVersion: "2"}, SchemaMigrationFuture, 3, 2},
		"empty":                   {SchemaMigrationFacts{StoredVersion: "", CurrentVersion: "3"}, SchemaMigrationInvalid, 0, 0},
		"zero":                    {SchemaMigrationFacts{StoredVersion: "0", CurrentVersion: "3"}, SchemaMigrationInvalid, 0, 0},
		"negative":                {SchemaMigrationFacts{StoredVersion: "-1", CurrentVersion: "3"}, SchemaMigrationInvalid, 0, 0},
		"not canonical":           {SchemaMigrationFacts{StoredVersion: "01", CurrentVersion: "3"}, SchemaMigrationInvalid, 0, 0},
		"padded":                  {SchemaMigrationFacts{StoredVersion: " 1", CurrentVersion: "3"}, SchemaMigrationInvalid, 0, 0},
		"text":                    {SchemaMigrationFacts{StoredVersion: "two", CurrentVersion: "3"}, SchemaMigrationInvalid, 0, 0},
		"invalid build beats all": {SchemaMigrationFacts{StoredVersion: "9", CurrentVersion: "x"}, SchemaMigrationInvalid, 0, 0},
	} {
		t.Run(name, func(t *testing.T) {
			got := DecideSchemaMigration(tc.facts)
			if got.Kind != tc.want || got.FromVersion != tc.wantFrom || got.ToVersion != tc.wantTo || got.Reason == "" {
				t.Fatalf("decision = %#v, want kind=%s from=%d to=%d", got, tc.want, tc.wantFrom, tc.wantTo)
			}
		})
	}
}

func TestDecideMigrationRetry(t *testing.T) {
	for name, tc := range map[string]struct {
		facts MigrationRetryFacts
		want  MigrationRetryKind
	}{
		"busy":                       {MigrationRetryFacts{Busy: true, Attempts: 1}, MigrationRetry},
		"busy before bound":          {MigrationRetryFacts{Busy: true, Attempts: 2}, MigrationRetry},
		"busy at bound":              {MigrationRetryFacts{Busy: true, Attempts: 3}, MigrationRetryExhausted},
		"not busy":                   {MigrationRetryFacts{Attempts: 1}, MigrationRetryNotRetryable},
		"busy with failed cleanup":   {MigrationRetryFacts{Busy: true, CleanupFailed: true, Attempts: 1}, MigrationRetryNotRetryable},
		"cleanup beats cancellation": {MigrationRetryFacts{Busy: true, CleanupFailed: true, Cancelled: true, Attempts: 1}, MigrationRetryNotRetryable},
		"cleanup beats bound":        {MigrationRetryFacts{Busy: true, CleanupFailed: true, Attempts: 3}, MigrationRetryNotRetryable},
		"busy and cancelled":         {MigrationRetryFacts{Busy: true, Cancelled: true, Attempts: 1}, MigrationRetryCancelled},
		"cancellation beats bound":   {MigrationRetryFacts{Busy: true, Cancelled: true, Attempts: 3}, MigrationRetryCancelled},
		"cancelled without busy":     {MigrationRetryFacts{Cancelled: true, Attempts: 1}, MigrationRetryNotRetryable},
		"invalid attempt count":      {MigrationRetryFacts{Busy: true}, MigrationRetryNotRetryable},
	} {
		t.Run(name, func(t *testing.T) {
			got := DecideMigrationRetry(tc.facts)
			if got.Kind != tc.want || got.Reason == "" {
				t.Fatalf("decision = %#v, want %s", got, tc.want)
			}
		})
	}
}
