package pminfra

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/MartinAndreev/conduit/internal/plugins"
)

const (
	maxSpecScanDirs    = 200
	maxSpecFileBytes   = 256 * 1024
	specCommentOpenRe  = `^<!--\s*conduit-comment\s+id=([^\s]+)\s+author=([^\s]+)\s+created=([^\s]+)\s*-->$`
	specCommentCloseRe = `^<!--\s*/conduit-comment\s*-->$`
	specStatusMarkerRe = `(?m)^<!--\s*conduit-status:\s*([^\s>]+)\s*-->$`
)

var (
	reSpecCommentOpen  = regexp.MustCompile(specCommentOpenRe)
	reSpecCommentClose = regexp.MustCompile(specCommentCloseRe)
	reSpecStatusMarker = regexp.MustCompile(specStatusMarkerRe)
	reTaskLine         = regexp.MustCompile(`^(\s*[-*]\s+)\[([ xX~/])\]\s+(.*)$`)
	reLeadingNum       = regexp.MustCompile(`^(\d+)`)
)

// SpecTaskItem represents one checkbox task item parsed from a Spec Kit `tasks.md`.
type SpecTaskItem struct {
	Index      int    `json:"index"`
	Line       int    `json:"line"`
	Text       string `json:"text"`
	Status     string `json:"status"` // pending | in_progress | done
	Section    string `json:"section,omitempty"`
}

// SpecTaskProgress summarizes `tasks.md` completion metrics for a spec story.
type SpecTaskProgress struct {
	Total      int            `json:"total"`
	Done       int            `json:"done"`
	InProgress int            `json:"in_progress"`
	Percent    int            `json:"percent"`
	Items      []SpecTaskItem `json:"items,omitempty"`
}

// SpecKitOptions configures the local file-based GitHub Spec Kit PMProvider.
type SpecKitOptions struct {
	DefaultRoot string
	Now         func() time.Time
}

// SpecKitProvider implements plugins.PMProvider by reading `.specify/` and
// `specs/` directories inside a project repository, computing `tasks.md`
// progress, and persisting inline comments in `<specDir>/comments.md`.
type SpecKitProvider struct {
	defaultRoot string
	now         func() time.Time
}

var _ plugins.PMProvider = (*SpecKitProvider)(nil)

// NewSpecKitProvider creates a GitHub Spec Kit file-based PMProvider.
func NewSpecKitProvider(opts SpecKitOptions) *SpecKitProvider {
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	return &SpecKitProvider{
		defaultRoot: strings.TrimSpace(opts.DefaultRoot),
		now:         nowFn,
	}
}

func (p *SpecKitProvider) ProviderInfo(_ context.Context) (plugins.ProviderInfo, error) {
	return plugins.ProviderInfo{
		PluginID:     "conduit.speckit",
		ProviderName: "speckit",
		Capabilities: []plugins.ProviderCapability{plugins.CapabilityPM},
		Version:      "1.0.0",
		Healthy:      true,
	}, nil
}

// ListStories scans `<projectRoot>/.specify/specs`, `<projectRoot>/.specify`,
// and `<projectRoot>/specs` for spec directories containing `spec.md` or `tasks.md`.
// filter.ProjectKey carries the repository root path (falling back to DefaultRoot).
func (p *SpecKitProvider) ListStories(_ context.Context, filter plugins.StoryFilter) ([]plugins.Story, error) {
	root, err := p.resolveRoot(filter.ProjectKey)
	if err != nil {
		return nil, err
	}
	dirs := discoverSpecDirs(root)
	limit := filter.Limit
	if limit <= 0 || limit > maxSpecScanDirs {
		limit = maxSpecScanDirs
	}
	q := strings.ToLower(strings.TrimSpace(filter.Query))
	statusFilter := strings.ToLower(strings.TrimSpace(filter.Status))

	stories := make([]plugins.Story, 0, len(dirs))
	for _, relDir := range dirs {
		story, rerr := p.readSpecStory(root, relDir)
		if rerr != nil {
			continue
		}
		if statusFilter != "" && !strings.EqualFold(story.StatusKind, statusFilter) && !strings.EqualFold(story.Status, statusFilter) {
			continue
		}
		if q != "" {
			hay := strings.ToLower(story.Key + " " + story.Title + " " + story.Description)
			if !strings.Contains(hay, q) {
				continue
			}
		}
		stories = append(stories, story)
		if len(stories) >= limit {
			break
		}
	}
	return stories, nil
}

