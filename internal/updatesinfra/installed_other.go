//go:build !windows

package updatesinfra

import "github.com/MartinAndreev/conduit/internal/updates"

// MarkRunning is for the installer of Windows.
func MarkRunning() {}

// NoteInstalledVersion is for the list of apps of Windows.
func NoteInstalledVersion(updates.Installation, string) error { return nil }
