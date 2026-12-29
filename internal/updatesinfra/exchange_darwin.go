//go:build darwin

package updatesinfra

import "golang.org/x/sys/unix"

// exchange swaps two paths in one step, so there is no moment without an app.
func exchange(a, b string) error { return unix.RenamexNp(a, b, unix.RENAME_SWAP) }
