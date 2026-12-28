package updatesinfra

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/MartinAndreev/conduit/internal/updates"
)

var errCrash = errors.New("crash")

// stagedUpdate has an installation of text files with the new version beside it.
func stagedUpdate(t *testing.T, kind updates.InstallKind) (Swapper, *LockedArea) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "conduit")
	if kind == updates.InstallMacApp {
		root += ".app"
	}
	installation := updates.Installation{Kind: kind, Root: root}
	area := AreaOf(installation)
	staged := updates.Installation{Kind: kind, Root: area.path(areaNewFolder, filepath.Base(root))}
	put := func(name, content string) {
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for version, i := range map[string]updates.Installation{"old": installation, "new": staged} {
		put(DaemonProgram(i), version+" daemon")
		put(WindowProgram(i), version+" window")
	}
	if kind == updates.InstallFolder {
		put(filepath.Join(root, "notes.txt"), "of the user")
		put(filepath.Join(root, "LICENSE.md"), "old license")
		put(filepath.Join(staged.Root, "LICENSE.md"), "new license")
	}
	journal := Journal{Installation: installation, From: "1.0.0", To: "2.0.0", Staged: filepath.Join(areaNewFolder, filepath.Base(root))}
	swapper := Swapper{Area: area, Journal: journal}
	for _, name := range swapNames(installation, staged) {
		file := SwapFile{Name: name}
		file.OldSHA256, file.NewSHA256 = swapper.checksum(swapper.installed(file)), swapper.checksum(swapper.staged(file))
		swapper.Journal.Files = append(swapper.Journal.Files, file)
	}
	locked, err := area.Lock()
	if err != nil {
		t.Fatal(err)
	}
	if err := area.WriteJournal(swapper.Journal); err != nil {
		t.Fatal(err)
	}
	return swapper, locked
}

// installedVersion is "old" or "new", and fails for a mix of both.
func installedVersion(t *testing.T, i updates.Installation) string {
	t.Helper()
	daemon, errDaemon := os.ReadFile(DaemonProgram(i))
	window, errWindow := os.ReadFile(WindowProgram(i))
	if err := errors.Join(errDaemon, errWindow); err != nil {
		t.Fatal(err)
	}
	version := string(daemon[:3])
	if string(window) != version+" window" {
		t.Fatalf("a mix of versions: %q and %q", daemon, window)
	}
	if i.Kind == updates.InstallFolder {
		license, _ := os.ReadFile(filepath.Join(i.Root, "LICENSE.md"))
		notes, _ := os.ReadFile(filepath.Join(i.Root, "notes.txt"))
		if string(license) != version+" license" || string(notes) != "of the user" {
			t.Fatalf("the other files are wrong: %q, %q", license, notes)
		}
	}
	return version
}

func testKinds(t *testing.T, test func(t *testing.T, kind updates.InstallKind)) {
	for _, kind := range []updates.InstallKind{updates.InstallFolder, updates.InstallMacApp} {
		t.Run(string(kind), func(t *testing.T) {
			if kind == updates.InstallMacApp && runtime.GOOS != "darwin" {
				t.Skip("only macOS has apps")
			}
			test(t, kind)
		})
	}
}

func assertNoArea(t *testing.T, area Area) {
	t.Helper()
	if _, err := os.Lstat(area.Dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("leftovers in %s: %v", area.Dir, err)
	}
}

func TestSwapAndUndo(t *testing.T) {
	testKinds(t, func(t *testing.T, kind updates.InstallKind) {
		swapper, locked := stagedUpdate(t, kind)
		i := swapper.Journal.Installation
		if err := swapper.CheckStaged(); err != nil {
			t.Fatal(err)
		}
		if err := swapper.Swap(); err != nil {
			t.Fatal(err)
		}
		if got := installedVersion(t, i); got != "new" {
			t.Fatalf("after the swap: %s", got)
		}
		for range 2 {
			if err := swapper.Undo(); err != nil {
				t.Fatal(err)
			}
			if got := installedVersion(t, i); got != "old" {
				t.Fatalf("after undo: %s", got)
			}
		}
		if err := locked.Discard(); err != nil {
			t.Fatal(err)
		}
		assertNoArea(t, locked.Area)
	})
}

