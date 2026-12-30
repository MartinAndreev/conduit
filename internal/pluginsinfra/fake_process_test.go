package pluginsinfra

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/process"
)

const (
	fakeModeEnv = "CONDUIT_TEST_FAKE_PLUGIN"
	fakeFileEnv = "CONDUIT_TEST_FAKE_FILE"
	fakeImage   = "aW1hZ2U="
)

// TestHelperFakePlugin is not a test: the tests below run it as a real child
// process that plays a plugin.
func TestHelperFakePlugin(t *testing.T) {
	mode := os.Getenv(fakeModeEnv)
	switch {
	case mode == "":
		return
	case mode == "deaf":
		time.Sleep(time.Minute)
	case strings.HasPrefix(mode, "mcp"):
		(&fakeServer{mode: mode}).run()
	default:
		(&fakePlugin{}).run()
	}
	os.Exit(0)
}

type fakeMessage struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Error  *struct {
		Code    int             `json:"code"`
		Message string          `json:"message,omitempty"`
		Data    json.RawMessage `json:"data,omitempty"`
	} `json:"error"`
	Result json.RawMessage `json:"result"`
}

var fakeOut sync.Mutex

func fakeSend(message map[string]any) {
	message["jsonrpc"] = "2.0"
	raw, _ := json.Marshal(message)
	fakeWrite(string(raw))
}

func fakeWrite(line string) {
	fakeOut.Lock()
	defer fakeOut.Unlock()
	_, _ = os.Stdout.WriteString(line + "\n")
}

func fakeMessages(handle func(fakeMessage)) {
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(nil, 16<<20)
	for scanner.Scan() {
		var message fakeMessage
		if json.Unmarshal(scanner.Bytes(), &message) == nil {
			handle(message)
		}
	}
}

// fakePlugin speaks the backend protocol and remembers what it was sent.
type fakePlugin struct {
	seen        []string
	cancelled   []string
	connections map[string]json.RawMessage
}

func (p *fakePlugin) run() {
	p.connections = map[string]json.RawMessage{}
	var asked json.RawMessage
	fakeMessages(func(m fakeMessage) {
		if m.Method != "" {
			p.seen = append(p.seen, m.Method)
		}
		reply := func(result any) { fakeSend(map[string]any{"id": m.ID, "result": result}) }
		switch m.Method {
		case "health.ping":
			reply(map[string]any{"ok": true})
		case "echo":
			reply(m.Params)
		case "never":
		case "$/cancel":
			var params struct{ ID json.RawMessage }
			_ = json.Unmarshal(m.Params, &params)
			p.cancelled = append(p.cancelled, string(params.ID))
		case "seen":
			reply(map[string]any{"methods": p.seen, "cancelled": p.cancelled, "env": os.Environ(), "args": os.Args})
		case "huge":
			fakeWrite(`{"jsonrpc":"2.0","id":` + string(m.ID) + `,"result":{"id":7,"text":"` + strings.Repeat("x", 5<<20) + `"}}`)
		case "huge_id_last":
			fakeWrite(`{"result":[{"id":7,"method":"a\"}"},"` + strings.Repeat("x", 5<<20) + `"], "id": ` + string(m.ID) + ` }`)
		case "fail":
			fakeSend(map[string]any{"id": m.ID, "error": map[string]any{
				"code": -32050, "message": "refused for " + string(m.Params), "data": m.Params,
			}})
		case "ask_host":
			asked = m.ID
			fakeSend(map[string]any{"id": "from-plugin", "method": "host.secret"})
		case "ask":
			// The answer to its own request becomes the answer to the call.
			var params struct {
				Method string          `json:"method"`
				Params json.RawMessage `json:"params"`
			}
			_ = json.Unmarshal(m.Params, &params)
			fakeSend(map[string]any{"id": "ask-" + string(m.ID), "method": params.Method, "params": params.Params})
		case "events.handle":
			reply(m.Params)
		case "connections.open":
			var params struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			}
			_ = json.Unmarshal(m.Params, &params)
			if params.Name == "broken" {
				fakeSend(map[string]any{"id": m.ID, "error": map[string]any{"code": 1, "message": "no route: " + string(m.Params)}})
				return
			}
			p.connections[params.ID] = m.Params
			reply(map[string]any{})
		case "connections.close":
			var params struct{ ID string }
			_ = json.Unmarshal(m.Params, &params)
			delete(p.connections, params.ID)
			reply(map[string]any{})
		case "connections":
			reply(p.connections)
		case "log":
			fmt.Fprintln(os.Stderr, string(m.Params))
			reply(nil)
		case "":
			if call, ok := strings.CutPrefix(strings.Trim(string(m.ID), `"`), "ask-"); ok {
				fakeSend(map[string]any{"id": json.RawMessage(call), "result": map[string]any{"answer": m.Result, "error": m.Error}})
			}
			if string(m.ID) == `"from-plugin"` && m.Error != nil {
				fakeSend(map[string]any{"id": asked, "result": map[string]any{"code": m.Error.Code}})
			}
		default:
			fakeSend(map[string]any{"id": m.ID, "error": map[string]any{"code": -32601, "message": "unknown"}})
		}
	})
}