// GetStory reads a single Spec Kit story. storyID may be formatted as
// `<relPath>` (using DefaultRoot) or `<projectRoot>::<relPath>` for multi-project safety.
func (p *SpecKitProvider) GetStory(_ context.Context, storyID string) (plugins.Story, error) {
	root, relDir, err := p.splitStoryID(storyID)
	if err != nil {
		return plugins.Story{}, err
	}
	return p.readSpecStory(root, relDir)
}

func (p *SpecKitProvider) ListComments(_ context.Context, storyID string) ([]plugins.StoryComment, error) {
	root, relDir, err := p.splitStoryID(storyID)
	if err != nil {
		return nil, err
	}
	specDir, err := safeJoinWithin(root, relDir)
	if err != nil {
		return nil, err
	}
	raw, rerr := readLimitedFile(filepath.Join(specDir, "comments.md"))
	if errors.Is(rerr, os.ErrNotExist) {
		return []plugins.StoryComment{}, nil
	}
	if rerr != nil {
		return nil, rerr
	}
	return parseSpecComments(relDir, string(raw)), nil
}

func (p *SpecKitProvider) AddComment(_ context.Context, storyID string, body string) (plugins.StoryComment, error) {
	text := strings.TrimSpace(body)
	if text == "" {
		return plugins.StoryComment{}, errors.New("comment body is required")
	}
	root, relDir, err := p.splitStoryID(storyID)
	if err != nil {
		return plugins.StoryComment{}, err
	}
	specDir, err := safeJoinWithin(root, relDir)
	if err != nil {
		return plugins.StoryComment{}, err
	}
	if info, statErr := os.Stat(specDir); statErr != nil || !info.IsDir() {
		return plugins.StoryComment{}, fmt.Errorf("spec directory %q not found", relDir)
	}
	commentID := newSpecCommentID()
	createdAt := p.now().UTC()
	comment := plugins.StoryComment{
		ID:        commentID,
		StoryID:   relDir,
		Author:    "Conduit",
		Body:      text,
		CreatedAt: createdAt,
	}

	// Sanitize marker sequences inside body so untrusted text cannot forge comment boundaries.
	safeBody := strings.ReplaceAll(text, "<!--", "&lt;!--")
	block := fmt.Sprintf(
		"\n<!-- conduit-comment id=%s author=%s created=%s -->\n%s\n<!-- /conduit-comment -->\n",
		comment.ID,
		"Conduit",
		createdAt.Format(time.RFC3339),
		safeBody,
	)

	commentsPath := filepath.Join(specDir, "comments.md")
	existing, rerr := readLimitedFile(commentsPath)
	if rerr != nil && !errors.Is(rerr, os.ErrNotExist) {
		return plugins.StoryComment{}, rerr
	}
	var out string
	if len(existing) == 0 {
		out = "# Comments\n" + block
	} else {
		out = strings.TrimRight(string(existing), "\n") + "\n" + block
	}
	if err := os.WriteFile(commentsPath, []byte(out), 0o644); err != nil {
		return plugins.StoryComment{}, err
	}
	return comment, nil
}

func (p *SpecKitProvider) TransitionStory(_ context.Context, storyID string, status string) (plugins.Story, error) {
	target := strings.TrimSpace(status)
	if target == "" {
		return plugins.Story{}, errors.New("target status is required")
	}
	root, relDir, err := p.splitStoryID(storyID)
	if err != nil {
		return plugins.Story{}, err
	}
	specDir, err := safeJoinWithin(root, relDir)
	if err != nil {
		return plugins.Story{}, err
	}
	specPath := filepath.Join(specDir, "spec.md")
	raw, rerr := readLimitedFile(specPath)
	if rerr != nil {
		return plugins.Story{}, fmt.Errorf("read spec.md for transition: %w", rerr)
	}
	kind := canonicalTargetKind(target)
	marker := fmt.Sprintf("<!-- conduit-status: %s -->", kind)
	content := string(raw)
	if reSpecStatusMarker.MatchString(content) {
		content = reSpecStatusMarker.ReplaceAllString(content, marker)
	} else {
		content = strings.TrimRight(content, "\n") + "\n\n" + marker + "\n"
	}
	if err := os.WriteFile(specPath, []byte(content), 0o644); err != nil {
		return plugins.Story{}, err
	}
	return p.readSpecStory(root, relDir)
}

