package updates_test

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	appupdates "github.com/MartinAndreev/conduit/internal/app/updates"
	"github.com/MartinAndreev/conduit/internal/updates"
	"github.com/MartinAndreev/conduit/internal/updates/rules"
	"github.com/MartinAndreev/conduit/internal/updatesinfra"
	"github.com/MartinAndreev/conduit/internal/updatesinfra/updatestest"
)

func requireRelease(t *testing.T) {
	t.Helper()
	if rules.AssetName("1.0.0", runtime.GOOS, runtime.GOARCH) == "" {
		t.Skip("no release for this system")
	}
}

func waitUntil(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if done() {
			return
		}
	}
	t.Fatalf("waited too long: %s", what)
}

func programVersion(t *testing.T, i updates.Installation) string {
	t.Helper()
	out, err := exec.Command(updatesinfra.DaemonProgram(i), "--version").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimPrefix(strings.TrimSpace(string(out)), "conduit ")
}

func TestChecks(t *testing.T) {
	fake := updatestest.NewGitHub(t, "2.0.0", []byte("package"))
	var events atomic.Int32
	config := appupdates.Config{
		Version: "1.0.0", DataDir: t.TempDir(), GitHub: updatesinfra.NewGitHub(fake.Transport),
		Installation: updates.Installation{Kind: updates.InstallCLI, Root: t.TempDir()},
		PublishLive:  func(string, any) { events.Add(1) },
		RunningTurns: func() int { return 3 },
	}
	service := appupdates.NewService(config)
	defer service.Close()
	if status := service.Status(); status.Offer != nil || !status.Automatic || status.CheckedAt != nil {
		t.Fatalf("before a check: %+v", status)
	}
	status := service.Check()
	if status.Offer == nil || status.Offer.Version != "2.0.0" || status.Offer.ManualReason != updates.ManualCLIOnly || status.RunningTurns != 3 {
		t.Fatalf("after a check: %+v", status)
	}
	if events.Load() != 2 {
		t.Errorf("%d events", events.Load())
	}
	if _, err := service.Install("2.0.0"); !errors.Is(err, updates.ErrManualOnly) {
		t.Errorf("an installation without the app: %v", err)
	}
	if _, err := service.Install("3.0.0"); !errors.Is(err, updates.ErrNotOffered) {
		t.Errorf("a version that nobody saw: %v", err)
	}

	// Without a connection the known version stays.
	fake.Status = http.StatusForbidden
	if status := service.Check(); status.CheckProblem != updates.ProblemRateLimited || status.Offer == nil || status.Progress.Phase != updates.PhaseIdle {
		t.Fatalf("after a failed check: %+v", status)
	}
	fake.Status, fake.Version = 0, "0.9.0"
	if status := service.Check(); status.CheckProblem != "" || status.Offer != nil {
		t.Fatalf("an older version was offered: %+v", status)
	}
}

func TestAutomaticChecks(t *testing.T) {
	fake := updatestest.NewGitHub(t, "2.0.0", nil)
	config := appupdates.Config{
		Version: "1.0.0", DataDir: t.TempDir(), GitHub: updatesinfra.NewGitHub(fake.Transport),
		FirstCheck: time.Millisecond, CheckEvery: 10 * time.Millisecond,
	}
	service := appupdates.NewService(config)
	service.Start()
	waitUntil(t, "two checks", func() bool { return len(fake.Requests()) >= 2 })
	if _, err := service.SetAutomatic(false); err != nil {
		t.Fatal(err)
	}
	if err := service.Close(); err != nil {
		t.Fatal(err)
	}

	// Its own server: the first one may still count a request that Close cancelled.
	fake = updatestest.NewGitHub(t, "2.0.0", nil)
	config.GitHub = updatesinfra.NewGitHub(fake.Transport)
	service = appupdates.NewService(config)
	service.Start()
	defer service.Close()
	time.Sleep(100 * time.Millisecond)
	if after := len(fake.Requests()); service.Status().Automatic || after != 0 {
		t.Fatalf("%d checks after they were turned off", after)
	}
	if status := service.Check(); status.Offer == nil {
		t.Fatal("a check by hand does not work")
	}
	before := len(fake.Requests())
	if _, err := service.SetAutomatic(true); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "a check after turning them on", func() bool { return len(fake.Requests()) > before })
}

