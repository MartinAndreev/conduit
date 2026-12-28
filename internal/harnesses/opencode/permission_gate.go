package opencode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/MartinAndreev/conduit/internal/lockscope"
)

const (
	gateRequestTimeout  = 5 * time.Second
	maxGateResponseSize = 8 * 1024 * 1024
)

var errPermissionNotPending = errors.New("OpenCode no longer waits for this permission")

// permissionGate is a loopback proxy between `opencode run` and the session's
// own server. OpenCode has no option to leave permission requests open: run
// rejects each one at once (or, with --auto, allows everything). The gate holds
// back exactly those answers and reports the request instead; everything else
// passes unchanged. The server still enforces every permission, and it still
// authenticates every caller: the gate acts only on a request that the server
// accepts with the caller's own credentials.
type permissionGate struct {
	url       string
	server    *url.URL
	transport *http.Transport
	listener  *http.Server
	served    chan struct{}
	onAsk     func(nativePermission)

	mu sync.Mutex
	// asked holds the request IDs already reported; run may answer twice.
	asked map[string]struct{}
}

// nativePermission is a request that OpenCode holds open, with what is needed
// to answer it.
type nativePermission struct {
	ID        string   `json:"id"`
	SessionID string   `json:"sessionID"`
	Action    string   `json:"action"`
	Resources []string `json:"resources"`
	Message   string   `json:"message"`
	Source    struct {
		MessageID string `json:"messageID"`
		ID        string `json:"id"`
	} `json:"source"`

	// toolName and toolInput describe the call that needs the permission. They
	// are empty when OpenCode does not report it.
	toolName  string
	toolInput json.RawMessage
	// authorization is the header that the server accepted.
	authorization string
}

func newPermissionGate(serverURL string, onAsk func(nativePermission)) (*permissionGate, error) {
	server, err := url.Parse(serverURL)
	if err != nil {
		return nil, err
	}
	socket, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("listen for the OpenCode client: %w", err)
	}
	gate := &permissionGate{
		url:    "http://" + socket.Addr().String(),
		server: server,
		// A fresh transport uses no proxy from the environment.
		transport: &http.Transport{},
		served:    make(chan struct{}),
		onAsk:     onAsk,
		asked:     make(map[string]struct{}),
	}
	silent := log.New(io.Discard, "", 0)
	forward := &httputil.ReverseProxy{
		Rewrite:       func(r *httputil.ProxyRequest) { r.SetURL(server) },
		Transport:     gate.transport,
		FlushInterval: -1, // Events must reach the client at once.
		ErrorLog:      silent,
	}
	gate.listener = &http.Server{
		ErrorLog:          silent,
		ReadHeaderTimeout: gateRequestTimeout,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if sessionID, requestID, ok := permissionReplyTarget(r); ok {
				gate.holdReply(w, r, sessionID, requestID)
				return
			}
			forward.ServeHTTP(w, r)
		}),
	}
	go func() {
		defer close(gate.served)
		_ = gate.listener.Serve(socket) // Ends with ErrServerClosed in close.
	}()
	return gate, nil
}

// close stops the gate and every connection through it.
func (g *permissionGate) close() {
	_ = g.listener.Close()
	<-g.served
	g.transport.CloseIdleConnections()
}

func permissionReplyTarget(r *http.Request) (sessionID, requestID string, ok bool) {
	parts := strings.Split(r.URL.Path, "/") // "", api, session, <id>, permission, <id>, reply
	if r.Method != http.MethodPost || len(parts) != 7 || parts[1] != "api" || parts[2] != "session" || parts[4] != "permission" || parts[6] != "reply" {
		return "", "", false
	}
	return parts[3], parts[5], true
}

