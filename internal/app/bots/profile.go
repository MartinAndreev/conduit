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
	NewID             *string
	Name              *string
	Avatar            *string
	AvatarImage       *string
	Description       *string
	Role              *domainmcp.Role
	RecommendedTier     *domain.ModelTier
	ProjectScope        *string
	ExcludedProjects    []string
	HasExcludedProjects bool
	AccessPolicy        *string
	WorkspaceWritable     *bool
	Enabled               *bool
	DeniedCapabilities    []domainmcp.Capability
	HasDeniedCapabilities bool
	Skills                []domain.SkillID
	HasSkills         bool
	Groups            []domain.GroupID
	HasGroups         bool
	Schedule          *domain.BotScheduleSettings
	Notifications     *domain.BotNotificationSettings
	Soul              *string
	HarnessID           *configuration.HarnessID
	ProviderID          *string
	ModelID             *string
	Variant             *string
	SpeedMode           *string
	ContextWindowTokens *int64
	Project             ProjectRef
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
	if req.HasExcludedProjects {
		cleaned := make([]string, 0, len(req.ExcludedProjects))
		seen := make(map[string]struct{}, len(req.ExcludedProjects))
		for _, pid := range req.ExcludedProjects {
			p := strings.TrimSpace(pid)
			if p == "" {
				continue
			}
			if _, ok := seen[p]; ok {
				continue
			}
			seen[p] = struct{}{}
			cleaned = append(cleaned, p)
		}
		profile.ExcludedProjects = cleaned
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
	if req.HasDeniedCapabilities {
		cleaned := make([]domainmcp.Capability, 0, len(req.DeniedCapabilities))
		seen := make(map[domainmcp.Capability]struct{}, len(req.DeniedCapabilities))
		for _, c := range req.DeniedCapabilities {
			capName := domainmcp.Capability(strings.TrimSpace(string(c)))
			if capName == "" {
				continue
			}
			if _, ok := seen[capName]; ok {
				continue
			}
			seen[capName] = struct{}{}
			cleaned = append(cleaned, capName)
		}
		profile.DeniedCapabilities = cleaned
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

	targetID := bid
	renaming := false
	if req.NewID != nil && strings.TrimSpace(*req.NewID) != "" {
		nextID, validNext := rules.NormalizeBotID(*req.NewID)
		if !validNext {
			return domain.EffectiveBotProfile{}, fmt.Errorf("%w: invalid new bot handle %q", domain.ErrInvalidDefinition, *req.NewID)
		}
		if nextID != bid {
			if isBuiltin {
				return domain.EffectiveBotProfile{}, fmt.Errorf("%w: built-in bot handle %q cannot be renamed", domain.ErrInvalidDefinition, bid)
			}
			nextIsBuiltin, berr := s.isBuiltinBot(nextID)
			if berr != nil {
				return domain.EffectiveBotProfile{}, berr
			}
			if nextIsBuiltin {
				return domain.EffectiveBotProfile{}, fmt.Errorf("%w: handle %q is reserved by a built-in bot", domain.ErrInvalidDefinition, nextID)
			}
			targetID = nextID
			profile.ID = nextID
			renaming = true
		}
	}

	if !isBuiltin && profile.Role == "" {
		profile.Role = domainmcp.RoleCoder
	}

	if _, err := s.Local.WriteUserBotProfile(ctx, profile); err != nil {
		return domain.EffectiveBotProfile{}, err
	}

	// Preserve existing SOUL.md when renaming a custom bot unless overwritten.
	if renaming && (req.Soul == nil || strings.TrimSpace(*req.Soul) == "") {
		if existingUser.Soul != "" {
			_, _ = s.UpdateBotSoul(ctx, UpdateBotSoulRequest{BotID: string(targetID), Content: existingUser.Soul})
		}
	}
	if req.Soul != nil && strings.TrimSpace(*req.Soul) != "" {
		if _, err := s.UpdateBotSoul(ctx, UpdateBotSoulRequest{BotID: string(targetID), Content: *req.Soul}); err != nil {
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
		if req.Variant != nil {
			entry.Variant = strings.TrimSpace(*req.Variant)
		}
		if req.SpeedMode != nil {
			entry.SpeedMode = strings.TrimSpace(*req.SpeedMode)
		}
		if req.ContextWindowTokens != nil && *req.ContextWindowTokens >= 100_000 {
			entry.ContextWindowTokens = *req.ContextWindowTokens
		}
		if renaming {
			delete(cfg.Bots, bid)
		}
		cfg.Bots[targetID] = entry
		if _, err := s.SetLocalMappings(ctx, cfg); err != nil {
			return domain.EffectiveBotProfile{}, err
		}
	} else if renaming {
		if cfg, _, err := s.Local.ReadLocalMappings(ctx); err == nil && cfg.Bots != nil {
			if existingMap, ok := cfg.Bots[bid]; ok {
				delete(cfg.Bots, bid)
				cfg.Bots[targetID] = existingMap
				_, _ = s.SetLocalMappings(ctx, cfg)
			}
		}
	}

	if renaming {
		_ = s.Local.DeleteUserBotProfile(ctx, bid)
	}

	s.emit(EventBotsUpdated, map[string]any{"action": "profile_updated", "bot_id": targetID})
	return s.GetBot(ctx, string(targetID), req.Project)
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
