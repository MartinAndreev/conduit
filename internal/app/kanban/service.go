// Package kanban implements the application-layer Global & Per-Project Kanban
// Board service (CON-16 / Spec 020), unifying Conduit's built-in Turso Kanban
// cards with external PMProvider plugins, linked threads, PR/CI status, and
// live TODO / handover progress strictly through ports.
package kanban

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/MartinAndreev/conduit/internal/app/projects"
	appthreads "github.com/MartinAndreev/conduit/internal/app/threads"
	domain "github.com/MartinAndreev/conduit/internal/kanban"
	plugindomain "github.com/MartinAndreev/conduit/internal/plugins"
	projectdomain "github.com/MartinAndreev/conduit/internal/projects"
	"github.com/MartinAndreev/conduit/internal/projectstate"
	threaddomain "github.com/MartinAndreev/conduit/internal/threads"
)

const (
	EventCardCreated = "kanban.card_created"
	EventCardUpdated = "kanban.card_updated"
	EventCardMoved   = "kanban.card_moved"
	EventCardDeleted = "kanban.card_deleted"
)

// ProjectCatalogPort reads registered projects for Global Kanban & swimlanes.
type ProjectCatalogPort interface {
	ReadCatalog(ctx context.Context) (projects.Catalog, error)
}

// ProjectSettingsPort reads per-project PM mappings and display names.
type ProjectSettingsPort interface {
	GetAll() map[string]projectdomain.ProjectSettings
}

// ThreadsPort lists and creates 1:1 task-linked threads for Kanban cards.
type ThreadsPort interface {
	ListThreads(ctx context.Context, filter threaddomain.ThreadFilter) ([]threaddomain.Thread, error)
	CreateThread(ctx context.Context, req appthreads.CreateThreadRequest) (appthreads.ThreadDetail, error)
}

// PRStorePort reads cached pull requests linked to project threads.
type PRStorePort interface {
	ListPullRequests(ctx context.Context, filter projectstate.PRFilter) ([]projectstate.PullRequestCache, error)
}

// PluginPMRegistryPort reads active PMProvider plugins for transparent Kanban sync.
type PluginPMRegistryPort interface {
	List() []plugindomain.RuntimeSnapshot
	PMProvider(pluginID string) (plugindomain.PMProvider, error)
}

// Config injects all consumer-side ports into the Kanban application service.
type Config struct {
	Store           domain.Store
	Projects        ProjectCatalogPort
	ProjectSettings ProjectSettingsPort
	Threads         ThreadsPort
	Todos           projectstate.TodoStore
	Handovers       projectstate.HandoverStore
	PRs             PRStorePort
	Plugins         PluginPMRegistryPort
	PublishLive     func(kind string, payload any)
	Now             func() time.Time
}

// Service orchestrates Global and Per-Project Kanban queries and commands.
type Service struct {
	store           domain.Store
	projects        ProjectCatalogPort
	projectSettings ProjectSettingsPort
	threads         ThreadsPort
	todos           projectstate.TodoStore
	handovers       projectstate.HandoverStore
	prs             PRStorePort
	plugins         PluginPMRegistryPort
	publishLive     func(kind string, payload any)
	now             func() time.Time
}

// NewService creates a Kanban Service backed by cfg ports.
func NewService(cfg Config) *Service {
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	return &Service{
		store:           cfg.Store,
		projects:        cfg.Projects,
		projectSettings: cfg.ProjectSettings,
		threads:         cfg.Threads,
		todos:           cfg.Todos,
		handovers:       cfg.Handovers,
		prs:             cfg.PRs,
		plugins:         cfg.Plugins,
		publishLive:     cfg.PublishLive,
		now:             nowFn,
	}
}

// BoardQuery filters the Global or Per-Project Kanban board.
type BoardQuery struct {
	ProjectID       string
	Provider        string
	IncludeExternal bool
}

// CreateCardRequest creates a new built-in local Kanban card in Turso.
type CreateCardRequest struct {
	ProjectID        string
	Key              string
	Title            string
	Description      string
	Status           domain.Status
	Priority         int
	Labels           []string
	Assignee         string
	ExternalProvider string
	ExternalID       string
	ExternalURL      string
}

