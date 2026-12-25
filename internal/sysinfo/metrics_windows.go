//go:build windows

package sysinfo

import (
	"context"
	"encoding/csv"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

func collectSnapshot(ctx context.Context) (SystemMemory, map[int]ProcessStat, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	snapCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	stats := make(map[int]ProcessStat, 64)
	cmd := exec.CommandContext(snapCtx, "tasklist", "/FO", "CSV", "/NH")
	if out, err := cmd.Output(); err == nil {
		r := csv.NewReader(strings.NewReader(string(out)))
		if rows, rerr := r.ReadAll(); rerr == nil {
			for _, row := range rows {
				if len(row) < 5 {
					continue
				}
				pid, perr := strconv.Atoi(strings.TrimSpace(row[1]))
				if perr != nil || pid <= 0 {
					continue
				}
				memStr := strings.NewReplacer(",", "", ".", "", "K", "", "k", "", " ", "", "\u00a0", "").Replace(row[4])
				kb, _ := strconv.ParseUint(memStr, 10, 64)
				stats[pid] = ProcessStat{
					PID:      pid,
					RSSBytes: kb * 1024,
					Command:  strings.TrimSpace(row[0]),
				}
			}
		}
	}

	// Ensure self process always has at least runtime Go heap metrics.
	selfPID := os.Getpid()
	if _, ok := stats[selfPID]; !ok {
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		stats[selfPID] = ProcessStat{
			PID:      selfPID,
			RSSBytes: ms.Sys,
			Command:  "conduit.exe",
		}
	}
	return SystemMemory{}, stats, nil
}
