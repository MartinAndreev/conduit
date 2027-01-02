package chat

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	appbots "github.com/MartinAndreev/conduit/internal/app/bots"
	appexec "github.com/MartinAndreev/conduit/internal/app/execution"
	mcptools "github.com/MartinAndreev/conduit/internal/app/mcp/tools"
	domainapprovals "github.com/MartinAndreev/conduit/internal/approvals"
	domainassistant "github.com/MartinAndreev/conduit/internal/assistant"
	"github.com/MartinAndreev/conduit/internal/bots"
	botsrules "github.com/MartinAndreev/conduit/internal/bots/rules"
	domain "github.com/MartinAndreev/conduit/internal/chat"
	"github.com/MartinAndreev/conduit/internal/chat/rules"
	"github.com/MartinAndreev/conduit/internal/id"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/memory/redaction"
	"github.com/MartinAndreev/conduit/internal/memory/render"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

const (
	EventChatMessageCreated  = "chat.message_created"
	EventChatBotTurnStarted  = "chat.bot_turn_started"
	EventChatBotTurnActivity = "chat.bot_turn_activity"
	EventChatBotTurnComplete = "chat.bot_turn_completed"
	EventChatBotSteered      = "chat.bot_steered"
	EventChatBotRateLimited  = "chat.bot_rate_limited"
	EventChatThreadPaused    = "chat.thread_paused"
	EventChatThreadResumed   = "chat.thread_resumed"
	EventChatGlobalPaused    = "chat.global_paused"
	EventChatGlobalResumed   = "chat.global_resumed"
	EventChatCompacted       = "chat.compacted"
	EventChatSettingsUpdated = "chat.settings_updated"
	EventChatModelSwitched   = "chat.model_switched"
	EventChatContextUpdated  = "chat.context_updated"

	// subChatThreadSeparator namespaces in-thread multi-bot sub-chat tabs
	// ("<parentThreadID>__sub__<tabID>") so each sub-chat gets its own
	// isolated conversation and member list while sharing the parent thread's
	// worktree, files, TODOs, notes, and handovers.
	subChatThreadSeparator = "__sub__"
)

// BaseThreadID returns the thread that a sub-chat belongs to.
func BaseThreadID(threadID string) string {
	if base, _, ok := strings.Cut(strings.TrimSpace(threadID), subChatThreadSeparator); ok && strings.TrimSpace(base) != "" {
		return base
	}
	return strings.TrimSpace(threadID)
}

type botTurnState struct {
	mu               sync.Mutex
	botTurnLocks     map[string]chan struct{} // key: convID + "\x00" + botID (serialized per-bot turns)
	botLastSeenSeq   map[string]int64         // key: convID + "\x00" + botID (delta context for warm sessions)
	threadChainDepth map[string]int           // key: projectID + "\x00" + threadID (automation chain depth)
}

func newBotTurnState() *botTurnState {
	return &botTurnState{
		botTurnLocks:     make(map[string]chan struct{}),
		botLastSeenSeq:   make(map[string]int64),
		threadChainDepth: make(map[string]int),
	}
}

func (s *Service) turnStateStore() *botTurnState {
	if s.turnState == nil {
		s.turnState = newBotTurnState()
	}
	return s.turnState
}

// Service exposes Conduit's group chat, 2-mode Private DM, loop-guard,
// attachment, compaction, and slash-command application procedures.
// It also satisfies mcptools.BotMessenger for `conduit_ask_bot`.
type Service struct {
	Store             domain.Store
	Blobs             domain.AttachmentBlobStore
	Bots              BotCatalogPort
	Projects          bots.ProjectPathResolver
	ProjectList       ProjectListPort
	Worktrees         WorktreeAllocatorPort
	Executor          BotTurnExecutor
	Capabilities      HarnessCapabilityInspector
	ContextLimits     ModelContextLimitPort
	Runtime           *RuntimeController
	MemoryAudit       MemoryAuditTrigger
	MemoryDistill     MemoryDistillStore
	ApprovalsStore    domainapprovals.Store
	DeferredStore     domainassistant.Store
	OnBotTurnFinished func(ctx context.Context, projectID, threadID string, botID bots.BotID, success bool, errText string)
	OnThreadResumed   func(ctx context.Context, projectID, threadID string)
	OnGlobalResumed   func(ctx context.Context)
	AvailableMCPTools map[string]bool
	Redactor          redaction.Redactor
	Now               func() time.Time
	NewID             func(prefix string) (string, error)
	NewMarker         func() (render.Marker, error)
	PublishLive       func(kind string, payload any)
	DataDir           string
	Defaults          GroupChatDefaultsPort

	overrides    *modelOverrideStore
	contextUsage *contextUsageStore
	turnState    *botTurnState
}

var (
	_ mcptools.BotMessenger             = (*Service)(nil)
	_ domainapprovals.ChatCardPublisher = (*Service)(nil)
)

// NewService constructs a Service with a default RuntimeController when unset.
func NewService(s Service) *Service {
	if s.Runtime == nil {
		s.Runtime = NewRuntimeController(domain.DefaultMaxConcurrentGlobal)
	}
	if s.Capabilities == nil {
		s.Capabilities = DefaultHarnessCapabilityInspector{}
	}
	if s.overrides == nil {
		s.overrides = newModelOverrideStore()
	}
	if s.contextUsage == nil {
		s.contextUsage = newContextUsageStore()
	}
	if s.turnState == nil {
		s.turnState = newBotTurnState()
	}
	return &s
}

// CurrentChainDepth returns the current automation chain depth tracked for
// a project thread so OnBotTurnFinished hooks can enforce MaxChainDepth (C5).
func (s *Service) CurrentChainDepth(projectID, threadID string) int {
	key := strings.TrimSpace(projectID) + "\x00" + strings.TrimSpace(threadID)
	st := s.turnStateStore()
	depth := 0
	_ = lockscope.WithMutexLock(&st.mu, func() error {
		depth = st.threadChainDepth[key]
		return nil
	})
	return depth
}

func (s *Service) acquireBotTurnLock(ctx context.Context, conversationID string, botID bots.BotID) (func(), error) {
	key := conversationID + "\x00" + string(botID)
	st := s.turnStateStore()
	var ch chan struct{}
	_ = lockscope.WithMutexLock(&st.mu, func() error {
		if st.botTurnLocks == nil {
			st.botTurnLocks = make(map[string]chan struct{})
		}
		var ok bool
		ch, ok = st.botTurnLocks[key]
		if !ok {
			ch = make(chan struct{}, 1)
			st.botTurnLocks[key] = ch
		}
		return nil
	})
	select {
	case ch <- struct{}{}:
		// Both can be ready at once, and a cancelled turn must not begin.
		if err := ctx.Err(); err != nil {
			<-ch
			return nil, err
		}
		return func() { <-ch }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *Service) getBotLastSeenSeq(conversationID string, botID bots.BotID) int64 {
	key := conversationID + "\x00" + string(botID)
	st := s.turnStateStore()
	var seq int64
	_ = lockscope.WithMutexLock(&st.mu, func() error {
		if st.botLastSeenSeq != nil {
			seq = st.botLastSeenSeq[key]
		}
		return nil
	})
	return seq
}

func (s *Service) setBotLastSeenSeq(conversationID string, botID bots.BotID, seq int64) {
	if seq <= 0 {
		return
	}
	key := conversationID + "\x00" + string(botID)
	st := s.turnStateStore()
	_ = lockscope.WithMutexLock(&st.mu, func() error {
		if st.botLastSeenSeq == nil {
			st.botLastSeenSeq = make(map[string]int64)
		}
		if seq > st.botLastSeenSeq[key] {
			st.botLastSeenSeq[key] = seq
		}
		return nil
	})
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) redactor() redaction.Redactor {
	if s.Redactor != nil {
		return s.Redactor
	}
	return redaction.Policy{}
}

func (s *Service) newID(prefix string) (string, error) {
	if s.NewID != nil {
		return s.NewID(prefix)
	}
	return id.New(prefix)
}

func (s *Service) newMarker() (render.Marker, error) {
	if s.NewMarker != nil {
		return s.NewMarker()
	}
	return render.NewMarker(rand.Reader)
}

func (s *Service) emit(kind string, payload any) {
	if s.PublishLive != nil {
		s.PublishLive(kind, payload)
	}
}

func (s *Service) runtime() *RuntimeController {
	if s.Runtime == nil {
		s.Runtime = NewRuntimeController(domain.DefaultMaxConcurrentGlobal)
	}
	return s.Runtime
}

func (s *Service) capInspector() HarnessCapabilityInspector {
	if s.Capabilities != nil {
		return s.Capabilities
	}
	return DefaultHarnessCapabilityInspector{}
}

func (s *Service) resolveWorkspace(ctx context.Context, projectID, explicitWorkspace string) (string, error) {
	if ws := strings.TrimSpace(explicitWorkspace); ws != "" {
		return ws, nil
	}
	pid := strings.TrimSpace(projectID)
	if pid == "" || pid == "__global__" || s.Projects == nil {
		return "", nil
	}
	path, found, err := s.Projects.ProjectCanonicalPath(ctx, pid)
	if err != nil || !found {
		return "", err
	}
	return path, nil
}

// StopConversation immediately cancels any active bot turns running in
// conversationID without pausing future messages. Works for Group Chat,
// multi-bot sub-chats, Thread Private DM, and Global Bot Home Chat.
func (s *Service) StopConversation(_ context.Context, conversationID string) (int, error) {
	cid := strings.TrimSpace(conversationID)
	if cid == "" {
		return 0, fmt.Errorf("%w: conversation_id is required", domain.ErrInvalidRequest)
	}
	canceled := s.runtime().CancelConversation(cid)
	if steerable, ok := s.Executor.(SteerableBotExecutor); ok {
		steerable.EvictConversationSessions(cid)
	}
	return canceled, nil
}

func firstSnippetLine(text string, maxRunes int) string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return ""
	}
	for _, line := range strings.Split(trimmed, "\n") {
		clean := strings.TrimSpace(line)
		clean = strings.TrimLeft(clean, "#>-* ")
		if clean == "" {
			continue
		}
		runes := []rune(clean)
		if len(runes) > maxRunes {
			return string(runes[:maxRunes-1]) + "…"
		}
		return clean
	}
	return ""
}

// ActiveTurns is the number of bots that work now.
func (s *Service) ActiveTurns() int {
	_, active, _ := s.runtime().Counts("", "")
	return active
}

// Shutdown cancels running chat turns and drains bounded runtime workers.
func (s *Service) Shutdown(ctx context.Context) error {
	if s == nil || s.Runtime == nil {
		return nil
	}
	return s.Runtime.Shutdown(ctx)
}

// OpenGroupChat gets or creates the shared group chat for (projectID, threadID).
func (s *Service) OpenGroupChat(ctx context.Context, projectID, threadID string) (domain.Conversation, error) {
	pid := strings.TrimSpace(projectID)
	tid := strings.TrimSpace(threadID)
	if pid == "" || tid == "" {
		return domain.Conversation{}, fmt.Errorf("%w: project_id and thread_id are required for group chat", domain.ErrInvalidRequest)
	}
	if s.Store == nil {
		return domain.Conversation{}, fmt.Errorf("%w: chat store is not configured", domain.ErrInvalidRequest)
	}
	if existing, found, err := s.Store.FindConversation(ctx, domain.ConversationLookup{
		Mode:      domain.ModeGroup,
		ProjectID: pid,
		ThreadID:  tid,
	}); err != nil {
		return domain.Conversation{}, err
	} else if found {
		return existing, nil
	}
	if err := s.keepInheritedSettings(ctx, pid, tid); err != nil {
		return domain.Conversation{}, err
	}

	cid, err := s.newID("chat")
	if err != nil {
		return domain.Conversation{}, err
	}
	now := s.now()
	return s.Store.CreateConversation(ctx, domain.Conversation{
		ID:        cid,
		Mode:      domain.ModeGroup,
		ProjectID: pid,
		ThreadID:  tid,
		CreatedAt: now,
		UpdatedAt: now,
	})
}

// OpenThreadDM gets or creates a strictly isolated 1:1 Thread Private DM with
// rawBotID inside (projectID, threadID).
func (s *Service) OpenThreadDM(ctx context.Context, projectID, threadID, rawBotID string) (domain.Conversation, error) {
	pid := strings.TrimSpace(projectID)
	tid := strings.TrimSpace(threadID)
	bid, ok := botsrules.NormalizeBotID(rawBotID)
	if pid == "" || tid == "" || !ok {
		return domain.Conversation{}, fmt.Errorf("%w: project_id, thread_id, and valid bot_id are required for thread Private DM", domain.ErrInvalidRequest)
	}
	if s.Store == nil {
		return domain.Conversation{}, fmt.Errorf("%w: chat store is not configured", domain.ErrInvalidRequest)
	}
	if s.Bots != nil {
		if _, err := s.Bots.GetBot(ctx, string(bid), appbots.ProjectRef{ProjectID: pid}); err != nil {
			return domain.Conversation{}, err
		}
	}
	if existing, found, err := s.Store.FindConversation(ctx, domain.ConversationLookup{
		Mode:      domain.ModeThreadDM,
		ProjectID: pid,
		ThreadID:  tid,
		DMBotID:   bid,
	}); err != nil {
		return domain.Conversation{}, err
	} else if found {
		return existing, nil
	}

	cid, err := s.newID("dm")
	if err != nil {
		return domain.Conversation{}, err
	}
	now := s.now()
	return s.Store.CreateConversation(ctx, domain.Conversation{
		ID:        cid,
		Mode:      domain.ModeThreadDM,
		ProjectID: pid,
		ThreadID:  tid,
		DMBotID:   bid,
		CreatedAt: now,
		UpdatedAt: now,
	})
}

