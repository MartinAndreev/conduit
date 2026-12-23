package bots

import (
	"bytes"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/MartinAndreev/conduit/internal/bots/rules"
	"github.com/MartinAndreev/conduit/internal/configuration"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
	"gopkg.in/yaml.v3"
)

// strictDecodeYAML enforces Conduit's strict YAML rules: single document,
// no aliases/anchors, no duplicate mapping keys, no unknown fields, bounded size.
func strictDecodeYAML(data []byte, dst any) error {
	if len(data) > MaxYAMLFileBytes {
		return fmt.Errorf("%w: YAML exceeds %d bytes", ErrSizeExceeded, MaxYAMLFileBytes)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return fmt.Errorf("%w: empty YAML document", ErrInvalidDefinition)
	}
	var node yaml.Node
	dec := yaml.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&node); err != nil {
		return fmt.Errorf("%w: parse yaml: %v", ErrInvalidDefinition, err)
	}
	if err := rejectAliasesAndDupKeys(&node); err != nil {
		return err
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); err != io.EOF {
		return fmt.Errorf("%w: multiple YAML documents are not allowed", ErrInvalidDefinition)
	}
	strict := yaml.NewDecoder(bytes.NewReader(data))
	strict.KnownFields(true)
	if err := strict.Decode(dst); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidDefinition, err)
	}
	return nil
}

func rejectAliasesAndDupKeys(n *yaml.Node) error {
	if n.Kind == yaml.AliasNode {
		return fmt.Errorf("%w: YAML aliases are not allowed", ErrInvalidDefinition)
	}
	if n.Kind == yaml.MappingNode {
		seen := make(map[string]bool, len(n.Content)/2)
		for i := 0; i < len(n.Content); i += 2 {
			k := n.Content[i]
			if k.Kind != yaml.ScalarNode || k.Tag != "!!str" {
				return fmt.Errorf("%w: non-string YAML key", ErrInvalidDefinition)
			}
			if seen[k.Value] {
				return fmt.Errorf("%w: duplicate YAML key %q", ErrInvalidDefinition, k.Value)
			}
			seen[k.Value] = true
		}
	}
	for _, c := range n.Content {
		if err := rejectAliasesAndDupKeys(c); err != nil {
			return err
		}
	}
	return nil
}

func containsControlChars(s string) bool {
	for _, r := range s {
		if r == 0 || (r < 0x20 && r != '\n' && r != '\r' && r != '\t') {
			return true
		}
	}
	return false
}

// DecodeBotProfile parses and validates a bot.yaml file, binding it to expectedID
// (directory name) and source.
func DecodeBotProfile(expectedID BotID, source ProfileSource, data []byte) (BotProfile, error) {
	normExpected, ok := rules.NormalizeBotID(string(expectedID))
	if !ok {
		return BotProfile{}, fmt.Errorf("%w: invalid bot id %q", ErrInvalidDefinition, expectedID)
	}
	if !rules.ValidProfileSource(source) {
		return BotProfile{}, fmt.Errorf("%w: invalid profile source %q", ErrInvalidDefinition, source)
	}
	var p BotProfile
	if err := strictDecodeYAML(data, &p); err != nil {
		return BotProfile{}, err
	}
	if p.ID != "" {
		normID, ok := rules.NormalizeBotID(string(p.ID))
		if !ok || normID != normExpected {
			return BotProfile{}, fmt.Errorf("%w: bot.yaml id %q does not match directory %q", ErrInvalidDefinition, p.ID, normExpected)
		}
	}
	p.ID = normExpected
	p.Source = source

	if err := ValidateBotProfile(p); err != nil {
		return BotProfile{}, err
	}
	return p, nil
}

