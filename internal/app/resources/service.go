// Package resources implements the on-demand Resource Monitor & Active PTYs
// application service (CON-24). Snapshots are collected strictly on demand
// with no background polling loop.
package resources

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	appbrowser "github.com/MartinAndreev/conduit/internal/app/browser"
	appexec "github.com/MartinAndreev/conduit/internal/app/execution"
	domainplugins "github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/sysinfo"
	domainterminal "github.com/MartinAndreev/conduit/internal/terminal"
)

// ProjectInfo is the minimal project projection needed for tree grouping.
type ProjectInfo struct {
	ID   string
	Name string
	Path string
}

// ThreadInfo is the minimal thread projection needed for tree grouping.
type ThreadInfo struct {
	ID       string
	Title    string
	Archived bool
}

// WorktreeInfo is the minimal worktree projection needed for Cleanup summary.
type WorktreeInfo struct {
	ID        string
	ThreadID  string
	Branch    string
	Path      string
	Role      string
	Missing   bool
	Dirty     bool
	UpdatedAt time.Time
}

// Config injects read-only ports into the resources service.
type Config struct {
	DaemonPID            int
	CollectMetrics       func(ctx context.Context) (sysinfo.SystemMemory, map[int]sysinfo.ProcessStat, error)
	ListProjects         func(ctx context.Context) []ProjectInfo
	ListThreads          func(ctx context.Context, projectID string) []ThreadInfo
	ListWorktrees        func(ctx context.Context, projectID, threadID string) []WorktreeInfo
	InspectWorktreeDirty func(ctx context.Context, projectID, canonicalPath string) bool
	DeleteWorktree       func(ctx context.Context, projectID, worktreeID string, deleteBranch, forceDirty bool) error
	PruneProject         func(ctx context.Context, projectID string)
	ListTerminals        func(ctx context.Context) []domainterminal.Session
	CloseTerminal        func(ctx context.Context, terminalID domainterminal.ID) error
	ListSessions         func() []appexec.PooledSessionInfo
	EvictSession         func(conversationID, botID string) int
	EvictWorkspaceDir    func(dirPath string) int
	ListBrowserInstances func() []appbrowser.InstanceSnapshot
	ListPlugins          func() []domainplugins.RuntimeSnapshot
	PublishLive          func(kind string, payload any)
	Now                  func() time.Time
}

// CategoryBreakdown summarizes CPU/RAM for one top-level resource bucket.
type CategoryBreakdown struct {
	ID           string  `json:"id"`
	Label        string  `json:"label"`
	RSSBytes     uint64  `json:"rss_bytes"`
	CPUPercent   float64 `json:"cpu_percent"`
	ProcessCount int     `json:"process_count"`
}

// ResourceNode is one hierarchical row in the Resources tree.
type ResourceNode struct {
	ID             string         `json:"id"`
	Kind           string         `json:"kind"`
	Label          string         `json:"label"`
	Subtitle       string         `json:"subtitle,omitempty"`
	Status         string         `json:"status,omitempty"`
	PID            int            `json:"pid,omitempty"`
	CPUPercent     float64        `json:"cpu_percent"`
	RSSBytes       uint64         `json:"rss_bytes"`
	ProcessCount   int            `json:"process_count,omitempty"`
	ProjectID      string         `json:"project_id,omitempty"`
	ThreadID       string         `json:"thread_id,omitempty"`
	WorktreeID     string         `json:"worktree_id,omitempty"`
	BotID          string         `json:"bot_id,omitempty"`
	ConversationID string         `json:"conversation_id,omitempty"`
	TerminalID     string         `json:"terminal_id,omitempty"`
	CanStop        bool           `json:"can_stop,omitempty"`
	Children       []ResourceNode `json:"children,omitempty"`
}

