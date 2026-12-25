// Package terminal implements the CQRS application service owning live
// per-worktree PTY terminal tabs, live streaming fanout, bot capability/scope
// enforcement, and bounded shutdown cleanup.
package terminal

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/MartinAndreev/conduit/internal/id"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/projectstate"
	domain "github.com/MartinAndreev/conduit/internal/terminal"
	"github.com/MartinAndreev/conduit/internal/terminal/rules"
	"github.com/MartinAndreev/conduit/internal/terminalinfra"
)

// ProjectRootResolver resolves a project's canonical root directory.
type ProjectRootResolver interface {
	ResolveProjectPath(ctx context.Context, projectID string) (string, error)
}

// Config injects ports and hooks for the terminal application service.
type Config struct {
	Projects      ProjectRootResolver
	WorktreeCache projectstate.WorktreeCacheStore
	PublishLive   func(kind string, payload any)
	Now           func() time.Time
}

// CreateRequest creates a new PTY terminal tab inside a project or worktree.
type CreateRequest struct {
	ProjectID      string
	ThreadID       string
	WorktreeID     string
	Name           string
	Cwd            string
	Shell          string
	Cols           int
	Rows           int
	OwnerActor     domain.ActorKind
	SharedWithBots *bool
}

// WriteInputRequest writes raw input bytes (human) or a command (bot).
type WriteInputRequest struct {
	TerminalID domain.ID
	Data       string
	Actor      domain.ActorKind
	BotID      string
	ProjectID  string
	WorktreeID string
}

// ResizeRequest updates PTY grid dimensions.
type ResizeRequest struct {
	TerminalID domain.ID
	Cols       int
	Rows       int
}

// UpdateRequest mutates tab metadata (name or shared_with_bots toggle).
type UpdateRequest struct {
	TerminalID     domain.ID
	Name           *string
	SharedWithBots *bool
}

// ListFilter narrows listed terminal tabs.
type ListFilter struct {
	ProjectID  string
	ThreadID   string
	WorktreeID string
}

// ReadOutputRequest reads a bounded snapshot from a terminal tab.
type ReadOutputRequest struct {
	TerminalID domain.ID
	TailLines  int
	MaxBytes   int
	Raw        bool
	Actor      domain.ActorKind
	ProjectID  string
	WorktreeID string
}

// Subscription delivers initial raw scrollback plus live PTY chunks.
type Subscription struct {
	Session     domain.Session
	Snapshot    []byte
	LastSeq     uint64
	Chunks      <-chan domain.OutputChunk
	Done        <-chan struct{}
	Unsubscribe func()
}

type liveTab struct {
	session domain.Session
	proc    *terminalinfra.PTYProcess
}

// Service owns all active PTY tabs for one daemon instance.
type Service struct {
	projects      ProjectRootResolver
	worktreeCache projectstate.WorktreeCacheStore
	publishLive   func(kind string, payload any)
	now           func() time.Time

	mu           sync.Mutex
	tabs         map[domain.ID]*liveTab
	shuttingDown bool
}

func NewService(cfg Config) *Service {
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	return &Service{
		projects:      cfg.Projects,
		worktreeCache: cfg.WorktreeCache,
		publishLive:   cfg.PublishLive,
		now:           nowFn,
		tabs:          make(map[domain.ID]*liveTab),
	}
}

func (s *Service) emit(kind string, payload any) {
	if s.publishLive != nil {
		s.publishLive(kind, payload)
	}
}

