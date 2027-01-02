package chat_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	appchat "github.com/MartinAndreev/conduit/internal/app/chat"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
)

type fixedProjects []appchat.ProjectSummary

func (p fixedProjects) ListProjects(context.Context) ([]appchat.ProjectSummary, error) {
	return p, nil
}

type inPlaceAllocator struct{ dir string }

func (a inPlaceAllocator) AllocateForBotTurn(context.Context, string, string, string, domainmcp.Role, bool, int, string) (appchat.WorktreeTurnLease, bool, error) {
	return appchat.WorktreeTurnLease{WorkspaceDir: a.dir, InPlace: true}, true, nil
}

func partsText(req appchat.BotTurnRequest) string {
	var texts []string
	for _, part := range req.Parts {
		texts = append(texts, part.Text)
	}
	return strings.Join(texts, "\n")
}

func TestABotKnowsWhereItWorks(t *testing.T) {
	ctx := context.Background()
	var mu sync.Mutex
	var last appchat.BotTurnRequest
	h := newTestHarness(t, func(_ context.Context, req appchat.BotTurnRequest) (appchat.BotTurnResult, error) {
		mu.Lock()
		defer mu.Unlock()
		last = req
		return appchat.BotTurnResult{ReplyText: "ok"}, nil
	})
	h.chatSvc.ProjectList = fixedProjects{{Name: "shipyard", Path: `D:\Games\shipyard`}, {Name: "two\nlines", Path: "/srv/two"}}
	h.chatSvc.Worktrees = inPlaceAllocator{dir: "/srv/shipyard"}

	home, err := h.chatSvc.OpenGlobalHomeChat(ctx, "coder")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.chatSvc.SendMessage(ctx, appchat.SendMessageRequest{ConversationID: home.ID, AuthorID: "user", Content: "Look at shipyard"}); err != nil {
		t.Fatal(err)
	}
	text := partsText(last)
	if !strings.Contains(text, `- shipyard: D:\Games\shipyard`) || !strings.Contains(text, "- two lines: /srv/two") {
		t.Fatalf("the bot's own chat must name the projects:\n%s", text)
	}
	if !strings.Contains(text, "create files and run commands") || strings.Contains(text, "only read") {
		t.Fatalf("a bot that may write must know it:\n%s", text)
	}

	group, err := h.chatSvc.OpenGroupChat(ctx, "proj-1", "thr-1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.chatSvc.SendMessage(ctx, appchat.SendMessageRequest{ConversationID: group.ID, AuthorID: "user", Content: "@coder fix it"}); err != nil {
		t.Fatal(err)
	}
	text = partsText(last)
	if last.WorkspaceDir != "/srv/shipyard" || !strings.Contains(text, "no git history") {
		t.Fatalf("the bot must know that it edits the user's files in %q:\n%s", last.WorkspaceDir, text)
	}
	if strings.Contains(text, "Games") {
		t.Fatalf("a project thread must not list the other projects:\n%s", text)
	}
}
