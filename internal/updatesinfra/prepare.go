package updatesinfra

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/MartinAndreev/conduit/internal/updates"
	"github.com/MartinAndreev/conduit/internal/updates/rules"
)

// MaxPackageBytes is much more than a package of Conduit has.
const MaxPackageBytes = 400 << 20

// Package is what one update installs, and where.
type Package struct {
	Installation updates.Installation
	Release      updates.Release
	AssetName    string
	From         string
	Daemon       DaemonStart
}

// Progress reports the phase, and for a download how far it is.
type Progress func(phase updates.Phase, done, total int64)

// Prepare downloads, checks and unpacks the new version into the area and writes
// the journal for the helper. Nothing that is installed changes.
func (a *LockedArea) Prepare(ctx context.Context, github *GitHub, p Package, progress Progress) error {
	asset, found := p.Release.Asset(p.AssetName)
	if !found {
		return badPackage("the release has no %s", p.AssetName)
	}
	if asset.Size <= 0 || asset.Size > MaxPackageBytes {
		return &updates.Error{Problem: updates.ProblemTooLarge, Detail: "the package has an unexpected size"}
	}
	progress(updates.PhaseDownloading, 0, asset.Size)
	listed, err := github.Checksum(ctx, p.Release, asset.Name)
	if err != nil {
		return err
	}
	checksum := rules.DecideChecksum(asset.SHA256, listed)
	if checksum.Kind != rules.ChecksumKnown {
		return &updates.Error{Problem: updates.ProblemChecksum, Detail: checksum.Reason}
	}
	archive := a.path(areaPackageFile)
	err = github.Download(ctx, asset, checksum.Expected, archive, func(done int64) {
		progress(updates.PhaseDownloading, done, asset.Size)
	})
	if err != nil {
		return err
	}

	progress(updates.PhaseVerifying, 0, 0)
	isApp := p.Installation.Kind == updates.InstallMacApp
	if err := Unpack(archive, a.path(areaNewFolder), strings.HasSuffix(asset.Name, ".zip"), isApp); err != nil {
		return err
	}
	if err := os.Remove(archive); err != nil {
		return err
	}
	root, err := packageRoot(a.path(areaNewFolder), p.Installation.Kind)
	if err != nil {
		return err
	}
	staged := filepath.Join(areaNewFolder, root)
	unpacked := updates.Installation{Kind: p.Installation.Kind, Root: a.path(staged)}
	if err := verify(ctx, unpacked, p.Installation, p.Release.Version); err != nil {
		return err
	}
	if isApp {
		if err := a.probeExchange(); err != nil {
			return &updates.Error{Problem: updates.ProblemNotWritable, Detail: "this disk can't replace an app in one step", Err: err}
		}
	}
	journal := Journal{Installation: p.Installation, From: p.From, To: p.Release.Version, Staged: staged, Daemon: p.Daemon, Phase: rules.SwapPrepared}
	swapper := Swapper{Area: a.Area, Journal: journal}
	for _, name := range swapNames(p.Installation, unpacked) {
		file := SwapFile{Name: name}
		file.OldSHA256 = swapper.checksum(swapper.installed(file))
		file.NewSHA256 = swapper.checksum(swapper.staged(file))
		journal.Files = append(journal.Files, file)
	}
	return a.WriteJournal(journal)
}

// swapNames are the files to replace. The folder can have other things of the
// user, so besides the programs only texts that are already there are replaced.
func swapNames(installed, unpacked updates.Installation) []string {
	if installed.Kind == updates.InstallMacApp {
		return []string{"."}
	}
	names := []string{filepath.Base(DaemonProgram(installed)), filepath.Base(WindowProgram(installed))}
	texts := slices.DeleteFunc([]string{"LICENSE.md", "THIRD_PARTY_NOTICES.txt"}, func(name string) bool {
		return !isProgram(filepath.Join(installed.Root, name)) || !isProgram(filepath.Join(unpacked.Root, name))
	})
	return append(names, texts...)
}

// probeExchange finds out before anything stops whether the disk can swap folders.
func (a Area) probeExchange() error {
	one, err := os.MkdirTemp(a.Dir, "probe-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(one)
	two, err := os.MkdirTemp(a.Dir, "probe-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(two)
	return exchange(one, two)
}
