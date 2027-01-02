// Package bots composes Conduit's application procedures for Orca-style bot
// profiles (SOUL.md), 2-layer Bot Memory (global + per-project), SKILL.md
// skills, groups, local harness/model mappings, and .conduit/ repo trust gating.
package bots

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	domain "github.com/MartinAndreev/conduit/internal/bots"
	"github.com/MartinAndreev/conduit/internal/bots/rules"
	"github.com/MartinAndreev/conduit/internal/configuration"
	"github.com/MartinAndreev/conduit/internal/id"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/memory/redaction"
	"github.com/MartinAndreev/conduit/internal/memory/render"
)

const (
	EventBotsUpdated      = "bots.updated"
	EventBotMemoryUpdated = "bot_memory.updated"
	EventRepoTrustUpdated = "repo_trust.updated"
)

// ProjectRef identifies an optional project context for bot resolution.
// Either ProjectID (resolved through Service.Projects) or RepoRoot may be
// supplied; when both are empty, global-only resolution applies.
type ProjectRef struct {
	ProjectID string
	RepoRoot  string
}

// Service exposes the bot profile, skill, group, trust, mapping, and 2-layer
// Bot Memory application procedures over consumer-side ports.
type Service struct {
	Local       domain.LocalStore
	Repo        domain.RepoLoader
	Trust       domain.TrustStore
	History     domain.MemoryHistoryStore
	Projects    domain.ProjectPathResolver
	Redactor    redaction.Redactor
	Now         func() time.Time
	NewID       func(prefix string) (string, error)
	NewMarker   func() (render.Marker, error)
	PublishLive func(kind string, payload any)
}

func (s Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s Service) redactor() redaction.Redactor {
	if s.Redactor != nil {
		return s.Redactor
	}
	return redaction.Policy{}
}

func (s Service) newID(prefix string) (string, error) {
	if s.NewID != nil {
		return s.NewID(prefix)
	}
	return id.New(prefix)
}

func (s Service) newMarker() (render.Marker, error) {
	if s.NewMarker != nil {
		return s.NewMarker()
	}
	return render.NewMarker(rand.Reader)
}

func (s Service) emit(kind string, payload any) {
	if s.PublishLive != nil {
		s.PublishLive(kind, payload)
	}
}

func (s Service) resolveRepoRoot(ctx context.Context, ref ProjectRef) (string, error) {
	if root := strings.TrimSpace(ref.RepoRoot); root != "" {
		return root, nil
	}
	pid := strings.TrimSpace(ref.ProjectID)
	if pid == "" || s.Projects == nil {
		return "", nil
	}
	path, found, err := s.Projects.ProjectCanonicalPath(ctx, pid)
	if err != nil {
		return "", err
	}
	if !found {
		return "", nil
	}
	return path, nil
}

func (s Service) loadRepoManifest(ctx context.Context, ref ProjectRef) (domain.RepoManifest, error) {
	if s.Repo == nil {
		return domain.RepoManifest{Present: false}, nil
	}
	root, err := s.resolveRepoRoot(ctx, ref)
	if err != nil {
		return domain.RepoManifest{}, err
	}
	if root == "" {
		return domain.RepoManifest{Present: false}, nil
	}
	return s.Repo.LoadRepoManifest(ctx, root)
}

