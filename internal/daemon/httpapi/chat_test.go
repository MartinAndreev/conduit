package httpapi_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	appbots "github.com/MartinAndreev/conduit/internal/app/bots"
	appchat "github.com/MartinAndreev/conduit/internal/app/chat"
	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	domainbots "github.com/MartinAndreev/conduit/internal/bots"
	"github.com/MartinAndreev/conduit/internal/botsinfra"
	domainchat "github.com/MartinAndreev/conduit/internal/chat"
	"github.com/MartinAndreev/conduit/internal/chatinfra"
	"github.com/MartinAndreev/conduit/internal/configuration"
	"github.com/MartinAndreev/conduit/internal/daemon/client"
	"github.com/MartinAndreev/conduit/internal/daemon/httpapi"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/lock"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
	"github.com/MartinAndreev/conduit/internal/testtemp"
)

type stubChatExecutor struct{}

func (stubChatExecutor) RunBotTurn(_ context.Context, req appchat.BotTurnRequest) (appchat.BotTurnResult, error) {
	return appchat.BotTurnResult{
		ReplyText: "Reply from " + req.Bot.Handle,
		SessionID: "sess-http",
		RunID:     "run-http",
	}, nil
}

func TestDaemonChatGroupDMHomeAttachmentsSlashAndPauseAPI(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	home, err := os.MkdirTemp(testtemp.Root(), "cnd-chat-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	dataDir := filepath.Join(home, ".conduit")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	store, err := turso.Open(ctx, filepath.Join(dataDir, "conduit.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	localBots := botsinfra.NewLocalStore(dataDir)
	if err := localBots.WriteLocalMappings(ctx, domainbots.LocalMappingConfig{
		SchemaVersion: domainbots.CurrentMappingSchemaVersion,
		Bots: map[domainbots.BotID]domainbots.LocalMappingEntry{
			"architect": {HarnessID: configuration.Antigravity, ModelID: "gemini-pro"},
			"coder":     {HarnessID: configuration.Codex, ModelID: "gpt-5"},
		},
	}); err != nil {
		t.Fatal(err)
	}

	paths, err := lock.ResolvePaths(ctx, func() (string, error) { return home, nil })
	if err != nil {
		t.Fatal(err)
	}
	svc, err := appdaemon.New(appdaemon.Config{
		Locker:     testDataDirLocker{paths: paths},
		ListenAddr: "127.0.0.1:0",
	})
	if err != nil {
		t.Fatal(err)
	}
	botsSvc := appbots.Service{
		Local:   localBots,
		Repo:    botsinfra.RepoLoader{},
		Trust:   store.BotTrust(),
		History: store.BotMemoryHistory(),
	}
	chatSvc := appchat.NewService(appchat.Service{
		Store:    store.Chat(),
		Blobs:    chatinfra.NewAttachmentStore(dataDir),
		Bots:     botsSvc,
		Executor: stubChatExecutor{},
		PublishLive: func(kind string, payload any) {
			_, _ = svc.Bus().Publish(kind, payload)
		},
	})
	svc.SetBots(botsSvc)
	svc.SetChat(chatSvc)

	srv := httpapi.NewServer(svc, httpapi.Options{})
	info, err := svc.Start(ctx, srv)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Shutdown(context.Background())

	cl, err := client.New(info, client.Options{PreferUnixSocket: false})
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()

	// 1. Open Group Chat, Thread Private DM, and Global Bot Home Chat.
	groupConv, err := cl.OpenGroupChat(ctx, "proj-1", "thr-1")
	if err != nil || groupConv.Mode != domainchat.ModeGroup {
		t.Fatalf("OpenGroupChat = (%+v, %v)", groupConv, err)
	}
	dmConv, err := cl.OpenThreadDM(ctx, "proj-1", "thr-1", "architect")
	if err != nil || dmConv.Mode != domainchat.ModeThreadDM || dmConv.DMBotID != "architect" {
		t.Fatalf("OpenThreadDM = (%+v, %v)", dmConv, err)
	}
	homeConv, err := cl.OpenGlobalHomeChat(ctx, "coder")
	if err != nil || homeConv.Mode != domainchat.ModeGlobalHome || homeConv.DMBotID != "coder" {
		t.Fatalf("OpenGlobalHomeChat = (%+v, %v)", homeConv, err)
	}

	// 2. Upload image attachments and verify both codex-mapped @coder and antigravity-mapped @architect accept images.
	attCoder, err := cl.UploadChatAttachment(ctx, groupConv.ID, "wireframe-coder.png", "image/png", []byte("png-data-coder"))
	if err != nil {
		t.Fatalf("UploadChatAttachment(coder): %v", err)
	}
	coderRes, err := cl.SendChatMessage(ctx, groupConv.ID, appchat.SendMessageRequest{
		AuthorID:      "martin",
		Content:       "@coder look at wireframe",
		AttachmentIDs: []string{attCoder.ID},
	})
	if err != nil || len(coderRes.BotMessages) != 1 {
		t.Fatalf("SendChatMessage to @coder = (%+v, %v)", coderRes, err)
	}
	att, err := cl.UploadChatAttachment(ctx, groupConv.ID, "wireframe.png", "image/png", []byte("png-data"))
	if err != nil {
		t.Fatalf("UploadChatAttachment: %v", err)
	}
	sendRes, err := cl.SendChatMessage(ctx, groupConv.ID, appchat.SendMessageRequest{
		AuthorID:      "martin",
		Content:       "@architect look at wireframe",
		AttachmentIDs: []string{att.ID},
	})
	if err != nil || len(sendRes.BotMessages) != 1 {
		t.Fatalf("SendChatMessage to @architect = (%+v, %v)", sendRes, err)
	}

	// 3. Slash command palette endpoint.
	cmds, err := cl.ListSlashCommands(ctx, domainchat.ModeGroup, "proj-1", "/")
	if err != nil {
		t.Fatalf("ListSlashCommands: %v", err)
	}
	var names []string
	for _, it := range cmds {
		names = append(names, it.Command)
	}
	if !slices.Contains(names, "/compact") || !slices.Contains(names, "/architect-researcher") {
		t.Fatalf("unexpected slash palette: %v", names)
	}

	// 4. Pause & resume thread and verify HTTP snapshot.
	if err := cl.PauseThreadChat(ctx, "proj-1", "thr-1", "checking", true); err != nil {
		t.Fatalf("PauseThreadChat: %v", err)
	}
	snap, err := cl.GetThreadChatSnapshot(ctx, "proj-1", "thr-1", 50)
	if err != nil || !snap.Settings.Paused || len(snap.PrivateDMs) != 1 {
		t.Fatalf("GetThreadChatSnapshot = (%+v, %v)", snap, err)
	}
	resumed, err := cl.ResumeThreadChat(ctx, "proj-1", "thr-1")
	if err != nil || resumed.Paused {
		t.Fatalf("ResumeThreadChat = (%+v, %v)", resumed, err)
	}

	// 5. Global Pause / Resume.
	gState, err := cl.PauseGlobalChat(ctx, "maintenance", true)
	if err != nil || !gState.Paused {
		t.Fatalf("PauseGlobalChat = (%+v, %v)", gState, err)
	}
	gState, err = cl.ResumeGlobalChat(ctx)
	if err != nil || gState.Paused {
		t.Fatalf("ResumeGlobalChat = (%+v, %v)", gState, err)
	}
}
