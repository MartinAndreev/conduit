package plugins

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	domain "github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/plugins/rules"
)

const toolID = "acme.tool"

// toolManifest starts a program from PATH. The tail adds more backend fields.
func toolManifest(version, tail string) string {
	return fmt.Sprintf(`{"schema_version":2,"id":"acme.tool","name":"Tool","version":%q,"execution":"trusted-process",
		"backend":{"transport":"stdio_jsonrpc","command":"tool"%s}}`, version, tail)
}

const newRight = `,"credential_provider":"github"`

// gitRepo is a repository that a test controls.
type gitRepo struct {
	t   *testing.T
	dir string
}

func newRepo(t *testing.T) gitRepo {
	t.Helper()
	repo := gitRepo{t: t, dir: t.TempDir()}
	repo.git("init", "--quiet", "--initial-branch=main")
	return repo
}

func (r gitRepo) git(args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false"}, args...)...)
	cmd.Dir = r.dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r gitRepo) write(name, content string) {
	r.t.Helper()
	path := filepath.Join(r.dir, name)
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte(content), 0o644)); err != nil {
		r.t.Fatal(err)
	}
}

// release commits everything, with a tag when it is not empty.
func (r gitRepo) release(tag string) string {
	r.t.Helper()
	r.git("add", "--all")
	r.git("commit", "--quiet", "--allow-empty", "-m", "release")
	if tag != "" {
		r.git("tag", "-a", "-m", tag, tag)
	}
	return r.git("rev-parse", "HEAD")
}

func newToolRepo(t *testing.T) gitRepo {
	repo := newRepo(t)
	repo.write("plugin.json", toolManifest("1.0.0", ""))
	repo.write("main.js", "one")
	repo.release("v1.0.0")
	return repo
}

func openInstaller(t *testing.T) (*fixture, *Service) {
	f := newFixture(t)
	f.cfg.AllowLocalRepositories = true
	f.cfg.DataDir = filepath.Join(filepath.Dir(f.cfg.UserPluginsDir), "plugins-data")
	return f, f.open()
}

func wantCode(t *testing.T, err error, want domain.InstallCode) {
	t.Helper()
	var failed *domain.InstallError
	if !errors.As(err, &failed) || failed.Code != want {
		t.Fatalf("error = %v (%+v), want code %s", err, failed, want)
	}
}