func (s *Service) resolveAllowedRoot(ctx context.Context, projectID, worktreeID string) (string, error) {
	projectID = strings.TrimSpace(projectID)
	worktreeID = strings.TrimSpace(worktreeID)

	if worktreeID != "" && projectID != "" && s.worktreeCache != nil {
		wt, err := s.worktreeCache.GetWorktree(ctx, projectID, worktreeID)
		if err == nil && wt.CanonicalPath != "" {
			return filepath.Clean(wt.CanonicalPath), nil
		}
	}
	if projectID != "" && s.projects != nil {
		p, err := s.projects.ResolveProjectPath(ctx, projectID)
		if err != nil {
			return "", fmt.Errorf("resolve project root: %w", err)
		}
		if strings.TrimSpace(p) != "" {
			return filepath.Clean(p), nil
		}
	}
	return "", fmt.Errorf("%w: could not resolve project or worktree directory", domain.ErrInvalidWorkingDir)
}

// CreateTerminal spawns a new real PTY tab bound to a project/worktree.
func (s *Service) CreateTerminal(ctx context.Context, req CreateRequest) (domain.Session, error) {
	projectID := strings.TrimSpace(req.ProjectID)
	threadID := strings.TrimSpace(req.ThreadID)
	worktreeID := strings.TrimSpace(req.WorktreeID)
	if projectID == "" {
		return domain.Session{}, fmt.Errorf("%w: project_id is required", domain.ErrInvalidWorkingDir)
	}

	root, err := s.resolveAllowedRoot(ctx, projectID, worktreeID)
	if err != nil {
		return domain.Session{}, err
	}
	if info, statErr := os.Stat(root); statErr != nil || !info.IsDir() {
		return domain.Session{}, fmt.Errorf("%w: directory %q does not exist", domain.ErrInvalidWorkingDir, root)
	}

	var (
		activeInScope int
		activeTotal   int
		existingNames []string
		isDraining    bool
	)
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		isDraining = s.shuttingDown
		for _, t := range s.tabs {
			if t.session.Status == domain.StatusClosed {
				continue
			}
			activeTotal++
			sameScope := t.session.ProjectID == projectID && t.session.WorktreeID == worktreeID && t.session.ThreadID == threadID
			if sameScope {
				activeInScope++
				existingNames = append(existingNames, t.session.Name)
			}
		}
		return nil
	})
	if isDraining {
		return domain.Session{}, domain.ErrClosed
	}

	decision := rules.DecideCreateTab(rules.CreateTabFacts{
		ActiveInWorktree: activeInScope,
		ActiveTotal:      activeTotal,
		RequestedCwd:     req.Cwd,
		AllowedRoot:      root,
	})
	switch decision.Kind {
	case rules.CreateTabLimitHit:
		return domain.Session{}, fmt.Errorf("%w: %s", domain.ErrLimitReached, decision.Reason)
	case rules.CreateTabInvalidPath:
		return domain.Session{}, fmt.Errorf("%w: %s", domain.ErrInvalidWorkingDir, decision.Reason)
	}

	dims := rules.DecideDimensions(req.Cols, req.Rows)
	tabName := rules.DecideTabName(req.Name, existingNames)
	rawID, err := id.New("term")
	if err != nil {
		return domain.Session{}, err
	}
	termID := domain.ID(rawID)

	ownerActor := req.OwnerActor
	if ownerActor == "" {
		ownerActor = domain.ActorHuman
	}
	shared := ownerActor == domain.ActorBot
	if req.SharedWithBots != nil {
		shared = *req.SharedWithBots
	}

	extraEnv := []string{
		"CONDUIT_PROJECT_ID=" + projectID,
	}
	if threadID != "" {
		extraEnv = append(extraEnv, "CONDUIT_THREAD_ID="+threadID)
	}
	if worktreeID != "" {
		extraEnv = append(extraEnv, "CONDUIT_WORKTREE_ID="+worktreeID)
	}

	proc, err := terminalinfra.StartPTY(terminalinfra.SpawnSpec{
		ID:       termID,
		Cwd:      decision.ResolvedCwd,
		Shell:    req.Shell,
		Cols:     dims.Cols,
		Rows:     dims.Rows,
		Env:      extraEnv,
		ScrubEnv: ownerActor == domain.ActorBot,
		OnExit: func(exitCode int, exitedAt time.Time) {
			var snap domain.Session
			var found bool
			_ = lockscope.WithMutexLock(&s.mu, func() error {
				if tab, ok := s.tabs[termID]; ok {
					code := exitCode
					ts := exitedAt
					if tab.session.Status != domain.StatusClosed {
						tab.session.Status = domain.StatusExited
					}
					tab.session.ExitCode = &code
					tab.session.ExitedAt = &ts
					tab.session.UpdatedAt = ts
					snap = tab.session
					found = true
				}
				return nil
			})
			if found {
				s.emit("terminal.exited", snap)
			}
		},
	})
	if err != nil {
		return domain.Session{}, err
	}

	now := s.now()
	session := domain.Session{
		ID:             termID,
		ProjectID:      projectID,
		ThreadID:       threadID,
		WorktreeID:     worktreeID,
		Name:           tabName,
		Cwd:            decision.ResolvedCwd,
		Shell:          proc.Shell(),
		Cols:           dims.Cols,
		Rows:           dims.Rows,
		Status:         domain.StatusRunning,
		OwnerActor:     ownerActor,
		SharedWithBots: shared,
		PID:            proc.PID(),
		CreatedAt:      now,
		UpdatedAt:      now,
	}

	var abortClose bool
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if s.shuttingDown {
			abortClose = true
			return nil
		}
		s.tabs[termID] = &liveTab{
			session: session,
			proc:    proc,
		}
		return nil
	})
	if abortClose {
		_ = proc.Close(context.Background())
		return domain.Session{}, domain.ErrClosed
	}

	s.emit("terminal.created", session)
	return session, nil
}

