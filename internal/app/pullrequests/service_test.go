package pullrequests_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	appmcp "github.com/MartinAndreev/conduit/internal/app/mcp"
	"github.com/MartinAndreev/conduit/internal/app/mcp/tools"
	apppr "github.com/MartinAndreev/conduit/internal/app/pullrequests"
	domainapprovals "github.com/MartinAndreev/conduit/internal/approvals"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/mcpinfra/bridge"
	"github.com/MartinAndreev/conduit/internal/mcpinfra/transport"
	"github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/projectstate"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
)

type fakeProjectRoot struct{ root string }

func (f fakeProjectRoot) ResolveProjectRoot(context.Context, string) (string, error) {
	return f.root, nil
}

type fakeRemotes struct {
	remote     apppr.DetectedRemote
	branch     string
	baseBranch string
}

func (f fakeRemotes) DetectRemote(context.Context, string) (apppr.DetectedRemote, error) {
	return f.remote, nil
}
func (f fakeRemotes) CurrentBranch(context.Context, string) (string, error) { return f.branch, nil }
func (f fakeRemotes) DefaultBaseBranch(context.Context, string) string      { return f.baseBranch }

type fakeCache struct {
	worktrees []projectstate.WorktreeCache
	prs       []projectstate.PullRequestCache
}

func (f *fakeCache) ListWorktrees(context.Context, string, string) ([]projectstate.WorktreeCache, error) {
	return f.worktrees, nil
}
func (f *fakeCache) ListPullRequests(context.Context, projectstate.PRFilter) ([]projectstate.PullRequestCache, error) {
	return append([]projectstate.PullRequestCache(nil), f.prs...), nil
}
func (f *fakeCache) UpsertPullRequest(_ context.Context, pr projectstate.PullRequestCache, _ int64) (projectstate.PullRequestCache, error) {
	for i := range f.prs {
		if f.prs[i].ID == pr.ID {
			pr.Version = f.prs[i].Version + 1
			f.prs[i] = pr
			return pr, nil
		}
	}
	pr.Version = 1
	f.prs = append(f.prs, pr)
	return pr, nil
}

type fakeGitHost struct {
	prs         map[int]plugins.PullRequest
	ciByRef     map[string]plugins.CIStatus
	comments    map[int][]plugins.ReviewComment
	commentsErr error
	mergeHits   atomic.Int32
}

func (f *fakeGitHost) ProviderInfo(context.Context) (plugins.ProviderInfo, error) {
	return plugins.ProviderInfo{PluginID: "conduit.github", ProviderName: "GitHub", Healthy: true}, nil
}
func (f *fakeGitHost) ListPullRequests(_ context.Context, filter plugins.PullRequestFilter) ([]plugins.PullRequest, error) {
	var out []plugins.PullRequest
	for _, pr := range f.prs {
		if filter.Branch != "" && pr.HeadBranch != filter.Branch {
			continue
		}
		out = append(out, pr)
	}
	return out, nil
}
func (f *fakeGitHost) GetPullRequest(_ context.Context, _ string, number int) (plugins.PullRequest, error) {
	pr, ok := f.prs[number]
	if !ok {
		return plugins.PullRequest{}, errors.New("not found")
	}
	return pr, nil
}
func (f *fakeGitHost) ListReviewComments(_ context.Context, _ string, number int) ([]plugins.ReviewComment, error) {
	if f.commentsErr != nil {
		return nil, f.commentsErr
	}
	return f.comments[number], nil
}
func (f *fakeGitHost) ReplyReviewComment(_ context.Context, _ string, number int, commentID string, body string) (plugins.ReviewComment, error) {
	c := plugins.ReviewComment{ID: "reply_1", DiscussionID: commentID, Author: "martin", Body: body, CreatedAt: time.Now().UTC()}
	f.comments[number] = append(f.comments[number], c)
	return c, nil
}
func (f *fakeGitHost) GetCIStatus(_ context.Context, repo string, ref string) (plugins.CIStatus, error) {
	if ci, ok := f.ciByRef[ref]; ok {
		return ci, nil
	}
	return plugins.CIStatus{Repo: repo, Ref: ref, Overall: "unknown"}, nil
}
func (f *fakeGitHost) CreatePullRequest(_ context.Context, req plugins.CreatePullRequestRequest) (plugins.PullRequest, error) {
	state := "open"
	if req.Draft {
		state = "draft"
	}
	pr := plugins.PullRequest{
		ID: "99", Number: 99, Repo: req.Repo, Title: req.Title, Body: req.Body,
		State: state, Draft: req.Draft, HeadBranch: req.HeadBranch, BaseBranch: req.BaseBranch,
		URL: "https://github.com/acme/app/pull/99",
	}
	f.prs[99] = pr
	return pr, nil
}
func (f *fakeGitHost) UpdatePullRequest(_ context.Context, req plugins.UpdatePullRequestRequest) (plugins.PullRequest, error) {
	pr := f.prs[req.Number]
	if req.Title != "" {
		pr.Title = req.Title
	}
	if req.Draft != nil {
		pr.Draft = *req.Draft
		if *req.Draft {
			pr.State = "draft"
		} else {
			pr.State = "open"
		}
	}
	f.prs[req.Number] = pr
	return pr, nil
}
func (f *fakeGitHost) MergePullRequest(_ context.Context, req plugins.MergePullRequestRequest) (plugins.MergeResult, error) {
	if req.Actor != plugins.ActorHuman {
		return plugins.MergeResult{}, plugins.ErrHumanMergeRequired
	}
	f.mergeHits.Add(1)
	pr := f.prs[req.Number]
	pr.State = "merged"
	f.prs[req.Number] = pr
	return plugins.MergeResult{Merged: true, SHA: "sha_merged", Message: "merged"}, nil
}

