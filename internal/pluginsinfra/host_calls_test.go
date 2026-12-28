package pluginsinfra

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/plugins"
)

func wantCode(t *testing.T, err error, code plugins.CallErrorCode) *plugins.CallError {
	t.Helper()
	var call *plugins.CallError
	if !errors.As(err, &call) || call.Code != code {
		t.Fatalf("got error %v (%#v), want code %s", err, err, code)
	}
	return call
}

type seenByFake struct {
	Methods   []string
	Cancelled []string
	Env       []string
	Args      []string
}

func seen(t *testing.T, host *ProcessHost) seenByFake {
	t.Helper()
	var out seenByFake
	if err := host.Call(t.Context(), "seen", nil, &out); err != nil {
		t.Fatalf("seen: %v", err)
	}
	return out
}

func TestTimeoutAndCancellationTellThePlugin(t *testing.T) {
	host, _ := startFake(t, fakeOptions{mode: "plugin", methods: []plugins.MethodSpec{{Name: "never", TimeoutMS: 80}}})

	started := time.Now()
	err := host.Call(t.Context(), "never", nil, nil)
	wantCode(t, err, plugins.CallTimeout)
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(started) > 5*time.Second {
		t.Fatalf("the declared timeout did not count: %v after %s", err, time.Since(started))
	}

	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(20*time.Millisecond, cancel)
	if _, err = host.CallDeclared(ctx, "never", nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want a cancelled call", err)
	}
	wantCode(t, err, plugins.CallCancelled)

	if got := seen(t, host); !slices.Equal(got.Cancelled, []string{"1", "2"}) {
		t.Fatalf("the plugin was told to cancel %v", got.Cancelled)
	}
}

func TestTooLargeAnswerFailsOnlyItsCall(t *testing.T) {
	host, _ := startFake(t, fakeOptions{mode: "plugin"})
	_, pid, _, _, _, _, _, _, _ := host.RuntimeStatus()
	for _, method := range []string{"huge", "huge_id_last"} {
		other := make(chan error, 1)
		go func() { other <- host.Call(t.Context(), "echo", map[string]any{"a": 1}, nil) }()
		wantCode(t, host.Call(t.Context(), method, nil, nil), plugins.CallAnswerTooLarge)
		if err := <-other; err != nil {
			t.Fatalf("another call failed too: %v", err)
		}
	}
	if state, now, _, _, _, _, _, _, _ := host.RuntimeStatus(); state != plugins.StateRunning || now != pid {
		t.Fatalf("the process did not survive: %s, pid %d and then %d", state, pid, now)
	}
}

func TestPluginErrorKeepsItsCodeAndHidesSecrets(t *testing.T) {
	const secret = "s3cret/with+signs"
	host, _ := startFake(t, fakeOptions{mode: "plugin", secret: secret})
	params := map[string]any{"password": secret, "url": "db://u:s3cret%2Fwith+signs@h", "basic": encoded(secret), "table": "users"}

	call := wantCode(t, host.Call(t.Context(), "fail", params, nil), plugins.CallFailed)
	if call.RPCCode != -32050 || !strings.Contains(string(call.Data), "users") {
		t.Fatalf("the error lost its details: %+v", call)
	}
	raw, err := host.CallDeclared(t.Context(), "echo", mustJSON(t, params))
	if err != nil {
		t.Fatal(err)
	}
	if err := host.Call(t.Context(), "log", params, nil); err != nil {
		t.Fatal(err)
	}
	_, _, _, _, _, _, _, _, stderr := host.RuntimeStatus()
	for name, text := range map[string]string{
		"error": call.Message, "error data": string(call.Data), "answer": string(raw), "stderr": strings.Join(stderr, "\n"),
	} {
		for _, form := range []string{secret, "s3cret%2Fwith", encoded(secret)} {
			if strings.Contains(text, form) {
				t.Errorf("the %s has the secret as %q: %s", name, form, text)
			}
		}
	}
	if !strings.Contains(string(raw), `"table":"users"`) {
		t.Fatalf("the answer lost what is not secret: %s", raw)
	}
}

func TestPluginThatDoesNotReadHoldsUpNobody(t *testing.T) {
	host, _ := startFake(t, fakeOptions{mode: "deaf"})
	big := strings.Repeat("x", 256<<10)
	started := time.Now()
	for range 3 {
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		wantCode(t, host.Call(ctx, "echo", big, nil), plugins.CallTimeout)
		cancel()
	}
	if waited := time.Since(started); waited > 5*time.Second {
		t.Fatalf("the calls took %s", waited)
	}
}

func TestPluginRequestToConduitIsRefused(t *testing.T) {
	host, _ := startFake(t, fakeOptions{mode: "plugin"})
	var out struct{ Code int }
	if err := host.Call(t.Context(), "ask_host", nil, &out); err != nil || out.Code != rpcMethodNotFound {
		t.Fatalf("got code %d, %v", out.Code, err)
	}
}

func TestCallsAfterStopAreUnavailable(t *testing.T) {
	host, _ := startFake(t, fakeOptions{mode: "plugin"})
	pending := make(chan error, 1)
	go func() { pending <- host.Call(t.Context(), "never", nil, nil) }()
	seen(t, host)
	if err := host.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{<-pending, host.Call(t.Context(), "echo", nil, nil)} {
		if wantCode(t, err, plugins.CallUnavailable); !errors.Is(err, plugins.ErrPluginNotRunning) {
			t.Fatalf("got %v, want ErrPluginNotRunning", err)
		}
	}
}

func mustJSON(t *testing.T, value any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestEnvelopeScanner(t *testing.T) {
	tests := []struct {
		name, line, id string
		method         bool
	}{
		{"id first", `{"id":12,"result":{"id":3}}`, "12", false},
		{"id last with spaces", `{ "result" : [ {"id":3} , "}" ] , "id" : 12 }`, "12", false},
		{"braces and quotes in text", `{"result":"\"}{\\","id":12}`, "12", false},
		{"id only inside the result", `{"result":{"id":3}}`, "", false},
		{"notification", `{"method":"x","params":{"id":3}}`, "", true},
		{"cut off", `{"result":"aaa`, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			scanner := &envelopeScanner{}
			scanner.write([]byte(tt.line))
			if scanner.id != tt.id || scanner.hasMethod != tt.method {
				t.Fatalf("got id %q, method %v", scanner.id, scanner.hasMethod)
			}
		})
	}
}
