package turso

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/bots"
	"github.com/MartinAndreev/conduit/internal/chat"
)

func TestChatStore_RoundTripAndModeIsolation(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "chat-v5.db"))
	if err != nil {
		t.Fatalf("open turso store: %v", err)
	}
	defer store.Close()

	cs := store.Chat()
	now := time.Date(2026, 12, 22, 20, 0, 0, 0, time.UTC)

	// Create all 3 conversation modes: group, thread_dm, global_home.
	groupConv, err := cs.CreateConversation(ctx, chat.Conversation{
		ID: "conv-group", Mode: chat.ModeGroup, ProjectID: "proj-1", ThreadID: "thr-1", CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("create group conv: %v", err)
	}
	dmConv, err := cs.CreateConversation(ctx, chat.Conversation{
		ID: "conv-dm-arch", Mode: chat.ModeThreadDM, ProjectID: "proj-1", ThreadID: "thr-1", DMBotID: "architect", CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("create thread DM conv: %v", err)
	}
	homeConv, err := cs.CreateConversation(ctx, chat.Conversation{
		ID: "conv-home-arch", Mode: chat.ModeGlobalHome, DMBotID: "architect", CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("create global home conv: %v", err)
	}

	// Idempotent CreateConversation returns existing conversation.
	again, err := cs.CreateConversation(ctx, chat.Conversation{
		ID: "conv-group-dup", Mode: chat.ModeGroup, ProjectID: "proj-1", ThreadID: "thr-1", CreatedAt: now, UpdatedAt: now,
	})
	if err != nil || again.ID != groupConv.ID {
		t.Fatalf("idempotent create = (%q, %v), want %q", again.ID, err, groupConv.ID)
	}

	// Attachment + message round-trip.
	att, err := cs.CreateAttachment(ctx, chat.Attachment{
		ID:             "att-1",
		ConversationID: groupConv.ID,
		FileName:       "screen.png",
		MediaType:      "image/png",
		Kind:           chat.AttachmentImage,
		SizeBytes:      128,
		ContentHash:    chat.ContentHash([]byte("png")),
		StorageURI:     "file:///tmp/screen.png",
		CreatedAt:      now,
	})
	if err != nil {
		t.Fatalf("create attachment: %v", err)
	}

	msg1, err := cs.AppendMessage(ctx, chat.Message{
		ID:                     "msg-1",
		ConversationID:         groupConv.ID,
		AuthorKind:             chat.AuthorHuman,
		AuthorID:               "martin",
		Content:                "@coder look at screenshot",
		Mentions:               []string{"coder"},
		TargetBots:             []bots.BotID{"coder"},
		Collapsible:            []chat.CollapsibleEntry{{Kind: "reasoning", Label: "Thought", Detail: "step", Collapsed: true}},
		RedactionPolicyVersion: "v2",
		CreatedAt:              now,
	}, []string{att.ID})
	if err != nil {
		t.Fatalf("append group msg: %v", err)
	}
	if msg1.Sequence != 1 || len(msg1.Attachments) != 1 || msg1.Attachments[0].ID != att.ID {
		t.Fatalf("unexpected saved msg1: %+v", msg1)
	}

	// Append DM message and verify group ListMessages does not see it.
	if _, err := cs.AppendMessage(ctx, chat.Message{
		ID:                     "msg-dm-1",
		ConversationID:         dmConv.ID,
		AuthorKind:             chat.AuthorHuman,
		AuthorID:               "martin",
		Content:                "top secret DM",
		RedactionPolicyVersion: "v2",
		CreatedAt:              now,
	}, nil); err != nil {
		t.Fatalf("append dm msg: %v", err)
	}

	groupMsgs, err := cs.ListMessages(ctx, groupConv.ID, 0, 50)
	if err != nil || len(groupMsgs) != 1 || groupMsgs[0].Content != "@coder look at screenshot" {
		t.Fatalf("group messages leaked or missing: %+v, err=%v", groupMsgs, err)
	}

	// Compaction checkpoint round-trip.
	cp, err := cs.AppendCompaction(ctx, chat.CompactionCheckpoint{
		ID:                     "cp-1",
		ConversationID:         groupConv.ID,
		FromSequence:           1,
		ThroughSequence:        1,
		Summary:                "Summary of msg 1",
		Strategy:               "extractive",
		RedactionPolicyVersion: "v2",
		CreatedAt:              now,
	})
	if err != nil {
		t.Fatalf("append compaction: %v", err)
	}
	latestCP, found, err := cs.LatestCompaction(ctx, groupConv.ID)
	if err != nil || !found || latestCP.ID != cp.ID {
		t.Fatalf("latest compaction = (%+v, %v, %v)", latestCP, found, err)
	}

	// Thread settings round-trip.
	pausedAt := now.Add(time.Minute)
	settings, err := cs.UpsertThreadSettings(ctx, chat.ThreadSettings{
		ProjectID:          "proj-1",
		ThreadID:           "thr-1",
		DefaultAddressing:  chat.DefaultAddressAll,
		ActiveBots:         []bots.BotID{"architect", "coder"},
		MaxBotHops:         6,
		MaxConcurrentBots:  2,
		ConsecutiveBotHops: 6,
		Paused:             true,
		PauseReason:        "hop limit reached",
		PausedAt:           &pausedAt,
		Version:            1,
		UpdatedAt:          now,
	})
	if err != nil {
		t.Fatalf("upsert thread settings: %v", err)
	}
	gotSettings, found, err := cs.GetThreadSettings(ctx, "proj-1", "thr-1")
	if err != nil || !found || !gotSettings.Paused || gotSettings.ConsecutiveBotHops != 6 || len(gotSettings.ActiveBots) != 2 {
		t.Fatalf("get thread settings = (%+v, %v, %v), want %+v", gotSettings, found, err, settings)
	}

	// ListGlobalHomeConversations returns homeConv only.
	homes, err := cs.ListGlobalHomeConversations(ctx)
	if err != nil || len(homes) != 1 || homes[0].ID != homeConv.ID {
		t.Fatalf("global home convs = (%+v, %v)", homes, err)
	}
}
