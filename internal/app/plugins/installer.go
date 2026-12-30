package plugins

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/MartinAndreev/conduit/internal/id"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	domain "github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/plugins/rules"
	"github.com/MartinAndreev/conduit/internal/pluginsinfra"
)

const (
	stagedInstallLife = 30 * time.Minute
	maxStagedInstalls = 8
	maxUpdateChecks   = 4
)

// ErrRemovalNeedsHuman reports a plugin whose saved connections would go with it.
var ErrRemovalNeedsHuman = errors.New("the plugin has saved connections with their passwords, so only a person can remove it: in Conduit, Settings -> Plugins")

// Repositories reads plugins from Git.
type Repositories interface {
	List(ctx context.Context, repository string) (domain.RemoteRefs, error)
	// Fetch creates dir and writes the files of release in it, without running
	// anything that comes from the repository.
	Fetch(ctx context.Context, repository string, release domain.Release, dir string) error
}

// stagedInstall is a fetched plugin in the area of the installer.
type stagedInstall struct {
	folder    string
	origin    domain.Origin
	preview   domain.InstallPreview
	expiresAt time.Time
}

func (i stagedInstall) files() string { return filepath.Join(i.folder, "files") }

func installFailed(code domain.InstallCode, format string, args ...any) error {
	return &domain.InstallError{Code: code, Detail: fmt.Sprintf(format, args...)}
}

// StageInstall fetches a plugin and describes it. Nothing is installed until
// InstallStaged gets the content hash that the user saw.
func (s *Service) StageInstall(ctx context.Context, address, version string) (domain.StagedInstall, error) {
	<-s.discovered
	repository, err := s.repositoryAt(address)
	if err != nil {
		return domain.StagedInstall{}, err
	}
	release, err := s.findRelease(ctx, repository, version)
	if err != nil {
		return domain.StagedInstall{}, err
	}
	staged, err := s.fetch(ctx, repository, release)
	if err != nil {
		return domain.StagedInstall{}, err
	}
	if err := s.checkFree(staged.preview.Manifest.ID); err != nil {
		staged.drop()
		return domain.StagedInstall{}, err
	}
	installID, err := id.New("install")
	if err != nil {
		staged.drop()
		return domain.StagedInstall{}, err
	}
	s.keepStaged(installID, staged)
	return domain.StagedInstall{InstallID: installID, Preview: staged.preview, ExpiresAt: staged.expiresAt}, nil
}

// InstallStaged installs exactly the files that the user saw and turns the
// plugin on. With approve, which only a human may ask for, it may also run;
// otherwise it waits for approval when it needs one.
func (s *Service) InstallStaged(ctx context.Context, installID, contentHash string, approve bool) (domain.RuntimeSnapshot, error) {
	staged, ok := s.takeStaged(installID)
	if !ok {
		return domain.RuntimeSnapshot{}, installFailed(domain.InstallExpired, "the fetched plugin is no longer there")
	}
	defer staged.drop()
	// A caller that goes away must not leave the work half done.
	ctx = context.WithoutCancel(ctx)
	pluginID := staged.preview.Manifest.ID
	err := lockscope.WithMutexLock(&s.reloadMu, func() error {
		if err := s.checkFree(pluginID); err != nil {
			return err
		}
		preview, err := s.PreviewInstall(ctx, staged.files(), staged.origin)
		if err != nil {
			return pluginError(err)
		}
		if contentHash == "" || preview.ContentHash != contentHash {
			return fmt.Errorf("%w: %s", ErrPluginChanged, pluginID)
		}
		return s.placeNew(ctx, staged, preview)
	})
	if err != nil {
		return domain.RuntimeSnapshot{}, err
	}
	s.emit("plugin.updated", pluginID, "installed")
	if snap, err := s.Get(pluginID); err != nil || !approve || snap.Trusted {
		return snap, err
	}
	return s.Approve(ctx, pluginID, contentHash)
}