// ListBots returns all effective bots merged across Builtin < User < Repo,
// with .conduit/ repo trust gating and local harness/model mappings evaluated.
func (s Service) ListBots(ctx context.Context, ref ProjectRef) ([]domain.EffectiveBotProfile, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	builtin, err := domain.LoadBuiltinCatalog()
	if err != nil {
		return nil, err
	}
	var userBots []domain.BotProfile
	var mappings domain.LocalMappingConfig
	if s.Local != nil {
		userBots, err = s.Local.LoadUserBots(ctx)
		if err != nil {
			return nil, err
		}
		mappings, _, err = s.Local.ReadLocalMappings(ctx)
		if err != nil {
			return nil, err
		}
	}
	manifest, err := s.loadRepoManifest(ctx, ref)
	if err != nil {
		return nil, err
	}
	var storedTrust domain.RepoTrustRecord
	var trustFound bool
	projectID := strings.TrimSpace(ref.ProjectID)
	if projectID == "" && manifest.RepoRoot != "" {
		projectID = manifest.RepoRoot
	}
	if manifest.Present && s.Trust != nil && projectID != "" {
		storedTrust, trustFound, err = s.Trust.GetRepoTrust(ctx, projectID)
		if err != nil {
			return nil, err
		}
	}

	builtinByID := indexBots(builtin.Bots)
	userByID := indexBots(userBots)
	repoByID := indexBots(manifest.Bots)

	allIDs := collectBotIDs(builtinByID, userByID, repoByID)
	supported := configuration.Supported()
	out := make([]domain.EffectiveBotProfile, 0, len(allIDs))

	for _, bid := range allIDs {
		bLayer, hasB := builtinByID[bid]
		uLayer, hasU := userByID[bid]
		rLayer, hasR := repoByID[bid]

		mergeDec := rules.DecideProfileMerge(rules.ProfileMergeFacts{
			BotID:   bid,
			Builtin: toLayerSummary(bLayer, hasB),
			User:    toLayerSummary(uLayer, hasU),
			Repo:    toLayerSummary(rLayer, hasR),
		})
		if mergeDec.Kind != rules.ProfileMergeAllowed {
			return nil, fmt.Errorf("%w: bot %q: %s", domain.ErrInvalidDefinition, bid, mergeDec.Reason)
		}

		// Evaluate repo trust gate whenever the active repository declares a
		// .conduit/ manifest (protecting against prompt/skill/profile injection
		// across all bots operating in that untrusted repository).
		trustDec := rules.DecideRepoBotTrust(rules.RepoBotTrustFacts{
			HasRepoManifest:         manifest.Present,
			ProjectID:               projectID,
			CurrentManifestHash:     manifest.ManifestHash,
			StoredRecordFound:       trustFound,
			StoredStatus:            storedTrust.Status,
			StoredManifestHash:      storedTrust.ManifestHash,
			StoredAllowWrite:        storedTrust.AllowWrite,
			StoredAllowShell:        storedTrust.AllowShell,
			StoredAllowAutoTriggers: storedTrust.AllowAutoTriggers,
			RequestedCapabilities:   mergeDec.RequestedCapabilities,
			RequestedWritable:       mergeDec.RequestedWritable,
			RequestedAutoTriggers:   mergeDec.RequestedAutoTriggers,
		})

		mappingDec := evaluateBotMapping(bid, projectID, mergeDec.RecommendedTier, mappings, supported)
		out = append(out, assembleEffectiveBot(bid, bLayer, hasB, uLayer, hasU, rLayer, hasR, mergeDec, trustDec, mappingDec))
	}
	return out, nil
}

// GetBot resolves one effective bot profile by ID (with or without leading '@').
func (s Service) GetBot(ctx context.Context, rawBotID string, ref ProjectRef) (domain.EffectiveBotProfile, error) {
	bid, ok := rules.NormalizeBotID(rawBotID)
	if !ok {
		return domain.EffectiveBotProfile{}, fmt.Errorf("%w: invalid bot id %q", domain.ErrInvalidDefinition, rawBotID)
	}
	list, err := s.ListBots(ctx, ref)
	if err != nil {
		return domain.EffectiveBotProfile{}, err
	}
	for _, b := range list {
		if b.ID == bid {
			return b, nil
		}
	}
	return domain.EffectiveBotProfile{}, fmt.Errorf("%w: bot %q", domain.ErrNotFound, bid)
}

// ListGroups merges Builtin < User < Repo bot groups.
func (s Service) ListGroups(ctx context.Context, ref ProjectRef) ([]domain.BotGroup, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	builtin, err := domain.LoadBuiltinCatalog()
	if err != nil {
		return nil, err
	}
	var userGroups []domain.BotGroup
	if s.Local != nil {
		userGroups, err = s.Local.LoadUserGroups(ctx)
		if err != nil {
			return nil, err
		}
	}
	manifest, err := s.loadRepoManifest(ctx, ref)
	if err != nil {
		return nil, err
	}
	merged := make(map[domain.GroupID]domain.BotGroup)
	for _, list := range [][]domain.BotGroup{builtin.Groups, userGroups, manifest.Groups} {
		for _, g := range list {
			merged[g.ID] = g
		}
	}
	out := make([]domain.BotGroup, 0, len(merged))
	for _, g := range merged {
		out = append(out, g)
	}
	slices.SortFunc(out, func(a, b domain.BotGroup) int {
		return strings.Compare(string(a.ID), string(b.ID))
	})
	return out, nil
}

// ListSkills merges Builtin < User < Repo SKILL.md skills.
func (s Service) ListSkills(ctx context.Context, ref ProjectRef) ([]domain.Skill, error) {
	return s.ListSkillsForBot(ctx, "", ref)
}

