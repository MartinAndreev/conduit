// Package botsinfra implements local (~/.conduit/) and repository (<repo>/.conduit/)
// filesystem storage adapters for bot profiles, SOUL.md, 2-layer Bot Memory,
// SKILL.md, groups, and local harness/model mappings.
package botsinfra

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/MartinAndreev/conduit/internal/bots"
	"github.com/MartinAndreev/conduit/internal/bots/rules"
)

// LocalStore implements bots.LocalStore rooted at DataDir (typically ~/.conduit).
type LocalStore struct {
	DataDir string
}

var _ bots.LocalStore = LocalStore{}

// NewLocalStore constructs a LocalStore rooted at dataDir.
func NewLocalStore(dataDir string) LocalStore {
	return LocalStore{DataDir: filepath.Clean(dataDir)}
}

func (s LocalStore) requireRoot() (string, error) {
	if strings.TrimSpace(s.DataDir) == "" || !filepath.IsAbs(s.DataDir) {
		return "", fmt.Errorf("%w: local bots data directory must be an absolute path", bots.ErrInvalidDefinition)
	}
	return s.DataDir, nil
}

// ProjectMemoryDirKey maps any canonical project_id into a deterministic,
// path-traversal-proof directory segment under ~/.conduit/bots/<bot>/projects/.
func ProjectMemoryDirKey(projectID string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(projectID)))
	return hex.EncodeToString(sum[:])
}

func (s LocalStore) botDir(root string, botID bots.BotID) (string, error) {
	norm, ok := rules.NormalizeBotID(string(botID))
	if !ok {
		return "", fmt.Errorf("%w: invalid bot id %q", bots.ErrInvalidDefinition, botID)
	}
	return filepath.Join(root, "bots", string(norm)), nil
}

func (s LocalStore) skillDir(root string, skillID bots.SkillID) (string, error) {
	norm, ok := rules.NormalizeSkillID(string(skillID))
	if !ok {
		return "", fmt.Errorf("%w: invalid skill id %q", bots.ErrInvalidDefinition, skillID)
	}
	return filepath.Join(root, "skills", string(norm)), nil
}

func (s LocalStore) memoryFilePath(root string, botID bots.BotID, scope bots.MemoryScope, projectID string) (string, error) {
	bDir, err := s.botDir(root, botID)
	if err != nil {
		return "", err
	}
	switch scope {
	case bots.MemoryScopeGlobal:
		if strings.TrimSpace(projectID) != "" {
			return "", fmt.Errorf("%w: global memory path must not specify project_id", bots.ErrInvalidDefinition)
		}
		return filepath.Join(bDir, "MEMORY.md"), nil
	case bots.MemoryScopeProject:
		if strings.TrimSpace(projectID) == "" {
			return "", fmt.Errorf("%w: project memory path requires project_id", bots.ErrInvalidDefinition)
		}
		return filepath.Join(bDir, "projects", ProjectMemoryDirKey(projectID), "MEMORY.md"), nil
	default:
		return "", fmt.Errorf("%w: unknown memory scope %q", bots.ErrInvalidDefinition, scope)
	}
}

