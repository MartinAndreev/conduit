package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLIBotsListSkillsTrustAndMemory(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	repo := t.TempDir()

	// Seed an untrusted .conduit/ repo bot.
	botDir := filepath.Join(repo, ".conduit", "bots", "coder")
	if err := os.MkdirAll(botDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(botDir, "bot.yaml"), []byte("id: coder\nrole: coder\nworkspace_writable: true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(botDir, "SOUL.md"), []byte("# Repo Coder"), 0o644); err != nil {
		t.Fatal(err)
	}

	run := func(args ...string) (int, string, string) {
		var out, errBuf bytes.Buffer
		d := cliDeps{
			stdout:  &out,
			stderr:  &errBuf,
			homeDir: func() (string, error) { return home, nil },
		}
		code := d.dispatch(ctx, args)
		return code, out.String(), errBuf.String()
	}

	// 1. bots list --json shows 5 bots with untrusted_blocked coder.
	code, out, errStr := run("bots", "list", "--workspace", repo, "--json")
	if code != 0 {
		t.Fatalf("bots list exit=%d stderr=%s", code, errStr)
	}
	if !strings.Contains(out, `"untrusted_blocked"`) || !strings.Contains(out, `"@architect"`) {
		t.Fatalf("unexpected bots list output: %s", out)
	}

	// 2. bots skills includes architect-researcher.
	code, out, errStr = run("bots", "skills", "--workspace", repo, "--json")
	if code != 0 || !strings.Contains(out, `"architect-researcher"`) {
		t.Fatalf("bots skills exit=%d out=%s err=%s", code, out, errStr)
	}

	// 3. bots trust status -> approve -> status.
	code, out, errStr = run("bots", "trust", "status", "--workspace", repo)
	if code != 0 {
		t.Fatalf("bots trust status exit=%d err=%s", code, errStr)
	}
	var insp struct {
		Manifest struct {
			ManifestHash string `json:"manifest_hash"`
		} `json:"manifest"`
		Decision struct {
			Kind string `json:"Kind"`
		} `json:"decision"`
	}
	if err := json.Unmarshal([]byte(out), &insp); err != nil {
		t.Fatalf("parse trust status: %v", err)
	}
	if insp.Decision.Kind != "untrusted_blocked" || insp.Manifest.ManifestHash == "" {
		t.Fatalf("unexpected trust status: %+v", insp)
	}

	code, out, errStr = run("bots", "trust", "approve", "--workspace", repo, "--manifest-hash", insp.Manifest.ManifestHash, "--allow-write", "--allow-shell")
	if code != 0 || !strings.Contains(out, `"trusted"`) {
		t.Fatalf("bots trust approve exit=%d out=%s err=%s", code, out, errStr)
	}
}
