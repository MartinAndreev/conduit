package plugins

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	domain "github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/plugins/rules"
	"github.com/MartinAndreev/conduit/internal/pluginsinfra"
)

var (
	// ErrPluginUntrusted reports a plugin that waits for the approval of a human.
	ErrPluginUntrusted = errors.New("plugin needs your approval before it can run")
	// ErrPluginChanged reports files that differ from what the human was shown.
	ErrPluginChanged = errors.New("plugin files changed since they were shown")
	// ErrApprovalNotNeeded reports a plugin that has no approval to take away.
	ErrApprovalNotNeeded = errors.New("plugin does not need an approval")
	// ErrInvalidOrigin reports an incomplete origin from an installer.
	ErrInvalidOrigin = errors.New("invalid plugin origin")
)

func approvalFacts(item pluginsinfra.DiscoveredPlugin, record *domain.OriginRecord) domain.ApprovalFacts {
	access := rules.DescribeAccess(item.Manifest)
	return domain.ApprovalFacts{
		PluginID:    item.Manifest.ID,
		Version:     item.Manifest.Version,
		Builtin:     item.Source == domain.SourceBuiltin,
		Level:       item.Manifest.Execution,
		ContentHash: item.ContentHash,
		Origin:      rules.ResolveOrigin(record, item.BaseDir, item.ContentHash),
		Grants:      rules.GrantsOf(access),
		Reads:       rules.ReadsOf(access),
	}
}

// decideLocked evaluates the approval of item. An approval that no longer
// covers the plugin is withdrawn for good, also if the files change back.
func (s *Service) decideLocked(item pluginsinfra.DiscoveredPlugin) domain.ApprovalDecision {
	s.settleNextLocked(item)
	record := s.records[item.Manifest.ID]
	facts := approvalFacts(item, record.Origin)
	decision := rules.DecideApproval(facts, record.Approval)
	if decision.Kind == domain.ApprovalRequired && record.Approval != nil && record.Approval.Withdrawn == nil {
		record.Approval = s.withdrawn(*record.Approval, decision.Reason)
		s.records[item.Manifest.ID] = record
		s.unsaved = true
	}
	if decision.Kind == domain.ApprovalGranted {
		if tags := rules.KnownTags(facts.Origin, record.Approval); !maps.Equal(tags, record.Approval.Tags) {
			approval := *record.Approval
			approval.Tags = tags
			record.Approval = &approval
			s.records[item.Manifest.ID] = record
			s.unsaved = true
		}
	}
	return decision
}

func (s *Service) withdrawn(approval domain.Approval, reason domain.ApprovalReason) *domain.Approval {
	approval.Withdrawn = &domain.Withdrawal{Reason: reason, At: s.now()}
	return &approval
}

// Approve records that a human allows the plugin with exactly the files behind
// contentHash. An enabled plugin starts right away.
func (s *Service) Approve(ctx context.Context, pluginID, contentHash string) (domain.RuntimeSnapshot, error) {
	current, err := s.find(pluginID)
	if err != nil {
		return domain.RuntimeSnapshot{}, err
	}
	if current.Source == domain.SourceBuiltin {
		return s.Get(pluginID)
	}
	item, err := reread(ctx, current)
	if err != nil {
		return domain.RuntimeSnapshot{}, err
	}

	defer s.followEditor()
	var change hostChange
	var previous pluginRecord
	err = lockscope.WithMutexLock(&s.mu, func() error {
		mp, ok := s.plugins[pluginID]
		if !ok || mp.discovered.BaseDir != item.BaseDir {
			return fmt.Errorf("%w: %s", ErrPluginNotFound, pluginID)
		}
		change = s.applyLocked(item)
		if contentHash == "" || contentHash != item.ContentHash {
			return fmt.Errorf("%w: %s", ErrPluginChanged, pluginID)
		}
		if mp = s.plugins[pluginID]; mp.decision.Kind != domain.ApprovalRequired {
			return nil
		}
		facts := approvalFacts(item, s.records[pluginID].Origin)
		previous = s.records[pluginID]
		record := previous
		record.Approval = s.newApproval(facts, previous.Approval)
		s.records[pluginID] = record
		mp.decision = s.decideLocked(item)
		s.registerCredentialLocked(mp)
		return nil
	})
	s.stopReplaced(ctx, change)
	if err != nil {
		s.saveWithdrawals()
		s.emit("plugin.updated", pluginID, "changed")
		return domain.RuntimeSnapshot{}, err
	}
	if err := s.saveState(); err != nil {
		_ = lockscope.WithMutexLock(&s.mu, func() error {
			if mp, ok := s.plugins[pluginID]; ok {
				s.records[pluginID] = previous
				mp.decision = s.decideLocked(mp.discovered)
			}
			return nil
		})
		return domain.RuntimeSnapshot{}, err
	}
	s.emit("plugin.updated", pluginID, "approved")
	return s.startEnabled(ctx, pluginID, (*pluginsinfra.ProcessHost).Start)
}

func (s *Service) newApproval(facts domain.ApprovalFacts, before *domain.Approval) *domain.Approval {
	return &domain.Approval{
		PluginID:    facts.PluginID,
		Version:     facts.Version,
		ContentHash: facts.ContentHash,
		Level:       facts.Level,
		Origin:      facts.Origin,
		Grants:      facts.Grants,
		ApprovedAt:  s.now(),
		Tags:        rules.KnownTags(facts.Origin, before),
	}
}

