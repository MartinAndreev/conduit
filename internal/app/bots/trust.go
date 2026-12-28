package bots

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	domain "github.com/MartinAndreev/conduit/internal/bots"
	"github.com/MartinAndreev/conduit/internal/bots/rules"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
)

// RepoTrustInspection reports the full state of a repository's .conduit/
// configuration and its current trust evaluation for a trust prompt or API view.
type RepoTrustInspection struct {
	ProjectID                    string                   `json:"project_id"`
	RepoRoot                     string                   `json:"repo_root,omitempty"`
	Manifest                     domain.RepoManifest      `json:"manifest"`
	Stored                       *domain.RepoTrustRecord  `json:"stored,omitempty"`
	Decision                     domain.RepoTrustDecision `json:"decision"`
	RequestedPrivilegedCaps      []domainmcp.Capability   `json:"requested_privileged_capabilities,omitempty"`
	RequestedWorkspaceWritable   bool                     `json:"requested_workspace_writable"`
	RequestedAutoTriggerCount    int                      `json:"requested_auto_trigger_count"`
}

// ApproveRepoTrustRequest records explicit human trust for an exact .conduit/
// manifest fingerprint.
type ApproveRepoTrustRequest struct {
	Project           ProjectRef
	ManifestHash      string
	AllowWrite        bool
	AllowShell        bool
	AllowAutoTriggers bool
}

// InspectRepoTrust scans <repo>/.conduit/, aggregates requested privileged
// permissions across all repo-defined bots, and evaluates DecideRepoBotTrust.
func (s Service) InspectRepoTrust(ctx context.Context, ref ProjectRef) (RepoTrustInspection, error) {
	if err := ctx.Err(); err != nil {
		return RepoTrustInspection{}, err
	}
	manifest, err := s.loadRepoManifest(ctx, ref)
	if err != nil {
		return RepoTrustInspection{}, err
	}
	projectID := strings.TrimSpace(ref.ProjectID)
	if projectID == "" {
		projectID = manifest.RepoRoot
	}
	var storedRec *domain.RepoTrustRecord
	var storedVal domain.RepoTrustRecord
	var storedFound bool
	if manifest.Present && s.Trust != nil && projectID != "" {
		rec, found, err := s.Trust.GetRepoTrust(ctx, projectID)
		if err != nil {
			return RepoTrustInspection{}, err
		}
		if found {
			storedVal = rec
			storedFound = true
			storedRec = &storedVal
		}
	}

	reqCaps, privCaps, reqWritable, reqTriggers := aggregateRepoPermissions(manifest)
	dec := rules.DecideRepoBotTrust(rules.RepoBotTrustFacts{
		HasRepoManifest:         manifest.Present,
		ProjectID:               projectID,
		CurrentManifestHash:     manifest.ManifestHash,
		StoredRecordFound:       storedFound,
		StoredStatus:            storedVal.Status,
		StoredManifestHash:      storedVal.ManifestHash,
		StoredAllowWrite:        storedVal.AllowWrite,
		StoredAllowShell:        storedVal.AllowShell,
		StoredAllowAutoTriggers: storedVal.AllowAutoTriggers,
		RequestedCapabilities:   reqCaps,
		RequestedWritable:       reqWritable,
		RequestedAutoTriggers:   reqTriggers,
	})

	return RepoTrustInspection{
		ProjectID:                  projectID,
		RepoRoot:                   manifest.RepoRoot,
		Manifest:                   manifest,
		Stored:                     storedRec,
		Decision:                   dec,
		RequestedPrivilegedCaps:    privCaps,
		RequestedWorkspaceWritable: reqWritable,
		RequestedAutoTriggerCount:  reqTriggers,
	}, nil
}