type fakePluginReg struct{ provider plugins.GitHostProvider }

func (f fakePluginReg) GitHostProvider(string) (plugins.GitHostProvider, error) {
	return f.provider, nil
}

func TestPullRequestsLifecycleSyncCommentsAndHumanOnlyMerge(t *testing.T) {
	host := &fakeGitHost{
		prs: map[int]plugins.PullRequest{
			42: {
				ID: "42", Number: 42, Repo: "acme/app", Title: "Fix auth", State: "open",
				HeadBranch: "feat/auth", HeadSHA: "abc123", BaseBranch: "main",
				HasConflicts: true, URL: "https://github.com/acme/app/pull/42",
			},
		},
		ciByRef: map[string]plugins.CIStatus{
			"abc123": {
				Repo: "acme/app", Ref: "abc123", Overall: "failing",
				Checks: []plugins.CICheck{{Name: "go-test", Status: "completed", Conclusion: "failure", LogExcerpt: "FAIL TestLogin"}},
			},
		},
		comments: map[int][]plugins.ReviewComment{
			42: {{ID: "review:10", Author: "kyle", Path: "auth.go", Line: 19, Body: "Check error return"}},
		},
	}
	cache := &fakeCache{}
	var events []string
	svc := apppr.NewService(apppr.Config{
		Projects: fakeProjectRoot{root: "/tmp/repo"},
		Remotes: fakeRemotes{
			remote:     apppr.DetectedRemote{PluginID: "conduit.github", ProviderName: "github", Host: "github.com", Repo: "acme/app"},
			branch:     "feat/auth",
			baseBranch: "main",
		},
		Plugins: fakePluginReg{provider: host},
		Cache:   cache,
		PublishLive: func(kind string, _ any) {
			events = append(events, kind)
		},
	})

	ctx := context.Background()
	view, err := svc.GetMonitorView(ctx, apppr.MonitorQuery{ProjectID: "proj_1", ThreadID: "thr_1"})
	if err != nil {
		t.Fatalf("GetMonitorView err=%v", err)
	}
	if len(view.PullRequests) != 1 {
		t.Fatalf("expected 1 PR, got %d", len(view.PullRequests))
	}
	detail := view.PullRequests[0]
	if !detail.PR.HasConflicts || detail.CI.Overall != "failing" || len(detail.Comments) != 1 {
		t.Fatalf("unexpected PR detail: %+v", detail)
	}
	if len(cache.prs) != 1 || !cache.prs[0].HasMergeConflicts || cache.prs[0].CIStatus != projectstate.CIFailing {
		t.Fatalf("expected PR cache synced with conflicts + failing CI, got %+v", cache.prs)
	}

	// Create draft PR and then update it to ready
	created, err := svc.CreateOrUpdatePullRequest(ctx, apppr.CreateOrUpdatePRRequest{
		ProjectID: "proj_1", ThreadID: "thr_1", Title: "WIP Draft", HeadBranch: "feat/draft", BaseBranch: "main", Draft: true,
	})
	if err != nil || !created.PR.Draft || created.PR.State != "draft" {
		t.Fatalf("CreateOrUpdatePullRequest draft failed: err=%v pr=%+v", err, created.PR)
	}
	updated, err := svc.CreateOrUpdatePullRequest(ctx, apppr.CreateOrUpdatePRRequest{
		ProjectID: "proj_1", ThreadID: "thr_1", Number: created.PR.Number, Title: "Ready PR", Draft: false,
	})
	if err != nil || updated.PR.Draft || updated.PR.State != "open" {
		t.Fatalf("CreateOrUpdatePullRequest update failed: err=%v pr=%+v", err, updated.PR)
	}

	// Approval executor MUST reject mismatched provider (e.g. gitlab approval on github project)
	_, mismatchErr := svc.PRCommentApprovalExecutor().ExecuteApprovedAction(ctx, domainapprovals.ApprovalCard{
		ProjectID:         "proj_1",
		ThreadID:          "thr_1",
		ToolName:          domainmcp.ToolPRComment,
		CanonicalArgsJSON: `{"provider":"gitlab","pr_id":"42","comment_id":"review:10","body":"Wrong target"}`,
	})
	if !errors.Is(mismatchErr, apppr.ErrTargetMismatch) {
		t.Fatalf("expected ErrTargetMismatch for gitlab approval on github repo, got %v", mismatchErr)
	}

	// Approval executor for conduit_pr_comment with matching provider posts real comment
	execRes, err := svc.PRCommentApprovalExecutor().ExecuteApprovedAction(ctx, domainapprovals.ApprovalCard{
		ProjectID:         "proj_1",
		ThreadID:          "thr_1",
		ToolName:          domainmcp.ToolPRComment,
		CanonicalArgsJSON: `{"provider":"github","repo":"acme/app","pr_id":"42","comment_id":"review:10","body":"Handled!"}`,
	})
	if err != nil || execRes.OutputJSON == "" || len(host.comments[42]) != 2 {
		t.Fatalf("PRCommentApprovalExecutor failed: err=%v res=%+v comments=%d", err, execRes, len(host.comments[42]))
	}

	// Merge MUST fail without a server-issued target-bound MergeToken or for non-human actors
	for _, tc := range []apppr.HumanMergeRequest{
		{ProjectID: "proj_1", Number: 42, Actor: plugins.ActorBot, ConfirmHuman: true, MergeToken: "bogus"},
		{ProjectID: "proj_1", Number: 42, Actor: plugins.ActorAutomation, ConfirmHuman: true, MergeToken: "bogus"},
		{ProjectID: "proj_1", Number: 42, Actor: plugins.ActorHuman, ConfirmHuman: false, MergeToken: "bogus"},
		{ProjectID: "proj_1", Number: 42, Actor: plugins.ActorHuman, ConfirmHuman: true, MergeToken: ""},
	} {
		_, merr := svc.HumanMergePullRequest(ctx, tc)
		if !errors.Is(merr, plugins.ErrHumanMergeRequired) {
			t.Fatalf("expected ErrHumanMergeRequired for %+v, got %v", tc, merr)
		}
	}
	if host.mergeHits.Load() != 0 {
		t.Fatalf("rejected merge hit provider %d times", host.mergeHits.Load())
	}

	// Clear conflict so human merge intent can be prepared
	pr42 := host.prs[42]
	pr42.HasConflicts = false
	host.prs[42] = pr42

	intent, err := svc.PrepareHumanMergeIntent(ctx, apppr.MergeIntentRequest{
		ProjectID: "proj_1", ThreadID: "thr_1", Number: 42, Method: "squash",
		ExpectedHeadSHA: "abc123", Actor: plugins.ActorHuman,
	})
	if err != nil || intent.MergeToken == "" {
		t.Fatalf("PrepareHumanMergeIntent failed: err=%v intent=%+v", err, intent)
	}

	// Explicit human merge with target-bound MergeToken succeeds and syncs cache to merged
	mres, err := svc.HumanMergePullRequest(ctx, apppr.HumanMergeRequest{
		ProjectID: "proj_1", ThreadID: "thr_1", Number: 42, Method: "squash",
		ExpectedHeadSHA: "abc123", MergeToken: intent.MergeToken,
		Actor: plugins.ActorHuman, ActorID: "martin", ConfirmHuman: true,
	})
	if err != nil || !mres.Merged || host.mergeHits.Load() != 1 {
		t.Fatalf("human merge failed: err=%v res=%+v", err, mres)
	}
	// Replaying the same MergeToken MUST fail
	if _, replayErr := svc.HumanMergePullRequest(ctx, apppr.HumanMergeRequest{
		ProjectID: "proj_1", ThreadID: "thr_1", Number: 42, Method: "squash",
		MergeToken: intent.MergeToken, Actor: plugins.ActorHuman, ConfirmHuman: true,
	}); !errors.Is(replayErr, plugins.ErrHumanMergeRequired) {
		t.Fatalf("expected replay merge to fail with ErrHumanMergeRequired, got %v", replayErr)
	}
	if cache.prs[0].State != projectstate.PRStateMerged {
		t.Fatalf("expected cached PR state merged, got %s", cache.prs[0].State)
	}
	if len(events) == 0 {
		t.Fatalf("expected live pr.updated events")
	}
}

