package pluginsinfra

import (
	"context"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/plugins/rules"
	"github.com/MartinAndreev/conduit/internal/process"
)

type testRepo struct {
	t   *testing.T
	dir string
}

func newTestRepo(t *testing.T) testRepo {
	t.Helper()
	repo := testRepo{t: t, dir: t.TempDir()}
	repo.git("", "init", "--quiet", "--initial-branch=main")
	return repo
}

func (r testRepo) git(stdin string, args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "-c", "protocol.file.allow=always"}, args...)...)
	cmd.Dir = r.dir
	cmd.Stdin = strings.NewReader(stdin)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r testRepo) commit(files map[string]string) string {
	r.t.Helper()
	writeFiles(r.t, r.dir, files)
	r.git("", "add", "--all")
	r.git("", "commit", "--quiet", "--allow-empty", "-m", "one")
	return r.git("", "rev-parse", "HEAD")
}

// commitTree commits entries that git add would refuse. A line is the input
// format of git mktree, with the content of a blob instead of its id.
func (r testRepo) commitTree(mode, name, content string) string {
	r.t.Helper()
	blob := content
	if mode != gitModeModule {
		blob = r.git(content, "hash-object", "-w", "--stdin")
	}
	kind := "blob"
	if mode == gitModeModule {
		kind = "commit"
	}
	tree := r.git(mode+" "+kind+" "+blob+"\t"+name+"\n", "mktree", "--missing")
	commit := r.git("", "commit-tree", "-m", "tree", tree)
	r.git("", "update-ref", "refs/heads/main", commit)
	return commit
}

func testSource(t *testing.T) GitSource {
	return GitSource{WorkDir: filepath.Join(t.TempDir(), "work"), AllowLocal: true}
}

func (g GitSource) fetchMain(t *testing.T, repository, commit string) (string, error) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "files")
	return dir, g.Fetch(context.Background(), repository, plugins.Release{Commit: commit, Branch: "main"}, dir)
}

func wantInstallCode(t *testing.T, err error, want plugins.InstallCode) {
	t.Helper()
	var failed *plugins.InstallError
	if !errors.As(err, &failed) || failed.Code != want {
		t.Fatalf("error = %v, want code %s", err, want)
	}
}

// The settings of the user name programs for every occasion. None may run, and
// neither may anything that the repository brings.
func TestFetchRunsNothing(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the traps are shell scripts")
	}
	home := t.TempDir()
	mark := filepath.Join(home, "it-ran")
	trap := filepath.Join(home, "hooks", "trap")
	script := "#!/bin/sh\necho \"$0 $*\" >> '" + mark + "'\ncat\n"
	hooks := []string{"post-checkout", "post-merge", "reference-transaction", "pre-auto-gc", "fsmonitor-watchman", "trap"}
	for _, hook := range hooks {
		for _, dir := range []string{"hooks", "template/hooks"} {
			writeFiles(t, filepath.Join(home, dir), map[string]string{hook: script})
			if err := os.Chmod(filepath.Join(home, dir, hook), 0o755); err != nil {
				t.Fatal(err)
			}
		}
	}
	writeFiles(t, home, map[string]string{".gitconfig": `
[core]
	hooksPath = ` + filepath.Join(home, "hooks") + `
	fsmonitor = ` + trap + `
	askPass = ` + trap + `
	sshCommand = ` + trap + `
	attributesFile = ` + filepath.Join(home, "attributes") + `
[init]
	templateDir = ` + filepath.Join(home, "template") + `
[filter "lfs"]
	smudge = ` + trap + `
	process = ` + trap + `
	required = true
[url "ext::` + trap + ` "]
	insteadOf = /
[submodule]
	recurse = true
`, "attributes": "* filter=lfs\n"})
	repo := newTestRepo(t)
	pointer := "version https://git-lfs.github.com/spec/v1\n"
	commit := repo.commit(map[string]string{
		"plugin.json":          "{}",
		".gitattributes":       "* filter=lfs text eol=crlf ident\n*.md export-subst\n",
		"model.bin":            pointer,
		"hooks/post-checkout":  script,
		".husky/post-checkout": script,
		"id.md":                "$Id$ $Format:%H$",
	})
	t.Setenv("HOME", home)
	t.Setenv("GIT_ASKPASS", trap)
	t.Setenv("GIT_EXTERNAL_DIFF", trap)
	t.Setenv("GIT_ALLOW_PROTOCOL", "ext:file")
	t.Setenv("GIT_TEMPLATE_DIR", filepath.Join(home, "template"))

	source := testSource(t)
	refs, err := source.List(context.Background(), repo.dir)
	if err != nil || refs.Head != commit || refs.DefaultBranch != "main" {
		t.Fatalf("refs = %+v, %v", refs, err)
	}
	dir, err := source.fetchMain(t, repo.dir, commit)
	if err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(mark); err == nil {
		t.Fatalf("something ran:\n%s", raw)
	}
	for name, want := range map[string]string{"model.bin": pointer, "id.md": "$Id$ $Format:%H$"} {
		if raw, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(raw) != want {
			t.Errorf("%s = %q, %v", name, raw, err)
		}
	}
	if left, err := os.ReadDir(source.WorkDir); err != nil || len(left) != 0 {
		t.Errorf("work folder has %v, %v", left, err)
	}
}

