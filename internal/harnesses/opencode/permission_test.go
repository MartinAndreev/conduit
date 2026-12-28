package opencode

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

const clientAuth = "Basic the-run-client"

// fakeOpenCode is the session's own server as the gate sees it. Rejecting one
// request drops every open request of the session, as OpenCode does.
type fakeOpenCode struct {
	*httptest.Server
	mu      sync.Mutex
	open    map[string]string // request ID to its JSON
	replies []string
}

func newFakeOpenCode(t *testing.T, requests map[string]string) *fakeOpenCode {
	t.Helper()
	fake := &fakeOpenCode{open: requests}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/session/{session}/permission", func(w http.ResponseWriter, _ *http.Request) {
		var ids []string
		_ = lockscope.WithMutexLock(&fake.mu, func() error {
			for id := range fake.open {
				ids = append(ids, fmt.Sprintf(`{"id":%q}`, id))
			}
			return nil
		})
		_, _ = fmt.Fprintf(w, `{"data":[%s]}`, strings.Join(ids, ","))
	})
	mux.HandleFunc("GET /api/session/{session}/permission/{id}", func(w http.ResponseWriter, r *http.Request) {
		var request string
		_ = lockscope.WithMutexLock(&fake.mu, func() error {
			request = fake.open[r.PathValue("id")]
			return nil
		})
		if request == "" {
			http.NotFound(w, r)
			return
		}
		_, _ = fmt.Fprintf(w, `{"data":%s}`, request)
	})
	mux.HandleFunc("GET /api/session/{session}/message/{id}", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"data":{"content":[{"type":"text","id":"call-1"},{"type":"tool","id":"call-1","name":"shell","state":{"input":{"command":"cd /etc && ls"}}}]}}`)
	})
	mux.HandleFunc("POST /api/session/{session}/permission/{id}/reply", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		found := false
		_ = lockscope.WithMutexLock(&fake.mu, func() error {
			if _, found = fake.open[r.PathValue("id")]; !found {
				return nil
			}
			fake.replies = append(fake.replies, r.PathValue("id")+" "+string(body))
			delete(fake.open, r.PathValue("id"))
			if strings.Contains(string(body), "reject") {
				clear(fake.open)
			}
			return nil
		})
		if !found {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /api/event", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "data: first\n\n")
		_ = http.NewResponseController(w).Flush()
		<-r.Context().Done()
	})
	fake.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != clientAuth {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(fake.Close)
	return fake
}

func (f *fakeOpenCode) answered() []string {
	var replies []string
	_ = lockscope.WithMutexLock(&f.mu, func() error {
		replies = slices.Clone(f.replies)
		return nil
	})
	return replies
}

func externalRequest(id string) string {
	return fmt.Sprintf(`{"id":%q,"sessionID":"native-session","action":"external_directory","resources":["/etc/*"],"source":{"messageID":"msg-1","id":"call-1"}}`, id)
}

func openAskSession(t *testing.T, fake *fakeOpenCode) (*session, *fakeControl, *fakeLauncher, provider.EventStream) {
	t.Helper()
	info := fakeServerInfo()
	info.URLs = []string{fake.URL}
	control, launcher := &fakeControl{info: &info}, &fakeLauncher{}
	adapter := New(withFakeServer(Config{Control: control, Launcher: launcher, serverLauncher: &fakeServerLauncher{script: "server listening on " + fake.URL + "\n"}}))
	request := openRequest()
	request.Workspace.Writable = true
	request.PermissionMode = provider.PermissionAsk
	opened, err := adapter.OpenSession(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = opened.Session.Close(context.Background(), provider.CloseSessionRequest{Session: opened.Session.Ref()})
	})
	stream, err := opened.Session.Events(context.Background(), provider.EventCursor{})
	if err != nil {
		t.Fatal(err)
	}
	return opened.Session.(*session), control, launcher, stream
}

// clientCall sends what `opencode run` would send to the server it knows.
func clientCall(t *testing.T, s *session, method, path, auth, body string) *http.Response {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	request, err := http.NewRequestWithContext(ctx, method, s.runEndpoint().URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", auth)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = response.Body.Close() })
	return response
}

func autoReject(t *testing.T, s *session, id, auth string) int {
	t.Helper()
	return clientCall(t, s, http.MethodPost, "/api/session/native-session/permission/"+id+"/reply", auth, `{"decision":"reject"}`).StatusCode
}

func receiveBody[T provider.EventBody](t *testing.T, stream provider.EventStream) T {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		event, err := stream.Receive(ctx)
		if err != nil {
			t.Fatalf("no %T: %v", *new(T), err)
		}
		if body, ok := event.Body().(T); ok {
			return body
		}
	}
}

func respond(s *session, id provider.PermissionID, decision provider.PermissionDecision) error {
	_, err := s.RespondPermission(context.Background(), provider.PermissionResponse{RequestID: "answer", Session: s.Ref(), PermissionID: id, Decision: decision})
	return err
}

func isStale(err error) bool {
	var providerErr *provider.ProviderError
	return errors.As(err, &providerErr) && providerErr.Code == provider.ErrorStaleBinding
}

func TestAutomaticRejectionBecomesAQuestionToTheHuman(t *testing.T) {
	fake := newFakeOpenCode(t, map[string]string{"per-1": externalRequest("per-1")})
	s, control, _, stream := openAskSession(t, fake)
	if !control.create.AsksPermission || control.create.ReadOnly {
		t.Fatalf("session was created with %+v", control.create)
	}
	for range 2 { // The client may answer the same request twice.
		if status := autoReject(t, s, "per-1", clientAuth); status != http.StatusNoContent {
			t.Fatalf("client got status %d", status)
		}
	}
	asked := receiveBody[provider.PermissionRequestedEvent](t, stream)
	want := provider.PermissionScope{Kind: provider.PermissionScopeProcess, Resource: "cd /etc && ls\n(reaches outside the workspace: /etc/*)"}
	if asked.Scope != want {
		t.Fatalf("scope = %+v, want %+v", asked.Scope, want)
	}
	if replies := fake.answered(); len(replies) != 0 {
		t.Fatalf("OpenCode was answered before the human: %v", replies)
	}
	if err := respond(s, asked.PermissionID, provider.PermissionAllowOnce); err != nil {
		t.Fatal(err)
	}
	if replies := fake.answered(); !slices.Equal(replies, []string{`per-1 {"decision":"once"}`}) {
		t.Fatalf("replies = %v", replies)
	}
	if err := respond(s, asked.PermissionID, provider.PermissionAllowOnce); !isStale(err) {
		t.Fatalf("second answer err = %v", err)
	}
}

func TestDismissTellsTheModelAndWithdrawsRequestsDroppedWithIt(t *testing.T) {
	fake := newFakeOpenCode(t, map[string]string{"per-1": externalRequest("per-1"), "per-2": externalRequest("per-2")})
	s, _, _, stream := openAskSession(t, fake)
	autoReject(t, s, "per-1", clientAuth)
	first := receiveBody[provider.PermissionRequestedEvent](t, stream)
	autoReject(t, s, "per-2", clientAuth)
	second := receiveBody[provider.PermissionRequestedEvent](t, stream)

	if err := respond(s, first.PermissionID, provider.PermissionDenyOnce); err != nil {
		t.Fatal(err)
	}
	replies := fake.answered()
	if len(replies) != 1 {
		t.Fatalf("replies = %v", replies)
	}
	var body struct{ Decision, Message string }
	if err := json.Unmarshal([]byte(strings.TrimPrefix(replies[0], "per-1 ")), &body); err != nil || body.Decision != "reject" || body.Message == "" {
		t.Fatalf("reply = %s, err = %v", replies[0], err)
	}
	if withdrawn := receiveBody[provider.PermissionWithdrawnEvent](t, stream); withdrawn.PermissionID != second.PermissionID {
		t.Fatalf("withdrawn = %+v, want %s", withdrawn, second.PermissionID)
	}
	if err := respond(s, second.PermissionID, provider.PermissionAllowOnce); !isStale(err) {
		t.Fatalf("late answer err = %v", err)
	}
}

func TestGateReportsOnlyRequestsThatTheServerConfirms(t *testing.T) {
	fake := newFakeOpenCode(t, map[string]string{"per-1": externalRequest("per-1")})
	s, _, _, _ := openAskSession(t, fake)
	if status := autoReject(t, s, "per-1", "Basic somebody-else"); status != http.StatusUnauthorized {
		t.Fatalf("foreign caller got status %d", status)
	}
	if status := autoReject(t, s, "per-gone", clientAuth); status != http.StatusNotFound {
		t.Fatalf("unknown request got status %d", status)
	}
	if ids := s.permissions.TakeWhere(func(nativePermission) bool { return true }); len(ids) != 0 {
		t.Fatalf("reported %v", ids)
	}
}

func TestGatePassesEventsWithoutDelay(t *testing.T) {
	fake := newFakeOpenCode(t, nil)
	s, _, _, _ := openAskSession(t, fake)
	response := clientCall(t, s, http.MethodGet, "/api/event", clientAuth, "")
	if line, err := bufio.NewReader(response.Body).ReadString('\n'); err != nil || line != "data: first\n" {
		t.Fatalf("line = %q, err = %v", line, err)
	}
}

func TestOnlyTheRunClientOfAnAskingSessionUsesTheGate(t *testing.T) {
	fake := newFakeOpenCode(t, nil)
	s, control, launcher, _ := openAskSession(t, fake)
	request := openRequest()
	if _, err := s.StartTurn(context.Background(), provider.StartTurnRequest{Session: s.Ref(), Assignment: request.Assignment, ResultContract: request.ResultContract}); err != nil {
		t.Fatal(err)
	}
	if s.gate.url == fake.URL || !containsPair(launcher.spec.Args, "--server", s.gate.url) {
		t.Fatalf("run args = %q, gate = %s", launcher.spec.Args, s.gate.url)
	}
	if control.create.Server.URL != fake.URL {
		t.Fatalf("control uses %s, want the server itself", control.create.Server.URL)
	}
}

func TestGateClosesWithTheSession(t *testing.T) {
	s, _, _, _ := openAskSession(t, newFakeOpenCode(t, nil))
	gate := s.gate.url
	if _, err := s.Close(context.Background(), provider.CloseSessionRequest{Session: s.Ref()}); err != nil {
		t.Fatal(err)
	}
	if response, err := http.Get(gate); err == nil {
		_ = response.Body.Close()
		t.Fatal("the gate still listens after Close")
	}
}

func TestSessionThatMayNotAskHasNoGate(t *testing.T) {
	tests := map[string]struct {
		mode     provider.PermissionMode
		writable bool
	}{
		"deny mode":          {provider.PermissionDeny, true},
		"read-only ask mode": {provider.PermissionAsk, false},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			control := &fakeControl{}
			request := openRequest()
			request.PermissionMode, request.Workspace.Writable = tt.mode, tt.writable
			opened, err := New(withFakeServer(Config{Control: control, Launcher: &fakeLauncher{}})).OpenSession(context.Background(), request)
			if err != nil {
				t.Fatal(err)
			}
			s := opened.Session.(*session)
			if s.gate != nil || control.create.AsksPermission || control.create.ReadOnly == tt.writable {
				t.Fatalf("gate = %v, create = %+v", s.gate, control.create)
			}
			if err := respond(s, "any", provider.PermissionAllowOnce); err == nil {
				t.Fatal("a session without a gate accepted an answer")
			}
		})
	}
}

func TestSessionRulesForEveryWorkspaceKind(t *testing.T) {
	tests := map[string]struct {
		request CreateSessionRequest
		want    map[string]string
	}{
		"writable": {CreateSessionRequest{}, map[string]string{"*": "allow", "external_directory": "deny", "webfetch": "deny", "websearch": "deny", "question": "deny"}},
		"asking":   {CreateSessionRequest{AsksPermission: true}, map[string]string{"*": "allow", "external_directory": "ask", "webfetch": "ask", "websearch": "ask", "question": "deny"}},
		// Read-only wins over asking, and stops commands under both names.
		"read-only": {CreateSessionRequest{ReadOnly: true, AsksPermission: true}, map[string]string{
			"*": "allow", "edit": "deny", "write": "deny", "patch": "deny", "bash": "deny", "shell": "deny",
			"external_directory": "deny", "webfetch": "deny", "websearch": "deny", "question": "deny",
		}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			launcher := &fakeLauncher{output: `{"data":{"id":"native-session"}}`}
			control := &cliControl{executable: "opencode", launcher: launcher}
			tt.request.Server, tt.request.Directory = testEndpoint, "/work"
			if _, _, err := control.CreateSession(context.Background(), tt.request); err != nil {
				t.Fatal(err)
			}
			var payload struct {
				Permissions []struct{ Action, Effect string }
			}
			data := launcher.spec.Args[slices.Index(launcher.spec.Args, "--data")+1]
			if err := json.Unmarshal([]byte(data), &payload); err != nil {
				t.Fatal(err)
			}
			if payload.Permissions[0].Action != "*" {
				t.Fatal("the last matching rule wins, so allow-all must come first")
			}
			got := map[string]string{}
			for _, rule := range payload.Permissions {
				got[rule.Action] = rule.Effect
			}
			if fmt.Sprint(got) != fmt.Sprint(tt.want) {
				t.Fatalf("rules = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestDescribePermissionShowsTheConcreteTarget(t *testing.T) {
	tests := []struct {
		name, action, tool, input string
		resources                 []string
		want                      provider.PermissionScope
	}{
		{"file", "external_directory", "read", `{"path":"/etc/hosts"}`, []string{"/etc/*"}, provider.PermissionScope{Kind: provider.PermissionScopeFilesystem, Resource: "read /etc/hosts"}},
		{"unreadable call", "external_directory", "", ``, []string{"/etc/*"}, provider.PermissionScope{Kind: provider.PermissionScopeFilesystem, Resource: "/etc/*"}},
		{"page", "webfetch", "webfetch", `{"url":"https://a.test/x"}`, []string{"https://a.test/x"}, provider.PermissionScope{Kind: provider.PermissionScopeNetwork, Resource: "https://a.test/x"}},
		{"search", "websearch", "websearch", `{"query":"go 1.26"}`, nil, provider.PermissionScope{Kind: provider.PermissionScopeNetwork, Resource: "search the web for: go 1.26"}},
		{"other", "deploy", "deploy", `[]`, []string{"prod"}, provider.PermissionScope{Kind: provider.PermissionScopeOther, Resource: "deploy prod"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, _ := describePermission(nativePermission{Action: tt.action, Resources: tt.resources, toolName: tt.tool, toolInput: json.RawMessage(tt.input)})
			if got != tt.want {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestSameNativeModelTreatsDefaultVariantAsNone(t *testing.T) {
	model := provider.ModelSelection{ProviderID: "p", ModelID: "m"}
	with := func(variant string) provider.ModelSelection {
		selection := model
		selection.Variant = variant
		return selection
	}
	if !sameNativeModel(with("default"), model) || sameNativeModel(with("high"), model) || sameNativeModel(provider.ModelSelection{ProviderID: "p", ModelID: "other"}, model) {
		t.Fatal("only the variant \"default\" equals no variant")
	}
}