func TestFallbackThreadPreservesOwnerCrossProjectCacheNoCollisionAndCommentErrors(t *testing.T) {
	ctx := context.Background()
	store, err := turso.Open(ctx, filepath.Join(t.TempDir(), "conduit.db"))
	if err != nil {
		t.Fatalf("turso.Open: %v", err)
	}
	defer func() { _ = store.Close() }()

	host := &fakeGitHost{
		prs: map[int]plugins.PullRequest{
			42: {
				ID: "42", Number: 42, Repo: "acme/app", Title: "Shared PR #42", State: "open",
				HeadBranch: "feat/real", HeadSHA: "aaa111", BaseBranch: "main",
				URL: "https://github.com/acme/app/pull/42",
			},
		},
		comments: map[int][]plugins.ReviewComment{
			42: {{ID: "review:1", Author: "kyle", Body: "Fix nil"}},
		},
	}
	remotes := &fakeRemotes{
		remote:     apppr.DetectedRemote{PluginID: "conduit.github", ProviderName: "github", Host: "github.com", Repo: "acme/app"},
		branch:     "feat/real",
		baseBranch: "main",
	}
	svc := apppr.NewService(apppr.Config{
		Projects: fakeProjectRoot{root: "/tmp/repo"},
		Remotes:  remotes,
		Plugins:  fakePluginReg{provider: host},
		Cache:    store.WorktreeCache(),
	})

	// 1. Project A views PR #42 on its real branch -> owns thread "thr_real"
	viewA, err := svc.GetMonitorView(ctx, apppr.MonitorQuery{ProjectID: "proj_a", ThreadID: "thr_real", Branch: "feat/real"})
	if err != nil || len(viewA.PullRequests) != 1 || viewA.PullRequests[0].CachedID == "" {
		t.Fatalf("viewA failed: err=%v view=%+v", err, viewA)
	}

	// 2. Viewing an unrelated empty branch in Project A must NOT steal ThreadID!
	viewEmpty, err := svc.GetMonitorView(ctx, apppr.MonitorQuery{ProjectID: "proj_a", ThreadID: "thr_empty", Branch: "feat/empty"})
	if err != nil || len(viewEmpty.PullRequests) != 1 || viewEmpty.PullRequests[0].MatchesBranch {
		t.Fatalf("expected repo fallback PR with MatchesBranch=false, got err=%v view=%+v", err, viewEmpty)
	}
	cachedA, err := store.WorktreeCache().ListPullRequests(ctx, projectstate.PRFilter{ProjectID: "proj_a"})
	if err != nil || len(cachedA) != 1 || cachedA[0].ThreadID != "thr_real" {
		t.Fatalf("expected ThreadID to stay thr_real, got err=%v cached=%+v", err, cachedA)
	}

	// 3. Project B ALSO has PR #42 -> distinct global PK, zero Turso collision!
	viewB, err := svc.GetMonitorView(ctx, apppr.MonitorQuery{ProjectID: "proj_b", ThreadID: "thr_b", Branch: "feat/real"})
	if err != nil || len(viewB.PullRequests) != 1 || viewB.PullRequests[0].CachedID == "" || viewB.PullRequests[0].CacheWarning != "" {
		t.Fatalf("viewB failed: err=%v detail=%+v", err, viewB.PullRequests)
	}
	cachedB, err := store.WorktreeCache().ListPullRequests(ctx, projectstate.PRFilter{ProjectID: "proj_b"})
	if err != nil || len(cachedB) != 1 || cachedB[0].ID == cachedA[0].ID {
		t.Fatalf("expected distinct persisted PR cache row for proj_b, got A=%+v B=%+v", cachedA, cachedB)
	}

	// 4. Failed comment read surfaces CommentsError and preserves cached UnresolvedReviewCount!
	host.commentsErr = errors.New("rate limit exceeded")
	viewErr, err := svc.GetMonitorView(ctx, apppr.MonitorQuery{ProjectID: "proj_a", ThreadID: "thr_real", Branch: "feat/real"})
	if err != nil || len(viewErr.PullRequests) != 1 {
		t.Fatalf("viewErr failed: %v", err)
	}
	if !strings.Contains(viewErr.PullRequests[0].CommentsError, "rate limit") {
		t.Fatalf("expected CommentsError to surface rate limit, got %q", viewErr.PullRequests[0].CommentsError)
	}
	cachedAAfter, _ := store.WorktreeCache().ListPullRequests(ctx, projectstate.PRFilter{ProjectID: "proj_a"})
	if len(cachedAAfter) != 1 || cachedAAfter[0].UnresolvedReviewCount != 1 {
		t.Fatalf("expected UnresolvedReviewCount=1 preserved on comment read failure, got %+v", cachedAAfter)
	}

	// 5. MCP conduit_pr_comment validator accepts comment_id and repo for inline replies
	reg := tools.NewRegistry(tools.Ports{})
	prTool, ok := reg.Lookup(domainmcp.ToolPRComment)
	if !ok {
		t.Fatal("expected conduit_pr_comment in MCP registry")
	}
	cleaned, _, err := prTool.ValidateApprovalArgs([]byte(`{"provider":"github","repo":"acme/app","pr_id":"42","comment_id":"review:1","body":"Fixed"}`))
	if err != nil || !strings.Contains(string(cleaned), `"comment_id":"review:1"`) || !strings.Contains(string(cleaned), `"repo":"acme/app"`) {
		t.Fatalf("expected validatePRCommentArgs to keep comment_id and repo, got err=%v cleaned=%s", err, string(cleaned))
	}
}

