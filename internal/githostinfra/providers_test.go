package githostinfra

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/plugins"
)

func TestParseRemoteURL(t *testing.T) {
	cases := []struct {
		raw      string
		wantOK   bool
		provider string
		repo     string
	}{
		{"git@github.com:MartinAndreev/conduit.git", true, "github", "MartinAndreev/conduit"},
		{"https://github.com/MartinAndreev/conduit.git", true, "github", "MartinAndreev/conduit"},
		{"https://user:supersecret@github.com/MartinAndreev/conduit.git", true, "github", "MartinAndreev/conduit"},
		{"https://github.company.internal/team/service", false, "", ""},
		{"git@gitlab.com:acme/platform/backend.git", true, "gitlab", "acme/platform/backend"},
		{"https://gitlab.example.org/org/sub/app.git", false, "", ""},
		{"https://bitbucket.org/org/repo.git", false, "", ""},
		{"", false, "", ""},
	}
	for _, tc := range cases {
		got, ok := ParseRemoteURL(tc.raw)
		if ok != tc.wantOK {
			t.Fatalf("ParseRemoteURL(%q) ok=%v want=%v", tc.raw, ok, tc.wantOK)
		}
		if !tc.wantOK {
			continue
		}
		if got.ProviderName != tc.provider || got.Repo != tc.repo {
			t.Fatalf("ParseRemoteURL(%q) = %+v, want provider=%s repo=%s", tc.raw, got, tc.provider, tc.repo)
		}
		if strings.Contains(got.RemoteURL, "supersecret") {
			t.Fatalf("ParseRemoteURL leaked credential in RemoteURL: %q", got.RemoteURL)
		}
	}
	if safe := sanitizeRemoteURL("https://alice:topsecret@bitbucket.org/org/repo.git?token=abc#frag"); strings.Contains(safe, "topsecret") || strings.Contains(safe, "token=abc") {
		t.Fatalf("sanitizeRemoteURL leaked sensitive info: %q", safe)
	}
}

