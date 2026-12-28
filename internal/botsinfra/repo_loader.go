package botsinfra

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/MartinAndreev/conduit/internal/bots"
	"github.com/MartinAndreev/conduit/internal/bots/rules"
)

const maxRepoManifestFileBytes = bots.MaxSkillBytes

// RepoLoader safely scans <repoRoot>/.conduit/ for shared bot profiles,
// groups.yaml, and SKILL.md skills, computing a deterministic SHA-256
// fingerprint over every file under .conduit/ for trust verification.
type RepoLoader struct{}

var _ bots.RepoLoader = RepoLoader{}

func (RepoLoader) LoadRepoManifest(ctx context.Context, repoRoot string) (bots.RepoManifest, error) {
	if err := ctx.Err(); err != nil {
		return bots.RepoManifest{}, err
	}
	if strings.TrimSpace(repoRoot) == "" || !filepath.IsAbs(repoRoot) {
		return bots.RepoManifest{}, fmt.Errorf("%w: repo root must be an absolute path", bots.ErrInvalidDefinition)
	}
	canonicalRoot, err := filepath.EvalSymlinks(filepath.Clean(repoRoot))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return bots.RepoManifest{Present: false, RepoRoot: filepath.Clean(repoRoot)}, nil
		}
		return bots.RepoManifest{}, fmt.Errorf("resolve repo root: %w", err)
	}

	conduitDir := filepath.Join(canonicalRoot, ".conduit")
	info, err := os.Lstat(conduitDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return bots.RepoManifest{Present: false, RepoRoot: canonicalRoot}, nil
		}
		return bots.RepoManifest{}, fmt.Errorf("stat .conduit directory: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return bots.RepoManifest{}, fmt.Errorf("%w: .conduit directory must not be a symlink", bots.ErrSymlinkEscape)
	}
	if !info.IsDir() {
		return bots.RepoManifest{}, fmt.Errorf("%w: .conduit is not a directory", bots.ErrInvalidDefinition)
	}

	type fileRecord struct {
		relPath string
		data    []byte
	}
	var records []fileRecord

	err = filepath.WalkDir(conduitDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if p == conduitDir {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: symlink %s inside .conduit/ is forbidden", bots.ErrSymlinkEscape, p)
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%w: non-regular entry %s inside .conduit/", bots.ErrInvalidDefinition, p)
		}
		resolved, err := filepath.EvalSymlinks(p)
		if err != nil {
			return err
		}
		if !isWithinRoot(resolved, conduitDir) {
			return fmt.Errorf("%w: %s resolves outside .conduit/", bots.ErrSymlinkEscape, p)
		}
		data, err := readRepoFileBounded(p, maxRepoManifestFileBytes)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(conduitDir, p)
		if err != nil {
			return err
		}
		records = append(records, fileRecord{
			relPath: filepath.ToSlash(rel),
			data:    data,
		})
		return nil
	})
	if err != nil {
		return bots.RepoManifest{}, err
	}

	if len(records) == 0 {
		return bots.RepoManifest{Present: false, RepoRoot: canonicalRoot}, nil
	}

	slices.SortFunc(records, func(a, b fileRecord) int {
		return strings.Compare(a.relPath, b.relPath)
	})

	// Compute deterministic SHA-256 fingerprint over all .conduit/ files.
	h := sha256.New()
	filePaths := make([]string, 0, len(records))
	byPath := make(map[string][]byte, len(records))
	for _, rec := range records {
		fmt.Fprintf(h, "file:%d:%s\nbytes:%d:", len(rec.relPath), rec.relPath, len(rec.data))
		h.Write(rec.data)
		h.Write([]byte("\n"))
		filePaths = append(filePaths, rec.relPath)
		byPath[rec.relPath] = rec.data
	}
	manifestHash := "sha256:" + hex.EncodeToString(h.Sum(nil))

	// Parse bots/<bot-id>/{bot.yaml,SOUL.md}, skills/<skill-id>/SKILL.md, groups.yaml.
	botDirs := make(map[string]struct{})
	skillDirs := make(map[string]struct{})
	for _, rel := range filePaths {
		parts := strings.Split(rel, "/")
		if len(parts) == 3 && parts[0] == "bots" && (parts[2] == "bot.yaml" || parts[2] == "SOUL.md") {
			botDirs[parts[1]] = struct{}{}
		}
		if len(parts) == 3 && parts[0] == "skills" && parts[2] == "SKILL.md" {
			skillDirs[parts[1]] = struct{}{}
		}
	}

	botNames := make([]string, 0, len(botDirs))
	for name := range botDirs {
		botNames = append(botNames, name)
	}
	slices.Sort(botNames)

	repoBots := make([]bots.BotProfile, 0, len(botNames))
	for _, name := range botNames {
		bid, ok := rules.NormalizeBotID(name)
		if !ok {
			return bots.RepoManifest{}, fmt.Errorf("%w: invalid repo bot directory name %q", bots.ErrInvalidDefinition, name)
		}
		yamlData, hasYAML := byPath["bots/"+name+"/bot.yaml"]
		soulData, hasSoul := byPath["bots/"+name+"/SOUL.md"]
		var profile bots.BotProfile
		if hasYAML {
			p, err := bots.DecodeBotProfile(bid, bots.SourceRepo, yamlData)
			if err != nil {
				return bots.RepoManifest{}, fmt.Errorf("decode repo bot %q: %w", bid, err)
			}
			profile = p
		} else {
			profile = bots.BotProfile{ID: bid, Source: bots.SourceRepo}
		}
		if hasSoul {
			if len(soulData) > bots.MaxSoulBytes {
				return bots.RepoManifest{}, fmt.Errorf("%w: repo bot %q SOUL.md exceeds %d bytes", bots.ErrSizeExceeded, bid, bots.MaxSoulBytes)
			}
			profile.Soul = strings.TrimSpace(string(soulData))
		}
		if err := bots.ValidateBotProfile(profile); err != nil {
			return bots.RepoManifest{}, fmt.Errorf("validate repo bot %q: %w", bid, err)
		}
		repoBots = append(repoBots, profile)
	}

	var repoGroups []bots.BotGroup
	if gData, ok := byPath["groups.yaml"]; ok {
		groups, err := bots.DecodeGroupsFile(bots.SourceRepo, gData)
		if err != nil {
			return bots.RepoManifest{}, fmt.Errorf("decode repo groups.yaml: %w", err)
		}
		repoGroups = groups
	}

	skillNames := make([]string, 0, len(skillDirs))
	for name := range skillDirs {
		skillNames = append(skillNames, name)
	}
	slices.Sort(skillNames)

	repoSkills := make([]bots.Skill, 0, len(skillNames))
	for _, name := range skillNames {
		sid, ok := rules.NormalizeSkillID(name)
		if !ok {
			return bots.RepoManifest{}, fmt.Errorf("%w: invalid repo skill directory name %q", bots.ErrInvalidDefinition, name)
		}
		sk, err := bots.DecodeSkillMarkdown(sid, bots.SourceRepo, byPath["skills/"+name+"/SKILL.md"])
		if err != nil {
			return bots.RepoManifest{}, fmt.Errorf("decode repo skill %q: %w", sid, err)
		}
		repoSkills = append(repoSkills, sk)
	}

	return bots.RepoManifest{
		Present:      len(repoBots) > 0 || len(repoGroups) > 0 || len(repoSkills) > 0,
		RepoRoot:     canonicalRoot,
		ManifestHash: manifestHash,
		Files:        filePaths,
		Bots:         repoBots,
		Groups:       repoGroups,
		Skills:       repoSkills,
	}, nil
}

func isWithinRoot(target, root string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func readRepoFileBounded(path string, maxBytes int) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if info.Size() > int64(maxBytes) {
		return nil, fmt.Errorf("%w: %s exceeds %d bytes", bots.ErrSizeExceeded, path, maxBytes)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, int64(maxBytes)+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxBytes {
		return nil, fmt.Errorf("%w: %s exceeds %d bytes", bots.ErrSizeExceeded, path, maxBytes)
	}
	return data, nil
}