// ApproveRepoTrust persists explicit human trust bound strictly to the current
// .conduit/ manifest hash. If .conduit/ changed before approval, it rejects
// with domain.ErrVersionConflict so the human must re-inspect the new diff.
func (s Service) ApproveRepoTrust(ctx context.Context, req ApproveRepoTrustRequest) (RepoTrustInspection, error) {
	if s.Trust == nil {
		return RepoTrustInspection{}, errors.New("app/bots: trust store is required")
	}
	insp, err := s.InspectRepoTrust(ctx, req.Project)
	if err != nil {
		return RepoTrustInspection{}, err
	}
	if !insp.Manifest.Present {
		return insp, nil
	}
	if strings.TrimSpace(insp.ProjectID) == "" {
		return RepoTrustInspection{}, fmt.Errorf("%w: project_id is required to approve repo trust", domain.ErrInvalidDefinition)
	}
	if strings.TrimSpace(req.ManifestHash) == "" || strings.TrimSpace(req.ManifestHash) != insp.Manifest.ManifestHash {
		return RepoTrustInspection{}, fmt.Errorf("%w: manifest_hash mismatch (expected %s)", domain.ErrVersionConflict, insp.Manifest.ManifestHash)
	}
	now := s.now()
	approvedAt := now
	rec := domain.RepoTrustRecord{
		ProjectID:         insp.ProjectID,
		CanonicalPath:     insp.RepoRoot,
		ManifestHash:      insp.Manifest.ManifestHash,
		Status:            domain.TrustStatusTrusted,
		AllowWrite:        req.AllowWrite,
		AllowShell:        req.AllowShell,
		AllowAutoTriggers: req.AllowAutoTriggers,
		ApprovedAt:        &approvedAt,
		UpdatedAt:         now,
	}
	if _, err := s.Trust.UpsertRepoTrust(ctx, rec); err != nil {
		return RepoTrustInspection{}, err
	}
	updated, err := s.InspectRepoTrust(ctx, req.Project)
	if err != nil {
		return RepoTrustInspection{}, err
	}
	s.emit(EventRepoTrustUpdated, map[string]any{
		"project_id":          updated.ProjectID,
		"status":              domain.TrustStatusTrusted,
		"manifest_hash":       updated.Manifest.ManifestHash,
		"allow_write":         req.AllowWrite,
		"allow_shell":         req.AllowShell,
		"allow_auto_triggers": req.AllowAutoTriggers,
	})
	return updated, nil
}

// RevokeRepoTrust immediately revokes trust for a project's .conduit/ manifest.
func (s Service) RevokeRepoTrust(ctx context.Context, ref ProjectRef) (RepoTrustInspection, error) {
	if s.Trust == nil {
		return RepoTrustInspection{}, errors.New("app/bots: trust store is required")
	}
	insp, err := s.InspectRepoTrust(ctx, ref)
	if err != nil {
		return RepoTrustInspection{}, err
	}
	if strings.TrimSpace(insp.ProjectID) == "" {
		return RepoTrustInspection{}, fmt.Errorf("%w: project_id is required to revoke repo trust", domain.ErrInvalidDefinition)
	}
	hash := insp.Manifest.ManifestHash
	if hash == "" && insp.Stored != nil {
		hash = insp.Stored.ManifestHash
	}
	if hash == "" {
		return insp, nil
	}
	canonical := insp.RepoRoot
	if canonical == "" && insp.Stored != nil {
		canonical = insp.Stored.CanonicalPath
	}
	if canonical == "" {
		canonical = insp.ProjectID
	}
	now := s.now()
	rec := domain.RepoTrustRecord{
		ProjectID:         insp.ProjectID,
		CanonicalPath:     canonical,
		ManifestHash:      hash,
		Status:            domain.TrustStatusRevoked,
		AllowWrite:        false,
		AllowShell:        false,
		AllowAutoTriggers: false,
		ApprovedAt:        nil,
		UpdatedAt:         now,
	}
	if _, err := s.Trust.UpsertRepoTrust(ctx, rec); err != nil {
		return RepoTrustInspection{}, err
	}
	updated, err := s.InspectRepoTrust(ctx, ref)
	if err != nil {
		return RepoTrustInspection{}, err
	}
	s.emit(EventRepoTrustUpdated, map[string]any{
		"project_id":    updated.ProjectID,
		"status":        domain.TrustStatusRevoked,
		"manifest_hash": hash,
	})
	return updated, nil
}

func aggregateRepoPermissions(manifest domain.RepoManifest) (allCaps, privCaps []domainmcp.Capability, writable bool, triggers int) {
	if !manifest.Present {
		return nil, nil, false, 0
	}
	addCap := func(c domainmcp.Capability) {
		if c == "" {
			return
		}
		if !slices.Contains(allCaps, c) {
			allCaps = append(allCaps, c)
		}
		cls := rules.ClassifyCapability(c)
		if cls == rules.CapClassWrite || cls == rules.CapClassShell || cls == rules.CapClassForbidden {
			if !slices.Contains(privCaps, c) {
				privCaps = append(privCaps, c)
			}
		}
	}
	for _, b := range manifest.Bots {
		if b.Role != "" {
			if spec, ok := domainmcp.RolePolicy(b.Role); ok {
				for _, c := range spec.Allowed {
					addCap(c)
				}
			}
		}
		for _, c := range b.ExtraCapabilities {
			addCap(c)
		}
		if b.WorkspaceWritable != nil && *b.WorkspaceWritable {
			writable = true
		} else if b.WorkspaceWritable == nil && (b.Role == domainmcp.RoleCoder || b.Role == domainmcp.RoleTester) {
			writable = true
		}
		triggers += len(b.AutoTriggers)
	}
	return allCaps, privCaps, writable, triggers
}