func TestGitHubProviderStatesCommentsCILogsAndHumanOnlyMerge(t *testing.T) {
	var mergeHits atomic.Int32
	now := time.Now().UTC().Truncate(time.Second)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer gh_test_token" {
			http.Error(w, `{"message":"bad credentials"}`, http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/pulls":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"id": 101, "number": 11, "title": "Open PR", "state": "open", "draft": false,
					"html_url": "https://github.com/acme/app/pull/11",
					"user":     map[string]any{"login": "martin"},
					"head":     map[string]any{"ref": "feat/open", "sha": "aaa111"},
					"base":     map[string]any{"ref": "main"},
					"updated_at": now,
				},
				{
					"id": 102, "number": 12, "title": "Draft PR", "state": "open", "draft": true,
					"html_url": "https://github.com/acme/app/pull/12",
					"user":     map[string]any{"login": "martin"},
					"head":     map[string]any{"ref": "feat/draft", "sha": "bbb222"},
					"base":     map[string]any{"ref": "main"},
					"updated_at": now,
				},
			})

		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/pulls/13":
			// Conflict + failed CI state
			mergeable := false
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 103, "number": 13, "title": "Conflicting PR", "state": "open", "draft": false,
				"mergeable": mergeable, "mergeable_state": "dirty",
				"html_url": "https://github.com/acme/app/pull/13",
				"user":     map[string]any{"login": "martin"},
				"head":     map[string]any{"ref": "feat/conflict", "sha": "ccc333"},
				"base":     map[string]any{"ref": "main"},
			})

		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/pulls/14":
			// Merged state
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 104, "number": 14, "title": "Merged PR", "state": "closed", "merged": true,
				"merged_at": now,
				"html_url":  "https://github.com/acme/app/pull/14",
				"user":      map[string]any{"login": "martin"},
				"head":      map[string]any{"ref": "feat/done", "sha": "ddd444"},
				"base":      map[string]any{"ref": "main"},
			})

		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/commits/ccc333/check-runs":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"check_runs": []map[string]any{
					{"id": 9001, "name": "Go Tests", "status": "completed", "conclusion": "failure", "html_url": "https://github.com/acme/app/runs/9001"},
					{"id": 9002, "name": "Frontend", "status": "completed", "conclusion": "success", "html_url": "https://github.com/acme/app/runs/9002"},
				},
			})

		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/commits/ccc333/status":
			_ = json.NewEncoder(w).Encode(map[string]any{"state": "failure", "statuses": []any{}})

		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/commits/ddd444/check-runs":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"check_runs": []map[string]any{
					{"id": 9003, "name": "Verify", "status": "completed", "conclusion": "success"},
				},
			})

		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/commits/ddd444/status":
			_ = json.NewEncoder(w).Encode(map[string]any{"state": "success", "statuses": []any{}})

		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/actions/jobs/9001/logs":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("FAIL TestAuth: expected 200\nAuthorization: Bearer ghp_1234567890abcdefghijklmnop1234567890\n"))

		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/pulls/13/comments":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"id": 501, "path": "internal/auth.go", "line": 42,
					"body": "Please add nil check here", "html_url": "https://github.com/acme/app/pull/13#discussion_r501",
					"user": map[string]any{"login": "reviewer"}, "created_at": now.Add(-time.Minute),
				},
			})

		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/issues/13/comments":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"id": 601, "body": "Looks good overall", "html_url": "https://github.com/acme/app/pull/13#issuecomment-601",
					"user": map[string]any{"login": "lead"}, "created_at": now,
				},
			})

		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/app/pulls/13/comments/501/replies":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 502, "in_reply_to_id": 501, "path": "internal/auth.go", "line": 42,
				"body": body["body"], "user": map[string]any{"login": "martin"}, "created_at": now,
			})

		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/app/pulls":
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 105, "number": 15, "title": req["title"], "body": req["body"],
				"state": "open", "draft": req["draft"],
				"head": map[string]any{"ref": req["head"], "sha": "eee555"},
				"base": map[string]any{"ref": req["base"]},
				"html_url": "https://github.com/acme/app/pull/15",
				"user":     map[string]any{"login": "martin"},
			})

		case r.Method == http.MethodPatch && r.URL.Path == "/repos/acme/app/pulls/15":
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 105, "number": 15, "title": req["title"], "body": req["body"],
				"state": "open", "draft": false,
				"head": map[string]any{"ref": "feat/new", "sha": "eee555"},
				"base": map[string]any{"ref": "main"},
				"html_url": "https://github.com/acme/app/pull/15",
				"user":     map[string]any{"login": "martin"},
			})

		case r.Method == http.MethodPut && r.URL.Path == "/repos/acme/app/pulls/11/merge":
			mergeHits.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"merged": true, "sha": "merge123", "message": "Pull Request successfully merged",
			})

		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	gh := NewGitHubProvider(ProviderOptions{
		BaseURL:      srv.URL,
		HTTPClient:   srv.Client(),
		ResolveToken: func(context.Context) (string, error) { return "gh_test_token", nil },
	})
	ctx := context.Background()

	// Open & Draft states
	prs, err := gh.ListPullRequests(ctx, plugins.PullRequestFilter{Repo: "acme/app"})
	if err != nil || len(prs) != 2 {
		t.Fatalf("ListPullRequests err=%v len=%d", err, len(prs))
	}
	if prs[0].State != "open" || prs[0].Draft {
		t.Fatalf("expected open PR, got %+v", prs[0])
	}
	if prs[1].State != "draft" || !prs[1].Draft {
		t.Fatalf("expected draft PR, got %+v", prs[1])
	}

	// Conflict + Failed CI + Redacted CI log excerpt
	conflictPR, err := gh.GetPullRequest(ctx, "acme/app", 13)
	if err != nil {
		t.Fatalf("GetPullRequest(13) err=%v", err)
	}
	if !conflictPR.HasConflicts || conflictPR.CIState != "failing" {
		t.Fatalf("expected conflict + failing CI, got %+v", conflictPR)
	}
	ci, err := gh.GetCIStatus(ctx, "acme/app", "ccc333")
	if err != nil || ci.Overall != "failing" || len(ci.Checks) != 2 {
		t.Fatalf("GetCIStatus err=%v ci=%+v", err, ci)
	}
	if !strings.Contains(ci.Checks[0].LogExcerpt, "FAIL TestAuth") {
		t.Fatalf("expected failure log excerpt, got %q", ci.Checks[0].LogExcerpt)
	}
	if strings.Contains(ci.Checks[0].LogExcerpt, "ghp_1234567890") {
		t.Fatalf("expected GitHub secret to be redacted from CI log, got %q", ci.Checks[0].LogExcerpt)
	}

	// Merged state
	mergedPR, err := gh.GetPullRequest(ctx, "acme/app", 14)
	if err != nil || mergedPR.State != "merged" || mergedPR.CIState != "passing" {
		t.Fatalf("expected merged+passing PR, got err=%v pr=%+v", err, mergedPR)
	}

	// Comments + inline reply
	comments, err := gh.ListReviewComments(ctx, "acme/app", 13)
	if err != nil || len(comments) != 2 {
		t.Fatalf("ListReviewComments err=%v len=%d", err, len(comments))
	}
	if comments[0].Path != "internal/auth.go" || comments[0].Line != 42 {
		t.Fatalf("expected inline comment metadata, got %+v", comments[0])
	}
	reply, err := gh.ReplyReviewComment(ctx, "acme/app", 13, comments[0].ID, "Fixed in latest commit")
	if err != nil || reply.Body != "Fixed in latest commit" {
		t.Fatalf("ReplyReviewComment err=%v reply=%+v", err, reply)
	}

	// Create Draft PR + Update PR
	created, err := gh.CreatePullRequest(ctx, plugins.CreatePullRequestRequest{
		Repo: "acme/app", Title: "WIP Feature", Body: "desc", HeadBranch: "feat/new", BaseBranch: "main", Draft: true,
	})
	if err != nil || created.Number != 15 || !created.Draft || created.State != "draft" {
		t.Fatalf("CreatePullRequest err=%v pr=%+v", err, created)
	}
	ready := false
	updated, err := gh.UpdatePullRequest(ctx, plugins.UpdatePullRequestRequest{
		Repo: "acme/app", Number: 15, Title: "Ready Feature", Draft: &ready,
	})
	if err != nil || updated.Title != "Ready Feature" || updated.Draft {
		t.Fatalf("UpdatePullRequest err=%v pr=%+v", err, updated)
	}

	// Human-only Merge enforcement: bot/automation/empty MUST fail BEFORE any HTTP call!
	for _, actor := range []plugins.ActorType{plugins.ActorBot, plugins.ActorAutomation, ""} {
		_, merr := gh.MergePullRequest(ctx, plugins.MergePullRequestRequest{
			Repo: "acme/app", Number: 11, Method: "squash", Actor: actor,
		})
		if !errors.Is(merr, plugins.ErrHumanMergeRequired) {
			t.Fatalf("actor=%q expected ErrHumanMergeRequired, got %v", actor, merr)
		}
	}
	if mergeHits.Load() != 0 {
		t.Fatalf("non-human merge touched GitHub API %d times", mergeHits.Load())
	}

	// Explicit human merge succeeds
	res, err := gh.MergePullRequest(ctx, plugins.MergePullRequestRequest{
		Repo: "acme/app", Number: 11, Method: "squash", Actor: plugins.ActorHuman, ActorID: "martin",
	})
	if err != nil || !res.Merged || res.SHA != "merge123" || mergeHits.Load() != 1 {
		t.Fatalf("human merge failed: err=%v res=%+v hits=%d", err, res, mergeHits.Load())
	}
}

