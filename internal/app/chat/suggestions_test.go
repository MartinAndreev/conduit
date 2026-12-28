package chat_test

import (
	"context"
	"strings"
	"testing"
	"time"

	appchat "github.com/MartinAndreev/conduit/internal/app/chat"
	domain "github.com/MartinAndreev/conduit/internal/chat"
)

func TestSuggestNextPromptAndRunAssistantPrompt(t *testing.T) {
	ctx := context.Background()
	h := newTestHarness(t, func(_ context.Context, req appchat.BotTurnRequest) (appchat.BotTurnResult, error) {
		if strings.Contains(req.Prompt, "autocomplete suggestion") {
			return appchat.BotTurnResult{ReplyText: "\"@tester run the integration suite\"\nextra line ignored"}, nil
		}
		return appchat.BotTurnResult{ReplyText: "assistant reply"}, nil
	})
	svc := h.chatSvc

	conv, err := svc.OpenGroupChat(ctx, "proj_1", "thr_1")
	if err != nil {
		t.Fatalf("OpenGroupChat: %v", err)
	}

	// Empty conversation -> no suggestion, no executor call.
	res, err := svc.SuggestNextPrompt(ctx, appchat.SuggestNextPromptRequest{ConversationID: conv.ID})
	if err != nil || res.Suggestion != "" || len(h.exec.allTurns()) != 0 {
		t.Fatalf("empty conv suggestion = %+v err=%v calls=%d", res, err, len(h.exec.allTurns()))
	}

	// Send a message to @coder so the conversation ends with a bot reply.
	if _, err := svc.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: conv.ID,
		Content:        "@coder fix the bug",
	}); err != nil {
		t.Fatalf("SendMessage: %v", err)
	}
	beforeCalls := len(h.exec.allTurns())

	// After a bot reply, SuggestNextPrompt invokes assistant with unpooled/no-MCP/no-memory flags.
	res, err = svc.SuggestNextPrompt(ctx, appchat.SuggestNextPromptRequest{ConversationID: conv.ID})
	if err != nil {
		t.Fatalf("SuggestNextPrompt: %v", err)
	}
	if res.Suggestion != "@tester run the integration suite" {
		t.Fatalf("Suggestion = %q, want %q", res.Suggestion, "@tester run the integration suite")
	}
	allTurns := h.exec.allTurns()
	if len(allTurns) != beforeCalls+1 {
		t.Fatalf("expected 1 suggestion call, got %d", len(allTurns)-beforeCalls)
	}
	suggReq := allTurns[len(allTurns)-1].Req
	if !suggReq.DisablePooling || !suggReq.DisableMCP || !suggReq.DisableMemory || !suggReq.Unattended {
		t.Fatalf("expected isolated helper flags, got %+v", suggReq)
	}
	if suggReq.Bot.ID != "assistant" {
		t.Fatalf("expected assistant bot to handle suggestion, got %q", suggReq.Bot.ID)
	}

	// If latest message is human-only, skip suggesting.
	if _, err := svc.Store.AppendMessage(ctx, domain.Message{
		ID:                     "msg_human_tail",
		ConversationID:         conv.ID,
		AuthorKind:             domain.AuthorHuman,
		AuthorID:               "martin",
		Content:                "waiting for reply",
		RedactionPolicyVersion: "v2",
		CreatedAt:              time.Now().UTC(),
	}, nil); err != nil {
		t.Fatalf("AppendMessage: %v", err)
	}
	beforeHumanCalls := len(h.exec.allTurns())
	res, err = svc.SuggestNextPrompt(ctx, appchat.SuggestNextPromptRequest{ConversationID: conv.ID})
	if err != nil || res.Suggestion != "" || len(h.exec.allTurns()) != beforeHumanCalls {
		t.Fatalf("expected no suggestion when last message is human, got %+v err=%v", res, err)
	}

	// RunAssistantPrompt executes isolated assistant helper prompt directly.
	reply, modelID, botID, err := svc.RunAssistantPrompt(ctx, "proj_1", "Draft a short summary", 5*time.Second)
	if err != nil {
		t.Fatalf("RunAssistantPrompt: %v", err)
	}
	if reply != "assistant reply" || botID != "assistant" || modelID == "" {
		t.Fatalf("unexpected RunAssistantPrompt result: reply=%q model=%q bot=%q", reply, modelID, botID)
	}
}