// UpdateCardRequest updates fields on a built-in local Kanban card.
type UpdateCardRequest struct {
	ProjectID        string
	CardID           string
	Title            *string
	Description      *string
	Status           *domain.Status
	Priority         *int
	Position         *int64
	Labels           []string
	HasLabels        bool
	Assignee         *string
	LinkedThreadID   *string
	ExternalProvider *string
	ExternalID       *string
	ExternalURL      *string
	ExpectedVersion  int64
}

// MoveCardRequest moves a local or external card to another column/position.
type MoveCardRequest struct {
	ProjectID       string
	CardID          string
	TargetStatus    domain.Status
	TargetPosition  int64
	ExpectedVersion int64
	// AtEnd puts the card after the others of its new column, and leaves it
	// where it is in its own. TargetPosition is not used then.
	AtEnd bool
	// ByPlugin is the plugin that moves the card, when no person does.
	ByPlugin string
}

// OpenCardThreadRequest opens an existing linked thread or creates a 1:1 Task
// Thread for a local Kanban card or external PMProvider story.
type OpenCardThreadRequest struct {
	ProjectID        string
	CardID           string
	Title            string
	ExternalProvider string
	ExternalID       string
}

// GetBoard loads the enriched Global or Per-Project Kanban board, unifying
// built-in Turso cards with external PMProvider stories, linked threads,
// PR/CI status, TODO progress, and handover checkpoints.
func (s *Service) GetBoard(ctx context.Context, q BoardQuery) (domain.BoardView, error) {
	if s.store == nil {
		return domain.BoardView{}, errors.New("kanban store is not configured")
	}
	pidFilter := strings.TrimSpace(q.ProjectID)
	scope := "global"
	if pidFilter != "" {
		scope = "project"
	}

	allProjectSettings := map[string]projectdomain.ProjectSettings{}
	if s.projectSettings != nil {
		allProjectSettings = s.projectSettings.GetAll()
	}

	projectNames := make(map[string]string)
	projectPaths := make(map[string]string)
	var orderedProjectIDs []string
	if s.projects != nil {
		if cat, err := s.projects.ReadCatalog(ctx); err == nil {
			for _, entry := range cat.Entries {
				pid := string(entry.Project.ID)
				if pidFilter != "" && pid != pidFilter {
					continue
				}
				name := entry.Project.Name
				if cfg, ok := allProjectSettings[pid]; ok && strings.TrimSpace(cfg.DisplayName) != "" {
					name = strings.TrimSpace(cfg.DisplayName)
				}
				projectNames[pid] = name
				projectPaths[pid] = entry.Project.CanonicalPath
				orderedProjectIDs = append(orderedProjectIDs, pid)
			}
		}
	}

	rawCards, err := s.store.List(ctx, domain.CardFilter{ProjectID: pidFilter})
	if err != nil {
		return domain.BoardView{}, err
	}

	// Index threads and PRs for every participating project.
	for _, c := range rawCards {
		if _, ok := projectNames[c.ProjectID]; !ok {
			projectNames[c.ProjectID] = c.ProjectID
			orderedProjectIDs = append(orderedProjectIDs, c.ProjectID)
		}
	}

	threadByID := make(map[string]threaddomain.Thread)
	threadByKanbanCard := make(map[string]threaddomain.Thread)
	threadByExternal := make(map[string]threaddomain.Thread)
	prByThread := make(map[string]projectstate.PullRequestCache)

	for _, pid := range orderedProjectIDs {
		if s.threads != nil {
			if ths, terr := s.threads.ListThreads(ctx, threaddomain.ThreadFilter{ProjectID: pid}); terr == nil {
				for _, th := range ths {
					threadByID[th.ID] = th
					if th.LinkedTaskKind == threaddomain.LinkedTaskKanbanCard && th.LinkedTaskID != "" {
						threadByKanbanCard[pid+"\x00"+th.LinkedTaskID] = th
					}
					if th.LinkedTaskKind == threaddomain.LinkedTaskExternalStory && th.LinkedTaskID != "" {
						threadByExternal[pid+"\x00"+th.LinkedTaskID] = th
					}
				}
			}
		}
		if s.prs != nil {
			if prs, perr := s.prs.ListPullRequests(ctx, projectstate.PRFilter{ProjectID: pid}); perr == nil {
				for _, pr := range prs {
					if pr.ThreadID == "" {
						continue
					}
					// Keep latest/open PR per thread.
					if prev, exists := prByThread[pr.ThreadID]; !exists || (prev.State != "open" && pr.State == "open") || pr.SyncedAt.After(prev.SyncedAt) {
						prByThread[pr.ThreadID] = pr
					}
				}
			}
		}
	}

	boardCards := make([]domain.BoardCard, 0, len(rawCards))
	for _, c := range rawCards {
		bc := domain.BoardCard{
			ID:               c.ID,
			ProjectID:        c.ProjectID,
			ProjectName:      projectNameOrID(projectNames, c.ProjectID),
			Source:           domain.SourceLocal,
			Key:              c.Key,
			Title:            c.Title,
			Description:      c.Description,
			Status:           c.Status,
			StatusLabel:      domain.StatusLabel(c.Status),
			Priority:         c.Priority,
			Position:         c.Position,
			Labels:           slices.Clone(c.Labels),
			Assignee:         c.Assignee,
			ExternalProvider: c.ExternalProvider,
			ExternalID:       c.ExternalID,
			ExternalURL:      c.ExternalURL,
			Version:          c.Version,
			CreatedAt:        c.CreatedAt,
			UpdatedAt:        c.UpdatedAt,
		}
		if c.ExternalProvider != "" {
			bc.Source = c.ExternalProvider
		}

		// Resolve linked thread via direct ID or 1:1 thread link index.
		var linked *threaddomain.Thread
		if c.LinkedThreadID != "" {
			if th, ok := threadByID[c.LinkedThreadID]; ok {
				linked = &th
			}
		}
		if linked == nil {
			if th, ok := threadByKanbanCard[c.ProjectID+"\x00"+c.ID]; ok {
				linked = &th
			}
		}
		if linked == nil && c.ExternalID != "" {
			if th, ok := threadByExternal[c.ProjectID+"\x00"+c.ExternalID]; ok {
				linked = &th
			}
		}
		if linked != nil {
			s.attachThreadOverlays(ctx, &bc, *linked, prByThread)
		}
		boardCards = append(boardCards, bc)
	}

	var providerStatuses []domain.BoardProviderStatus
	if q.IncludeExternal && s.plugins != nil {
		extStories, statuses := s.collectExternalStories(ctx, orderedProjectIDs, projectNames, projectPaths, pidFilter, allProjectSettings)
		providerStatuses = statuses
		if len(extStories) > 0 {
			boardCards = domain.MergeExternalStories(boardCards, extStories)
			// Attach thread/PR/TODO overlays to newly merged external cards too.
			for i := range boardCards {
				if boardCards[i].LinkedThread == nil && boardCards[i].ExternalID != "" {
					if th, ok := threadByExternal[boardCards[i].ProjectID+"\x00"+boardCards[i].ExternalID]; ok {
						s.attachThreadOverlays(ctx, &boardCards[i], th, prByThread)
					} else if th, ok := threadByExternal[boardCards[i].ProjectID+"\x00"+boardCards[i].Key]; ok {
						s.attachThreadOverlays(ctx, &boardCards[i], th, prByThread)
					}
				}
			}
		}
	}

	// In single-project scope, keep local cards plus external stories that either
	// matched this project's PM mapping or are linked to a thread in this project.
	if pidFilter != "" {
		scoped := make([]domain.BoardCard, 0, len(boardCards))
		for _, c := range boardCards {
			if c.ProjectID == pidFilter {
				scoped = append(scoped, c)
			}
		}
		boardCards = scoped
	}

	// Optional provider filter ("local", "linear", "jira", etc.).
	if provFilter := strings.ToLower(strings.TrimSpace(q.Provider)); provFilter != "" && provFilter != "all" {
		filtered := make([]domain.BoardCard, 0, len(boardCards))
		for _, c := range boardCards {
			if strings.EqualFold(c.Source, provFilter) {
				filtered = append(filtered, c)
			}
		}
		boardCards = filtered
	}

	// Build project summaries for swimlanes & filters.
	countByProject := make(map[string]int, len(orderedProjectIDs))
	for _, c := range boardCards {
		countByProject[c.ProjectID]++
		if _, ok := projectNames[c.ProjectID]; !ok && c.ProjectID != "" {
			projectNames[c.ProjectID] = c.ProjectName
			orderedProjectIDs = append(orderedProjectIDs, c.ProjectID)
		}
	}
	projectSummaries := make([]domain.BoardProjectSummary, 0, len(orderedProjectIDs))
	for _, pid := range orderedProjectIDs {
		projectSummaries = append(projectSummaries, domain.BoardProjectSummary{
			ID:        pid,
			Name:      projectNameOrID(projectNames, pid),
			CardCount: countByProject[pid],
		})
	}

	return domain.BoardView{
		Scope:     scope,
		ProjectID: pidFilter,
		Columns:   domain.CanonicalColumns(),
		Cards:     boardCards,
		Projects:  projectSummaries,
		Providers: providerStatuses,
	}, nil
}