// ListSkillsForBot merges Builtin < User < Repo SKILL.md skills, and when
// rawBotID is non-empty also overlays that bot's private skills from
// ~/.conduit/bots/<bot-id>/skills/ (tagged with OwnerBotID).
func (s Service) ListSkillsForBot(ctx context.Context, rawBotID string, ref ProjectRef) ([]domain.Skill, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	builtin, err := domain.LoadBuiltinCatalog()
	if err != nil {
		return nil, err
	}
	var userSkills []domain.Skill
	if s.Local != nil {
		userSkills, err = s.Local.LoadUserSkills(ctx)
		if err != nil {
			return nil, err
		}
	}
	manifest, err := s.loadRepoManifest(ctx, ref)
	if err != nil {
		return nil, err
	}
	merged := make(map[domain.SkillID]domain.Skill)
	for _, list := range [][]domain.Skill{builtin.Skills, userSkills, manifest.Skills} {
		for _, sk := range list {
			merged[sk.ID] = sk
		}
	}
	if strings.TrimSpace(rawBotID) != "" && s.Local != nil {
		if bid, ok := rules.NormalizeBotID(rawBotID); ok {
			if botPrivate, berr := s.Local.LoadBotSkills(ctx, bid); berr == nil {
				for _, sk := range botPrivate {
					sk.OwnerBotID = bid
					merged[sk.ID] = sk
				}
			}
		}
	}
	out := make([]domain.Skill, 0, len(merged))
	for _, sk := range merged {
		out = append(out, sk)
	}
	slices.SortFunc(out, func(a, b domain.Skill) int {
		return strings.Compare(string(a.ID), string(b.ID))
	})
	return out, nil
}

// UpdateBotSoulRequest updates a bot's local ~/.conduit/bots/<bot>/SOUL.md.
type UpdateBotSoulRequest struct {
	BotID   string
	Content string
}

// UpdateBotSoulResult describes the saved local SOUL.md file.
type UpdateBotSoulResult struct {
	BotID       domain.BotID `json:"bot_id"`
	FilePath    string       `json:"file_path"`
	ContentHash string       `json:"content_hash"`
}

// UpdateBotSoul validates and writes a bot's user-local SOUL.md without
// touching any Git repository .conduit/ files.
func (s Service) UpdateBotSoul(ctx context.Context, req UpdateBotSoulRequest) (UpdateBotSoulResult, error) {
	if s.Local == nil {
		return UpdateBotSoulResult{}, errors.New("app/bots: local store is required")
	}
	bid, ok := rules.NormalizeBotID(req.BotID)
	if !ok {
		return UpdateBotSoulResult{}, fmt.Errorf("%w: invalid bot id %q", domain.ErrInvalidDefinition, req.BotID)
	}
	trimmed := strings.TrimSpace(req.Content)
	if trimmed == "" {
		return UpdateBotSoulResult{}, fmt.Errorf("%w: SOUL.md content must not be empty", domain.ErrInvalidDefinition)
	}
	if len(trimmed) > domain.MaxSoulBytes {
		return UpdateBotSoulResult{}, fmt.Errorf("%w: SOUL.md exceeds %d bytes", domain.ErrSizeExceeded, domain.MaxSoulBytes)
	}
	redacted := s.redactor().Redact(trimmed).Text
	path, err := s.Local.WriteSoul(ctx, bid, redacted)
	if err != nil {
		return UpdateBotSoulResult{}, err
	}
	res := UpdateBotSoulResult{
		BotID:       bid,
		FilePath:    path,
		ContentHash: domain.ContentHash(redacted),
	}
	s.emit(EventBotsUpdated, map[string]any{"action": "soul_updated", "bot_id": bid})
	return res, nil
}

// UpsertUserSkillRequest creates or updates a user-local SKILL.md either
// globally (~/.conduit/skills/) or privately for one bot
// (~/.conduit/bots/<bot-id>/skills/).
type UpsertUserSkillRequest struct {
	Skill domain.Skill
	Scope domain.SkillScope
	BotID string
}

