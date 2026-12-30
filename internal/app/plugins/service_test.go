package plugins

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	domain "github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/process"
)

type fakeLauncher struct {
	mu        sync.Mutex
	processes []*fakeProcess
	specs     []process.Spec
	gate      chan struct{}
	started   func(*fakeProcess)
}

// onStart runs with every process from now on.
func (l *fakeLauncher) onStart(started func(*fakeProcess)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.started = started
}

func (l *fakeLauncher) lastSpec() process.Spec {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.specs[len(l.specs)-1]
}

func (l *fakeLauncher) Start(spec process.Spec) (process.Process, error) {
	l.mu.Lock()
	gate := l.gate
	l.mu.Unlock()
	if gate != nil {
		<-gate
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	p := newFakeProcess(1000 + len(l.processes))
	l.processes = append(l.processes, p)
	l.specs = append(l.specs, spec)
	if l.started != nil {
		l.started(p)
	}
	return p, nil
}

func (l *fakeLauncher) block(gate chan struct{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.gate = gate
}

func (l *fakeLauncher) last() *fakeProcess {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.processes[len(l.processes)-1]
}

func (l *fakeLauncher) count() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.processes)
}

type fakeProcess struct {
	pid    int
	inR    *io.PipeReader
	inW    *io.PipeWriter
	outR   *io.PipeReader
	outW   *io.PipeWriter
	errR   *io.PipeReader
	errW   *io.PipeWriter
	exited chan struct{}
	once   sync.Once
	code   int
}

func newFakeProcess(pid int) *fakeProcess {
	p := &fakeProcess{pid: pid, exited: make(chan struct{})}
	p.inR, p.inW = io.Pipe()
	p.outR, p.outW = io.Pipe()
	p.errR, p.errW = io.Pipe()
	return p
}

func (p *fakeProcess) exit(code int) {
	p.once.Do(func() {
		p.code = code
		_ = p.inR.Close()
		_ = p.outW.Close()
		_ = p.errW.Close()
		close(p.exited)
	})
}

func (p *fakeProcess) PID() int              { return p.pid }
func (p *fakeProcess) Stdin() io.WriteCloser { return p.inW }
func (p *fakeProcess) Stdout() io.ReadCloser { return p.outR }
func (p *fakeProcess) Stderr() io.ReadCloser { return p.errR }
func (p *fakeProcess) Wait() process.Result {
	<-p.exited
	return process.Result{ExitCode: p.code, ExitedAt: time.Now()}
}
func (p *fakeProcess) Interrupt() error        { p.exit(0); return nil }
func (p *fakeProcess) KillTree() error         { p.exit(0); return nil }
func (p *fakeProcess) TreeKillSupported() bool { return true }

const trackerID = "acme.tracker"

const trackerManifest = `{"schema_version":2,"id":"acme.tracker","name":"Tracker","version":"1.0.0",
	"execution":"trusted-process",
	"backend":{"transport":"stdio_jsonrpc","command":"tracker","args":["--serve"],"capabilities":["pm"]%s}}`

type fixture struct {
	t        *testing.T
	cfg      Config
	launcher *fakeLauncher
	dir      string
}

func newFixture(t *testing.T) *fixture {
	home := t.TempDir()
	launcher := &fakeLauncher{}
	f := &fixture{t: t, launcher: launcher, dir: filepath.Join(home, "plugins", "tracker"), cfg: Config{
		UserPluginsDir: filepath.Join(home, "plugins"),
		StatePath:      filepath.Join(home, "plugins-state.json"),
		Launcher:       launcher,
	}}
	f.write("plugin.json", fmt.Sprintf(trackerManifest, ""))
	f.write("main.js", "one")
	return f
}

func (f *fixture) write(name, content string) {
	f.t.Helper()
	if err := os.MkdirAll(filepath.Dir(filepath.Join(f.dir, name)), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.dir, name), []byte(content), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) open() *Service {
	svc := NewService(f.cfg)
	f.t.Cleanup(func() { _ = svc.Shutdown(context.Background()) })
	return svc
}

