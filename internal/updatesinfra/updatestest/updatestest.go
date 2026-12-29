// Package updatestest has a fake GitHub and fake copies of Conduit for tests of updates.
package updatestest

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/updates"
	"github.com/MartinAndreev/conduit/internal/updates/rules"
	"github.com/MartinAndreev/conduit/internal/updatesinfra"
)

// Program is a fake Conduit of one version. A broken one does not start as a daemon.
type Program struct {
	Version string
	Broken  bool
}

// Install writes a copy of Conduit with the layout of a release for this system.
func Install(t testing.TB, parent string, p Program) updates.Installation {
	t.Helper()
	if runtime.GOOS != "darwin" {
		folder := updates.Installation{Kind: updates.InstallFolder, Root: filepath.Join(parent, "conduit")}
		for _, program := range []string{updatesinfra.DaemonProgram(folder), updatesinfra.WindowProgram(folder)} {
			build(t, program, p)
		}
		write(t, filepath.Join(folder.Root, "LICENSE.md"), "license of "+p.Version)
		return folder
	}
	app := updates.Installation{Kind: updates.InstallMacApp, Root: filepath.Join(parent, "Conduit.app")}
	for _, program := range []string{updatesinfra.DaemonProgram(app), updatesinfra.WindowProgram(app)} {
		build(t, program, p)
	}
	write(t, filepath.Join(app.Root, "Contents", "Info.plist"), `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>CFBundleExecutable</key><string>Conduit</string>
<key>CFBundleIdentifier</key><string>`+updates.BundleID+`</string>
<key>CFBundleShortVersionString</key><string>`+p.Version+`</string>
</dict></plist>`)
	Sign(t, app.Root)
	return app
}

// Sign gives a macOS app a signature without an identity.
func Sign(t testing.TB, app string) {
	t.Helper()
	if out, err := exec.Command("/usr/bin/codesign", "--force", "--deep", "--sign", "-", app).CombinedOutput(); err != nil {
		t.Fatalf("codesign: %v\n%s", err, out)
	}
}

func write(t testing.TB, name, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func build(t testing.TB, target string, p Program) {
	t.Helper()
	_, here, _, _ := runtime.Caller(0)
	flags := "-X main.version=" + p.Version
	if p.Broken {
		flags += " -X main.broken=yes"
	}
	cmd := exec.Command("go", "build", "-ldflags", flags, "-o", target, "./testdata/program")
	cmd.Dir = filepath.Dir(here)
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build the fake program: %v\n%s", err, out)
	}
}

// Pack makes the package of a release from a copy of Conduit.
func Pack(t testing.TB, i updates.Installation) []byte {
	t.Helper()
	top := filepath.Base(i.Root)
	if runtime.GOOS == "windows" {
		top = ""
	}
	var out bytes.Buffer
	zipped := zip.NewWriter(&out)
	compressed := gzip.NewWriter(&out)
	tarred := tar.NewWriter(compressed)
	isZip := runtime.GOOS != "linux"
	err := filepath.WalkDir(i.Root, func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		inside, _ := filepath.Rel(i.Root, name)
		inside = path.Join(top, filepath.ToSlash(inside))
		info, err := entry.Info()
		if err != nil {
			return err
		}
		content, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		var target io.Writer = tarred
		if isZip {
			header := &zip.FileHeader{Name: inside, Method: zip.Deflate}
			header.SetMode(info.Mode())
			target, err = zipped.CreateHeader(header)
		} else {
			err = tarred.WriteHeader(&tar.Header{Name: inside, Mode: int64(info.Mode().Perm()), Size: info.Size(), Typeflag: tar.TypeReg})
		}
		if err == nil {
			_, err = target.Write(content)
		}
		return err
	})
	if err == nil && isZip {
		err = zipped.Close()
	} else if err == nil {
		if err = tarred.Close(); err == nil {
			err = compressed.Close()
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// GitHub is a fake of all GitHub servers that updates use. Change the fields
// before a request.
type GitHub struct {
	Version    string
	Prerelease bool
	Notes      string
	Published  time.Time
	Package    []byte
	// Digest and Checksums are right when they are nil, and missing when empty.
	Digest    *string
	Checksums *string
	// Status is the answer to a check when it is not 200.
	Status int
	// RedirectTo is where the downloads are, instead of the servers for files.
	RedirectTo string
	// Slow waits between two parts of the package.
	Slow time.Duration

	Transport http.RoundTripper

	mu       sync.Mutex
	requests []*http.Request
}

func NewGitHub(t testing.TB, version string, pack []byte) *GitHub {
	t.Helper()
	g := &GitHub{Version: version, Package: pack, Notes: "What is new", Published: time.Now().Add(-24 * time.Hour)}
	server := httptest.NewTLSServer(g)
	t.Cleanup(server.Close)
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	g.Transport = &http.Transport{
		// The certificate of httptest is for example.com.
		TLSClientConfig: &tls.Config{RootCAs: roots, ServerName: "example.com"},
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, network, server.Listener.Addr().String())
		},
	}
	return g
}