// placeNew records the origin first and then moves the files, so the plugin is
// never in place without it.
func (s *Service) placeNew(ctx context.Context, staged stagedInstall, preview domain.InstallPreview) error {
	pluginID := preview.Manifest.ID
	var before pluginRecord
	var known bool
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		before, known = s.records[pluginID]
		enabled := true
		s.records[pluginID] = pluginRecord{Enabled: &enabled}
		return nil
	})
	name := rules.FolderName(pluginID)
	err := s.RecordOrigin(ctx, pluginID, staged.origin, preview.ContentHash)
	if err == nil {
		err = s.area.Place(staged.files(), name)
	}
	if err != nil {
		_ = lockscope.WithMutexLock(&s.mu, func() error {
			delete(s.records, pluginID)
			if known {
				s.records[pluginID] = before
			}
			return nil
		})
		return notSaved(errors.Join(err, s.saveState()))
	}
	// Connections of a plugin that had this id before are not for this one.
	_ = s.forgetSecrets(ctx, pluginID, before.Connections)
	item, _, err := pluginsinfra.LoadPluginDir(ctx, s.area.Installed(name), domain.SourceUserDir)
	if err != nil {
		return pluginError(err)
	}
	s.adopt(ctx, item)
	return nil
}

// DropStaged forgets a fetched plugin that the user does not want.
func (s *Service) DropStaged(installID string) {
	if staged, ok := s.takeStaged(installID); ok {
		staged.drop()
	}
}

// CheckUpdates asks the repositories of all installed plugins for new versions.
// It installs nothing.
func (s *Service) CheckUpdates(ctx context.Context) []domain.UpdateCheck {
	<-s.discovered
	var installed []pluginsinfra.DiscoveredPlugin
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		for pluginID, mp := range s.plugins {
			if record := s.records[pluginID].Origin; record != nil && record.Kind == domain.OriginGit && mp.discovered.Source == domain.SourceUserDir {
				installed = append(installed, mp.discovered)
			}
		}
		return nil
	})
	slices.SortFunc(installed, func(a, b pluginsinfra.DiscoveredPlugin) int { return strings.Compare(a.Manifest.ID, b.Manifest.ID) })
	out := make([]domain.UpdateCheck, len(installed))
	slots := make(chan struct{}, maxUpdateChecks)
	var checks sync.WaitGroup
	for index, item := range installed {
		checks.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			out[index] = s.checkUpdate(ctx, item.Manifest.ID)
		})
	}
	checks.Wait()
	return out
}

func (s *Service) checkUpdate(ctx context.Context, pluginID string) domain.UpdateCheck {
	check := domain.UpdateCheck{PluginID: pluginID}
	current, origin, err := s.installedFromGit(pluginID)
	if err == nil {
		check.Current = domain.Release{Commit: origin.Commit, Tag: origin.Tag, Branch: origin.Branch}
		var latest domain.Release
		if latest, err = s.findRelease(ctx, origin.Repository, ""); err == nil {
			check.Latest = &latest
			check.State = domain.UpdateAvailable
			decision := rules.DecideUpdate(origin, latest)
			check.TagMoved = decision.Kind == rules.UpdateTagMoved
			switch {
			case decision.Kind == rules.UpdateIsCurrent:
				check.State = domain.UpdateNone
			case s.waitingCommit(current.Manifest.ID) == latest.Commit:
				check.State = domain.UpdateWaiting
			}
			return check
		}
	}
	check.State, check.Code, check.Detail = domain.UpdateFailed, domain.InstallFetchFailed, err.Error()
	var failed *domain.InstallError
	if errors.As(err, &failed) {
		check.Code = failed.Code
	}
	return check
}