// OpenGlobalHomeChat gets or creates a 1:1 Global Bot Home Chat outside any
// project context (ScopeGlobalHome). The bot works there in a folder of its own.
func (s *Service) OpenGlobalHomeChat(ctx context.Context, rawBotID string) (domain.Conversation, error) {
	bid, ok := botsrules.NormalizeBotID(rawBotID)
	if !ok {
		return domain.Conversation{}, fmt.Errorf("%w: valid bot_id is required for Global Bot Home Chat", domain.ErrInvalidRequest)
	}
	if s.Store == nil {
		return domain.Conversation{}, fmt.Errorf("%w: chat store is not configured", domain.ErrInvalidRequest)
	}
	if s.Bots != nil {
		if _, err := s.Bots.GetBot(ctx, string(bid), appbots.ProjectRef{}); err != nil {
			return domain.Conversation{}, err
		}
	}
	if existing, found, err := s.Store.FindConversation(ctx, domain.ConversationLookup{
		Mode:    domain.ModeGlobalHome,
		DMBotID: bid,
	}); err != nil {
		return domain.Conversation{}, err
	} else if found {
		return existing, nil
	}

	cid, err := s.newID("home")
	if err != nil {
		return domain.Conversation{}, err
	}
	now := s.now()
	return s.Store.CreateConversation(ctx, domain.Conversation{
		ID:        cid,
		Mode:      domain.ModeGlobalHome,
		DMBotID:   bid,
		CreatedAt: now,
		UpdatedAt: now,
	})
}

// GetConversation reads one conversation by ID.
func (s *Service) GetConversation(ctx context.Context, conversationID string) (domain.Conversation, error) {
	if s.Store == nil {
		return domain.Conversation{}, fmt.Errorf("%w: chat store is not configured", domain.ErrInvalidRequest)
	}
	conv, found, err := s.Store.GetConversation(ctx, conversationID)
	if err != nil {
		return domain.Conversation{}, err
	}
	if !found {
		return domain.Conversation{}, fmt.Errorf("%w: conversation %q", domain.ErrNotFound, conversationID)
	}
	return conv, nil
}

// ListMessages returns messages strictly belonging to conversationID in sequence order.
func (s *Service) ListMessages(ctx context.Context, conversationID string, afterSeq int64, limit int) ([]domain.Message, error) {
	if _, err := s.GetConversation(ctx, conversationID); err != nil {
		return nil, err
	}
	return s.Store.ListMessages(ctx, conversationID, afterSeq, limit)
}