func TestInstallPreparesAndStopsTheDaemon(t *testing.T) {
	requireRelease(t)
	running := updatestest.Install(t, t.TempDir(), updatestest.Program{Version: "1.0.0"})
	next := updatestest.Install(t, t.TempDir(), updatestest.Program{Version: "2.0.0"})
	fake := updatestest.NewGitHub(t, "2.0.0", updatestest.Pack(t, next))
	fake.Slow = 30 * time.Millisecond
	var stopped atomic.Bool
	helper := func(_ context.Context, area updatesinfra.Area) error {
		locked, err := area.Lock()
		if err != nil {
			return err
		}
		defer locked.Unlock()
		if journal, err := area.ReadJournal(); err != nil || journal.To != "2.0.0" || journal.Daemon.Args[0] != "daemon" {
			t.Errorf("journal %+v, %v", journal, err)
		}
		return nil
	}
	config := appupdates.Config{
		Version: "1.0.0", DataDir: t.TempDir(), Installation: running, GitHub: updatesinfra.NewGitHub(fake.Transport),
		Daemon:      updatesinfra.DaemonStart{Args: []string{"daemon"}},
		StartHelper: helper, StopDaemon: func() { stopped.Store(true) },
	}

	t.Run("a wrong checksum changes nothing", func(t *testing.T) {
		service := appupdates.NewService(config)
		defer service.Close()
		wrong := "sha256:" + strings.Repeat("0", 64)
		fake.Digest = &wrong
		defer func() { fake.Digest = nil }()
		if status := service.Check(); status.Offer == nil || status.Offer.ManualReason != "" {
			t.Fatalf("no offer: %+v", status)
		}
		if _, err := service.Install("2.0.0"); err != nil {
			t.Fatal(err)
		}
		waitUntil(t, "the failure", func() bool { return service.Status().Progress.Phase == updates.PhaseFailed })
		if progress := service.Status().Progress; progress.Problem != updates.ProblemChecksum || stopped.Load() {
			t.Fatalf("%+v, stopped %v", progress, stopped.Load())
		}
		if _, err := os.Lstat(updatesinfra.AreaOf(running).Dir); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("the download is still there: %v", err)
		}
	})

	t.Run("a good one goes on", func(t *testing.T) {
		service := appupdates.NewService(config)
		defer service.Close()
		service.Check()
		if _, err := service.Install("2.0.0"); err != nil {
			t.Fatal(err)
		}
		if _, err := service.Install("2.0.0"); !errors.Is(err, updates.ErrInProgress) {
			t.Errorf("a second update at once: %v", err)
		}
		if _, err := service.Restart("2.0.0"); !errors.Is(err, updates.ErrNotReady) {
			t.Errorf("a restart during the download: %v", err)
		}
		waitUntil(t, "progress", func() bool { return service.Status().Progress.Downloaded > 0 })
		waitUntil(t, "the download", func() bool { return service.Status().Progress.Phase == updates.PhaseReady })
		// A window that opens now looks for leftovers.
		if _, err := (updatesinfra.Recoverer{Installation: running}).Run(); err != nil {
			t.Fatal(err)
		}
		if _, err := service.Restart("3.0.0"); !errors.Is(err, updates.ErrNotReady) {
			t.Errorf("a restart into a version that nobody saw: %v", err)
		}
		if stopped.Load() {
			t.Fatal("the daemon stopped before a person asked for the restart")
		}
		if _, err := service.Restart("2.0.0"); err != nil {
			t.Fatal(err)
		}
		waitUntil(t, "the end of the daemon", stopped.Load)
		if phase := service.Status().Progress.Phase; phase != updates.PhaseRestarting {
			t.Errorf("phase %s", phase)
		}
		if got := programVersion(t, running); got != "1.0.0" {
			t.Errorf("the app changed while the daemon runs: %s", got)
		}
	})

	t.Run("a helper that does not start", func(t *testing.T) {
		stopped.Store(false)
		config.StartHelper = func(context.Context, updatesinfra.Area) error { return errors.New("no") }
		service := appupdates.NewService(config)
		defer service.Close()
		service.Check()
		if _, err := service.Install("2.0.0"); err != nil {
			t.Fatal(err)
		}
		waitUntil(t, "the download", func() bool { return service.Status().Progress.Phase == updates.PhaseReady })
		if _, err := service.Restart("2.0.0"); err != nil {
			t.Fatal(err)
		}
		waitUntil(t, "the failure", func() bool { return service.Status().Progress.Phase == updates.PhaseFailed })
		if stopped.Load() {
			t.Error("the daemon was stopped")
		}
	})

	t.Run("a closed service forgets what is ready", func(t *testing.T) {
		service := appupdates.NewService(config)
		service.Check()
		if _, err := service.Install("2.0.0"); err != nil {
			t.Fatal(err)
		}
		waitUntil(t, "the download", func() bool { return service.Status().Progress.Phase == updates.PhaseReady })
		if err := service.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(updatesinfra.AreaOf(running).Dir); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("the download is still there: %v", err)
		}
	})

	t.Run("a closed service ends the download", func(t *testing.T) {
		service := appupdates.NewService(config)
		service.Check()
		if _, err := service.Install("2.0.0"); err != nil {
			t.Fatal(err)
		}
		if err := service.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(updatesinfra.AreaOf(running).Dir); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("the download is still there: %v", err)
		}
	})
}

