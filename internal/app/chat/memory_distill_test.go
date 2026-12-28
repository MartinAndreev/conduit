package chat_test

import (
	"context"
	"strings"
	"testing"

	appchat "github.com/MartinAndreev/conduit/internal/app/chat"
)

type fakeMemoryDistillStore struct {
	existing []string
	recorded []appchat.MemoryDistillProposal
	project  string
	thread   string
	author   string
}

func (f *fakeMemoryDistillStore) ListProjectMemorySummaries(_ context.Context, _ string) ([]string, error) {
	return append([]string(nil), f.existing...), nil
}

func (f *fakeMemoryDistillStore) RecordDistilledProposals(_ context.Context, projectID, threadID, author string, items []appchat.MemoryDistillProposal) (int, int, error) {
	f.project = projectID
	f.thread = threadID
	f.author = author
	f.recorded = append(f.recorded, items...)
	return len(items), 0, nil
}

func TestExtractThreadMemoriesAndSlashCommand(t *testing.T) {
	ctx := context.Background()
	h := newTestHarness(t, func(_ context.Context, req appchat.BotTurnRequest) (appchat.BotTurnResult, error) {
		if strings.Contains(req.Prompt, "distill durable, high-signal Project Memory proposals") {
			return appchat.BotTurnResult{
				ReplyText: "```json\n" +
					`{"proposals":[` +
					`{"category":"pitfall","content":"Husky commit-msg hook rejects merge commits unless --no-verify is passed.","file_path":".husky/commit-msg"},` +
					`{"category":"decision","content":"Existing memory already recorded."},` +
					`{"category":"architecture","content":"Bank auto-close requires payer confirmation for cross-company matches."}` +
					`]}` + "\n```",
			}, nil
		}
		return appchat.BotTurnResult{ReplyText: "Done! Fixed the Husky merge hook and added payer confirmation."}, nil
	})

	distillStore := &fakeMemoryDistillStore{
		existing: []string{"Existing memory already recorded."},
	}
	var events []string
	h.chatSvc.MemoryDistill = distillStore
	h.chatSvc.PublishLive = func(kind string, _ any) {
		events = append(events, kind)
	}

	conv, err := h.chatSvc.OpenGroupChat(ctx, "proj_1", "thr_distill")
	if err != nil {
		t.Fatalf("OpenGroupChat: %v", err)
	}

	// Empty thread should skip calling the assistant.
	emptyRes, err := h.chatSvc.ExtractThreadMemories(ctx, appchat.ExtractThreadMemoriesRequest{
		ProjectID: "proj_1",
		ThreadID:  "thr_distill",
	})
	if err != nil {
		t.Fatalf("ExtractThreadMemories empty: %v", err)
	}
	if emptyRes.Created != 0 || len(h.exec.allTurns()) != 0 {
		t.Fatalf("expected no extraction on empty thread, got %+v calls=%d", emptyRes, len(h.exec.allTurns()))
	}

	// Have a short conversation so the thread has >= 2 messages.
	if _, err := h.chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: conv.ID,
		Content:        "@coder fix the merge conflict hook and bank auto-close payer check",
	}); err != nil {
		t.Fatalf("SendMessage: %v", err)
	}

	// Trigger via /extract-memory slash command.
	slashRes, err := h.chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: conv.ID,
		Content:        "/extract-memory",
	})
	if err != nil {
		t.Fatalf("SendMessage /extract-memory: %v", err)
	}
	if slashRes.SystemMessage == nil || !strings.Contains(slashRes.SystemMessage.Content, "Extracted 2 memory proposal(s)") {
		t.Fatalf("unexpected slash result: %+v", slashRes.SystemMessage)
	}
	if len(distillStore.recorded) != 2 {
		t.Fatalf("expected 2 unique proposals recorded (duplicate filtered), got %d: %+v", len(distillStore.recorded), distillStore.recorded)
	}
	if distillStore.recorded[0].Category != "gotcha" {
		t.Fatalf("expected pitfall alias normalized to gotcha, got %q", distillStore.recorded[0].Category)
	}
	if distillStore.recorded[1].Category != "decision" {
		t.Fatalf("expected architecture alias normalized to decision, got %q", distillStore.recorded[1].Category)
	}
	foundEvent := false
	for _, ev := range events {
		if ev == appchat.EventMemoryProposalsExtracted {
			foundEvent = true
			break
		}
	}
	if !foundEvent {
		t.Fatalf("expected %q live event, got %v", appchat.EventMemoryProposalsExtracted, events)
	}
}