// ListMessagesPage returns up to limit messages ending before beforeSeq (or the
// newest tail window when beforeSeq <= 0) in canonical ascending order, along
// with hasMore indicating whether older messages remain.
func (s *Service) ListMessagesPage(ctx context.Context, conversationID string, beforeSeq int64, limit int) ([]domain.Message, bool, error) {
	if _, err := s.GetConversation(ctx, conversationID); err != nil {
		return nil, false, err
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	msgs, err := s.Store.ListMessagesBefore(ctx, conversationID, beforeSeq, limit+1)
	if err != nil {
		return nil, false, err
	}
	hasMore := false
	if len(msgs) > limit {
		hasMore = true
		// msgs is ascending; drop the oldest extra probe item at index 0.
		msgs = msgs[len(msgs)-limit:]
	}
	return msgs, hasMore, nil
}

// ListGlobalHomeConversations lists all Global Bot Home Chat conversations.
func (s *Service) ListGlobalHomeConversations(ctx context.Context) ([]domain.Conversation, error) {
	if s.Store == nil {
		return nil, fmt.Errorf("%w: chat store is not configured", domain.ErrInvalidRequest)
	}
	return s.Store.ListGlobalHomeConversations(ctx)
}

// GetThreadSettings reads durable settings for (projectID, threadID), falling
// back to spec-016 defaults populated with enabled bots when not yet stored.
func (s *Service) GetThreadSettings(ctx context.Context, projectID, threadID string) (domain.ThreadSettings, error) {
	pid := strings.TrimSpace(projectID)
	tid := strings.TrimSpace(threadID)
	if pid == "" || tid == "" {
		return domain.ThreadSettings{}, fmt.Errorf("%w: project_id and thread_id are required", domain.ErrInvalidRequest)
	}
	if s.Store != nil {
		if st, found, err := s.Store.GetThreadSettings(ctx, pid, tid); err != nil {
			return domain.ThreadSettings{}, err
		} else if found {
			return st, nil
		}
	}
	active, err := s.defaultActiveThreadBots(ctx, pid)
	if err != nil {
		return domain.ThreadSettings{}, err
	}
	defaults, err := s.inheritedGroupDefaults(ctx, pid, tid)
	if err != nil {
		return domain.ThreadSettings{}, err
	}
	return domain.DefaultThreadSettings(pid, tid, active, defaults), nil
}

func (s *Service) defaultActiveThreadBots(ctx context.Context, projectID string) ([]bots.BotID, error) {
	if s.Bots == nil {
		return nil, nil
	}
	all, err := s.Bots.ListBots(ctx, appbots.ProjectRef{ProjectID: projectID})
	if err != nil {
		return nil, err
	}
	out := make([]bots.BotID, 0, len(all))
	for _, b := range all {
		if b.EnabledForProject(projectID) {
			out = append(out, b.ID)
		}
	}
	return out, nil
}

// UpdateThreadSettingsRequest updates configurable per-thread chat routing and loop-guard bounds.
type UpdateThreadSettingsRequest struct {
	ProjectID         string                       `json:"project_id"`
	ThreadID          string                       `json:"thread_id"`
	DefaultAddressing *domain.DefaultAddressingMode `json:"default_addressing,omitempty"`
	DefaultBotID      *bots.BotID                  `json:"default_bot_id,omitempty"`
	ActiveBots        []bots.BotID                 `json:"active_bots,omitempty"`
	ReplaceActiveBots bool                         `json:"replace_active_bots,omitempty"`
	MaxBotHops        *int                         `json:"max_bot_hops,omitempty"`
	MaxConcurrentBots *int                         `json:"max_concurrent_bots,omitempty"`
}

// UpdateThreadSettings validates and persists per-thread chat settings atomically.
func (s *Service) UpdateThreadSettings(ctx context.Context, req UpdateThreadSettingsRequest) (domain.ThreadSettings, error) {
	if s.Store == nil {
		return domain.ThreadSettings{}, fmt.Errorf("%w: chat store is not configured", domain.ErrInvalidRequest)
	}
	var saved domain.ThreadSettings
	err := s.runtime().WithThreadSettingsLock(req.ProjectID, req.ThreadID, func() error {
		current, err := s.GetThreadSettings(ctx, req.ProjectID, req.ThreadID)
		if err != nil {
			return err
		}
		if req.DefaultAddressing != nil {
			if !rules.ValidDefaultAddressingMode(*req.DefaultAddressing) {
				return fmt.Errorf("%w: invalid default_addressing %q", domain.ErrInvalidRequest, *req.DefaultAddressing)
			}
			current.DefaultAddressing = *req.DefaultAddressing
		}
		if req.DefaultBotID != nil {
			raw := strings.TrimSpace(string(*req.DefaultBotID))
			if raw == "" {
				current.DefaultBotID = ""
			} else {
				bid, ok := botsrules.NormalizeBotID(raw)
				if !ok {
					return fmt.Errorf("%w: invalid default_bot_id %q", domain.ErrInvalidRequest, raw)
				}
				current.DefaultBotID = bid
			}
		}
		if req.ReplaceActiveBots || len(req.ActiveBots) > 0 {
			normalized := make([]bots.BotID, 0, len(req.ActiveBots))
			for _, raw := range req.ActiveBots {
				bid, ok := botsrules.NormalizeBotID(string(raw))
				if !ok {
					return fmt.Errorf("%w: invalid active bot id %q", domain.ErrInvalidRequest, raw)
				}
				if !slices.Contains(normalized, bid) {
					normalized = append(normalized, bid)
				}
			}
			current.ActiveBots = normalized
		}
		if req.MaxBotHops != nil {
			if *req.MaxBotHops < 1 || *req.MaxBotHops > rules.MaxConfiguredBotHops {
				return fmt.Errorf("%w: max_bot_hops must be between 1 and %d", domain.ErrInvalidRequest, rules.MaxConfiguredBotHops)
			}
			current.MaxBotHops = *req.MaxBotHops
		}
		if req.MaxConcurrentBots != nil {
			if *req.MaxConcurrentBots < 1 || *req.MaxConcurrentBots > rules.MaxConfiguredConcurrentThread {
				return fmt.Errorf("%w: max_concurrent_bots must be between 1 and %d", domain.ErrInvalidRequest, rules.MaxConfiguredConcurrentThread)
			}
			current.MaxConcurrentBots = *req.MaxConcurrentBots
		}
		if current.DefaultAddressing == domain.DefaultAddressBot && current.DefaultBotID == "" {
			return fmt.Errorf("%w: default_bot_id is required when default_addressing is default_bot", domain.ErrInvalidRequest)
		}
		current.Version++
		current.UpdatedAt = s.now()
		upserted, err := s.Store.UpsertThreadSettings(ctx, current)
		if err != nil {
			return err
		}
		saved = upserted
		return nil
	})
	if err != nil {
		return domain.ThreadSettings{}, err
	}
	s.emit(EventChatSettingsUpdated, saved)
	return saved, nil
}

// ThreadSnapshot is the HTTP recovery snapshot for one project thread (spec 014 D4).
type ThreadSnapshot struct {
	GroupConversation domain.Conversation            `json:"group_conversation"`
	PrivateDMs        []domain.Conversation          `json:"private_dms,omitempty"`
	Settings          domain.ThreadSettings          `json:"settings"`
	LatestCompaction  *domain.CompactionCheckpoint   `json:"latest_compaction,omitempty"`
	Messages          []domain.Message               `json:"messages,omitempty"`
	PendingApprovals  []domainapprovals.ApprovalCard `json:"pending_approvals,omitempty"`
	DeferredTasks     []domainassistant.DeferredTask `json:"deferred_tasks,omitempty"`
	ActiveThreadBots  int                            `json:"active_thread_bots"`
	GlobalPause       GlobalPauseState               `json:"global_pause"`
}

// GetThreadSnapshot builds a durable + live snapshot of a project thread's
// group chat state without exposing Private DM message contents.
func (s *Service) GetThreadSnapshot(ctx context.Context, projectID, threadID string, messageLimit int) (ThreadSnapshot, error) {
	groupConv, err := s.OpenGroupChat(ctx, projectID, threadID)
	if err != nil {
		return ThreadSnapshot{}, err
	}
	allConvs, err := s.Store.ListThreadConversations(ctx, projectID, threadID)
	if err != nil {
		return ThreadSnapshot{}, err
	}
	var dms []domain.Conversation
	for _, c := range allConvs {
		if c.Mode == domain.ModeThreadDM {
			dms = append(dms, c)
		}
	}
	settings, err := s.GetThreadSettings(ctx, projectID, threadID)
	if err != nil {
		return ThreadSnapshot{}, err
	}
	msgs, err := s.Store.ListRecentMessages(ctx, groupConv.ID, messageLimit)
	if err != nil {
		return ThreadSnapshot{}, err
	}
	var latestCP *domain.CompactionCheckpoint
	if cp, found, err := s.Store.LatestCompaction(ctx, groupConv.ID); err != nil {
		return ThreadSnapshot{}, err
	} else if found {
		latestCP = &cp
	}
	threadActive, _, _ := s.runtime().Counts(projectID, threadID)
	var pendingApprovals []domainapprovals.ApprovalCard
	if s.ApprovalsStore != nil {
		pendingApprovals, _ = s.ApprovalsStore.ListApprovals(ctx, domainapprovals.ApprovalFilter{
			ProjectID: projectID,
			ThreadID:  threadID,
			Statuses:  []domainapprovals.Status{domainapprovals.StatusPending, domainapprovals.StatusExecuting},
			Limit:     50,
		})
	}
	var deferredTasks []domainassistant.DeferredTask
	if s.DeferredStore != nil {
		deferredTasks, _ = s.DeferredStore.ListDeferredTasks(ctx, domainassistant.DeferredTaskFilter{
			ProjectID: projectID,
			ThreadID:  threadID,
			Statuses:  []domainassistant.TaskStatus{domainassistant.StatusPending, domainassistant.StatusWaitingResume, domainassistant.StatusRunning},
			Limit:     50,
		})
	}
	return ThreadSnapshot{
		GroupConversation: groupConv,
		PrivateDMs:        dms,
		Settings:          settings,
		LatestCompaction:  latestCP,
		Messages:          msgs,
		PendingApprovals:  pendingApprovals,
		DeferredTasks:     deferredTasks,
		ActiveThreadBots:  threadActive,
		GlobalPause:       s.runtime().GlobalState(),
	}, nil
}

// PublishApprovalCard opens the thread's group chat and appends a durable
// system card notice for a created or resolved 1-click approval card.
func (s *Service) PublishApprovalCard(ctx context.Context, projectID, threadID, conversationID, content string) (string, string, error) {
	if conversationID == "" {
		conv, err := s.OpenGroupChat(ctx, projectID, threadID)
		if err != nil {
			return "", "", err
		}
		conversationID = conv.ID
	}
	msg, err := s.appendSystemMessage(ctx, conversationID, content)
	if err != nil {
		return "", "", err
	}
	return conversationID, msg.ID, nil
}

// PauseThread pauses a thread's bot routing/hops and optionally cancels active turns.
func (s *Service) PauseThread(ctx context.Context, projectID, threadID, reason string, cancelActive bool) (domain.ThreadSettings, int, error) {
	if s.Store == nil {
		return domain.ThreadSettings{}, 0, fmt.Errorf("%w: chat store is not configured", domain.ErrInvalidRequest)
	}
	var saved domain.ThreadSettings
	err := s.runtime().WithThreadSettingsLock(projectID, threadID, func() error {
		st, err := s.GetThreadSettings(ctx, projectID, threadID)
		if err != nil {
			return err
		}
		now := s.now()
		st.Paused = true
		st.PauseReason = strings.TrimSpace(reason)
		if st.PauseReason == "" {
			st.PauseReason = "paused by user"
		}
		st.PausedAt = &now
		st.Version++
		st.UpdatedAt = now
		upserted, err := s.Store.UpsertThreadSettings(ctx, st)
		if err != nil {
			return err
		}
		saved = upserted
		return nil
	})
	if err != nil {
		return domain.ThreadSettings{}, 0, err
	}
	canceled := 0
	if cancelActive {
		canceled = s.runtime().CancelThread(projectID, threadID)
		if steerable, ok := s.Executor.(SteerableBotExecutor); ok {
			steerable.EvictThreadSessions(projectID, BaseThreadID(threadID))
		}
	}
	s.emit(EventChatThreadPaused, map[string]any{
		"project_id":      saved.ProjectID,
		"thread_id":       saved.ThreadID,
		"reason":          saved.PauseReason,
		"canceled_turns":  canceled,
		"consecutive_hop": saved.ConsecutiveBotHops,
	})
	return saved, canceled, nil
}

// ResumeThread clears a thread's paused state and resets ConsecutiveBotHops to 0.
func (s *Service) ResumeThread(ctx context.Context, projectID, threadID string) (domain.ThreadSettings, error) {
	if s.Store == nil {
		return domain.ThreadSettings{}, fmt.Errorf("%w: chat store is not configured", domain.ErrInvalidRequest)
	}
	var saved domain.ThreadSettings
	err := s.runtime().WithThreadSettingsLock(projectID, threadID, func() error {
		st, err := s.GetThreadSettings(ctx, projectID, threadID)
		if err != nil {
			return err
		}
		st.Paused = false
		st.PauseReason = ""
		st.PausedAt = nil
		st.ConsecutiveBotHops = 0
		st.Version++
		st.UpdatedAt = s.now()
		upserted, err := s.Store.UpsertThreadSettings(ctx, st)
		if err != nil {
			return err
		}
		saved = upserted
		return nil
	})
	if err != nil {
		return domain.ThreadSettings{}, err
	}
	s.emit(EventChatThreadResumed, map[string]any{
		"project_id": saved.ProjectID,
		"thread_id":  saved.ThreadID,
	})
	if s.OnThreadResumed != nil {
		s.OnThreadResumed(ctx, saved.ProjectID, saved.ThreadID)
	}
	return saved, nil
}

// PauseGlobal activates daemon-wide pause and cancels active turns when cancelActive is true.
func (s *Service) PauseGlobal(reason string, cancelActive bool) (GlobalPauseState, int) {
	if strings.TrimSpace(reason) == "" {
		reason = "global pause activated by user"
	}
	canceled := s.runtime().SetGlobalPaused(true, reason, cancelActive, s.now())
	if cancelActive {
		if steerable, ok := s.Executor.(SteerableBotExecutor); ok {
			steerable.EvictAllSessions()
		}
	}
	state := s.runtime().GlobalState()
	s.emit(EventChatGlobalPaused, map[string]any{
		"reason":         state.Reason,
		"canceled_turns": canceled,
	})
	return state, canceled
}

// ResumeGlobal clears daemon-wide pause.
func (s *Service) ResumeGlobal() GlobalPauseState {
	s.runtime().SetGlobalPaused(false, "", false, s.now())
	state := s.runtime().GlobalState()
	s.emit(EventChatGlobalResumed, state)
	if s.OnGlobalResumed != nil {
		s.OnGlobalResumed(context.Background())
	}
	return state
}

// UploadAttachmentRequest uploads one file or image attachment into a conversation.
type UploadAttachmentRequest struct {
	ConversationID string
	FileName       string
	MediaType      string
	Data           []byte
}

// UploadAttachment validates size/kind bounds, writes the bounded blob safely
// to local storage, and records attachment metadata in Turso.
func (s *Service) UploadAttachment(ctx context.Context, req UploadAttachmentRequest) (domain.Attachment, error) {
	conv, err := s.GetConversation(ctx, req.ConversationID)
	if err != nil {
		return domain.Attachment{}, err
	}
	if s.Blobs == nil {
		return domain.Attachment{}, fmt.Errorf("%w: attachment blob store is not configured", domain.ErrInvalidRequest)
	}
	fileName := strings.TrimSpace(req.FileName)
	if fileName == "" {
		return domain.Attachment{}, fmt.Errorf("%w: file_name is required", domain.ErrInvalidRequest)
	}
	mediaType := strings.TrimSpace(req.MediaType)
	kind := rules.ClassifyMediaType(mediaType, fileName)
	if mediaType == "" {
		switch kind {
		case domain.AttachmentImage:
			mediaType = "image/png"
		case domain.AttachmentText:
			mediaType = "text/plain"
		default:
			mediaType = "application/octet-stream"
		}
	}

	attID, err := s.newID("att")
	if err != nil {
		return domain.Attachment{}, err
	}

	// Evaluate size bounds before writing bytes to disk.
	preCheck := rules.DecideAttachmentDelivery(rules.AttachmentDeliveryFacts{
		Attachments: []rules.AttachmentFact{{
			ID:        attID,
			FileName:  fileName,
			MediaType: mediaType,
			SizeBytes: int64(len(req.Data)),
			Kind:      kind,
			URI:       "file:///pending",
		}},
		ImageSupport:         provider.SupportSupported,
		ArtifactRefSupported: true,
	})
	switch preCheck.Kind {
	case rules.AttachmentRejectedTooLarge:
		return domain.Attachment{}, fmt.Errorf("%w: %s", domain.ErrAttachmentTooLarge, preCheck.UserFeedback)
	case rules.AttachmentRejectedInvalid:
		return domain.Attachment{}, fmt.Errorf("%w: %s", domain.ErrInvalidRequest, preCheck.Reason)
	}

	blob, err := s.Blobs.Save(ctx, attID, fileName, req.Data)
	if err != nil {
		return domain.Attachment{}, err
	}
	att, err := s.Store.CreateAttachment(ctx, domain.Attachment{
		ID:             attID,
		ConversationID: conv.ID,
		FileName:       fileName,
		MediaType:      mediaType,
		Kind:           kind,
		SizeBytes:      blob.SizeBytes,
		ContentHash:    blob.ContentHash,
		StorageURI:     blob.StorageURI,
		CreatedAt:      s.now(),
	})
	if err != nil {
		_ = s.Blobs.Delete(context.Background(), blob.StorageURI)
		return domain.Attachment{}, err
	}
	return att, nil
}

// ReadAttachment returns one attachment's metadata and bounded payload bytes.
func (s *Service) ReadAttachment(ctx context.Context, attachmentID string) (domain.Attachment, []byte, error) {
	if s.Store == nil || s.Blobs == nil {
		return domain.Attachment{}, nil, fmt.Errorf("%w: attachment storage is not configured", domain.ErrInvalidRequest)
	}
	att, found, err := s.Store.GetAttachment(ctx, attachmentID)
	if err != nil {
		return domain.Attachment{}, nil, err
	}
	if !found {
		return domain.Attachment{}, nil, fmt.Errorf("%w: attachment %q", domain.ErrNotFound, attachmentID)
	}
	limit := int64(domain.DefaultMaxFileBytes)
	if att.Kind == domain.AttachmentImage {
		limit = domain.DefaultMaxImageBytes
	}
	data, err := s.Blobs.Read(ctx, att.StorageURI, limit)
	if err != nil {
		return domain.Attachment{}, nil, err
	}
	return att, data, nil
}

// SlashPaletteRequest queries the `/` slash-command autocomplete palette.
type SlashPaletteRequest struct {
	Mode      domain.ConversationMode
	ProjectID string
	RepoRoot  string
	Prefix    string
}

// ListSlashCommands builds the sorted autocomplete palette merging built-in
// commands, active SKILL.md skills, and MCP tool shortcuts.
func (s *Service) ListSlashCommands(ctx context.Context, req SlashPaletteRequest) ([]domain.SlashCommandItem, error) {
	mode := req.Mode
	if mode == "" {
		mode = domain.ModeGroup
	}
	if !rules.ValidConversationMode(mode) {
		return nil, fmt.Errorf("%w: invalid conversation mode %q", domain.ErrInvalidRequest, mode)
	}
	skillFacts, err := s.loadSlashSkillFacts(ctx, mode, req.ProjectID, req.RepoRoot)
	if err != nil {
		return nil, err
	}
	return rules.BuildSlashPalette(mode, skillFacts, s.AvailableMCPTools, req.Prefix), nil
}

func (s *Service) loadSlashSkillFacts(ctx context.Context, mode domain.ConversationMode, projectID, repoRoot string) ([]rules.SlashSkillFact, error) {
	if s.Bots == nil {
		return nil, nil
	}
	ref := appbots.ProjectRef{}
	if mode != domain.ModeGlobalHome {
		ref = appbots.ProjectRef{ProjectID: strings.TrimSpace(projectID), RepoRoot: strings.TrimSpace(repoRoot)}
	}
	skills, err := s.Bots.ListSkills(ctx, ref)
	if err != nil {
		return nil, err
	}
	out := make([]rules.SlashSkillFact, 0, len(skills))
	for _, sk := range skills {
		out = append(out, rules.SlashSkillFact{
			SkillID:      sk.ID,
			SlashCommand: sk.SlashCommand,
			Name:         sk.Name,
			Description:  sk.Description,
		})
	}
	return out, nil
}

// CompactRequest triggers durable `/compact` context compression for a conversation
// or a targeted single-agent compaction when TargetBotID is set in a group chat.
type CompactRequest struct {
	ConversationID string
	KeepRecent     int
	Explicit       bool
	// TargetBotID optionally scopes compaction to a single bot's warm session
	// and context window (useful in multi-agent group chats).
	TargetBotID bots.BotID
	// SummaryBotID optionally names a bot whose harness produces the summary;
	// if empty or unmapped/unavailable, deterministic extractive compaction runs.
	SummaryBotID   bots.BotID
	WorkspaceDir   string
	Announce       bool
	AutoTriggered  bool
	TriggerPercent float64
	TriggerUsed    int64
	TriggerLimit   int64
}

// CompactResult reports the outcome of CompactConversation.
type CompactResult struct {
	Decision     domain.CompactionDecision    `json:"decision"`
	Checkpoint   *domain.CompactionCheckpoint `json:"checkpoint,omitempty"`
	TargetBotID  bots.BotID                   `json:"target_bot_id,omitempty"`
	BeforeTokens int64                        `json:"before_tokens,omitempty"`
	AfterTokens  int64                        `json:"after_tokens,omitempty"`
}

// CompactConversation creates a durable CompactionCheckpoint over older messages
// while keeping full message history intact in Turso. When TargetBotID is set
// in a group conversation, only that bot's warm session and context are compacted.
func (s *Service) CompactConversation(ctx context.Context, req CompactRequest) (CompactResult, error) {
	conv, err := s.GetConversation(ctx, req.ConversationID)
	if err != nil {
		return CompactResult{}, err
	}
	if req.TargetBotID != "" {
		return s.compactBotContext(ctx, conv, req.TargetBotID, req)
	}

	latestSeq, err := s.Store.LatestMessageSequence(ctx, conv.ID)
	if err != nil {
		return CompactResult{}, err
	}
	var prevCP *domain.CompactionCheckpoint
	var latestCompacted int64
	if cp, found, err := s.Store.LatestCompaction(ctx, conv.ID); err != nil {
		return CompactResult{}, err
	} else if found {
		prevCP = &cp
		latestCompacted = cp.ThroughSequence
	}

	decision := rules.DecideCompaction(rules.CompactionFacts{
		LatestCompactedSequence: latestCompacted,
		LatestMessageSequence:   latestSeq,
		KeepRecent:              req.KeepRecent,
		Explicit:                req.Explicit || req.AutoTriggered,
	})
	switch decision.Kind {
	case rules.CompactInvalidFacts:
		return CompactResult{Decision: decision}, fmt.Errorf("%w: %s", domain.ErrInvalidRequest, decision.Reason)
	case rules.CompactNoOp:
		// If the user explicitly triggered compaction (or auto-compact fired on
		// a long single-turn warm session), still evict warm sessions so the
		// provider's internal context window actually shrinks.
		if req.Explicit || req.AutoTriggered {
			if steerable, ok := s.Executor.(SteerableBotExecutor); ok {
				steerable.EvictConversationSessions(conv.ID)
			}
			s.resetConversationContextUsage(conv.ID, -1, false)
			if req.Announce {
				notice := decision.Reason
				if req.AutoTriggered && req.TriggerPercent > 0 {
					notice = fmt.Sprintf("Auto-compacted warm session at %.0f%% (%s/%s tokens)", req.TriggerPercent, formatCompactTokens(req.TriggerUsed), formatCompactTokens(req.TriggerLimit))
				}
				_, _ = s.appendSystemMessage(ctx, conv.ID, notice)
			}
		}
		return CompactResult{Decision: decision}, nil
	}

	msgs, err := s.Store.ListMessages(ctx, conv.ID, decision.FromSequence-1, int(decision.ThroughSequence-decision.FromSequence+1)+16)
	if err != nil {
		return CompactResult{}, err
	}
	window := make([]domain.Message, 0, len(msgs))
	for _, m := range msgs {
		if m.Sequence >= decision.FromSequence && m.Sequence <= decision.ThroughSequence {
			window = append(window, m)
		}
	}

	strategy := "extractive"
	summaryBotID := ""
	summary := domain.BuildExtractiveCompactionSummary(prevCP, window, domain.MaxSummaryBytes)

	// If a summarizer bot and executor are available, attempt a bounded bot-generated
	// summary (capped at 12s so /compact never hangs; falls back cleanly to extractive).
	if s.Executor != nil && s.Bots != nil {
		candidateBotID := req.SummaryBotID
		if candidateBotID == "" && conv.DMBotID != "" {
			candidateBotID = conv.DMBotID
		}
		if candidateBotID != "" {
			ref := appbots.ProjectRef{}
			if conv.Mode != domain.ModeGlobalHome {
				ref = appbots.ProjectRef{ProjectID: conv.ProjectID, RepoRoot: req.WorkspaceDir}
			}
			if botProfile, berr := s.Bots.GetBot(ctx, string(candidateBotID), ref); berr == nil && botProfile.Enabled && botProfile.Mapping.Kind == bots.MappingResolved {
				effectiveProfile := s.applyConversationModelOverride(conv, botProfile)
				ws, _ := s.resolveWorkspace(ctx, conv.ProjectID, req.WorkspaceDir)
				scopeKind := domainmcp.ScopeProjectThread
				if conv.Mode == domain.ModeGlobalHome || conv.ProjectID == "__global__" {
					scopeKind = domainmcp.ScopeGlobalHome
				}
				prompt := buildCompactionPrompt(prevCP, window)
				sumCtx, sumCancel := context.WithTimeout(ctx, 12*time.Second)
				turnRes, terr := s.Executor.RunBotTurn(sumCtx, BotTurnRequest{
					Conversation:   conv,
					Bot:            effectiveProfile,
					WorkspaceDir:   ws,
					ScopeKind:      scopeKind,
					DisablePooling: true,
					ReadOnly:       true,
					Unattended:     true,
					Prompt:         prompt,
					Parts:          []provider.InputPart{{Kind: provider.InputInstruction, Text: prompt}},
				})
				sumCancel()
				if terr == nil && strings.TrimSpace(turnRes.ReplyText) != "" {
					strategy = "bot_summary"
					summaryBotID = string(effectiveProfile.ID)
					summary = strings.TrimSpace(turnRes.ReplyText)
				}
			}
		}
	}

	red := s.redactor()
	redRes := red.Redact(summary)
	boundedSummary := strings.TrimSpace(domain.TruncateUTF8Bytes(redRes.Text, domain.MaxSummaryBytes))
	cpID, err := s.newID("cmp")
	if err != nil {
		return CompactResult{}, err
	}
	cp, err := s.Store.AppendCompaction(ctx, domain.CompactionCheckpoint{
		ID:                     cpID,
		ConversationID:         conv.ID,
		FromSequence:           decision.FromSequence,
		ThroughSequence:        decision.ThroughSequence,
		Summary:                boundedSummary,
		Strategy:               strategy,
		SummaryBotID:           summaryBotID,
		RedactionPolicyVersion: redRes.PolicyVersion,
		CreatedAt:              s.now(),
	})
	if err != nil {
		return CompactResult{}, err
	}
	s.emit(EventChatCompacted, cp)
	if steerable, ok := s.Executor.(SteerableBotExecutor); ok {
		steerable.EvictConversationSessions(conv.ID)
	}

	remainingMsgs, _ := s.Store.ListMessages(ctx, conv.ID, cp.ThroughSequence, 200)
	afterTokens := domain.EstimateConversationTokens(&cp, remainingMsgs)
	s.resetConversationContextUsage(conv.ID, afterTokens, true)

	if req.Announce {
		notice := fmt.Sprintf(
			"Compacted messages %d..%d (%s) — context now ~%s tokens. Full history remains preserved.",
			cp.FromSequence,
			cp.ThroughSequence,
			cp.Strategy,
			formatCompactTokens(afterTokens),
		)
		if req.AutoTriggered && req.TriggerPercent > 0 {
			notice = fmt.Sprintf(
				"Auto-compacted messages %d..%d at %.0f%% (%s/%s) — context now ~%s tokens.",
				cp.FromSequence,
				cp.ThroughSequence,
				req.TriggerPercent,
				formatCompactTokens(req.TriggerUsed),
				formatCompactTokens(req.TriggerLimit),
				formatCompactTokens(afterTokens),
			)
		}
		_, _ = s.appendSystemMessage(ctx, conv.ID, notice)
	}

	return CompactResult{
		Decision:    decision,
		Checkpoint:  &cp,
		AfterTokens: afterTokens,
	}, nil
}

func buildCompactionPrompt(prev *domain.CompactionCheckpoint, msgs []domain.Message) string {
	var b strings.Builder
	b.WriteString("Produce a concise, factual compaction summary of the following conversation window, preserving key decisions, constraints, file paths, and open questions.\n\n")
	if prev != nil && strings.TrimSpace(prev.Summary) != "" {
		b.WriteString("Previous summary:\n")
		b.WriteString(strings.TrimSpace(prev.Summary))
		b.WriteString("\n\n")
	}
	b.WriteString("Messages to compact:\n")
	for _, m := range msgs {
		fmt.Fprintf(&b, "[#%d %s:%s]: %s\n", m.Sequence, m.AuthorKind, m.AuthorID, strings.TrimSpace(m.Content))
	}
	return b.String()
}

// MessageOrigin identifies who initiated a chat message so automated triggers
// (automations, schedules, watchers, assistant pings) never reset human loop guards.
type MessageOrigin string

const (
	OriginHuman      MessageOrigin = "human"
	OriginAutomation MessageOrigin = "automation"
	OriginSchedule   MessageOrigin = "schedule"
	OriginWatcher    MessageOrigin = "watcher"
	OriginAssistant  MessageOrigin = "assistant"
	// OriginPlugin is a request of a plugin. The user is there to answer approvals.
	OriginPlugin MessageOrigin = "plugin"
)

// Unattended reports whether no human waits for the turns that o starts.
func (o MessageOrigin) Unattended() bool {
	return o == OriginAutomation || o == OriginSchedule || o == OriginWatcher
}

// callsNamedBots reports whether bots that an answer names start too. A plugin
// starts one agent at a time, because each start counts for its limit.
func (o MessageOrigin) callsNamedBots() bool { return o != OriginPlugin }

// SendMessageRequest posts a message (with optional attachments or `/`
// slash command) to a group chat, Thread Private DM, or Global Bot Home Chat.
type SendMessageRequest struct {
	ConversationID  string
	AuthorID        string
	Origin          MessageOrigin
	ChainDepth      int
	Content         string
	ExplicitTargets []string
	AttachmentIDs   []string
	WorkspaceDir    string
	Async           bool
	OnEvent         func(botID bots.BotID, ev provider.ProviderEvent)
	// Until ends the turns of an Async request with it, also those that still
	// wait. Without it nothing but a pause ends them.
	Until context.Context
}

// SendMessageResult returns the persisted user message, routing/slash/compaction
// outcomes, any bot replies (including bounded bot-to-bot follow-up hops), and
// whether the loop guard auto-paused the thread.
type SendMessageResult struct {
	Conversation    domain.Conversation           `json:"conversation"`
	UserMessage     *domain.Message               `json:"user_message,omitempty"`
	SystemMessage   *domain.Message               `json:"system_message,omitempty"`
	SlashDecision   domain.SlashCommandDecision   `json:"slash_decision"`
	RoutingDecision domain.MessageRoutingDecision `json:"routing_decision"`
	BotMessages     []domain.Message              `json:"bot_messages,omitempty"`
	Compaction      *CompactResult                `json:"compaction,omitempty"`
	ThreadAutoPause bool                          `json:"thread_auto_paused,omitempty"`
	PauseReason     string                        `json:"pause_reason,omitempty"`
}

// SendMessage executes the full human chat turn procedure:
// load conversation -> evaluate `/` slash command -> redact & load attachments ->
// DecideMessageRouting -> DecideAttachmentDelivery per target bot -> persist
// message & reset hop counter -> run target bot turns within concurrency limits ->
// process any bot-to-bot @mention hops under DecideBotHop with auto-pause on limit.
func (s *Service) SendMessage(ctx context.Context, req SendMessageRequest) (SendMessageResult, error) {
	conv, err := s.GetConversation(ctx, req.ConversationID)
	if err != nil {
		return SendMessageResult{}, err
	}
	rawContent := strings.TrimSpace(req.Content)
	if rawContent == "" && len(req.AttachmentIDs) == 0 {
		return SendMessageResult{}, fmt.Errorf("%w: message content or attachment_ids is required", domain.ErrInvalidRequest)
	}
	if len(rawContent) > domain.MaxMessageContentBytes {
		return SendMessageResult{}, fmt.Errorf("%w: message content exceeds %d bytes", domain.ErrInvalidRequest, domain.MaxMessageContentBytes)
	}
	authorID := strings.TrimSpace(req.AuthorID)
	if authorID == "" {
		authorID = "human"
	}

	wsDir, err := s.resolveWorkspace(ctx, conv.ProjectID, req.WorkspaceDir)
	if err != nil {
		return SendMessageResult{}, err
	}

	// Step 1: Slash command evaluation (runs before pause gate so /resume, /stop, /compact work cleanly).
	skillFacts, err := s.loadSlashSkillFacts(ctx, conv.Mode, conv.ProjectID, wsDir)
	if err != nil {
		return SendMessageResult{}, err
	}
	slashDec := rules.DecideSlashCommand(rules.SlashCommandFacts{
		Mode:              conv.Mode,
		Input:             rawContent,
		Skills:            skillFacts,
		AvailableMCPTools: s.AvailableMCPTools,
	})
	res := SendMessageResult{
		Conversation:  conv,
		SlashDecision: slashDec,
	}

	var extraSkills []bots.SkillID
	effectiveText := rawContent
	switch slashDec.Kind {
	case rules.SlashUnknown:
		return res, fmt.Errorf("%w: %s", domain.ErrUnknownSlash, slashDec.Reason)
	case rules.SlashInvalidMode:
		return res, fmt.Errorf("%w: %s", domain.ErrInvalidRequest, slashDec.Reason)
	case rules.SlashExecuteBuiltin:
		return s.handleBuiltinSlashCommand(ctx, conv, wsDir, slashDec, res)
	case rules.SlashActivateSkill:
		extraSkills = append(extraSkills, slashDec.Item.SkillID)
		if slashDec.Args != "" {
			effectiveText = slashDec.Args
		}
	case rules.SlashInvokeMCPShortcut:
		if !slashDec.Item.Available {
			sysMsg, serr := s.appendSystemMessage(ctx, conv.ID, fmt.Sprintf("%s: %s", slashDec.Command, slashDec.Item.UnavailableMsg))
			if serr != nil {
				return res, serr
			}
			res.SystemMessage = &sysMsg
			return res, nil
		}
	}

	// Step 2: Gather routing & pause facts.
	var settings domain.ThreadSettings
	if conv.Mode != domain.ModeGlobalHome {
		settings, err = s.GetThreadSettings(ctx, conv.ProjectID, conv.ThreadID)
		if err != nil {
			return res, err
		}
	}
	botRef := appbots.ProjectRef{}
	if conv.Mode != domain.ModeGlobalHome {
		botRef = appbots.ProjectRef{ProjectID: conv.ProjectID, RepoRoot: wsDir}
	}
	botsByID, knownInfo, groupMembers, err := s.loadRoutingCatalog(ctx, botRef)
	if err != nil {
		return res, err
	}
	globalState := s.runtime().GlobalState()

	routingDec := rules.DecideMessageRouting(rules.MessageRoutingFacts{
		Mode:             conv.Mode,
		AuthorKind:       domain.AuthorHuman,
		DMTargetBotID:    conv.DMBotID,
		Text:             effectiveText,
		ExplicitTargets:  req.ExplicitTargets,
		DefaultMode:      settings.DefaultAddressing,
		DefaultBotID:     settings.DefaultBotID,
		ActiveThreadBots: settings.ActiveBots,
		KnownBots:        knownInfo,
		Groups:           groupMembers,
		ThreadPaused:     settings.Paused,
		GlobalPaused:     globalState.Paused,
	})
	res.RoutingDecision = routingDec

	switch routingDec.Kind {
	case rules.RoutingInvalidFacts:
		return res, fmt.Errorf("%w: %s", domain.ErrInvalidRequest, routingDec.Reason)
	case rules.RoutingBlockedPaused:
		return res, fmt.Errorf("%w: %s", domain.ErrPaused, routingDec.Reason)
	case rules.RoutingUnknownTarget:
		return res, fmt.Errorf("%w: %s", domain.ErrUnknownTarget, routingDec.Reason)
	}

	// Step 3: Load unbound attachments strictly owned by conv.ID and validate bounds + per-target capability.
	attachments, err := s.loadOwnedAttachments(ctx, conv.ID, req.AttachmentIDs)
	if err != nil {
		return res, err
	}
	deliveryPlans := make(map[bots.BotID]domain.AttachmentDeliveryDecision, len(routingDec.Targets))
	if len(attachments) > 0 {
		// Always validate count and aggregate size bounds even when RoutingNoTargets.
		if len(routingDec.Targets) == 0 {
			sizeCheck := s.evaluateAttachmentsForBot(attachments, HarnessCapabilityInfo{
				HarnessID:            "none",
				ImageSupport:         provider.SupportSupported,
				ArtifactRefSupported: true,
			})
			switch sizeCheck.Kind {
			case rules.AttachmentRejectedTooLarge:
				return res, fmt.Errorf("%w: %s", domain.ErrAttachmentTooLarge, sizeCheck.UserFeedback)
			case rules.AttachmentRejectedInvalid:
				return res, fmt.Errorf("%w: %s", domain.ErrInvalidRequest, sizeCheck.Reason)
			}
		}
		for _, targetID := range routingDec.Targets {
			botProfile := s.applyConversationModelOverride(conv, botsByID[targetID])
			capInfo := s.capInspector().InspectBotCapabilities(ctx, botProfile)
			planDec := s.evaluateAttachmentsForBot(attachments, capInfo)
			switch planDec.Kind {
			case rules.AttachmentRejectedTooLarge:
				return res, fmt.Errorf("%w: %s", domain.ErrAttachmentTooLarge, planDec.UserFeedback)
			case rules.AttachmentRejectedUnsupportedImage:
				return res, fmt.Errorf("%w: %s", domain.ErrUnsupportedImage, planDec.UserFeedback)
			case rules.AttachmentRejectedUnsupportedFile:
				return res, fmt.Errorf("%w: %s", domain.ErrUnsupportedFile, planDec.UserFeedback)
			case rules.AttachmentRejectedInvalid:
				return res, fmt.Errorf("%w: %s", domain.ErrInvalidRequest, planDec.Reason)
			}
			deliveryPlans[targetID] = planDec
		}
	}

	// Step 4: Persist redacted message. Only genuine human messages reset
	// ConsecutiveBotHops; automated origins preserve loop guards (C5).
	isAutomatedOrigin := req.Origin != "" && req.Origin != OriginHuman
	msgAuthorKind := domain.AuthorHuman
	if isAutomatedOrigin {
		msgAuthorKind = domain.AuthorSystem
	}
	red := s.redactor()
	redContent := red.Redact(rawContent)
	msgID, err := s.newID("msg")
	if err != nil {
		return res, err
	}
	userMsg, err := s.Store.AppendMessage(ctx, domain.Message{
		ID:                     msgID,
		ConversationID:         conv.ID,
		AuthorKind:             msgAuthorKind,
		AuthorID:               authorID,
		Content:                redContent.Text,
		Mentions:               rules.ParseMentions(effectiveText),
		TargetBots:             routingDec.Targets,
		SlashCommand:           slashDec.Command,
		HopDepth:               req.ChainDepth,
		RedactionPolicyVersion: redContent.PolicyVersion,
		CreatedAt:              s.now(),
	}, req.AttachmentIDs)
	if err != nil {
		return res, err
	}
	res.UserMessage = &userMsg
	s.emit(EventChatMessageCreated, userMsg)

	if conv.Mode == domain.ModeGroup {
		chainKey := conv.ProjectID + "\x00" + conv.ThreadID
		st := s.turnStateStore()
		_ = lockscope.WithMutexLock(&st.mu, func() error {
			if st.threadChainDepth == nil {
				st.threadChainDepth = make(map[string]int)
			}
			if !isAutomatedOrigin {
				st.threadChainDepth[chainKey] = 0
			} else if req.ChainDepth > 0 {
				st.threadChainDepth[chainKey] = req.ChainDepth
			}
			return nil
		})
	}

	if conv.Mode == domain.ModeGroup && !isAutomatedOrigin {
		_ = s.runtime().WithThreadSettingsLock(conv.ProjectID, conv.ThreadID, func() error {
			latest, gerr := s.GetThreadSettings(ctx, conv.ProjectID, conv.ThreadID)
			if gerr != nil || latest.ConsecutiveBotHops == 0 {
				return gerr
			}
			latest.ConsecutiveBotHops = 0
			latest.Version++
			latest.UpdatedAt = s.now()
			updated, uerr := s.Store.UpsertThreadSettings(ctx, latest)
			if uerr == nil {
				settings = updated
			}
			return uerr
		})
	}

	if routingDec.Kind != rules.RoutingDeliver || s.Executor == nil {
		return res, nil
	}

	if req.Async {
		until := req.Until
		if until == nil {
			until = context.WithoutCancel(ctx)
		}
		bgCtx, cancel := context.WithTimeout(until, 30*time.Minute)
		go func() {
			defer cancel()
			defer func() {
				if rec := recover(); rec != nil {
					slog.Error("panic in async chat dispatch", "conversation_id", conv.ID, "panic", rec)
				}
			}()
			botReplies, dErr := s.dispatchTargetBots(bgCtx, conv, wsDir, settings, botsByID, routingDec.Targets, userMsg, attachments, deliveryPlans, extraSkills, req.ChainDepth, req.Origin.Unattended(), req.OnEvent)
			if dErr != nil {
				slog.Warn("async bot turn dispatch finished with error", "conversation_id", conv.ID, "error", dErr)
			}
			if len(botReplies) == 0 || conv.Mode != domain.ModeGroup || !req.Origin.callsNamedBots() {
				return
			}
			_, _, _, _, hopErr := s.processBotReplyMentionHops(bgCtx, conv, wsDir, botReplies, botsByID, knownInfo, groupMembers, req.Origin.Unattended(), req.OnEvent)
			if hopErr != nil {
				slog.Warn("async mention hops finished with error", "conversation_id", conv.ID, "error", hopErr)
			}
		}()
		return res, nil
	}

	// Step 5: Execute targeted bot turns bounded by per-thread & global concurrency limits.
	botReplies, dispatchErr := s.dispatchTargetBots(ctx, conv, wsDir, settings, botsByID, routingDec.Targets, userMsg, attachments, deliveryPlans, extraSkills, req.ChainDepth, req.Origin.Unattended(), req.OnEvent)
	res.BotMessages = append(res.BotMessages, botReplies...)

	// Step 6: In group chat, process explicit @bot/@group mentions in successful bot
	// replies even if a sibling bot failed, through DecideBotHop (shared consecutive
	// hop limit, default 6 -> auto-pause).
	var hopErr error
	if conv.Mode == domain.ModeGroup && len(botReplies) > 0 && req.Origin.callsNamedBots() {
		var hopReplies []domain.Message
		var autoPaused bool
		var pauseReason string
		var pauseMsg *domain.Message
		hopReplies, autoPaused, pauseReason, pauseMsg, hopErr = s.processBotReplyMentionHops(ctx, conv, wsDir, botReplies, botsByID, knownInfo, groupMembers, req.Origin.Unattended(), req.OnEvent)
		res.BotMessages = append(res.BotMessages, hopReplies...)
		res.ThreadAutoPause = autoPaused
		res.PauseReason = pauseReason
		if pauseMsg != nil {
			res.SystemMessage = pauseMsg
		}
	}

	if combined := errors.Join(dispatchErr, hopErr); combined != nil {
		return res, combined
	}

	return res, nil
}

// AskBot implements mcptools.BotMessenger for `conduit_ask_bot` (CON-6).
// Enforces DecideBotHop (hop limit -> auto-pause, concurrency bounds, DM/self
// prohibition), records the visible bot-to-bot question in group chat, runs the
// target bot turn, records its visible reply, and returns AskBotResult.
func (s *Service) AskBot(ctx context.Context, req mcptools.AskBotRequest) (mcptools.AskBotResult, error) {
	pid := strings.TrimSpace(req.ProjectID)
	tid := strings.TrimSpace(req.ThreadID)
	fromID, okFrom := botsrules.NormalizeBotID(req.FromBotID)
	targetID, okTarget := botsrules.NormalizeBotID(req.TargetBot)
	question := strings.TrimSpace(req.Question)
	if pid == "" || tid == "" || !okFrom || !okTarget || question == "" {
		return mcptools.AskBotResult{}, fmt.Errorf("%w: project_id, thread_id, from_bot_id, target_bot, and question are required", domain.ErrInvalidRequest)
	}

	if s.Store == nil || s.Bots == nil {
		return mcptools.AskBotResult{}, fmt.Errorf("%w: chat store and bot catalog are required for AskBot", domain.ErrInvalidRequest)
	}
	conv, err := s.OpenGroupChat(ctx, pid, tid)
	if err != nil {
		return mcptools.AskBotResult{}, err
	}
	wsDir, err := s.resolveWorkspace(ctx, pid, "")
	if err != nil {
		return mcptools.AskBotResult{}, err
	}

	targetProfile, err := s.Bots.GetBot(ctx, string(targetID), appbots.ProjectRef{ProjectID: pid, RepoRoot: wsDir})
	if err != nil {
		return mcptools.AskBotResult{}, err
	}
	if !targetProfile.Enabled {
		return mcptools.AskBotResult{Status: "target_disabled"}, nil
	}

	// Atomically read ThreadSettings, evaluate DecideBotHop, reserve a
	// non-blocking concurrency slot, and persist the incremented hop count
	// (or auto-pause on hop limit) under the per-thread settings lock.
	var (
		hopDec     domain.BotHopDecision
		runCtx     context.Context
		release    func()
		autoPaused bool
	)
	err = s.runtime().WithThreadSettingsLock(pid, tid, func() error {
		settings, serr := s.GetThreadSettings(ctx, pid, tid)
		if serr != nil {
			return serr
		}
		threadActive, globalActive, maxGlobal := s.runtime().Counts(pid, tid)
		globalState := s.runtime().GlobalState()
		hopDec = rules.DecideBotHop(rules.BotHopFacts{
			Mode:                   conv.Mode,
			Trigger:                domain.HopTriggerMCPAskBot,
			FromBotID:              fromID,
			TargetBotID:            targetID,
			CurrentConsecutiveHops: settings.ConsecutiveBotHops,
			MaxBotHops:             settings.MaxBotHops,
			ThreadPaused:           settings.Paused,
			GlobalPaused:           globalState.Paused,
			ThreadActiveBots:       threadActive,
			MaxConcurrentPerThread: settings.MaxConcurrentBots,
			GlobalActiveBots:       globalActive,
			MaxConcurrentGlobal:    maxGlobal,
		})
		switch hopDec.Kind {
		case rules.HopPauseLimitReached:
			now := s.now()
			settings.Paused = true
			settings.PauseReason = hopDec.Reason
			settings.PausedAt = &now
			settings.Version++
			settings.UpdatedAt = now
			if _, uerr := s.Store.UpsertThreadSettings(ctx, settings); uerr != nil {
				return uerr
			}
			autoPaused = true
			return nil
		case rules.HopBlockedPaused:
			return fmt.Errorf("%w: %s", domain.ErrPaused, hopDec.Reason)
		case rules.HopBlockedConcurrency:
			return fmt.Errorf("%w: %s", domain.ErrConcurrencyLimit, hopDec.Reason)
		case rules.HopDeniedSelf, rules.HopDeniedDM, rules.HopInvalidFacts:
			return fmt.Errorf("%w: %s", domain.ErrInvalidRequest, hopDec.Reason)
		}

		var aerr error
		runCtx, release, aerr = s.runtime().TryAcquireSlot(ctx, pid, tid, conv.ID, targetID, settings.MaxConcurrentBots, settings.Paused)
		if aerr != nil {
			return aerr
		}
		settings.ConsecutiveBotHops = hopDec.NextHopCount
		settings.Version++
		settings.UpdatedAt = s.now()
		if _, uerr := s.Store.UpsertThreadSettings(ctx, settings); uerr != nil {
			release()
			release = nil
			return uerr
		}
		return nil
	})
	if autoPaused {
		s.emit(EventChatThreadPaused, map[string]any{
			"project_id":      pid,
			"thread_id":       tid,
			"reason":          hopDec.Reason,
			"canceled_turns":  0,
			"consecutive_hop": hopDec.NextHopCount,
		})
		if _, serr := s.appendSystemMessage(ctx, conv.ID, fmt.Sprintf("Loop guard paused this thread: %s. Send /resume or click Resume to continue.", hopDec.Reason)); serr != nil {
			return mcptools.AskBotResult{Status: "paused_hop_limit", Reply: hopDec.Reason}, serr
		}
		return mcptools.AskBotResult{
			Status: "paused_hop_limit",
			Reply:  hopDec.Reason,
		}, nil
	}
	if err != nil {
		status := "blocked"
		switch {
		case errors.Is(err, domain.ErrPaused):
			status = "paused"
		case errors.Is(err, domain.ErrConcurrencyLimit):
			status = "concurrency_limit"
		case errors.Is(err, domain.ErrInvalidRequest):
			status = "denied"
		}
		return mcptools.AskBotResult{Status: status, Reply: err.Error()}, err
	}
	defer release()

	// Record visible bot-to-bot question in group chat.
	red := s.redactor()
	questionText := fmt.Sprintf("@%s %s", targetID, question)
	if summary := strings.TrimSpace(req.ContextSummary); summary != "" {
		questionText = fmt.Sprintf("@%s %s\n\nContext: %s", targetID, question, summary)
	}
	redQuestion := red.Redact(questionText)
	qID, err := s.newID("msg")
	if err != nil {
		return mcptools.AskBotResult{}, err
	}
	qMsg, err := s.Store.AppendMessage(ctx, domain.Message{
		ID:                     qID,
		ConversationID:         conv.ID,
		AuthorKind:             domain.AuthorBot,
		AuthorID:               string(fromID),
		Content:                redQuestion.Text,
		Mentions:               []string{string(targetID)},
		TargetBots:             []bots.BotID{targetID},
		HopDepth:               hopDec.NextHopCount,
		RedactionPolicyVersion: redQuestion.PolicyVersion,
		CreatedAt:              s.now(),
	}, nil)
	if err != nil {
		return mcptools.AskBotResult{}, err
	}
	s.emit(EventChatMessageCreated, qMsg)

	if s.Executor == nil {
		return mcptools.AskBotResult{
			MessageID: qMsg.ID,
			Status:    "queued",
		}, nil
	}

	replyMsg, err := s.executeSingleBotTurn(runCtx, conv, wsDir, targetProfile, qMsg, nil, domain.AttachmentDeliveryDecision{}, nil, hopDec.NextHopCount, 1, false, nil)
	if err != nil {
		return mcptools.AskBotResult{
			MessageID: qMsg.ID,
			Status:    "error",
		}, err
	}
	return mcptools.AskBotResult{
		MessageID: replyMsg.ID,
		Status:    "replied",
		Reply:     replyMsg.Content,
	}, nil
}

func (s *Service) handleBuiltinSlashCommand(
	ctx context.Context,
	conv domain.Conversation,
	wsDir string,
	slashDec domain.SlashCommandDecision,
	res SendMessageResult,
) (SendMessageResult, error) {
	switch slashDec.Command {
	case "/compact":
		targetBotID, keepRecent := parseCompactArgs(slashDec.Args)
		compRes, err := s.CompactConversation(ctx, CompactRequest{
			ConversationID: conv.ID,
			KeepRecent:     keepRecent,
			TargetBotID:    targetBotID,
			Explicit:       true,
			WorkspaceDir:   wsDir,
		})
		if err != nil {
			return res, err
		}
		res.Compaction = &compRes
		notice := compRes.Decision.Reason
		if compRes.TargetBotID != "" {
			notice = fmt.Sprintf("Compacted context for @%s (%s → %s tokens)", compRes.TargetBotID, formatCompactTokens(compRes.BeforeTokens), formatCompactTokens(compRes.AfterTokens))
		} else if compRes.Checkpoint != nil {
			notice = fmt.Sprintf("Compacted messages %d..%d (%s) — context now ~%s tokens. Full history remains preserved.", compRes.Checkpoint.FromSequence, compRes.Checkpoint.ThroughSequence, compRes.Checkpoint.Strategy, formatCompactTokens(compRes.AfterTokens))
		}
		sysMsg, serr := s.appendSystemMessage(ctx, conv.ID, notice)
		if serr != nil {
			return res, serr
		}
		res.SystemMessage = &sysMsg
		return res, nil

	case "/pause":
		reason := slashDec.Args
		if reason == "" {
			reason = "paused via /pause command"
		}
		_, _, err := s.PauseThread(ctx, conv.ProjectID, conv.ThreadID, reason, false)
		if err != nil {
			return res, err
		}
		sysMsg, serr := s.appendSystemMessage(ctx, conv.ID, fmt.Sprintf("Thread paused (%s). Use /resume to continue.", reason))
		if serr != nil {
			return res, serr
		}
		res.SystemMessage = &sysMsg
		return res, nil

	case "/stop":
		reason := slashDec.Args
		if reason == "" {
			reason = "stopped via /stop command"
		}
		var canceled int
		if conv.Mode == domain.ModeGlobalHome {
			canceled = s.runtime().CancelConversation(conv.ID)
		} else {
			var err error
			_, canceled, err = s.PauseThread(ctx, conv.ProjectID, conv.ThreadID, reason, true)
			if err != nil {
				return res, err
			}
		}
		sysMsg, serr := s.appendSystemMessage(ctx, conv.ID, fmt.Sprintf("Stopped %d active bot turn(s) (%s).", canceled, reason))
		if serr != nil {
			return res, serr
		}
		res.SystemMessage = &sysMsg
		return res, nil

	case "/resume":
		if _, err := s.ResumeThread(ctx, conv.ProjectID, conv.ThreadID); err != nil {
			return res, err
		}
		sysMsg, serr := s.appendSystemMessage(ctx, conv.ID, "Thread resumed; consecutive bot hop counter reset to 0.")
		if serr != nil {
			return res, serr
		}
		res.SystemMessage = &sysMsg
		return res, nil

	case "/audit-memory":
		if s.MemoryAudit == nil {
			sysMsg, serr := s.appendSystemMessage(ctx, conv.ID, "Memory audit trigger is not configured in this daemon instance.")
			if serr != nil {
				return res, serr
			}
			res.SystemMessage = &sysMsg
			return res, nil
		}
		summary, err := s.MemoryAudit.TriggerMemoryAudit(ctx, conv.ProjectID, wsDir)
		if err != nil {
			return res, err
		}
		sysMsg, serr := s.appendSystemMessage(ctx, conv.ID, summary)
		if serr != nil {
			return res, serr
		}
		res.SystemMessage = &sysMsg
		return res, nil

	case "/extract-memory":
		if s.MemoryDistill == nil {
			sysMsg, serr := s.appendSystemMessage(ctx, conv.ID, "Memory distillation is not configured in this daemon instance.")
			if serr != nil {
				return res, serr
			}
			res.SystemMessage = &sysMsg
			return res, nil
		}
		distilled, err := s.ExtractThreadMemories(ctx, ExtractThreadMemoriesRequest{
			ProjectID:      conv.ProjectID,
			ThreadID:       conv.ThreadID,
			ConversationID: conv.ID,
			Trigger:        "slash",
		})
		if err != nil {
			return res, err
		}
		sysMsg, serr := s.appendSystemMessage(ctx, conv.ID, distilled.Summary)
		if serr != nil {
			return res, serr
		}
		res.SystemMessage = &sysMsg
		return res, nil

	default:
		return res, fmt.Errorf("%w: unsupported built-in command %s", domain.ErrUnknownSlash, slashDec.Command)
	}
}

func (s *Service) dispatchTargetBots(
	ctx context.Context,
	conv domain.Conversation,
	wsDir string,
	settings domain.ThreadSettings,
	botsByID map[bots.BotID]bots.EffectiveBotProfile,
	targets []bots.BotID,
	triggerMsg domain.Message,
	attachments []domain.Attachment,
	plans map[bots.BotID]domain.AttachmentDeliveryDecision,
	extraSkills []bots.SkillID,
	hopDepth int,
	unattended bool,
	onEvent func(bots.BotID, provider.ProviderEvent),
) ([]domain.Message, error) {
	maxPerThread := settings.MaxConcurrentBots
	if maxPerThread <= 0 {
		maxPerThread = domain.DefaultMaxConcurrentThread
	}
	isPaused := func() bool {
		if conv.Mode == domain.ModeGlobalHome {
			return false
		}
		st, err := s.GetThreadSettings(ctx, conv.ProjectID, conv.ThreadID)
		return err == nil && st.Paused
	}

	parallelWriters := 0
	for _, targetID := range targets {
		bp := botsByID[targetID]
		if bp.WorkspaceWritable && bp.Role != domainmcp.RoleReviewer && bp.Role != domainmcp.RoleArchitect && bp.Role != domainmcp.RoleAssistant {
			parallelWriters++
		}
	}

	type outcome struct {
		msg domain.Message
		err error
	}
	results := make([]outcome, len(targets))
	var wg sync.WaitGroup
	for i, targetID := range targets {
		wg.Add(1)
		go func(idx int, bid bots.BotID) {
			defer wg.Done()
			effectiveBot := s.applyConversationModelOverride(conv, botsByID[bid])
			// If this bot already has an active steerable warm session in this
			// conversation, steer it mid-flight instead of queuing a duplicate turn.
			if hopDepth == 0 {
				if steerable, ok := s.Executor.(SteerableBotExecutor); ok {
					if steerParts, perr := s.buildTurnInputParts(ctx, triggerMsg.Content, attachments, plans[bid]); perr == nil && len(steerParts) > 0 {
						if steered, serr := steerable.TrySteerBotTurn(ctx, BotTurnRequest{
							Conversation: conv,
							Bot:          effectiveBot,
							WorkspaceDir: wsDir,
							Prompt:       triggerMsg.Content,
							Parts:        steerParts,
						}); errors.Is(serr, ErrSteerOutcomeUnknown) {
							_, _ = s.appendSystemMessage(
								context.WithoutCancel(ctx),
								conv.ID,
								fmt.Sprintf("@%s mid-turn steer had an uncertain delivery outcome; check its active reply before resending.", bid),
							)
							return
						} else if serr == nil && steered {
							s.emit(EventChatBotSteered, map[string]any{
								"conversation_id": conv.ID,
								"project_id":      conv.ProjectID,
								"thread_id":       conv.ThreadID,
								"bot_id":          bid,
								"message_id":      triggerMsg.ID,
							})
							return
						}
					}
				}
			}
			runCtx, release, err := s.runtime().WaitAcquireSlot(ctx, conv.ProjectID, conv.ThreadID, conv.ID, bid, maxPerThread, isPaused)
			if err != nil {
				s.emitTurnNeverBegan(conv, bid, triggerMsg, err)
				results[idx] = outcome{err: err}
				return
			}
			defer release()
			msg, err := s.executeSingleBotTurn(runCtx, conv, wsDir, effectiveBot, triggerMsg, attachments, plans[bid], extraSkills, hopDepth, parallelWriters, unattended, onEvent)
			results[idx] = outcome{msg: msg, err: err}
		}(i, targetID)
	}
	wg.Wait()

	var msgs []domain.Message
	var errs []error
	for _, o := range results {
		if o.err != nil {
			errs = append(errs, o.err)
			continue
		}
		if o.msg.ID != "" {
			msgs = append(msgs, o.msg)
		}
	}
	return msgs, errors.Join(errs...)
}

// emitTurnNeverBegan tells those who wait for a turn that it ended before it began.
func (s *Service) emitTurnNeverBegan(conv domain.Conversation, botID bots.BotID, trigger domain.Message, err error) {
	ended := map[string]any{
		"conversation_id": conv.ID,
		"bot_id":          botID,
		"status":          "canceled",
		"trigger_id":      trigger.ID,
	}
	if !errors.Is(err, context.Canceled) {
		ended["status"] = "failed"
		ended["error"] = s.redactor().Redact(err.Error()).Text
	}
	s.emit(EventChatBotTurnComplete, ended)
}

func (s *Service) executeSingleBotTurn(
	ctx context.Context,
	conv domain.Conversation,
	wsDir string,
	botProfile bots.EffectiveBotProfile,
	triggerMsg domain.Message,
	attachments []domain.Attachment,
	attachPlan domain.AttachmentDeliveryDecision,
	extraSkills []bots.SkillID,
	hopDepth int,
	parallelWriters int,
	unattended bool,
	onEvent func(bots.BotID, provider.ProviderEvent),
) (outMsg domain.Message, retErr error) {
	// Serialize concurrent turns for the exact same (conversation, bot) so a
	// second follow-up, hop, or automation never kills an in-flight turn (C1).
	releaseTurnLock, lockErr := s.acquireBotTurnLock(ctx, conv.ID, botProfile.ID)
	if lockErr != nil {
		s.emitTurnNeverBegan(conv, botProfile.ID, triggerMsg, lockErr)
		return domain.Message{}, lockErr
	}
	defer releaseTurnLock()

	botProfile = s.applyConversationModelOverride(conv, botProfile)
	baseTID := BaseThreadID(conv.ThreadID)
	s.emit(EventChatBotTurnStarted, map[string]any{
		"conversation_id": conv.ID,
		"mode":            conv.Mode,
		"project_id":      conv.ProjectID,
		"thread_id":       conv.ThreadID,
		"base_thread_id":  baseTID,
		"dm_bot_id":       conv.DMBotID,
		"bot_id":          botProfile.ID,
		"hop_depth":       hopDepth,
		"trigger_id":      triggerMsg.ID,
	})
	turnCompleteEmitted := false
	defer func() {
		if turnCompleteEmitted {
			return
		}
		status := "failed"
		errText := "bot turn failed"
		if errors.Is(retErr, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
			status = "canceled"
			errText = ""
		} else if retErr != nil {
			errText = s.redactor().Redact(retErr.Error()).Text
		}
		payload := map[string]any{
			"conversation_id": conv.ID,
			"mode":            conv.Mode,
			"project_id":      conv.ProjectID,
			"thread_id":       conv.ThreadID,
			"base_thread_id":  baseTID,
			"dm_bot_id":       conv.DMBotID,
			"bot_id":          botProfile.ID,
			"status":          status,
			"trigger_id":      triggerMsg.ID,
		}
		if errText != "" {
			payload["error"] = errText
		}
		s.emit(EventChatBotTurnComplete, payload)
		if conv.Mode == domain.ModeGroup && s.OnBotTurnFinished != nil {
			s.OnBotTurnFinished(context.WithoutCancel(ctx), conv.ProjectID, conv.ThreadID, botProfile.ID, false, errText)
		}
	}()

	// Build strictly isolated conversation history for THIS conversation only.
	// Load latest compaction checkpoint first so conversations > 500 messages
	// always fetch messages AFTER the compaction boundary (or tail window).
	var latestCP *domain.CompactionCheckpoint
	if cp, found, err := s.Store.LatestCompaction(ctx, conv.ID); err != nil {
		return domain.Message{}, err
	} else if found {
		latestCP = &cp
	}
	// Load newest up-to-500 messages after the latest compaction checkpoint (B2).
	var historyMsgs []domain.Message
	var err error
	historyMsgs, err = s.Store.ListRecentMessages(ctx, conv.ID, 500)
	if err != nil {
		return domain.Message{}, err
	}
	if latestCP != nil && len(historyMsgs) > 0 {
		filtered := make([]domain.Message, 0, len(historyMsgs))
		for _, m := range historyMsgs {
			if m.Sequence > latestCP.ThroughSequence {
				filtered = append(filtered, m)
			}
		}
		historyMsgs = filtered
	}
	marker, err := s.newMarker()
	if err != nil {
		return domain.Message{}, err
	}
	var activeParticipants []string
	if conv.Mode == domain.ModeGroup && s.Bots != nil {
		if catalog, berr := s.Bots.ListBots(ctx, appbots.ProjectRef{
			ProjectID: conv.ProjectID,
			RepoRoot:  wsDir,
		}); berr == nil {
			settings, _ := s.GetThreadSettings(ctx, conv.ProjectID, conv.ThreadID)
			var allowedSet map[bots.BotID]bool
			if len(settings.ActiveBots) > 0 {
				allowedSet = make(map[bots.BotID]bool, len(settings.ActiveBots))
				for _, id := range settings.ActiveBots {
					allowedSet[id] = true
				}
			}
			for _, b := range catalog {
				if !b.Enabled || !b.EnabledForProject(conv.ProjectID) {
					continue
				}
				if allowedSet != nil && !allowedSet[b.ID] {
					continue
				}
				activeParticipants = append(activeParticipants, fmt.Sprintf("%s (%s, %s)", b.Handle, b.Name, b.Role))
			}
		}
	}

	pendingHandoff := s.peekPendingHandoff(conv.ID)
	botBriefing := s.peekBotCompactionBriefing(conv.ID, botProfile.ID)
	combinedPreface := strings.TrimSpace(strings.Join(
		func() []string {
			var parts []string
			if pendingHandoff != "" {
				parts = append(parts, pendingHandoff)
			}
			if botBriefing != "" {
				parts = append(parts, botBriefing)
			}
			return parts
		}(),
		"\n\n",
	))
	renderedHistory, err := domain.RenderConversationContext(domain.RenderHistoryRequest{
		Conversation:       conv,
		RecipientBotID:     botProfile.ID,
		Compaction:         latestCP,
		Messages:           historyMsgs,
		Marker:             marker,
		ExcludeMessageID:   triggerMsg.ID,
		ActiveParticipants: activeParticipants,
		HandoffPreface:     combinedPreface,
	})
	if err != nil {
		return domain.Message{}, err
	}

	// Build delta history for warm sessions so peer messages posted since this
	// bot's previous turn are never missed (B3).
	var deltaHistoryText string
	lastSeenSeq := s.getBotLastSeenSeq(conv.ID, botProfile.ID)
	if lastSeenSeq > 0 {
		deltaMsgs := make([]domain.Message, 0, len(historyMsgs))
		for _, m := range historyMsgs {
			if m.Sequence > lastSeenSeq && m.ID != triggerMsg.ID {
				deltaMsgs = append(deltaMsgs, m)
			}
		}
		if len(deltaMsgs) > 0 {
			if deltaRendered, derr := domain.RenderConversationContext(domain.RenderHistoryRequest{
				Conversation:       conv,
				RecipientBotID:     botProfile.ID,
				Messages:           deltaMsgs,
				Marker:             marker,
				ExcludeMessageID:   triggerMsg.ID,
				ActiveParticipants: activeParticipants,
			}); derr == nil {
				deltaHistoryText = deltaRendered.Text
			}
		}
	}

	parts, err := s.buildTurnInputParts(ctx, triggerMsg.Content, attachments, attachPlan)
	if err != nil {
		return domain.Message{}, err
	}

	scopeKind := domainmcp.ScopeProjectThread
	if conv.Mode == domain.ModeGlobalHome || conv.ProjectID == "__global__" {
		scopeKind = domainmcp.ScopeGlobalHome
	}

	var activityMu sync.Mutex
	var lastPhase string
	var lastDetail string
	var lastActivityAt time.Time
	emitActivity := func(phase, detail string) {
		now := s.now()
		shouldEmit := false
		_ = lockscope.WithMutexLock(&activityMu, func() error {
			if phase != lastPhase || detail != lastDetail || now.Sub(lastActivityAt) >= 1500*time.Millisecond {
				lastPhase = phase
				lastDetail = detail
				lastActivityAt = now
				shouldEmit = true
			}
			return nil
		})
		if !shouldEmit {
			return
		}
		payload := map[string]any{
			"conversation_id": conv.ID,
			"bot_id":          botProfile.ID,
			"phase":           phase,
		}
		if detail != "" {
			payload["detail"] = detail
		}
		s.emit(EventChatBotTurnActivity, payload)
	}

	taskObs := newBotTaskObserver()
	emitTask := func(task observedBotTask, status string) {
		payload := map[string]any{
			"conversation_id": conv.ID,
			"project_id":      conv.ProjectID,
			"thread_id":       conv.ThreadID,
			"base_thread_id":  BaseThreadID(conv.ThreadID),
			"bot_id":          string(botProfile.ID),
			"task_id":         task.TaskID,
			"kind":            task.Kind,
			"title":           task.Title,
			"status":          status,
		}
		if task.Detail != "" {
			payload["detail"] = task.Detail
		}
		s.emit(EventChatBotTaskUpdated, payload)
	}

	eventBridge := func(ev provider.ProviderEvent) {
		switch body := ev.Body().(type) {
		case provider.ReasoningSummaryEvent:
			emitActivity("thinking", "")
		case provider.ToolStartedEvent:
			emitActivity("tool", strings.TrimSpace(body.ToolName))
			if task, ok := taskObs.OnToolStarted(body); ok {
				emitTask(task, "running")
			}
		case provider.ToolCompletedEvent:
			if task, status, ok := taskObs.OnToolCompleted(body); ok {
				emitTask(task, status)
			}
		case provider.CommandStartedEvent:
			emitActivity("tool", "shell")
			if task, ok := taskObs.OnCommandStarted(body); ok {
				emitTask(task, "running")
			}
		case provider.CommandCompletedEvent:
			if task, status, ok := taskObs.OnCommandCompleted(body); ok {
				emitTask(task, status)
			}
		case provider.FileActivityEvent:
			emitActivity("tool", "files")
		case provider.AssistantTextEvent:
			emitActivity("writing", "")
		}
		if onEvent != nil {
			onEvent(botProfile.ID, ev)
		}
	}

	if scopeKind == domainmcp.ScopeGlobalHome {
		note := s.homeChatNote(ctx, botProfile.WorkspaceWritable)
		parts = append([]provider.InputPart{{Kind: provider.InputInstruction, Text: note}}, parts...)
	}

	effectiveWS := wsDir
	var worktreeID string
	var baseCommit string
	if s.Worktrees != nil && scopeKind == domainmcp.ScopeProjectThread && conv.ProjectID != "" && conv.ThreadID != "" {
		wtLease, allocated, werr := s.Worktrees.AllocateForBotTurn(
			ctx,
			conv.ProjectID,
			BaseThreadID(conv.ThreadID),
			string(botProfile.ID),
			botProfile.Role,
			botProfile.WorkspaceWritable,
			parallelWriters,
			wsDir,
		)
		if werr != nil {
			return domain.Message{}, werr
		}
		if allocated {
			if wtLease.Release != nil {
				defer wtLease.Release()
			}
			if strings.TrimSpace(wtLease.WorkspaceDir) != "" {
				effectiveWS = wtLease.WorkspaceDir
			}
			worktreeID = wtLease.WorktreeID
			baseCommit = wtLease.BaseCommit
			if wtLease.InPlace {
				parts = append([]provider.InputPart{{Kind: provider.InputInstruction, Text: fmt.Sprintf(
					"Workspace: %s, the project folder itself. The project has no git history, so there is no isolated copy: your edits change the user's files at once, git cannot bring them back, and teammates may be editing the same files. Do not run `git init` or commit unless the user asks.",
					effectiveWS,
				)}}, parts...)
			}
			if wtLease.BranchName != "" {
				dirtyLabel := "clean"
				if wtLease.Dirty {
					dirtyLabel = "dirty (has uncommitted changes)"
				}
				var wtNote string
				if wtLease.Role == "child" {
					wtNote = fmt.Sprintf(
						"Workspace: isolated child worktree %s (branch %s, status: %s). Commit your completed changes locally on this branch before finishing your turn so Conduit can automatically merge them back into the thread's integration branch for teammates (do not push unless explicitly asked).",
						effectiveWS, wtLease.BranchName, dirtyLabel,
					)
				} else {
					wtNote = fmt.Sprintf(
						"Workspace: thread integration worktree %s (branch %s, status: %s).",
						effectiveWS, wtLease.BranchName, dirtyLabel,
					)
				}
				parts = append([]provider.InputPart{{Kind: provider.InputInstruction, Text: wtNote}}, parts...)
			}
		}
	}

	turnRes, err := s.Executor.RunBotTurn(ctx, BotTurnRequest{
		Conversation:        conv,
		Bot:                 botProfile,
		WorkspaceDir:        effectiveWS,
		WorktreeID:          worktreeID,
		BaseCommit:          baseCommit,
		ScopeKind:           scopeKind,
		HistoryContext:      renderedHistory.Text,
		DeltaHistoryContext: deltaHistoryText,
		ForceHistoryContext: combinedPreface != "",
		Prompt:              triggerMsg.Content,
		Parts:               parts,
		ActiveSkills:        extraSkills,
		Attachments:         attachments,
		HopDepth:            hopDepth,
		Unattended:          unattended,
		OnEvent:             eventBridge,
	})
	if notice := deniedPermissionsNotice(botProfile.ID, turnRes.DeniedPermissions); notice != "" {
		_, _ = s.appendSystemMessage(context.WithoutCancel(ctx), conv.ID, notice)
	}
	if err == nil {
		maxSeq := triggerMsg.Sequence
		for _, m := range historyMsgs {
			if m.Sequence > maxSeq {
				maxSeq = m.Sequence
			}
		}
		s.setBotLastSeenSeq(conv.ID, botProfile.ID, maxSeq)
		if pendingHandoff != "" {
			s.clearPendingHandoff(conv.ID)
		}
		if botBriefing != "" {
			s.clearBotCompactionBriefing(conv.ID, botProfile.ID)
		}
	}
	if err != nil {
		if turnRes.RateLimit != nil && turnRes.RateLimit.Limited {
			rl := turnRes.RateLimit
			s.emit(EventChatBotRateLimited, map[string]any{
				"conversation_id":     conv.ID,
				"project_id":          conv.ProjectID,
				"thread_id":           conv.ThreadID,
				"bot_id":              botProfile.ID,
				"provider_name":       rl.ProviderName,
				"code":                rl.Code,
				"resets_at":           rl.ResetsAt,
				"retry_after_seconds": rl.RetryAfterSeconds,
				"guidance":            rl.Guidance,
			})
			_, _ = s.appendSystemMessage(context.WithoutCancel(ctx), conv.ID, fmt.Sprintf("@%s paused by provider rate limit: %s", botProfile.ID, rl.Guidance))
		}
		return domain.Message{}, err
	}

	red := s.redactor()
	redReply := red.Redact(strings.TrimSpace(turnRes.ReplyText))
	boundedReply := domain.TruncateUTF8Bytes(redReply.Text, domain.MaxMessageContentBytes)
	redCollapsible := make([]domain.CollapsibleEntry, 0, len(turnRes.Collapsible))
	for _, entry := range turnRes.Collapsible {
		entry.Collapsed = true
		entry.Detail = red.Redact(entry.Detail).Text
		entry.Label = red.Redact(entry.Label).Text
		redCollapsible = append(redCollapsible, entry)
	}
	redCollapsible = boundCollapsibleEntries(redCollapsible, 128*1024)

	replyID, err := s.newID("msg")
	if err != nil {
		return domain.Message{}, err
	}
	saved, err := s.Store.AppendMessage(ctx, domain.Message{
		ID:                     replyID,
		ConversationID:         conv.ID,
		AuthorKind:             domain.AuthorBot,
		AuthorID:               string(botProfile.ID),
		Content:                boundedReply,
		Mentions:               rules.ParseMentions(boundedReply),
		HopDepth:               hopDepth,
		SessionID:              turnRes.SessionID,
		RunID:                  turnRes.RunID,
		Collapsible:            redCollapsible,
		RedactionPolicyVersion: redReply.PolicyVersion,
		CreatedAt:              s.now(),
	}, nil)
	if err != nil {
		return domain.Message{}, err
	}

	// Broadcast a lightweight notification envelope (omitting bulky Collapsible
	// tool traces which clients load via HTTP pagination) so WebSocket frames
	// stay small and never trigger frame-size drops on reconnect replay.
	eventMsg := saved
	eventMsg.Collapsible = nil
	s.emit(EventChatMessageCreated, eventMsg)
	turnCompleteEmitted = true
	s.emit(EventChatBotTurnComplete, map[string]any{
		"conversation_id": conv.ID,
		"mode":            conv.Mode,
		"project_id":      conv.ProjectID,
		"thread_id":       conv.ThreadID,
		"base_thread_id":  baseTID,
		"dm_bot_id":       conv.DMBotID,
		"bot_id":          botProfile.ID,
		"message_id":      saved.ID,
		"snippet":         firstSnippetLine(boundedReply, 110),
		"status":          "completed",
		"trigger_id":      triggerMsg.ID,
	})
	if conv.Mode == domain.ModeGroup && s.OnBotTurnFinished != nil {
		s.OnBotTurnFinished(context.WithoutCancel(ctx), conv.ProjectID, conv.ThreadID, botProfile.ID, true, "")
	}
	s.recordBotTurnContextUsage(ctx, conv, botProfile, turnRes.Usage, turnRes.ContextReport, renderedHistory.EstimatedTokens, len(boundedReply), wsDir)
	return saved, nil
}

// processBotReplyMentionHops iteratively processes explicit @bot/@group mentions
// inside bot replies in group chat, strictly enforcing DecideBotHop and
// auto-pausing the thread when the consecutive hop limit is reached.
func (s *Service) processBotReplyMentionHops(
	ctx context.Context,
	conv domain.Conversation,
	wsDir string,
	initialReplies []domain.Message,
	botsByID map[bots.BotID]bots.EffectiveBotProfile,
	knownInfo map[bots.BotID]rules.BotRoutingInfo,
	groupMembers map[bots.GroupID][]bots.BotID,
	unattended bool,
	onEvent func(bots.BotID, provider.ProviderEvent),
) (allReplies []domain.Message, autoPaused bool, pauseReason string, pauseMsg *domain.Message, err error) {
	var hopErrs []error
	queue := append([]domain.Message(nil), initialReplies...)
	for len(queue) > 0 {
		msg := queue[0]
		queue = queue[1:]

		settings, serr := s.GetThreadSettings(ctx, conv.ProjectID, conv.ThreadID)
		if serr != nil {
			return allReplies, autoPaused, pauseReason, pauseMsg, serr
		}
		globalState := s.runtime().GlobalState()
		fromID := bots.BotID(msg.AuthorID)

		routeDec := rules.DecideMessageRouting(rules.MessageRoutingFacts{
			Mode:             conv.Mode,
			AuthorKind:       domain.AuthorBot,
			AuthorBotID:      fromID,
			Text:             msg.Content,
			ActiveThreadBots: settings.ActiveBots,
			KnownBots:        knownInfo,
			Groups:           groupMembers,
			ThreadPaused:     settings.Paused,
			GlobalPaused:     globalState.Paused,
		})
		if routeDec.Kind != rules.RoutingDeliver {
			continue
		}

		for _, targetID := range routeDec.Targets {
			var (
				hopDec       domain.BotHopDecision
				runCtx       context.Context
				release      func()
				hitPause     bool
				stopHopping  bool
			)
			lockErr := s.runtime().WithThreadSettingsLock(conv.ProjectID, conv.ThreadID, func() error {
				cur, gerr := s.GetThreadSettings(ctx, conv.ProjectID, conv.ThreadID)
				if gerr != nil {
					return gerr
				}
				threadActive, globalActive, maxGlobal := s.runtime().Counts(conv.ProjectID, conv.ThreadID)
				gs := s.runtime().GlobalState()

				hopDec = rules.DecideBotHop(rules.BotHopFacts{
					Mode:                   conv.Mode,
					Trigger:                domain.HopTriggerMention,
					FromBotID:              fromID,
					TargetBotID:            targetID,
					CurrentConsecutiveHops: cur.ConsecutiveBotHops,
					MaxBotHops:             cur.MaxBotHops,
					ThreadPaused:           cur.Paused,
					GlobalPaused:           gs.Paused,
					ThreadActiveBots:       threadActive,
					MaxConcurrentPerThread: cur.MaxConcurrentBots,
					GlobalActiveBots:       globalActive,
					MaxConcurrentGlobal:    maxGlobal,
				})
				switch hopDec.Kind {
				case rules.HopPauseLimitReached:
					now := s.now()
					cur.Paused = true
					cur.PauseReason = hopDec.Reason
					cur.PausedAt = &now
					cur.Version++
					cur.UpdatedAt = now
					if _, uerr := s.Store.UpsertThreadSettings(ctx, cur); uerr != nil {
						return uerr
					}
					hitPause = true
					return nil
				case rules.HopAllowed:
					var aerr error
					runCtx, release, aerr = s.runtime().TryAcquireSlot(ctx, conv.ProjectID, conv.ThreadID, conv.ID, targetID, cur.MaxConcurrentBots, cur.Paused)
					if aerr != nil {
						return aerr
					}
					cur.ConsecutiveBotHops = hopDec.NextHopCount
					cur.Version++
					cur.UpdatedAt = s.now()
					if _, uerr := s.Store.UpsertThreadSettings(ctx, cur); uerr != nil {
						release()
						release = nil
						return uerr
					}
					return nil
				default:
					stopHopping = true
					return nil
				}
			})
			if lockErr != nil {
				return allReplies, autoPaused, pauseReason, pauseMsg, lockErr
			}
			if hitPause {
				s.emit(EventChatThreadPaused, map[string]any{
					"project_id":      conv.ProjectID,
					"thread_id":       conv.ThreadID,
					"reason":          hopDec.Reason,
					"canceled_turns":  0,
					"consecutive_hop": hopDec.NextHopCount,
				})
				sysNotice, serr := s.appendSystemMessage(ctx, conv.ID, fmt.Sprintf("Loop guard paused this thread: %s. Send /resume or click Resume to continue.", hopDec.Reason))
				if serr != nil {
					return allReplies, true, hopDec.Reason, nil, serr
				}
				return allReplies, true, hopDec.Reason, &sysNotice, nil
			}
			if stopHopping {
				return allReplies, autoPaused, pauseReason, pauseMsg, nil
			}
			reply, rerr := s.executeSingleBotTurn(runCtx, conv, wsDir, botsByID[targetID], msg, nil, domain.AttachmentDeliveryDecision{}, nil, hopDec.NextHopCount, 1, unattended, onEvent)
			release()
			if rerr != nil {
				hopErrs = append(hopErrs, rerr)
				if !errors.Is(rerr, context.Canceled) {
					_, _ = s.appendSystemMessage(
						context.WithoutCancel(ctx),
						conv.ID,
						fmt.Sprintf("@%s could not start handoff from @%s: %s", targetID, fromID, s.redactor().Redact(rerr.Error()).Text),
					)
				}
				continue
			}
			allReplies = append(allReplies, reply)
			queue = append(queue, reply)
		}
	}
	return allReplies, autoPaused, pauseReason, pauseMsg, errors.Join(hopErrs...)
}

// NotifyThreadSystemMessage posts a durable system message into the thread's
// shared group chat (used e.g. when a child worktree merge-back hits conflicts).
func (s *Service) NotifyThreadSystemMessage(ctx context.Context, projectID, threadID, message string) error {
	if s.Store == nil || strings.TrimSpace(projectID) == "" || strings.TrimSpace(threadID) == "" || strings.TrimSpace(message) == "" {
		return nil
	}
	conv, err := s.OpenGroupChat(ctx, projectID, threadID)
	if err != nil {
		return err
	}
	_, err = s.appendSystemMessage(ctx, conv.ID, message)
	return err
}

// deniedPermissionsNotice tells the user what a bot was refused without an
// approval card, so a half-done answer is not a mystery.
func deniedPermissionsNotice(botID bots.BotID, denied []appexec.DeniedPermission) string {
	if len(denied) == 0 {
		return ""
	}
	const maxListed = 10
	var b strings.Builder
	fmt.Fprintf(&b, "Conduit refused @%s without asking you:", botID)
	for i, d := range denied {
		if i == maxListed {
			fmt.Fprintf(&b, "\n- and %d more", len(denied)-maxListed)
			break
		}
		fmt.Fprintf(&b, "\n- %s", domain.TruncateUTF8Bytes(d.Summary, 500))
		if d.Reason != "" {
			fmt.Fprintf(&b, " (%s)", d.Reason)
		}
	}
	return b.String()
}

func (s *Service) appendSystemMessage(ctx context.Context, conversationID, content string) (domain.Message, error) {
	return s.appendUnattendedMessage(ctx, conversationID, "conduit", content)
}

// appendUnattendedMessage stores a message that no human wrote and that starts no bot.
func (s *Service) appendUnattendedMessage(ctx context.Context, conversationID, authorID, content string) (domain.Message, error) {
	red := s.redactor()
	redNotice := red.Redact(content)
	mid, err := s.newID("msg")
	if err != nil {
		return domain.Message{}, err
	}
	saved, err := s.Store.AppendMessage(ctx, domain.Message{
		ID:                     mid,
		ConversationID:         conversationID,
		AuthorKind:             domain.AuthorSystem,
		AuthorID:               authorID,
		Content:                redNotice.Text,
		RedactionPolicyVersion: redNotice.PolicyVersion,
		CreatedAt:              s.now(),
	}, nil)
	if err != nil {
		return domain.Message{}, err
	}
	// Broadcast a lightweight notification envelope (omitting bulky Collapsible
	// tool traces which clients load via HTTP pagination) so WebSocket frames
	// stay small and never trigger frame-size drops on reconnect replay.
	eventMsg := saved
	eventMsg.Collapsible = nil
	s.emit(EventChatMessageCreated, eventMsg)
	return saved, nil
}

func (s *Service) loadRoutingCatalog(ctx context.Context, ref appbots.ProjectRef) (map[bots.BotID]bots.EffectiveBotProfile, map[bots.BotID]rules.BotRoutingInfo, map[bots.GroupID][]bots.BotID, error) {
	botsByID := make(map[bots.BotID]bots.EffectiveBotProfile)
	knownInfo := make(map[bots.BotID]rules.BotRoutingInfo)
	groupMembers := make(map[bots.GroupID][]bots.BotID)
	if s.Bots == nil {
		return botsByID, knownInfo, groupMembers, nil
	}
	allBots, err := s.Bots.ListBots(ctx, ref)
	if err != nil {
		return nil, nil, nil, err
	}
	for _, b := range allBots {
		botsByID[b.ID] = b
		knownInfo[b.ID] = rules.BotRoutingInfo{Enabled: b.EnabledForProject(ref.ProjectID)}
	}
	allGroups, err := s.Bots.ListGroups(ctx, ref)
	if err != nil {
		return nil, nil, nil, err
	}
	for _, g := range allGroups {
		groupMembers[g.ID] = g.Members
	}
	return botsByID, knownInfo, groupMembers, nil
}

func (s *Service) loadOwnedAttachments(ctx context.Context, conversationID string, ids []string) ([]domain.Attachment, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	atts, err := s.Store.ListAttachmentsByIDs(ctx, conversationID, ids)
	if err != nil {
		return nil, err
	}
	if len(atts) != len(ids) {
		return nil, fmt.Errorf("%w: one or more attachment_ids do not belong to conversation %q", domain.ErrInvalidRequest, conversationID)
	}
	for _, att := range atts {
		if att.MessageID != "" {
			return nil, fmt.Errorf("%w: attachment %q is already attached to message %q", domain.ErrInvalidRequest, att.ID, att.MessageID)
		}
	}
	return atts, nil
}

func (s *Service) evaluateAttachmentsForBot(attachments []domain.Attachment, capInfo HarnessCapabilityInfo) domain.AttachmentDeliveryDecision {
	facts := make([]rules.AttachmentFact, 0, len(attachments))
	for _, att := range attachments {
		facts = append(facts, rules.AttachmentFact{
			ID:                  att.ID,
			FileName:            att.FileName,
			MediaType:           att.MediaType,
			SizeBytes:           att.SizeBytes,
			Kind:                att.Kind,
			URI:                 att.StorageURI,
			InlineTextAvailable: att.Kind == domain.AttachmentText && s.Blobs != nil,
		})
	}
	return rules.DecideAttachmentDelivery(rules.AttachmentDeliveryFacts{
		Attachments:             facts,
		TargetHarnessID:         capInfo.HarnessID,
		ImageSupport:            capInfo.ImageSupport,
		ArtifactRefSupported:    capInfo.ArtifactRefSupported,
		AllowTextInlineFallback: true,
	})
}

func (s *Service) buildTurnInputParts(ctx context.Context, prompt string, attachments []domain.Attachment, plan domain.AttachmentDeliveryDecision) ([]provider.InputPart, error) {
	parts := make([]provider.InputPart, 0, 1+len(attachments))
	if strings.TrimSpace(prompt) != "" {
		parts = append(parts, provider.InputPart{
			Kind: provider.InputInstruction,
			Text: prompt,
		})
	}
	if len(attachments) == 0 {
		if len(parts) == 0 {
			parts = append(parts, provider.InputPart{Kind: provider.InputInstruction, Text: "(attachments only)"})
		}
		return parts, nil
	}

	modeByID := make(map[string]domain.AttachmentPlanMode, len(plan.Plan))
	for _, p := range plan.Plan {
		modeByID[p.AttachmentID] = p.Mode
	}

	for _, att := range attachments {
		mode := modeByID[att.ID]
		if mode == rules.AttachmentPlanInlineText && s.Blobs != nil {
			raw, err := s.Blobs.Read(ctx, att.StorageURI, domain.DefaultMaxInlineTextBytes)
			if err == nil && utf8.Valid(raw) {
				redacted := s.redactor().Redact(string(raw)).Text
				// InputContext is reserved exclusively for spec-012 Project Memory
				// manifests by execution.ValidateCommand; inline text attachments
				// enter as marker-delimited InputInstruction parts.
				parts = append(parts, provider.InputPart{
					Kind:      provider.InputInstruction,
					Text:      fmt.Sprintf("<<<CONDUIT_ATTACHMENT file=%q media_type=%q>>>\n%s\n<<<END_CONDUIT_ATTACHMENT>>>", att.FileName, att.MediaType, redacted),
					MediaType: att.MediaType,
				})
				continue
			}
		}
		parts = append(parts, provider.InputPart{
			Kind:      provider.InputArtifactRef,
			URI:       att.StorageURI,
			MediaType: att.MediaType,
		})
	}
	return parts, nil
}

func parseCompactArgs(raw string) (bots.BotID, int) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", 0
	}
	var targetBot bots.BotID
	var keep int
	for _, tok := range strings.Fields(raw) {
		if strings.HasPrefix(tok, "@") && targetBot == "" {
			if bid, ok := botsrules.NormalizeBotID(strings.TrimPrefix(tok, "@")); ok {
				targetBot = bid
				continue
			}
		}
		if after, ok := strings.CutPrefix(strings.ToLower(tok), "keep="); ok {
			if n, err := strconv.Atoi(after); err == nil && n > 0 {
				keep = n
			}
			continue
		}
		if n, err := strconv.Atoi(tok); err == nil && n > 0 {
			keep = n
		}
	}
	return targetBot, keep
}

func boundCollapsibleEntries(entries []domain.CollapsibleEntry, maxBytes int) []domain.CollapsibleEntry {
	if len(entries) == 0 {
		return nil
	}
	if encoded, err := json.Marshal(entries); err == nil && len(encoded) <= maxBytes {
		return entries
	}
	out := make([]domain.CollapsibleEntry, 0, len(entries))
	for _, e := range entries {
		e.Detail = domain.TruncateUTF8Bytes(e.Detail, 2048)
		candidate := append(out, e)
		if encoded, err := json.Marshal(candidate); err == nil && len(encoded) <= maxBytes {
			out = candidate
		} else {
			break
		}
	}
	return out
}
