package pminfra

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/plugins"
)

func TestLinearProviderContractLifecycle(t *testing.T) {
	ctx := context.Background()
	var currentStateName = "In Progress"
	var currentStateType = "started"
	var comments = []map[string]any{
		{
			"id":        "cmt-1",
			"body":      "Initial design note",
			"createdAt": "2026-12-20T10:00:00Z",
			"url":       "https://linear.app/conduit/issue/CON-18#comment-1",
			"user":      map[string]any{"name": "Martin"},
		},
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "lin_api_test_secret_123456" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"bad token"}`))
			return
		}
		var body struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode graphql: %v", err)
		}
		w.Header().Set("X-RateLimit-Remaining", "42")
		issueNode := map[string]any{
			"id":          "11111111-2222-3333-4444-555555555555",
			"identifier":  "CON-18",
			"title":       "Official PM provider plugins",
			"description": "Implement Linear, Spec Kit, Jira, and ClickUp",
			"priority":    2,
			"url":         "https://linear.app/conduit/issue/CON-18",
			"updatedAt":   "2026-12-24T10:00:00Z",
			"state":       map[string]any{"id": "st-2", "name": currentStateName, "type": currentStateType},
			"team":        map[string]any{"id": "team-1", "key": "CON", "name": "Conduit"},
			"assignee":    map[string]any{"name": "Martin"},
			"labels":      map[string]any{"nodes": []map[string]any{{"name": "Feature"}}},
		}

		switch {
		case strings.Contains(body.Query, "ConduitListIssues"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{"issues": map[string]any{"nodes": []any{issueNode}}},
			})
		case strings.Contains(body.Query, "ConduitGetIssue"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{"issue": issueNode},
			})
		case strings.Contains(body.Query, "ConduitListIssueComments"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"issue": map[string]any{
						"id":       "11111111-2222-3333-4444-555555555555",
						"comments": map[string]any{"nodes": comments},
					},
				},
			})
		case strings.Contains(body.Query, "ConduitAddComment"):
			text, _ := body.Variables["body"].(string)
			newCmt := map[string]any{
				"id":        "cmt-2",
				"body":      text,
				"createdAt": "2026-12-24T12:00:00Z",
				"url":       "https://linear.app/conduit/issue/CON-18#comment-2",
				"user":      map[string]any{"name": "Conduit Bot"},
			}
			comments = append(comments, newCmt)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"commentCreate": map[string]any{
						"success": true,
						"comment": newCmt,
					},
				},
			})
		case strings.Contains(body.Query, "ConduitIssueStates"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"issue": map[string]any{
						"id": "11111111-2222-3333-4444-555555555555",
						"team": map[string]any{
							"states": map[string]any{
								"nodes": []map[string]any{
									{"id": "st-1", "name": "Backlog", "type": "backlog"},
									{"id": "st-2", "name": "In Progress", "type": "started"},
									{"id": "st-3", "name": "In Review", "type": "started"},
									{"id": "st-4", "name": "Done", "type": "completed"},
								},
							},
						},
					},
				},
			})
		case strings.Contains(body.Query, "ConduitTransitionIssue"):
			if body.Variables["stateId"] != "st-3" {
				t.Fatalf("expected stateId st-3 for In Review, got %v", body.Variables["stateId"])
			}
			currentStateName = "In Review"
			currentStateType = "started"
			issueNode["state"] = map[string]any{"id": "st-3", "name": currentStateName, "type": currentStateType}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"issueUpdate": map[string]any{
						"success": true,
						"issue":   issueNode,
					},
				},
			})
		default:
			t.Fatalf("unexpected GraphQL query: %s", body.Query)
		}
	}))
	defer srv.Close()

	provider := NewLinearProvider(LinearOptions{
		Endpoint: srv.URL,
		ResolveToken: func(context.Context) (string, error) {
			return "lin_api_test_secret_123456", nil
		},
	})

	stories, err := provider.ListStories(ctx, plugins.StoryFilter{Team: "CON"})
	if err != nil {
		t.Fatalf("ListStories: %v", err)
	}
	if len(stories) != 1 || stories[0].Key != "CON-18" || stories[0].StatusKind != "in_progress" {
		t.Fatalf("unexpected stories: %+v", stories)
	}

	gotComments, err := provider.ListComments(ctx, "CON-18")
	if err != nil || len(gotComments) != 1 {
		t.Fatalf("ListComments: %v (%+v)", err, gotComments)
	}

	added, err := provider.AddComment(ctx, "CON-18", "Ready for QA verification")
	if err != nil || added.ID != "cmt-2" || added.Body != "Ready for QA verification" {
		t.Fatalf("AddComment: %v (%+v)", err, added)
	}

	moved, err := provider.TransitionStory(ctx, "CON-18", "in_review")
	if err != nil || moved.Status != "In Review" || moved.StatusKind != "in_review" {
		t.Fatalf("TransitionStory: %v (%+v)", err, moved)
	}

	rl := provider.RateLimitStatus()
	if rl.RemoteLeft == nil || *rl.RemoteLeft != 42 {
		t.Fatalf("expected remote remaining 42, got %+v", rl)
	}
}

func TestSpecKitProviderTasksProgressCommentsAndTraversalGuard(t *testing.T) {
	ctx := context.Background()
	repo := t.TempDir()
	specDir := filepath.Join(repo, "specs", "020-kanban-plugins")
	if err := os.MkdirAll(specDir, 0o755); err != nil {
		t.Fatal(err)
	}
	specMD := "# 020 — Kanban & Plugins\n\nUnified Story Viewer & PM providers.\n"
	tasksMD := "## Phase 1\n- [x] Build Linear adapter\n- [x] Build Spec Kit viewer\n- [ ] Build ClickUp rate guard\n- [~] Wire Story Viewer UI\n"
	if err := os.WriteFile(filepath.Join(specDir, "spec.md"), []byte(specMD), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(specDir, "tasks.md"), []byte(tasksMD), 0o644); err != nil {
		t.Fatal(err)
	}

	provider := NewSpecKitProvider(SpecKitOptions{DefaultRoot: repo})

	stories, err := provider.ListStories(ctx, plugins.StoryFilter{ProjectKey: repo})
	if err != nil {
		t.Fatalf("ListStories: %v", err)
	}
	if len(stories) != 1 {
		t.Fatalf("expected 1 spec story, got %d", len(stories))
	}
	st := stories[0]
	if st.Key != "SPEC-020" || st.StatusKind != "in_progress" {
		t.Fatalf("unexpected story key/status: %+v", st)
	}
	if st.Metadata["tasks_total"] != "4" || st.Metadata["tasks_done"] != "2" || st.Metadata["tasks_percent"] != "50" {
		t.Fatalf("unexpected tasks.md progress metadata: %+v", st.Metadata)
	}

	// Add inline comment and read back.
	cmt, err := provider.AddComment(ctx, repo+"::"+st.ID, "Looks solid, let's check task 3.")
	if err != nil {
		t.Fatalf("AddComment: %v", err)
	}
	if cmt.ID == "" || cmt.Body != "Looks solid, let's check task 3." {
		t.Fatalf("unexpected comment: %+v", cmt)
	}
	cmts, err := provider.ListComments(ctx, repo+"::"+st.ID)
	if err != nil || len(cmts) != 1 || cmts[0].Body != "Looks solid, let's check task 3." {
		t.Fatalf("ListComments: %v (%+v)", err, cmts)
	}

	// Toggle remaining tasks to done and verify progress reaches 100% -> Done!
	updated, err := provider.ToggleTask(ctx, repo+"::"+st.ID, 2, true)
	if err != nil {
		t.Fatalf("ToggleTask 2: %v", err)
	}
	updated, err = provider.ToggleTask(ctx, repo+"::"+st.ID, 3, true)
	if err != nil {
		t.Fatalf("ToggleTask 3: %v", err)
	}
	if updated.Metadata["tasks_done"] != "4" || updated.Metadata["tasks_percent"] != "100" || updated.StatusKind != "done" {
		t.Fatalf("expected 100%% done after toggling tasks, got %+v", updated)
	}

	// Explicit status transition overrides status cleanly.
	reviewed, err := provider.TransitionStory(ctx, repo+"::"+st.ID, "in_review")
	if err != nil || reviewed.StatusKind != "in_review" {
		t.Fatalf("TransitionStory: %v (%+v)", err, reviewed)
	}

	// Path traversal must be rejected.
	if _, err := provider.GetStory(ctx, repo+"::../../etc/passwd"); err == nil {
		t.Fatal("expected path traversal rejection")
	}
}

func TestJiraProviderContractAndADFExtraction(t *testing.T) {
	ctx := context.Background()
	var transitioned bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Basic ") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/rest/api/3/search/jql":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issues": []any{
					map[string]any{
						"id":  "10001",
						"key": "PROJ-42",
						"fields": map[string]any{
							"summary": "Add Jira ADF viewer",
							"description": map[string]any{
								"type": "doc",
								"content": []any{
									map[string]any{
										"type": "paragraph",
										"content": []any{
											map[string]any{"type": "text", "text": "Render Jira ADF cleanly."},
										},
									},
								},
							},
							"status": map[string]any{
								"name":           "In Progress",
								"statusCategory": map[string]any{"key": "indeterminate"},
							},
							"priority": map[string]any{"name": "High"},
							"assignee": map[string]any{"displayName": "Ada"},
							"labels":   []string{"backend"},
							"project":  map[string]any{"key": "PROJ"},
							"updated":  "2026-12-24T11:00:00Z",
						},
					},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/issue/PROJ-42/transitions":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"transitions": []any{
					map[string]any{
						"id":   "31",
						"name": "Done",
						"to": map[string]any{
							"name":           "Done",
							"statusCategory": map[string]any{"key": "done"},
						},
					},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/rest/api/3/issue/PROJ-42/transitions":
			transitioned = true
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/issue/PROJ-42":
			statusName := "In Progress"
			catKey := "indeterminate"
			if transitioned {
				statusName = "Done"
				catKey = "done"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":  "10001",
				"key": "PROJ-42",
				"fields": map[string]any{
					"summary": "Add Jira ADF viewer",
					"status": map[string]any{
						"name":           statusName,
						"statusCategory": map[string]any{"key": catKey},
					},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/rest/api/3/issue/PROJ-42/comment":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "jc-1",
				"body": map[string]any{
					"type": "doc",
					"content": []any{
						map[string]any{
							"type":    "paragraph",
							"content": []any{map[string]any{"type": "text", "text": "Comment posted from Conduit"}},
						},
					},
				},
				"created": "2026-12-24T11:30:00Z",
				"author":  map[string]any{"displayName": "Ada"},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	provider := NewJiraProvider(JiraOptions{
		BaseURL: srv.URL,
		ResolveCredential: func(context.Context) (JiraCredential, error) {
			return JiraCredential{BaseURL: srv.URL, Email: "ada@example.com", Token: "ATATT3x_fake_jira_secret"}, nil
		},
	})

	stories, err := provider.ListStories(ctx, plugins.StoryFilter{})
	if err != nil || len(stories) != 1 {
		t.Fatalf("Jira ListStories: %v (%+v)", err, stories)
	}
	if stories[0].Description != "Render Jira ADF cleanly." || stories[0].Priority != 2 {
		t.Fatalf("unexpected Jira story: %+v", stories[0])
	}

	cmt, err := provider.AddComment(ctx, "PROJ-42", "Comment posted from Conduit")
	if err != nil || cmt.Body != "Comment posted from Conduit" {
		t.Fatalf("Jira AddComment: %v (%+v)", err, cmt)
	}

	moved, err := provider.TransitionStory(ctx, "PROJ-42", "done")
	if err != nil || moved.StatusKind != "done" {
		t.Fatalf("Jira TransitionStory: %v (%+v)", err, moved)
	}

	// Non-loopback plain HTTP must be rejected to prevent plaintext credential leakage / SSRF.
	if _, err := validateHTTPSOrLoopback("http://jira.internal.example"); err == nil {
		t.Fatal("expected non-loopback http URL to be rejected")
	}
}

func TestClickUpProviderRateLimitGuardAndCaching(t *testing.T) {
	ctx := context.Background()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/team":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"teams": []any{map[string]any{"id": "team-9"}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/team/team-9/task":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tasks": []any{
					map[string]any{
						"id":          "abc123",
						"custom_id":   "CU-9",
						"name":        "Protect ClickUp daily quota",
						"description": "Free tier caps at 100 calls/day",
						"url":         "https://app.clickup.com/t/abc123",
						"status":      map[string]any{"status": "in progress", "type": "custom"},
					},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/task/abc123/comment":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "901", "date": "1735036800000"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	provider := NewClickUpProvider(ClickUpOptions{
		BaseURL: srv.URL,
		ResolveToken: func(context.Context) (string, error) {
			return "pk_12345_secret_token", nil
		},
		RateLimiter: NewRateLimiter(RateLimiterConfig{
			Provider:    "clickup",
			WindowLimit: 10,
			Window:      time.Minute,
			DailyLimit:  3,
			Now:         func() time.Time { return now },
		}),
		CacheTTL: 30 * time.Second,
		Now:      func() time.Time { return now },
	})

	// First ListStories makes 2 calls (/team + /team/team-9/task).
	stories, err := provider.ListStories(ctx, plugins.StoryFilter{})
	if err != nil || len(stories) != 1 || stories[0].Key != "CU-9" {
		t.Fatalf("ClickUp ListStories: %v (%+v)", err, stories)
	}
	if calls.Load() != 2 {
		t.Fatalf("expected 2 HTTP calls, got %d", calls.Load())
	}

	// Second ListStories within TTL hits read cache (0 extra calls).
	_, err = provider.ListStories(ctx, plugins.StoryFilter{})
	if err != nil || calls.Load() != 2 {
		t.Fatalf("expected cache hit with 2 total calls, got err=%v calls=%d", err, calls.Load())
	}

	// Write consumes 3rd daily budget slot and invalidates cache.
	if _, err := provider.AddComment(ctx, "abc123", "Budget check"); err != nil {
		t.Fatalf("ClickUp AddComment: %v", err)
	}

	// 4th outbound call must fail closed with ErrRateLimited before hitting network!
	_, err = provider.ListStories(ctx, plugins.StoryFilter{})
	if !errors.Is(err, ErrRateLimited) {
		t.Fatalf("expected ErrRateLimited once daily budget reached, got %v", err)
	}
	if calls.Load() != 3 {
		t.Fatalf("rate limiter must block before network; expected 3 calls, got %d", calls.Load())
	}
}