// Requests are all requests until now.
func (g *GitHub) Requests() []*http.Request {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]*http.Request(nil), g.requests...)
}

func (g *GitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	g.requests = append(g.requests, r.Clone(context.Background()))
	g.mu.Unlock()

	name := path.Base(r.URL.Path)
	switch {
	case r.Host == "api.github.com" && r.URL.Path == "/repos/"+updates.Repository+"/releases/latest":
		g.serveRelease(w, r)
	case r.Host == "github.com" && strings.HasPrefix(r.URL.Path, "/"+updates.Repository+"/releases/download/v"+g.Version+"/"):
		target := g.RedirectTo
		if target == "" {
			target = "https://release-assets.githubusercontent.com/files/"
		}
		http.Redirect(w, r, target+name, http.StatusFound)
	case r.Host == "release-assets.githubusercontent.com" && name == updates.ChecksumsAsset:
		fmt.Fprint(w, g.checksums())
	case r.Host == "release-assets.githubusercontent.com" && name == g.assetName():
		for part := range 10 {
			from, to := len(g.Package)*part/10, len(g.Package)*(part+1)/10
			_, _ = w.Write(g.Package[from:to])
			w.(http.Flusher).Flush()
			time.Sleep(g.Slow)
		}
	default:
		http.NotFound(w, r)
	}
}

func (g *GitHub) assetName() string {
	return rules.AssetName(g.Version, runtime.GOOS, runtime.GOARCH)
}

// Sum is the SHA-256 of the package.
func (g *GitHub) Sum() string {
	sum := sha256.Sum256(g.Package)
	return hex.EncodeToString(sum[:])
}

func (g *GitHub) checksums() string {
	if g.Checksums != nil {
		return *g.Checksums
	}
	return strings.Repeat("0", 64) + "  another-file.zip\n" + g.Sum() + "  " + g.assetName() + "\n"
}

func (g *GitHub) serveRelease(w http.ResponseWriter, r *http.Request) {
	if g.Status != 0 {
		if g.Status == http.StatusForbidden {
			w.Header().Set("X-RateLimit-Remaining", "0")
		}
		w.WriteHeader(g.Status)
		return
	}
	etag := `"` + g.Version + `"`
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	digest := "sha256:" + g.Sum()
	if g.Digest != nil {
		digest = *g.Digest
	}
	address := func(name string) string {
		return "https://github.com/" + updates.Repository + "/releases/download/v" + g.Version + "/" + name
	}
	assets := []map[string]any{{"name": g.assetName(), "state": "uploaded", "size": len(g.Package), "digest": digest, "browser_download_url": address(g.assetName())}}
	if g.Checksums == nil || *g.Checksums != "" {
		assets = append(assets, map[string]any{"name": updates.ChecksumsAsset, "size": 100, "browser_download_url": address(updates.ChecksumsAsset)})
	}
	w.Header().Set("ETag", etag)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"tag_name": "v" + g.Version, "body": g.Notes, "prerelease": g.Prerelease, "published_at": g.Published, "assets": assets,
	})
}
