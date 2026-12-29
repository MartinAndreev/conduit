package updatesinfra

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/MartinAndreev/conduit/internal/semver"
	"github.com/MartinAndreev/conduit/internal/updates"
	"github.com/MartinAndreev/conduit/internal/updates/rules"
)

const (
	latestReleaseURL = "https://api.github.com/repos/" + updates.Repository + "/releases/latest"
	releasePageURL   = "https://github.com/" + updates.Repository + "/releases/tag/v"

	// clientName says nothing about the user, the computer or the version.
	clientName = "conduit"

	maxReleaseBytes   = 4 << 20
	maxChecksumsBytes = 1 << 20
	maxNotesBytes     = 64 << 10
	maxRedirects      = 5

	checkTimeout = 30 * time.Second
	stallTimeout = 60 * time.Second
)

// GitHub reads the releases of Conduit. It sends no cookies and no credentials.
type GitHub struct{ client *http.Client }

// NewGitHub takes a transport for tests; nil is the normal one.
func NewGitHub(transport http.RoundTripper) *GitHub {
	if transport == nil {
		normal := http.DefaultTransport.(*http.Transport).Clone()
		normal.ResponseHeaderTimeout = checkTimeout
		transport = normal
	}
	return &GitHub{client: &http.Client{
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > maxRedirects {
				return &updates.Error{Problem: updates.ProblemUnavailable, Detail: "too many redirects"}
			}
			return checkAddress(req.URL)
		},
	}}
}

func checkAddress(address *url.URL) error {
	if decision := rules.DecideAddress(address); decision.Kind != rules.AddressAllowed {
		return &updates.Error{Problem: updates.ProblemUnavailable, Detail: "refused address: " + decision.Reason}
	}
	return nil
}

// LatestRelease is the answer to a check. Unchanged means that the release is the
// one that ETag belongs to.
type LatestRelease struct {
	Release   updates.Release
	ETag      string
	Unchanged bool
}

type releaseAnswer struct {
	TagName     string    `json:"tag_name"`
	Body        string    `json:"body"`
	Draft       bool      `json:"draft"`
	Prerelease  bool      `json:"prerelease"`
	PublishedAt time.Time `json:"published_at"`
	// CreatedAt is the time of the commit, not of the release.
	CreatedAt time.Time `json:"created_at"`
	Assets    []struct {
		Name   string `json:"name"`
		State  string `json:"state"`
		Size   int64  `json:"size"`
		Digest string `json:"digest"`
		URL    string `json:"browser_download_url"`
	} `json:"assets"`
}

// Latest asks for the newest stable release.
func (g *GitHub) Latest(ctx context.Context, etag string) (LatestRelease, error) {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	headers := map[string]string{"Accept": "application/vnd.github+json", "X-GitHub-Api-Version": "2022-11-28"}
	if etag != "" {
		headers["If-None-Match"] = etag
	}
	resp, err := g.get(ctx, latestReleaseURL, headers)
	if err != nil {
		return LatestRelease{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified {
		return LatestRelease{ETag: etag, Unchanged: true}, nil
	}
	if err := checkStatus(resp); err != nil {
		return LatestRelease{}, err
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxReleaseBytes+1))
	if err != nil {
		return LatestRelease{}, networkError(err)
	}
	var answer releaseAnswer
	if err := json.Unmarshal(raw, &answer); err != nil || len(raw) > maxReleaseBytes {
		return LatestRelease{}, &updates.Error{Problem: updates.ProblemUnavailable, Detail: "unexpected answer of GitHub", Err: err}
	}
	release := updates.Release{
		Version:     strings.TrimPrefix(answer.TagName, "v"),
		Notes:       shorten(answer.Body, maxNotesBytes),
		PublishedAt: answer.PublishedAt,
		SourceTime:  answer.CreatedAt,
		Draft:       answer.Draft,
		Prerelease:  answer.Prerelease,
	}
	if !semver.Valid(release.Version) {
		return LatestRelease{}, &updates.Error{Problem: updates.ProblemUnavailable, Detail: "the latest release has no version"}
	}
	release.PageURL = releasePageURL + release.Version
	for _, asset := range answer.Assets {
		if asset.State != "" && asset.State != "uploaded" {
			continue
		}
		digest, _ := strings.CutPrefix(asset.Digest, "sha256:")
		release.Assets = append(release.Assets, updates.Asset{Name: asset.Name, URL: asset.URL, Size: asset.Size, SHA256: digest})
	}
	return LatestRelease{Release: release, ETag: resp.Header.Get("ETag")}, nil
}

func shorten(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	for limit > 0 && !utf8.RuneStart(text[limit]) {
		limit--
	}
	return text[:limit] + "\n…"
}

// Checksum reads the line of a file from the checksums of the release. It is
// empty when the release has no such file or line.
func (g *GitHub) Checksum(ctx context.Context, release updates.Release, name string) (string, error) {
	list, found := release.Asset(updates.ChecksumsAsset)
	if !found {
		return "", nil
	}
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	resp, err := g.get(ctx, list.URL, nil)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if err := checkStatus(resp); err != nil {
		return "", err
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxChecksumsBytes))
	if err != nil {
		return "", networkError(err)
	}
	for line := range strings.Lines(string(raw)) {
		if fields := strings.Fields(line); len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == name {
			return fields[0], nil
		}
	}
	return "", nil
}