// PTYResourceDTO describes one active or recently exited PTY terminal session.
type PTYResourceDTO struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	ProjectID      string    `json:"project_id"`
	ProjectName    string    `json:"project_name,omitempty"`
	ThreadID       string    `json:"thread_id,omitempty"`
	ThreadTitle    string    `json:"thread_title,omitempty"`
	WorktreeID     string    `json:"worktree_id,omitempty"`
	Shell          string    `json:"shell"`
	Cwd            string    `json:"cwd"`
	Status         string    `json:"status"`
	OwnerActor     string    `json:"owner_actor"`
	LastBotID      string    `json:"last_bot_id,omitempty"`
	SharedWithBots bool      `json:"shared_with_bots"`
	PID            int       `json:"pid"`
	CPUPercent     float64   `json:"cpu_percent"`
	RSSBytes       uint64    `json:"rss_bytes"`
	ProcessCount   int       `json:"process_count"`
	CreatedAt      time.Time `json:"created_at"`
}

// ProjectCleanupSummaryDTO summarizes worktree counts per project for the Cleanup tab.
type ProjectCleanupSummaryDTO struct {
	ProjectID       string `json:"project_id"`
	ProjectName     string `json:"project_name"`
	TotalWorktrees  int    `json:"total_worktrees"`
	StaleWorktrees  int    `json:"stale_worktrees"`
	ArchivedThreads int    `json:"archived_threads"`
}

// CleanupSummaryDTO aggregates worktree cleanup stats across projects.
type CleanupSummaryDTO struct {
	TotalWorktrees  int                        `json:"total_worktrees"`
	StaleWorktrees  int                        `json:"stale_worktrees"`
	ArchivedThreads int                        `json:"archived_threads"`
	Projects        []ProjectCleanupSummaryDTO `json:"projects"`
}

// ResourceSnapshot is returned by GET /api/v1/system/resources.
type ResourceSnapshot struct {
	CollectedAt      time.Time           `json:"collected_at"`
	SystemTotalBytes uint64              `json:"system_total_bytes"`
	TotalRSSBytes    uint64              `json:"total_rss_bytes"`
	TotalCPUPercent  float64             `json:"total_cpu_percent"`
	ActivePTYCount   int                 `json:"active_pty_count"`
	Categories       []CategoryBreakdown `json:"categories"`
	Tree             []ResourceNode      `json:"tree"`
	PTYs             []PTYResourceDTO    `json:"ptys"`
	Cleanup          CleanupSummaryDTO   `json:"cleanup"`
}

// Service collects on-demand resource snapshots across Conduit subsystems
// and runs background bulk worktree cleanup jobs (CON-24 / CON-25).
type Service struct {
	cfg Config

	cleanupMu   sync.Mutex
	cleanupJobs map[string]*CleanupJobDTO
	jobOrder    []string
}

// NewService constructs a Resource Monitor application service.
func NewService(cfg Config) *Service {
	if cfg.DaemonPID <= 0 {
		cfg.DaemonPID = os.Getpid()
	}
	if cfg.CollectMetrics == nil {
		cfg.CollectMetrics = sysinfo.Snapshot
	}
	if cfg.Now == nil {
		cfg.Now = func() time.Time { return time.Now().UTC() }
	}
	return &Service{
		cfg:         cfg,
		cleanupJobs: make(map[string]*CleanupJobDTO),
	}
}

// EvictSession stops and evicts any pooled agent session matching conversationID/botID.
func (s *Service) EvictSession(conversationID, botID string) int {
	if s == nil || s.cfg.EvictSession == nil {
		return 0
	}
	return s.cfg.EvictSession(conversationID, botID)
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}