// UpsertUserSkill validates and persists a user-local SKILL.md under either
// ~/.conduit/skills/ (global) or ~/.conduit/bots/<bot-id>/skills/ (bot-private).
func (s Service) UpsertUserSkill(ctx context.Context, req UpsertUserSkillRequest) (domain.Skill, string, error) {
	if s.Local == nil {
		return domain.Skill{}, "", errors.New("app/bots: local store is required")
	}
	sk := req.Skill
	sid, ok := rules.NormalizeSkillID(string(sk.ID))
	if !ok {
		return domain.Skill{}, "", fmt.Errorf("%w: invalid skill id %q", domain.ErrInvalidDefinition, sk.ID)
	}
	sk.ID = sid
	sk.Source = domain.SourceUser
	sk.Body = s.redactor().Redact(strings.TrimSpace(sk.Body)).Text
	if sk.SlashCommand == "" {
		sk.SlashCommand = "/" + string(sid)
	}
	if err := domain.ValidateSkill(sk); err != nil {
		return domain.Skill{}, "", err
	}

	scope := req.Scope
	if scope == "" {
		scope = domain.SkillScopeGlobal
	}
	switch scope {
	case domain.SkillScopeBot:
		bid, validBot := rules.NormalizeBotID(req.BotID)
		if !validBot {
			return domain.Skill{}, "", fmt.Errorf("%w: bot-scoped skill requires valid bot_id", domain.ErrInvalidDefinition)
		}
		sk.OwnerBotID = bid
		path, err := s.Local.WriteBotSkill(ctx, bid, sk)
		if err != nil {
			return domain.Skill{}, "", err
		}
		s.emit(EventBotsUpdated, map[string]any{"action": "skill_updated", "skill_id": sid, "scope": scope, "bot_id": bid})
		return sk, path, nil
	case domain.SkillScopeGlobal:
		sk.OwnerBotID = ""
		path, err := s.Local.WriteUserSkill(ctx, sk)
		if err != nil {
			return domain.Skill{}, "", err
		}
		s.emit(EventBotsUpdated, map[string]any{"action": "skill_updated", "skill_id": sid, "scope": scope})
		return sk, path, nil
	default:
		return domain.Skill{}, "", fmt.Errorf("%w: invalid skill scope %q (must be 'bot' or 'global')", domain.ErrInvalidDefinition, scope)
	}
}

// GetLocalMappings reads ~/.conduit/bot-mappings.yaml.
func (s Service) GetLocalMappings(ctx context.Context) (domain.LocalMappingConfig, error) {
	if s.Local == nil {
		return domain.LocalMappingConfig{SchemaVersion: domain.CurrentMappingSchemaVersion}, nil
	}
	cfg, _, err := s.Local.ReadLocalMappings(ctx)
	return cfg, err
}

// SetLocalMappings validates and atomically writes ~/.conduit/bot-mappings.yaml.
func (s Service) SetLocalMappings(ctx context.Context, cfg domain.LocalMappingConfig) (domain.LocalMappingConfig, error) {
	if s.Local == nil {
		return domain.LocalMappingConfig{}, errors.New("app/bots: local store is required")
	}
	if cfg.SchemaVersion == 0 {
		cfg.SchemaVersion = domain.CurrentMappingSchemaVersion
	}
	if err := domain.ValidateLocalMappings(cfg); err != nil {
		return domain.LocalMappingConfig{}, err
	}
	if err := s.Local.WriteLocalMappings(ctx, cfg); err != nil {
		return domain.LocalMappingConfig{}, err
	}
	s.emit(EventBotsUpdated, map[string]any{"action": "mappings_updated"})
	return cfg, nil
}

// ComposeContextRequest builds the prompt context block for a bot turn.
type ComposeContextRequest struct {
	BotID          string
	Project        ProjectRef
	ExtraSkillIDs  []domain.SkillID
	IncludeProfile bool
}

