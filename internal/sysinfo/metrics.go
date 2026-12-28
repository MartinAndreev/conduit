// Package sysinfo provides bounded, cross-platform process and system memory
// snapshots for Conduit's on-demand Resource Monitor without any background
// polling or cgo dependencies.
package sysinfo

import "context"

// SystemMemory describes host physical memory totals.
type SystemMemory struct {
	TotalBytes uint64 `json:"total_bytes"`
}

// ProcessStat captures one OS process entry at snapshot time.
type ProcessStat struct {
	PID        int     `json:"pid"`
	PPID       int     `json:"ppid"`
	CPUPercent float64 `json:"cpu_percent"`
	RSSBytes   uint64  `json:"rss_bytes"`
	Command    string  `json:"command"`
}

// SubtreeAggregate is the summed resource footprint of a process and all its
// descendants in the process table.
type SubtreeAggregate struct {
	CPUPercent   float64
	RSSBytes     uint64
	ProcessCount int
	PIDs         []int
}

// Snapshot collects host memory and the current OS process table within ctx.
func Snapshot(ctx context.Context) (SystemMemory, map[int]ProcessStat, error) {
	return collectSnapshot(ctx)
}

// SubtreeStats sums CPU % and RSS bytes for rootPID plus every descendant PID
// present in stats, guarding against cyclic or missing parent pointers.
func SubtreeStats(rootPID int, stats map[int]ProcessStat) SubtreeAggregate {
	if rootPID <= 0 || len(stats) == 0 {
		return SubtreeAggregate{}
	}
	root, ok := stats[rootPID]
	if !ok {
		return SubtreeAggregate{}
	}

	children := make(map[int][]int, 16)
	for pid, st := range stats {
		if st.PPID > 0 && st.PPID != pid {
			children[st.PPID] = append(children[st.PPID], pid)
		}
	}

	visited := make(map[int]struct{}, 16)
	queue := []int{rootPID}
	visited[rootPID] = struct{}{}

	var agg SubtreeAggregate
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		st, exists := stats[cur]
		if !exists {
			continue
		}
		agg.CPUPercent += st.CPUPercent
		agg.RSSBytes += st.RSSBytes
		agg.ProcessCount++
		agg.PIDs = append(agg.PIDs, cur)

		for _, child := range children[cur] {
			if _, seen := visited[child]; seen {
				continue
			}
			visited[child] = struct{}{}
			queue = append(queue, child)
		}
	}
	_ = root
	return agg
}