// Snapshot gathers a bounded, point-in-time snapshot of CPU, RAM, active PTYs,
// warm/active bot sessions, browser instances, plugins, and worktree cleanup stats.
func (s *Service) Snapshot(ctx context.Context) (ResourceSnapshot, error) {
	now := s.cfg.Now()
	sysMem, procStats, _ := s.cfg.CollectMetrics(ctx)

	claimed := make(map[int]struct{}, 64)
	claimSubtree := func(pid int) sysinfo.SubtreeAggregate {
		if pid <= 0 {
			return sysinfo.SubtreeAggregate{}
		}
		agg := sysinfo.SubtreeStats(pid, procStats)
		for _, p := range agg.PIDs {
			claimed[p] = struct{}{}
		}
		return agg
	}

	// Build project & thread lookup maps + cleanup summary.
	var projects []ProjectInfo
	if s.cfg.ListProjects != nil {
		projects = s.cfg.ListProjects(ctx)
	}
	projNameByID := make(map[string]string, len(projects))
	threadTitleByKey := make(map[string]string, 32)
	cleanup := CleanupSummaryDTO{
		Projects: make([]ProjectCleanupSummaryDTO, 0, len(projects)),
	}

	for _, p := range projects {
		projNameByID[p.ID] = p.Name
		var threads []ThreadInfo
		if s.cfg.ListThreads != nil {
			threads = s.cfg.ListThreads(ctx, p.ID)
		}
		projCleanup := ProjectCleanupSummaryDTO{
			ProjectID:   p.ID,
			ProjectName: p.Name,
		}
		seenWT := make(map[string]struct{})
		for _, th := range threads {
			threadTitleByKey[p.ID+"/"+th.ID] = th.Title
			if th.Archived {
				projCleanup.ArchivedThreads++
			}
			if s.cfg.ListWorktrees != nil {
				for _, wt := range s.cfg.ListWorktrees(ctx, p.ID, th.ID) {
					if _, dup := seenWT[wt.ID]; dup {
						continue
					}
					seenWT[wt.ID] = struct{}{}
					projCleanup.TotalWorktrees++
					if wt.Missing || th.Archived {
						projCleanup.StaleWorktrees++
					}
				}
			}
		}
		cleanup.TotalWorktrees += projCleanup.TotalWorktrees
		cleanup.StaleWorktrees += projCleanup.StaleWorktrees
		cleanup.ArchivedThreads += projCleanup.ArchivedThreads
		cleanup.Projects = append(cleanup.Projects, projCleanup)
	}

	// 1) Terminals (PTYs)
	catTerminals := CategoryBreakdown{ID: "terminals", Label: "Terminals"}
	var termSessions []domainterminal.Session
	if s.cfg.ListTerminals != nil {
		termSessions = s.cfg.ListTerminals(ctx)
	}
	ptyDTOs := make([]PTYResourceDTO, 0, len(termSessions))
	termNodesByProject := make(map[string][]ResourceNode)
	activePTYCount := 0

	for _, ts := range termSessions {
		if ts.Status == domainterminal.StatusClosed {
			continue
		}
		var agg sysinfo.SubtreeAggregate
		if ts.Status == domainterminal.StatusRunning && ts.PID > 0 {
			activePTYCount++
			agg = claimSubtree(ts.PID)
			catTerminals.RSSBytes += agg.RSSBytes
			catTerminals.CPUPercent += agg.CPUPercent
			catTerminals.ProcessCount += agg.ProcessCount
		}
		dto := PTYResourceDTO{
			ID:             string(ts.ID),
			Name:           ts.Name,
			ProjectID:      ts.ProjectID,
			ProjectName:    projNameByID[ts.ProjectID],
			ThreadID:       ts.ThreadID,
			ThreadTitle:    threadTitleByKey[ts.ProjectID+"/"+ts.ThreadID],
			WorktreeID:     ts.WorktreeID,
			Shell:          filepath.Base(ts.Shell),
			Cwd:            ts.Cwd,
			Status:         string(ts.Status),
			OwnerActor:     string(ts.OwnerActor),
			LastBotID:      ts.LastBotID,
			SharedWithBots: ts.SharedWithBots,
			PID:            ts.PID,
			CPUPercent:     round1(agg.CPUPercent),
			RSSBytes:       agg.RSSBytes,
			ProcessCount:   agg.ProcessCount,
			CreatedAt:      ts.CreatedAt,
		}
		ptyDTOs = append(ptyDTOs, dto)

		subtitle := dto.Shell
		if dto.ThreadTitle != "" {
			subtitle = dto.ThreadTitle + " · " + dto.Shell
		}
		termNodesByProject[ts.ProjectID] = append(termNodesByProject[ts.ProjectID], ResourceNode{
			ID:           "pty:" + dto.ID,
			Kind:         "terminal",
			Label:        dto.Name,
			Subtitle:     subtitle,
			Status:       dto.Status,
			PID:          dto.PID,
			CPUPercent:   dto.CPUPercent,
			RSSBytes:     dto.RSSBytes,
			ProcessCount: dto.ProcessCount,
			ProjectID:    ts.ProjectID,
			ThreadID:     ts.ThreadID,
			WorktreeID:   ts.WorktreeID,
			TerminalID:   dto.ID,
			CanStop:      ts.Status == domainterminal.StatusRunning,
		})
	}

	// 2) Embedded CDP Browser instances
	catBrowser := CategoryBreakdown{ID: "browser", Label: "Browser"}
	browserNodesByProject := make(map[string][]ResourceNode)
	if s.cfg.ListBrowserInstances != nil {
		for _, inst := range s.cfg.ListBrowserInstances() {
			agg := claimSubtree(inst.PID)
			catBrowser.RSSBytes += agg.RSSBytes
			catBrowser.CPUPercent += agg.CPUPercent
			catBrowser.ProcessCount += agg.ProcessCount

			projID := ""
			if len(inst.Tabs) > 0 {
				projID = inst.Tabs[0].ProjectID
			}
			label := "Chromium (" + inst.ProfileKey + ")"
			subtitle := ""
			if len(inst.Tabs) == 1 {
				subtitle = "1 tab · " + inst.Tabs[0].URL
			} else if len(inst.Tabs) > 1 {
				subtitle = strings.TrimSpace(inst.Tabs[0].Title)
				if subtitle == "" {
					subtitle = inst.Tabs[0].URL
				}
			}
			browserNodesByProject[projID] = append(browserNodesByProject[projID], ResourceNode{
				ID:           "browser:" + inst.ProfileKey,
				Kind:         "browser",
				Label:        label,
				Subtitle:     subtitle,
				Status:       "running",
				PID:          inst.PID,
				CPUPercent:   round1(agg.CPUPercent),
				RSSBytes:     agg.RSSBytes,
				ProcessCount: agg.ProcessCount,
				ProjectID:    projID,
			})
		}
	}

	// 3) Plugin host processes
	catPlugins := CategoryBreakdown{ID: "plugins", Label: "Plugins"}
	var pluginNodes []ResourceNode
	if s.cfg.ListPlugins != nil {
		for _, pl := range s.cfg.ListPlugins() {
			if pl.PID <= 0 {
				continue
			}
			agg := claimSubtree(pl.PID)
			catPlugins.RSSBytes += agg.RSSBytes
			catPlugins.CPUPercent += agg.CPUPercent
			catPlugins.ProcessCount += agg.ProcessCount
			pluginNodes = append(pluginNodes, ResourceNode{
				ID:           "plugin:" + pl.ID,
				Kind:         "plugin",
				Label:        pl.Name,
				Subtitle:     pl.ID,
				Status:       string(pl.State),
				PID:          pl.PID,
				CPUPercent:   round1(agg.CPUPercent),
				RSSBytes:     agg.RSSBytes,
				ProcessCount: agg.ProcessCount,
			})
		}
	}

	// 4) Conduit Daemon + GUI process
	catConduit := CategoryBreakdown{ID: "conduit", Label: "Conduit"}
	conduitChildren := make([]ResourceNode, 0, 2+len(pluginNodes))
	if st, ok := procStats[s.cfg.DaemonPID]; ok {
		claimed[s.cfg.DaemonPID] = struct{}{}
		catConduit.RSSBytes += st.RSSBytes
		catConduit.CPUPercent += st.CPUPercent
		catConduit.ProcessCount++
		conduitChildren = append(conduitChildren, ResourceNode{
			ID:           "conduit:daemon",
			Kind:         "daemon",
			Label:        "Conduit Daemon",
			Subtitle:     filepath.Base(st.Command),
			Status:       "running",
			PID:          st.PID,
			CPUPercent:   round1(st.CPUPercent),
			RSSBytes:     st.RSSBytes,
			ProcessCount: 1,
		})
	}
	// Detect running Conduit desktop GUI process (Conduit.app, Conduit Dev.app or conduit-gui).
	guiPIDs := make([]int, 0, 2)
	for pid, st := range procStats {
		if _, seen := claimed[pid]; seen {
			continue
		}
		base := strings.ToLower(filepath.Base(st.Command))
		if base == "conduit-gui" || (base == "conduit" && strings.Contains(st.Command, ".app/Contents/MacOS/")) {
			guiPIDs = append(guiPIDs, pid)
		}
	}
	sort.Ints(guiPIDs)
	for _, gpid := range guiPIDs {
		if _, seen := claimed[gpid]; seen {
			continue
		}
		st := procStats[gpid]
		claimed[gpid] = struct{}{}
		catConduit.RSSBytes += st.RSSBytes
		catConduit.CPUPercent += st.CPUPercent
		catConduit.ProcessCount++
		conduitChildren = append(conduitChildren, ResourceNode{
			ID:           "conduit:gui",
			Kind:         "gui",
			Label:        "Conduit Desktop GUI",
			Subtitle:     filepath.Base(st.Command),
			Status:       "running",
			PID:          st.PID,
			CPUPercent:   round1(st.CPUPercent),
			RSSBytes:     st.RSSBytes,
			ProcessCount: 1,
		})
	}
	conduitChildren = append(conduitChildren, pluginNodes...)

	// 5) Bots / Agents: unclaimed daemon child subtrees (harness CLIs & LSPs) + pooled sessions.
	catAgents := CategoryBreakdown{ID: "agents", Label: "Bots & Agents"}
	var extraAgentProcs []ResourceNode
	childPIDs := make([]int, 0, 8)
	for pid, st := range procStats {
		if st.PPID == s.cfg.DaemonPID {
			if _, seen := claimed[pid]; !seen {
				childPIDs = append(childPIDs, pid)
			}
		}
	}
	sort.Ints(childPIDs)
	for _, cpid := range childPIDs {
		if _, seen := claimed[cpid]; seen {
			continue
		}
		agg := claimSubtree(cpid)
		catAgents.RSSBytes += agg.RSSBytes
		catAgents.CPUPercent += agg.CPUPercent
		catAgents.ProcessCount += agg.ProcessCount
		st := procStats[cpid]
		extraAgentProcs = append(extraAgentProcs, ResourceNode{
			ID:           "proc:" + filepath.Base(st.Command) + ":" + itoa(cpid),
			Kind:         "agent",
			Label:        filepath.Base(st.Command),
			Subtitle:     "Worker / harness process",
			Status:       "running",
			PID:          cpid,
			CPUPercent:   round1(agg.CPUPercent),
			RSSBytes:     agg.RSSBytes,
			ProcessCount: agg.ProcessCount,
		})
	}

	var pooled []appexec.PooledSessionInfo
	if s.cfg.ListSessions != nil {
		pooled = s.cfg.ListSessions()
	}
	agentNodesByProject := make(map[string][]ResourceNode)
	var globalAgentNodes []ResourceNode
	for _, ps := range pooled {
		status := "idle"
		if ps.Busy {
			status = "running"
		}
		label := "@" + ps.Key.BotID
		if ps.Key.BotID == "" {
			label = ps.Key.HarnessID
		}
		sub := strings.TrimSpace(ps.Key.HarnessID)
		if ps.Key.ModelID != "" {
			sub += " · " + ps.Key.ModelID
		}
		node := ResourceNode{
			ID:             "session:" + string(ps.SessionID),
			Kind:           "agent",
			Label:          label,
			Subtitle:       sub,
			Status:         status,
			ProjectID:      ps.Key.ProjectID,
			ThreadID:       ps.Key.ThreadID,
			BotID:          ps.Key.BotID,
			ConversationID: ps.Key.ConversationID,
			CanStop:        true,
		}
		if ps.Key.ProjectID != "" && projNameByID[ps.Key.ProjectID] != "" {
			agentNodesByProject[ps.Key.ProjectID] = append(agentNodesByProject[ps.Key.ProjectID], node)
		} else {
			globalAgentNodes = append(globalAgentNodes, node)
		}
	}
	globalAgentNodes = append(globalAgentNodes, extraAgentProcs...)

	// Assemble hierarchical tree: Conduit -> Projects -> Bots / Global.
	tree := make([]ResourceNode, 0, 2+len(projects))

	conduitNode := ResourceNode{
		ID:           "group:conduit",
		Kind:         "group",
		Label:        "Conduit Core",
		Subtitle:     "Daemon, GUI & Plugins",
		CPUPercent:   round1(catConduit.CPUPercent + catPlugins.CPUPercent),
		RSSBytes:     catConduit.RSSBytes + catPlugins.RSSBytes,
		ProcessCount: catConduit.ProcessCount + catPlugins.ProcessCount,
		Children:     conduitChildren,
	}
	tree = append(tree, conduitNode)

	for _, p := range projects {
		var children []ResourceNode
		children = append(children, agentNodesByProject[p.ID]...)
		children = append(children, termNodesByProject[p.ID]...)
		children = append(children, browserNodesByProject[p.ID]...)
		if len(children) == 0 {
			continue
		}
		var sumCPU float64
		var sumRSS uint64
		var sumProcs int
		for _, ch := range children {
			sumCPU += ch.CPUPercent
			sumRSS += ch.RSSBytes
			sumProcs += ch.ProcessCount
		}
		tree = append(tree, ResourceNode{
			ID:           "project:" + p.ID,
			Kind:         "project",
			Label:        p.Name,
			Subtitle:     p.Path,
			ProjectID:    p.ID,
			CPUPercent:   round1(sumCPU),
			RSSBytes:     sumRSS,
			ProcessCount: sumProcs,
			Children:     children,
		})
	}

	// Unscoped / Global bots & browsers.
	var globalChildren []ResourceNode
	globalChildren = append(globalChildren, globalAgentNodes...)
	globalChildren = append(globalChildren, browserNodesByProject[""]...)
	if len(globalChildren) > 0 {
		var sumCPU float64
		var sumRSS uint64
		var sumProcs int
		for _, ch := range globalChildren {
			sumCPU += ch.CPUPercent
			sumRSS += ch.RSSBytes
			sumProcs += ch.ProcessCount
		}
		tree = append(tree, ResourceNode{
			ID:           "group:bots",
			Kind:         "group",
			Label:        "Bots & Background Workers",
			CPUPercent:   round1(sumCPU),
			RSSBytes:     sumRSS,
			ProcessCount: sumProcs,
			Children:     globalChildren,
		})
	}

	categories := []CategoryBreakdown{
		{ID: catConduit.ID, Label: catConduit.Label, RSSBytes: catConduit.RSSBytes, CPUPercent: round1(catConduit.CPUPercent), ProcessCount: catConduit.ProcessCount},
		{ID: catAgents.ID, Label: catAgents.Label, RSSBytes: catAgents.RSSBytes, CPUPercent: round1(catAgents.CPUPercent), ProcessCount: catAgents.ProcessCount},
		{ID: catTerminals.ID, Label: catTerminals.Label, RSSBytes: catTerminals.RSSBytes, CPUPercent: round1(catTerminals.CPUPercent), ProcessCount: catTerminals.ProcessCount},
		{ID: catBrowser.ID, Label: catBrowser.Label, RSSBytes: catBrowser.RSSBytes, CPUPercent: round1(catBrowser.CPUPercent), ProcessCount: catBrowser.ProcessCount},
		{ID: catPlugins.ID, Label: catPlugins.Label, RSSBytes: catPlugins.RSSBytes, CPUPercent: round1(catPlugins.CPUPercent), ProcessCount: catPlugins.ProcessCount},
	}

	var totalRSS uint64
	var totalCPU float64
	for _, c := range categories {
		totalRSS += c.RSSBytes
		totalCPU += c.CPUPercent
	}

	return ResourceSnapshot{
		CollectedAt:      now,
		SystemTotalBytes: sysMem.TotalBytes,
		TotalRSSBytes:    totalRSS,
		TotalCPUPercent:  round1(totalCPU),
		ActivePTYCount:   activePTYCount,
		Categories:       categories,
		Tree:             tree,
		PTYs:             ptyDTOs,
		Cleanup:          cleanup,
	}, nil
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
