package queries

import "context"

// HarnessSpeedMode describes an optional execution speed / service tier for a
// model (such as Claude Fast mode or Codex Fast / Priority / Ultrafast tiers).
type HarnessSpeedMode struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// HarnessModelOption represents one model discovered from a local harness CLI.
type HarnessModelOption struct {
	ID                  string `json:"id"`
	Label               string `json:"label"`
	ProviderID          string `json:"provider_id,omitempty"`
	ContextWindowTokens int64  `json:"context_window_tokens,omitempty"`
	// EffortLevels is nil when unknown and empty when the model has no choice
	// of reasoning effort.
	EffortLevels  []string           `json:"effort_levels,omitzero"`
	DefaultEffort string             `json:"default_effort,omitempty"`
	SpeedModes    []HarnessSpeedMode `json:"speed_modes,omitempty"`
}

// HarnessPermissionMode describes one native permission mode supported by a harness.
type HarnessPermissionMode struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Writable bool   `json:"writable"`
}

// HarnessCatalogItem describes one local harness, its availability, native
// permission modes, and discovered models.
type HarnessCatalogItem struct {
	ID               string                  `json:"id"`
	Label            string                  `json:"label"`
	Installed        bool                    `json:"installed"`
	ExecutablePath   string                  `json:"executable_path,omitempty"`
	SupportsReadOnly bool                    `json:"supports_read_only"`
	PermissionModes  []HarnessPermissionMode `json:"permission_modes"`
	EffortLevels     []string                `json:"effort_levels,omitempty"`
	Models           []HarnessModelOption    `json:"models"`
}

// HarnessCatalogPort is the consumer-side read port for local harness discovery.
type HarnessCatalogPort interface {
	DiscoverHarnesses(ctx context.Context) ([]HarnessCatalogItem, error)
}

// HarnessesHandler serves read-only local harness & model catalog queries.
type HarnessesHandler struct {
	Catalog HarnessCatalogPort
}

func (h HarnessesHandler) ListHarnesses(ctx context.Context) ([]HarnessCatalogItem, error) {
	if h.Catalog == nil {
		return []HarnessCatalogItem{}, nil
	}
	return h.Catalog.DiscoverHarnesses(ctx)
}