func TestMCPHardDeniesPRMergeForEveryBotRole(t *testing.T) {
	reg := tools.NewRegistry(tools.Ports{})
	if _, ok := reg.Lookup(domainmcp.ToolPRMerge); ok {
		t.Fatal("conduit_pr_merge must never be registered in MCP tool registry")
	}

	rt, err := appmcp.NewRuntime(appmcp.Config{
		DataDir:   t.TempDir(),
		Transport: transport.Adapter{},
		Registry:  reg,
	})
	if err != nil {
		t.Fatalf("NewRuntime: %v", err)
	}
	defer func() { _ = rt.Shutdown(context.Background()) }()

	for _, role := range []domainmcp.Role{
		domainmcp.RoleArchitect,
		domainmcp.RoleCoder,
		domainmcp.RoleReviewer,
		domainmcp.RoleTester,
		domainmcp.RoleAssistant,
	} {
		handle, err := rt.OpenLease(context.Background(), appmcp.OpenLeaseRequest{
			BotID:                    string(role),
			Role:                     role,
			ScopeKind:                domainmcp.ScopeProjectThread,
			ProjectID:                "proj_1",
			ThreadID:                 "thr_1",
			RunID:                    "run_" + string(role),
			SessionID:                "sess_" + string(role),
			ExtraAllowedCapabilities: []domainmcp.Capability{domainmcp.CapPRMerge},
		})
		if err != nil {
			t.Fatalf("OpenLease(%s): %v", role, err)
		}
		if slices.Contains(handle.Lease().AllowedCapabilities, domainmcp.CapPRMerge) {
			t.Fatalf("role=%s: OpenLease must never grant CapPRMerge", role)
		}
		handle.AttachHarnessPID(os.Getpid())

		inR, inW := io.Pipe()
		outR, outW := io.Pipe()
		bridgeDone := make(chan error, 1)
		go func() {
			bridgeDone <- bridge.Run(context.Background(), bridge.Config{
				SocketPath: handle.SocketPath(),
				OwnerPID:   handle.OwnerPID(),
				TokenEnv:   bridge.DefaultTokenEnv,
				Stdin:      inR,
				Stdout:     outW,
				LookupEnv:  func(string) (string, bool) { return handle.Token(), true },
				Unsetenv:   func(string) error { return nil },
			})
			_ = outW.Close()
		}()

		br := bufio.NewReader(outR)
		send := func(req string) map[string]any {
			if _, werr := io.WriteString(inW, req+"\n"); werr != nil {
				t.Fatalf("write bridge stdin: %v", werr)
			}
			line, rerr := br.ReadBytes('\n')
			if rerr != nil {
				t.Fatalf("read bridge stdout: %v", rerr)
			}
			var m map[string]any
			if jerr := json.Unmarshal(line, &m); jerr != nil {
				t.Fatalf("decode bridge stdout %q: %v", string(line), jerr)
			}
			return m
		}

		_ = send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
		resp := send(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"conduit_pr_merge","arguments":{"repo":"acme/app","number":42}}}`)
		_ = inW.Close()
		<-bridgeDone
		_ = handle.Revoke("test_done")

		if resp["error"] == nil {
			resObj, _ := resp["result"].(map[string]any)
			if resObj == nil || resObj["isError"] != true {
				t.Fatalf("role=%s: expected MCP tools/call(conduit_pr_merge) to be hard-denied, got %+v", role, resp)
			}
		}
	}
}

type fakePushingRemotes struct {
	fakeRemotes
	pushedRoots    []string
	pushedBranches []string
	pushErr        error
}

func (f *fakePushingRemotes) PushBranch(_ context.Context, repoRoot, branch string) error {
	f.pushedRoots = append(f.pushedRoots, repoRoot)
	f.pushedBranches = append(f.pushedBranches, branch)
	return f.pushErr
}

func TestCreatePullRequestPushesHeadBranchBeforeAPICall(t *testing.T) {
	ctx := context.Background()
	host := &fakeGitHost{prs: map[int]plugins.PullRequest{}}
	remotes := &fakePushingRemotes{
		fakeRemotes: fakeRemotes{
			remote:     apppr.DetectedRemote{PluginID: "conduit.github", ProviderName: "github", Host: "github.com", Repo: "acme/app"},
			branch:     "conduit/deveuro-647",
			baseBranch: "dev",
		},
	}
	cache := &fakeCache{
		worktrees: []projectstate.WorktreeCache{
			{
				ID:            "wt_int",
				ProjectID:     "proj_1",
				ThreadID:      "thr_1",
				Role:          projectstate.WorktreeIntegration,
				CanonicalPath: "/tmp/wt/deveuro-647",
				BranchName:    "conduit/deveuro-647",
				BaseBranch:    "dev",
			},
		},
	}
	svc := apppr.NewService(apppr.Config{
		Projects: fakeProjectRoot{root: "/tmp/repo"},
		Remotes:  remotes,
		Plugins:  fakePluginReg{provider: host},
		Cache:    cache,
	})

	detail, err := svc.CreateOrUpdatePullRequest(ctx, apppr.CreateOrUpdatePRRequest{
		ProjectID: "proj_1",
		ThreadID:  "thr_1",
		Title:     "Fix bank matcher",
	})
	if err != nil {
		t.Fatalf("CreateOrUpdatePullRequest: %v", err)
	}
	if detail.PR.Number == 0 {
		t.Fatalf("expected created PR, got %+v", detail.PR)
	}
	if len(remotes.pushedBranches) != 1 || remotes.pushedBranches[0] != "conduit/deveuro-647" || remotes.pushedRoots[0] != "/tmp/wt/deveuro-647" {
		t.Fatalf("expected PushBranch(/tmp/wt/deveuro-647, conduit/deveuro-647), got roots=%v branches=%v", remotes.pushedRoots, remotes.pushedBranches)
	}

	// If push fails, PR creation must fail before calling provider.CreatePullRequest.
	remotes.pushErr = errors.New("git push origin failed: auth denied")
	beforeCount := len(host.prs)
	if _, err := svc.CreateOrUpdatePullRequest(ctx, apppr.CreateOrUpdatePRRequest{
		ProjectID: "proj_1",
		ThreadID:  "thr_1",
		Title:     "Should not create",
	}); err == nil || !strings.Contains(err.Error(), "auth denied") {
		t.Fatalf("expected push error, got %v", err)
	}
	if len(host.prs) != beforeCount {
		t.Fatalf("provider.CreatePullRequest must not be called when PushBranch fails")
	}
}

type fakeDraftRemotes struct {
	fakeRemotes
	diff apppr.PRDiffSummary
}

func (f fakeDraftRemotes) PRDiffContext(_ context.Context, _, _, _ string) (apppr.PRDiffSummary, error) {
	return f.diff, nil
}

type fakeDraftGenerator struct {
	lastPrompt string
	reply      string
	modelID    string
	err        error
}

func (f *fakeDraftGenerator) GenerateText(_ context.Context, _ string, prompt string) (string, string, error) {
	f.lastPrompt = prompt
	return f.reply, f.modelID, f.err
}

func TestGeneratePRDraftUsesDiffContextRedactsSecretsAndParsesJSON(t *testing.T) {
	ctx := context.Background()
	gen := &fakeDraftGenerator{
		reply:   "```json\n{\"title\":\"fix(bank): stop paid invoice rematch (DEVEURO-647)\",\"body\":\"## Summary\\n- Prevents rematching paid invoices.\"}\n```",
		modelID: "claude-haiku-4-5",
	}
	remotes := fakeDraftRemotes{
		fakeRemotes: fakeRemotes{
			remote:     apppr.DetectedRemote{PluginID: "conduit.github", ProviderName: "github", Host: "github.com", Repo: "acme/app"},
			branch:     "conduit/deveuro-647",
			baseBranch: "dev",
		},
		diff: apppr.PRDiffSummary{
			BaseRef:   "origin/dev",
			HeadRef:   "conduit/deveuro-647",
			Commits:   "bf242dca fix(bank): stop paid invoice rematch",
			DiffStat:  "lib/Matcher.php | 20 +++++++---",
			DiffPatch: "+token = \"ghp_1234567890abcdef1234567890abcdef1234\"",
		},
	}
	svc := apppr.NewService(apppr.Config{
		Projects:       fakeProjectRoot{root: "/tmp/repo"},
		Remotes:        remotes,
		Plugins:        fakePluginReg{provider: &fakeGitHost{}},
		DraftGenerator: gen,
	})

	draft, err := svc.GeneratePRDraft(ctx, apppr.GeneratePRDraftRequest{
		ProjectID: "proj_1",
		HeadBranch: "conduit/deveuro-647",
		BaseBranch: "dev",
	})
	if err != nil {
		t.Fatalf("GeneratePRDraft: %v", err)
	}
	if draft.Title != "fix(bank): stop paid invoice rematch (DEVEURO-647)" {
		t.Fatalf("Title = %q", draft.Title)
	}
	if !strings.Contains(draft.Body, "## Summary") || draft.ModelID != "claude-haiku-4-5" {
		t.Fatalf("Body/ModelID = %+v", draft)
	}
	if strings.Contains(gen.lastPrompt, "ghp_1234567890") {
		t.Fatalf("expected secret in diff patch to be redacted before sending to assistant")
	}
}