func (s LocalStore) LoadUserBots(ctx context.Context) ([]bots.BotProfile, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	root, err := s.requireRoot()
	if err != nil {
		return nil, err
	}
	botsRoot := filepath.Join(root, "bots")
	entries, err := os.ReadDir(botsRoot)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read user bots directory: %w", err)
	}
	var out []bots.BotProfile
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !entry.IsDir() {
			continue
		}
		bid, ok := rules.NormalizeBotID(entry.Name())
		if !ok {
			continue
		}
		dir := filepath.Join(botsRoot, entry.Name())
		yamlData, yamlFound, err := readBoundedFile(filepath.Join(dir, "bot.yaml"), bots.MaxYAMLFileBytes)
		if err != nil {
			return nil, fmt.Errorf("read user bot %q bot.yaml: %w", bid, err)
		}
		soulData, soulFound, err := readBoundedFile(filepath.Join(dir, "SOUL.md"), bots.MaxSoulBytes)
		if err != nil {
			return nil, fmt.Errorf("read user bot %q SOUL.md: %w", bid, err)
		}
		if !yamlFound && !soulFound {
			continue
		}
		var profile bots.BotProfile
		if yamlFound {
			profile, err = bots.DecodeBotProfile(bid, bots.SourceUser, yamlData)
			if err != nil {
				return nil, fmt.Errorf("decode user bot %q: %w", bid, err)
			}
		} else {
			profile = bots.BotProfile{ID: bid, Source: bots.SourceUser}
		}
		if soulFound {
			profile.Soul = strings.TrimSpace(string(soulData))
		}
		if err := bots.ValidateBotProfile(profile); err != nil {
			return nil, fmt.Errorf("validate user bot %q: %w", bid, err)
		}
		out = append(out, profile)
	}
	slices.SortFunc(out, func(a, b bots.BotProfile) int {
		return strings.Compare(string(a.ID), string(b.ID))
	})
	return out, nil
}

func (s LocalStore) WriteUserBotProfile(ctx context.Context, profile bots.BotProfile) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	raw, err := bots.EncodeBotProfile(profile)
	if err != nil {
		return "", err
	}
	root, err := s.requireRoot()
	if err != nil {
		return "", err
	}
	dir, err := s.botDir(root, profile.ID)
	if err != nil {
		return "", err
	}
	target := filepath.Join(dir, "bot.yaml")
	if err := atomicPublishFile(target, raw); err != nil {
		return "", err
	}
	return target, nil
}

func (s LocalStore) DeleteUserBotProfile(ctx context.Context, botID bots.BotID) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	root, err := s.requireRoot()
	if err != nil {
		return err
	}
	dir, err := s.botDir(root, botID)
	if err != nil {
		return err
	}
	// Remove user bot.yaml override and SOUL.md if present; ignore missing files.
	if err := os.Remove(filepath.Join(dir, "bot.yaml")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove user bot.yaml: %w", err)
	}
	if err := os.Remove(filepath.Join(dir, "SOUL.md")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove user SOUL.md: %w", err)
	}
	return nil
}

func (s LocalStore) LoadUserGroups(ctx context.Context) ([]bots.BotGroup, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	root, err := s.requireRoot()
	if err != nil {
		return nil, err
	}
	data, found, err := readBoundedFile(filepath.Join(root, "groups.yaml"), bots.MaxYAMLFileBytes)
	if err != nil {
		return nil, fmt.Errorf("read user groups.yaml: %w", err)
	}
	if !found {
		return nil, nil
	}
	return bots.DecodeGroupsFile(bots.SourceUser, data)
}

func (s LocalStore) LoadUserSkills(ctx context.Context) ([]bots.Skill, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	root, err := s.requireRoot()
	if err != nil {
		return nil, err
	}
	return s.loadSkillsFromDir(ctx, filepath.Join(root, "skills"), "")
}

func (s LocalStore) LoadBotSkills(ctx context.Context, botID bots.BotID) ([]bots.Skill, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	root, err := s.requireRoot()
	if err != nil {
		return nil, err
	}
	bDir, err := s.botDir(root, botID)
	if err != nil {
		return nil, err
	}
	normBotID, _ := rules.NormalizeBotID(string(botID))
	return s.loadSkillsFromDir(ctx, filepath.Join(bDir, "skills"), normBotID)
}

