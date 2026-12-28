package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/updates"
	"github.com/MartinAndreev/conduit/internal/updatesinfra"
)

func TestCloseForUpdateKeepsUnsavedFiles(t *testing.T) {
	installation := updates.Installation{Kind: updates.InstallFolder, Root: t.TempDir()}
	area := updatesinfra.AreaOf(installation)
	if err := os.MkdirAll(filepath.Clean(area.Dir), 0o700); err != nil {
		t.Fatal(err)
	}
	unsaved := make(chan bool, 1)
	quit := make(chan struct{})
	go closeForUpdate(t.Context(), installation, func() bool { return <-unsaved }, func() { close(quit) })
	time.Sleep(updateCheckEvery / 2)

	unsaved <- true
	if err := area.AskWindowsToClose(); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); !area.WindowStays(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the update does not know that the window stays")
		}
	}
	select {
	case <-quit:
		t.Fatal("a window with unsaved files closed")
	default:
	}

	// The next update is another question.
	if err := area.LetWindowsStay(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * updateCheckEvery)
	unsaved <- false
	if err := area.AskWindowsToClose(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-quit:
	case <-time.After(10 * time.Second):
		t.Fatal("the window did not close")
	}
	if area.WindowStays() {
		t.Error("the old answer is still there")
	}
}