// Update installs the newest version, or the one that is named, from the same
// repository. A version that needs an approval waits beside the installed one.
func (s *Service) Update(ctx context.Context, pluginID, version string) (domain.UpdateResult, error) {
	_, installed, err := s.installedFromGit(pluginID)
	if err != nil {
		return domain.UpdateResult{}, err
	}
	release, err := s.findRelease(ctx, installed.Repository, version)
	if err != nil {
		return domain.UpdateResult{}, err
	}
	if release.Commit == installed.Commit || version == "" && rules.DecideUpdate(installed, release).Kind == rules.UpdateIsCurrent {
		return s.updateResult(pluginID, domain.UpdateNone)
	}
	staged, err := s.fetch(ctx, installed.Repository, release)
	if err != nil {
		return domain.UpdateResult{}, err
	}
	defer staged.drop()
	if got := staged.preview.Manifest.ID; got != pluginID {
		return domain.UpdateResult{}, installFailed(domain.InstallIDChanged, "the new version has the id %s instead of %s", got, pluginID)
	}
	ctx = context.WithoutCancel(ctx)
	state := domain.UpdateInstalled
	err = lockscope.WithMutexLock(&s.reloadMu, func() error {
		current, origin, err := s.installedFromGit(pluginID)
		if err != nil {
			return err
		}
		if origin != installed {
			return installFailed(domain.InstallChangedMeanwhile, "%s was changed while the new version was fetched", pluginID)
		}
		preview, err := s.PreviewInstall(ctx, staged.files(), staged.origin)
		if err != nil {
			return pluginError(err)
		}
		if rules.DecidePlacement(s.approvalOf(pluginID), preview.Approval.Kind).Kind == rules.PlaceAfterItsAllowed {
			state = domain.UpdateWaiting
			return s.keepWaiting(pluginID, staged, preview)
		}
		return s.replace(ctx, current, staged.files(), nextVersion{
			Origin: domain.OriginRecord{Origin: staged.origin, ContentHash: preview.ContentHash},
		})
	})
	if err != nil {
		return domain.UpdateResult{}, err
	}
	s.emit("plugin.updated", pluginID, string(state))
	return s.updateResult(pluginID, state)
}

func (s *Service) updateResult(pluginID string, state domain.UpdateState) (domain.UpdateResult, error) {
	snap, err := s.Get(pluginID)
	return domain.UpdateResult{State: state, Plugin: snap}, err
}

// ApproveUpdate installs the waiting update. Only a human may ask for it, with
// the content hash that they saw. The approval and the files change together.
func (s *Service) ApproveUpdate(ctx context.Context, pluginID, contentHash string) (domain.RuntimeSnapshot, error) {
	<-s.discovered
	ctx = context.WithoutCancel(ctx)
	err := lockscope.WithMutexLock(&s.reloadMu, func() error {
		var waiting *domain.OriginRecord
		var approved *domain.Approval
		_ = lockscope.WithMutexLock(&s.mu, func() error {
			waiting, approved = s.records[pluginID].Waiting, s.records[pluginID].Approval
			return nil
		})
		if waiting == nil {
			return installFailed(domain.InstallNoWaitingUpdate, "no update of %s waits for approval", pluginID)
		}
		current, _, err := s.installedFromGit(pluginID)
		if err != nil {
			return err
		}
		files := s.area.Waiting(rules.FolderName(pluginID))
		item, _, err := pluginsinfra.LoadPluginDir(ctx, files, domain.SourceUserDir)
		if err != nil {
			return pluginError(err)
		}
		if contentHash == "" || item.ContentHash != contentHash || item.ContentHash != waiting.ContentHash || item.Manifest.ID != pluginID {
			return fmt.Errorf("%w: %s", ErrPluginChanged, pluginID)
		}
		facts := approvalFacts(item, waiting)
		return s.replace(ctx, current, files, nextVersion{Origin: *waiting, Approval: s.newApproval(facts, approved)})
	})
	if err != nil {
		return domain.RuntimeSnapshot{}, err
	}
	s.emit("plugin.updated", pluginID, "approved")
	return s.Get(pluginID)
}

// DropUpdate forgets the waiting update. The installed version stays.
func (s *Service) DropUpdate(pluginID string) (domain.RuntimeSnapshot, error) {
	if _, err := s.find(pluginID); err != nil {
		return domain.RuntimeSnapshot{}, err
	}
	err := lockscope.WithMutexLock(&s.reloadMu, func() error {
		_ = lockscope.WithMutexLock(&s.mu, func() error {
			s.forgetWaitingLocked(pluginID)
			return nil
		})
		return notSaved(errors.Join(s.saveState(), s.area.DropWaiting(rules.FolderName(pluginID))))
	})
	if err != nil {
		return domain.RuntimeSnapshot{}, err
	}
	s.emit("plugin.updated", pluginID, "update_dropped")
	return s.Get(pluginID)
}

