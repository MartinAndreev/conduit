package automations

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	domain "github.com/MartinAndreev/conduit/internal/automations"
)

type repoRuleFileEnvelope struct {
	Rules []repoRuleSpec `json:"rules"`
}

type repoRuleSpec struct {
	ID                 string               `json:"id,omitempty"`
	Name               string               `json:"name"`
	Description        string               `json:"description,omitempty"`
	TriggerKind        domain.TriggerKind   `json:"trigger_kind"`
	Filter             domain.TriggerFilter `json:"filter"`
	TargetBotID        string               `json:"target_bot_id,omitempty"`
	ActionKind         domain.ActionKind    `json:"action_kind,omitempty"`
	PromptTemplate     string               `json:"prompt_template,omitempty"`
	ExecutionMode      domain.ExecutionMode `json:"execution_mode,omitempty"`
	CooldownSeconds    int                  `json:"cooldown_seconds,omitempty"`
	MaxTriggersPerHour int                  `json:"max_triggers_per_hour,omitempty"`
	MaxChainDepth      int                  `json:"max_chain_depth,omitempty"`
}

// ScanRepoAutomations discovers automation definitions inside a repository's
// `.conduit/automations.json` and `.conduit/automations/*.json`.
//
// Security invariant (spec 021 §2): every newly discovered or modified
// repository automation starts with Trusted=false and Enabled=false until the
// user explicitly approves it via TrustRule.
func (s *Service) ScanRepoAutomations(ctx context.Context, projectID, repoRoot string) ([]domain.Rule, error) {
	if s.store == nil {
		return nil, fmt.Errorf("automations store is unavailable")
	}
	pid := strings.TrimSpace(projectID)
	root := strings.TrimSpace(repoRoot)
	if pid == "" || root == "" {
		return nil, fmt.Errorf("%w: project_id and repo_root are required for repository automation scan", domain.ErrInvalidRequest)
	}

	var candidateFiles []string
	singleFile := filepath.Join(root, ".conduit", "automations.json")
	if info, err := os.Stat(singleFile); err == nil && !info.IsDir() {
		candidateFiles = append(candidateFiles, singleFile)
	}
	dirPath := filepath.Join(root, ".conduit", "automations")
	if entries, err := os.ReadDir(dirPath); err == nil {
		var names []string
		for _, entry := range entries {
			if !entry.IsDir() && strings.HasSuffix(strings.ToLower(entry.Name()), ".json") {
				names = append(names, entry.Name())
			}
		}
		sort.Strings(names)
		for _, name := range names {
			candidateFiles = append(candidateFiles, filepath.Join(dirPath, name))
		}
	}

	now := s.now().UTC()
	var synced []domain.Rule
	for _, path := range candidateFiles {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		specs, err := parseRepoRuleSpecs(data)
		if err != nil {
			continue
		}
		for idx, spec := range specs {
			slug := sanitizeSlug(firstNonEmpty(spec.ID, spec.Name, fmt.Sprintf("rule-%d", idx+1)))
			ruleID := fmt.Sprintf("repo_%s_%s", sanitizeSlug(pid), slug)

			candidate := domain.Rule{
				ID:                 ruleID,
				Name:               spec.Name,
				Description:        spec.Description,
				ProjectID:          pid,
				TriggerKind:        spec.TriggerKind,
				Filter:             spec.Filter,
				TargetBotID:        spec.TargetBotID,
				ActionKind:         spec.ActionKind,
				PromptTemplate:     spec.PromptTemplate,
				ExecutionMode:      spec.ExecutionMode,
				Enabled:            false,
				Trusted:            false,
				Source:             domain.SourceRepo,
				CooldownSeconds:    spec.CooldownSeconds,
				MaxTriggersPerHour: spec.MaxTriggersPerHour,
				MaxChainDepth:      spec.MaxChainDepth,
				CreatedAt:          now,
				UpdatedAt:          now,
			}

			// Preserve trust/enabled ONLY if the repo rule definition has not changed.
			if existing, ok, gerr := s.store.GetRule(ctx, ruleID); gerr == nil && ok {
				if repoRuleDefinitionUnchanged(existing, candidate) {
					candidate.Trusted = existing.Trusted
					candidate.Enabled = existing.Enabled
					candidate.LastTriggeredAt = existing.LastTriggeredAt
				}
				candidate.CreatedAt = existing.CreatedAt
			}

			dec := domain.DecideRuleWrite(candidate)
			if dec.Kind != domain.RuleWriteValid {
				continue
			}
			saved, uerr := s.store.UpsertRule(ctx, dec.Normalized)
			if uerr != nil {
				return synced, uerr
			}
			synced = append(synced, saved)
			s.publish(EventRuleUpdated, map[string]any{"rule": saved})
		}
	}
	return synced, nil
}

func parseRepoRuleSpecs(data []byte) ([]repoRuleSpec, error) {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return nil, nil
	}
	if strings.HasPrefix(trimmed, "[") {
		var list []repoRuleSpec
		if err := json.Unmarshal(data, &list); err != nil {
			return nil, err
		}
		return list, nil
	}
	var env repoRuleFileEnvelope
	if err := json.Unmarshal(data, &env); err == nil && len(env.Rules) > 0 {
		return env.Rules, nil
	}
	var single repoRuleSpec
	if err := json.Unmarshal(data, &single); err != nil {
		return nil, err
	}
	if strings.TrimSpace(single.Name) == "" {
		return nil, nil
	}
	return []repoRuleSpec{single}, nil
}

func repoRuleDefinitionUnchanged(a, b domain.Rule) bool {
	decB := domain.DecideRuleWrite(b)
	if decB.Kind != domain.RuleWriteValid {
		return false
	}
	nb := decB.Normalized
	return a.Name == nb.Name &&
		a.TriggerKind == nb.TriggerKind &&
		a.ActionKind == nb.ActionKind &&
		a.TargetBotID == nb.TargetBotID &&
		a.PromptTemplate == nb.PromptTemplate &&
		a.ExecutionMode == nb.ExecutionMode &&
		a.Filter.SourceBotID == nb.Filter.SourceBotID &&
		a.Filter.TargetColumn == nb.Filter.TargetColumn &&
		a.Filter.BranchPrefix == nb.Filter.BranchPrefix
}

func sanitizeSlug(raw string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "rule"
	}
	if len(out) > 64 {
		return out[:64]
	}
	return out
}