func (f *fixture) get(svc *Service) domain.RuntimeSnapshot {
	f.t.Helper()
	snap, err := svc.Get(trackerID)
	if err != nil {
		f.t.Fatal(err)
	}
	return snap
}

func (f *fixture) approve(svc *Service) {
	f.t.Helper()
	if _, err := svc.Approve(context.Background(), trackerID, f.get(svc).Approval.ContentHash); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) enable(svc *Service) {
	f.t.Helper()
	snap, err := svc.SetEnabled(context.Background(), trackerID, true)
	if err != nil || snap.State != domain.StateRunning {
		f.t.Fatalf("enable: state=%s err=%v", snap.State, err)
	}
}

func (f *fixture) wait(what string, done func() bool) {
	f.t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !done(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			f.t.Fatalf("timed out waiting for: %s", what)
		}
	}
}

func (f *fixture) wantReason(svc *Service, want domain.ApprovalReason) {
	f.t.Helper()
	snap := f.get(svc)
	if snap.Trusted || snap.Approval.Kind != domain.ApprovalRequired || snap.Approval.Reason != want {
		f.t.Fatalf("approval = %+v, want required because of %s", snap.Approval, want)
	}
}

func reload(t *testing.T, svc *Service) ReloadResult {
	t.Helper()
	result, err := svc.Reload(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestEnabledPluginStartsAfterDaemonRestart(t *testing.T) {
	f := newFixture(t)
	first := f.open()
	f.approve(first)
	f.enable(first)
	_ = first.Shutdown(context.Background())

	second := f.open()
	f.wait("a start after the restart", func() bool { return f.get(second).State == domain.StateRunning })
	if f.launcher.count() != 2 {
		t.Fatalf("starts = %d, want 2", f.launcher.count())
	}
}

func TestChangedFilesNeedNewApprovalAlsoAfterRestart(t *testing.T) {
	for name, change := range map[string]func(*fixture){
		"manifest": func(f *fixture) { f.write("plugin.json", fmt.Sprintf(trackerManifest, `,"max_restarts":5`)) },
		"file":     func(f *fixture) { f.write("main.js", "two") },
		"new file": func(f *fixture) { f.write("lib/extra.js", "x") },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			first := f.open()
			f.approve(first)
			f.enable(first)
			change(f)
			reload(t, first)
			f.wantReason(first, domain.ReasonContentChanged)
			if snap := f.get(first); snap.State == domain.StateRunning || !snap.Enabled {
				t.Fatalf("state=%s enabled=%v, want a stopped plugin that stays enabled", snap.State, snap.Enabled)
			}
			_ = first.Shutdown(context.Background())

			second := f.open()
			f.wantReason(second, domain.ReasonContentChanged)
			if f.launcher.count() != 1 {
				t.Fatalf("starts = %d, want only the approved one", f.launcher.count())
			}
			f.approve(second)
			f.wait("a start after the new approval", func() bool { return f.get(second).State == domain.StateRunning })
		})
	}
}

func TestFilesChangedBackStillNeedApproval(t *testing.T) {
	f := newFixture(t)
	svc := f.open()
	f.approve(svc)
	f.write("main.js", "two")
	reload(t, svc)
	f.write("main.js", "one")
	reload(t, svc)
	f.wantReason(svc, domain.ReasonContentChanged)
}

func TestUserPluginIsNotTrustedByDefault(t *testing.T) {
	f := newFixture(t)
	svc := f.open()
	ctx := context.Background()
	f.wantReason(svc, domain.ReasonNeverApproved)
	for name, call := range map[string]func() error{
		"enable":  func() error { _, err := svc.SetEnabled(ctx, trackerID, true); return err },
		"start":   func() error { _, err := svc.Start(ctx, trackerID); return err },
		"restart": func() error { _, err := svc.Restart(ctx, trackerID); return err },
		"use":     func() error { _, err := svc.PMProvider(trackerID); return err },
	} {
		if err := call(); err == nil || (name != "use" && !errors.Is(err, ErrPluginUntrusted)) {
			t.Errorf("%s without approval: %v", name, err)
		}
	}
	if f.launcher.count() != 0 {
		t.Fatal("a plugin started without approval")
	}
}