func (s *Service) keepWaiting(pluginID string, staged stagedInstall, preview domain.InstallPreview) error {
	// The record goes first: a waiting folder without a record is not used.
	if err := s.changeRecord(pluginID, func(record *pluginRecord) { record.Waiting = nil }); err != nil {
		return err
	}
	if err := s.area.KeepWaiting(staged.files(), rules.FolderName(pluginID)); err != nil {
		return notSaved(err)
	}
	if err := s.changeRecord(pluginID, func(record *pluginRecord) {
		record.Waiting = &domain.OriginRecord{Origin: staged.origin, ContentHash: preview.ContentHash}
	}); err != nil {
		return err
	}
	return lockscope.WithMutexLock(&s.mu, func() error {
		s.waiting[pluginID] = preview
		return nil
	})
}

// replace puts the files of a new version in place of the installed one. The
// caller holds reloadMu. The state file names both versions before any file
// moves, so a crash leaves either the old version or the new one, never a
// version whose origin and approval are lost.
func (s *Service) replace(ctx context.Context, current pluginsinfra.DiscoveredPlugin, files string, next nextVersion) error {
	pluginID := current.Manifest.ID
	if err := s.changeRecord(pluginID, func(record *pluginRecord) { record.Next = &next }); err != nil {
		return err
	}
	s.setMoving(pluginID, true)
	s.stopHost(ctx, pluginID)
	fail := func(cause error) error {
		err := errors.Join(cause, s.changeRecord(pluginID, func(record *pluginRecord) { record.Next = nil }))
		s.setMoving(pluginID, false)
		s.restart(ctx, pluginID)
		return notSaved(err)
	}
	name := filepath.Base(current.BaseDir)
	swap, err := s.area.Replace(files, name)
	if err != nil {
		return fail(err)
	}
	item, _, err := pluginsinfra.LoadPluginDir(ctx, current.BaseDir, current.Source)
	if err == nil && item.ContentHash != next.Origin.ContentHash {
		err = fmt.Errorf("%w: %s", ErrPluginChanged, pluginID)
	}
	if err != nil {
		return fail(errors.Join(err, swap.Undo()))
	}
	if next.Approval != nil {
		s.forgetTools(pluginID)
	}
	s.adopt(ctx, item)
	// When this fails, the file on disk still has Next, which fits these files.
	_ = s.saveState()
	swap.Keep()
	_ = s.area.DropWaiting(name)
	return nil
}

// Removal says how to remove a plugin. Without ByHuman a plugin with saved
// connections stays.
type Removal struct {
	DeleteData bool
	ByHuman    bool
}

// Remove deletes a plugin with its approval, origin and connections, and its own data when
// the user wants that. A development folder is only forgotten, never deleted.
func (s *Service) Remove(ctx context.Context, pluginID string, how Removal) error {
	<-s.discovered
	ctx = context.WithoutCancel(ctx)
	err := lockscope.WithMutexLock(&s.reloadMu, func() error {
		return s.remove(ctx, pluginID, how.ByHuman)
	})
	if err != nil {
		return err
	}
	s.emit("plugin.updated", pluginID, "removed")
	if dir := s.PluginDataDir(pluginID); how.DeleteData && dir != "" {
		return notSaved(os.RemoveAll(dir))
	}
	return nil
}

func (s *Service) remove(ctx context.Context, pluginID string, byHuman bool) error {
	var mp *managedPlugin
	var record pluginRecord
	var linked bool
	err := lockscope.WithMutexLock(&s.mu, func() error {
		mp, linked = s.plugins[pluginID], s.development[pluginID] != nil
		record = s.records[pluginID]
		switch {
		case mp == nil && !linked:
			return fmt.Errorf("%w: %s", ErrPluginNotFound, pluginID)
		case !linked && mp.discovered.Source != domain.SourceUserDir:
			return installFailed(domain.InstallNotRemovable, "%s is not in the plugins folder of Conduit", pluginID)
		case rules.DecideRemoval(len(record.Connections), byHuman).Kind == rules.RemovalNeedsHuman:
			return ErrRemovalNeedsHuman
		}
		delete(s.plugins, pluginID)
		delete(s.records, pluginID)
		delete(s.waiting, pluginID)
		delete(s.queues, pluginID)
		s.stopAgentsLocked(pluginID)
		s.endPanelsLocked()
		return nil
	})
	if err != nil {
		return err
	}
	// The approval goes first. After a crash here the plugin only asks again.
	if err = s.saveState(); err == nil {
		if mp != nil {
			_ = mp.host.Stop(ctx)
		}
		s.followEditor()
		if !linked {
			err = s.area.Remove(mp.discovered.BaseDir)
		}
	}
	if err != nil {
		_ = lockscope.WithMutexLock(&s.mu, func() error {
			s.records[pluginID] = record
			if mp != nil {
				s.plugins[pluginID] = mp
			}
			return nil
		})
		s.followEditor()
		s.restart(ctx, pluginID)
		return notSaved(errors.Join(err, s.saveState()))
	}
	s.unlink(pluginID)
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		delete(s.toolMemory, pluginID)
		return nil
	})
	_ = s.area.DropWaiting(rules.FolderName(pluginID))
	// What stays in the keychain is a warning: the plugin itself is gone.
	_ = s.forgetSecrets(ctx, pluginID, record.Connections)
	return nil
}

