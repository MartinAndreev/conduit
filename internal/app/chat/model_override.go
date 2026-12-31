package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	appbots "github.com/MartinAndreev/conduit/internal/app/bots"
	"github.com/MartinAndreev/conduit/internal/bots"
	domain "github.com/MartinAndreev/conduit/internal/chat"
	"github.com/MartinAndreev/conduit/internal/configuration"
	"github.com/MartinAndreev/conduit/internal/lockscope"
)

const modelOverridesFileName = "chat-model-overrides.json"

type modelOverrideStore struct {
	mu              sync.Mutex
	loaded          bool
	overrides       map[string]domain.ConversationModelOverride
	pendingHandoffs map[string]string
}

func newModelOverrideStore() *modelOverrideStore {
	return &modelOverrideStore{
		overrides:       make(map[string]domain.ConversationModelOverride),
		pendingHandoffs: make(map[string]string),
	}
}

func (s *Service) overrideStore() *modelOverrideStore {
	if s.overrides == nil {
		s.overrides = newModelOverrideStore()
	}
	return s.overrides
}

type persistedModelOverrides struct {
	Overrides       map[string]domain.ConversationModelOverride `json:"overrides,omitempty"`
	PendingHandoffs map[string]string                           `json:"pending_handoffs,omitempty"`
}

// SetConversationModelRequest sets a per-conversation harness/model/effort
// override for a direct chat (Thread Private DM or Global Bot Home Chat).
type SetConversationModelRequest struct {
	ConversationID      string                  `json:"conversation_id"`
	HarnessID           configuration.HarnessID `json:"harness_id"`
	ProviderID          string                  `json:"provider_id,omitempty"`
	ModelID             string                  `json:"model_id"`
	Variant             string                  `json:"variant,omitempty"`
	SpeedMode           string                  `json:"speed_mode,omitempty"`
	ContextWindowTokens int64                   `json:"context_window_tokens,omitempty"`
}

func (s *Service) overridesFilePath() string {
	dir := strings.TrimSpace(s.DataDir)
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, modelOverridesFileName)
}

