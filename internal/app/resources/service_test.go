package resources

import (
	"context"
	"testing"
	"time"

	appbrowser "github.com/MartinAndreev/conduit/internal/app/browser"
	appexec "github.com/MartinAndreev/conduit/internal/app/execution"
	domainbrowser "github.com/MartinAndreev/conduit/internal/browser"
	domainplugins "github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/sessions"
	"github.com/MartinAndreev/conduit/internal/sysinfo"
	domainterminal "github.com/MartinAndreev/conduit/internal/terminal"
)

func TestResourceSnapshotFindsTheWindowOfADevelopmentBuild(t *testing.T) {
	svc := NewService(Config{
		DaemonPID: 1000,
		CollectMetrics: func(context.Context) (sysinfo.SystemMemory, map[int]sysinfo.ProcessStat, error) {
			return sysinfo.SystemMemory{}, map[int]sysinfo.ProcessStat{
				1000: {PID: 1000, PPID: 1, RSSBytes: 40, Command: "/bin/conduit"},
				1001: {PID: 1001, PPID: 1, RSSBytes: 120, Command: "/repo/bin/Conduit Dev.app/Contents/MacOS/Conduit"},
			}, nil
		},
	})
	snapshot, err := svc.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.TotalRSSBytes != 160 {
		t.Fatalf("the window is not counted: %+v", snapshot)
	}
}

func TestResourceSnapshotAggregatesCategoriesTreePTYsAndCleanup(t *testing.T) {
	evicted := 0
	svc := NewService(Config{
		DaemonPID: 1000,
		Now:       func() time.Time { return time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC) },
		CollectMetrics: func(_ context.Context) (sysinfo.SystemMemory, map[int]sysinfo.ProcessStat, error) {
			return sysinfo.SystemMemory{TotalBytes: 16 * 1024 * 1024 * 1024}, map[int]sysinfo.ProcessStat{
				1000: {PID: 1000, PPID: 1, CPUPercent: 1.5, RSSBytes: 40_000_000, Command: "/bin/conduit"},
				1001: {PID: 1001, PPID: 1, CPUPercent: 3.0, RSSBytes: 120_000_000, Command: "/Applications/Conduit.app/Contents/MacOS/Conduit"},
				// PTY shell + child process
				2000: {PID: 2000, PPID: 1000, CPUPercent: 0.5, RSSBytes: 10_000_000, Command: "/bin/zsh"},
				2001: {PID: 2001, PPID: 2000, CPUPercent: 14.5, RSSBytes: 90_000_000, Command: "vitest"},
				// Browser instance + renderer
				3000: {PID: 3000, PPID: 1000, CPUPercent: 4.0, RSSBytes: 150_000_000, Command: "chromium"},
				3001: {PID: 3001, PPID: 3000, CPUPercent: 2.0, RSSBytes: 50_000_000, Command: "chromium-renderer"},
				// Plugin host
				4000: {PID: 4000, PPID: 1000, CPUPercent: 0.2, RSSBytes: 20_000_000, Command: "plugin-jira"},
				// Unclaimed daemon child (harness CLI)
				5000: {PID: 5000, PPID: 1000, CPUPercent: 8.0, RSSBytes: 80_000_000, Command: "claude"},
			}, nil
		},
		ListProjects: func(_ context.Context) []ProjectInfo {
			return []ProjectInfo{{ID: "proj_1", Name: "Conduit", Path: "/repo/conduit"}}
		},
		ListThreads: func(_ context.Context, _ string) []ThreadInfo {
			return []ThreadInfo{
				{ID: "thr_1", Title: "Main thread", Archived: false},
				{ID: "thr_old", Title: "Old branch", Archived: true},
			}
		},
		ListWorktrees: func(_ context.Context, _, threadID string) []WorktreeInfo {
			if threadID == "thr_1" {
				return []WorktreeInfo{{ID: "wt_1", Branch: "main", Role: "integration"}}
			}
			return []WorktreeInfo{{ID: "wt_old", Branch: "feat/old", Role: "child", Missing: true}}
		},
		ListTerminals: func(_ context.Context) []domainterminal.Session {
			return []domainterminal.Session{
				{
					ID:         "term_1",
					ProjectID:  "proj_1",
					ThreadID:   "thr_1",
					Name:       "Terminal 1",
					Shell:      "/bin/zsh",
					Cwd:        "/repo/conduit",
					Status:     domainterminal.StatusRunning,
					OwnerActor: domainterminal.ActorHuman,
					PID:        2000,
				},
			}
		},
		ListSessions: func() []appexec.PooledSessionInfo {
			return []appexec.PooledSessionInfo{
				{
					Key: appexec.SessionPoolKey{
						ConversationID: "conv_1",
						ProjectID:      "proj_1",
						ThreadID:       "thr_1",
						BotID:          "coder",
						HarnessID:      "claude",
						ModelID:        "claude-sonnet-4-6",
					},
					SessionID: sessions.ID("sess_1"),
					Busy:      true,
				},
			}
		},
		EvictSession: func(cid, bid string) int {
			if cid == "conv_1" && bid == "coder" {
				evicted++
				return 1
			}
			return 0
		},
		ListBrowserInstances: func() []appbrowser.InstanceSnapshot {
			return []appbrowser.InstanceSnapshot{
				{
					ProfileKey: "proj_1",
					PID:        3000,
					Tabs:       []domainbrowser.Tab{{ID: "tab_1", ProjectID: "proj_1", URL: "http://localhost:5173"}},
				},
			}
		},
		ListPlugins: func() []domainplugins.RuntimeSnapshot {
			return []domainplugins.RuntimeSnapshot{
				{ID: "jira", Name: "Jira", State: domainplugins.StateReady, PID: 4000},
			}
		},
	})

	snap, err := svc.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if snap.ActivePTYCount != 1 {
		t.Fatalf("expected 1 active PTY, got %d", snap.ActivePTYCount)
	}
	if len(snap.PTYs) != 1 || snap.PTYs[0].RSSBytes != 100_000_000 || snap.PTYs[0].ProcessCount != 2 {
		t.Fatalf("unexpected PTY resource metrics: %+v", snap.PTYs)
	}
	// Total RSS must equal exact sum without double counting:
	// 40M (daemon) + 120M (gui) + 100M (pty) + 200M (browser) + 20M (plugin) + 80M (claude) = 560M.
	if snap.TotalRSSBytes != 560_000_000 {
		t.Fatalf("expected 560MB total RSS without double counting, got %d", snap.TotalRSSBytes)
	}
	if snap.Cleanup.TotalWorktrees != 2 || snap.Cleanup.StaleWorktrees != 1 || snap.Cleanup.ArchivedThreads != 1 {
		t.Fatalf("unexpected cleanup summary: %+v", snap.Cleanup)
	}
	if n := svc.EvictSession("conv_1", "coder"); n != 1 || evicted != 1 {
		t.Fatalf("expected EvictSession to evict 1 session, got %d", n)
	}
}