func TestCheckStagedFindsChanges(t *testing.T) {
	testKinds(t, func(t *testing.T, kind updates.InstallKind) {
		swapper, locked := stagedUpdate(t, kind)
		defer locked.Unlock()
		staged := updates.Installation{Kind: kind, Root: swapper.Area.path(swapper.Journal.Staged)}
		if err := os.WriteFile(DaemonProgram(staged), []byte("evil"), 0o755); err != nil {
			t.Fatal(err)
		}
		if swapper.CheckStaged() == nil {
			t.Fatal("a changed program was accepted")
		}
	})
}

// crash runs an action that stops at step number n, as if the computer went off.
func crash(n int, action func(step func(string) error) error) (stoppedAt string) {
	count := 0
	err := action(func(name string) error {
		if count++; count > n {
			stoppedAt = name
			return errCrash
		}
		return nil
	})
	if stoppedAt == "" || !errors.Is(err, errCrash) {
		return ""
	}
	return stoppedAt
}

func TestRecoverAfterACrashAtEachStep(t *testing.T) {
	testKinds(t, func(t *testing.T, kind updates.InstallKind) {
		steps := 0
		for n := 0; ; n++ {
			swapper, locked := stagedUpdate(t, kind)
			i := swapper.Journal.Installation
			step := crash(n, func(stop func(string) error) error {
				swapper.step = stop
				return swapper.Swap()
			})
			if step == "" {
				break
			}
			steps++
			if result, err := Recover(i); err != nil || result.Interrupted {
				t.Fatalf("%s: repaired while the helper works: %+v, %v", step, result, err)
			}
			locked.Unlock()

			// The repair can be interrupted too.
			for m := 0; ; m++ {
				if crash(m, func(stop func(string) error) error {
					_, err := recoverInstallation(i, stop)
					return err
				}) == "" {
					break
				}
			}
			result, err := Recover(i)
			if err != nil {
				t.Fatalf("%s: %v", step, err)
			}
			got := installedVersion(t, i)
			if result.Interrupted && result.Updated != (got == "new") {
				t.Errorf("%s: %s is installed, but the result is %+v", step, got, result)
			}
			assertNoArea(t, locked.Area)
		}
		want := 3 // journal, the app, done
		if kind == updates.InstallFolder {
			want = 6 // also the copies of the old files, and two more files
		}
		if steps != want {
			t.Errorf("tested %d steps, want %d", steps, want)
		}
	})
}

func TestRecoverPutsOldFilesBackWhenNewOnesAreLost(t *testing.T) {
	swapper, locked := stagedUpdate(t, updates.InstallFolder)
	i := swapper.Journal.Installation
	count := 0
	swapper.step = func(name string) error {
		if count++; count > 3 {
			return errCrash
		}
		return nil
	}
	if err := swapper.Swap(); !errors.Is(err, errCrash) {
		t.Fatal(err)
	}
	if err := os.WriteFile(swapper.staged(swapper.Journal.Files[1]), []byte("half"), 0o755); err != nil {
		t.Fatal(err)
	}
	locked.Unlock()
	result, err := Recover(i)
	if err != nil || !result.Interrupted || result.Updated {
		t.Fatalf("%+v, %v", result, err)
	}
	if got := installedVersion(t, i); got != "old" {
		t.Fatalf("installed: %s", got)
	}
	assertNoArea(t, locked.Area)
}

// Windows refuses to replace a program that runs, so it is moved away first. A
// crash right after that leaves no program, and the other one repairs it.
func TestRecoverAfterAProgramWasMovedAway(t *testing.T) {
	swapper, locked := stagedUpdate(t, updates.InstallFolder)
	i := swapper.Journal.Installation
	if err := swapper.keepOld(); err != nil {
		t.Fatal(err)
	}
	swapper.Journal.Swapping = true
	if err := swapper.Area.WriteJournal(swapper.Journal); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(DaemonProgram(i)); err != nil {
		t.Fatal(err)
	}
	locked.Unlock()
	result, err := Recover(i)
	if err != nil || !result.Updated {
		t.Fatalf("%+v, %v", result, err)
	}
	if got := installedVersion(t, i); got != "new" {
		t.Fatalf("installed: %s", got)
	}
}