// ValidateBotProfile checks structural and semantic invariants on a BotProfile.
func ValidateBotProfile(p BotProfile) error {
	if _, ok := rules.NormalizeBotID(string(p.ID)); !ok {
		return fmt.Errorf("%w: invalid bot id %q", ErrInvalidDefinition, p.ID)
	}
	if containsControlChars(p.Name) || containsControlChars(p.Description) || containsControlChars(p.Avatar) || containsControlChars(p.AvatarImage) {
		return fmt.Errorf("%w: bot metadata contains control characters", ErrInvalidDefinition)
	}
	for _, pid := range p.ExcludedProjects {
		if containsControlChars(pid) {
			return fmt.Errorf("%w: excluded_projects contains control characters", ErrInvalidDefinition)
		}
	}
	if len(p.AvatarImage) > 128*1024 {
		return fmt.Errorf("%w: avatar_image exceeds 128 KiB limit", ErrSizeExceeded)
	}
	if p.Role != "" && !domainmcp.ValidRole(p.Role) {
		return fmt.Errorf("%w: unknown bot role %q", ErrInvalidDefinition, p.Role)
	}
	if p.RecommendedTier != "" && !rules.ValidModelTier(p.RecommendedTier) {
		return fmt.Errorf("%w: unknown recommended_tier %q", ErrInvalidDefinition, p.RecommendedTier)
	}
	for _, sid := range p.Skills {
		if _, ok := rules.NormalizeSkillID(string(sid)); !ok {
			return fmt.Errorf("%w: invalid skill id %q", ErrInvalidDefinition, sid)
		}
	}
	for _, gid := range p.Groups {
		if _, ok := rules.NormalizeGroupID(string(gid)); !ok {
			return fmt.Errorf("%w: invalid group id %q", ErrInvalidDefinition, gid)
		}
	}
	for _, cap := range p.ExtraCapabilities {
		if cap == domainmcp.CapPRMerge {
			return fmt.Errorf("%w: pr.merge capability is unconditionally forbidden", ErrInvalidDefinition)
		}
	}
	for _, trig := range p.AutoTriggers {
		if !rules.ValidTriggerKind(trig.Kind) {
			return fmt.Errorf("%w: invalid auto_trigger kind %q", ErrInvalidDefinition, trig.Kind)
		}
		if strings.TrimSpace(trig.Spec) == "" || containsControlChars(trig.Spec) {
			return fmt.Errorf("%w: auto_trigger spec is empty or invalid", ErrInvalidDefinition)
		}
	}
	if len(p.Soul) > MaxSoulBytes {
		return fmt.Errorf("%w: SOUL.md exceeds %d bytes", ErrSizeExceeded, MaxSoulBytes)
	}
	return nil
}

// EncodeBotProfile validates and serializes a BotProfile to YAML.
func EncodeBotProfile(p BotProfile) ([]byte, error) {
	if err := ValidateBotProfile(p); err != nil {
		return nil, err
	}
	return yaml.Marshal(p)
}

type groupsFile struct {
	Groups []BotGroup `yaml:"groups"`
}

// DecodeGroupsFile parses and validates a groups.yaml file.
func DecodeGroupsFile(source ProfileSource, data []byte) ([]BotGroup, error) {
	if !rules.ValidProfileSource(source) {
		return nil, fmt.Errorf("%w: invalid group source %q", ErrInvalidDefinition, source)
	}
	var gf groupsFile
	if err := strictDecodeYAML(data, &gf); err != nil {
		return nil, err
	}
	seen := make(map[GroupID]bool, len(gf.Groups))
	out := make([]BotGroup, 0, len(gf.Groups))
	for _, g := range gf.Groups {
		gid, ok := rules.NormalizeGroupID(string(g.ID))
		if !ok {
			return nil, fmt.Errorf("%w: invalid group id %q", ErrInvalidDefinition, g.ID)
		}
		if seen[gid] {
			return nil, fmt.Errorf("%w: duplicate group id %q", ErrInvalidDefinition, gid)
		}
		seen[gid] = true
		if strings.TrimSpace(g.Name) == "" || containsControlChars(g.Name) || containsControlChars(g.Description) {
			return nil, fmt.Errorf("%w: group %q has invalid name or description", ErrInvalidDefinition, gid)
		}
		members := make([]BotID, 0, len(g.Members))
		for _, m := range g.Members {
			bid, ok := rules.NormalizeBotID(string(m))
			if !ok {
				return nil, fmt.Errorf("%w: group %q has invalid member %q", ErrInvalidDefinition, gid, m)
			}
			if !slices.Contains(members, bid) {
				members = append(members, bid)
			}
		}
		if len(members) == 0 {
			return nil, fmt.Errorf("%w: group %q must list at least one member", ErrInvalidDefinition, gid)
		}
		out = append(out, BotGroup{
			ID:          gid,
			Name:        strings.TrimSpace(g.Name),
			Description: strings.TrimSpace(g.Description),
			Members:     members,
			Source:      source,
		})
	}
	return out, nil
}