// ComposeBotContext resolves the effective bot profile, loads global Bot Memory
// and strictly project-isolated Bot Memory (only for req.Project.ProjectID),
// resolves active SKILL.md skills, and renders a marker-bounded context block.
func (s Service) ComposeBotContext(ctx context.Context, req ComposeContextRequest) (domain.RenderedBotContext, domain.EffectiveBotProfile, error) {
	profile, err := s.GetBot(ctx, req.BotID, req.Project)
	if err != nil {
		return domain.RenderedBotContext{}, domain.EffectiveBotProfile{}, err
	}
	var globalMem *domain.BotMemoryDocument
	var projectMem *domain.BotMemoryDocument
	if s.Local != nil {
		gm, err := s.ReadBotMemory(ctx, string(profile.ID), domain.MemoryScopeGlobal, "")
		if err != nil {
			return domain.RenderedBotContext{}, profile, err
		}
		if strings.TrimSpace(gm.Content) != "" {
			globalMem = &gm
		}
		if pid := strings.TrimSpace(req.Project.ProjectID); pid != "" {
			pm, err := s.ReadBotMemory(ctx, string(profile.ID), domain.MemoryScopeProject, pid)
			if err != nil {
				return domain.RenderedBotContext{}, profile, err
			}
			if strings.TrimSpace(pm.Content) != "" {
				projectMem = &pm
			}
		}
	}

	allSkills, err := s.ListSkills(ctx, req.Project)
	if err != nil {
		return domain.RenderedBotContext{}, profile, err
	}
	skillByID := make(map[domain.SkillID]domain.Skill, len(allSkills))
	for _, sk := range allSkills {
		skillByID[sk.ID] = sk
	}
	var botPrivateSkills []domain.Skill
	if s.Local != nil {
		botPrivateSkills, err = s.Local.LoadBotSkills(ctx, profile.ID)
		if err != nil {
			return domain.RenderedBotContext{}, profile, err
		}
		for _, sk := range botPrivateSkills {
			skillByID[sk.ID] = sk
		}
	}
	wantedIDs := make([]domain.SkillID, 0, len(profile.Skills)+len(req.ExtraSkillIDs)+len(botPrivateSkills))
	for _, sid := range append(slices.Clone(profile.Skills), req.ExtraSkillIDs...) {
		if !slices.Contains(wantedIDs, sid) {
			wantedIDs = append(wantedIDs, sid)
		}
	}
	for _, sk := range botPrivateSkills {
		if !slices.Contains(wantedIDs, sk.ID) {
			wantedIDs = append(wantedIDs, sk.ID)
		}
	}
	activeSkills := make([]domain.Skill, 0, len(wantedIDs))
	for _, sid := range wantedIDs {
		if sk, ok := skillByID[sid]; ok {
			activeSkills = append(activeSkills, sk)
		}
	}

	marker, err := s.newMarker()
	if err != nil {
		return domain.RenderedBotContext{}, profile, err
	}
	rendered, err := domain.RenderBotContext(domain.RenderContextRequest{
		Bot:             profile,
		GlobalMemory:    globalMem,
		ProjectMemory:   projectMem,
		ProjectID:       strings.TrimSpace(req.Project.ProjectID),
		ActiveSkills:    activeSkills,
		RequestedSkills: req.ExtraSkillIDs,
		Marker:          marker,
	})
	if err != nil {
		return domain.RenderedBotContext{}, profile, err
	}
	return rendered, profile, nil
}

// --- internal helpers ---

func indexBots(list []domain.BotProfile) map[domain.BotID]domain.BotProfile {
	m := make(map[domain.BotID]domain.BotProfile, len(list))
	for _, b := range list {
		m[b.ID] = b
	}
	return m
}

func collectBotIDs(maps ...map[domain.BotID]domain.BotProfile) []domain.BotID {
	seen := make(map[domain.BotID]struct{})
	for _, m := range maps {
		for id := range m {
			seen[id] = struct{}{}
		}
	}
	out := make([]domain.BotID, 0, len(seen))
	for id := range seen {
		out = append(out, id)
	}
	slices.SortFunc(out, func(a, b domain.BotID) int {
		return strings.Compare(string(a), string(b))
	})
	return out
}

func toLayerSummary(p domain.BotProfile, present bool) rules.ProfileLayerSummary {
	if !present {
		return rules.ProfileLayerSummary{}
	}
	return rules.ProfileLayerSummary{
		Present:            true,
		Source:             p.Source,
		Role:               p.Role,
		RecommendedTier:    p.RecommendedTier,
		ExtraCapabilities:  p.ExtraCapabilities,
		DeniedCapabilities: p.DeniedCapabilities,
		WorkspaceWritable:  p.WorkspaceWritable,
		AutoTriggerCount:   len(p.AutoTriggers),
	}
}

func evaluateBotMapping(bid domain.BotID, projectID string, tier domain.ModelTier, cfg domain.LocalMappingConfig, supported []configuration.HarnessID) domain.MappingDecision {
	var facts rules.HarnessMappingFacts
	facts.BotID = bid
	facts.RecommendedTier = tier
	facts.SupportedHarnesses = supported

	if projectID != "" {
		if po, ok := cfg.Projects[projectID]; ok {
			if entry, ok := po.Bots[bid]; ok {
				facts.HasProjectOverride = true
				facts.ProjectOverride = entry.ToTarget()
			}
		}
	}
	if entry, ok := cfg.Bots[bid]; ok {
		facts.HasGlobalOverride = true
		facts.GlobalOverride = entry.ToTarget()
	}
	if tier != "" {
		if entry, ok := cfg.Tiers[tier]; ok {
			facts.HasTierMapping = true
			facts.TierMapping = entry.ToTarget()
		}
	}
	return rules.DecideHarnessMapping(facts)
}

