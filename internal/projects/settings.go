package projects

import (
	"slices"
	"strings"
	"time"
)

// PMMapping binds an external PM provider's team and/or project to a local Conduit project.
type PMMapping struct {
	Provider   string `json:"provider"`              // e.g. "linear", "jira", "clickup"
	Team       string `json:"team,omitempty"`        // e.g. Linear team key "CON" or Jira project key "KOM"
	ProjectKey string `json:"project_key,omitempty"` // optional Linear project name ("Go Rewrite") or Jira project key
}

// ProjectSettings stores user-configurable per-project metadata, Git defaults,
// and external PM provider mappings.
type ProjectSettings struct {
	ProjectID         string      `json:"project_id"`
	DisplayName       string      `json:"display_name,omitempty"`
	DefaultBaseBranch string      `json:"default_base_branch,omitempty"`
	SetupCommand      string      `json:"setup_command,omitempty"`
	PMMappings        []PMMapping `json:"pm_mappings,omitempty"`
	UpdatedAt         *time.Time  `json:"updated_at,omitempty"`
}

// NormalizeProjectSettings trims fields, lowercases provider IDs, and removes
// empty or duplicate PM mapping entries.
func NormalizeProjectSettings(s ProjectSettings) ProjectSettings {
	out := ProjectSettings{
		ProjectID:         strings.TrimSpace(s.ProjectID),
		DisplayName:       strings.TrimSpace(s.DisplayName),
		DefaultBaseBranch: strings.TrimSpace(s.DefaultBaseBranch),
		SetupCommand:      strings.TrimSpace(s.SetupCommand),
		UpdatedAt:         s.UpdatedAt,
	}
	seen := make(map[string]struct{}, len(s.PMMappings))
	for _, m := range s.PMMappings {
		prov := strings.ToLower(strings.TrimSpace(m.Provider))
		team := strings.TrimSpace(m.Team)
		proj := strings.TrimSpace(m.ProjectKey)
		if prov == "" || (team == "" && proj == "") {
			continue
		}
		dedupe := prov + "\x00" + strings.ToLower(team) + "\x00" + strings.ToLower(proj)
		if _, exists := seen[dedupe]; exists {
			continue
		}
		seen[dedupe] = struct{}{}
		out.PMMappings = append(out.PMMappings, PMMapping{
			Provider:   prov,
			Team:       team,
			ProjectKey: proj,
		})
	}
	return out
}

// MatchProjectForExternalStory deterministically resolves which local Conduit
// project owns an external PM story based on configured ProjectSettings.
// More specific mappings (both Team and ProjectKey) take precedence over
// broader Team-only or ProjectKey-only mappings. Returns ("", false) when
// no local project explicitly maps to this story.
func MatchProjectForExternalStory(
	allSettings map[string]ProjectSettings,
	provider string,
	storyTeam string,
	storyProject string,
	storyKey string,
) (string, bool) {
	prov := strings.ToLower(strings.TrimSpace(provider))
	if prov == "" || len(allSettings) == 0 {
		return "", false
	}
	team := strings.TrimSpace(storyTeam)
	proj := strings.TrimSpace(storyProject)
	keyPrefix := extractKeyPrefix(storyKey)

	// Iterate project IDs in sorted order for deterministic tie-breaking.
	projectIDs := make([]string, 0, len(allSettings))
	for pid := range allSettings {
		projectIDs = append(projectIDs, pid)
	}
	slices.Sort(projectIDs)

	bestPID := ""
	bestScore := 0

	for _, pid := range projectIDs {
		cfg := allSettings[pid]
		for _, m := range cfg.PMMappings {
			if !strings.EqualFold(strings.TrimSpace(m.Provider), prov) {
				continue
			}
			mTeam := strings.TrimSpace(m.Team)
			mProj := strings.TrimSpace(m.ProjectKey)
			if mTeam == "" && mProj == "" {
				continue
			}

			teamOK := mTeam == "" ||
				(team != "" && strings.EqualFold(team, mTeam)) ||
				(keyPrefix != "" && strings.EqualFold(keyPrefix, mTeam))

			projOK := mProj == "" ||
				(proj != "" && (strings.EqualFold(proj, mProj) || strings.Contains(strings.ToLower(proj), strings.ToLower(mProj)))) ||
				(team != "" && strings.EqualFold(team, mProj)) ||
				(keyPrefix != "" && strings.EqualFold(keyPrefix, mProj))

			if !teamOK || !projOK {
				continue
			}

			score := 1
			if mTeam != "" && mProj != "" {
				score = 2
			}
			if score > bestScore {
				bestScore = score
				bestPID = pid
			}
		}
	}
	if bestPID == "" {
		return "", false
	}
	return bestPID, true
}

func extractKeyPrefix(storyKey string) string {
	trimmed := strings.TrimSpace(storyKey)
	if idx := strings.Index(trimmed, "-"); idx > 0 {
		return strings.TrimSpace(trimmed[:idx])
	}
	return ""
}