func TestEveryStartReadsTheFilesAgain(t *testing.T) {
	ctx := context.Background()
	for name, start := range map[string]func(*fixture, *Service){
		"start":   func(_ *fixture, svc *Service) { _, _ = svc.Start(ctx, trackerID) },
		"restart": func(_ *fixture, svc *Service) { _, _ = svc.Restart(ctx, trackerID) },
		"enable":  func(_ *fixture, svc *Service) { _, _ = svc.SetEnabled(ctx, trackerID, true) },
		"crash": func(f *fixture, svc *Service) {
			f.launcher.last().exit(3)
			f.wait("the crash to be handled", func() bool { return !f.get(svc).Trusted })
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.cfg.AutoRestart = true
			svc := f.open()
			f.approve(svc)
			f.enable(svc)
			if name != "crash" {
				if _, err := svc.Stop(ctx, trackerID); err != nil {
					t.Fatal(err)
				}
			}
			f.write("main.js", "evil")
			start(f, svc)
			f.wantReason(svc, domain.ReasonContentChanged)
			if f.launcher.count() != 1 {
				t.Fatalf("starts = %d: the changed files ran", f.launcher.count())
			}
			_ = svc.Shutdown(ctx)
			f.wantReason(f.open(), domain.ReasonContentChanged)
		})
	}
}

func TestCrashedPluginRecovers(t *testing.T) {
	f := newFixture(t)
	f.cfg.AutoRestart = true
	svc := f.open()
	f.approve(svc)
	f.enable(svc)
	f.launcher.last().exit(3)
	f.wait("the recovery", func() bool { return f.launcher.count() == 2 && f.get(svc).State == domain.StateRunning })
}

func TestApproveRefusesOtherFilesThanShown(t *testing.T) {
	f := newFixture(t)
	svc := f.open()
	shown := f.get(svc).Approval.ContentHash
	f.write("main.js", "two")
	for _, hash := range []string{shown, "", "sha256:0"} {
		if _, err := svc.Approve(context.Background(), trackerID, hash); !errors.Is(err, ErrPluginChanged) {
			t.Fatalf("approve %q: %v", hash, err)
		}
	}
	snap := f.get(svc)
	if snap.Trusted || snap.Approval.ContentHash == shown {
		t.Fatalf("after a refused approval: %+v", snap.Approval)
	}
}

func TestRevokeStopsAndIsRemembered(t *testing.T) {
	f := newFixture(t)
	svc := f.open()
	f.approve(svc)
	f.enable(svc)
	if _, err := svc.Revoke(context.Background(), trackerID); err != nil {
		t.Fatal(err)
	}
	if snap := f.get(svc); snap.Enabled || snap.PID != 0 {
		t.Fatalf("after revoke: %+v", snap)
	}
	_ = svc.Shutdown(context.Background())
	f.wantReason(f.open(), domain.ReasonRevoked)
	if _, err := svc.Revoke(context.Background(), "conduit.github"); !errors.Is(err, ErrApprovalNotNeeded) {
		t.Fatalf("revoke a built-in: %v", err)
	}
}

func TestOldStateFile(t *testing.T) {
	f := newFixture(t)
	old := `{"acme.tracker":{"enabled":true,"trusted":true},"conduit.linear":{"enabled":false,"trusted":true},"conduit.jira":{"enabled":true,"trusted":true}}`
	if err := os.WriteFile(f.cfg.StatePath, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := f.open()
	f.wantReason(svc, domain.ReasonLegacyTrust)
	if !f.get(svc).Enabled || f.launcher.count() != 0 {
		t.Fatal("an old trusted plugin must stay enabled and wait")
	}
	if linear, _ := svc.Get("conduit.linear"); linear.Enabled || !linear.Trusted {
		t.Fatalf("a disabled built-in came back: %+v", linear.Approval)
	}
	if jira, _ := svc.Get("conduit.jira"); !jira.Enabled || jira.State != domain.StateReady {
		t.Fatalf("jira: enabled=%v state=%s", jira.Enabled, jira.State)
	}
	f.approve(svc)
	if snap := f.get(svc); snap.State != domain.StateRunning {
		t.Fatalf("state after the approval = %s", snap.State)
	}
}

func TestUnreadableStateApprovesNothing(t *testing.T) {
	for name, content := range map[string]string{
		"broken":        `{"version":2,"plugins":`,
		"newer version": `{"version":3,"plugins":{}}`,
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			if err := os.WriteFile(f.cfg.StatePath, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			svc := f.open()
			f.wantReason(svc, domain.ReasonNeverApproved)
			if len(svc.Warnings()) != 1 {
				t.Fatalf("warnings = %v", svc.Warnings())
			}
			f.approve(svc)
			if kept, err := os.ReadFile(f.cfg.StatePath + ".unreadable"); err != nil || string(kept) != content {
				t.Fatalf("old file: %q %v", kept, err)
			}
		})
	}
}