// Download writes a file of a release to target and checks its size and SHA-256.
func (g *GitHub) Download(ctx context.Context, asset updates.Asset, expected, target string, progress func(done int64)) (err error) {
	// A slow connection may take its time, one that stopped may not.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stalled := time.AfterFunc(stallTimeout, cancel)
	defer stalled.Stop()

	resp, err := g.get(ctx, asset.URL, map[string]string{"Accept-Encoding": "identity"})
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if err := checkStatus(resp); err != nil {
		return err
	}
	file, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, file.Close()) }()

	sum, done, buffer := sha256.New(), int64(0), make([]byte, 128<<10)
	for {
		n, readErr := resp.Body.Read(buffer)
		if n > 0 {
			stalled.Reset(stallTimeout)
			done += int64(n)
			if done > asset.Size {
				return &updates.Error{Problem: updates.ProblemTooLarge, Detail: "the file is larger than announced"}
			}
			sum.Write(buffer[:n])
			if _, err := file.Write(buffer[:n]); err != nil {
				return err
			}
			progress(done)
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return networkError(readErr)
		}
	}
	if done != asset.Size {
		return &updates.Error{Problem: updates.ProblemOffline, Detail: fmt.Sprintf("the download ended at %d of %d bytes", done, asset.Size)}
	}
	if got := hex.EncodeToString(sum.Sum(nil)); got != expected {
		return &updates.Error{Problem: updates.ProblemChecksum, Detail: fmt.Sprintf("the SHA-256 is %s, not %s", got, expected)}
	}
	return nil
}

func (g *GitHub) get(ctx context.Context, address string, headers map[string]string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, &updates.Error{Problem: updates.ProblemUnavailable, Detail: "the address is not valid", Err: err}
	}
	if err := checkAddress(req.URL); err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", clientName)
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	resp, err := g.client.Do(req)
	if err != nil {
		return nil, networkError(err)
	}
	return resp, nil
}

func checkStatus(resp *http.Response) error {
	switch {
	case resp.StatusCode == http.StatusOK:
		return nil
	case resp.StatusCode == http.StatusTooManyRequests,
		resp.StatusCode == http.StatusForbidden && resp.Header.Get("X-RateLimit-Remaining") == "0":
		return &updates.Error{Problem: updates.ProblemRateLimited, Detail: "GitHub limits the requests from this network"}
	}
	return &updates.Error{Problem: updates.ProblemUnavailable, Detail: "GitHub answered " + resp.Status}
}

// networkError keeps the address, which can have a temporary key, out of the text.
func networkError(err error) error {
	var known *updates.Error
	if errors.As(err, &known) {
		return known
	}
	var wrapped *url.Error
	if errors.As(err, &wrapped) {
		err = wrapped.Err
	}
	detail := "GitHub can't be reached"
	var timeout net.Error
	switch {
	case errors.As(err, &timeout) && timeout.Timeout(), errors.Is(err, context.Canceled):
		detail = "GitHub did not answer in time"
	case errors.Is(err, syscall.ECONNRESET), errors.Is(err, io.ErrUnexpectedEOF):
		detail = "the connection to GitHub was lost"
	}
	return &updates.Error{Problem: updates.ProblemOffline, Detail: detail, Err: err}
}
