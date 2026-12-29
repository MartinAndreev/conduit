package updatesinfra

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"

	"github.com/MartinAndreev/conduit/internal/updates"
	"github.com/MartinAndreev/conduit/internal/updates/rules"
)

// Swapper replaces the files of an installation with the staged ones.
//
// The app of macOS changes places with the new one in a single step. In a folder
// every file is replaced by one rename after all old files were kept, and a
// crash between two renames is ended by a Recoverer.
type Swapper struct {
	Area    Area
	Journal Journal

	hooks hooks
	// changed means that this process replaced an installed file.
	changed bool
}

// hooks let tests stop or fail an update at each step.
type hooks struct {
	// step runs before each change on the disk.
	step   func(name string) error
	rename func(source, target string) error
}

func (s Swapper) before(name string) error {
	if s.hooks.step == nil {
		return nil
	}
	return s.hooks.step(name)
}

// enter makes a phase durable before its first change. The new version can have
// filled the disk, so there is a spare file to give up for the journal.
func (s *Swapper) enter(phase rules.SwapPhase) error {
	next := s.Journal
	next.Phase = phase
	err := s.writeJournal(next)
	if isDiskFull(err) && os.Remove(s.Area.path(areaSpareFile)) == nil {
		err = s.writeJournal(next)
	}
	if err == nil {
		s.Journal = next
	}
	return err
}

func (s *Swapper) writeJournal(next Journal) error {
	if err := s.before("journal " + string(next.Phase)); err != nil {
		return err
	}
	return s.Area.WriteJournal(next)
}

// MarkTried remembers that the new version was started and did not come up.
func (s *Swapper) MarkTried() error {
	next := s.Journal
	next.Tried = true
	if err := s.writeJournal(next); err != nil {
		return err
	}
	s.Journal = next
	return nil
}

func (s Swapper) installed(file SwapFile) string {
	return filepath.Join(s.Journal.Installation.Root, file.Name)
}
func (s Swapper) staged(file SwapFile) string {
	return s.Area.path(s.Journal.Staged, file.Name)
}
func (s Swapper) kept(file SwapFile) string { return s.Area.path(areaOldFolder, file.Name) }

func (s Swapper) isApp() bool { return s.Journal.Installation.Kind == updates.InstallMacApp }

// checksum identifies a file, and an app by the program in it.
func (s Swapper) checksum(path string) string {
	if s.isApp() {
		path = filepath.Join(path, filepath.FromSlash(macDaemonProgram))
	}
	sum, _ := fileSHA256(path)
	return sum
}

// CheckStaged makes sure that the new files are still the ones that were checked.
func (s Swapper) CheckStaged() error {
	if len(s.Journal.Files) == 0 {
		return errors.New("the journal of the update has no files")
	}
	for _, file := range s.Journal.Files {
		if file.NewSHA256 == "" || s.checksum(s.staged(file)) != file.NewSHA256 {
			return fmt.Errorf("the new file %s has changed", file.Name)
		}
	}
	return nil
}

// VerifyStaged checks everything again right before the exchange, because a lot
// of time can pass after the download. A checksum covers one program of an app, so
// macOS checks the signature of all of it.
func (s Swapper) VerifyStaged(ctx context.Context) error {
	if err := s.CheckStaged(); err != nil {
		return err
	}
	for _, file := range s.Journal.Files {
		if s.checksum(s.installed(file)) != file.OldSHA256 {
			return fmt.Errorf("the installed %s has changed since the download", file.Name)
		}
	}
	if !s.isApp() {
		return nil
	}
	return verifyApp(ctx, s.staged(s.Journal.Files[0]), s.Journal.Installation.Root, s.Journal.To)
}

// Swap puts the new files in place. After an error the old ones are back, unless
// the area is still pending.
func (s *Swapper) Swap() error {
	if !s.isApp() {
		if err := s.keepOld(); err != nil {
			return err
		}
	}
	if err := s.enter(rules.SwapReplacing); err != nil {
		return err
	}
	err := s.replaceAll()
	if err == nil {
		err = s.enter(rules.SwapReplaced)
	}
	if err == nil {
		return nil
	}
	undone := s.Undo()
	if undone == nil {
		undone = s.Area.End()
	}
	return errors.Join(err, undone)
}

func (s *Swapper) replaceAll() error {
	for _, file := range s.Journal.Files {
		if s.checksum(s.installed(file)) == file.NewSHA256 {
			continue
		}
		if err := s.before("replace " + file.Name); err != nil {
			return err
		}
		s.changed = true
		if err := s.replace(file); err != nil {
			return fmt.Errorf("replace %s: %w", file.Name, err)
		}
	}
	s.syncInstalled()
	return nil
}