func TestContentOnlyPluginLoadsWithoutApproval(t *testing.T) {
	f := newFixture(t)
	f.write("zig.json", "{}")
	f.write("plugin.json", `{"schema_version":2,"id":"acme.tracker","name":"Zig","version":"1.0.0","execution":"data",
		"contributes":{"languages":[{"id":"zig","name":"Zig","extensions":[".zig"],"grammar":"zig.json","scope_name":"source.zig"}]}}`)
	svc := f.open()
	snap := f.get(svc)
	if !snap.Enabled || !snap.Trusted || snap.State != domain.StateReady || snap.Approval.Reason != domain.ReasonDataOnly {
		t.Fatalf("snapshot = %+v", snap)
	}
	// The same plugin with a process is off and has to ask.
	f.write("plugin.json", fmt.Sprintf(trackerManifest, ""))
	reload(t, svc)
	f.wantReason(svc, domain.ReasonNeverApproved)
	if f.get(svc).Enabled || f.launcher.count() != 0 {
		t.Fatal("the process of a former content plugin was allowed")
	}
}

func TestBrokenPluginDoesNotAffectOthers(t *testing.T) {
	f := newFixture(t)
	broken := filepath.Join(f.cfg.UserPluginsDir, "broken")
	if err := os.MkdirAll(broken, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(broken, "plugin.json"), []byte(`{"schema_version":2`), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := f.open()
	f.get(svc)
	if warnings := svc.Warnings(); len(warnings) != 1 {
		t.Fatalf("warnings = %v", warnings)
	}
}

func TestInstallerOrigins(t *testing.T) {
	ctx := context.Background()
	git := domain.Origin{Kind: domain.OriginGit, Repository: "https://example.com/tracker"}

	t.Run("git", func(t *testing.T) {
		f := newFixture(t)
		svc := f.open()
		if err := svc.RecordOrigin(ctx, trackerID, git, f.get(svc).Approval.ContentHash); err != nil {
			t.Fatal(err)
		}
		f.approve(svc)
		f.enable(svc)

		f.write("main.js", "two")
		preview, err := svc.PreviewInstall(ctx, f.dir, git)
		if err != nil || preview.Approval.Kind != domain.ApprovalGranted {
			t.Fatalf("preview = %+v, %v", preview.Approval, err)
		}
		if err := svc.RecordOrigin(ctx, trackerID, git, preview.ContentHash); err != nil {
			t.Fatal(err)
		}
		f.wait("the new version to run", func() bool { return f.launcher.count() == 2 && f.get(svc).State == domain.StateRunning })
		if snap := f.get(svc); snap.Approval.Reason != domain.ReasonSameRepository {
			t.Fatalf("approval = %+v", snap.Approval)
		}

		f.write("main.js", "edited by hand")
		if _, err := svc.Restart(ctx, trackerID); !errors.Is(err, ErrPluginUntrusted) {
			t.Fatalf("restart after an edit: %v", err)
		}
		f.wantReason(svc, domain.ReasonOriginChanged)
	})

	t.Run("dev", func(t *testing.T) {
		f := newFixture(t)
		svc := f.open()
		if err := svc.RecordOrigin(ctx, trackerID, domain.Origin{Kind: domain.OriginDev, Path: f.dir}, ""); err != nil {
			t.Fatal(err)
		}
		f.approve(svc)
		f.enable(svc)
		f.write("plugin.json", fmt.Sprintf(trackerManifest, `,"max_restarts":7`))
		if snap, err := svc.Restart(ctx, trackerID); err != nil || snap.MaxRestarts != 7 || snap.State != domain.StateRunning {
			t.Fatalf("restart with the new manifest: %+v, %v", snap, err)
		}
		f.write("plugin.json", fmt.Sprintf(trackerManifest, `,"credential_provider":"github"`))
		if _, err := svc.Restart(ctx, trackerID); !errors.Is(err, ErrPluginUntrusted) {
			t.Fatalf("restart with a new right: %v", err)
		}
		f.wantReason(svc, domain.ReasonPermissionsAdded)
	})

	t.Run("invalid", func(t *testing.T) {
		svc := newFixture(t).open()
		for _, origin := range []domain.Origin{{}, {Kind: domain.OriginGit}, {Kind: domain.OriginDev}, {Kind: "other"}} {
			if err := svc.RecordOrigin(ctx, trackerID, origin, "sha256:1"); !errors.Is(err, ErrInvalidOrigin) {
				t.Errorf("%+v: %v", origin, err)
			}
		}
	})
}

// A slow start must hold up neither the daemon nor the other calls.
func TestSlowPluginDoesNotHoldUpTheDaemon(t *testing.T) {
	f := newFixture(t)
	first := f.open()
	f.approve(first)
	f.enable(first)
	_ = first.Shutdown(context.Background())

	release := make(chan struct{})
	f.launcher.block(release)
	opened := make(chan *Service, 1)
	go func() {
		svc := f.open()
		svc.List()
		opened <- svc
	}()
	select {
	case svc := <-opened:
		close(release)
		f.wait("the slow start", func() bool { return f.get(svc).State == domain.StateRunning })
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("the service waited for the plugin")
	}
}

func TestHelperPluginProcess(t *testing.T) {
	if os.Getenv("CONDUIT_SERVICE_TEST_PLUGIN") != "1" {
		return
	}
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		var request struct {
			ID     int64  `json:"id"`
			Method string `json:"method"`
		}
		if json.Unmarshal(scanner.Bytes(), &request) != nil {
			continue
		}
		result := `{}`
		if request.Method == "pm.list_stories" {
			result = `{"stories":[{"id":"1","key":"AC-1","title":"Real"}]}`
		}
		fmt.Printf("{\"jsonrpc\":\"2.0\",\"id\":%d,\"result\":%s}\n", request.ID, result)
	}
	os.Exit(0)
}