// ensureLoadedLocked MUST be called while holding st.mu.
func (st *modelOverrideStore) ensureLoadedLocked(path string) {
	if st.loaded {
		return
	}
	st.loaded = true
	if st.overrides == nil {
		st.overrides = make(map[string]domain.ConversationModelOverride)
	}
	if st.pendingHandoffs == nil {
		st.pendingHandoffs = make(map[string]string)
	}
	if path == "" {
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var disk persistedModelOverrides
	if err := json.Unmarshal(raw, &disk); err != nil {
		return
	}
	for k, v := range disk.Overrides {
		v.Selection.ProviderID, v.Selection.ModelID = configuration.CanonicalModel(
			v.Selection.HarnessID, v.Selection.ProviderID, v.Selection.ModelID)
		st.overrides[k] = v
	}
	for k, v := range disk.PendingHandoffs {
		if strings.TrimSpace(v) != "" {
			st.pendingHandoffs[k] = v
		}
	}
}

// copySnapshotLocked MUST be called while holding st.mu.
func (st *modelOverrideStore) copySnapshotLocked() persistedModelOverrides {
	snap := persistedModelOverrides{
		Overrides:       make(map[string]domain.ConversationModelOverride, len(st.overrides)),
		PendingHandoffs: make(map[string]string, len(st.pendingHandoffs)),
	}
	for k, v := range st.overrides {
		snap.Overrides[k] = v
	}
	for k, v := range st.pendingHandoffs {
		snap.PendingHandoffs[k] = v
	}
	return snap
}

// persistOverridesSnapshot writes a pre-copied snapshot atomically to disk.
func (s *Service) persistOverridesSnapshot(snapshot persistedModelOverrides) error {
	path := s.overridesFilePath()
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	encoded, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return err
	}
	tmpFile, err := os.CreateTemp(filepath.Dir(path), ".model-overrides-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	if _, err := tmpFile.Write(encoded); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	_ = tmpFile.Chmod(0o600)
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func (s *Service) resolveConversationBotDefault(ctx context.Context, conv domain.Conversation) (domain.ModelSelection, error) {
	if !conv.Mode.IsPrivateDM() || conv.DMBotID == "" || s.Bots == nil {
		return domain.ModelSelection{}, nil
	}
	ref := appbots.ProjectRef{}
	if conv.Mode == domain.ModeThreadDM && conv.ProjectID != "" {
		wsDir, _ := s.resolveWorkspace(ctx, conv.ProjectID, "")
		ref = appbots.ProjectRef{ProjectID: conv.ProjectID, RepoRoot: wsDir}
	}
	profile, err := s.Bots.GetBot(ctx, string(conv.DMBotID), ref)
	if err != nil {
		if errors.Is(err, bots.ErrNotFound) {
			return domain.ModelSelection{}, nil
		}
		return domain.ModelSelection{}, err
	}
	if profile.Mapping.Kind != bots.MappingResolved {
		return domain.ModelSelection{}, nil
	}
	return domain.ModelSelectionFromTarget(profile.Mapping.Target), nil
}

// GetConversationModel returns the effective harness/model/effort for a
// conversation along with its bot default and whether an override is active.
func (s *Service) GetConversationModel(ctx context.Context, conversationID string) (domain.ConversationModelView, error) {
	conv, err := s.GetConversation(ctx, conversationID)
	if err != nil {
		return domain.ConversationModelView{}, err
	}
	defSel, err := s.resolveConversationBotDefault(ctx, conv)
	if err != nil {
		return domain.ConversationModelView{}, err
	}
	view := domain.ConversationModelView{
		ConversationID: conv.ID,
		Mode:           conv.Mode,
		DirectChat:     conv.Mode.IsPrivateDM(),
		BotID:          conv.DMBotID,
		Active:         defSel,
		Default:        defSel,
		Overridden:     false,
	}
	if !conv.Mode.IsPrivateDM() {
		return view, nil
	}
	st := s.overrideStore()
	path := s.overridesFilePath()
	_ = lockscope.WithMutexLock(&st.mu, func() error {
		st.ensureLoadedLocked(path)
		if ov, ok := st.overrides[conv.ID]; ok {
			view.Active = ov.Selection
			view.Overridden = true
			ts := ov.UpdatedAt
			view.UpdatedAt = &ts
		}
		return nil
	})
	return view, nil
}

// SetConversationModel switches the harness/model/effort strictly for one
// direct conversation without mutating the bot's global or project profile.
// When the selection changes, warm sessions for this conversation are evicted,
// a bounded handoff briefing is prepared for the next turn, and a transparent
// system message is appended to the chat timeline.
func (s *Service) SetConversationModel(ctx context.Context, req SetConversationModelRequest) (domain.ConversationModelView, error) {
	conv, err := s.GetConversation(ctx, req.ConversationID)
	if err != nil {
		return domain.ConversationModelView{}, err
	}
	if !conv.Mode.IsPrivateDM() {
		return domain.ConversationModelView{}, fmt.Errorf("%w: inline model switching is only supported in direct chats (thread_dm or global_home)", domain.ErrInvalidRequest)
	}
	requested, err := domain.ValidateModelSelection(domain.ModelSelection{
		HarnessID:           req.HarnessID,
		ProviderID:          req.ProviderID,
		ModelID:             req.ModelID,
		Variant:             req.Variant,
		SpeedMode:           req.SpeedMode,
		ContextWindowTokens: req.ContextWindowTokens,
	}, configuration.Supported())
	if err != nil {
		return domain.ConversationModelView{}, err
	}

	defSel, err := s.resolveConversationBotDefault(ctx, conv)
	if err != nil {
		return domain.ConversationModelView{}, err
	}

	st := s.overrideStore()
	path := s.overridesFilePath()
	currentActive := defSel
	var currentUpdatedAt *time.Time
	currentlyOverridden := false
	_ = lockscope.WithMutexLock(&st.mu, func() error {
		st.ensureLoadedLocked(path)
		if ov, ok := st.overrides[conv.ID]; ok {
			currentActive = ov.Selection
			currentlyOverridden = true
			ts := ov.UpdatedAt
			currentUpdatedAt = &ts
		}
		return nil
	})

	if currentActive.Equal(requested) {
		return domain.ConversationModelView{
			ConversationID: conv.ID,
			Mode:           conv.Mode,
			DirectChat:     true,
			BotID:          conv.DMBotID,
			Active:         currentActive,
			Default:        defSel,
			Overridden:     currentlyOverridden,
			UpdatedAt:      currentUpdatedAt,
			HandoffApplied: false,
		}, nil
	}

	handoffSummary, hasPriorContext, err := s.compileConversationHandoff(ctx, conv, currentActive, requested)
	if err != nil {
		return domain.ConversationModelView{}, err
	}

	// Evict any warm pooled session for this conversation so the newly selected
	// harness/model/effort starts cleanly with the handoff briefing.
	if steerable, ok := s.Executor.(SteerableBotExecutor); ok {
		steerable.EvictConversationSessions(conv.ID)
	}

	now := s.now()
	matchesDefault := defSel.HarnessID != "" && defSel.Equal(requested)
	var snapshot persistedModelOverrides
	_ = lockscope.WithMutexLock(&st.mu, func() error {
		st.ensureLoadedLocked(path)
		if matchesDefault {
			delete(st.overrides, conv.ID)
		} else {
			st.overrides[conv.ID] = domain.ConversationModelOverride{
				ConversationID: conv.ID,
				Selection:      requested,
				UpdatedAt:      now,
			}
		}
		if hasPriorContext && handoffSummary != "" {
			st.pendingHandoffs[conv.ID] = handoffSummary
		} else {
			delete(st.pendingHandoffs, conv.ID)
		}
		snapshot = st.copySnapshotLocked()
		return nil
	})
	if err := s.persistOverridesSnapshot(snapshot); err != nil {
		return domain.ConversationModelView{}, err
	}

	label := domain.FormatModelSelection(requested)
	notice := fmt.Sprintf("Switched to %s", label)
	if hasPriorContext {
		notice = fmt.Sprintf("Switched to %s — context handed off", label)
	}
	if _, serr := s.appendSystemMessage(ctx, conv.ID, notice); serr != nil {
		return domain.ConversationModelView{}, serr
	}

	view := domain.ConversationModelView{
		ConversationID: conv.ID,
		Mode:           conv.Mode,
		DirectChat:     true,
		BotID:          conv.DMBotID,
		Active:         requested,
		Default:        defSel,
		Overridden:     !matchesDefault,
		HandoffApplied: hasPriorContext,
	}
	if !matchesDefault {
		view.UpdatedAt = &now
	}
	s.resetConversationContextUsage(conv.ID, -1, false)
	s.emit(EventChatModelSwitched, view)
	return view, nil
}

// ResetConversationModel clears any per-conversation model override and hands
// off context back to the bot's configured default harness/model/effort.
func (s *Service) ResetConversationModel(ctx context.Context, conversationID string) (domain.ConversationModelView, error) {
	conv, err := s.GetConversation(ctx, conversationID)
	if err != nil {
		return domain.ConversationModelView{}, err
	}
	if !conv.Mode.IsPrivateDM() {
		return domain.ConversationModelView{}, fmt.Errorf("%w: inline model switching is only supported in direct chats (thread_dm or global_home)", domain.ErrInvalidRequest)
	}
	defSel, err := s.resolveConversationBotDefault(ctx, conv)
	if err != nil {
		return domain.ConversationModelView{}, err
	}

	st := s.overrideStore()
	path := s.overridesFilePath()
	var prevOverride domain.ConversationModelOverride
	hadOverride := false
	_ = lockscope.WithMutexLock(&st.mu, func() error {
		st.ensureLoadedLocked(path)
		prevOverride, hadOverride = st.overrides[conv.ID]
		return nil
	})

	if !hadOverride {
		return domain.ConversationModelView{
			ConversationID: conv.ID,
			Mode:           conv.Mode,
			DirectChat:     true,
			BotID:          conv.DMBotID,
			Active:         defSel,
			Default:        defSel,
			Overridden:     false,
			HandoffApplied: false,
		}, nil
	}

	handoffSummary, hasPriorContext, err := s.compileConversationHandoff(ctx, conv, prevOverride.Selection, defSel)
	if err != nil {
		return domain.ConversationModelView{}, err
	}
	if steerable, ok := s.Executor.(SteerableBotExecutor); ok {
		steerable.EvictConversationSessions(conv.ID)
	}

	var snapshot persistedModelOverrides
	_ = lockscope.WithMutexLock(&st.mu, func() error {
		st.ensureLoadedLocked(path)
		delete(st.overrides, conv.ID)
		if hasPriorContext && handoffSummary != "" {
			st.pendingHandoffs[conv.ID] = handoffSummary
		} else {
			delete(st.pendingHandoffs, conv.ID)
		}
		snapshot = st.copySnapshotLocked()
		return nil
	})
	if err := s.persistOverridesSnapshot(snapshot); err != nil {
		return domain.ConversationModelView{}, err
	}

	label := domain.FormatModelSelection(defSel)
	notice := fmt.Sprintf("Reset to bot default (%s)", label)
	if hasPriorContext {
		notice = fmt.Sprintf("Reset to bot default (%s) — context handed off", label)
	}
	if _, serr := s.appendSystemMessage(ctx, conv.ID, notice); serr != nil {
		return domain.ConversationModelView{}, serr
	}

	view := domain.ConversationModelView{
		ConversationID: conv.ID,
		Mode:           conv.Mode,
		DirectChat:     true,
		BotID:          conv.DMBotID,
		Active:         defSel,
		Default:        defSel,
		Overridden:     false,
		HandoffApplied: hasPriorContext,
	}
	s.resetConversationContextUsage(conv.ID, -1, false)
	s.emit(EventChatModelSwitched, view)
	return view, nil
}

func (s *Service) compileConversationHandoff(
	ctx context.Context,
	conv domain.Conversation,
	from domain.ModelSelection,
	to domain.ModelSelection,
) (string, bool, error) {
	if s.Store == nil {
		return "", false, nil
	}
	var latestCP *domain.CompactionCheckpoint
	if cp, found, err := s.Store.LatestCompaction(ctx, conv.ID); err != nil {
		return "", false, err
	} else if found {
		latestCP = &cp
	}
	var recentMsgs []domain.Message
	var err error
	if latestCP != nil {
		recentMsgs, err = s.Store.ListMessages(ctx, conv.ID, latestCP.ThroughSequence, 40)
	} else {
		recentMsgs, err = s.Store.ListRecentMessages(ctx, conv.ID, 40)
	}
	if err != nil {
		return "", false, err
	}
	hasPrior := latestCP != nil
	if !hasPrior {
		for _, m := range recentMsgs {
			if m.AuthorKind == domain.AuthorHuman || m.AuthorKind == domain.AuthorBot {
				hasPrior = true
				break
			}
		}
	}
	if !hasPrior {
		return "", false, nil
	}
	summary, err := domain.BuildModelHandoffSummary(domain.HandoffSummaryRequest{
		Conversation:   conv,
		RecipientBotID: conv.DMBotID,
		From:           from,
		To:             to,
		Compaction:     latestCP,
		RecentMessages: recentMsgs,
		MaxBytes:       domain.MaxHandoffSummaryBytes,
	})
	if err != nil {
		return "", false, err
	}
	redacted := s.redactor().Redact(summary).Text
	return redacted, true, nil
}

// applyConversationModelOverride returns a copy of profile whose resolved
// mapping reflects any active per-conversation model override for direct chats.
func (s *Service) applyConversationModelOverride(conv domain.Conversation, profile bots.EffectiveBotProfile) bots.EffectiveBotProfile {
	if !conv.Mode.IsPrivateDM() || profile.ID != conv.DMBotID {
		return profile
	}
	st := s.overrideStore()
	path := s.overridesFilePath()
	var ov domain.ConversationModelOverride
	found := false
	_ = lockscope.WithMutexLock(&st.mu, func() error {
		st.ensureLoadedLocked(path)
		ov, found = st.overrides[conv.ID]
		return nil
	})
	if !found {
		return profile
	}
	cloned := profile
	cloned.Mapping = bots.MappingDecision{
		Kind:   bots.MappingResolved,
		Source: bots.MappingSource("conversation_override"),
		Target: ov.Selection.ToHarnessTarget(),
		Reason: "per-conversation model override",
	}
	return cloned
}

func (s *Service) peekPendingHandoff(conversationID string) string {
	st := s.overrideStore()
	path := s.overridesFilePath()
	var text string
	_ = lockscope.WithMutexLock(&st.mu, func() error {
		st.ensureLoadedLocked(path)
		text = st.pendingHandoffs[conversationID]
		return nil
	})
	return text
}

func (s *Service) clearPendingHandoff(conversationID string) {
	st := s.overrideStore()
	path := s.overridesFilePath()
	var snapshot persistedModelOverrides
	changed := false
	_ = lockscope.WithMutexLock(&st.mu, func() error {
		st.ensureLoadedLocked(path)
		if _, ok := st.pendingHandoffs[conversationID]; ok {
			delete(st.pendingHandoffs, conversationID)
			snapshot = st.copySnapshotLocked()
			changed = true
		}
		return nil
	})
	if changed {
		_ = s.persistOverridesSnapshot(snapshot)
	}
}