func TestGitLabProviderStatesCommentsCILogsAndHumanOnlyMerge(t *testing.T) {
	var mergeHits atomic.Int32
	now := time.Now().UTC().Truncate(time.Second)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("PRIVATE-TOKEN") != "gl_test_token" {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		rawPath := r.URL.EscapedPath()
		switch {
		case r.Method == http.MethodGet && rawPath == "/projects/acme%2Fapp/merge_requests":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"id": 201, "iid": 21, "title": "Open MR", "state": "opened", "draft": false,
					"source_branch": "feat/open", "target_branch": "main", "sha": "1111111111111111111111111111111111111111",
					"web_url": "https://gitlab.com/acme/app/-/merge_requests/21",
					"author":  map[string]any{"username": "martin"},
				},
				{
					"id": 202, "iid": 22, "title": "Draft: WIP MR", "state": "opened", "draft": true,
					"source_branch": "feat/draft", "target_branch": "main", "sha": "2222222222222222222222222222222222222222",
					"web_url": "https://gitlab.com/acme/app/-/merge_requests/22",
					"author":  map[string]any{"username": "martin"},
				},
			})

		case r.Method == http.MethodGet && rawPath == "/projects/acme%2Fapp/merge_requests/23":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 203, "iid": 23, "title": "Conflicting MR", "state": "opened", "draft": false,
				"has_conflicts": true, "detailed_merge_status": "conflict",
				"source_branch": "feat/conflict", "target_branch": "main",
				"sha":           "3333333333333333333333333333333333333333",
				"web_url":       "https://gitlab.com/acme/app/-/merge_requests/23",
				"author":        map[string]any{"username": "martin"},
				"head_pipeline": map[string]any{"id": 77, "status": "failed"},
			})

		case r.Method == http.MethodGet && rawPath == "/projects/acme%2Fapp/merge_requests/24":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 204, "iid": 24, "title": "Merged MR", "state": "merged",
				"source_branch": "feat/done", "target_branch": "main",
				"web_url":       "https://gitlab.com/acme/app/-/merge_requests/24",
				"author":        map[string]any{"username": "martin"},
				"head_pipeline": map[string]any{"id": 78, "status": "success"},
			})

		case r.Method == http.MethodGet && rawPath == "/projects/acme%2Fapp/pipelines":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": 77, "status": "failed", "web_url": "https://gitlab.com/acme/app/-/pipelines/77"},
			})

		case r.Method == http.MethodGet && rawPath == "/projects/acme%2Fapp/pipelines/77/jobs":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": 8801, "name": "unit_tests", "status": "failed", "web_url": "https://gitlab.com/acme/app/-/jobs/8801"},
				{"id": 8802, "name": "lint", "status": "success", "web_url": "https://gitlab.com/acme/app/-/jobs/8802"},
			})

		case r.Method == http.MethodGet && rawPath == "/projects/acme%2Fapp/jobs/8801/trace":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("ERROR: TestPipeline failed\nGITLAB_TOKEN=glpat-secretsecret1234567890\n"))

		case r.Method == http.MethodGet && rawPath == "/projects/acme%2Fapp/merge_requests/23/discussions":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"id": "disc_abc",
					"notes": []map[string]any{
						{"id": 1, "system": true, "body": "added 1 commit", "author": map[string]any{"username": "bot"}, "created_at": now.Add(-2 * time.Minute)},
						{
							"id": 2, "system": false, "body": "Extract helper function",
							"author": map[string]any{"username": "reviewer"},
							"position": map[string]any{"new_path": "pkg/service.go", "new_line": 88},
							"created_at": now,
						},
					},
				},
			})

		case r.Method == http.MethodPost && rawPath == "/projects/acme%2Fapp/merge_requests/23/discussions/disc_abc/notes":
			var req map[string]string
			_ = json.NewDecoder(r.Body).Decode(&req)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 3, "body": req["body"], "author": map[string]any{"username": "martin"}, "created_at": now,
			})

		case r.Method == http.MethodPost && rawPath == "/projects/acme%2Fapp/merge_requests":
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 205, "iid": 25, "title": req["title"], "description": req["description"],
				"state": "opened", "draft": strings.HasPrefix(req["title"].(string), "Draft:"),
				"source_branch": req["source_branch"], "target_branch": req["target_branch"],
				"web_url": "https://gitlab.com/acme/app/-/merge_requests/25",
				"author":  map[string]any{"username": "martin"},
			})

		case r.Method == http.MethodPut && rawPath == "/projects/acme%2Fapp/merge_requests/21/merge":
			mergeHits.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 201, "iid": 21, "state": "merged", "squash_commit_sha": "glmerge999",
			})

		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	gl := NewGitLabProvider(ProviderOptions{
		BaseURL:      srv.URL,
		HTTPClient:   srv.Client(),
		ResolveToken: func(context.Context) (string, error) { return "gl_test_token", nil },
	})
	ctx := context.Background()

	// Open & Draft
	mrs, err := gl.ListPullRequests(ctx, plugins.PullRequestFilter{Repo: "acme/app"})
	if err != nil || len(mrs) != 2 {
		t.Fatalf("ListPullRequests err=%v len=%d", err, len(mrs))
	}
	if mrs[0].State != "open" || mrs[1].State != "draft" || !mrs[1].Draft {
		t.Fatalf("unexpected open/draft states: %+v", mrs)
	}

	// Conflict + Failed CI + trace log
	conflictMR, err := gl.GetPullRequest(ctx, "acme/app", 23)
	if err != nil || !conflictMR.HasConflicts || conflictMR.CIState != "failing" {
		t.Fatalf("expected conflict+failing MR, got err=%v mr=%+v", err, conflictMR)
	}
	ci, err := gl.GetCIStatus(ctx, "acme/app", conflictMR.HeadSHA)
	if err != nil || ci.Overall != "failing" || len(ci.Checks) != 2 {
		t.Fatalf("GetCIStatus err=%v ci=%+v", err, ci)
	}
	if !strings.Contains(ci.Checks[0].LogExcerpt, "TestPipeline failed") {
		t.Fatalf("expected job trace excerpt, got %q", ci.Checks[0].LogExcerpt)
	}
	if strings.Contains(ci.Checks[0].LogExcerpt, "glpat-secretsecret") {
		t.Fatalf("expected GitLab token to be redacted, got %q", ci.Checks[0].LogExcerpt)
	}

	// Merged
	mergedMR, err := gl.GetPullRequest(ctx, "acme/app", 24)
	if err != nil || mergedMR.State != "merged" || mergedMR.CIState != "passing" {
		t.Fatalf("expected merged+passing MR, got err=%v mr=%+v", err, mergedMR)
	}

	// Discussions filter system notes + reply
	comments, err := gl.ListReviewComments(ctx, "acme/app", 23)
	if err != nil || len(comments) != 1 || comments[0].Path != "pkg/service.go" || comments[0].Line != 88 {
		t.Fatalf("ListReviewComments err=%v comments=%+v", err, comments)
	}
	reply, err := gl.ReplyReviewComment(ctx, "acme/app", 23, comments[0].DiscussionID, "Done!")
	if err != nil || reply.Body != "Done!" {
		t.Fatalf("ReplyReviewComment err=%v reply=%+v", err, reply)
	}

	// Create Draft MR
	created, err := gl.CreatePullRequest(ctx, plugins.CreatePullRequestRequest{
		Repo: "acme/app", Title: "Add API", Body: "notes", HeadBranch: "feat/api", BaseBranch: "main", Draft: true,
	})
	if err != nil || created.Number != 25 || !created.Draft || !strings.HasPrefix(created.Title, "Draft:") {
		t.Fatalf("CreatePullRequest err=%v mr=%+v", err, created)
	}

	// Human-only merge enforcement
	for _, actor := range []plugins.ActorType{plugins.ActorBot, plugins.ActorAutomation, ""} {
		_, merr := gl.MergePullRequest(ctx, plugins.MergePullRequestRequest{
			Repo: "acme/app", Number: 21, Method: "squash", Actor: actor,
		})
		if !errors.Is(merr, plugins.ErrHumanMergeRequired) {
			t.Fatalf("actor=%q expected ErrHumanMergeRequired, got %v", actor, merr)
		}
	}
	if mergeHits.Load() != 0 {
		t.Fatalf("non-human merge hit GitLab API %d times", mergeHits.Load())
	}

	res, err := gl.MergePullRequest(ctx, plugins.MergePullRequestRequest{
		Repo: "acme/app", Number: 21, Method: "squash", Actor: plugins.ActorHuman, ActorID: "martin",
	})
	if err != nil || !res.Merged || res.SHA != "glmerge999" || mergeHits.Load() != 1 {
		t.Fatalf("human merge failed: err=%v res=%+v hits=%d", err, res, mergeHits.Load())
	}
}