// Revoke takes the approval away, turns the plugin off and stops its process.
func (s *Service) Revoke(ctx context.Context, pluginID string) (domain.RuntimeSnapshot, error) {
	if _, err := s.find(pluginID); err != nil {
		return domain.RuntimeSnapshot{}, err
	}
	defer s.followEditor()
	var host *pluginsinfra.ProcessHost
	err := lockscope.WithMutexLock(&s.mu, func() error {
		mp, ok := s.plugins[pluginID]
		if !ok {
			return fmt.Errorf("%w: %s", ErrPluginNotFound, pluginID)
		}
		if mp.decision.Kind == domain.ApprovalNotRequired {
			return fmt.Errorf("%w: %s", ErrApprovalNotNeeded, pluginID)
		}
		record := s.records[pluginID]
		if record.Approval != nil {
			record.Approval = s.withdrawn(*record.Approval, domain.ReasonRevoked)
		}
		enabled := false
		record.Enabled = &enabled
		s.records[pluginID] = record
		mp.enabled = false
		s.stopAgentsLocked(pluginID)
		mp.decision = s.decideLocked(mp.discovered)
		s.endPanelsLocked()
		host = mp.host
		return nil
	})
	if err != nil {
		return domain.RuntimeSnapshot{}, err
	}
	err = errors.Join(host.Stop(ctx), s.saveState())
	s.emit("plugin.updated", pluginID, "revoked")
	if err != nil {
		return domain.RuntimeSnapshot{}, err
	}
	return s.Get(pluginID)
}

// PreviewInstall describes a folder that an installer has not put in place
// yet, and says whether replacing the installed version would ask the human.
func (s *Service) PreviewInstall(ctx context.Context, dir string, origin domain.Origin) (domain.InstallPreview, error) {
	if err := checkOrigin(origin); err != nil {
		return domain.InstallPreview{}, err
	}
	item, _, err := pluginsinfra.LoadPluginDir(ctx, dir, domain.SourceUserDir)
	if err != nil {
		return domain.InstallPreview{}, err
	}
	facts := approvalFacts(item, nil)
	facts.Origin = origin
	var stored *domain.Approval
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		stored = s.records[item.Manifest.ID].Approval
		return nil
	})
	return domain.InstallPreview{
		Manifest:    item.Manifest,
		ContentHash: item.ContentHash,
		Approval:    approvalView(facts, rules.DecideApproval(facts, stored), stored),
		Access:      rules.DescribeAccess(item.Manifest),
	}, nil
}

// RecordOrigin remembers where the installer took the plugin from. Call it
// before a new plugin gets into the plugins folder, so no scan takes it for one
// that was copied by hand. For git, contentHash is the hash from PreviewInstall;
// a folder with other files counts as copied by hand.
func (s *Service) RecordOrigin(ctx context.Context, pluginID string, origin domain.Origin, contentHash string) error {
	if err := checkOrigin(origin); err != nil {
		return err
	}
	if origin.Kind == domain.OriginGit && contentHash == "" {
		return fmt.Errorf("%w: git needs the content hash of the installed version", ErrInvalidOrigin)
	}
	// A plugin that no scan has found yet is checked by the next one.
	var item *pluginsinfra.DiscoveredPlugin
	if current, err := s.find(pluginID); err == nil {
		if current.Source == domain.SourceBuiltin {
			return fmt.Errorf("%w: %s is part of Conduit", ErrInvalidOrigin, pluginID)
		}
		fresh, err := reread(ctx, current)
		if err != nil {
			return err
		}
		item = &fresh
	}
	defer s.followEditor()
	var change hostChange
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		record := s.records[pluginID]
		record.Origin = &domain.OriginRecord{Origin: origin, ContentHash: contentHash}
		if origin.Kind == domain.OriginManual {
			record.Origin = nil
		}
		s.records[pluginID] = record
		if item == nil {
			return nil
		}
		if mp, ok := s.plugins[pluginID]; ok && mp.discovered.BaseDir == item.BaseDir {
			change = s.applyLocked(*item)
		}
		return nil
	})
	s.stopReplaced(ctx, change)
	if err := s.saveState(); err != nil {
		return err
	}
	if change.start {
		s.startDiscovered(ctx, pluginID)
	}
	return nil
}

func checkOrigin(origin domain.Origin) error {
	switch {
	case origin == domain.Origin{Kind: domain.OriginManual},
		origin.Kind == domain.OriginGit && strings.TrimSpace(origin.Repository) != "" && origin.Path == "",
		origin.Kind == domain.OriginDev && strings.TrimSpace(origin.Path) != "" && origin.Repository == "":
		return nil
	}
	return fmt.Errorf("%w: %+v", ErrInvalidOrigin, origin)
}

// reread loads a plugin again from its folder.
func reread(ctx context.Context, current pluginsinfra.DiscoveredPlugin) (pluginsinfra.DiscoveredPlugin, error) {
	item, _, err := pluginsinfra.LoadPluginDir(ctx, current.BaseDir, current.Source)
	if err != nil {
		return pluginsinfra.DiscoveredPlugin{}, err
	}
	if item.Manifest.ID != current.Manifest.ID {
		return pluginsinfra.DiscoveredPlugin{}, fmt.Errorf("%w: %s is now %s", ErrPluginChanged, current.Manifest.ID, item.Manifest.ID)
	}
	return item, nil
}

func approvalView(facts domain.ApprovalFacts, decision domain.ApprovalDecision, stored *domain.Approval) domain.ApprovalView {
	view := domain.ApprovalView{
		Kind:        decision.Kind,
		Reason:      decision.Reason,
		Changes:     decision.Changes,
		ContentHash: facts.ContentHash,
		Origin:      facts.Origin,
	}
	if stored != nil && stored.ContentHash != "" {
		view.ApprovedVersion = stored.Version
		approvedAt := stored.ApprovedAt
		view.ApprovedAt = &approvedAt
	}
	return view
}
