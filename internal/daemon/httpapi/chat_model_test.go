package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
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

func TestDaemonConversationModelSwitchHTTPAPI(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	home, err := os.MkdirTemp(testtemp.Root(), "cnd-model-*")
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
			"coder": {HarnessID: configuration.Codex, ModelID: "gpt-5", Variant: "medium"},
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
		DataDir:  dataDir,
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

	homeConv, err := cl.OpenGlobalHomeChat(ctx, "coder")
	if err != nil {
		t.Fatalf("OpenGlobalHomeChat: %v", err)
	}
	groupConv, err := cl.OpenGroupChat(ctx, "proj-1", "thr-1")
	if err != nil {
		t.Fatalf("OpenGroupChat: %v", err)
	}

	doReq := func(method, path string, body any) *http.Response {
		t.Helper()
		var rBody *bytes.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rBody = bytes.NewReader(b)
		} else {
			rBody = bytes.NewReader(nil)
		}
		req, err := http.NewRequestWithContext(ctx, method, info.HTTPURL+path, rBody)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+info.AuthToken)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	// GET default model for direct chat.
	resp := doReq(http.MethodGet, "/api/v1/conversations/"+homeConv.ID+"/model", nil)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET model status = %d", resp.StatusCode)
	}
	var got domainchat.ConversationModelView
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if !got.DirectChat || got.Overridden || got.Active.HarnessID != configuration.Codex || got.Active.ModelID != "gpt-5" {
		t.Fatalf("unexpected GET model view: %+v", got)
	}

	// PUT switch model.
	putResp := doReq(http.MethodPut, "/api/v1/conversations/"+homeConv.ID+"/model", map[string]any{
		"harness_id": "antigravity",
		"model_id":   "gemini-3-pro",
		"variant":    "high",
	})
	defer putResp.Body.Close()
	if putResp.StatusCode != http.StatusOK {
		t.Fatalf("PUT model status = %d", putResp.StatusCode)
	}
	var switched domainchat.ConversationModelView
	if err := json.NewDecoder(putResp.Body).Decode(&switched); err != nil {
		t.Fatal(err)
	}
	if !switched.Overridden || switched.Active.HarnessID != configuration.Antigravity || switched.Active.ModelID != "gemini-3-pro" || switched.Active.Variant != "high" {
		t.Fatalf("unexpected PUT model view: %+v", switched)
	}

	// DELETE resets override.
	delResp := doReq(http.MethodDelete, "/api/v1/conversations/"+homeConv.ID+"/model", nil)
	defer delResp.Body.Close()
	if delResp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE model status = %d", delResp.StatusCode)
	}
	var reset domainchat.ConversationModelView
	if err := json.NewDecoder(delResp.Body).Decode(&reset); err != nil {
		t.Fatal(err)
	}
	if reset.Overridden || reset.Active.HarnessID != configuration.Codex || reset.Active.ModelID != "gpt-5" {
		t.Fatalf("unexpected DELETE model view: %+v", reset)
	}

	// PUT on group chat returns 400 Bad Request.
	grpResp := doReq(http.MethodPut, "/api/v1/conversations/"+groupConv.ID+"/model", map[string]any{
		"harness_id": "claude",
		"model_id":   "claude-opus-4-6",
	})
	defer grpResp.Body.Close()
	if grpResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for group chat model override, got %d", grpResp.StatusCode)
	}

	// GET /context returns context window telemetry for direct chat.
	ctxResp := doReq(http.MethodGet, "/api/v1/conversations/"+homeConv.ID+"/context", nil)
	defer ctxResp.Body.Close()
	if ctxResp.StatusCode != http.StatusOK {
		t.Fatalf("GET context status = %d", ctxResp.StatusCode)
	}
	var ctxView domainchat.ConversationContextView
	if err := json.NewDecoder(ctxResp.Body).Decode(&ctxView); err != nil {
		t.Fatal(err)
	}
	if ctxView.ConversationID != homeConv.ID || !ctxView.AutoCompactEnabled || len(ctxView.Bots) != 1 {
		t.Fatalf("unexpected GET context view: %+v", ctxView)
	}

	// POST /compact with targeted bot_id on group chat succeeds cleanly.
	cmpResp := doReq(http.MethodPost, "/api/v1/conversations/"+groupConv.ID+"/compact", map[string]any{
		"bot_id": "coder",
	})
	defer cmpResp.Body.Close()
	if cmpResp.StatusCode != http.StatusOK {
		t.Fatalf("POST targeted compact status = %d", cmpResp.StatusCode)
	}
}