func (s LocalStore) loadSkillsFromDir(ctx context.Context, skillsRoot string, ownerBotID bots.BotID) ([]bots.Skill, error) {
	entries, err := os.ReadDir(skillsRoot)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read skills directory: %w", err)
	}
	var out []bots.Skill
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !entry.IsDir() {
			continue
		}
		sid, ok := rules.NormalizeSkillID(entry.Name())
		if !ok {
			continue
		}
		data, found, err := readBoundedFile(filepath.Join(skillsRoot, entry.Name(), "SKILL.md"), bots.MaxSkillBytes)
		if err != nil {
			return nil, fmt.Errorf("read user skill %q: %w", sid, err)
		}
		if !found {
			continue
		}
		sk, err := bots.DecodeSkillMarkdown(sid, bots.SourceUser, data)
		if err != nil {
			return nil, fmt.Errorf("decode user skill %q: %w", sid, err)
		}
		sk.OwnerBotID = ownerBotID
		out = append(out, sk)
	}
	slices.SortFunc(out, func(a, b bots.Skill) int {
		return strings.Compare(string(a.ID), string(b.ID))
	})
	return out, nil
}

func (s LocalStore) ReadSoul(ctx context.Context, botID bots.BotID) (string, bool, error) {
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	root, err := s.requireRoot()
	if err != nil {
		return "", false, err
	}
	dir, err := s.botDir(root, botID)
	if err != nil {
		return "", false, err
	}
	data, found, err := readBoundedFile(filepath.Join(dir, "SOUL.md"), bots.MaxSoulBytes)
	if err != nil {
		return "", false, err
	}
	if !found {
		return "", false, nil
	}
	return strings.TrimSpace(string(data)), true, nil
}

func (s LocalStore) WriteSoul(ctx context.Context, botID bots.BotID, content string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if len(content) > bots.MaxSoulBytes {
		return "", fmt.Errorf("%w: SOUL.md exceeds %d bytes", bots.ErrSizeExceeded, bots.MaxSoulBytes)
	}
	root, err := s.requireRoot()
	if err != nil {
		return "", err
	}
	dir, err := s.botDir(root, botID)
	if err != nil {
		return "", err
	}
	target := filepath.Join(dir, "SOUL.md")
	if err := atomicPublishFile(target, []byte(strings.TrimRight(content, "\n")+"\n")); err != nil {
		return "", err
	}
	return target, nil
}

func (s LocalStore) WriteUserSkill(ctx context.Context, skill bots.Skill) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	raw, err := bots.EncodeSkillMarkdown(skill)
	if err != nil {
		return "", err
	}
	root, err := s.requireRoot()
	if err != nil {
		return "", err
	}
	dir, err := s.skillDir(root, skill.ID)
	if err != nil {
		return "", err
	}
	target := filepath.Join(dir, "SKILL.md")
	if err := atomicPublishFile(target, raw); err != nil {
		return "", err
	}
	return target, nil
}

func (s LocalStore) WriteBotSkill(ctx context.Context, botID bots.BotID, skill bots.Skill) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	raw, err := bots.EncodeSkillMarkdown(skill)
	if err != nil {
		return "", err
	}
	root, err := s.requireRoot()
	if err != nil {
		return "", err
	}
	bDir, err := s.botDir(root, botID)
	if err != nil {
		return "", err
	}
	normSkill, ok := rules.NormalizeSkillID(string(skill.ID))
	if !ok {
		return "", fmt.Errorf("%w: invalid skill id %q", bots.ErrInvalidDefinition, skill.ID)
	}
	target := filepath.Join(bDir, "skills", string(normSkill), "SKILL.md")
	if err := atomicPublishFile(target, raw); err != nil {
		return "", err
	}
	return target, nil
}

func (s LocalStore) ReadMemoryFile(ctx context.Context, botID bots.BotID, scope bots.MemoryScope, projectID string) (string, string, bool, error) {
	if err := ctx.Err(); err != nil {
		return "", "", false, err
	}
	root, err := s.requireRoot()
	if err != nil {
		return "", "", false, err
	}
	target, err := s.memoryFilePath(root, botID, scope, projectID)
	if err != nil {
		return "", "", false, err
	}
	data, found, err := readBoundedFile(target, bots.MaxBotMemoryBytes)
	if err != nil {
		return "", target, false, err
	}
	if !found {
		return "", target, false, nil
	}
	return string(data), target, true, nil
}