func TestSwapFailurePutsOldFilesBack(t *testing.T) {
	testKinds(t, func(t *testing.T, kind updates.InstallKind) {
		swapper, locked := stagedUpdate(t, kind)
		defer locked.Unlock()
		last := swapper.Journal.Files[len(swapper.Journal.Files)-1]
		if err := os.RemoveAll(swapper.staged(last)); err != nil {
			t.Fatal(err)
		}
		if err := swapper.Swap(); err == nil || errors.Is(err, ErrNotRestored) {
			t.Fatalf("got %v", err)
		}
		if got := installedVersion(t, swapper.Journal.Installation); got != "old" {
			t.Fatalf("installed: %s", got)
		}
	})
}

func TestAreaIsForOneProcess(t *testing.T) {
	_, locked := stagedUpdate(t, updates.InstallFolder)
	if _, err := locked.Area.Lock(); updates.ProblemOf(err) != updates.ProblemBusy {
		t.Fatalf("got %v", err)
	}
	locked.Unlock()
	again, err := locked.Area.Lock()
	if err != nil {
		t.Fatal(err)
	}
	if err := again.Discard(); err != nil {
		t.Fatal(err)
	}
}

func TestLocateAndWindows(t *testing.T) {
	testKinds(t, func(t *testing.T, kind updates.InstallKind) {
		swapper, locked := stagedUpdate(t, kind)
		defer locked.Unlock()
		i := swapper.Journal.Installation
		root, err := filepath.EvalSymlinks(i.Root)
		if err != nil {
			t.Fatal(err)
		}
		i.Root = root
		link := filepath.Join(t.TempDir(), "conduit")
		if err := os.Symlink(DaemonProgram(i), link); err != nil {
			t.Skip("no links here")
		}
		for _, program := range []string{DaemonProgram(i), WindowProgram(i), link} {
			if got := Locate(program); got != i {
				t.Errorf("Locate(%s) = %+v", program, got)
			}
		}
		if WindowOpen(i) {
			t.Error("a window is open before the start")
		}
		HoldWindow(i)
		if !WindowOpen(i) {
			t.Error("the open window was not noticed")
		}
		_ = heldWindow.Close()
		if WindowOpen(i) {
			t.Error("the window is still open after its end")
		}
		if err := os.Remove(WindowProgram(i)); err != nil {
			t.Fatal(err)
		}
		want := updates.InstallCLI
		if kind == updates.InstallMacApp {
			want = updates.InstallUnknown
		}
		if got := Locate(DaemonProgram(i)); got.Kind != want {
			t.Errorf("without a window program: %+v", got)
		}
	})
}

func TestWritable(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs the rights of Unix")
	}
	testKinds(t, func(t *testing.T, kind updates.InstallKind) {
		swapper, locked := stagedUpdate(t, kind)
		defer locked.Unlock()
		i := swapper.Journal.Installation
		if !Writable(i) {
			t.Fatal("a normal folder is not writable")
		}
		folder := i.Root
		if kind == updates.InstallMacApp {
			folder = filepath.Dir(i.Root)
		}
		if err := os.Chmod(folder, 0o555); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(folder, 0o755)
		if Writable(i) {
			t.Error("a read-only folder is writable")
		}
	})
}

func TestParseSigningTeam(t *testing.T) {
	for details, want := range map[string]string{
		"Identifier=io.conduit.desktop\nTeamIdentifier=not set\n":    "",
		"Identifier=io.conduit.desktop\nTeamIdentifier=ABCDE12345\n": "ABCDE12345",
		"nothing": "",
	} {
		if got, err := parseSigningTeam(details); err != nil || got != want {
			t.Errorf("%q: %q, %v", details, got, err)
		}
	}
	if _, err := parseSigningTeam(`TeamIdentifier=A" or anchor trusted`); err == nil {
		t.Error("a strange team was accepted")
	}
}