// ListTerminals returns active & exited terminal tabs matching filter.
func (s *Service) ListTerminals(_ context.Context, filter ListFilter) []domain.Session {
	projectID := strings.TrimSpace(filter.ProjectID)
	threadID := strings.TrimSpace(filter.ThreadID)
	worktreeID := strings.TrimSpace(filter.WorktreeID)

	var out []domain.Session
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		out = make([]domain.Session, 0, len(s.tabs))
		for _, t := range s.tabs {
			if projectID != "" && t.session.ProjectID != projectID {
				continue
			}
			if threadID != "" && t.session.ThreadID != threadID {
				continue
			}
			if worktreeID != "" && t.session.WorktreeID != worktreeID {
				continue
			}
			out = append(out, t.session)
		}
		return nil
	})
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out
}

// GetTerminal returns the latest metadata snapshot for one terminal tab.
func (s *Service) GetTerminal(_ context.Context, id domain.ID) (domain.Session, error) {
	var (
		snap  domain.Session
		found bool
	)
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if t, ok := s.tabs[id]; ok {
			snap = t.session
			found = true
		}
		return nil
	})
	if !found {
		return domain.Session{}, domain.ErrNotFound
	}
	return snap, nil
}

// WriteInput delivers raw input to a live PTY, enforcing bot scope/sharing rules.
func (s *Service) WriteInput(_ context.Context, req WriteInputRequest) (domain.Session, error) {
	if len(req.Data) > rules.MaxInputBytes {
		return domain.Session{}, fmt.Errorf("%w: %d bytes (limit %d)", domain.ErrInputTooLarge, len(req.Data), rules.MaxInputBytes)
	}
	var (
		tab   *liveTab
		found bool
	)
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		tab, found = s.tabs[req.TerminalID]
		return nil
	})
	if !found {
		return domain.Session{}, domain.ErrNotFound
	}

	if req.Actor == domain.ActorBot {
		// Bots may NEVER type commands into human-opened interactive tabs; they
		// may only execute commands in dedicated bot-owned scrubbed PTY tabs.
		if tab.session.OwnerActor != domain.ActorBot {
			return domain.Session{}, fmt.Errorf("%w: bots cannot write commands into human-opened terminal tabs", domain.ErrBotAccessDenied)
		}
		decision := rules.DecideBotAccess(rules.BotAccessFacts{
			SharedWithBots:     tab.session.SharedWithBots,
			TerminalProjectID:  tab.session.ProjectID,
			TerminalWorktreeID: tab.session.WorktreeID,
			LeaseProjectID:     req.ProjectID,
			LeaseWorktreeID:    req.WorktreeID,
		})
		switch decision.Kind {
		case rules.BotAccessCrossProject:
			return domain.Session{}, fmt.Errorf("%w: %s", domain.ErrCrossProjectAccess, decision.Reason)
		case rules.BotAccessDenied:
			return domain.Session{}, fmt.Errorf("%w: %s", domain.ErrBotAccessDenied, decision.Reason)
		}
	}

	if err := tab.proc.Write([]byte(req.Data)); err != nil {
		return domain.Session{}, err
	}

	now := s.now()
	var updated domain.Session
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if cur, ok := s.tabs[req.TerminalID]; ok {
			cur.session.UpdatedAt = now
			if req.Actor != "" {
				cur.session.LastActor = req.Actor
			}
			if req.Actor == domain.ActorBot {
				cur.session.LastBotID = strings.TrimSpace(req.BotID)
			} else {
				cur.session.LastBotID = ""
			}
			updated = cur.session
		}
		return nil
	})
	return updated, nil
}