// CreateCard validates and persists a new built-in Turso Kanban card.
func (s *Service) CreateCard(ctx context.Context, req CreateCardRequest) (domain.Card, error) {
	if s.store == nil {
		return domain.Card{}, errors.New("kanban store is not configured")
	}
	dec := domain.DecideCardWrite(domain.WriteFacts{
		ProjectID:   req.ProjectID,
		Title:       req.Title,
		Description: req.Description,
		Status:      req.Status,
		Priority:    req.Priority,
		Labels:      req.Labels,
		ExternalURL: req.ExternalURL,
	})
	if dec.Kind != domain.DecisionAllowed {
		return domain.Card{}, fmt.Errorf("%w: %s", domain.ErrInvalidRequest, dec.Reason)
	}

	cardID, err := newCardID()
	if err != nil {
		return domain.Card{}, fmt.Errorf("generate kanban card id: %w", err)
	}
	key := strings.TrimSpace(req.Key)
	if key == "" {
		nextNum, nerr := s.store.NextKeyNumber(ctx, strings.TrimSpace(req.ProjectID))
		if nerr != nil {
			return domain.Card{}, nerr
		}
		key = fmt.Sprintf("LOCAL-%d", nextNum)
	}

	nextPos := s.endOfColumn(ctx, strings.TrimSpace(req.ProjectID), dec.NormalizedStatus)

	now := s.now().UTC()
	card := domain.Card{
		ID:               cardID,
		ProjectID:        strings.TrimSpace(req.ProjectID),
		Key:              key,
		Title:            strings.TrimSpace(req.Title),
		Description:      req.Description,
		Status:           dec.NormalizedStatus,
		Priority:         dec.NormalizedPriority,
		Position:         nextPos,
		Labels:           dec.NormalizedLabels,
		Assignee:         strings.TrimSpace(req.Assignee),
		ExternalProvider: strings.ToLower(strings.TrimSpace(req.ExternalProvider)),
		ExternalID:       strings.TrimSpace(req.ExternalID),
		ExternalURL:      strings.TrimSpace(req.ExternalURL),
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	saved, err := s.store.Create(ctx, card)
	if err != nil {
		return domain.Card{}, err
	}
	s.emit(EventCardCreated, saved)
	return saved, nil
}

// UpdateCard patches fields on an existing local Turso Kanban card.
func (s *Service) UpdateCard(ctx context.Context, req UpdateCardRequest) (domain.Card, error) {
	if s.store == nil {
		return domain.Card{}, errors.New("kanban store is not configured")
	}
	existing, err := s.store.Get(ctx, strings.TrimSpace(req.ProjectID), strings.TrimSpace(req.CardID))
	if err != nil {
		return domain.Card{}, err
	}
	if req.Title != nil {
		existing.Title = *req.Title
	}
	if req.Description != nil {
		existing.Description = *req.Description
	}
	if req.Status != nil {
		existing.Status = *req.Status
	}
	if req.Priority != nil {
		existing.Priority = *req.Priority
	}
	if req.Position != nil {
		existing.Position = *req.Position
	}
	if req.HasLabels {
		existing.Labels = slices.Clone(req.Labels)
	}
	if req.Assignee != nil {
		existing.Assignee = strings.TrimSpace(*req.Assignee)
	}
	if req.LinkedThreadID != nil {
		existing.LinkedThreadID = strings.TrimSpace(*req.LinkedThreadID)
	}
	if req.ExternalProvider != nil {
		existing.ExternalProvider = strings.ToLower(strings.TrimSpace(*req.ExternalProvider))
	}
	if req.ExternalID != nil {
		existing.ExternalID = strings.TrimSpace(*req.ExternalID)
	}
	if req.ExternalURL != nil {
		existing.ExternalURL = strings.TrimSpace(*req.ExternalURL)
	}
	existing.UpdatedAt = s.now().UTC()

	expectedVer := req.ExpectedVersion
	if expectedVer <= 0 {
		expectedVer = existing.Version
	}
	updated, err := s.store.Update(ctx, existing, expectedVer)
	if err != nil {
		return domain.Card{}, err
	}
	s.emit(EventCardUpdated, updated)
	return updated, nil
}

func (s *Service) endOfColumn(ctx context.Context, projectID string, status domain.Status) int64 {
	cards, _ := s.store.List(ctx, domain.CardFilter{ProjectID: projectID, Status: status})
	var end int64 = 100
	for _, card := range cards {
		if card.Position >= end {
			end = card.Position + 100
		}
	}
	return end
}

// MoveCard transitions a card between Kanban columns and updates its order.
// If the card is backed by an external PMProvider, it also attempts a remote
// TransitionStory when the provider plugin is running.
func (s *Service) MoveCard(ctx context.Context, req MoveCardRequest) (domain.Card, error) {
	if !domain.ValidStatus(req.TargetStatus) {
		return domain.Card{}, fmt.Errorf("%w: unsupported status %q", domain.ErrInvalidRequest, req.TargetStatus)
	}
	if req.TargetPosition < 0 {
		return domain.Card{}, fmt.Errorf("%w: target position must be non-negative", domain.ErrInvalidRequest)
	}
	if s.store == nil {
		return domain.Card{}, errors.New("kanban store is not configured")
	}

	existing, err := s.store.Get(ctx, strings.TrimSpace(req.ProjectID), strings.TrimSpace(req.CardID))
	if err != nil {
		return domain.Card{}, err
	}

	if existing.ExternalProvider != "" && existing.ExternalID != "" && s.plugins != nil {
		if pm, perr := s.findPMProviderByName(existing.ExternalProvider); perr == nil && pm != nil {
			tCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			_, terr := pm.TransitionStory(tCtx, existing.ExternalID, domain.StatusLabel(req.TargetStatus))
			cancel()
			if terr != nil {
				return domain.Card{}, fmt.Errorf("transition remote %s story %s: %w", existing.ExternalProvider, existing.ExternalID, terr)
			}
		}
	}

	fromStatus := existing.Status
	existing.Status = req.TargetStatus
	switch {
	case !req.AtEnd:
		existing.Position = req.TargetPosition
	case fromStatus != req.TargetStatus:
		existing.Position = s.endOfColumn(ctx, existing.ProjectID, req.TargetStatus)
	}
	existing.UpdatedAt = s.now().UTC()
	expectedVer := req.ExpectedVersion
	if expectedVer <= 0 {
		expectedVer = existing.Version
	}
	updated, err := s.store.Update(ctx, existing, expectedVer)
	if err != nil {
		return domain.Card{}, err
	}
	s.emit(EventCardMoved, map[string]any{
		"card":          updated,
		"project_id":    updated.ProjectID,
		"card_id":       updated.ID,
		"from_status":   fromStatus,
		"target_status": updated.Status,
		"position":      updated.Position,
		"by_plugin":     req.ByPlugin,
	})
	return updated, nil
}

// DeleteCard deletes a built-in local Kanban card from Turso.
func (s *Service) DeleteCard(ctx context.Context, projectID, cardID string) error {
	if s.store == nil {
		return errors.New("kanban store is not configured")
	}
	pid := strings.TrimSpace(projectID)
	cid := strings.TrimSpace(cardID)
	if err := s.store.Delete(ctx, pid, cid); err != nil {
		return err
	}
	s.emit(EventCardDeleted, map[string]any{
		"project_id": pid,
		"card_id":    cid,
	})
	return nil
}

// OpenOrCreateThread resolves the 1:1 Task Thread for a Kanban card or external
// PM story, creating a new task-linked thread (with integration worktree) if
// none exists yet.
func (s *Service) OpenOrCreateThread(ctx context.Context, req OpenCardThreadRequest) (threaddomain.Thread, bool, error) {
	if s.threads == nil {
		return threaddomain.Thread{}, false, errors.New("threads service is not configured")
	}
	pid := strings.TrimSpace(req.ProjectID)
	cid := strings.TrimSpace(req.CardID)
	if pid == "" {
		return threaddomain.Thread{}, false, fmt.Errorf("%w: project_id is required", domain.ErrInvalidRequest)
	}

	var localCard *domain.Card
	if s.store != nil && cid != "" && !strings.HasPrefix(cid, "ext:") {
		if c, err := s.store.Get(ctx, pid, cid); err == nil {
			localCard = &c
		}
	}

	linkKind := threaddomain.LinkedTaskKanbanCard
	linkID := cid
	title := strings.TrimSpace(req.Title)
	if localCard != nil {
		if title == "" {
			title = fmt.Sprintf("%s %s", localCard.Key, localCard.Title)
		}
	} else if extID := strings.TrimSpace(req.ExternalID); extID != "" {
		linkKind = threaddomain.LinkedTaskExternalStory
		linkID = extID
	} else if strings.HasPrefix(cid, "ext:") {
		linkKind = threaddomain.LinkedTaskExternalStory
		linkID = cid
	}
	if title == "" {
		title = "Task " + linkID
	}

	// Return existing linked thread if already present.
	existingThreads, err := s.threads.ListThreads(ctx, threaddomain.ThreadFilter{ProjectID: pid})
	if err == nil {
		for _, th := range existingThreads {
			if localCard != nil && localCard.LinkedThreadID != "" && th.ID == localCard.LinkedThreadID {
				return th, false, nil
			}
			if th.LinkedTaskKind == linkKind && th.LinkedTaskID == linkID {
				if localCard != nil && localCard.LinkedThreadID == "" {
					_, _ = s.UpdateCard(ctx, UpdateCardRequest{
						ProjectID:       pid,
						CardID:          localCard.ID,
						LinkedThreadID:  &th.ID,
						ExpectedVersion: localCard.Version,
					})
				}
				return th, false, nil
			}
		}
	}

	// Create 1:1 task-linked thread.
	detail, err := s.threads.CreateThread(ctx, appthreads.CreateThreadRequest{
		ProjectID:      pid,
		Kind:           threaddomain.ThreadKindTask,
		Title:          title,
		LinkedTaskKind: linkKind,
		LinkedTaskID:   linkID,
	})
	if err != nil {
		// If worktree provisioning failed because the project has no Git repository,
		// fall back to a worktree-less Free thread linked to the card so no ghost
		// task thread is left behind while still opening a 1:1 discussion thread.
		if errors.Is(err, threaddomain.ErrNotGitRepository) || errors.Is(err, threaddomain.ErrRepositoryHasNoCommits) || errors.Is(err, threaddomain.ErrProjectPathNotFound) {
			fallback, ferr := s.threads.CreateThread(ctx, appthreads.CreateThreadRequest{
				ProjectID:      pid,
				Kind:           threaddomain.ThreadKindFree,
				Title:          title,
				LinkedTaskKind: linkKind,
				LinkedTaskID:   linkID,
			})
			if ferr != nil {
				return threaddomain.Thread{}, false, ferr
			}
			detail = fallback
			err = nil
		} else {
			return threaddomain.Thread{}, false, err
		}
	}
	if localCard != nil {
		thID := detail.Thread.ID
		_, _ = s.UpdateCard(ctx, UpdateCardRequest{
			ProjectID:       pid,
			CardID:          localCard.ID,
			LinkedThreadID:  &thID,
			ExpectedVersion: localCard.Version,
		})
	}
	return detail.Thread, true, nil
}

func (s *Service) attachThreadOverlays(
	ctx context.Context,
	bc *domain.BoardCard,
	th threaddomain.Thread,
	prByThread map[string]projectstate.PullRequestCache,
) {
	bc.LinkedThread = &domain.LinkedThreadSummary{
		ID:         th.ID,
		Title:      th.Title,
		Slug:       th.Slug,
		Status:     string(th.Status),
		BaseBranch: th.BaseBranch,
	}
	if pr, ok := prByThread[th.ID]; ok {
		prNum, _ := strconv.Atoi(strings.TrimLeft(strings.TrimSpace(pr.ExternalID), "#!"))
		bc.PR = &domain.LinkedPRSummary{
			ExternalID: pr.ExternalID,
			Number:     prNum,
			Title:      pr.Title,
			State:      string(pr.State),
			CIStatus:   string(pr.CIStatus),
			URL:        pr.URL,
			Draft:      pr.State == projectstate.PRStateDraft,
		}
	}
	if s.todos != nil {
		if todos, err := s.todos.ListByThread(ctx, th.ProjectID, th.ID, projectstate.TodoFilter{}); err == nil && len(todos) > 0 {
			prog := &domain.TodoProgressSummary{Total: len(todos)}
			for _, td := range todos {
				switch td.Status {
				case projectstate.TodoDone:
					prog.Done++
				case projectstate.TodoInProgress:
					prog.InProgress++
				case projectstate.TodoBlocked:
					prog.Blocked++
				}
			}
			bc.TodoProgress = prog
		}
	}
	if s.handovers != nil {
		if handovers, err := s.handovers.ListByThread(ctx, th.ProjectID, th.ID, 20); err == nil && len(handovers) > 0 {
			bc.HandoverCount = len(handovers)
			// ListByThread returns newest-first (sequence DESC).
			bc.LatestHandoverSummary = handovers[0].Summary
		}
	}
}

func (s *Service) collectExternalStories(
	ctx context.Context,
	orderedProjectIDs []string,
	projectNames map[string]string,
	projectPaths map[string]string,
	scopeProjectID string,
	allProjectSettings map[string]projectdomain.ProjectSettings,
) ([]domain.ExternalStoryInput, []domain.BoardProviderStatus) {
	snaps := s.plugins.List()
	var stories []domain.ExternalStoryInput
	var statuses []domain.BoardProviderStatus

	for _, snap := range snaps {
		if !snap.Enabled || snap.Manifest.Backend == nil {
			continue
		}
		if snap.Manifest.Backend.Transport != plugindomain.TransportBuiltin && snap.State != plugindomain.StateRunning {
			continue
		}
		if !slices.Contains(snap.Manifest.Backend.Capabilities, plugindomain.CapabilityPM) {
			continue
		}
		providerName := snap.Manifest.Backend.CredentialProvider
		if providerName == "" {
			if snap.Manifest.ID == "conduit.speckit" {
				providerName = "speckit"
			} else {
				providerName = snap.Manifest.ID
			}
		}
		pm, err := s.plugins.PMProvider(snap.Manifest.ID)
		if err != nil {
			statuses = append(statuses, domain.BoardProviderStatus{
				PluginID: snap.Manifest.ID,
				Provider: providerName,
				Healthy:  false,
				Error:    err.Error(),
			})
			continue
		}

		// Probe provider readiness so unconfigured cloud providers (no token in OS Keychain)
		// do not flood the Kanban board with false sync-error badges.
		infoCtx, infoCancel := context.WithTimeout(ctx, 2*time.Second)
		info, infoErr := pm.ProviderInfo(infoCtx)
		infoCancel()
		if infoErr == nil && !info.Healthy {
			continue
		}

		if providerName == "speckit" {
			totalSpecs := 0
			for _, pid := range orderedProjectIDs {
				root := strings.TrimSpace(projectPaths[pid])
				if root == "" {
					continue
				}
				pCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
				listed, lerr := pm.ListStories(pCtx, plugindomain.StoryFilter{ProjectKey: root, Limit: 100})
				cancel()
				if lerr != nil {
					continue
				}
				for _, st := range listed {
					stories = append(stories, domain.ExternalStoryInput{
						Provider:    providerName,
						ID:          st.ID,
						Key:         st.Key,
						Title:       st.Title,
						Description: st.Description,
						Status:      st.Status,
						StatusKind:  st.StatusKind,
						Priority:    st.Priority,
						Assignee:    st.Assignee,
						URL:         st.URL,
						Labels:      st.Labels,
						ProjectID:   pid,
						ProjectName: projectNameOrID(projectNames, pid),
					})
					totalSpecs++
				}
			}
			if totalSpecs > 0 {
				statuses = append(statuses, domain.BoardProviderStatus{
					PluginID: snap.Manifest.ID,
					Provider: providerName,
					Healthy:  true,
					Count:    totalSpecs,
				})
			}
			continue
		}

		pCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		listed, lerr := pm.ListStories(pCtx, plugindomain.StoryFilter{Limit: 100})
		cancel()
		if lerr != nil {
			statuses = append(statuses, domain.BoardProviderStatus{
				PluginID: snap.Manifest.ID,
				Provider: providerName,
				Healthy:  false,
				Error:    lerr.Error(),
			})
			continue
		}
		for _, st := range listed {
			storyProjectMeta := ""
			if st.Metadata != nil {
				storyProjectMeta = strings.TrimSpace(st.Metadata["project"])
			}
			mappedPID, matched := projectdomain.MatchProjectForExternalStory(
				allProjectSettings,
				providerName,
				st.Team,
				storyProjectMeta,
				st.Key,
			)
			cardProjectID := ""
			cardProjectName := storyProjectMeta
			if cardProjectName == "" {
				cardProjectName = strings.TrimSpace(st.Team)
			}
			if matched {
				cardProjectID = mappedPID
				cardProjectName = projectNameOrID(projectNames, mappedPID)
			}
			if scopeProjectID != "" && cardProjectID != scopeProjectID {
				continue
			}
			stories = append(stories, domain.ExternalStoryInput{
				Provider:    providerName,
				ID:          st.ID,
				Key:         st.Key,
				Title:       st.Title,
				Description: st.Description,
				Status:      st.Status,
				StatusKind:  st.StatusKind,
				Priority:    st.Priority,
				Assignee:    st.Assignee,
				URL:         st.URL,
				Labels:      st.Labels,
				ProjectID:   cardProjectID,
				ProjectName: cardProjectName,
			})
		}
		statuses = append(statuses, domain.BoardProviderStatus{
			PluginID: snap.Manifest.ID,
			Provider: providerName,
			Healthy:  true,
			Count:    len(listed),
		})
	}
	return stories, statuses
}

func (s *Service) findPMProviderByName(name string) (plugindomain.PMProvider, error) {
	want := strings.ToLower(strings.TrimSpace(name))
	for _, snap := range s.plugins.List() {
		if !snap.Enabled || snap.Manifest.Backend == nil {
			continue
		}
		if snap.Manifest.Backend.Transport != plugindomain.TransportBuiltin && snap.State != plugindomain.StateRunning {
			continue
		}
		credProv := strings.ToLower(strings.TrimSpace(snap.Manifest.Backend.CredentialProvider))
		if credProv == want || strings.EqualFold(snap.Manifest.ID, want) || strings.EqualFold(snap.Manifest.ID, "conduit."+want) {
			return s.plugins.PMProvider(snap.Manifest.ID)
		}
	}
	return nil, errors.New("no running PMProvider plugin for " + name)
}

func (s *Service) emit(kind string, payload any) {
	if s.publishLive != nil {
		s.publishLive(kind, payload)
	}
}

func projectNameOrID(names map[string]string, projectID string) string {
	if name := strings.TrimSpace(names[projectID]); name != "" {
		return name
	}
	return projectID
}

func newCardID() (string, error) {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "card-" + hex.EncodeToString(b[:]), nil
}
