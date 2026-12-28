package browserinfra

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	domain "github.com/MartinAndreev/conduit/internal/browser"
)

// DiscoverChromium locates a Chromium/Chrome binary suitable for headless CDP.
// Order: CONDUIT_BROWSER_PATH -> Playwright Chromium cache -> installed OS
// Chrome/Chromium/Brave/Edge -> PATH lookup.
func DiscoverChromium() (string, error) {
	if custom := strings.TrimSpace(os.Getenv("CONDUIT_BROWSER_PATH")); custom != "" {
		if isExecutableFile(custom) {
			return custom, nil
		}
	}

	if pw := discoverPlaywrightChromium(); pw != "" {
		return pw, nil
	}

	for _, candidate := range osBrowserCandidates() {
		if isExecutableFile(candidate) {
			return candidate, nil
		}
	}

	for _, name := range []string{
		"google-chrome",
		"google-chrome-stable",
		"chromium",
		"chromium-browser",
		"brave-browser",
		"microsoft-edge",
	} {
		if found, err := exec.LookPath(name); err == nil && isExecutableFile(found) {
			return found, nil
		}
	}

	return "", domain.ErrBrowserNotFound
}

func discoverPlaywrightChromium() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	var cacheDir string
	switch runtime.GOOS {
	case "darwin":
		cacheDir = filepath.Join(home, "Library", "Caches", "ms-playwright")
	case "windows":
		if local := os.Getenv("LOCALAPPDATA"); local != "" {
			cacheDir = filepath.Join(local, "ms-playwright")
		}
	default:
		cacheDir = filepath.Join(home, ".cache", "ms-playwright")
	}
	if cacheDir == "" {
		return ""
	}
	entries, err := os.ReadDir(cacheDir)
	if err != nil {
		return ""
	}
	var dirs []string
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), "chromium-") {
			dirs = append(dirs, e.Name())
		}
	}
	// Highest revision first (lexicographic descending works for chromium-1194, 1234, 1254).
	sort.Sort(sort.Reverse(sort.StringSlice(dirs)))

	for _, d := range dirs {
		base := filepath.Join(cacheDir, d)
		var relCandidates []string
		switch runtime.GOOS {
		case "darwin":
			relCandidates = []string{
				"chrome-mac-arm64/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing",
				"chrome-mac/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing",
				"chrome-mac/Chromium.app/Contents/MacOS/Chromium",
			}
		case "windows":
			relCandidates = []string{
				"chrome-win/chrome.exe",
				"chrome-win64/chrome.exe",
			}
		default:
			relCandidates = []string{
				"chrome-linux/chrome",
				"chrome-linux64/chrome",
			}
		}
		for _, rel := range relCandidates {
			p := filepath.Join(base, rel)
			if isExecutableFile(p) {
				return p
			}
		}
	}
	return ""
}

func osBrowserCandidates() []string {
	switch runtime.GOOS {
	case "darwin":
		return []string{
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
			"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
		}
	case "windows":
		return []string{
			`C:\Program Files\Google\Chrome\Application\chrome.exe`,
			`C:\Program Files (x86)\Google\Chrome\Application\chrome.exe`,
			`C:\Program Files\Microsoft\Edge\Application\msedge.exe`,
		}
	default:
		return []string{
			"/usr/bin/google-chrome",
			"/usr/bin/google-chrome-stable",
			"/usr/bin/chromium",
			"/usr/bin/chromium-browser",
		}
	}
}

func isExecutableFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return info.Mode()&0o111 != 0
}