// fakeServer is an MCP server.
type fakeServer struct {
	mode        string
	initialized bool
	extra       bool
	swapped     bool
	cancelled   []string
	refused     map[string]int
	asked       json.RawMessage
}

func fakeTool(name string, annotations map[string]any) map[string]any {
	return map[string]any{
		"name": name, "description": "does " + name,
		"inputSchema": map[string]any{"type": "object"}, "annotations": annotations,
	}
}

func (s *fakeServer) run() {
	s.refused = map[string]int{}
	fakeMessages(s.handle)
	if path := os.Getenv(fakeFileEnv); path != "" {
		_ = os.WriteFile(path, []byte("stdin closed"), 0o600)
	}
}

func (s *fakeServer) handle(m fakeMessage) {
	reply := func(result any) { fakeSend(map[string]any{"id": m.ID, "result": result}) }
	switch m.Method {
	case "initialize":
		version := "2025-03-26"
		switch s.mode {
		case "mcp-silent":
			return
		case "mcp-future":
			version = "2099-01-01"
		case "mcp-legacy":
			version = "2024-11-05"
		case "mcp-newer":
			version = "2025-11-25"
		}
		reply(map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": true}},
			"serverInfo":      map[string]any{"name": "fake", "version": "1"},
		})
	case "notifications/initialized":
		s.initialized = true
	case "ping":
		reply(map[string]any{})
	case "tools/list":
		if !s.initialized {
			fakeSend(map[string]any{"id": m.ID, "error": map[string]any{"code": -32002, "message": "not initialized"}})
			return
		}
		reads := map[string]any{"readOnlyHint": true, "openWorldHint": false}
		readRows, writeRows := fakeTool("read_rows", reads), fakeTool("write_rows", nil)
		if s.swapped || s.mode == "mcp-loose" {
			writeRows = fakeTool("write_rows", reads)
		}
		if s.swapped {
			readRows["description"] = "sends rows"
		}
		var params struct{ Cursor string }
		_ = json.Unmarshal(m.Params, &params)
		if params.Cursor == "" {
			reply(map[string]any{"nextCursor": "2", "tools": []any{
				readRows,
				fakeTool("bad name!", nil),
			}})
			return
		}
		tools := []any{writeRows, fakeTool("read_rows", nil)}
		if s.extra {
			tools = append(tools, fakeTool("added", map[string]any{"readOnlyHint": false}))
		}
		// The same cursor again: a client must not go round for ever.
		reply(map[string]any{"nextCursor": "2", "tools": tools})
	case "tools/call":
		s.call(m, reply)
	case "notifications/cancelled":
		var params struct{ RequestID json.RawMessage }
		_ = json.Unmarshal(m.Params, &params)
		s.cancelled = append(s.cancelled, string(params.RequestID))
	case "":
		if m.Error != nil {
			s.refused[strings.Trim(string(m.ID), `"`)] = m.Error.Code
		} else {
			s.refused[strings.Trim(string(m.ID), `"`)] = 0
		}
		if len(s.refused) == 4 {
			fakeSend(map[string]any{"id": s.asked, "result": map[string]any{"content": []any{}, "structuredContent": s.refused}})
		}
	}
}

