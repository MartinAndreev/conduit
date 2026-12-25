package daemon

import (
	"time"

	projectdomain "github.com/MartinAndreev/conduit/internal/projects"
)

// HealthStatus is the /api/v1/health wire representation.
type HealthStatus struct {
	InstanceID InstanceID `json:"instance_id"`
	PID        int        `json:"pid"`
	State      State      `json:"state"`
	Version    string     `json:"version,omitempty"`
	HeadCursor     uint64     `json:"head_cursor"`
	ActivePTYCount int        `json:"active_pty_count,omitempty"`
	StartedAt      time.Time  `json:"started_at"`
	UptimeMS   int64      `json:"uptime_ms"`
}

// StartupStepDTO is the wire representation of one startup step.
type StartupStepDTO struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

// StartupDiagnosticDTO is the wire representation of one startup diagnostic.
type StartupDiagnosticDTO struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Step     string `json:"step"`
	Harness  string `json:"harness,omitempty"`
	Details  string `json:"details"`
}

// StartupCapabilitiesDTO describes observed harness capabilities.
type StartupCapabilitiesDTO struct {
	SessionProtocol string `json:"session_protocol"`
	Authentication  string `json:"authentication"`
	Models          string `json:"models"`
}

// StartupObservationDTO is the wire representation of one local harness probe.
type StartupObservationDTO struct {
	Harness      string                 `json:"harness"`
	Kind         string                 `json:"kind"`
	Path         string                 `json:"path,omitempty"`
	Version      string                 `json:"version,omitempty"`
	Capabilities StartupCapabilitiesDTO `json:"capabilities"`
}

// StartupSnapshotDTO is the domain-owned wire representation of startup progress,
// keeping internal/daemon decoupled from internal/app/startup.
type StartupSnapshotDTO struct {
	OperationID  string                  `json:"operation_id"`
	Revision     uint64                  `json:"revision"`
	Status       string                  `json:"status"`
	Steps        []StartupStepDTO        `json:"steps,omitempty"`
	Observations []StartupObservationDTO `json:"observations,omitempty"`
	Diagnostics  []StartupDiagnosticDTO  `json:"diagnostics,omitempty"`
	ConfigPath   string                  `json:"config_path,omitempty"`
}

// StartupState is the /api/v1/startup wire representation.
type StartupState struct {
	Generation     uint64             `json:"generation"`
	Active         bool               `json:"active"`
	PendingCleanup bool               `json:"pending_cleanup"`
	Snapshot       StartupSnapshotDTO `json:"snapshot"`
}

// ProjectDTO is the wire representation of a registered project.
type ProjectDTO struct {
	ID            projectdomain.ID `json:"id"`
	Name          string           `json:"name"`
	CanonicalPath string           `json:"canonical_path"`
}

// DirectoryDTO is the JSON-safe wire representation of projectdomain.Directory.
// Go error interfaces cannot be safely round-tripped through encoding/json, so
// Cause is encoded as a plain diagnostic string.
type DirectoryDTO struct {
	Kind          projectdomain.AvailabilityKind `json:"kind"`
	CanonicalPath string                         `json:"canonical_path,omitempty"`
	Name          string                         `json:"name,omitempty"`
	Cause         string                         `json:"cause,omitempty"`
}

// CatalogEntryDTO pairs a project with its observed directory availability.
type CatalogEntryDTO struct {
	Project   ProjectDTO   `json:"project"`
	Directory DirectoryDTO `json:"directory"`
}

// CatalogResponse is returned by GET /api/v1/projects.
type CatalogResponse struct {
	Entries  []CatalogEntryDTO `json:"entries"`
	Warnings string            `json:"warnings,omitempty"`
}

// RegistrationOutcomeDTO is returned by POST /api/v1/projects.
type RegistrationOutcomeDTO struct {
	Kind      projectdomain.RegistrationKind `json:"kind"`
	Project   ProjectDTO                     `json:"project"`
	Directory DirectoryDTO                   `json:"directory"`
	Persisted bool                           `json:"persisted"`
	Reason    string                         `json:"reason,omitempty"`
}

// RestoreOutcomeDTO is returned by GET /api/v1/projects/last-opened.
type RestoreOutcomeDTO struct {
	Kind      string       `json:"kind"`
	Project   ProjectDTO   `json:"project"`
	Directory DirectoryDTO `json:"directory"`
}

// OpenedOutcomeDTO is returned by POST /api/v1/projects/open.
type OpenedOutcomeDTO struct {
	Project   ProjectDTO   `json:"project"`
	Directory DirectoryDTO `json:"directory"`
	Persisted bool         `json:"persisted"`
}
