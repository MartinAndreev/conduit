package pm

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	appplugins "github.com/MartinAndreev/conduit/internal/app/plugins"
	domainapprovals "github.com/MartinAndreev/conduit/internal/approvals"
	"github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/pminfra"
)

type staticProjectRoots map[string]string

func (m staticProjectRoots) ResolveProjectRoot(_ context.Context, projectID string) (string, error) {
	if p, ok := m[projectID]; ok {
		return p, nil
	}
	return "", os.ErrNotExist
}

type fakePMProvider struct {
	providerName string
	story        plugins.Story
	comments     []plugins.StoryComment
	commentsErr  error
	lastComment  string
	lastStatus   string
}

func (f *fakePMProvider) ProviderInfo(context.Context) (plugins.ProviderInfo, error) {
	return plugins.ProviderInfo{PluginID: "conduit." + f.providerName, ProviderName: f.providerName, Healthy: true}, nil
}
func (f *fakePMProvider) ListStories(context.Context, plugins.StoryFilter) ([]plugins.Story, error) {
	return []plugins.Story{f.story}, nil
}
func (f *fakePMProvider) GetStory(context.Context, string) (plugins.Story, error) {
	return f.story, nil
}
func (f *fakePMProvider) ListComments(context.Context, string) ([]plugins.StoryComment, error) {
	if f.commentsErr != nil {
		return nil, f.commentsErr
	}
	return f.comments, nil
}
func (f *fakePMProvider) AddComment(_ context.Context, storyID, body string) (plugins.StoryComment, error) {
	f.lastComment = body
	cmt := plugins.StoryComment{ID: "c-new", StoryID: storyID, Author: "Conduit", Body: body, CreatedAt: time.Now().UTC()}
	f.comments = append(f.comments, cmt)
	return cmt, nil
}
func (f *fakePMProvider) TransitionStory(_ context.Context, _ string, status string) (plugins.Story, error) {
	f.lastStatus = status
	f.story.Status = status
	return f.story, nil
}

func TestPMServiceStoryViewerAndApprovalExecutor(t *testing.T) {
	ctx := context.Background()
	plugSvc := appplugins.NewService(appplugins.Config{})
	linearFake := &fakePMProvider{
		providerName: "linear",
		story: plugins.Story{
			ID:          "uuid-18",
			Key:         "CON-18",
			Title:       "Official PM provider plugins",
			Description: "Story body",
			Status:      "In Progress",
			StatusKind:  "in_progress",
		},
		commentsErr: errors.New("simulated comments 500"),
	}
	plugSvc.RegisterBuiltinPM("conduit.linear", linearFake)

	repo := t.TempDir()
	specDir := filepath.Join(repo, "specs", "020-kanban")
	if err := os.MkdirAll(specDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(specDir, "spec.md"), []byte("# 020 Kanban\n\nSpec body.\n"), 0o644)
	_ = os.WriteFile(filepath.Join(specDir, "tasks.md"), []byte("- [x] First\n- [ ] Second\n"), 0o644)
	plugSvc.RegisterBuiltinPM("conduit.speckit", pminfra.NewSpecKitProvider(pminfra.SpecKitOptions{}))

	var events []string
	svc := NewService(Config{
		Projects: staticProjectRoots{"proj-1": repo},
		Plugins:  plugSvc,
		PublishLive: func(kind string, _ any) {
			events = append(events, kind)
		},
	})

	// 1. GetStoryDetail exposes explicit CommentsError instead of masking failure as empty list.
	detail, err := svc.GetStoryDetail(ctx, GetStoryQuery{Provider: "linear", StoryID: "CON-18"})
	if err != nil {
		t.Fatalf("GetStoryDetail linear: %v", err)
	}
	if detail.CommentsError == "" {
		t.Fatal("expected CommentsError to be surfaced when ListComments fails")
	}

	// 2. Spec Kit story detail parses tasks.md progress and supports toggling tasks.
	specStories, err := svc.ListStories(ctx, ListStoriesQuery{ProjectID: "proj-1", Provider: "speckit"})
	if err != nil || len(specStories.Stories) != 1 {
		t.Fatalf("ListStories speckit: %v (%+v)", err, specStories)
	}
	specDetail, err := svc.GetStoryDetail(ctx, GetStoryQuery{
		ProjectID: "proj-1",
		Provider:  "speckit",
		StoryID:   specStories.Stories[0].ID,
	})
	if err != nil || specDetail.SpecTasks == nil || specDetail.SpecTasks.Total != 2 || specDetail.SpecTasks.Done != 1 {
		t.Fatalf("unexpected speckit detail: err=%v detail=%+v", err, specDetail)
	}
	toggled, err := svc.ToggleSpecTask(ctx, ToggleSpecTaskRequest{
		ProjectID: "proj-1",
		StoryID:   specStories.Stories[0].ID,
		TaskIndex: 1,
		Done:      true,
	})
	if err != nil || toggled.SpecTasks == nil || toggled.SpecTasks.Done != 2 || toggled.SpecTasks.Percent != 100 {
		t.Fatalf("ToggleSpecTask failed: err=%v detail=%+v", err, toggled)
	}

	// 3. Approval executor executes approved `conduit_pm_update` strictly against approved provider & issue.
	exec := svc.PMUpdateApprovalExecutor()
	res, err := exec.ExecuteApprovedAction(ctx, domainapprovals.ApprovalCard{
		ProjectID:         "proj-1",
		ToolName:          "conduit_pm_update",
		CanonicalArgsJSON: `{"provider":"linear","issue_id":"CON-18","action":"update","status":"In Review","comment":"PR #40 ready"}`,
	})
	if err != nil {
		t.Fatalf("ExecuteApprovedAction: %v", err)
	}
	if linearFake.lastStatus != "In Review" || linearFake.lastComment != "PR #40 ready" {
		t.Fatalf("expected status+comment executed on linear, got status=%q comment=%q", linearFake.lastStatus, linearFake.lastComment)
	}
	if res.Summary == "" || res.OutputJSON == "" {
		t.Fatalf("expected summary & output JSON, got %+v", res)
	}
	if len(events) < 2 {
		t.Fatalf("expected live pm.story_updated events, got %v", events)
	}
}
