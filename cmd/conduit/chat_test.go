package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	domainchat "github.com/MartinAndreev/conduit/internal/chat"
)

func TestCLIChatGroupDMHomeSlashAndAttach(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()

	run := func(args ...string) (string, string, int) {
		var stdout, stderr bytes.Buffer
		deps := cliDeps{
			stdout:  &stdout,
			stderr:  &stderr,
			homeDir: func() (string, error) { return home, nil },
		}
		code := deps.dispatch(ctx, args)
		return stdout.String(), stderr.String(), code
	}

	// 1. Open group chat, thread DM, and global home chat.
	out, errOut, code := run("chat", "group", "--project", "proj-cli", "--thread", "thr-cli")
	if code != 0 {
		t.Fatalf("chat group exit=%d stderr=%s", code, errOut)
	}
	var groupConv domainchat.Conversation
	if err := json.Unmarshal([]byte(out), &groupConv); err != nil || groupConv.Mode != domainchat.ModeGroup {
		t.Fatalf("decode group conv = (%+v, %v)", groupConv, err)
	}

	out, errOut, code = run("chat", "dm", "--project", "proj-cli", "--thread", "thr-cli", "--bot", "@architect")
	if code != 0 {
		t.Fatalf("chat dm exit=%d stderr=%s", code, errOut)
	}
	var dmConv domainchat.Conversation
	if err := json.Unmarshal([]byte(out), &dmConv); err != nil || dmConv.Mode != domainchat.ModeThreadDM {
		t.Fatalf("decode dm conv = (%+v, %v)", dmConv, err)
	}

	out, errOut, code = run("chat", "home", "--bot", "coder")
	if code != 0 {
		t.Fatalf("chat home exit=%d stderr=%s", code, errOut)
	}
	var homeConv domainchat.Conversation
	if err := json.Unmarshal([]byte(out), &homeConv); err != nil || homeConv.Mode != domainchat.ModeGlobalHome {
		t.Fatalf("decode home conv = (%+v, %v)", homeConv, err)
	}

	// 2. Attach a file and send a message.
	notePath := filepath.Join(t.TempDir(), "notes.md")
	if err := os.WriteFile(notePath, []byte("# Design Notes"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, errOut, code = run("chat", "attach", "--conversation", groupConv.ID, "--file", notePath)
	if code != 0 {
		t.Fatalf("chat attach exit=%d stderr=%s", code, errOut)
	}
	var att domainchat.Attachment
	if err := json.Unmarshal([]byte(out), &att); err != nil || att.ID == "" {
		t.Fatalf("decode attachment = (%+v, %v)", att, err)
	}

	out, errOut, code = run("chat", "send", "--conversation", groupConv.ID, "--text", "@architect check notes", "--attachment", att.ID)
	if code != 0 {
		t.Fatalf("chat send exit=%d stderr=%s", code, errOut)
	}
	if !strings.Contains(out, `"targets"`) || !strings.Contains(out, `"architect"`) {
		t.Fatalf("unexpected send output: %s", out)
	}

	// 3. Slash palette listing.
	out, errOut, code = run("chat", "slash", "--mode", "group", "--prefix", "/")
	if code != 0 {
		t.Fatalf("chat slash exit=%d stderr=%s", code, errOut)
	}
	if !strings.Contains(out, "/compact") || !strings.Contains(out, "/architect-researcher") {
		t.Fatalf("slash output missing expected commands: %s", out)
	}

	// 4. Pause & resume thread.
	if _, errOut, code = run("chat", "pause", "--project", "proj-cli", "--thread", "thr-cli", "--reason", "check"); code != 0 {
		t.Fatalf("chat pause exit=%d stderr=%s", code, errOut)
	}
	if _, errOut, code = run("chat", "resume", "--project", "proj-cli", "--thread", "thr-cli"); code != 0 {
		t.Fatalf("chat resume exit=%d stderr=%s", code, errOut)
	}
}