func TestOptionLikeNames(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("git does not allow such a name there")
	}
	mark := filepath.Join(t.TempDir(), "it-ran")
	repo := newTestRepo(t)
	commit := repo.commit(map[string]string{"plugin.json": "{}"})
	for _, name := range []string{"--upload-pack=touch${IFS}" + mark, "-v99.0.0", "v98.0.0;touch", "v1.0.0"} {
		repo.git("", "update-ref", "refs/tags/"+name, commit)
	}
	source := testSource(t)
	refs, err := source.List(context.Background(), repo.dir)
	if err != nil || len(refs.Tags) != 4 {
		t.Fatalf("refs = %+v, %v", refs, err)
	}
	if got := rules.ChooseRelease(refs, ""); got.Release.Tag != "v1.0.0" {
		t.Fatalf("release = %+v", got)
	}
	for _, address := range []string{"--upload-pack=touch " + mark, "ext::sh -c touch% " + mark} {
		if _, err := source.List(context.Background(), address); err == nil {
			t.Errorf("%q was accepted", address)
		}
		if _, err := source.fetchMain(t, address, commit); err == nil {
			t.Errorf("%q was accepted", address)
		}
	}
	if _, err := os.Stat(mark); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a name ran a program: %v", err)
	}
}

func TestHostileTrees(t *testing.T) {
	source := testSource(t)
	source.limits = folderLimits{entries: 5, bytes: 200_000}
	fetch := func(repo testRepo, commit string) (string, error) { return source.fetchMain(t, repo.dir, commit) }

	repo := newTestRepo(t)
	_, err := fetch(repo, repo.commitTree(gitModeModule, "vendor", strings.Repeat("1", 40)))
	wantInstallCode(t, err, plugins.InstallHasSubmodule)
	for _, name := range []string{".git", ".GIT", "git~1", "..", `a\b`, "a:b"} {
		commit := repo.commitTree("100644", name, "x")
		_, err := fetch(repo, commit)
		wantInstallCode(t, err, plugins.InstallUnsafeFiles)
	}

	large := newTestRepo(t)
	_, err = fetch(large, large.commit(map[string]string{"big": strings.Repeat("a", 300_000)}))
	wantInstallCode(t, err, plugins.InstallTooLarge)
	many := newTestRepo(t)
	files := map[string]string{}
	for _, name := range strings.Split("a/1 a/2 a/3 b/1 b/2 b/3", " ") {
		files[name] = name
	}
	_, err = fetch(many, many.commit(files))
	wantInstallCode(t, err, plugins.InstallTooLarge)

	links := newTestRepo(t)
	outside := filepath.Join(t.TempDir(), "outside")
	link(t, outside, filepath.Join(links.dir, "out"))
	link(t, "plugin.json", filepath.Join(links.dir, "in"))
	dir, err := fetch(links, links.commit(map[string]string{"plugin.json": "{}"}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(outside); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("outside: %v", err)
	}
	if _, _, err := LoadPluginDir(context.Background(), dir, plugins.SourceUserDir); err == nil || !strings.Contains(err.Error(), "leaves the plugin folder") {
		t.Fatalf("link out of the folder: %v", err)
	}
}

func TestFetchStopsWhenTheDownloadGrows(t *testing.T) {
	repo := newTestRepo(t)
	noise := make([]byte, 4<<20)
	for i := range noise {
		noise[i] = byte(i*i>>7*31>>3 ^ i>>11)
	}
	commit := repo.commit(map[string]string{"noise": string(noise), "plugin.json": "{}"})
	source := testSource(t)
	source.limits = folderLimits{entries: 100, bytes: 8 << 10}
	_, err := source.fetchMain(t, repo.dir, commit)
	wantInstallCode(t, err, plugins.InstallTooLarge)
}

func TestMovedRefAndUnknownCommit(t *testing.T) {
	repo := newTestRepo(t)
	first := repo.commit(map[string]string{"plugin.json": "{}"})
	repo.commit(map[string]string{"plugin.json": "{ }"})
	source := testSource(t)
	_, err := source.fetchMain(t, repo.dir, first)
	wantInstallCode(t, err, plugins.InstallChangedMeanwhile)
	err = source.Fetch(context.Background(), repo.dir, plugins.Release{Commit: first}, filepath.Join(t.TempDir(), "files"))
	if err != nil {
		t.Fatalf("an older commit: %v", err)
	}
}

func TestCancelledFetchEnds(t *testing.T) {
	silent := httptest.NewTLSServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer silent.Close()
	trustServer(t, silent)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	started := time.Now()
	if _, err := testSource(t).List(ctx, silent.URL+"/repo"); !errors.Is(err, context.DeadlineExceeded) || time.Since(started) > 10*time.Second {
		t.Fatalf("after %s: %v", time.Since(started), err)
	}
}

// stuckProcess cannot be killed, and its pipes stay open.
type stuckProcess struct {
	process.Process
	end chan struct{}
}

type stuckPipe struct{ end chan struct{} }

func (p stuckPipe) Read([]byte) (int, error)    { <-p.end; return 0, io.EOF }
func (p stuckPipe) Write(b []byte) (int, error) { return len(b), nil }
func (p stuckPipe) Close() error                { return nil }

func (p stuckProcess) Stdin() io.WriteCloser          { return stuckPipe{p.end} }
func (p stuckProcess) Stdout() io.ReadCloser          { return stuckPipe{p.end} }
func (p stuckProcess) Stderr() io.ReadCloser          { return stuckPipe{p.end} }
func (p stuckProcess) KillTree() error                { return errors.New("not permitted") }
func (p stuckProcess) Wait() process.Result           { <-p.end; return process.Result{} }
func (p stuckProcess) RootExited() <-chan struct{}    { return p.end }
func (p stuckProcess) RootResult() process.Result     { <-p.end; return process.Result{} }
func (p stuckProcess) Finalize(context.Context) error { <-p.end; return nil }

type stuckLauncher struct{ end chan struct{} }

func (l stuckLauncher) Start(process.Spec) (process.Process, error) {
	return stuckProcess{end: l.end}, nil
}

func TestGitThatCannotBeStoppedDoesNotBlock(t *testing.T) {
	end := make(chan struct{})
	defer close(end)
	source := testSource(t)
	source.Launcher = stuckLauncher{end}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := source.List(ctx, "https://example.com/repo")
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, errGitNotStopped) {
			t.Fatalf("got %v", err)
		}
	case <-time.After(gitReapTimeout + 5*time.Second):
		t.Fatal("it waits for git without a limit")
	}
}