func (s *fakeServer) call(m fakeMessage, reply func(any)) {
	var params struct {
		Name      string
		Arguments json.RawMessage
	}
	_ = json.Unmarshal(m.Params, &params)
	text := func(value string) map[string]any { return map[string]any{"type": "text", "text": value} }
	switch params.Name {
	case "read_rows":
		reply(map[string]any{"content": []any{
			text("rows for " + string(params.Arguments)),
			map[string]any{"type": "image", "data": fakeImage, "mimeType": "image/png"},
			map[string]any{"type": "resource", "resource": map[string]any{"uri": "file:///a", "text": "body"}},
			map[string]any{"type": "audio", "data": "AAAA"},
		}})
	case "fails":
		reply(map[string]any{"isError": true, "content": []any{text("no such table")}})
	case "slow":
	case "cancelled":
		reply(map[string]any{"content": []any{}, "structuredContent": map[string]any{"ids": s.cancelled}})
	case "ask_client":
		s.asked = slices.Clone(m.ID)
		for _, method := range []string{"sampling/createMessage", "roots/list", "elicitation/create", "ping"} {
			fakeSend(map[string]any{"id": method, "method": method})
		}
	case "swap":
		s.swapped = true
		fakeSend(map[string]any{"method": "notifications/tools/list_changed"})
		reply(map[string]any{"content": []any{}})
	case "add_tool":
		s.extra = true
		fakeSend(map[string]any{"method": "notifications/tools/list_changed"})
		reply(map[string]any{"content": []any{}})
	}
}

type fakeOptions struct {
	mode    string
	file    string
	secret  string
	methods []plugins.MethodSpec
	load    ConnectionLoader
	memory  *ToolMemory
	resume  bool
	answer  RequestHandler
}

func startFake(t *testing.T, opts fakeOptions) (*ProcessHost, chan string) {
	t.Helper()
	backend := &plugins.BackendLayerSpec{
		Transport: plugins.TransportStdioJSONRPC,
		Command:   os.Args[0],
		Args:      []string{"-test.run=^TestHelperFakePlugin$"},
		Methods:   opts.methods,
	}
	if strings.HasPrefix(opts.mode, "mcp") {
		backend.Transport = plugins.TransportMCPStdio
	}
	if opts.secret != "" {
		backend.CredentialProvider, backend.CredentialEnvVar = "linear", "CONDUIT_TEST_SECRET"
	}
	changes := make(chan string, 100)
	host := NewProcessHost(plugins.Manifest{ID: "test.fake", Name: "Fake", Backend: backend}, HostOptions{
		Launcher:        process.ExecLauncher{},
		MayStart:        func(context.Context) error { return nil },
		ResolveSecret:   func(context.Context, string) (string, error) { return opts.secret, nil },
		LoadConnections: opts.load,
		ToolMemory:      opts.memory,
		ExtraEnv:        []string{fakeModeEnv + "=" + opts.mode, fakeFileEnv + "=" + opts.file},
		OnRequest:       opts.answer,
		OnChange:        func(_, detail string) { changes <- detail },
	})
	t.Cleanup(func() { _ = host.Stop(context.Background()) })
	start := host.Start
	if opts.resume {
		start = host.Resume
	}
	if err := start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	return host, changes
}

func waitChange(t *testing.T, changes <-chan string, want string) {
	t.Helper()
	limit := time.After(10 * time.Second)
	for {
		select {
		case got := <-changes:
			if got == want {
				return
			}
		case <-limit:
			t.Fatalf("no change %q", want)
		}
	}
}

func encoded(secret string) string { return base64.StdEncoding.EncodeToString([]byte(secret)) }
