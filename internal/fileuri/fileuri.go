// Package fileuri turns local paths into file:// addresses and back. On Windows
// a path starts with a drive and has other separators, so C:\a b is
// file:///C:/a%20b.
package fileuri

import (
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
)

const scheme = "file://"

// FromPath returns the address of an absolute path.
func FromPath(path string) string {
	return fromPath(path, runtime.GOOS == "windows")
}

// ToPath returns the path that an address means on this computer, and false for
// an address that is not a file here.
func ToPath(uri string) (string, bool) {
	path, ok := toPath(strings.TrimSpace(uri), runtime.GOOS == "windows")
	return filepath.FromSlash(path), ok
}

// Is reports whether text is a file address and not a plain path.
func Is(text string) bool {
	text = strings.TrimSpace(text)
	return len(text) >= len(scheme) && strings.EqualFold(text[:len(scheme)], scheme)
}

func fromPath(path string, windows bool) string {
	u := url.URL{Scheme: "file", Path: path}
	if windows {
		u.Path = strings.ReplaceAll(path, `\`, "/")
		if share, ok := strings.CutPrefix(u.Path, "//"); ok {
			host, rest, _ := strings.Cut(share, "/")
			u.Host, u.Path = host, "/"+rest
		} else if !strings.HasPrefix(u.Path, "/") {
			u.Path = "/" + u.Path
		}
	}
	return u.String()
}

func toPath(uri string, windows bool) (string, bool) {
	if !Is(uri) {
		return "", false
	}
	if windows {
		uri = strings.ReplaceAll(uri, `\`, "/")
	}
	u, err := url.Parse(uri)
	if err != nil || u.Path == "" {
		return "", false
	}
	local := u.Host == "" || strings.EqualFold(u.Host, "localhost")
	if !windows {
		return u.Path, local
	}
	switch {
	case local && len(u.Path) >= 3 && isDrive(u.Path[1:3]):
		return u.Path[1:], true
	case local:
		return u.Path, true
	case isDrive(u.Host):
		// file://C:/a is wrong, but Conduit wrote it until v0.12.1 and models
		// write it too.
		return u.Host + u.Path, true
	default:
		return "//" + u.Host + u.Path, true
	}
}

func isDrive(text string) bool {
	if len(text) != 2 || text[1] != ':' {
		return false
	}
	letter := text[0] | 0x20
	return letter >= 'a' && letter <= 'z'
}
