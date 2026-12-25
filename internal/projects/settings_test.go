package projects

import "testing"

func TestMatchProjectForExternalStory(t *testing.T) {
	all := map[string]ProjectSettings{
		"proj-conduit": {
			ProjectID: "proj-conduit",
			PMMappings: []PMMapping{
				{Provider: "linear", Team: "CON", ProjectKey: "Go Rewrite"},
			},
		},
		"proj-fakturirane": {
			ProjectID: "proj-fakturirane",
			PMMappings: []PMMapping{
				{Provider: "jira", Team: "DEVEURO, KOM"},
			},
		},
	}

	if pid, ok := MatchProjectForExternalStory(all, "linear", "CON", "Go Rewrite", "CON-30"); !ok || pid != "proj-conduit" {
		t.Fatalf("expected proj-conduit for Linear CON/Go Rewrite, got pid=%q ok=%v", pid, ok)
	}
	if pid, ok := MatchProjectForExternalStory(all, "jira", "KOM", "", "KOM-89"); !ok || pid != "proj-fakturirane" {
		t.Fatalf("expected proj-fakturirane for Jira KOM-89, got pid=%q ok=%v", pid, ok)
	}
	if pid, ok := MatchProjectForExternalStory(all, "jira", "DEVEURO", "", "DEVEURO-12"); !ok || pid != "proj-fakturirane" {
		t.Fatalf("expected proj-fakturirane for comma-separated Jira DEVEURO-12, got pid=%q ok=%v", pid, ok)
	}
	if pid, ok := MatchProjectForExternalStory(all, "linear", "OTHER", "Other Project", "OTH-1"); ok || pid != "" {
		t.Fatalf("expected unmapped story to return empty, got pid=%q ok=%v", pid, ok)
	}
	// Specific team+project mapping beats team-only mapping.
	all["proj-conduit-general"] = ProjectSettings{
		ProjectID:  "proj-conduit-general",
		PMMappings: []PMMapping{{Provider: "linear", Team: "CON"}},
	}
	if pid, ok := MatchProjectForExternalStory(all, "linear", "CON", "Go Rewrite", "CON-31"); !ok || pid != "proj-conduit" {
		t.Fatalf("expected specific team+project mapping to win, got pid=%q ok=%v", pid, ok)
	}
}