func assembleEffectiveBot(
	bid domain.BotID,
	bLayer domain.BotProfile, hasB bool,
	uLayer domain.BotProfile, hasU bool,
	rLayer domain.BotProfile, hasR bool,
	mergeDec rules.ProfileMergeDecision,
	trustDec domain.RepoTrustDecision,
	mappingDec domain.MappingDecision,
) domain.EffectiveBotProfile {
	eff := domain.EffectiveBotProfile{
		ID:                    bid,
		Handle:                bid.Handle(),
		Name:                  string(bid),
		Role:                  mergeDec.Role,
		RecommendedTier:       mergeDec.RecommendedTier,
		AccessPolicy:          "only_you",
		PrimarySource:         mergeDec.PrimarySource,
		IsBuiltin:             hasB,
		HasUserOverride:       hasU,
		HasRepoOverride:       mergeDec.DefinesRepoOverride,
		Enabled:               true,
		EffectiveCapabilities: trustDec.EffectiveCapabilities,
		DeniedCapabilities:    mergeDec.UserDenied,
		WorkspaceWritable:     trustDec.WorkspaceWritable,
		AutoTriggersAllowed:   trustDec.AutoTriggersAllowed,
		Schedule: domain.BotScheduleSettings{
			LookAroundInterval:  "4h",
			MemoryUpkeepCadence: "daily",
			StaleAfterDays:      5,
		},
		Notifications: domain.DefaultBotNotificationSettings(),
		Trust:         trustDec,
		Mapping:       mappingDec,
	}
	// Union trust-denied capabilities with user-denied capabilities so MCP leases
	// enforce every single restriction.
	for _, c := range trustDec.DeniedCapabilities {
		if !slices.Contains(eff.DeniedCapabilities, c) {
			eff.DeniedCapabilities = append(eff.DeniedCapabilities, c)
		}
	}

	applyLayer := func(p domain.BotProfile, ok bool) {
		if !ok {
			return
		}
		if strings.TrimSpace(p.Name) != "" {
			eff.Name = strings.TrimSpace(p.Name)
		}
		if strings.TrimSpace(p.Avatar) != "" {
			eff.Avatar = strings.TrimSpace(p.Avatar)
		}
		if strings.TrimSpace(p.AvatarImage) != "" {
			eff.AvatarImage = strings.TrimSpace(p.AvatarImage)
		}
		if strings.TrimSpace(p.Description) != "" {
			eff.Description = strings.TrimSpace(p.Description)
		}
		if strings.TrimSpace(p.ProjectScope) != "" {
			eff.ProjectScope = strings.TrimSpace(p.ProjectScope)
		}
		if len(p.ExcludedProjects) > 0 {
			eff.ExcludedProjects = slices.Clone(p.ExcludedProjects)
		}
		if strings.TrimSpace(p.AccessPolicy) != "" {
			eff.AccessPolicy = strings.TrimSpace(p.AccessPolicy)
		}
		if strings.TrimSpace(p.Soul) != "" {
			eff.Soul = strings.TrimSpace(p.Soul)
		}
		if len(p.Skills) > 0 {
			eff.Skills = slices.Clone(p.Skills)
		}
		if len(p.Groups) > 0 {
			eff.Groups = slices.Clone(p.Groups)
		}
		if len(p.AutoTriggers) > 0 {
			eff.AutoTriggers = append(eff.AutoTriggers, p.AutoTriggers...)
		}
		if p.Schedule != nil {
			eff.Schedule = *p.Schedule
		}
		if p.Notifications != nil {
			eff.Notifications = *p.Notifications
		}
		if p.Enabled != nil {
			eff.Enabled = *p.Enabled
		}
	}
	applyLayer(bLayer, hasB)
	applyLayer(uLayer, hasU)
	applyLayer(rLayer, hasR)

	// Ensure role-default capabilities are never missing from EffectiveCapabilities
	// when TrustNotRequired, and CapPRMerge is never allowed.
	eff.EffectiveCapabilities = slices.DeleteFunc(eff.EffectiveCapabilities, func(c domainmcp.Capability) bool {
		return c == domainmcp.CapPRMerge
	})
	return eff
}