// ResizeTerminal updates the PTY grid dimensions.
func (s *Service) ResizeTerminal(_ context.Context, req ResizeRequest) (domain.Session, error) {
	dims := rules.DecideDimensions(req.Cols, req.Rows)
	var (
		tab   *liveTab
		found bool
	)
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		tab, found = s.tabs[req.TerminalID]
		return nil
	})
	if !found {
		return domain.Session{}, domain.ErrNotFound
	}
	if err := tab.proc.Resize(dims.Cols, dims.Rows); err != nil {
		return domain.Session{}, err
	}
	now := s.now()
	var updated domain.Session
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if cur, ok := s.tabs[req.TerminalID]; ok {
			cur.session.Cols = dims.Cols
			cur.session.Rows = dims.Rows
			cur.session.UpdatedAt = now
			updated = cur.session
		}
		return nil
	})
	return updated, nil
}

// UpdateTerminal renames a tab or toggles SharedWithBots.
func (s *Service) UpdateTerminal(_ context.Context, req UpdateRequest) (domain.Session, error) {
	var (
		updated domain.Session
		found   bool
	)
	now := s.now()
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		tab, ok := s.tabs[req.TerminalID]
		if !ok {
			return nil
		}
		found = true
		if req.Name != nil {
			clean := strings.TrimSpace(*req.Name)
			if len(clean) > 48 {
				clean = strings.TrimSpace(clean[:48])
			}
			if clean != "" {
				tab.session.Name = clean
			}
		}
		if req.SharedWithBots != nil {
			tab.session.SharedWithBots = *req.SharedWithBots
		}
		tab.session.UpdatedAt = now
		updated = tab.session
		return nil
	})
	if !found {
		return domain.Session{}, domain.ErrNotFound
	}
	s.emit("terminal.updated", updated)
	return updated, nil
}