// PluginDataDir is where the own data of a plugin has to be, so that removing
// the plugin can delete it. It is empty when the service keeps none.
func (s *Service) PluginDataDir(pluginID string) string {
	if s.dataDir == "" {
		return ""
	}
	return filepath.Join(s.dataDir, rules.FolderName(pluginID))
}

func (s *Service) repositoryAt(address string) (string, error) {
	switch decision := rules.DecideAddress(address, s.allowLocal); decision.Kind {
	case rules.AddressRemote, rules.AddressLocal:
		return decision.Repository, nil
	case rules.AddressHasPassword:
		return "", installFailed(domain.InstallAddressHasPassword, "%s", decision.Reason)
	default:
		return "", installFailed(domain.InstallInvalidAddress, "%s", decision.Reason)
	}
}

func (s *Service) findRelease(ctx context.Context, repository, version string) (domain.Release, error) {
	refs, err := s.repositories.List(ctx, repository)
	if err != nil {
		return domain.Release{}, err
	}
	switch decision := rules.ChooseRelease(refs, version); decision.Kind {
	case rules.ReleaseFound:
		return decision.Release, nil
	case rules.ReleaseInvalidVersion:
		return domain.Release{}, installFailed(domain.InstallInvalidVersion, "%s", decision.Reason)
	case rules.ReleaseEmpty:
		return domain.Release{}, installFailed(domain.InstallNoManifest, "%s", decision.Reason)
	default:
		return domain.Release{}, installFailed(domain.InstallVersionNotFound, "%s", decision.Reason)
	}
}

func (s *Service) fetch(ctx context.Context, repository string, release domain.Release) (stagedInstall, error) {
	folder, err := s.area.NewStaging()
	if err != nil {
		return stagedInstall{}, notSaved(err)
	}
	staged := stagedInstall{
		folder:    folder,
		origin:    domain.Origin{Kind: domain.OriginGit, Repository: repository, Commit: release.Commit, Tag: release.Tag, Branch: release.Branch},
		expiresAt: s.now().Add(stagedInstallLife),
	}
	if err := s.repositories.Fetch(ctx, repository, release, staged.files()); err != nil {
		staged.drop()
		return stagedInstall{}, err
	}
	if staged.preview, err = s.PreviewInstall(ctx, staged.files(), staged.origin); err != nil {
		staged.drop()
		return stagedInstall{}, pluginError(err)
	}
	return staged, nil
}

func (i stagedInstall) drop() { _ = os.RemoveAll(i.folder) }

// checkFree refuses an id that is taken, so installing never replaces a plugin.
func (s *Service) checkFree(pluginID string) error {
	var taken bool
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		taken = s.plugins[pluginID] != nil || s.development[pluginID] != nil
		return nil
	})
	if !taken {
		_, err := os.Lstat(s.area.Installed(rules.FolderName(pluginID)))
		taken = !errors.Is(err, os.ErrNotExist)
	}
	if taken {
		return installFailed(domain.InstallAlreadyInstalled, "a plugin with the id %s is already there", pluginID)
	}
	return nil
}