func trustServer(t *testing.T, server *httptest.Server) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "ca.pem")
	block := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	if err := os.WriteFile(file, block, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_SSL_CAINFO", file)
}

func TestHTTPS(t *testing.T) {
	execPath, err := exec.Command("git", "--exec-path").Output()
	if err != nil {
		t.Fatal(err)
	}
	backend := filepath.Join(strings.TrimSpace(string(execPath)), "git-http-backend")
	if _, err := os.Stat(backend); err != nil {
		t.Skip("no git-http-backend")
	}
	repo := newTestRepo(t)
	commit := repo.commit(map[string]string{"plugin.json": "{}"})
	repo.git("", "tag", "v1.0.0")
	mux := http.NewServeMux()
	mux.Handle("/ok/", &cgi.Handler{Path: backend, Root: "/ok", Env: []string{"GIT_PROJECT_ROOT=" + repo.dir, "GIT_HTTP_EXPORT_ALL=1", "GIT_CONFIG_NOSYSTEM=1"}, InheritEnv: []string{"DEVELOPER_DIR"}})
	mux.HandleFunc("/private/", func(w http.ResponseWriter, r *http.Request) {
		if user, password, _ := r.BasicAuth(); user != "me" || password != "secret" {
			w.Header().Set("WWW-Authenticate", `Basic realm="git"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		http.NotFound(w, r)
	})
	mux.Handle("/moved/", http.RedirectHandler("/ok/.git", http.StatusMovedPermanently))
	server := httptest.NewTLSServer(mux)
	defer server.Close()

	t.Setenv("HOME", t.TempDir())
	source := testSource(t)
	source.AllowLocal = false
	_, err = source.List(context.Background(), server.URL+"/ok/.git")
	wantInstallCode(t, err, plugins.InstallFetchFailed) // the certificate is not trusted yet
	trustServer(t, server)

	refs, err := source.List(context.Background(), server.URL+"/ok/.git")
	if err != nil || rules.ChooseRelease(refs, "").Release != (plugins.Release{Commit: commit, Tag: "v1.0.0"}) {
		t.Fatalf("refs = %+v, %v", refs, err)
	}
	dir := filepath.Join(t.TempDir(), "files")
	if err := source.Fetch(context.Background(), server.URL+"/ok/.git", plugins.Release{Commit: commit, Tag: "v1.0.0"}, dir); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(filepath.Join(dir, "plugin.json")); err != nil || string(raw) != "{}" {
		t.Fatalf("plugin.json = %q, %v", raw, err)
	}

	for path, want := range map[string]plugins.InstallCode{
		"/private/repo": plugins.InstallNoAccess,
		"/missing":      plugins.InstallNoAccess,
		"/moved/repo":   plugins.InstallAddressMoved,
	} {
		_, err := source.List(context.Background(), server.URL+path)
		wantInstallCode(t, err, want)
	}
	server.Close()
	_, err = source.List(context.Background(), server.URL+"/ok/.git")
	wantInstallCode(t, err, plugins.InstallHostUnreachable)
	_, err = source.List(context.Background(), repo.dir)
	if err == nil {
		t.Fatal("a local repository was read without permission")
	}
}

func TestGitFailureMessages(t *testing.T) {
	for message, want := range map[string]plugins.InstallCode{
		"Host key verification failed.\nfatal: Could not read from remote repository.":        plugins.InstallHostKeyUnknown,
		"ssh: Could not resolve hostname x: nodename nor servname provided\nfatal: Could not": plugins.InstallHostUnreachable,
		"git@github.com: Permission denied (publickey).\nfatal: Could not read from remote":   plugins.InstallNoAccess,
		"ERROR: Repository not found.\nfatal: Could not read from remote repository.":         plugins.InstallNoAccess,
		"fatal: could not read Username for 'https://github.com': terminal prompts disabled":  plugins.InstallNoAccess,
		"fatal: couldn't find remote ref refs/tags/v9":                                        plugins.InstallVersionNotFound,
		"fatal: something else": plugins.InstallFetchFailed,
	} {
		if got := classifyGitFailure(message); got != want {
			t.Errorf("%q: %s, want %s", message, got, want)
		}
	}
	if got := cleanGitMessage("a\x1b[31mred\nnext\x07"); got != "a[31mred next" {
		t.Errorf("message = %q", got)
	}
}
