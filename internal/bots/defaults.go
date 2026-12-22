package bots

import (
	"embed"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
)

//go:embed defaults/groups.yaml defaults/bots/*/* defaults/skills/*/*
var defaultsFS embed.FS

// BuiltinCatalog holds the embedded default bots, groups, and SKILL.md skills
// shipped with Conduit.
type BuiltinCatalog struct {
	Bots   []BotProfile
	Groups []BotGroup
	Skills []Skill
}

// LoadBuiltinCatalog parses and validates all embedded default bots, groups,
// and SKILL.md skills. It performs no OS I/O.
func LoadBuiltinCatalog() (BuiltinCatalog, error) {
	botsList, err := loadBuiltinBots()
	if err != nil {
		return BuiltinCatalog{}, err
	}
	groupsData, err := fs.ReadFile(defaultsFS, "defaults/groups.yaml")
	if err != nil {
		return BuiltinCatalog{}, fmt.Errorf("read embedded default groups: %w", err)
	}
	groupsList, err := DecodeGroupsFile(SourceBuiltin, groupsData)
	if err != nil {
		return BuiltinCatalog{}, fmt.Errorf("decode embedded default groups: %w", err)
	}
	skillsList, err := loadBuiltinSkills()
	if err != nil {
		return BuiltinCatalog{}, err
	}
	return BuiltinCatalog{
		Bots:   botsList,
		Groups: groupsList,
		Skills: skillsList,
	}, nil
}

func loadBuiltinBots() ([]BotProfile, error) {
	entries, err := fs.ReadDir(defaultsFS, "defaults/bots")
	if err != nil {
		return nil, fmt.Errorf("read embedded default bots dir: %w", err)
	}
	out := make([]BotProfile, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		botID := BotID(entry.Name())
		yamlData, err := fs.ReadFile(defaultsFS, path.Join("defaults/bots", entry.Name(), "bot.yaml"))
		if err != nil {
			return nil, fmt.Errorf("read embedded bot %q yaml: %w", botID, err)
		}
		profile, err := DecodeBotProfile(botID, SourceBuiltin, yamlData)
		if err != nil {
			return nil, fmt.Errorf("decode embedded bot %q: %w", botID, err)
		}
		soulData, err := fs.ReadFile(defaultsFS, path.Join("defaults/bots", entry.Name(), "SOUL.md"))
		if err != nil {
			return nil, fmt.Errorf("read embedded bot %q SOUL.md: %w", botID, err)
		}
		profile.Soul = strings.TrimSpace(string(soulData))
		if err := ValidateBotProfile(profile); err != nil {
			return nil, fmt.Errorf("validate embedded bot %q: %w", botID, err)
		}
		out = append(out, profile)
	}
	slices.SortFunc(out, func(a, b BotProfile) int {
		return strings.Compare(string(a.ID), string(b.ID))
	})
	return out, nil
}

func loadBuiltinSkills() ([]Skill, error) {
	entries, err := fs.ReadDir(defaultsFS, "defaults/skills")
	if err != nil {
		return nil, fmt.Errorf("read embedded default skills dir: %w", err)
	}
	out := make([]Skill, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		skillID := SkillID(entry.Name())
		mdData, err := fs.ReadFile(defaultsFS, path.Join("defaults/skills", entry.Name(), "SKILL.md"))
		if err != nil {
			return nil, fmt.Errorf("read embedded skill %q: %w", skillID, err)
		}
		skill, err := DecodeSkillMarkdown(skillID, SourceBuiltin, mdData)
		if err != nil {
			return nil, fmt.Errorf("decode embedded skill %q: %w", skillID, err)
		}
		out = append(out, skill)
	}
	slices.SortFunc(out, func(a, b Skill) int {
		return strings.Compare(string(a.ID), string(b.ID))
	})
	return out, nil
}