// syncInstalled makes the new names durable before the journal relies on them.
func (s Swapper) syncInstalled() {
	if s.isApp() {
		syncDir(filepath.Dir(s.Journal.Installation.Root))
		return
	}
	syncDir(s.Journal.Installation.Root)
}

func (s Swapper) keepOld() error {
	if err := s.before("keep"); err != nil {
		return err
	}
	if err := os.MkdirAll(s.Area.path(areaOldFolder), 0o700); err != nil {
		return err
	}
	for _, file := range s.Journal.Files {
		if file.OldSHA256 == "" {
			continue
		}
		if err := copyFile(s.installed(file), s.kept(file)); err != nil {
			return fmt.Errorf("keep %s: %w", file.Name, err)
		}
		if s.checksum(s.kept(file)) != file.OldSHA256 {
			return fmt.Errorf("the installed file %s has changed", file.Name)
		}
	}
	syncDir(s.Area.path(areaOldFolder))
	return nil
}

// replace also works when the installed file was already moved away.
func (s Swapper) replace(file SwapFile) error {
	if _, err := os.Lstat(s.installed(file)); errors.Is(err, fs.ErrNotExist) {
		return os.Rename(s.staged(file), s.installed(file))
	}
	if s.isApp() {
		return exchange(s.staged(file), s.installed(file))
	}
	return s.move(s.staged(file), s.installed(file))
}

// move replaces target in one step. Windows refuses that for a program that
// still runs, for example a terminal interface, but lets it be moved away.
func (s Swapper) move(source, target string) error {
	err := os.Rename(source, target)
	if err == nil {
		return nil
	}
	aside, asideErr := s.asidePath()
	if asideErr != nil {
		return errors.Join(err, asideErr)
	}
	if asideErr := os.Rename(target, aside); asideErr != nil {
		return errors.Join(err, asideErr)
	}
	if stop := s.before("move " + filepath.Base(target)); stop != nil {
		return stop
	}
	if err := os.Rename(source, target); err != nil {
		return errors.Join(err, os.Rename(aside, target))
	}
	return nil
}

func (s Swapper) asidePath() (string, error) {
	if err := os.MkdirAll(s.Area.path(areaAsideFolder), 0o700); err != nil {
		return "", err
	}
	for i := 0; ; i++ {
		path := s.Area.path(areaAsideFolder, strconv.Itoa(i))
		if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
			return path, nil
		} else if err != nil {
			return "", err
		}
	}
}

// Undo puts back every old file that is not in place. It can run again, and needs
// no free space.
func (s *Swapper) Undo() error {
	var errs []error
	for _, file := range s.Journal.Files {
		if s.checksum(s.installed(file)) == file.OldSHA256 {
			continue
		}
		err := s.before("undo " + file.Name)
		if err == nil {
			err = s.putBack(file)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("put back %s: %w", file.Name, err))
		}
	}
	s.syncInstalled()
	return errors.Join(errs...)
}

func (s *Swapper) putBack(file SwapFile) error {
	target := s.installed(file)
	if s.isApp() {
		switch s.checksum(s.staged(file)) {
		case file.OldSHA256:
			s.changed = true
			return s.replace(file)
		case file.NewSHA256:
			// It was back already, and a person installed another one since then.
			return nil
		}
		return errors.New("the old app is not where the update left it")
	}
	if file.OldSHA256 == "" {
		s.changed = true
		return os.Remove(target)
	}
	if _, err := os.Lstat(s.kept(file)); errors.Is(err, fs.ErrNotExist) {
		return nil // Like above: a kept file leaves the area only when it is back.
	}
	s.changed = true
	return s.move(s.kept(file), target)
}

// files leaves out a text that is the same in both versions: it says nothing.
func (s Swapper) files() []rules.FileFacts {
	facts := make([]rules.FileFacts, 0, len(s.Journal.Files))
	for _, file := range s.Journal.Files {
		if file.OldSHA256 == file.NewSHA256 {
			continue
		}
		fact := rules.FileFacts{Installed: rules.FileBroken, StagedIntact: s.checksum(s.staged(file)) == file.NewSHA256}
		switch s.checksum(s.installed(file)) {
		case file.NewSHA256:
			fact.Installed = rules.FileNew
		case file.OldSHA256:
			fact.Installed = rules.FileOld
		}
		facts = append(facts, fact)
	}
	return facts
}

func fileSHA256(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	sum := sha256.New()
	if _, err := io.Copy(sum, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}

func copyFile(source, target string) (err error) {
	from, err := os.Open(source)
	if err != nil {
		return err
	}
	defer from.Close()
	info, err := from.Stat()
	if err != nil {
		return err
	}
	to, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, info.Mode().Perm())
	if err != nil {
		return err
	}
	_, err = io.Copy(to, from)
	return errors.Join(err, flush(to), to.Close())
}