// installedFromGit returns a plugin that the installer put in place and nobody
// edited since.
func (s *Service) installedFromGit(pluginID string) (pluginsinfra.DiscoveredPlugin, domain.Origin, error) {
	if _, err := s.find(pluginID); err != nil {
		return pluginsinfra.DiscoveredPlugin{}, domain.Origin{}, err
	}
	var item pluginsinfra.DiscoveredPlugin
	var record *domain.OriginRecord
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if mp := s.plugins[pluginID]; mp != nil {
			item, record = mp.discovered, s.records[pluginID].Origin
		}
		return nil
	})
	if record == nil || record.Kind != domain.OriginGit || item.Source != domain.SourceUserDir {
		return item, domain.Origin{}, installFailed(domain.InstallNotFromGit, "%s was not installed from Git", pluginID)
	}
	fresh, err := reread(s.ctx, item)
	if err != nil {
		return item, domain.Origin{}, pluginError(err)
	}
	if fresh.ContentHash != record.ContentHash {
		return item, domain.Origin{}, installFailed(domain.InstallLocallyChanged, "the files of %s were changed on this computer", pluginID)
	}
	return fresh, record.Origin, nil
}

func (s *Service) approvalOf(pluginID string) domain.ApprovalKind {
	kind := domain.ApprovalRequired
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if mp := s.plugins[pluginID]; mp != nil {
			kind = mp.decision.Kind
		}
		return nil
	})
	return kind
}

// adopt makes the service use a plugin that the installer just put in place.
func (s *Service) adopt(ctx context.Context, item pluginsinfra.DiscoveredPlugin) {
	var change hostChange
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		change = s.applyLocked(item)
		return nil
	})
	s.stopReplaced(ctx, change)
	s.saveWithdrawals()
	s.setMoving(item.Manifest.ID, false)
	if change.start {
		s.startDiscovered(ctx, item.Manifest.ID)
	}
}

// setMoving takes the plugin away from the editor while its files are replaced,
// and lets no process of it start. Windows cannot move a folder that is in use.
func (s *Service) setMoving(pluginID string, moving bool) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if mp := s.plugins[pluginID]; mp != nil {
			mp.moving = moving
		}
		if done := s.moves[pluginID]; done != nil {
			close(done)
			delete(s.moves, pluginID)
		}
		if moving {
			s.moves[pluginID] = make(chan struct{})
		}
		return nil
	})
	s.followEditor()
}

func (s *Service) forgetTools(pluginID string) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if memory := s.toolMemory[pluginID]; memory != nil {
			memory.Forget()
		}
		return nil
	})
}

func (s *Service) stopHost(ctx context.Context, pluginID string) {
	if host, err := s.hostOf(pluginID); err == nil {
		_ = host.Stop(ctx)
	}
}

// restart runs a plugin again that the installer stopped, if it is on.
func (s *Service) restart(ctx context.Context, pluginID string) {
	var runs bool
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		mp := s.plugins[pluginID]
		runs = mp != nil && mp.enabled && mp.decision.MayRun()
		return nil
	})
	if runs {
		s.startDiscovered(ctx, pluginID)
	}
}

// changeRecord saves a change, or takes it back when it cannot be saved.
func (s *Service) changeRecord(pluginID string, change func(*pluginRecord)) error {
	var before pluginRecord
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		before = s.records[pluginID]
		record := before
		change(&record)
		s.records[pluginID] = record
		return nil
	})
	if err := s.saveState(); err != nil {
		_ = lockscope.WithMutexLock(&s.mu, func() error {
			s.records[pluginID] = before
			return nil
		})
		return notSaved(err)
	}
	return nil
}

func (s *Service) keepStaged(installID string, staged stagedInstall) {
	now := s.now()
	var dropped []*stagedInstall
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		for key, other := range s.staged {
			if now.After(other.expiresAt) {
				dropped = append(dropped, other)
				delete(s.staged, key)
			}
		}
		for len(s.staged) >= maxStagedInstalls {
			var oldest string
			for key, other := range s.staged {
				if oldest == "" || other.expiresAt.Before(s.staged[oldest].expiresAt) {
					oldest = key
				}
			}
			dropped = append(dropped, s.staged[oldest])
			delete(s.staged, oldest)
		}
		s.staged[installID] = &staged
		return nil
	})
	for _, other := range dropped {
		other.drop()
	}
}

