package kanban

import "testing"

func TestDecideCardWrite(t *testing.T) {
	t.Run("accepts valid create and normalizes defaults", func(t *testing.T) {
		dec := DecideCardWrite(WriteFacts{
			ProjectID: "proj-1",
			Title:     "Build Kanban swimlanes",
			Labels:    []string{" ui ", "ui", "feature"},
		})
		if dec.Kind != DecisionAllowed {
			t.Fatalf("expected allowed, got %+v", dec)
		}
		if dec.NormalizedStatus != StatusBacklog || dec.NormalizedPriority != 3 {
			t.Fatalf("unexpected defaults: %+v", dec)
		}
		if len(dec.NormalizedLabels) != 2 {
			t.Fatalf("expected deduplicated labels, got %+v", dec.NormalizedLabels)
		}
	})

	t.Run("rejects version conflict on update", func(t *testing.T) {
		dec := DecideCardWrite(WriteFacts{
			IsUpdate:        true,
			ExistingFound:   true,
			ExistingVersion: 3,
			ExpectedVersion: 2,
			ProjectID:       "proj-1",
			Title:           "Updated",
		})
		if dec.Kind != DecisionVersionConflict {
			t.Fatalf("expected version_conflict, got %+v", dec)
		}
	})

	t.Run("rejects unsafe external URL scheme", func(t *testing.T) {
		dec := DecideCardWrite(WriteFacts{
			ProjectID:   "proj-1",
			Title:       "Bad link",
			ExternalURL: "javascript:alert(1)",
		})
		if dec.Kind != DecisionInvalid || dec.Code != "invalid_external_url" {
			t.Fatalf("expected invalid_external_url, got %+v", dec)
		}
	})
}

func TestNormalizeExternalStatusAndMerge(t *testing.T) {
	if got := NormalizeExternalStatus("In Review", "started"); got != StatusInReview {
		t.Fatalf("expected in_review, got %q", got)
	}
	if got := NormalizeExternalStatus("Done", "completed"); got != StatusDone {
		t.Fatalf("expected done, got %q", got)
	}
	if got := NormalizeExternalStatus("In Progress", "started"); got != StatusInProgress {
		t.Fatalf("expected in_progress, got %q", got)
	}

	local := []BoardCard{
		{
			ID:               "card-1",
			ProjectID:        "proj-1",
			ProjectName:      "Conduit",
			Source:           SourceLocal,
			Key:              "LOCAL-1",
			Title:            "Old title",
			Status:           StatusBacklog,
			ExternalProvider: "linear",
			ExternalID:       "lin-16",
			LinkedThread:     &LinkedThreadSummary{ID: "thr-16", Title: "CON-16"},
			TodoProgress:     &TodoProgressSummary{Total: 4, Done: 2},
		},
	}
	merged := MergeExternalStories(local, []ExternalStoryInput{
		{
			Provider:    "linear",
			ID:          "lin-16",
			Key:         "CON-16",
			Title:       "Global Kanban Board",
			Status:      "In Review",
			StatusKind:  "started",
			Priority:    2,
			URL:         "https://linear.app/conduit/issue/CON-16",
			ProjectID:   "proj-1",
			ProjectName: "Conduit",
		},
		{
			Provider:    "linear",
			ID:          "lin-17",
			Key:         "CON-17",
			Title:       "GitHub PR Panel",
			Status:      "Backlog",
			StatusKind:  "backlog",
			ProjectID:   "proj-1",
			ProjectName: "Conduit",
		},
	})
	if len(merged) != 2 {
		t.Fatalf("expected 2 merged cards, got %d", len(merged))
	}
	if merged[0].Status != StatusInReview || merged[0].Key != "CON-16" || merged[0].LinkedThread == nil || merged[0].TodoProgress.Done != 2 {
		t.Fatalf("expected external status to win while keeping local thread/TODO overlay: %+v", merged[0])
	}
	if merged[1].Key != "CON-17" || merged[1].Source != "linear" {
		t.Fatalf("expected unlinked external story appended: %+v", merged[1])
	}
}