// holdReply reports the request that the client wanted to answer. The client
// gets the server's own refusal when the request cannot be read.
func (g *permissionGate) holdReply(w http.ResponseWriter, r *http.Request, sessionID, requestID string) {
	ctx, cancel := context.WithTimeout(r.Context(), gateRequestTimeout)
	defer cancel()
	request := nativePermission{authorization: r.Header.Get("Authorization")}
	status, err := g.get(ctx, request.authorization, &request, "session", sessionID, "permission", requestID)
	if err != nil {
		http.Error(w, "OpenCode permission request is not readable", http.StatusBadGateway)
		return
	}
	if status != http.StatusOK || request.ID != requestID || request.SessionID != sessionID {
		http.Error(w, "OpenCode permission request is not pending", max(status, http.StatusBadRequest))
		return
	}
	if g.markAsked(requestID) {
		request.toolName, request.toolInput = g.toolCall(ctx, request)
		g.onAsk(request)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (g *permissionGate) markAsked(requestID string) (first bool) {
	_ = lockscope.WithMutexLock(&g.mu, func() error {
		_, known := g.asked[requestID]
		g.asked[requestID] = struct{}{}
		first = !known
		return nil
	})
	return first
}

// toolCall reads the call behind a request: a command that leaves the workspace
// asks only for the directory, but a human must see the command.
func (g *permissionGate) toolCall(ctx context.Context, request nativePermission) (string, json.RawMessage) {
	if request.Source.MessageID == "" {
		return "", nil
	}
	var message struct {
		Content []struct {
			Type  string `json:"type"`
			ID    string `json:"id"`
			Name  string `json:"name"`
			State struct {
				Input json.RawMessage `json:"input"`
			} `json:"state"`
		} `json:"content"`
	}
	if status, err := g.get(ctx, request.authorization, &message, "session", request.SessionID, "message", request.Source.MessageID); err != nil || status != http.StatusOK {
		return "", nil
	}
	for _, part := range message.Content {
		if part.Type == "tool" && part.ID == request.Source.ID {
			return part.Name, part.State.Input
		}
	}
	return "", nil
}

// answer delivers a human decision for one request.
func (g *permissionGate) answer(ctx context.Context, request nativePermission, decision, message string) (sent bool, err error) {
	body, err := json.Marshal(struct {
		Decision string `json:"decision"`
		Message  string `json:"message,omitempty"`
	}{decision, message})
	if err != nil {
		return false, err
	}
	response, err := g.do(ctx, http.MethodPost, request.authorization, body, "session", request.SessionID, "permission", request.ID, "reply")
	if err != nil {
		return true, err
	}
	defer response.Body.Close()
	switch {
	case response.StatusCode == http.StatusNotFound:
		return true, errPermissionNotPending
	case response.StatusCode/100 != 2:
		return true, fmt.Errorf("OpenCode refused the permission answer with status %d", response.StatusCode)
	}
	return true, nil
}

// pending returns the IDs of the requests that the session still holds open.
func (g *permissionGate) pending(ctx context.Context, request nativePermission) (map[string]struct{}, error) {
	var open []struct {
		ID string `json:"id"`
	}
	status, err := g.get(ctx, request.authorization, &open, "session", request.SessionID, "permission")
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("OpenCode refused to list permissions with status %d", status)
	}
	ids := make(map[string]struct{}, len(open))
	for _, item := range open {
		ids[item.ID] = struct{}{}
	}
	return ids, nil
}

// get decodes the "data" of a successful API answer into data.
func (g *permissionGate) get(ctx context.Context, authorization string, data any, path ...string) (int, error) {
	response, err := g.do(ctx, http.MethodGet, authorization, nil, path...)
	if err != nil {
		return 0, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return response.StatusCode, nil
	}
	envelope := struct {
		Data any `json:"data"`
	}{Data: data}
	return response.StatusCode, json.NewDecoder(io.LimitReader(response.Body, maxGateResponseSize)).Decode(&envelope)
}

func (g *permissionGate) do(ctx context.Context, method, authorization string, body []byte, path ...string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, method, g.server.JoinPath("api").String(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	request.URL = request.URL.JoinPath(escapeAll(path)...)
	if authorization != "" {
		request.Header.Set("Authorization", authorization)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	return g.transport.RoundTrip(request)
}

func escapeAll(segments []string) []string {
	escaped := make([]string, len(segments))
	for i, segment := range segments {
		escaped[i] = url.PathEscape(segment)
	}
	return escaped
}
