//go:build darwin || linux

package sysinfo

import (
	"bufio"
	"bytes"
	"context"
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

	mem := SystemMemory{TotalBytes: readSystemMemoryTotal(snapCtx)}
	cmd := exec.CommandContext(snapCtx, "ps", "-axo", "pid=,ppid=,pcpu=,rss=,comm=")
	out, err := cmd.Output()
	if err != nil {
		return mem, map[int]ProcessStat{}, err
	}
	return mem, parsePSOutput(string(out)), nil
}

func readSystemMemoryTotal(ctx context.Context) uint64 {
	if runtime.GOOS == "darwin" {
		out, err := exec.CommandContext(ctx, "sysctl", "-n", "hw.memsize").Output()
		if err == nil {
			if v, perr := strconv.ParseUint(strings.TrimSpace(string(out)), 10, 64); perr == nil {
				return v
			}
		}
		return 0
	}
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0
	}
	return parseProcMeminfoTotal(string(data))
}

func parseProcMeminfoTotal(data string) uint64 {
	sc := bufio.NewScanner(strings.NewReader(data))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "MemTotal:") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) >= 2 {
			if kb, err := strconv.ParseUint(fields[1], 10, 64); err == nil {
				return kb * 1024
			}
		}
	}
	return 0
}

func parsePSOutput(raw string) map[int]ProcessStat {
	out := make(map[int]ProcessStat, 128)
	sc := bufio.NewScanner(bytes.NewBufferString(raw))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		// Expect 5 fields: pid ppid pcpu rss comm (comm may contain spaces).
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		pid, err1 := strconv.Atoi(fields[0])
		ppid, err2 := strconv.Atoi(fields[1])
		cpuPct, err3 := strconv.ParseFloat(strings.ReplaceAll(fields[2], ",", "."), 64)
		rssKB, err4 := strconv.ParseUint(fields[3], 10, 64)
		if err1 != nil || err2 != nil || err3 != nil || err4 != nil || pid <= 0 {
			continue
		}
		comm := strings.Join(fields[4:], " ")
		out[pid] = ProcessStat{
			PID:        pid,
			PPID:       ppid,
			CPUPercent: cpuPct,
			RSSBytes:   rssKB * 1024,
			Command:    comm,
		}
	}
	return out
}
