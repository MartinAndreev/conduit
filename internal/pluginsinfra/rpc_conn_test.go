package pluginsinfra

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"testing"
	"time"
)

func TestAnAnswerWaitsForAProcessThatReadsLate(t *testing.T) {
	stdinR, stdinW := io.Pipe()
	defer stdinR.Close()
	conn := newRPCConn(stdinW)
	conn.onRequest = func(string, json.RawMessage) (any, *rpcError) { return "yes", nil }
	for range outboxSize {
		if err := conn.post(rpcNotification{JSONRPC: "2.0", Method: "filler"}); err != nil {
			t.Fatal(err)
		}
	}
	for id := range maxAnswering {
		conn.handle(rpcMessage{ID: json.RawMessage(fmt.Sprint(id + 1)), Method: "conduit.projects.list"})
	}
	time.Sleep(20 * time.Millisecond)
	go conn.write()
	defer conn.fail(io.EOF)

	answers := make(chan struct{}, maxAnswering)
	go func() {
		lines := bufio.NewScanner(stdinR)
		for lines.Scan() {
			var reply struct{ Result string }
			if json.Unmarshal(lines.Bytes(), &reply) == nil && reply.Result == "yes" {
				answers <- struct{}{}
			}
		}
	}()
	for i := range maxAnswering {
		select {
		case <-answers:
		case <-time.After(5 * time.Second):
			t.Fatalf("only %d of %d requests were answered", i, maxAnswering)
		}
	}
}
