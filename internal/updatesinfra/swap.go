package updatesinfra

import (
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

// ErrNotRestored means that not all old files are back. The area must stay, so
// that Recover can try again.
var ErrNotRestored = errors.New("the old version could not be put back")

// Swapper replaces the files of an installation with the staged ones.
//
// The app of macOS changes places with the new one in a single step. In a folder
// every file is replaced by one rename after all old files were kept, and a
// crash between two renames is ended by Recover.
type Swapper struct {
	Area    Area
	Journal Journal

	// step runs before each change on the disk. Tests stop there.
	step func(name string) error
}

func (s Swapper) before(name string) error {
	if s.step == nil {
		return nil
	}
	return s.step(name)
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

// Swap puts the new files in place. After an error the old ones are back.
func (s Swapper) Swap() error {
	if !s.isApp() {
		if err := s.keepOld(); err != nil {
			return err
		}
	}
	if err := s.before("journal"); err != nil {
		return err
	}
	s.Journal.Swapping = true
	if err := s.Area.WriteJournal(s.Journal); err != nil {
		return err
	}
	for _, file := range s.Journal.Files {
		if err := s.before("replace " + file.Name); err != nil {
			return err
		}
		if err := s.replace(file); err != nil {
			return errors.Join(fmt.Errorf("replace %s: %w", file.Name, err), s.Undo())
		}
	}
	return s.before("done")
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
	return nil
}

func (s Swapper) replace(file SwapFile) error {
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

// Undo puts back every old file that is not in place.
func (s Swapper) Undo() error {
	var errs []error
	for _, file := range s.Journal.Files {
		target := s.installed(file)
		current := s.checksum(target)
		switch {
		case current == file.OldSHA256:
		case s.isApp():
			if s.checksum(s.staged(file)) != file.OldSHA256 {
				errs = append(errs, errors.New("the old app is not where the update left it"))
				continue
			}
			errs = append(errs, exchange(s.staged(file), target))
		case file.OldSHA256 == "":
			errs = append(errs, os.Remove(target))
		default:
			// The copy stays until it is in place, so Undo can run again.
			restored := s.kept(file) + ".restore"
			err := copyFile(s.kept(file), restored)
			if err == nil {
				err = s.move(restored, target)
			}
			errs = append(errs, err)
		}
	}
	if err := errors.Join(errs...); err != nil {
		return errors.Join(ErrNotRestored, err)
	}
	return nil
}

// Recovery is what a repair did.
type Recovery struct {
	// Interrupted is false when there was nothing to repair.
	Interrupted bool
	Updated     bool
	From, To    string
	Reason      string
}

// Recover ends an update that a crash interrupted, so that all files are of one
// version, and deletes the leftovers. It does nothing while an update runs.
func Recover(i updates.Installation) (Recovery, error) {
	return recoverInstallation(i, nil)
}

func recoverInstallation(i updates.Installation, step func(string) error) (Recovery, error) {
	area := AreaOf(i)
	if i.Root == "" {
		return Recovery{}, nil
	}
	if _, err := os.Lstat(area.Dir); errors.Is(err, fs.ErrNotExist) {
		return Recovery{}, nil
	}
	locked, err := area.Lock()
	if updates.ProblemOf(err) == updates.ProblemBusy {
		return Recovery{}, nil
	}
	if err != nil {
		return Recovery{}, err
	}
	journal, err := area.ReadJournal()
	if err != nil {
		// The journal is written before anything changes.
		return Recovery{}, locked.Discard()
	}
	// The folder may have been moved since then.
	journal.Installation = i
	if !journal.Swapping {
		return Recovery{Interrupted: true, From: journal.From, To: journal.To, Reason: "the swap did not start"}, locked.Discard()
	}
	swapper := Swapper{Area: area, Journal: journal, step: step}
	decision := rules.DecideRecovery(swapper.facts())
	switch decision.Kind {
	case rules.RecoveryFinish:
		err = swapper.finish()
	case rules.RecoveryUndo:
		err = swapper.Undo()
	}
	result := Recovery{Interrupted: true, Updated: decision.Updated, From: journal.From, To: journal.To, Reason: decision.Reason}
	if err != nil {
		locked.Unlock()
		return result, err
	}
	return result, locked.Discard()
}

func (s Swapper) facts() []rules.FileFacts {
	facts := make([]rules.FileFacts, 0, len(s.Journal.Files))
	for _, file := range s.Journal.Files {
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

func (s Swapper) finish() error {
	for _, file := range s.Journal.Files {
		if s.checksum(s.installed(file)) == file.NewSHA256 {
			continue
		}
		if err := s.before("finish " + file.Name); err != nil {
			return err
		}
		if err := s.replaceMissing(file); err != nil {
			return errors.Join(err, s.Undo())
		}
	}
	return nil
}

// replaceMissing also works when the installed file was already moved away.
func (s Swapper) replaceMissing(file SwapFile) error {
	if _, err := os.Lstat(s.installed(file)); errors.Is(err, fs.ErrNotExist) {
		return os.Rename(s.staged(file), s.installed(file))
	}
	return s.replace(file)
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
	return errors.Join(err, to.Sync(), to.Close())
}