// ToggleTask checks or unchecks a checkbox item by zero-based task index inside
// the spec directory's `tasks.md` and returns the updated story snapshot.
func (p *SpecKitProvider) ToggleTask(_ context.Context, storyID string, taskIndex int, done bool) (plugins.Story, error) {
	if taskIndex < 0 {
		return plugins.Story{}, errors.New("task_index must be non-negative")
	}
	root, relDir, err := p.splitStoryID(storyID)
	if err != nil {
		return plugins.Story{}, err
	}
	specDir, err := safeJoinWithin(root, relDir)
	if err != nil {
		return plugins.Story{}, err
	}
	tasksPath := filepath.Join(specDir, "tasks.md")
	raw, rerr := readLimitedFile(tasksPath)
	if rerr != nil {
		return plugins.Story{}, fmt.Errorf("read tasks.md: %w", rerr)
	}
	lines := strings.Split(string(raw), "\n")
	seen := 0
	updated := false
	for i, line := range lines {
		m := reTaskLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		if seen == taskIndex {
			mark := " "
			if done {
				mark = "x"
			}
			lines[i] = fmt.Sprintf("%s[%s] %s", m[1], mark, m[3])
			updated = true
			break
		}
		seen++
	}
	if !updated {
		return plugins.Story{}, fmt.Errorf("task index %d not found in tasks.md", taskIndex)
	}
	if err := os.WriteFile(tasksPath, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		return plugins.Story{}, err
	}
	return p.readSpecStory(root, relDir)
}

// ParseTasksMarkdown extracts structured checklist items and completion metrics
// from a GitHub Spec Kit `tasks.md` document.
func ParseTasksMarkdown(content string) SpecTaskProgress {
	var progress SpecTaskProgress
	currentSection := ""
	lines := strings.Split(content, "\n")
	for idx, rawLine := range lines {
		trimmed := strings.TrimSpace(rawLine)
		if strings.HasPrefix(trimmed, "#") {
			currentSection = strings.TrimSpace(strings.TrimLeft(trimmed, "#"))
			continue
		}
		m := reTaskLine.FindStringSubmatch(rawLine)
		if m == nil {
			continue
		}
		mark := m[2]
		text := strings.TrimSpace(m[3])
		status := "pending"
		switch mark {
		case "x", "X":
			status = "done"
			progress.Done++
		case "~", "/":
			status = "in_progress"
			progress.InProgress++
		}
		progress.Items = append(progress.Items, SpecTaskItem{
			Index:   len(progress.Items),
			Line:    idx + 1,
			Text:    text,
			Status:  status,
			Section: currentSection,
		})
	}
	progress.Total = len(progress.Items)
	if progress.Total > 0 {
		progress.Percent = (progress.Done * 100) / progress.Total
	}
	return progress
}

