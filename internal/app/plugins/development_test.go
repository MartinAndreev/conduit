package plugins

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	domain "github.com/MartinAndreev/conduit/internal/plugins"
)

func linkTool(t *testing.T) (*fixture, *Service, string) {
	f := newFixture(t)
	svc := f.open()
	svc.devInterval = 10 * time.Millisecond
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	saveIn(t, dir, "plugin.json", toolManifest("1.0.0", ""))
	snap, err := svc.LinkDevelopment(context.Background(), dir)
	if err != nil || snap.Trusted || snap.Source != domain.SourceDev || snap.Approval.Origin.Path != dir {
		t.Fatalf("linked = %+v, %v", snap, err)
	}
	if _, err := svc.Approve(context.Background(), toolID, snap.Approval.ContentHash); err != nil {
		t.Fatal(err)
	}
	f.waitRunning(svc)
	return f, svc, dir
}

func saveIn(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte(content), 0o644)); err != nil {
		t.Fatal(err)
	}
}

func TestLinkedFolderReloadsOnSave(t *testing.T) {
	f, svc, dir := linkTool(t)
	hash := toolOf(t, svc).Approval.ContentHash

	saveIn(t, dir, "main.js", "two")
	f.wait("the saved file", func() bool { return toolOf(t, svc).Approval.ContentHash != hash })
	f.wait("a new process", func() bool { return f.launcher.count() == 2 })
	f.waitRunning(svc)
	if snap := toolOf(t, svc); !snap.Trusted || snap.Approval.Reason != domain.ReasonDevelopmentFolder {
		t.Fatalf("approval = %+v", snap.Approval)
	}

	reloaded := *toolOf(t, svc).Development.ReloadedAt
	saveIn(t, dir, "node_modules/x/index.js", "x")
	saveIn(t, dir, ".git/index", "x")
	time.Sleep(100 * time.Millisecond)
	if got := *toolOf(t, svc).Development.ReloadedAt; got != reloaded || f.launcher.count() != 2 {
		t.Fatal("node_modules or .git caused a reload")
	}

	saveIn(t, dir, "plugin.json", "{\n  \"schema_version\": 2,\n  oops\n}")
	f.wait("the mistake", func() bool { return len(toolOf(t, svc).Development.Problems) == 1 })
	if problem := toolOf(t, svc).Development.Problems[0]; problem.File != "plugin.json" || problem.Line != 3 || problem.Column != 3 {
		t.Fatalf("problem = %+v", problem)
	}
	if snap := toolOf(t, svc); snap.State != domain.StateRunning {
		t.Fatalf("a mistake stopped the last good version: %s", snap.State)
	}
	if reload(t, svc); toolOf(t, svc).State != domain.StateRunning {
		t.Fatal("a scan removed the plugin with the mistake")
	}
	if logs, err := svc.Logs(toolID); err != nil || logs.Development == nil || len(logs.Development.Problems) != 1 {
		t.Fatalf("logs = %+v, %v", logs, err)
	}

	saveIn(t, dir, "plugin.json", toolManifest("2.0.0", newRight))
	f.wait("the question about the new right", func() bool { return toolOf(t, svc).Approval.Kind == domain.ApprovalRequired })
	if snap := toolOf(t, svc); snap.Approval.Reason != domain.ReasonPermissionsAdded || len(snap.Development.Problems) != 0 {
		t.Fatalf("approval = %+v", snap.Approval)
	}
}

func TestLinkedFolderAfterRestartAndRemove(t *testing.T) {
	ctx := context.Background()
	f, svc, dir := linkTool(t)
	_ = svc.Shutdown(ctx)
	svc = f.open()
	f.waitRunning(svc)

	_ = svc.Shutdown(ctx)
	saveIn(t, dir, "plugin.json", "{")
	svc = f.open()
	logs, err := svc.Logs(toolID)
	if err != nil || logs.Development == nil || len(logs.Development.Problems) != 1 {
		t.Fatalf("logs of a broken folder = %+v, %v", logs, err)
	}
	if err := svc.Remove(ctx, toolID, Removal{DeleteData: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "plugin.json")); err != nil {
		t.Fatalf("removing deleted the folder of the author: %v", err)
	}
	if _, err := svc.Logs(toolID); !errors.Is(err, ErrPluginNotFound) {
		t.Fatalf("logs after remove: %v", err)
	}
}

func TestLinkRefusals(t *testing.T) {
	ctx := context.Background()
	f, svc := openInstaller(t)
	_, err := svc.LinkDevelopment(ctx, "relative")
	wantCode(t, err, domain.InstallInvalidFolder)
	_, err = svc.LinkDevelopment(ctx, filepath.Join(t.TempDir(), "missing"))
	wantCode(t, err, domain.InstallInvalidFolder)
	_, err = svc.LinkDevelopment(ctx, f.dir)
	wantCode(t, err, domain.InstallInvalidFolder)
	_, err = svc.LinkDevelopment(ctx, t.TempDir())
	wantCode(t, err, domain.InstallNoManifest)
	dir := t.TempDir()
	saveIn(t, dir, "plugin.json", strings.Replace(toolManifest("1.0.0", ""), toolID, trackerID, 1))
	_, err = svc.LinkDevelopment(ctx, dir)
	wantCode(t, err, domain.InstallAlreadyInstalled)
}