func install(t *testing.T, svc *Service, address string) domain.RuntimeSnapshot {
	t.Helper()
	staged, err := svc.StageInstall(context.Background(), address, "")
	if err != nil {
		t.Fatal(err)
	}
	snap, err := svc.InstallStaged(context.Background(), staged.InstallID, staged.Preview.ContentHash, true)
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

func toolOf(t *testing.T, svc *Service) domain.RuntimeSnapshot {
	t.Helper()
	snap, err := svc.Get(toolID)
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

func (f *fixture) installed(name string) string {
	return filepath.Join(f.cfg.UserPluginsDir, toolID, name)
}

func (f *fixture) waitRunning(svc *Service) {
	f.t.Helper()
	f.wait("the tool to run", func() bool { return toolOf(f.t, svc).State == domain.StateRunning })
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestInstallFromGit(t *testing.T) {
	ctx := context.Background()
	f, svc := openInstaller(t)
	repo := newToolRepo(t)
	commit := repo.git("rev-parse", "HEAD")
	repo.write("main.js", "unreleased")
	repo.release("")

	staged, err := svc.StageInstall(ctx, repo.dir, "")
	if err != nil {
		t.Fatal(err)
	}
	origin := staged.Preview.Approval.Origin
	if origin.Commit != commit || origin.Tag != "v1.0.0" || origin.Repository != repo.dir || staged.Preview.Approval.Kind != domain.ApprovalRequired {
		t.Fatalf("preview = %+v", staged.Preview.Approval)
	}
	if _, err := svc.Get(toolID); !errors.Is(err, ErrPluginNotFound) {
		t.Fatalf("a preview installed the plugin: %v", err)
	}
	if got := reload(t, svc); len(got.Warnings) != 0 {
		t.Fatalf("a scan saw the fetched plugin: %v", got.Warnings)
	}

	snap, err := svc.InstallStaged(ctx, staged.InstallID, staged.Preview.ContentHash, true)
	if err != nil || !snap.Trusted || !snap.Enabled || snap.Approval.Origin != origin {
		t.Fatalf("installed = %+v, %v", snap, err)
	}
	f.waitRunning(svc)
	if got := readFile(t, f.installed("main.js")); got != "one" {
		t.Fatalf("main.js = %q", got)
	}
	if _, err := os.Lstat(f.installed(".git")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf(".git: %v", err)
	}

	_, err = svc.InstallStaged(ctx, staged.InstallID, staged.Preview.ContentHash, true)
	wantCode(t, err, domain.InstallExpired)
	_, err = svc.StageInstall(ctx, repo.dir, "")
	wantCode(t, err, domain.InstallAlreadyInstalled)

	svc = f.open()
	if snap := toolOf(t, svc); !snap.Trusted || snap.Approval.Origin != origin {
		t.Fatalf("after a restart: %+v", snap.Approval)
	}
}

func TestInstallWithoutApprovalWaits(t *testing.T) {
	ctx := context.Background()
	f, svc := openInstaller(t)
	staged, err := svc.StageInstall(ctx, newToolRepo(t).dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.InstallStaged(ctx, staged.InstallID, "sha256:other", false); !errors.Is(err, ErrPluginChanged) {
		t.Fatalf("other files: %v", err)
	}
	if staged, err = svc.StageInstall(ctx, newToolRepo(t).dir, "1.0.0"); err != nil {
		t.Fatal(err)
	}
	snap, err := svc.InstallStaged(ctx, staged.InstallID, staged.Preview.ContentHash, false)
	if err != nil || snap.Trusted || f.launcher.count() != 0 {
		t.Fatalf("installed = %+v, %v", snap.Approval, err)
	}
	if _, err := svc.Approve(ctx, toolID, snap.Approval.ContentHash); err != nil {
		t.Fatal(err)
	}
	f.waitRunning(svc)
}

func TestChosenVersions(t *testing.T) {
	ctx := context.Background()
	_, svc := openInstaller(t)
	repo := newToolRepo(t)
	first := repo.git("rev-parse", "HEAD")
	repo.write("main.js", "two")
	second := repo.release("2.0.0-beta.1")
	repo.git("tag", "zzz-not-a-version")
	repo.git("branch", "feature/x")

	for _, tc := range []struct {
		version, commit, tag, branch string
		code                         domain.InstallCode
	}{
		{version: "", commit: first, tag: "v1.0.0"},
		{version: "1.0.0", commit: first, tag: "v1.0.0"},
		{version: "2.0.0-beta.1", commit: second, tag: "2.0.0-beta.1"},
		{version: "feature/x", commit: second, branch: "feature/x"},
		{version: second, commit: second, tag: "2.0.0-beta.1"},
		{version: "9.9.9", code: domain.InstallVersionNotFound},
		{version: strings.Repeat("a", 40), code: domain.InstallVersionNotFound},
		{version: "--upload-pack=touch x", code: domain.InstallInvalidVersion},
		{version: "a..b", code: domain.InstallInvalidVersion},
	} {
		staged, err := svc.StageInstall(ctx, repo.dir, tc.version)
		if tc.code != "" {
			wantCode(t, err, tc.code)
			continue
		}
		origin := staged.Preview.Approval.Origin
		if err != nil || origin.Commit != tc.commit || origin.Tag != tc.tag || origin.Branch != tc.branch {
			t.Errorf("%q: %+v, %v", tc.version, origin, err)
		}
	}

	untagged := newRepo(t)
	untagged.write("plugin.json", toolManifest("1.0.0", ""))
	commit := untagged.release("")
	staged, err := svc.StageInstall(ctx, untagged.dir, "")
	if origin := staged.Preview.Approval.Origin; err != nil || origin.Commit != commit || origin.Branch != "main" {
		t.Fatalf("without tags: %+v, %v", origin, err)
	}
}

func TestUpdateWithoutNewRights(t *testing.T) {
	ctx := context.Background()
	f, svc := openInstaller(t)
	repo := newToolRepo(t)
	install(t, svc, repo.dir)
	f.waitRunning(svc)

	if result, err := svc.Update(ctx, toolID, ""); err != nil || result.State != domain.UpdateNone {
		t.Fatalf("no new version: %+v, %v", result, err)
	}
	repo.write("plugin.json", toolManifest("1.1.0", ""))
	repo.write("main.js", "two")
	commit := repo.release("v1.1.0")
	checks := svc.CheckUpdates(ctx)
	if len(checks) != 1 || checks[0].State != domain.UpdateAvailable || checks[0].Latest.Tag != "v1.1.0" {
		t.Fatalf("checks = %+v", checks)
	}
	if got := readFile(t, f.installed("main.js")); got != "one" {
		t.Fatalf("a check installed the update: %q", got)
	}

	result, err := svc.Update(ctx, toolID, "")
	if err != nil || result.State != domain.UpdateInstalled || !result.Plugin.Trusted || result.Plugin.Version != "1.1.0" || result.Plugin.Approval.Origin.Commit != commit {
		t.Fatalf("update = %+v, %v", result, err)
	}
	f.wait("the new version to run", func() bool { return f.launcher.count() == 2 && toolOf(t, svc).State == domain.StateRunning })
	if got := readFile(t, f.installed("main.js")); got != "two" {
		t.Fatalf("main.js = %q", got)
	}
	f.wantCleanArea()

	if snap := toolOf(t, f.open()); !snap.Trusted || snap.Version != "1.1.0" {
		t.Fatalf("after a restart: %+v", snap.Approval)
	}
}

// Windows cannot move a folder that a language server still uses, so the editor
// has to let go of the plugin before the files move.
func TestEditorLetsGoBeforeFilesMove(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.cfg.AllowLocalRepositories = true
	var svc *Service
	var seen []string
	f.cfg.OnEditorChange = func() {
		file, _ := os.ReadFile(f.installed("main.js"))
		seen = append(seen, fmt.Sprintf("%d servers, file %q", len(svc.LanguageServers()), file))
	}
	svc = f.open()
	svc.List()
	manifest := `{"schema_version":2,"id":"acme.tool","name":"Tool","version":%q,"execution":"declarative",
		"contributes":{"language_servers":[{"language_id":"zig","extensions":[".zig"],"command":"zls"}]}}`
	repo := newRepo(t)
	repo.write("plugin.json", fmt.Sprintf(manifest, "1.0.0"))
	repo.write("main.js", "one")
	repo.release("v1.0.0")
	install(t, svc, repo.dir)
	repo.write("plugin.json", fmt.Sprintf(manifest, "1.1.0"))
	repo.write("main.js", "two")
	repo.release("v1.1.0")
	if result, err := svc.Update(ctx, toolID, ""); err != nil || result.State != domain.UpdateInstalled {
		t.Fatalf("update = %+v, %v", result, err)
	}
	if err := svc.Remove(ctx, toolID, Removal{}); err != nil {
		t.Fatal(err)
	}
	want := []string{`1 servers, file "one"`, `0 servers, file "one"`, `1 servers, file "two"`, `0 servers, file "two"`}
	if !slices.Equal(seen, want) {
		t.Fatalf("the editor saw %q, want %q", seen, want)
	}
}

// wantCleanArea makes sure that the installer left nothing behind.
func (f *fixture) wantCleanArea() {
	f.t.Helper()
	for _, folder := range []string{"", "previous", "waiting"} {
		entries, _ := os.ReadDir(filepath.Join(f.cfg.UserPluginsDir, ".installer", folder))
		for _, entry := range entries {
			if name := entry.Name(); name != "previous" && name != "waiting" {
				f.t.Errorf("the installer left %s/%s", folder, name)
			}
		}
	}
}

func TestUpdateWithNewRightsWaits(t *testing.T) {
	ctx := context.Background()
	f, svc := openInstaller(t)
	repo := newToolRepo(t)
	install(t, svc, repo.dir)
	f.waitRunning(svc)
	repo.write("plugin.json", toolManifest("2.0.0", newRight))
	repo.release("v2.0.0")

	result, err := svc.Update(ctx, toolID, "")
	if err != nil || result.State != domain.UpdateWaiting || !result.Plugin.Trusted || result.Plugin.Version != "1.0.0" || result.Plugin.State != domain.StateRunning {
		t.Fatalf("update = %+v, %v", result, err)
	}
	waiting := result.Plugin.WaitingUpdate
	if waiting == nil || waiting.Manifest.Version != "2.0.0" || waiting.Approval.Reason != domain.ReasonPermissionsAdded {
		t.Fatalf("waiting = %+v", waiting)
	}
	if checks := svc.CheckUpdates(ctx); checks[0].State != domain.UpdateWaiting {
		t.Fatalf("checks = %+v", checks)
	}

	// The old version works after a restart too, and the update still waits.
	_ = svc.Shutdown(ctx)
	svc = f.open()
	f.waitRunning(svc)
	if snap := toolOf(t, svc); snap.Version != "1.0.0" || snap.WaitingUpdate == nil || snap.WaitingUpdate.ContentHash != waiting.ContentHash {
		t.Fatalf("after a restart: %+v", snap)
	}
	if _, err := svc.ApproveUpdate(ctx, toolID, "sha256:other"); !errors.Is(err, ErrPluginChanged) {
		t.Fatalf("approved other files: %v", err)
	}
	snap, err := svc.ApproveUpdate(ctx, toolID, waiting.ContentHash)
	if err != nil || !snap.Trusted || snap.Version != "2.0.0" || snap.WaitingUpdate != nil {
		t.Fatalf("approved = %+v, %v", snap, err)
	}
	f.waitRunning(svc)
	f.wantCleanArea()

	repo.write("plugin.json", toolManifest("3.0.0", newRight+`,"env_passthrough":["PGHOST"]`))
	repo.release("v3.0.0")
	if result, err := svc.Update(ctx, toolID, ""); err != nil || result.State != domain.UpdateWaiting {
		t.Fatalf("update = %+v, %v", result, err)
	}
	if snap, err := svc.DropUpdate(toolID); err != nil || snap.WaitingUpdate != nil || !snap.Trusted {
		t.Fatalf("dropped = %+v, %v", snap, err)
	}
	f.wantCleanArea()
}

// GitHub serves the commits of pull requests and forks from the address of the
// main repository.
func TestUpdateToACommitOfNobodyWaits(t *testing.T) {
	ctx := context.Background()
	f, svc := openInstaller(t)
	repo := newToolRepo(t)
	install(t, svc, repo.dir)
	f.waitRunning(svc)
	repo.git("config", "uploadpack.allowAnySHA1InWant", "true")
	repo.git("checkout", "--quiet", "--detach")
	repo.write("main.js", "foreign")
	foreign := repo.release("")
	repo.git("update-ref", "refs/pull/1/head", foreign)
	repo.git("checkout", "--quiet", "main")

	result, err := svc.Update(ctx, toolID, foreign)
	if err != nil || result.State != domain.UpdateWaiting || !result.Plugin.Trusted {
		t.Fatalf("update = %+v, %v", result, err)
	}
	if got := readFile(t, f.installed("main.js")); got != "one" {
		t.Fatalf("the foreign code is in place: %q", got)
	}
	_ = svc.Shutdown(ctx)
	svc = f.open()
	f.waitRunning(svc)
	waiting := toolOf(t, svc).WaitingUpdate
	if waiting == nil || waiting.Approval.Reason != domain.ReasonUnnamedCommit || waiting.Approval.Origin.Commit != foreign {
		t.Fatalf("after a restart: %+v", waiting)
	}
	snap, err := svc.ApproveUpdate(ctx, toolID, waiting.ContentHash)
	if err != nil || !snap.Trusted || snap.Approval.Origin.Commit != foreign {
		t.Fatalf("approved = %+v, %v", snap.Approval, err)
	}
	_ = svc.Shutdown(ctx)
	if snap := toolOf(t, f.open()); !snap.Trusted {
		t.Fatalf("the approved commit asks again: %+v", snap.Approval)
	}
}

func TestInstalledCommitOfNobodyFromBeforeAsks(t *testing.T) {
	ctx := context.Background()
	f, svc := openInstaller(t)
	install(t, svc, newToolRepo(t).dir)
	f.waitRunning(svc)
	if err := svc.changeRecord(toolID, func(r *pluginRecord) {
		origin := *r.Origin
		origin.Commit, origin.Tag = strings.Repeat("a", 40), ""
		r.Origin = &origin
	}); err != nil {
		t.Fatal(err)
	}
	_ = svc.Shutdown(ctx)
	if snap := toolOf(t, f.open()); snap.Trusted || snap.Approval.Reason != domain.ReasonUnnamedCommit {
		t.Fatalf("approval = %+v", snap.Approval)
	}
}

func TestMovedTagWaits(t *testing.T) {
	ctx := context.Background()
	f, svc := openInstaller(t)
	repo := newToolRepo(t)
	install(t, svc, repo.dir)
	repo.write("main.js", "two")
	before := repo.release("v1.1.0")
	// This update needs no approval, so the approval still names v1.0.0.
	if result, err := svc.Update(ctx, toolID, ""); err != nil || result.State != domain.UpdateInstalled {
		t.Fatalf("update = %+v, %v", result, err)
	}
	_ = svc.Shutdown(ctx)
	svc = f.open()
	f.waitRunning(svc)
	repo.git("tag", "-d", "v1.1.0")
	repo.write("main.js", "moved")
	after := repo.release("v1.1.0")

	if checks := svc.CheckUpdates(ctx); checks[0].State != domain.UpdateAvailable || !checks[0].TagMoved {
		t.Fatalf("checks = %+v", checks)
	}
	result, err := svc.Update(ctx, toolID, "")
	if err != nil || result.State != domain.UpdateWaiting {
		t.Fatalf("update = %+v, %v", result, err)
	}
	approval := result.Plugin.WaitingUpdate.Approval
	if approval.Reason != domain.ReasonTagMoved || !slices.Contains(approval.Changes, domain.ApprovalChange{Kind: domain.ChangeTagMoved, From: before, To: after}) {
		t.Fatalf("approval = %+v", approval)
	}
	if snap, err := svc.ApproveUpdate(ctx, toolID, approval.ContentHash); err != nil || !snap.Trusted {
		t.Fatalf("approved = %+v, %v", snap.Approval, err)
	}
}

func TestUpdateKeepsTheIDAndLocalEdits(t *testing.T) {
	ctx := context.Background()
	f, svc := openInstaller(t)
	repo := newToolRepo(t)
	install(t, svc, repo.dir)
	f.waitRunning(svc)

	repo.write("plugin.json", strings.Replace(toolManifest("2.0.0", ""), toolID, "acme.other", 1))
	repo.release("v2.0.0")
	_, err := svc.Update(ctx, toolID, "")
	wantCode(t, err, domain.InstallIDChanged)
	if snap := toolOf(t, svc); snap.Version != "1.0.0" || snap.State != domain.StateRunning {
		t.Fatalf("after a refused update: %+v", snap)
	}

	if err := os.WriteFile(f.installed("main.js"), []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = svc.Update(ctx, toolID, "")
	wantCode(t, err, domain.InstallLocallyChanged)
	if got := readFile(t, f.installed("main.js")); got != "mine" {
		t.Fatalf("the edit is gone: %q", got)
	}
	_, err = svc.Update(ctx, trackerID, "")
	wantCode(t, err, domain.InstallNotFromGit)
}

func TestFailedUpdateLeavesTheOldVersionWorking(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs folder permissions")
	}
	ctx := context.Background()
	f, svc := openInstaller(t)
	repo := newToolRepo(t)
	install(t, svc, repo.dir)
	f.waitRunning(svc)
	repo.write("plugin.json", toolManifest("1.1.0", ""))
	repo.release("v1.1.0")

	// The plugins folder cannot be changed, so the swap fails at the first rename.
	if err := os.Chmod(f.cfg.UserPluginsDir, 0o500); err != nil {
		t.Fatal(err)
	}
	_, err := svc.Update(ctx, toolID, "")
	if chmodErr := os.Chmod(f.cfg.UserPluginsDir, 0o755); chmodErr != nil {
		t.Fatal(chmodErr)
	}
	wantCode(t, err, domain.InstallNotSaved)
	f.waitRunning(svc)
	if snap := toolOf(t, svc); !snap.Trusted || snap.Version != "1.0.0" {
		t.Fatalf("after a failed update: %+v", snap)
	}
	if result, err := svc.Update(ctx, toolID, ""); err != nil || result.State != domain.UpdateInstalled {
		t.Fatalf("second try: %+v, %v", result, err)
	}
}

// A crash can stop an update at any rename. The daemon then has to start with
// the old version or with the new one, approved as before.
func TestCrashInTheMiddleOfAnUpdate(t *testing.T) {
	ctx := context.Background()
	for _, approved := range []bool{false, true} {
		for step, wantVersion := range []string{"1.0.0", "1.0.0", "2.0.0", "2.0.0"} {
			t.Run(fmt.Sprintf("approved=%t step=%d", approved, step), func(t *testing.T) {
				f, svc := openInstaller(t)
				repo := newToolRepo(t)
				install(t, svc, repo.dir)
				tail := ""
				if approved {
					tail = newRight
				}
				repo.write("plugin.json", toolManifest("2.0.0", tail))
				release := domain.Release{Commit: repo.release("v2.0.0"), Tag: "v2.0.0"}
				staged, err := svc.fetch(ctx, repo.dir, release)
				if err != nil {
					t.Fatal(err)
				}
				next := nextVersion{Origin: domain.OriginRecord{Origin: staged.origin, ContentHash: staged.preview.ContentHash}}
				if approved {
					next.Approval = &domain.Approval{PluginID: toolID, Version: "2.0.0", ContentHash: staged.preview.ContentHash,
						Level: domain.LevelTrustedProcess, Origin: staged.origin, Grants: rules.GrantsOf(staged.preview.Access)}
				}
				_ = svc.Shutdown(ctx)

				previous := filepath.Join(f.cfg.UserPluginsDir, ".installer", "previous", toolID)
				steps := []func() error{
					func() error { return svc.changeRecord(toolID, func(r *pluginRecord) { r.Next = &next }) },
					func() error {
						return errors.Join(os.MkdirAll(filepath.Dir(previous), 0o700), os.Rename(f.installed(""), previous))
					},
					func() error { return os.Rename(staged.files(), f.installed("")) },
					func() error { return os.RemoveAll(filepath.Join(previous, "plugin.json")) },
				}
				for _, act := range steps[:step+1] {
					if err := act(); err != nil {
						t.Fatal(err)
					}
				}

				svc = f.open()
				f.waitRunning(svc)
				if snap := toolOf(t, svc); snap.Version != wantVersion || !snap.Trusted || snap.Approval.Origin.Kind != domain.OriginGit {
					t.Fatalf("after the crash: version %s, %+v", snap.Version, snap.Approval)
				}
				f.wantCleanArea()
				if records, err := readState(f.cfg.StatePath); err != nil || records[toolID].Next != nil {
					t.Fatalf("state = %+v, %v", records[toolID], err)
				}
			})
		}
	}
}

func TestScansDuringUpdates(t *testing.T) {
	ctx := context.Background()
	f, svc := openInstaller(t)
	repo := newToolRepo(t)
	install(t, svc, repo.dir)
	f.waitRunning(svc)

	stop := make(chan struct{})
	var scans sync.WaitGroup
	for range 3 {
		scans.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				result, err := svc.Reload(ctx, "")
				if err != nil || len(result.Warnings) > 0 {
					t.Errorf("scan: %v %v", result.Warnings, err)
					return
				}
				if snap, err := svc.Get(toolID); err != nil || !snap.Trusted {
					t.Errorf("a scan saw a half of the update: %+v, %v", snap.Approval, err)
					return
				}
				// A start reads the folder without the lock of the scan.
				_, _ = svc.Restart(ctx, toolID)
			}
		})
	}
	for version := 2; version < 8; version++ {
		tag := fmt.Sprintf("%d.0.0", version)
		repo.write("plugin.json", toolManifest(tag, ""))
		repo.release(tag)
		if result, err := svc.Update(ctx, toolID, ""); err != nil || result.State != domain.UpdateInstalled || result.Plugin.Version != tag {
			t.Errorf("update to %s = %s %s, %v", tag, result.State, result.Plugin.Version, err)
		}
	}
	close(stop)
	scans.Wait()
	if snap := toolOf(t, svc); !snap.Trusted || snap.Version != "7.0.0" {
		t.Fatalf("in the end: %+v", snap)
	}
}

func TestRemove(t *testing.T) {
	ctx := context.Background()
	f, svc := openInstaller(t)
	repo := newToolRepo(t)
	install(t, svc, repo.dir)
	f.waitRunning(svc)
	data := svc.PluginDataDir(toolID)
	if err := os.MkdirAll(data, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := svc.Remove(ctx, toolID, Removal{}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-f.launcher.last().exited:
	default:
		t.Fatal("the process still runs")
	}
	if _, err := svc.Get(toolID); !errors.Is(err, ErrPluginNotFound) {
		t.Fatalf("removed plugin: %v", err)
	}
	if _, err := os.Stat(f.installed("")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("folder: %v", err)
	}
	if records, err := readState(f.cfg.StatePath); err != nil || records[toolID].Approval != nil || records[toolID].Origin != nil {
		t.Fatalf("state = %+v, %v", records[toolID], err)
	}
	if _, err := os.Stat(data); err != nil {
		t.Fatalf("the data went away without a question: %v", err)
	}
	f.wantCleanArea()

	staged, err := svc.StageInstall(ctx, repo.dir, "")
	if err != nil || staged.Preview.Approval.Reason != domain.ReasonNeverApproved {
		t.Fatalf("install again: %+v, %v", staged.Preview.Approval, err)
	}
	if _, err := svc.InstallStaged(ctx, staged.InstallID, staged.Preview.ContentHash, true); err != nil {
		t.Fatal(err)
	}
	if err := svc.Remove(ctx, toolID, Removal{DeleteData: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(data); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("data: %v", err)
	}
	wantCode(t, svc.Remove(ctx, "conduit.github", Removal{}), domain.InstallNotRemovable)
	if err := svc.Remove(ctx, "acme.unknown", Removal{}); !errors.Is(err, ErrPluginNotFound) {
		t.Fatalf("unknown plugin: %v", err)
	}
}

func TestInstallRefusals(t *testing.T) {
	ctx := context.Background()
	_, svc := openInstaller(t)
	stage := func(prepare func(gitRepo)) error {
		repo := newRepo(t)
		prepare(repo)
		repo.release("v1.0.0")
		_, err := svc.StageInstall(ctx, repo.dir, "")
		return err
	}
	wantCode(t, stage(func(gitRepo) {}), domain.InstallNoManifest)
	wantCode(t, stage(func(r gitRepo) { r.write("plugin.json", "{") }), domain.InstallInvalidPlugin)
	wantCode(t, stage(func(r gitRepo) {
		r.write("plugin.json", toolManifest("1.0.0", ""))
		if err := os.Symlink("../../../../etc", filepath.Join(r.dir, "out")); err != nil {
			t.Skip(err)
		}
	}), domain.InstallInvalidPlugin)
	wantCode(t, stage(func(r gitRepo) {
		r.write("plugin.json", strings.Replace(toolManifest("1.0.0", ""), toolID, trackerID, 1))
	}), domain.InstallAlreadyInstalled)
	_, err := svc.StageInstall(ctx, newRepo(t).dir, "")
	wantCode(t, err, domain.InstallNoManifest)
	_, err = svc.StageInstall(ctx, t.TempDir(), "")
	wantCode(t, err, domain.InstallNoAccess)

	svc.allowLocal = false
	_, err = svc.StageInstall(ctx, newToolRepo(t).dir, "")
	wantCode(t, err, domain.InstallInvalidAddress)
	entries, _ := os.ReadDir(svc.area.WorkDir())
	if len(entries) != 0 {
		t.Fatalf("refused installs left %v", entries)
	}
}
