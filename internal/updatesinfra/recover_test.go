package updatesinfra

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/MartinAndreev/conduit/internal/updates"
	"github.com/MartinAndreev/conduit/internal/updates/rules"
)

func TestMain(m *testing.M) {
	flush = func(*os.File) error { return nil }
	os.Exit(m.Run())
}

var oldData = map[string]string{
	"conduit.db": "old", "conduit.db-wal": "old log", "catalog.db": "old catalog",
	"config.yaml": "old config", "bot-mappings.yaml": "old bots", "project-settings.json": "old projects",
}

// convertedData is what the first start of the new version leaves. Its database
// has no log, and there is a file that the old version never had.
var convertedData = map[string]string{
	"conduit.db": "new", "conduit.db-tshm": "new memory", "catalog.db": "new catalog", "catalog.db-wal": "new log",
	"config.yaml": "new config", "bot-mappings.yaml": "old bots", "project-settings.json": "new projects", "plugins-state.json": "new plugins",
}

// writeData is what a version leaves in the folder when it ends.
func writeData(t *testing.T, dir string, data map[string]string) {
	t.Helper()
	for name := range readData(t, dir) {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	for name, content := range data {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// readData has the files of the folder, without the ones that were set aside.
func readData(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	data := map[string]string{}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		data[entry.Name()] = string(raw)
	}
	return data
}

func assertDatabaseIsWhole(t *testing.T, step string, data map[string]string) {
	t.Helper()
	_, memory := data["conduit.db-tshm"]
	if data["conduit.db"] == "old" && (data["conduit.db-wal"] != "old log" || memory) {
		t.Fatalf("%s: the old database has other files beside it: %v", step, data)
	}
}

var disks = map[string]func(string, string) error{
	"same disk":  nil,
	"other disk": func(string, string) error { return syscall.EXDEV },
}

// updateAndGoBack is all that the helper does when the new version does not come up.
func updateAndGoBack(t *testing.T, s *Swapper) error {
	for _, act := range []func() error{s.SaveData, s.Swap} {
		if err := act(); err != nil {
			return err
		}
	}
	writeData(t, s.Journal.Daemon.DataDir, convertedData)
	return s.GoBack()
}

// The new version never comes up. Wherever the computer goes off, and wherever it
// goes off again during the repair, the old version gets all of its data.
func TestCrashAtEachStepUntilTheOldVersionIsBack(t *testing.T) {
	testKinds(t, func(t *testing.T, kind updates.InstallKind) {
		for disk, rename := range disks {
			t.Run(disk, func(t *testing.T) {
				t.Parallel()
				seen := map[string]bool{}
				for n := 0; ; n++ {
					step := crashAndRepair(t, kind, rename, n, 0)
					if step == "" {
						break
					}
					seen[strings.Fields(step)[0]] = true
					for m := 1; crashAndRepair(t, kind, rename, n, m) != ""; m++ {
					}
				}
				want := []string{"save", "journal", "replace", "undo", "clear", "restore"}
				if rename != nil {
					want = append(want, "place", "copied")
				}
				for _, step := range want {
					if !seen[step] {
						t.Errorf("no crash at %q", step)
					}
				}
			})
		}
	})
}

// crashAndRepair crashes the update at step n and the repair at step m, where 0 is
// no second crash. It returns "" when there is no such step any more.
func crashAndRepair(t *testing.T, kind updates.InstallKind, rename func(string, string) error, n, m int) string {
	t.Helper()
	swapper, locked := stagedUpdate(t, kind)
	dataDir := swapper.Journal.Daemon.DataDir
	writeData(t, dataDir, oldData)
	step := crash(n, func(stop func(string) error) {
		swapper.hooks = hooks{step: stop, rename: rename}
		if err := updateAndGoBack(t, swapper); err != nil {
			t.Fatal(err)
		}
	})
	if step == "" {
		return ""
	}
	assertDatabaseIsWhole(t, step, readData(t, dataDir))
	if _, err := repair(swapper, false, hooks{}); err != nil {
		t.Fatalf("%s: a window that opens while the helper works: %v", step, err)
	}
	locked.Unlock()

	if m > 0 {
		second := crash(m-1, func(stop func(string) error) {
			startUntilSettled(t, swapper, hooks{step: stop, rename: rename})
		})
		if second == "" {
			return ""
		}
		step += ", then " + second
		assertDatabaseIsWhole(t, step, readData(t, dataDir))
	}
	startUntilSettled(t, swapper, hooks{rename: rename})
	if got := installedVersion(t, swapper.Journal.Installation); got != "old" {
		t.Fatalf("%s: installed: %s", step, got)
	}
	if got := readData(t, dataDir); !maps.Equal(got, oldData) {
		t.Fatalf("%s: the old version gets %v", step, got)
	}
	assertNoArea(t, locked.Area)
	return step
}

// startUntilSettled starts the daemon until the update has ended. The new version
// converts the data each time and fails.
func startUntilSettled(t *testing.T, s *Swapper, h hooks) {
	t.Helper()
	for range 6 {
		if _, err := repair(s, true, h); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(s.Area.Dir); errors.Is(err, os.ErrNotExist) {
			return
		}
		if installedVersion(t, s.Journal.Installation) == "new" {
			writeData(t, s.Journal.Daemon.DataDir, convertedData)
		}
	}
	t.Fatal("the update never ends")
}

// The new version works. After it came up, no crash may bring the old data back.
func TestCrashAtEachStepKeepsNewWork(t *testing.T) {
	testKinds(t, func(t *testing.T, kind updates.InstallKind) {
		kept := 0
		for n := 0; ; n++ {
			swapper, locked := stagedUpdate(t, kind)
			i, dataDir := swapper.Journal.Installation, swapper.Journal.Daemon.DataDir
			writeData(t, dataDir, oldData)
			step := crash(n, func(stop func(string) error) {
				swapper.hooks.step = stop
				if err := errors.Join(swapper.SaveData(), swapper.Swap()); err != nil {
					t.Fatal(err)
				}
				if err := swapper.before("the helper waits"); err != nil {
					t.Fatal(err)
				}
			})
			locked.Unlock()
			if step == "" {
				break
			}
			for range 2 {
				if _, err := repair(swapper, true, hooks{}); err != nil {
					t.Fatalf("%s: %v", step, err)
				}
				if installedVersion(t, i) == "old" {
					break
				}
				work := maps.Clone(convertedData)
				work["conduit.db"] = "new work"
				writeData(t, dataDir, work)
				if err := ConfirmStart(i, dataDir); err != nil {
					t.Fatalf("%s: %v", step, err)
				}
				if got := readData(t, dataDir)["conduit.db"]; got != "new work" {
					t.Fatalf("%s: the work is lost: %q", step, got)
				}
				kept++
			}
			if _, err := repair(swapper, true, hooks{}); err != nil {
				t.Fatal(err)
			}
			assertNoArea(t, locked.Area)
		}
		if kept == 0 {
			t.Error("the new version never ran")
		}
	})
}

// The helper dies while it still has the lock, after the daemon came up.
func TestConfirmStartBesideTheHelper(t *testing.T) {
	swapper, locked := replacedUpdate(t)
	i, dataDir := swapper.Journal.Installation, swapper.Journal.Daemon.DataDir
	if err := ConfirmStart(i, t.TempDir()); err != nil || locked.NewVersionStarted() {
		t.Fatalf("a daemon with other data proves nothing: %v", err)
	}
	if err := ConfirmStart(i, dataDir); err != nil {
		t.Fatal(err)
	}
	if !locked.Pending() || !locked.NewVersionStarted() {
		t.Fatal("the daemon took the update from the helper, or left no mark")
	}
	locked.Unlock()
	if result, err := repair(swapper, true, hooks{}); err != nil || !result.Updated {
		t.Fatalf("%+v, %v", result, err)
	}
	if got := readData(t, dataDir)["conduit.db"]; got != "new" || installedVersion(t, i) != "new" {
		t.Errorf("the new version was taken back: %q", got)
	}
}

func replacedUpdate(t *testing.T) (*Swapper, *LockedArea) {
	t.Helper()
	swapper, locked := stagedUpdate(t, updates.InstallFolder)
	writeData(t, swapper.Journal.Daemon.DataDir, oldData)
	if err := errors.Join(swapper.SaveData(), swapper.Swap()); err != nil {
		t.Fatal(err)
	}
	writeData(t, swapper.Journal.Daemon.DataDir, convertedData)
	return swapper, locked
}

func failOnce(at string, err error) func(string) error {
	return func(name string) error {
		if name != at || err == nil {
			return nil
		}
		failure := err
		err = nil
		return failure
	}
}

func TestGoBackOnAFullDisk(t *testing.T) {
	t.Run("the data", func(t *testing.T) {
		swapper, locked := replacedUpdate(t)
		dataDir := swapper.Journal.Daemon.DataDir
		swapper.hooks.step = failOnce("restore conduit.db", syscall.ENOSPC)
		err := swapper.GoBack()
		if !errors.Is(err, ErrNotRestored) || updates.ProblemOf(err) != updates.ProblemDiskFull {
			t.Fatalf("got %v", err)
		}
		if !locked.Pending() || readData(t, dataDir)["conduit.db"] != "" {
			t.Fatal("the update looks complete")
		}
		if err := locked.DiscardLeftovers(); updates.ProblemOf(err) != updates.ProblemBusy {
			t.Fatalf("the next update deletes the only copy: %v", err)
		}
		still := hooks{step: func(name string) error {
			if name == "restore conduit.db" {
				return syscall.ENOSPC
			}
			return nil
		}}
		for _, daemon := range []bool{true, false} {
			if _, err := repair(swapper, daemon, still); !errors.Is(err, ErrNotRestored) || updates.ProblemOf(err) != updates.ProblemDiskFull {
				t.Fatalf("daemon %v starts on incomplete data: %v", daemon, err)
			}
		}
		if result, err := repair(swapper, true, hooks{}); err != nil || !result.WentBack {
			t.Fatalf("%+v, %v", result, err)
		}
		if got := readData(t, dataDir); !maps.Equal(got, oldData) {
			t.Fatalf("got %v", got)
		}
	})
	t.Run("the journal", func(t *testing.T) {
		swapper, locked := replacedUpdate(t)
		defer locked.Unlock()
		swapper.hooks.step = failOnce("journal restoring", syscall.ENOSPC)
		if err := swapper.GoBack(); err != nil {
			t.Fatalf("the spare space was not used: %v", err)
		}
		if got := readData(t, swapper.Journal.Daemon.DataDir); !maps.Equal(got, oldData) {
			t.Fatalf("got %v", got)
		}
	})
}

// The old version runs again, and then the helper dies before it cleans up.
func TestNoSecondWayBack(t *testing.T) {
	swapper, locked := replacedUpdate(t)
	dataDir := swapper.Journal.Daemon.DataDir
	if err := swapper.GoBack(); err != nil {
		t.Fatal(err)
	}
	work := maps.Clone(oldData)
	work["plugins-state.json"] = "a plugin since then"
	writeData(t, dataDir, work)
	locked.Unlock()
	if _, err := repair(swapper, true, hooks{}); err != nil {
		t.Fatal(err)
	}
	if got := readData(t, dataDir); !maps.Equal(got, work) {
		t.Fatalf("the work is lost: %v", got)
	}
	assertNoArea(t, locked.Area)
}

func TestRepairKeepsDataOfTheFailedVersion(t *testing.T) {
	swapper, locked := replacedUpdate(t)
	dataDir := swapper.Journal.Daemon.DataDir
	if err := swapper.MarkTried(); err != nil {
		t.Fatal(err)
	}
	locked.Unlock()
	result, err := repair(swapper, true, hooks{})
	if err != nil || !result.WentBack || !result.Restart {
		t.Fatalf("%+v, %v", result, err)
	}
	if raw, err := os.ReadFile(filepath.Join(dataDir, result.SetAside, "conduit.db")); err != nil || string(raw) != "new" {
		t.Errorf("the data of the new version is gone: %q, %v", raw, err)
	}
}

func TestRepairLeavesDataThatIsInUse(t *testing.T) {
	swapper, locked := replacedUpdate(t)
	if err := swapper.MarkTried(); err != nil {
		t.Fatal(err)
	}
	locked.Unlock()
	result, err := Recoverer{
		Installation: swapper.Journal.Installation,
		LockData:     func(string) (func() error, bool, error) { return nil, false, nil },
	}.Run()
	if err != nil || result.Interrupted || !locked.Pending() {
		t.Fatalf("%+v, %v", result, err)
	}
	if got := readData(t, swapper.Journal.Daemon.DataDir); !maps.Equal(got, convertedData) {
		t.Fatalf("the data changed under a daemon: %v", got)
	}
}

// A daemon can get the lock of the data right after the helper failed to restore it.
func TestNoStartBesideAFailedRestore(t *testing.T) {
	swapper, locked := replacedUpdate(t)
	defer locked.Unlock()
	if _, err := repair(swapper, true, hooks{}); err != nil {
		t.Fatalf("the daemon that the helper starts: %v", err)
	}
	if err := swapper.enter(rules.SwapRestoring); err != nil {
		t.Fatal(err)
	}
	if _, err := repair(swapper, true, hooks{}); !errors.Is(err, ErrNotRestored) {
		t.Fatalf("got %v", err)
	}
}

// While going back waits for space, a person installs another version by hand.
func TestGoBackKeepsAProgramInstalledByHand(t *testing.T) {
	swapper, locked := replacedUpdate(t)
	swapper.hooks.step = failOnce("restore conduit.db", syscall.ENOSPC)
	if err := swapper.GoBack(); err == nil {
		t.Fatal("no failure")
	}
	locked.Unlock()
	program := DaemonProgram(swapper.Journal.Installation)
	if err := os.WriteFile(program, []byte("by hand"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := repair(swapper, true, hooks{}); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(program); string(raw) != "by hand" {
		t.Errorf("the program is %q", raw)
	}
}