// DecodeSkillMarkdown parses a SKILL.md document with required YAML frontmatter
// delimited by "---" lines followed by a Markdown body.
func DecodeSkillMarkdown(expectedID SkillID, source ProfileSource, data []byte) (Skill, error) {
	normExpected, ok := rules.NormalizeSkillID(string(expectedID))
	if !ok {
		return Skill{}, fmt.Errorf("%w: invalid skill id %q", ErrInvalidDefinition, expectedID)
	}
	if !rules.ValidProfileSource(source) {
		return Skill{}, fmt.Errorf("%w: invalid skill source %q", ErrInvalidDefinition, source)
	}
	if len(data) > MaxSkillBytes {
		return Skill{}, fmt.Errorf("%w: SKILL.md exceeds %d bytes", ErrSizeExceeded, MaxSkillBytes)
	}
	frontmatter, body, err := splitFrontmatter(string(data))
	if err != nil {
		return Skill{}, err
	}
	var s Skill
	if err := strictDecodeYAML([]byte(frontmatter), &s); err != nil {
		return Skill{}, err
	}
	if s.ID != "" {
		normID, ok := rules.NormalizeSkillID(string(s.ID))
		if !ok || normID != normExpected {
			return Skill{}, fmt.Errorf("%w: SKILL.md id %q does not match directory %q", ErrInvalidDefinition, s.ID, normExpected)
		}
	}
	s.ID = normExpected
	s.Body = strings.TrimSpace(body)
	s.Source = source
	if s.SlashCommand == "" {
		s.SlashCommand = "/" + string(s.ID)
	}
	if err := ValidateSkill(s); err != nil {
		return Skill{}, err
	}
	return s, nil
}

// ValidateSkill checks structural and semantic invariants on a Skill.
func ValidateSkill(s Skill) error {
	if _, ok := rules.NormalizeSkillID(string(s.ID)); !ok {
		return fmt.Errorf("%w: invalid skill id %q", ErrInvalidDefinition, s.ID)
	}
	if strings.TrimSpace(s.Name) == "" || containsControlChars(s.Name) {
		return fmt.Errorf("%w: skill %q requires a valid name", ErrInvalidDefinition, s.ID)
	}
	if strings.TrimSpace(s.Description) == "" || containsControlChars(s.Description) {
		return fmt.Errorf("%w: skill %q requires a valid description", ErrInvalidDefinition, s.ID)
	}
	if s.SlashCommand != "" {
		if !strings.HasPrefix(s.SlashCommand, "/") {
			return fmt.Errorf("%w: skill %q slash_command must start with '/'", ErrInvalidDefinition, s.ID)
		}
		if _, ok := rules.NormalizeSlug(strings.TrimPrefix(s.SlashCommand, "/")); !ok {
			return fmt.Errorf("%w: skill %q slash_command %q is invalid", ErrInvalidDefinition, s.ID, s.SlashCommand)
		}
	}
	for _, r := range s.Roles {
		if !domainmcp.ValidRole(r) {
			return fmt.Errorf("%w: skill %q references unknown role %q", ErrInvalidDefinition, s.ID, r)
		}
	}
	if strings.TrimSpace(s.Body) == "" {
		return fmt.Errorf("%w: skill %q body must not be empty", ErrInvalidDefinition, s.ID)
	}
	if len(s.Body) > MaxSkillBytes {
		return fmt.Errorf("%w: skill %q body exceeds %d bytes", ErrSizeExceeded, s.ID, MaxSkillBytes)
	}
	return nil
}

// EncodeSkillMarkdown serializes a validated Skill back into SKILL.md format.
func EncodeSkillMarkdown(s Skill) ([]byte, error) {
	if s.SlashCommand == "" && s.ID != "" {
		s.SlashCommand = "/" + string(s.ID)
	}
	if err := ValidateSkill(s); err != nil {
		return nil, err
	}
	fm, err := yaml.Marshal(s)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	buf.WriteString("---\n")
	buf.Write(fm)
	buf.WriteString("---\n\n")
	buf.WriteString(strings.TrimSpace(s.Body))
	buf.WriteString("\n")
	return buf.Bytes(), nil
}

