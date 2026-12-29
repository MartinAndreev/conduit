package rules

import (
	"errors"
	"testing"

	"github.com/MartinAndreev/conduit/internal/plugins"
)

func TestDecideMergeAuthorizationEnforcesHumanOnlyInvariant(t *testing.T) {
	for _, actor := range []plugins.ActorType{plugins.ActorBot, plugins.ActorAutomation, ""} {
		err := DecideMergeAuthorization(plugins.MergePullRequestRequest{
			Repo:   "MartinAndreev/conduit",
			Number: 42,
			Method: "squash",
			Actor:  actor,
		})
		if !errors.Is(err, plugins.ErrHumanMergeRequired) {
			t.Fatalf("expected ErrHumanMergeRequired for actor=%q, got %v", actor, err)
		}
	}

	if err := DecideMergeAuthorization(plugins.MergePullRequestRequest{
		Repo:   "MartinAndreev/conduit",
		Number: 42,
		Method: "squash",
		Actor:  plugins.ActorHuman,
	}); err != nil {
		t.Fatalf("expected human merge allowed, got %v", err)
	}
}