func (p *SpecKitProvider) readSpecStory(root, relDir string) (plugins.Story, error) {
	specDir, err := safeJoinWithin(root, relDir)
	if err != nil {
		return plugins.Story{}, err
	}
	specBytes, specErr := readLimitedFile(filepath.Join(specDir, "spec.md"))
	tasksBytes, tasksErr := readLimitedFile(filepath.Join(specDir, "tasks.md"))
	if errors.Is(specErr, os.ErrNotExist) && errors.Is(tasksErr, os.ErrNotExist) {
		return plugins.Story{}, fmt.Errorf("spec %q has neither spec.md nor tasks.md", relDir)
	}

	specContent := string(specBytes)
	tasksProgress := ParseTasksMarkdown(string(tasksBytes))

	baseName := filepath.Base(relDir)
	title := extractMarkdownTitle(specContent)
	if title == "" {
		title = humanizeSpecSlug(baseName)
	}
	key := deriveSpecKey(baseName)
	statusKind, statusLabel := deriveSpecStatus(specContent, tasksProgress)

	var updatedAt *time.Time
	for _, fname := range []string{"spec.md", "tasks.md", "plan.md"} {
		if fi, serr := os.Stat(filepath.Join(specDir, fname)); serr == nil {
			mod := fi.ModTime().UTC()
			if updatedAt == nil || mod.After(*updatedAt) {
				t := mod
				updatedAt = &t
			}
		}
	}

	meta := map[string]string{
		"provider":          "speckit",
		"spec_dir":          relDir,
		"tasks_total":       strconv.Itoa(tasksProgress.Total),
		"tasks_done":        strconv.Itoa(tasksProgress.Done),
		"tasks_in_progress": strconv.Itoa(tasksProgress.InProgress),
		"tasks_percent":     strconv.Itoa(tasksProgress.Percent),
	}
	if specErr == nil {
		meta["spec_path"] = filepath.ToSlash(filepath.Join(relDir, "spec.md"))
	}
	if tasksErr == nil {
		meta["tasks_path"] = filepath.ToSlash(filepath.Join(relDir, "tasks.md"))
	}
	if len(tasksProgress.Items) > 0 {
		if encoded, merr := json.Marshal(tasksProgress.Items); merr == nil {
			meta["tasks_json"] = string(encoded)
		}
	}

	labels := []string{"spec-kit"}
	if tasksProgress.Total > 0 {
		labels = append(labels, fmt.Sprintf("%d/%d tasks", tasksProgress.Done, tasksProgress.Total))
	}

	desc := specContent
	if strings.TrimSpace(desc) == "" && len(tasksBytes) > 0 {
		desc = string(tasksBytes)
	}

	return plugins.Story{
		ID:          filepath.ToSlash(relDir),
		Key:         key,
		Title:       title,
		Description: desc,
		Status:      statusLabel,
		StatusKind:  statusKind,
		Priority:    3,
		Team:        "Spec Kit",
		Labels:      labels,
		Metadata:    meta,
		UpdatedAt:   updatedAt,
	}, nil
}

func (p *SpecKitProvider) resolveRoot(projectRoot string) (string, error) {
	root := strings.TrimSpace(projectRoot)
	if root == "" {
		root = p.defaultRoot
	}
	if root == "" {
		return "", errors.New("speckit requires a project root path")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("resolve project root: %w", err)
	}
	return resolved, nil
}

func (p *SpecKitProvider) splitStoryID(storyID string) (string, string, error) {
	trimmed := strings.TrimSpace(storyID)
	if trimmed == "" {
		return "", "", errors.New("speckit story_id is required")
	}
	if idx := strings.Index(trimmed, "::"); idx >= 0 {
		rootPart := trimmed[:idx]
		relPart := trimmed[idx+2:]
		root, err := p.resolveRoot(rootPart)
		if err != nil {
			return "", "", err
		}
		return root, relPart, nil
	}
	root, err := p.resolveRoot("")
	if err != nil {
		return "", "", err
	}
	return root, trimmed, nil
}

func discoverSpecDirs(root string) []string {
	candidates := []string{
		filepath.Join(".specify", "specs"),
		".specify",
		"specs",
	}
	seen := make(map[string]bool)
	var found []string

	for _, baseRel := range candidates {
		baseAbs, err := safeJoinWithin(root, baseRel)
		if err != nil {
			continue
		}
		entries, err := os.ReadDir(baseAbs)
		if err != nil {
			continue
		}
		for _, ent := range entries {
			if !ent.IsDir() || strings.HasPrefix(ent.Name(), ".") {
				continue
			}
			rel := filepath.ToSlash(filepath.Join(baseRel, ent.Name()))
			if seen[rel] {
				continue
			}
			dirAbs, jerr := safeJoinWithin(root, rel)
			if jerr != nil {
				continue
			}
			hasSpec := fileExists(filepath.Join(dirAbs, "spec.md"))
			hasTasks := fileExists(filepath.Join(dirAbs, "tasks.md"))
			if !hasSpec && !hasTasks {
				continue
			}
			seen[rel] = true
			found = append(found, rel)
			if len(found) >= maxSpecScanDirs {
				sort.Strings(found)
				return found
			}
		}
	}
	sort.Strings(found)
	return found
}