func splitFrontmatter(raw string) (frontmatter, body string, err error) {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	if !strings.HasPrefix(normalized, "---\n") {
		return "", "", fmt.Errorf("%w: SKILL.md must start with YAML frontmatter '---'", ErrInvalidDefinition)
	}
	rest := normalized[len("---\n"):]
	idx := strings.Index(rest, "\n---\n")
	if idx < 0 {
		if strings.HasSuffix(rest, "\n---") {
			return rest[:len(rest)-len("\n---")], "", nil
		}
		return "", "", fmt.Errorf("%w: SKILL.md frontmatter is missing closing '---'", ErrInvalidDefinition)
	}
	return rest[:idx], rest[idx+len("\n---\n"):], nil
}

// DecodeLocalMappings parses and validates ~/.conduit/bot-mappings.yaml.
func DecodeLocalMappings(data []byte) (LocalMappingConfig, error) {
	var cfg LocalMappingConfig
	if err := strictDecodeYAML(data, &cfg); err != nil {
		return LocalMappingConfig{}, err
	}
	if err := ValidateLocalMappings(cfg); err != nil {
		return LocalMappingConfig{}, err
	}
	return cfg, nil
}

// ValidateLocalMappings verifies schema version, tier keys, bot IDs, and harness entries.
func ValidateLocalMappings(cfg LocalMappingConfig) error {
	if cfg.SchemaVersion != CurrentMappingSchemaVersion {
		return fmt.Errorf("%w: unsupported bot-mappings schema_version %d", ErrInvalidDefinition, cfg.SchemaVersion)
	}
	supported := configuration.Supported()
	validateEntry := func(label string, e LocalMappingEntry) error {
		if !slices.Contains(supported, e.HarnessID) {
			return fmt.Errorf("%w: %s references unsupported harness %q", ErrInvalidDefinition, label, e.HarnessID)
		}
		if strings.TrimSpace(e.ModelID) == "" || containsControlChars(e.ModelID) {
			return fmt.Errorf("%w: %s requires a valid model_id", ErrInvalidDefinition, label)
		}
		if e.HarnessID == configuration.OpenCode && strings.TrimSpace(e.ProviderID) == "" {
			return fmt.Errorf("%w: %s uses opencode without provider_id", ErrInvalidDefinition, label)
		}
		if containsControlChars(e.ProviderID) || containsControlChars(e.Variant) {
			return fmt.Errorf("%w: %s contains control characters", ErrInvalidDefinition, label)
		}
		return nil
	}
	for tier, entry := range cfg.Tiers {
		if !rules.ValidModelTier(tier) {
			return fmt.Errorf("%w: unknown tier %q", ErrInvalidDefinition, tier)
		}
		if err := validateEntry("tier "+string(tier), entry); err != nil {
			return err
		}
	}
	for bid, entry := range cfg.Bots {
		if _, ok := rules.NormalizeBotID(string(bid)); !ok {
			return fmt.Errorf("%w: invalid bot id %q in global mappings", ErrInvalidDefinition, bid)
		}
		if err := validateEntry("bot "+string(bid), entry); err != nil {
			return err
		}
	}
	for projID, po := range cfg.Projects {
		if strings.TrimSpace(projID) == "" || containsControlChars(projID) {
			return fmt.Errorf("%w: invalid project id %q in project mappings", ErrInvalidDefinition, projID)
		}
		for bid, entry := range po.Bots {
			if _, ok := rules.NormalizeBotID(string(bid)); !ok {
				return fmt.Errorf("%w: invalid bot id %q in project %q mappings", ErrInvalidDefinition, bid, projID)
			}
			if err := validateEntry("project "+projID+" bot "+string(bid), entry); err != nil {
				return err
			}
		}
	}
	return nil
}

// EncodeLocalMappings validates and serializes LocalMappingConfig to YAML.
func EncodeLocalMappings(cfg LocalMappingConfig) ([]byte, error) {
	if cfg.SchemaVersion == 0 {
		cfg.SchemaVersion = CurrentMappingSchemaVersion
	}
	if err := ValidateLocalMappings(cfg); err != nil {
		return nil, err
	}
	return yaml.Marshal(cfg)
}