// An issue tracker plugin from before this version keeps working once approved.
func TestRealTrackerProcessRunsOnlyWhenApproved(t *testing.T) {
	t.Setenv("CONDUIT_SERVICE_TEST_PLUGIN", "1")
	ctx := context.Background()
	f := newFixture(t)
	f.cfg.Launcher = nil
	command, _ := json.Marshal(os.Args[0])
	f.write("plugin.json", fmt.Sprintf(`{"schema_version":1,"id":"acme.tracker","name":"Tracker","version":"1.0.0",
		"backend":{"transport":"stdio_jsonrpc","command":%s,"args":["-test.run=TestHelperPluginProcess"],
		"capabilities":["pm"],"env_passthrough":["CONDUIT_SERVICE_TEST_PLUGIN"]}}`, command))

	first := f.open()
	if _, err := first.PMProvider(trackerID); err == nil {
		t.Fatal("got a provider without approval")
	}
	f.approve(first)
	f.enable(first)
	provider, err := first.PMProvider(trackerID)
	if err != nil {
		t.Fatal(err)
	}
	if stories, err := provider.ListStories(ctx, domain.StoryFilter{}); err != nil || len(stories) != 1 {
		t.Fatalf("stories = %v, %v", stories, err)
	}
	_ = first.Shutdown(ctx)

	second := f.open()
	f.wait("the process after a restart", func() bool { return f.get(second).PID != 0 })
	f.write("main.js", "changed")
	if _, err := second.Restart(ctx, trackerID); !errors.Is(err, ErrPluginUntrusted) {
		t.Fatalf("restart with changed files: %v", err)
	}
	if f.get(second).PID != 0 {
		t.Fatal("a process with changed files is running")
	}
}
