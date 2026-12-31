package updates

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/updatesinfra"
)

type news struct {
	Seen string `json:"seen"`
}

// NoteFirstStart marks the news of this version as seen when there is no data yet,
// because nothing is new in a first installation. Call it before the data is created.
func NoteFirstStart(dataDir, version string) error {
	for _, name := range []string{newsFile, "conduit.db"} {
		if _, err := os.Stat(filepath.Join(dataDir, name)); !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return updatesinfra.WriteJSON(filepath.Join(dataDir, newsFile), news{Seen: version})
}

// SeeNews remembers that the user saw the news of a version, in any window.
func (s *Service) SeeNews(version string) (Status, error) {
	if err := updatesinfra.WriteJSON(filepath.Join(s.cfg.DataDir, newsFile), news{Seen: version}); err != nil {
		return Status{}, err
	}
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.seenNews = version
		return nil
	})
	s.publish()
	return s.Status(), nil
}
