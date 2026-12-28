package pluginsinfra

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/MartinAndreev/conduit/internal/plugins/rules"
)

var (
	ErrProjectFileInvalid   = errors.New("invalid path")
	ErrProjectFileProtected = errors.New("protected file")
	ErrProjectFileMissing   = errors.New("no such file in the project")
	ErrProjectFileTooLarge  = errors.New("file is too large for a plugin")
)

// ReadProjectFile reads a file for a panel. The path is checked as it was given
// and again after its links are followed.
func ReadProjectFile(ctx context.Context, projectRoot, name string, limit int64) ([]byte, error) {
	if err := checkProjectFile(name); err != nil {
		return nil, err
	}
	base, err := filepath.EvalSymlinks(projectRoot)
	if err != nil {
		return nil, fmt.Errorf("open project: %w", err)
	}
	target, err := filepath.EvalSymlinks(filepath.Join(base, filepath.FromSlash(name)))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%w: %s", ErrProjectFileMissing, name)
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, pathless(err))
	}
	inside, err := filepath.Rel(base, target)
	if err != nil || !filepath.IsLocal(inside) {
		return nil, fmt.Errorf("%w: %s leads out of the project", ErrProjectFileInvalid, name)
	}
	if err := checkProjectFile(filepath.ToSlash(inside)); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return nil, fmt.Errorf("open project: %w", pathless(err))
	}
	defer root.Close()
	raw, err := readRegularFile(root, filepath.ToSlash(inside), limit)
	switch {
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, errNotRegular):
		return nil, fmt.Errorf("%w: %s", ErrProjectFileMissing, name)
	case errors.Is(err, ErrPluginFileTooLarge):
		return nil, fmt.Errorf("%w: %s is over %d MB", ErrProjectFileTooLarge, name, limit>>20)
	case err != nil:
		return nil, fmt.Errorf("read %s: %w", name, pathless(err))
	}
	return raw, nil
}

func checkProjectFile(name string) error {
	switch decision := rules.DecideProjectFile(name); decision.Kind {
	case rules.ProjectFileAllowed:
		return nil
	case rules.ProjectFileProtected:
		return fmt.Errorf("%w: %s", ErrProjectFileProtected, decision.Reason)
	default:
		return fmt.Errorf("%w: %s", ErrProjectFileInvalid, decision.Reason)
	}
}

// pathless drops the absolute path from a file error: the text goes to a panel.
func pathless(err error) error {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		return pathErr.Err
	}
	var linkErr *os.LinkError
	if errors.As(err, &linkErr) {
		return linkErr.Err
	}
	return err
}
