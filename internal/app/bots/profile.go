package bots

import (
	"context"
	"errors"
	"fmt"
	"strings"

	domain "github.com/MartinAndreev/conduit/internal/bots"
	"github.com/MartinAndreev/conduit/internal/bots/rules"
	"github.com/MartinAndreev/conduit/internal/configuration"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
)

// UpsertUserBotRequest creates a custom user bot or writes a user-local
// override layer in ~/.conduit/bots/<id>/bot.yaml (including builtin bots).
type UpsertUserBotRequest struct {
	BotID             string
	Name              *string
	Avatar            *string
	AvatarImage       *string
	Description       *string
	Role              *domainmcp.Role
	RecommendedTier   *domain.ModelTier
	ProjectScope      *string
	AccessPolicy      *string
	WorkspaceWritable *bool
	Enabled           *bool
	Skills            []domain.SkillID
	HasSkills         bool
	Groups            []domain.GroupID
	HasGroups         bool
	Schedule          *domain.BotScheduleSettings
	Notifications     *domain.BotNotificationSettings
	Soul              *string
	HarnessID         *configuration.HarnessID
	ProviderID        *string
	ModelID           *string
	Project           ProjectRef
}

// UpsertUserBot merges requested settings into ~/.conduit/bots/<id>/bot.yaml
// (and optionally updates local harness/model mapping + SOUL.md) and returns
// the resulting effective bot profile.
func (s Service) UpsertUserBot(ctx context.Context, req UpsertUserBotRequest) (domain.EffectiveBotProfile, error) {
	if s.Local == nil {
		return domain.EffectiveBotProfile{}, errors.New("app/bots: local store is required")
	}
	bid, ok := rules.NormalizeBotID(req.BotID)
	if !ok {
		return domain.EffectiveBotProfile{}, fmt.Errorf("%w: invalid bot id %q", domain.ErrInvalidDefinition, req.BotID)
	}

	existingUser, err := s.loadUserBotByID(ctx, bid)
	if err != nil {
		return domain.EffectiveBotProfile{}, err
	}
	profile := existingUser
	profile.ID = bid
	profile.Source = domain.SourceUser

	if req.Name != nil {
		profile.Name = strings.TrimSpace(*req.Name)
	}
	if req.Avatar != nil {
		profile.Avatar = strings.TrimSpace(*req.Avatar)
	}
	if req.AvatarImage != nil {
		profile.AvatarImage = strings.TrimSpace(*req.AvatarImage)
	}
	if req.Description != nil {
		profile.Description = strings.TrimSpace(*req.Description)
	}
	if req.Role != nil && *req.Role != "" {
		profile.Role = *req.Role
	}
	if req.RecommendedTier != nil && *req.RecommendedTier != "" {
		profile.RecommendedTier = *req.RecommendedTier
	}
	if req.ProjectScope != nil {
		profile.ProjectScope = strings.TrimSpace(*req.ProjectScope)
	}
	if req.AccessPolicy != nil && strings.TrimSpace(*req.AccessPolicy) != "" {
		profile.AccessPolicy = strings.TrimSpace(*req.AccessPolicy)
	}
	if req.WorkspaceWritable != nil {
		v := *req.WorkspaceWritable
		profile.WorkspaceWritable = &v
	}
	if req.Enabled != nil {
		v := *req.Enabled
		profile.Enabled = &v
	}
	if req.HasSkills {
		profile.Skills = append([]domain.SkillID(nil), req.Skills...)
	}
	if req.HasGroups {
		profile.Groups = append([]domain.GroupID(nil), req.Groups...)
	}
	if req.Schedule != nil {
		sched := *req.Schedule
		profile.Schedule = &sched
	}
	if req.Notifications != nil {
		notif := *req.Notifications
		profile.Notifications = &notif
	}

	// For a brand-new custom (non-builtin) bot, default role to coder if omitted.
	isBuiltin, err := s.isBuiltinBot(bid)
	if err != nil {
		return domain.EffectiveBotProfile{}, err
	}
	if !isBuiltin && profile.Role == "" {
		profile.Role = domainmcp.RoleCoder
	}

	if _, err := s.Local.WriteUserBotProfile(ctx, profile); err != nil {
		return domain.EffectiveBotProfile{}, err
	}

	if req.Soul != nil && strings.TrimSpace(*req.Soul) != "" {
		if _, err := s.UpdateBotSoul(ctx, UpdateBotSoulRequest{BotID: string(bid), Content: *req.Soul}); err != nil {
			return domain.EffectiveBotProfile{}, err
		}
	}

	if req.HarnessID != nil && *req.HarnessID != "" && req.ModelID != nil && strings.TrimSpace(*req.ModelID) != "" {
		cfg, _, err := s.Local.ReadLocalMappings(ctx)
		if err != nil {
			return domain.EffectiveBotProfile{}, err
		}
		if cfg.SchemaVersion == 0 {
			cfg.SchemaVersion = domain.CurrentMappingSchemaVersion
		}
		if cfg.Bots == nil {
			cfg.Bots = make(map[domain.BotID]domain.LocalMappingEntry)
		}
		entry := domain.LocalMappingEntry{
			HarnessID: *req.HarnessID,
			ModelID:   strings.TrimSpace(*req.ModelID),
		}
		if req.ProviderID != nil {
			entry.ProviderID = strings.TrimSpace(*req.ProviderID)
		}
		cfg.Bots[bid] = entry
		if _, err := s.SetLocalMappings(ctx, cfg); err != nil {
			return domain.EffectiveBotProfile{}, err
		}
	}

	s.emit(EventBotsUpdated, map[string]any{"action": "profile_updated", "bot_id": bid})
	return s.GetBot(ctx, string(bid), req.Project)
}

// SetBotEnabled toggles a bot's active/enabled flag (works for both builtin
// defaults and custom user bots).
func (s Service) SetBotEnabled(ctx context.Context, botID string, enabled bool, ref ProjectRef) (domain.EffectiveBotProfile, error) {
	return s.UpsertUserBot(ctx, UpsertUserBotRequest{
		BotID:   botID,
		Enabled: &enabled,
		Project: ref,
	})
}

// DeleteUserBot deletes a user-local bot definition (or resets a builtin bot's
// user-local overrides back to its embedded defaults).
func (s Service) DeleteUserBot(ctx context.Context, rawBotID string) error {
	if s.Local == nil {
		return errors.New("app/bots: local store is required")
	}
	bid, ok := rules.NormalizeBotID(rawBotID)
	if !ok {
		return fmt.Errorf("%w: invalid bot id %q", domain.ErrInvalidDefinition, rawBotID)
	}
	if err := s.Local.DeleteUserBotProfile(ctx, bid); err != nil {
		return err
	}
	s.emit(EventBotsUpdated, map[string]any{"action": "profile_deleted", "bot_id": bid})
	return nil
}

func (s Service) loadUserBotByID(ctx context.Context, bid domain.BotID) (domain.BotProfile, error) {
	list, err := s.Local.LoadUserBots(ctx)
	if err != nil {
		return domain.BotProfile{}, err
	}
	for _, b := range list {
		if b.ID == bid {
			return b, nil
		}
	}
	return domain.BotProfile{ID: bid, Source: domain.SourceUser}, nil
}

func (s Service) isBuiltinBot(bid domain.BotID) (bool, error) {
	builtin, err := domain.LoadBuiltinCatalog()
	if err != nil {
		return false, err
	}
	for _, b := range builtin.Bots {
		if b.ID == bid {
			return true, nil
		}
	}
	return false, nil
}