func TestBoundaryRedactionEmptyBodyClearingAndGitLabFailedPipelinePagination(t *testing.T) {
	// 1. Secret straddling the 4096-byte tail boundary must be redacted BEFORE truncation.
	secretVal := "s3cr3tValueThatMustNeverLeak987654"
	boundaryLog := "API_KEY=" + secretVal + "\n" + strings.Repeat("x", maxCILogExcerptBytes-10)
	excerpt := redactThenTail(nil, boundaryLog, maxCILogExcerptBytes)
	if strings.Contains(excerpt, secretVal) {
		t.Fatalf("secret leaked across tail truncation boundary: %q", excerpt[:min(120, len(excerpt))])
	}

	// 2. Clearing PR description sends explicit empty body/description to GitHub & GitLab.
	var ghGotBodyKey, glGotDescKey bool
	var ghGotBodyVal, glGotDescVal string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPatch && r.URL.Path == "/repos/acme/app/pulls/15":
			var payload map[string]any
			_ = json.NewDecoder(r.Body).Decode(&payload)
			if v, ok := payload["body"]; ok {
				ghGotBodyKey = true
				ghGotBodyVal, _ = v.(string)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 15, "number": 15, "title": "Updated", "body": "", "state": "open",
				"head": map[string]any{"ref": "feat/x"}, "base": map[string]any{"ref": "main"},
			})
		case r.Method == http.MethodPut && r.URL.EscapedPath() == "/projects/acme%2Fapp/merge_requests/25":
			var payload map[string]any
			_ = json.NewDecoder(r.Body).Decode(&payload)
			if v, ok := payload["description"]; ok {
				glGotDescKey = true
				glGotDescVal, _ = v.(string)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 25, "iid": 25, "title": "Updated", "description": "", "state": "opened",
				"source_branch": "feat/x", "target_branch": "main",
			})
		case r.Method == http.MethodGet && r.URL.EscapedPath() == "/projects/acme%2Fapp/pipelines":
			_ = json.NewEncoder(w).Encode([]map[string]any{{"id": 90, "status": "failed"}})
		case r.Method == http.MethodGet && r.URL.EscapedPath() == "/projects/acme%2Fapp/pipelines/90/jobs":
			if r.URL.Query().Get("page") == "2" {
				_ = json.NewEncoder(w).Encode([]map[string]any{{"id": 51, "name": "failing-job", "status": "failed"}})
				return
			}
			w.Header().Set("X-Next-Page", "2")
			page1 := make([]map[string]any, 50)
			for i := range page1 {
				page1[i] = map[string]any{"id": i + 1, "name": "ok-job", "status": "success"}
			}
			_ = json.NewEncoder(w).Encode(page1)
		case r.Method == http.MethodGet && r.URL.EscapedPath() == "/projects/acme%2Fapp/jobs/51/trace":
			_, _ = w.Write([]byte("boom"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	empty := ""
	gh := NewGitHubProvider(ProviderOptions{
		BaseURL: srv.URL, HTTPClient: srv.Client(),
		ResolveToken: func(context.Context) (string, error) { return "tok", nil },
	})
	if _, err := gh.UpdatePullRequest(context.Background(), plugins.UpdatePullRequestRequest{
		Repo: "acme/app", Number: 15, Body: &empty,
	}); err != nil {
		t.Fatalf("gh UpdatePullRequest empty body: %v", err)
	}
	if !ghGotBodyKey || ghGotBodyVal != "" {
		t.Fatalf("expected explicit empty body on GitHub PATCH, got present=%v val=%q", ghGotBodyKey, ghGotBodyVal)
	}

	gl := NewGitLabProvider(ProviderOptions{
		BaseURL: srv.URL, HTTPClient: srv.Client(),
		ResolveToken: func(context.Context) (string, error) { return "tok", nil },
	})
	if _, err := gl.UpdatePullRequest(context.Background(), plugins.UpdatePullRequestRequest{
		Repo: "acme/app", Number: 25, Body: &empty,
	}); err != nil {
		t.Fatalf("gl UpdatePullRequest empty body: %v", err)
	}
	if !glGotDescKey || glGotDescVal != "" {
		t.Fatalf("expected explicit empty description on GitLab PUT, got present=%v val=%q", glGotDescKey, glGotDescVal)
	}

	// 3. GitLab failed pipeline with 51 jobs (failing job on page 2) MUST report failing.
	ci, err := gl.GetCIStatus(context.Background(), "acme/app", "feat/x")
	if err != nil {
		t.Fatalf("gl GetCIStatus: %v", err)
	}
	if ci.Overall != "failing" || len(ci.Checks) != 51 {
		t.Fatalf("expected overall=failing and 51 paginated jobs, got overall=%s len=%d", ci.Overall, len(ci.Checks))
	}
}

func TestGitHubValidationErrorIncludesDetailedErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"message":"Validation Failed","errors":[{"resource":"PullRequest","field":"head","code":"invalid"},{"resource":"PullRequest","code":"custom","message":"No commits between dev and conduit/feat-1"}]}`))
	}))
	defer srv.Close()

	gh := NewGitHubProvider(ProviderOptions{
		BaseURL: srv.URL, HTTPClient: srv.Client(),
		ResolveToken: func(context.Context) (string, error) { return "tok", nil },
	})
	_, err := gh.CreatePullRequest(context.Background(), plugins.CreatePullRequestRequest{
		Repo: "acme/app", Title: "Test PR", HeadBranch: "conduit/feat-1", BaseBranch: "dev",
	})
	if err == nil {
		t.Fatal("expected 422 validation error")
	}
	if !strings.Contains(err.Error(), "Validation Failed") || !strings.Contains(err.Error(), "head: invalid") || !strings.Contains(err.Error(), "No commits between dev and conduit/feat-1") {
		t.Fatalf("expected detailed GitHub validation errors, got %q", err.Error())
	}
}

func TestGitRemoteDetectorPushBranch(t *testing.T) {
	ctx := context.Background()
	bareDir := filepath.Join(t.TempDir(), "origin.git")
	localDir := filepath.Join(t.TempDir(), "local")

	run := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v in %s: %v\n%s", args, dir, err, string(out))
		}
	}
	if err := os.MkdirAll(bareDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(localDir, 0o755); err != nil {
		t.Fatal(err)
	}
	run(bareDir, "init", "--bare", "-b", "main")
	run(localDir, "init", "-b", "main")
	run(localDir, "config", "user.email", "test@conduit.local")
	run(localDir, "config", "user.name", "Conduit Test")
	run(localDir, "remote", "add", "origin", bareDir)
	if err := os.WriteFile(filepath.Join(localDir, "README.md"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(localDir, "add", "README.md")
	run(localDir, "commit", "-m", "initial")
	run(localDir, "push", "-u", "origin", "main")

	run(localDir, "checkout", "-b", "conduit/feat-push")
	if err := os.WriteFile(filepath.Join(localDir, "feat.txt"), []byte("feat\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(localDir, "add", "feat.txt")
	run(localDir, "commit", "-m", "feat: add file")

	det := GitRemoteDetector{}
	if err := det.PushBranch(ctx, localDir, "conduit/feat-push"); err != nil {
		t.Fatalf("PushBranch failed: %v", err)
	}
	// Verify branch now exists on bare origin.
	out, err := exec.Command("git", "-C", bareDir, "show-ref", "--verify", "refs/heads/conduit/feat-push").CombinedOutput()
	if err != nil {
		t.Fatalf("expected pushed branch on origin: %v\n%s", err, string(out))
	}
	// Remote-only / non-existent local branch returns nil without failing.
	if err := det.PushBranch(ctx, localDir, "remote-only-branch"); err != nil {
		t.Fatalf("expected nil for missing local ref, got %v", err)
	}
	// Leading dash rejected to prevent git option injection.
	if err := det.PushBranch(ctx, localDir, "--all"); err == nil {
		t.Fatal("expected leading-dash branch name to be rejected")
	}
}
