package updatesinfra_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/MartinAndreev/conduit/internal/updates"
	"github.com/MartinAndreev/conduit/internal/updates/rules"
	"github.com/MartinAndreev/conduit/internal/updatesinfra"
	"github.com/MartinAndreev/conduit/internal/updatesinfra/updatestest"
)

func TestLatestRelease(t *testing.T) {
	fake := updatestest.NewGitHub(t, "0.9.0", []byte("package"))
	fake.Notes = strings.Repeat("ж", 40<<10)
	github := updatesinfra.NewGitHub(fake.Transport)

	first, err := github.Latest(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	if first.Release.Version != "0.9.0" || first.Release.PageURL != "https://github.com/MartinAndreev/conduit/releases/tag/v0.9.0" || len(first.Release.Assets) != 2 {
		t.Fatalf("unexpected release %+v", first.Release)
	}
	if notes := first.Release.Notes; len(notes) > 65<<10 || strings.ContainsRune(notes, '\uFFFD') {
		t.Fatalf("the notes were not shortened well: %d bytes", len(notes))
	}
	second, err := github.Latest(t.Context(), first.ETag)
	if err != nil || !second.Unchanged {
		t.Fatalf("second check: %+v, %v", second, err)
	}
	for _, request := range fake.Requests() {
		if agent := request.Header.Get("User-Agent"); agent != "conduit" {
			t.Errorf("the client is called %q", agent)
		}
		for name := range request.Header {
			switch name {
			case "Accept", "Accept-Encoding", "User-Agent", "X-Github-Api-Version", "If-None-Match":
			default:
				t.Errorf("unexpected header %s", name)
			}
		}
	}
}

func TestLatestReleaseProblems(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		want   updates.Problem
	}{
		"limit":        {http.StatusForbidden, updates.ProblemRateLimited},
		"many":         {http.StatusTooManyRequests, updates.ProblemRateLimited},
		"no releases":  {http.StatusNotFound, updates.ProblemUnavailable},
		"broken there": {http.StatusBadGateway, updates.ProblemUnavailable},
	} {
		fake := updatestest.NewGitHub(t, "0.9.0", nil)
		fake.Status = tc.status
		if _, err := updatesinfra.NewGitHub(fake.Transport).Latest(t.Context(), ""); updates.ProblemOf(err) != tc.want {
			t.Errorf("%s: %v", name, err)
		}
	}
	offline, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := updatesinfra.NewGitHub(nil).Latest(offline, ""); updates.ProblemOf(err) != updates.ProblemOffline {
		t.Errorf("offline: %v", err)
	}
	fake := updatestest.NewGitHub(t, "../../evil", nil)
	if _, err := updatesinfra.NewGitHub(fake.Transport).Latest(t.Context(), ""); updates.ProblemOf(err) != updates.ProblemUnavailable {
		t.Errorf("strange version: %v", err)
	}
}

func TestDownload(t *testing.T) {
	if rules.AssetName("2.0.0", runtime.GOOS, runtime.GOARCH) == "" {
		t.Skip("no release for this system")
	}
	content := []byte(strings.Repeat("conduit", 100_000))
	sum := sha256.Sum256(content)
	expected := hex.EncodeToString(sum[:])
	for name, tc := range map[string]struct {
		change   func(*updatestest.GitHub, *updates.Asset)
		expected string
		want     updates.Problem
	}{
		"good":          {func(*updatestest.GitHub, *updates.Asset) {}, expected, ""},
		"other content": {func(*updatestest.GitHub, *updates.Asset) {}, strings.Repeat("0", 64), updates.ProblemChecksum},
		"longer":        {func(_ *updatestest.GitHub, a *updates.Asset) { a.Size-- }, expected, updates.ProblemTooLarge},
		"shorter":       {func(_ *updatestest.GitHub, a *updates.Asset) { a.Size++ }, expected, updates.ProblemOffline},
		"redirect away": {func(g *updatestest.GitHub, _ *updates.Asset) { g.RedirectTo = "https://example.com/" }, expected, updates.ProblemUnavailable},
		"redirect to http": {func(g *updatestest.GitHub, _ *updates.Asset) {
			g.RedirectTo = "http://release-assets.githubusercontent.com/files/"
		}, expected, updates.ProblemUnavailable},
		"address elsewhere": {func(_ *updatestest.GitHub, a *updates.Asset) { a.URL = "https://example.com/package" }, expected, updates.ProblemUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			fake := updatestest.NewGitHub(t, "0.9.0", content)
			github := updatesinfra.NewGitHub(fake.Transport)
			latest, err := github.Latest(t.Context(), "")
			if err != nil {
				t.Fatal(err)
			}
			asset := latest.Release.Assets[0]
			tc.change(fake, &asset)
			before, target, last := len(fake.Requests()), filepath.Join(t.TempDir(), "package"), int64(0)
			err = github.Download(t.Context(), asset, tc.expected, target, func(done int64) { last = done })
			if tc.want != "" {
				if updates.ProblemOf(err) != tc.want {
					t.Fatalf("got %v, want %s", err, tc.want)
				}
				for _, request := range fake.Requests()[before:] {
					if request.Host != "github.com" && request.Host != "release-assets.githubusercontent.com" {
						t.Errorf("asked %s", request.Host)
					}
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got, err := os.ReadFile(target); err != nil || string(got) != string(content) || last != int64(len(content)) {
				t.Fatalf("the file is wrong: %d bytes, progress %d, %v", len(got), last, err)
			}
		})
	}
}
