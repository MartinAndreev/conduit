//go:build !darwin

package updatesinfra

import "errors"

func exchange(string, string) error { return errors.ErrUnsupported }