// ReadOutput returns a bounded snapshot of recent PTY output (ANSI-cleaned by
// default for bots/API consumers, or raw when Raw=true).
func (s *Service) ReadOutput(_ context.Context, req ReadOutputRequest) (domain.ReadSnapshot, error) {
	var (
		tab   *liveTab
		found bool
	)
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		tab, found = s.tabs[req.TerminalID]
		return nil
	})
	if !found {
		return domain.ReadSnapshot{}, domain.ErrNotFound
	}

	if req.Actor == domain.ActorBot {
		decision := rules.DecideBotAccess(rules.BotAccessFacts{
			SharedWithBots:     tab.session.SharedWithBots,
			TerminalProjectID:  tab.session.ProjectID,
			TerminalWorktreeID: tab.session.WorktreeID,
			LeaseProjectID:     req.ProjectID,
			LeaseWorktreeID:    req.WorktreeID,
		})
		switch decision.Kind {
		case rules.BotAccessCrossProject:
			return domain.ReadSnapshot{}, fmt.Errorf("%w: %s", domain.ErrCrossProjectAccess, decision.Reason)
		case rules.BotAccessDenied:
			return domain.ReadSnapshot{}, fmt.Errorf("%w: %s", domain.ErrBotAccessDenied, decision.Reason)
		}
	}

	raw, lastSeq, ringTrunc, exited, exitCode := tab.proc.Snapshot()
	var (
		content string
		trunc   bool
	)
	if req.Raw {
		content = string(raw)
		trunc = ringTrunc
	} else {
		tailLines := req.TailLines
		if tailLines <= 0 {
			tailLines = 120
		}
		maxBytes := req.MaxBytes
		if maxBytes <= 0 {
			maxBytes = 32 * 1024
		}
		content, trunc = terminalinfra.CleanTailText(raw, tailLines, maxBytes)
		trunc = trunc || ringTrunc
	}

	status := tab.session.Status
	var codePtr *int
	if exited {
		c := exitCode
		codePtr = &c
		if status == domain.StatusRunning {
			status = domain.StatusExited
		}
	}

	return domain.ReadSnapshot{
		TerminalID: req.TerminalID,
		Status:     status,
		ExitCode:   codePtr,
		LastSeq:    lastSeq,
		Content:    content,
		Truncated:  trunc,
	}, nil
}

// Subscribe attaches a live streaming subscriber to a terminal tab.
func (s *Service) Subscribe(id domain.ID) (Subscription, error) {
	var (
		tab   *liveTab
		found bool
	)
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		tab, found = s.tabs[id]
		return nil
	})
	if !found {
		return Subscription{}, domain.ErrNotFound
	}
	snap, lastSeq, ch, unsub := tab.proc.Subscribe()
	return Subscription{
		Session:     tab.session,
		Snapshot:    snap,
		LastSeq:     lastSeq,
		Chunks:      ch,
		Done:        tab.proc.Done(),
		Unsubscribe: unsub,
	}, nil
}

// CloseTerminal performs bounded process-group termination and removes the tab.
func (s *Service) CloseTerminal(ctx context.Context, id domain.ID) error {
	var (
		tab   *liveTab
		found bool
	)
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		tab, found = s.tabs[id]
		if found {
			tab.session.Status = domain.StatusClosing
			delete(s.tabs, id)
		}
		return nil
	})
	if !found {
		return domain.ErrNotFound
	}
	err := tab.proc.Close(ctx)
	tab.session.Status = domain.StatusClosed
	tab.session.UpdatedAt = s.now()
	s.emit("terminal.closed", map[string]any{
		"id":          tab.session.ID,
		"project_id":  tab.session.ProjectID,
		"thread_id":   tab.session.ThreadID,
		"worktree_id": tab.session.WorktreeID,
	})
	return err
}

// Shutdown drains and terminates all active PTY process groups concurrently
// within ctx's bounded deadline.
func (s *Service) Shutdown(ctx context.Context) error {
	var tabs []*liveTab
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.shuttingDown = true
		tabs = make([]*liveTab, 0, len(s.tabs))
		for id, t := range s.tabs {
			t.session.Status = domain.StatusClosing
			tabs = append(tabs, t)
			delete(s.tabs, id)
		}
		return nil
	})
	if len(tabs) == 0 {
		return nil
	}

	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		errs []error
	)
	for _, t := range tabs {
		wg.Add(1)
		go func(tab *liveTab) {
			defer wg.Done()
			if err := tab.proc.Close(ctx); err != nil {
				_ = lockscope.WithMutexLock(&mu, func() error {
					errs = append(errs, err)
					return nil
				})
			}
		}(t)
	}
	wg.Wait()
	return errors.Join(errs...)
}