func (s *Service) takeStaged(installID string) (stagedInstall, bool) {
	var staged *stagedInstall
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		staged = s.staged[installID]
		delete(s.staged, installID)
		return nil
	})
	if staged == nil {
		return stagedInstall{}, false
	}
	if s.now().After(staged.expiresAt) {
		staged.drop()
		return stagedInstall{}, false
	}
	return *staged, true
}

// settleNextLocked makes an update the installed version once its files are
// found in place, whether by the installer, by a start or after a crash.
func (s *Service) settleNextLocked(item pluginsinfra.DiscoveredPlugin) {
	record := s.records[item.Manifest.ID]
	if record.Next == nil || rules.ResolveOrigin(&record.Next.Origin, item.BaseDir, item.ContentHash).Kind != domain.OriginGit {
		return
	}
	origin := record.Next.Origin
	record.Origin = &origin
	if record.Next.Approval != nil {
		record.Approval = record.Next.Approval
	}
	record.Next = nil
	s.records[item.Manifest.ID] = record
	s.forgetWaitingLocked(item.Manifest.ID)
	s.unsaved = true
}

func (s *Service) forgetWaitingLocked(pluginID string) {
	delete(s.waiting, pluginID)
	if record, ok := s.records[pluginID]; ok {
		record.Waiting = nil
		s.records[pluginID] = record
	}
}

func (s *Service) waitingLocked(pluginID string) *domain.InstallPreview {
	if preview, ok := s.waiting[pluginID]; ok {
		return &preview
	}
	return nil
}

func (s *Service) waitingCommit(pluginID string) string {
	var commit string
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if waiting := s.records[pluginID].Waiting; waiting != nil {
			commit = waiting.Commit
		}
		return nil
	})
	return commit
}

// recoverInstalls runs before the first scan. It ends what a crash interrupted
// and reads the updates that wait for approval.
func (s *Service) recoverInstalls(ctx context.Context) {
	if s.userPluginsDir == "" {
		return
	}
	if err := s.area.Recover(); err != nil {
		_ = lockscope.WithMutexLock(&s.mu, func() error {
			s.stateWarning = joinWarnings(s.stateWarning, "a plugin install could not be cleaned up: "+err.Error())
			return nil
		})
	}
	waiting := map[string]domain.OriginRecord{}
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		for pluginID, record := range s.records {
			if record.Waiting != nil {
				waiting[pluginID] = *record.Waiting
			}
		}
		return nil
	})
	for pluginID, record := range waiting {
		preview, err := s.PreviewInstall(ctx, s.area.Waiting(rules.FolderName(pluginID)), record.Origin)
		_ = lockscope.WithMutexLock(&s.mu, func() error {
			if err != nil || preview.ContentHash != record.ContentHash || preview.Manifest.ID != pluginID {
				s.forgetWaitingLocked(pluginID)
				s.unsaved = true
				return nil
			}
			s.waiting[pluginID] = preview
			return nil
		})
	}
}

// dropUnusedNext runs after the first scan. A next version that no scan found in
// place never got there.
func (s *Service) dropUnusedNext() {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		for pluginID, record := range s.records {
			if record.Next != nil && s.plugins[pluginID] != nil {
				record.Next = nil
				s.records[pluginID] = record
				s.unsaved = true
			}
		}
		return nil
	})
	s.saveWithdrawals()
}

func joinWarnings(first, second string) string {
	if first == "" {
		return second
	}
	return first + "; " + second
}

// pluginError gives a code to a folder that is not a usable plugin.
func pluginError(err error) error {
	var known *domain.InstallError
	if err == nil || errors.As(err, &known) || errors.Is(err, context.Canceled) {
		return err
	}
	code := domain.InstallInvalidPlugin
	switch {
	case errors.Is(err, pluginsinfra.ErrNoManifest):
		code = domain.InstallNoManifest
	case errors.Is(err, pluginsinfra.ErrConduitTooOld):
		code = domain.InstallNeedsNewerConduit
	}
	return &domain.InstallError{Code: code, Detail: pluginsinfra.LoadErrorText(err), Err: err}
}

// notSaved gives a code to a failure of the disk.
func notSaved(err error) error {
	var known *domain.InstallError
	if err == nil || errors.As(err, &known) {
		return err
	}
	return &domain.InstallError{Code: domain.InstallNotSaved, Err: err}
}
