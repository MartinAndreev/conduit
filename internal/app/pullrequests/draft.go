package pullrequests

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/MartinAndreev/conduit/internal/memory/redaction"
)

// PRDiffSummary holds bounded Git context used to draft a PR title & body.
type PRDiffSummary struct {
	BaseRef    string
	HeadRef    string
	Commits    string
	DiffStat   string
	DiffPatch  string
	StatusHint string
}

// DiffContextProvider is optionally implemented by RemoteDetectorPort adapters
// to extract local commit and diff context for AI PR drafting.
type DiffContextProvider interface {
	PRDiffContext(ctx context.Context, repoRoot, baseBranch, headBranch string) (PRDiffSummary, error)
}

// DraftGeneratorPort runs a lightweight read-only prompt against the assistant
// model to generate text without coupling pullrequests to chat internals.
type DraftGeneratorPort interface {
	GenerateText(ctx context.Context, projectID, prompt string) (text string, modelID string, err error)
}

// GeneratePRDraftRequest asks the assistant model to draft a PR title & body
// from the branch commits and diff.
type GeneratePRDraftRequest struct {
	ProjectID    string
	ThreadID     string
	WorktreeID   string
	HeadBranch   string
	BaseBranch   string
	CurrentTitle string
	CurrentBody  string
}

// GeneratePRDraftResult is the generated PR title and markdown description.
type GeneratePRDraftResult struct {
	Title   string `json:"title"`
	Body    string `json:"body"`
	ModelID string `json:"model_id,omitempty"`
}

// GeneratePRDraft inspects the local branch commits & diff between base and
// head and uses the configured assistant model to draft a crisp PR title and
// markdown description.
func (s *Service) GeneratePRDraft(ctx context.Context, req GeneratePRDraftRequest) (GeneratePRDraftResult, error) {
	projectID := strings.TrimSpace(req.ProjectID)
	if projectID == "" {
		return GeneratePRDraftResult{}, fmt.Errorf("%w: project_id is required", ErrInvalidRequest)
	}
	if s.draftGenerator == nil {
		return GeneratePRDraftResult{}, errors.New("assistant draft generator is unavailable")
	}
	repoRoot, detectedBranch, detectedBase, _, err := s.resolveWorkspaceContext(ctx, projectID, req.ThreadID, req.WorktreeID, req.HeadBranch)
	if err != nil {
		return GeneratePRDraftResult{}, err
	}
	head := strings.TrimSpace(req.HeadBranch)
	if head == "" {
		head = detectedBranch
	}
	base := strings.TrimSpace(req.BaseBranch)
	if base == "" {
		base = detectedBase
	}

	var diff PRDiffSummary
	if provider, ok := s.remotes.(DiffContextProvider); ok {
		d, derr := provider.PRDiffContext(ctx, repoRoot, base, head)
		if derr == nil {
			diff = d
		}
	}

	red := redaction.Policy{}
	diff.Commits = red.Redact(diff.Commits).Text
	diff.DiffStat = red.Redact(diff.DiffStat).Text
	diff.DiffPatch = red.Redact(diff.DiffPatch).Text
	diff.StatusHint = red.Redact(diff.StatusHint).Text

	prompt := buildPRDraftPrompt(head, base, strings.TrimSpace(req.CurrentTitle), strings.TrimSpace(req.CurrentBody), diff)
	raw, modelID, err := s.draftGenerator.GenerateText(ctx, projectID, prompt)
	if err != nil {
		return GeneratePRDraftResult{}, err
	}
	title, body := parseGeneratedPRDraft(raw, head, strings.TrimSpace(req.CurrentTitle))
	if title == "" && body == "" {
		return GeneratePRDraftResult{}, errors.New("assistant returned an empty pull request draft")
	}
	return GeneratePRDraftResult{
		Title:   title,
		Body:    body,
		ModelID: modelID,
	}, nil
}

