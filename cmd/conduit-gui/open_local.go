package main

import (
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/MartinAndreev/conduit/internal/fileuri"
)

func resolveExistingLocalPath(rawPath string) (string, error) {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" {
		return "", fmt.Errorf("local path is empty")
	}
	if fileuri.Is(trimmed) {
		path, ok := fileuri.ToPath(trimmed)
		if !ok {
			return "", fmt.Errorf("not a file on this computer: %s", trimmed)
		}
		trimmed = path
	} else {
		// Strip optional #L10-L20 fragment if passed directly.
		if idx := strings.IndexByte(trimmed, '#'); idx >= 0 {
			trimmed = trimmed[:idx]
		}
		if decoded, err := url.PathUnescape(trimmed); err == nil {
			trimmed = decoded
		}
	}
	if runtime.GOOS == "windows" && len(trimmed) >= 3 && trimmed[0] == '/' && trimmed[2] == ':' {
		trimmed = trimmed[1:]
	}
	cleaned := filepath.Clean(trimmed)
	if !filepath.IsAbs(cleaned) {
		return "", fmt.Errorf("path must be absolute: %s", cleaned)
	}
	if _, err := os.Stat(cleaned); err != nil {
		return "", fmt.Errorf("path not found: %s", cleaned)
	}
	return cleaned, nil
}

func openLocalPathOS(rawPath string) error {
	target, err := resolveExistingLocalPath(rawPath)
	if err != nil {
		return err
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", target)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", target)
	default:
		cmd = exec.Command("xdg-open", target)
	}
	return cmd.Start()
}

func revealInFileManagerOS(rawPath string) error {
	target, err := resolveExistingLocalPath(rawPath)
	if err != nil {
		return err
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", "-R", target)
	case "windows":
		cmd = exec.Command("explorer", "/select,"+target)
	default:
		dir := target
		if info, serr := os.Stat(target); serr == nil && !info.IsDir() {
			dir = filepath.Dir(target)
		}
		cmd = exec.Command("xdg-open", dir)
	}
	return cmd.Start()
}