func safeJoinWithin(root, rel string) (string, error) {
	cleaned := filepath.Clean(filepath.FromSlash(strings.TrimSpace(rel)))
	if cleaned == "" || cleaned == "." || filepath.IsAbs(cleaned) || strings.HasPrefix(cleaned, "..") {
		return "", fmt.Errorf("invalid spec path %q", rel)
	}
	joined := filepath.Join(root, cleaned)
	relCheck, err := filepath.Rel(root, joined)
	if err != nil || strings.HasPrefix(relCheck, "..") || filepath.IsAbs(relCheck) {
		return "", fmt.Errorf("spec path %q escapes project root", rel)
	}
	// If the path already exists, verify symlinks do not escape root.
	if resolved, err := filepath.EvalSymlinks(joined); err == nil {
		rCheck, rerr := filepath.Rel(root, resolved)
		if rerr != nil || strings.HasPrefix(rCheck, "..") || filepath.IsAbs(rCheck) {
			return "", fmt.Errorf("spec symlink %q escapes project root", rel)
		}
		return resolved, nil
	}
	return joined, nil
}

func readLimitedFile(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, os.ErrNotExist
	}
	if info.Size() > maxSpecFileBytes {
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		buf := make([]byte, maxSpecFileBytes)
		n, _ := f.Read(buf)
		return buf[:n], nil
	}
	return os.ReadFile(path)
}

func fileExists(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && !fi.IsDir()
}

func extractMarkdownTitle(content string) string {
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "# ") {
			return strings.TrimSpace(strings.TrimPrefix(trimmed, "# "))
		}
	}
	return ""
}

func deriveSpecKey(dirName string) string {
	if m := reLeadingNum.FindStringSubmatch(dirName); len(m) == 2 {
		return "SPEC-" + m[1]
	}
	clean := strings.ToUpper(strings.ReplaceAll(dirName, "_", "-"))
	if len(clean) > 16 {
		clean = clean[:16]
	}
	return "SPEC-" + clean
}

func humanizeSpecSlug(dirName string) string {
	return strings.ReplaceAll(strings.ReplaceAll(dirName, "-", " "), "_", " ")
}

func deriveSpecStatus(specContent string, progress SpecTaskProgress) (string, string) {
	if m := reSpecStatusMarker.FindStringSubmatch(specContent); len(m) == 2 {
		kind := canonicalTargetKind(m[1])
		return kind, specStatusLabel(kind)
	}
	if progress.Total > 0 {
		if progress.Done == progress.Total {
			return "done", "Done"
		}
		if progress.Done > 0 || progress.InProgress > 0 {
			return "in_progress", "In Progress"
		}
	}
	lower := strings.ToLower(specContent)
	if strings.Contains(lower, "status: in review") || strings.Contains(lower, "статус: in review") {
		return "in_review", "In Review"
	}
	if strings.Contains(lower, "status: done") || strings.Contains(lower, "status: completed") {
		return "done", "Done"
	}
	return "backlog", "Backlog"
}

func specStatusLabel(kind string) string {
	switch kind {
	case "done":
		return "Done"
	case "in_review":
		return "In Review"
	case "in_progress":
		return "In Progress"
	default:
		return "Backlog"
	}
}

func parseSpecComments(storyID, content string) []plugins.StoryComment {
	lines := strings.Split(content, "\n")
	var out []plugins.StoryComment
	var current *plugins.StoryComment
	var bodyLines []string

	for _, line := range lines {
		if m := reSpecCommentOpen.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			ts, _ := time.Parse(time.RFC3339, m[3])
			current = &plugins.StoryComment{
				ID:        m[1],
				StoryID:   storyID,
				Author:    m[2],
				CreatedAt: ts,
			}
			bodyLines = nil
			continue
		}
		if reSpecCommentClose.MatchString(strings.TrimSpace(line)) && current != nil {
			current.Body = strings.TrimSpace(strings.Join(bodyLines, "\n"))
			out = append(out, *current)
			current = nil
			bodyLines = nil
			continue
		}
		if current != nil {
			bodyLines = append(bodyLines, line)
		}
	}
	return out
}

func newSpecCommentID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "sc-" + hex.EncodeToString(b[:])
}