func buildPRDraftPrompt(head, base, currentTitle, currentBody string, diff PRDiffSummary) string {
	var b strings.Builder
	b.WriteString("You are drafting a GitHub/GitLab Pull Request title and description from local Git changes.\n")
	b.WriteString("Return ONLY valid JSON with this exact shape (no markdown code fence, no commentary):\n")
	b.WriteString(`{"title":"...","body":"..."}`)
	b.WriteString("\n\nGuidelines:\n")
	b.WriteString("- title: concise conventional-commit style PR title (<= 90 chars), preserving any ticket key from commits or branch name.\n")
	b.WriteString("- body: clear, scannable Markdown with sections `## Summary`, `## Changes`, and `## Verification` (bullet points, concrete facts only from the commits/diff — do not invent tests that were not run).\n")
	b.WriteString("- Write in clear English unless the commit messages or existing draft are in another language.\n\n")
	fmt.Fprintf(&b, "Head branch: %s\nBase branch: %s\n", head, base)
	if currentTitle != "" {
		fmt.Fprintf(&b, "Existing title draft: %s\n", currentTitle)
	}
	if currentBody != "" {
		fmt.Fprintf(&b, "Existing body draft:\n%s\n", currentBody)
	}
	if diff.Commits != "" {
		b.WriteString("\nCommits:\n")
		b.WriteString(diff.Commits)
		b.WriteString("\n")
	}
	if diff.DiffStat != "" {
		b.WriteString("\nDiff stat:\n")
		b.WriteString(diff.DiffStat)
		b.WriteString("\n")
	}
	if diff.DiffPatch != "" {
		b.WriteString("\nDiff excerpt:\n")
		b.WriteString(diff.DiffPatch)
		b.WriteString("\n")
	}
	if diff.StatusHint != "" {
		b.WriteString("\nUncommitted working tree status:\n")
		b.WriteString(diff.StatusHint)
		b.WriteString("\n")
	}
	return b.String()
}

func parseGeneratedPRDraft(raw, headBranch, fallbackTitle string) (title, body string) {
	cleaned := strings.TrimSpace(raw)
	if cleaned == "" {
		return "", ""
	}
	// Strip outer markdown code fence if present.
	if strings.HasPrefix(cleaned, "```") {
		lines := strings.Split(cleaned, "\n")
		if len(lines) >= 3 && strings.HasPrefix(strings.TrimSpace(lines[len(lines)-1]), "```") {
			cleaned = strings.TrimSpace(strings.Join(lines[1:len(lines)-1], "\n"))
		}
	}
	var parsed struct {
		Title string `json:"title"`
		Body  string `json:"body"`
	}
	// Try direct JSON parse, or extract first {...} object if wrapped in prose.
	if err := json.Unmarshal([]byte(cleaned), &parsed); err == nil && (strings.TrimSpace(parsed.Title) != "" || strings.TrimSpace(parsed.Body) != "") {
		return strings.TrimSpace(parsed.Title), strings.TrimSpace(parsed.Body)
	}
	if start := strings.IndexByte(cleaned, '{'); start >= 0 {
		if end := strings.LastIndexByte(cleaned, '}'); end > start {
			if err := json.Unmarshal([]byte(cleaned[start:end+1]), &parsed); err == nil && (strings.TrimSpace(parsed.Title) != "" || strings.TrimSpace(parsed.Body) != "") {
				return strings.TrimSpace(parsed.Title), strings.TrimSpace(parsed.Body)
			}
		}
	}

	// Graceful fallback: use raw markdown as body, extract first heading as title if available.
	body = cleaned
	title = fallbackTitle
	if lines := strings.SplitN(cleaned, "\n", 2); len(lines) > 0 {
		first := strings.TrimSpace(lines[0])
		if strings.HasPrefix(first, "# ") {
			title = strings.TrimSpace(strings.TrimPrefix(first, "# "))
			if len(lines) == 2 {
				body = strings.TrimSpace(lines[1])
			}
		}
	}
	if title == "" {
		title = headBranch
	}
	return strings.TrimSpace(title), strings.TrimSpace(body)
}