func TestUnwritableFolderIsManual(t *testing.T) {
	requireRelease(t)
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs the rights of Unix")
	}
	parent := t.TempDir()
	running := updatestest.Install(t, parent, updatestest.Program{Version: "1.0.0"})
	folder := parent
	if running.Kind == updates.InstallFolder {
		folder = running.Root
	}
	if err := os.Chmod(folder, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(folder, 0o755)
	fake := updatestest.NewGitHub(t, "2.0.0", []byte("package"))
	service := appupdates.NewService(appupdates.Config{Version: "1.0.0", DataDir: t.TempDir(), Installation: running, GitHub: updatesinfra.NewGitHub(fake.Transport)})
	defer service.Close()
	if status := service.Check(); status.Offer == nil || status.Offer.ManualReason != updates.ManualNotWritable {
		t.Fatalf("%+v", status.Offer)
	}
}

// preparedUpdate is an installation that the daemon has just left to the helper.
func preparedUpdate(t *testing.T, next updatestest.Program) (updates.Installation, appupdates.Helper, string) {
	t.Helper()
	requireRelease(t)
	dataDir := t.TempDir()
	running := updatestest.Install(t, t.TempDir(), updatestest.Program{Version: "1.0.0"})
	fake := updatestest.NewGitHub(t, next.Version, updatestest.Pack(t, updatestest.Install(t, t.TempDir(), next)))
	github := updatesinfra.NewGitHub(fake.Transport)
	latest, err := github.Latest(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	area := updatesinfra.AreaOf(running)
	locked, err := area.Lock()
	if err != nil {
		t.Fatal(err)
	}
	err = locked.Prepare(t.Context(), github, updatesinfra.Package{
		Installation: running, Release: latest.Release, From: "1.0.0",
		AssetName: rules.AssetName(next.Version, runtime.GOOS, runtime.GOARCH),
		Daemon:    updatesinfra.DaemonStart{Args: []string{"daemon", dataDir}, DataDir: dataDir, WorkDir: dataDir},
	}, func(updates.Phase, int64, int64) {})
	if err != nil {
		t.Fatal(err)
	}
	locked.Unlock()
	t.Cleanup(func() {
		// Ends the fake daemon before its folder is deleted.
		_ = os.WriteFile(filepath.Join(dataDir, "stop"), nil, 0o600)
		time.Sleep(200 * time.Millisecond)
	})
	return running, appupdates.Helper{
		Area:  area,
		Ready: func() {},
		TryTakeDaemon: func(context.Context, string) (func() error, bool, error) {
			return func() error { return nil }, true, nil
		},
		DaemonVersion: func(context.Context, string) string {
			version, _ := os.ReadFile(filepath.Join(dataDir, "running-version"))
			return string(version)
		},
		OpenWindow:    func(updates.Installation) error { t.Error("a window opened"); return nil },
		StopTimeout:   time.Second,
		WindowTimeout: 2 * time.Second,
		StartTimeout:  10 * time.Second,
	}, dataDir
}

func TestHelperStartsTheNewVersion(t *testing.T) {
	installation, helper, dataDir := preparedUpdate(t, updatestest.Program{Version: "2.0.0"})
	letGo := updatesinfra.HoldWindow(installation)
	var closed atomic.Bool
	opened := ""
	helper.OpenWindow = func(i updates.Installation) error {
		if updatesinfra.AreaOf(i).WindowsMustClose() {
			t.Error("the new window would close at once")
		}
		opened = programVersion(t, i)
		return nil
	}
	daemonStops := 0
	helper.TryTakeDaemon = func(context.Context, string) (func() error, bool, error) {
		if daemonStops++; daemonStops < 3 {
			if helper.Area.WindowsMustClose() {
				t.Error("the windows close while the daemon still runs")
			}
			return nil, false, nil
		}
		return func() error { return nil }, true, nil
	}
	go func() {
		for !helper.Area.WindowsMustClose() {
			time.Sleep(10 * time.Millisecond)
		}
		closed.Store(true)
		letGo()
	}()
	if err := helper.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !closed.Load() {
		t.Error("the helper did not wait for the window")
	}
	if opened != "2.0.0" || programVersion(t, installation) != "2.0.0" || helper.DaemonVersion(t.Context(), "") != "2.0.0" {
		t.Errorf("window %q, program %s, daemon %s", opened, programVersion(t, installation), helper.DaemonVersion(t.Context(), ""))
	}
	if _, err := os.Lstat(helper.Area.Dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("leftovers: %v", err)
	}
	service := appupdates.NewService(appupdates.Config{Version: "2.0.0", DataDir: dataDir})
	defer service.Close()
	if phase := service.Status().Progress.Phase; phase != updates.PhaseIdle {
		t.Errorf("phase %s", phase)
	}
}

func TestHelperGoesBackWhenTheNewVersionDoesNotStart(t *testing.T) {
	installation, helper, dataDir := preparedUpdate(t, updatestest.Program{Version: "2.0.0", Broken: true})
	helper.StartTimeout = 2 * time.Second
	database := filepath.Join(dataDir, "conduit.db")
	if err := os.WriteFile(database, []byte("old format"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := helper.Run(t.Context()); updates.ProblemOf(err) != updates.ProblemNotStarted {
		t.Fatalf("got %v", err)
	}
	if raw, err := os.ReadFile(database); err != nil || string(raw) != "old format" {
		t.Errorf("the old version gets the database %q, %v", raw, err)
	}
	if _, err := os.Lstat(database + "-wal"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a file of the new version stays: %v", err)
	}
	expectOldVersion(t, installation, helper, dataDir, updates.ProblemNotStarted)
}

func TestHelperGoesBackWhenAWindowStays(t *testing.T) {
	installation, helper, dataDir := preparedUpdate(t, updatestest.Program{Version: "2.0.0"})
	defer updatesinfra.HoldWindow(installation)()
	opened := false
	helper.OpenWindow = func(updates.Installation) error { opened = true; return nil }
	if err := helper.Run(t.Context()); updates.ProblemOf(err) != updates.ProblemWindowOpen {
		t.Fatalf("got %v", err)
	}
	expectOldVersion(t, installation, helper, dataDir, updates.ProblemWindowOpen)
	if !opened {
		t.Error("no window shows the reason")
	}
}

func TestHelperGoesBackWhenAWindowHasUnsavedFiles(t *testing.T) {
	installation, helper, dataDir := preparedUpdate(t, updatestest.Program{Version: "2.0.0"})
	defer updatesinfra.HoldWindow(installation)()
	helper.WindowTimeout = time.Minute // The answer of the window makes it short.
	go func() {
		for !helper.Area.WindowsMustClose() {
			time.Sleep(10 * time.Millisecond)
		}
		_ = helper.Area.KeepWindow()
	}()
	if err := helper.Run(t.Context()); updates.ProblemOf(err) != updates.ProblemUnsavedFiles {
		t.Fatalf("got %v", err)
	}
	expectOldVersion(t, installation, helper, dataDir, updates.ProblemUnsavedFiles)
}

// CheckStaged knows only the checksum of one program, and a lot of time passes
// after it.
func TestHelperChecksTheWholeAppBeforeTheSwap(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("only macOS has apps")
	}
	installation, helper, dataDir := preparedUpdate(t, updatestest.Program{Version: "2.0.0"})
	journal, err := helper.Area.ReadJournal()
	if err != nil {
		t.Fatal(err)
	}
	helper.TryTakeDaemon = func(context.Context, string) (func() error, bool, error) {
		window := updatesinfra.WindowProgram(updates.Installation{Kind: installation.Kind, Root: filepath.Join(helper.Area.Dir, journal.Staged)})
		return func() error { return nil }, true, os.WriteFile(window, []byte("another program"), 0o755)
	}
	if err := helper.Run(t.Context()); updates.ProblemOf(err) != updates.ProblemSignature {
		t.Fatalf("got %v", err)
	}
	expectOldVersion(t, installation, helper, dataDir, updates.ProblemSignature)
}

// recoverer is the start of the next daemon.
func recoverer(i updates.Installation, version, dataDir string) updatesinfra.Recoverer {
	return updatesinfra.Recoverer{
		Installation: i, Version: version, DataDir: dataDir,
		LockData: func(string) (func() error, bool, error) { return func() error { return nil }, true, nil },
	}
}

func TestHelperKeepsTheDataThatItCannotRestore(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs the rights of Unix")
	}
	installation, helper, dataDir := preparedUpdate(t, updatestest.Program{Version: "2.0.0", Broken: true})
	helper.StartTimeout = time.Second
	database := filepath.Join(dataDir, "conduit.db")
	if err := os.WriteFile(database, []byte("old format"), 0o600); err != nil {
		t.Fatal(err)
	}
	saved := filepath.Join(helper.Area.Dir, "data")
	defer os.Chmod(saved, 0o700)
	locks := 0
	helper.TryTakeDaemon = func(context.Context, string) (func() error, bool, error) {
		if locks++; locks == 2 {
			// The new version has converted the data, and now the copy can't be moved.
			if err := os.Chmod(saved, 0); err != nil {
				t.Error(err)
			}
		}
		return func() error { return nil }, true, nil
	}
	if err := helper.Run(t.Context()); !errors.Is(err, updatesinfra.ErrNotRestored) {
		t.Fatalf("got %v", err)
	}
	if got := helper.DaemonVersion(t.Context(), ""); got != "" {
		t.Fatalf("version %s started on data of the new one", got)
	}
	if !helper.Area.Pending() {
		t.Fatal("the only copy of the data is gone")
	}
	if _, err := appupdates.Recover(recoverer(installation, "1.0.0", dataDir)); !errors.Is(err, updatesinfra.ErrNotRestored) {
		t.Fatalf("the next start opens the data: %v", err)
	}

	if err := os.Chmod(saved, 0o700); err != nil {
		t.Fatal(err)
	}
	if restart, err := appupdates.Recover(recoverer(installation, "1.0.0", dataDir)); err != nil || restart {
		t.Fatalf("restart %v, %v", restart, err)
	}
	if raw, err := os.ReadFile(database); err != nil || string(raw) != "old format" || programVersion(t, installation) != "1.0.0" {
		t.Errorf("version %s gets the database %q, %v", programVersion(t, installation), raw, err)
	}
	service := appupdates.NewService(appupdates.Config{Version: "1.0.0", DataDir: dataDir})
	defer service.Close()
	if progress := service.Status().Progress; progress.Problem != updates.ProblemNotStarted {
		t.Errorf("the user reads %+v", progress)
	}
}

func TestHelperLeavesDataThatSomebodyUses(t *testing.T) {
	installation, helper, dataDir := preparedUpdate(t, updatestest.Program{Version: "2.0.0", Broken: true})
	helper.StartTimeout = time.Second
	database := filepath.Join(dataDir, "conduit.db")
	if err := os.WriteFile(database, []byte("old format"), 0o600); err != nil {
		t.Fatal(err)
	}
	locks := 0
	helper.TryTakeDaemon = func(context.Context, string) (func() error, bool, error) {
		locks++
		return func() error { return nil }, locks == 1, nil
	}
	if err := helper.Run(t.Context()); updates.ProblemOf(err) != updates.ProblemNotStarted {
		t.Fatalf("got %v", err)
	}
	if raw, _ := os.ReadFile(database); string(raw) != "converted" || !helper.Area.Pending() || helper.DaemonVersion(t.Context(), "") != "" {
		t.Fatalf("something changed beside a daemon: database %q, pending %v", raw, helper.Area.Pending())
	}

	// The next start is with the new program, which had its chance.
	restart, err := appupdates.Recover(recoverer(installation, "2.0.0", dataDir))
	if err != nil || !restart {
		t.Fatalf("restart %v, %v", restart, err)
	}
	if raw, _ := os.ReadFile(database); string(raw) != "old format" || programVersion(t, installation) != "1.0.0" {
		t.Errorf("version %s gets the database %q", programVersion(t, installation), raw)
	}
}

func TestHelperLeavesARunningDaemonAlone(t *testing.T) {
	installation, helper, _ := preparedUpdate(t, updatestest.Program{Version: "2.0.0"})
	helper.TryTakeDaemon = func(context.Context, string) (func() error, bool, error) { return nil, false, nil }
	if err := helper.Run(t.Context()); err == nil {
		t.Fatal("the update went on beside a running daemon")
	}
	if got := programVersion(t, installation); got != "1.0.0" {
		t.Errorf("installed: %s", got)
	}
	if got := helper.DaemonVersion(t.Context(), ""); got != "" {
		t.Errorf("a second daemon was started: %s", got)
	}
}

func expectOldVersion(t *testing.T, i updates.Installation, helper appupdates.Helper, dataDir string, problem updates.Problem) {
	t.Helper()
	if got := programVersion(t, i); got != "1.0.0" {
		t.Errorf("installed: %s", got)
	}
	if got := helper.DaemonVersion(t.Context(), ""); got != "1.0.0" {
		t.Errorf("the daemon that runs: %s", got)
	}
	if _, err := os.Lstat(helper.Area.Dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("leftovers: %v", err)
	}
	config := appupdates.Config{Version: "1.0.0", DataDir: dataDir}
	service := appupdates.NewService(config)
	defer service.Close()
	if progress := service.Status().Progress; progress.Phase != updates.PhaseFailed || progress.Problem != problem {
		t.Errorf("the user reads %+v", progress)
	}
	second := appupdates.NewService(config)
	defer second.Close()
	if progress := second.Status().Progress; progress.Phase != updates.PhaseIdle {
		t.Errorf("the reason comes back after the next start: %+v", progress)
	}
}
