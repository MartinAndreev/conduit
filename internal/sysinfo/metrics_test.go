package sysinfo

import (
	"context"
	"os"
	"runtime"
	"testing"
)

func TestSubtreeStatsSumsDescendantsAndHandlesCycles(t *testing.T) {
	stats := map[int]ProcessStat{
		100: {PID: 100, PPID: 1, CPUPercent: 2.5, RSSBytes: 10_000, Command: "zsh"},
		101: {PID: 101, PPID: 100, CPUPercent: 12.0, RSSBytes: 50_000, Command: "go"},
		102: {PID: 102, PPID: 101, CPUPercent: 3.5, RSSBytes: 25_000, Command: "compile"},
		// Unrelated process.
		200: {PID: 200, PPID: 1, CPUPercent: 99.0, RSSBytes: 999_000, Command: "other"},
		// Pathological self-parented child.
		103: {PID: 103, PPID: 103, CPUPercent: 1.0, RSSBytes: 1_000, Command: "loop"},
	}

	agg := SubtreeStats(100, stats)
	if agg.ProcessCount != 3 {
		t.Fatalf("expected 3 processes in subtree, got %d", agg.ProcessCount)
	}
	if agg.RSSBytes != 85_000 {
		t.Fatalf("expected 85000 RSS bytes, got %d", agg.RSSBytes)
	}
	if agg.CPUPercent < 17.9 || agg.CPUPercent > 18.1 {
		t.Fatalf("expected ~18.0%% CPU, got %.2f", agg.CPUPercent)
	}
}

func TestSnapshotIncludesCurrentProcess(t *testing.T) {
	mem, stats, err := Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	self, ok := stats[os.Getpid()]
	if !ok {
		t.Fatalf("expected current PID %d in process snapshot", os.Getpid())
	}
	if self.RSSBytes == 0 {
		t.Fatalf("expected non-zero RSS for current process")
	}
	if (runtime.GOOS == "darwin" || runtime.GOOS == "linux") && mem.TotalBytes == 0 {
		t.Fatalf("expected non-zero system total memory on %s", runtime.GOOS)
	}
}