func (s LocalStore) WriteMemoryFile(ctx context.Context, botID bots.BotID, scope bots.MemoryScope, projectID string, content string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if len(content) > bots.MaxBotMemoryBytes {
		return "", fmt.Errorf("%w: bot memory exceeds %d bytes", bots.ErrSizeExceeded, bots.MaxBotMemoryBytes)
	}
	root, err := s.requireRoot()
	if err != nil {
		return "", err
	}
	target, err := s.memoryFilePath(root, botID, scope, projectID)
	if err != nil {
		return "", err
	}
	if err := atomicPublishFile(target, []byte(content)); err != nil {
		return "", err
	}
	return target, nil
}

func (s LocalStore) ReadLocalMappings(ctx context.Context) (bots.LocalMappingConfig, bool, error) {
	if err := ctx.Err(); err != nil {
		return bots.LocalMappingConfig{}, false, err
	}
	root, err := s.requireRoot()
	if err != nil {
		return bots.LocalMappingConfig{}, false, err
	}
	data, found, err := readBoundedFile(filepath.Join(root, "bot-mappings.yaml"), bots.MaxYAMLFileBytes)
	if err != nil {
		return bots.LocalMappingConfig{}, false, fmt.Errorf("read bot-mappings.yaml: %w", err)
	}
	if !found {
		return bots.LocalMappingConfig{SchemaVersion: bots.CurrentMappingSchemaVersion}, false, nil
	}
	cfg, err := bots.DecodeLocalMappings(data)
	if err != nil {
		return bots.LocalMappingConfig{}, true, err
	}
	return cfg, true, nil
}

func (s LocalStore) WriteLocalMappings(ctx context.Context, cfg bots.LocalMappingConfig) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	raw, err := bots.EncodeLocalMappings(cfg)
	if err != nil {
		return err
	}
	root, err := s.requireRoot()
	if err != nil {
		return err
	}
	return atomicPublishFile(filepath.Join(root, "bot-mappings.yaml"), raw)
}

func readBoundedFile(path string, maxBytes int) ([]byte, bool, error) {
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, false, fmt.Errorf("%w: refusing symlink %s", bots.ErrSymlinkEscape, path)
	}
	if !info.Mode().IsRegular() {
		return nil, false, fmt.Errorf("%w: %s is not a regular file", bots.ErrInvalidDefinition, path)
	}
	if info.Size() > int64(maxBytes) {
		return nil, false, fmt.Errorf("%w: %s exceeds %d bytes", bots.ErrSizeExceeded, path, maxBytes)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, int64(maxBytes)+1))
	if err != nil {
		return nil, false, err
	}
	if len(data) > maxBytes {
		return nil, false, fmt.Errorf("%w: %s exceeds %d bytes", bots.ErrSizeExceeded, path, maxBytes)
	}
	return data, true, nil
}

// atomicPublishFile writes data to an exclusive 0600 temp file in target's
// directory, fsyncs, closes, and atomically renames over target. Failure removes
// only the temp file and leaves any existing target untouched.
func atomicPublishFile(target string, data []byte) error {
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	dirInfo, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !dirInfo.IsDir() || dirInfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%w: target directory %s is not a real directory", bots.ErrSymlinkEscape, dir)
	}
	if info, err := os.Lstat(target); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: refusing to overwrite symlink %s", bots.ErrSymlinkEscape, target)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	tmp, err := os.CreateTemp(dir, ".conduit-tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanupTmp := func() error {
		if rmErr := os.Remove(tmpName); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
			return rmErr
		}
		return nil
	}

	writeErr := writeSyncClose(tmp, data)
	if writeErr != nil {
		return errors.Join(writeErr, cleanupTmp())
	}
	if err := os.Rename(tmpName, target); err != nil {
		return errors.Join(err, cleanupTmp())
	}
	return nil
}

func writeSyncClose(f *os.File, data []byte) (err error) {
	defer func() { err = errors.Join(err, f.Close()) }()
	n, err := f.Write(data)
	if err != nil {
		return err
	}
	if n != len(data) {
		return io.ErrShortWrite
	}
	return f.Sync()
}
