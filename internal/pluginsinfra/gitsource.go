package pluginsinfra

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/plugins/rules"
	"github.com/MartinAndreev/conduit/internal/process"
)

const (
	gitListTimeout  = 30 * time.Second
	gitFetchTimeout = 3 * time.Minute
	gitReapTimeout  = 5 * time.Second
	maxGitRefBytes  = 16 << 20
	maxGitErrors    = 16 << 10
	fetchSizeCheck  = 200 * time.Millisecond
)

var (
	errRepositoryTooLarge = errors.New("the repository is too large")
	errGitTimeout         = errors.New("git took too long")
	errGitNotStopped      = errors.New("git could not be stopped")
)

// GitSource reads plugins from Git repositories with the git of the system. It
// treats a repository as hostile: git only transfers objects into a bare
// repository of ours and prints them. There is no checkout, so no hook, filter,
// submodule or attribute of the repository or of the user has a chance to run.
type GitSource struct {
	// WorkDir holds the temporary repositories.
	WorkDir string
	// AllowLocal opens repositories on this computer, for tests and development.
	AllowLocal bool
	Launcher   process.Launcher

	limits folderLimits
}

func (g GitSource) folderLimits() folderLimits {
	if g.limits == (folderLimits{}) {
		return defaultFolderLimits
	}
	return g.limits
}

// List reads the tags, the branches and the default branch of a repository.
func (g GitSource) List(ctx context.Context, repository string) (plugins.RemoteRefs, error) {
	ctx, cancel := context.WithTimeoutCause(ctx, gitListTimeout, errGitTimeout)
	defer cancel()
	work, err := g.openWork(ctx)
	if err != nil {
		return plugins.RemoteRefs{}, err
	}
	defer work.close()

	var raw bytes.Buffer
	err = work.git(ctx, func(_ io.Writer, stdout io.Reader) error {
		read, err := io.Copy(&raw, io.LimitReader(stdout, maxGitRefBytes+1))
		if err == nil && read > maxGitRefBytes {
			return errRepositoryTooLarge
		}
		return err
	}, "ls-remote", "--quiet", "--symref", "--", repository, "HEAD", "refs/tags/*", "refs/heads/*")
	if err != nil {
		return plugins.RemoteRefs{}, gitError(ctx, err)
	}
	return parseRemoteRefs(raw.String()), nil
}

func parseRemoteRefs(raw string) plugins.RemoteRefs {
	var out plugins.RemoteRefs
	tags := map[string]int{}
	for line := range strings.Lines(raw) {
		value, name, ok := strings.Cut(strings.TrimRight(line, "\r\n"), "\t")
		if !ok {
			continue
		}
		if target, symbolic := strings.CutPrefix(value, "ref: "); symbolic {
			if branch, isBranch := strings.CutPrefix(target, "refs/heads/"); isBranch && name == "HEAD" {
				out.DefaultBranch = branch
			}
			continue
		}
		if name == "HEAD" {
			out.Head = value
		} else if branch, isBranch := strings.CutPrefix(name, "refs/heads/"); isBranch {
			out.Branches = append(out.Branches, plugins.RemoteRef{Name: branch, Commit: value})
		} else if tag, isTag := strings.CutPrefix(name, "refs/tags/"); isTag {
			// An annotated tag has a second line, with the commit that it points to.
			tag, _ = strings.CutSuffix(tag, "^{}")
			if index, seen := tags[tag]; seen {
				out.Tags[index].Commit = value
				continue
			}
			tags[tag] = len(out.Tags)
			out.Tags = append(out.Tags, plugins.RemoteRef{Name: tag, Commit: value})
		}
	}
	return out
}

// Fetch writes the files of release to dir, which it creates.
func (g GitSource) Fetch(ctx context.Context, repository string, release plugins.Release, dir string) error {
	ctx, cancel := context.WithTimeoutCause(ctx, gitFetchTimeout, errGitTimeout)
	defer cancel()
	work, err := g.openWork(ctx)
	if err != nil {
		return err
	}
	defer work.close()

	want := release.Commit
	switch {
	case !rules.IsCommit(release.Commit):
		return &plugins.InstallError{Code: plugins.InstallInvalidVersion, Detail: "the commit id is not complete"}
	case release.Tag != "":
		want = "refs/tags/" + release.Tag
	case release.Branch != "":
		want = "refs/heads/" + release.Branch
	}
	if err := work.fetch(ctx, repository, want); err != nil {
		return gitError(ctx, err)
	}
	var head bytes.Buffer
	if err := work.git(ctx, copyTo(&head), "rev-parse", "--verify", "FETCH_HEAD^{commit}"); err != nil {
		return gitError(ctx, err)
	}
	if strings.TrimSpace(head.String()) != release.Commit {
		return &plugins.InstallError{Code: plugins.InstallChangedMeanwhile, Detail: want + " moved to another commit while it was fetched"}
	}
	files, err := work.listFiles(ctx, release.Commit)
	if err != nil {
		return gitError(ctx, err)
	}
	return gitError(ctx, work.writeFiles(ctx, files, dir))
}

func copyTo(target io.Writer) func(io.Writer, io.Reader) error {
	return func(_ io.Writer, stdout io.Reader) error {
		_, err := io.Copy(target, stdout)
		return err
	}
}

// gitWork is a temporary bare repository with the environment for its commands.
type gitWork struct {
	dir      string
	repo     string
	program  string
	launcher process.Launcher
	limits   folderLimits
	env      []string
}

func (w *gitWork) close() { _ = os.RemoveAll(w.dir) }

func (g GitSource) openWork(ctx context.Context) (*gitWork, error) {
	program, err := exec.LookPath("git")
	if err != nil {
		return nil, &plugins.InstallError{Code: plugins.InstallGitMissing, Detail: "git is not installed", Err: err}
	}
	if err := os.MkdirAll(g.WorkDir, 0o700); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(g.WorkDir, stagingPrefix+"git-*")
	if err != nil {
		return nil, err
	}
	launcher := g.Launcher
	if launcher == nil {
		launcher = process.ExecLauncher{}
	}
	work := &gitWork{dir: dir, repo: filepath.Join(dir, "repo.git"), program: program, launcher: launcher, limits: g.folderLimits()}
	empty := filepath.Join(dir, "empty")
	if err := errors.Join(os.Mkdir(work.repo, 0o700), os.WriteFile(empty, nil, 0o600), os.Mkdir(filepath.Join(dir, "hooks"), 0o700)); err != nil {
		work.close()
		return nil, err
	}

	base := gitEnvironment(work.repo, g.AllowLocal)
	work.env = append(base, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+empty)
	if err := work.git(ctx, nil, "init", "--quiet", "--bare", "--template=", "--", work.repo); err != nil {
		err = gitError(ctx, err)
		work.close()
		return nil, err
	}
	reader := *work
	reader.env = base
	work.env = append(work.env, connectionSettings(ctx, &reader)...)
	return work, nil
}

// gitEnvironment names what git may see. Everything else stays out, because
// many variables name programs that git would run.
func gitEnvironment(repo string, allowLocal bool) []string {
	var env []string
	for _, key := range []string{
		"PATH", "HOME", "USER", "LOGNAME", "TMPDIR", "TEMP", "TMP", "XDG_CONFIG_HOME", "DEVELOPER_DIR",
		"SSH_AUTH_SOCK", "SSL_CERT_FILE", "SSL_CERT_DIR", "GIT_SSL_CAINFO", "GIT_SSL_CAPATH",
		"http_proxy", "https_proxy", "HTTPS_PROXY", "all_proxy", "ALL_PROXY", "no_proxy", "NO_PROXY",
		"SYSTEMROOT", "SYSTEMDRIVE", "WINDIR", "COMSPEC", "PATHEXT", "USERPROFILE", "HOMEDRIVE", "HOMEPATH",
		"APPDATA", "LOCALAPPDATA", "PROGRAMDATA", "PROGRAMFILES",
	} {
		if value, ok := os.LookupEnv(key); ok {
			env = append(env, key+"="+value)
		}
	}
	protocols := "https:ssh"
	if allowLocal {
		protocols += ":file"
	}
	return append(env,
		"LC_ALL=C",
		"GIT_DIR="+repo,
		"GIT_ALLOW_PROTOCOL="+protocols,
		"GIT_ATTR_NOSYSTEM=1",
		"GIT_NO_REPLACE_OBJECTS=1",
		"GIT_NO_LAZY_FETCH=1",
		"GIT_TERMINAL_PROMPT=0",
		"GCM_INTERACTIVE=never",
		"SSH_ASKPASS_REQUIRE=never",
		"GIT_SSH_VARIANT=ssh",
		// A shared connection would stay open after git ends.
		"GIT_SSH_COMMAND=ssh -oBatchMode=yes -oConnectTimeout=20 -oControlMaster=no -oControlPath=none"+
			" -oForwardAgent=no -oClearAllForwardings=yes -oPermitLocalCommand=no",
	)
}

var connectionSettingRe = `^(credential\..+|http\.(.+\.)?(proxy|sslcainfo|sslcapath|sslcert|sslkey))$`

// connectionSettings takes from the git settings of the user only how to reach
// a host: the stored passwords and the proxy. The rest of them can name programs.
func connectionSettings(ctx context.Context, reader *gitWork) []string {
	var raw bytes.Buffer
	if err := reader.git(ctx, copyTo(&raw), "config", "--null", "--get-regexp", connectionSettingRe); err != nil {
		return nil
	}
	var env []string
	count := 0
	for entry := range strings.SplitSeq(raw.String(), "\x00") {
		key, value, ok := strings.Cut(entry, "\n")
		if !ok {
			continue
		}
		env = append(env, fmt.Sprintf("GIT_CONFIG_KEY_%d=%s", count, key), fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", count, value))
		count++
	}
	return append(env, "GIT_CONFIG_COUNT="+strconv.Itoa(count))
}

func (w *gitWork) safeOptions() []string {
	var args []string
	for _, setting := range []string{
		"core.hooksPath=" + filepath.Join(w.dir, "hooks"),
		"core.fsmonitor=false",
		"core.askPass=",
		"core.bigFileThreshold=1m",
		"credential.interactive=false",
		"submodule.recurse=false",
		"fetch.recurseSubmodules=false",
		"fetch.writeCommitGraph=false",
		"fetch.bundleURI=",
		"transfer.bundleURI=false",
		"gc.auto=0",
		"maintenance.auto=false",
		"pack.threads=2",
		"http.followRedirects=false",
		"http.lowSpeedLimit=100",
		"http.lowSpeedTime=30",
	} {
		args = append(args, "-c", setting)
	}
	return args
}

// gitFailure is a git command that ended with an error.
type gitFailure struct{ stderr string }

func (e *gitFailure) Error() string { return e.stderr }

// git runs one command. exchange talks to it and may end it early with an error.
func (w *gitWork) git(ctx context.Context, exchange func(stdin io.Writer, stdout io.Reader) error, args ...string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	proc, err := w.launcher.Start(process.Spec{Path: w.program, Args: append(w.safeOptions(), args...), Dir: w.dir, Env: w.env, ReplaceEnv: true})
	if err != nil {
		return fmt.Errorf("start git: %w", err)
	}
	exited, result := process.ObserveRootExit(proc)
	var exchangeErr error
	var message string
	exchanged, drained := make(chan struct{}), make(chan struct{})
	go func() {
		if exchange != nil {
			exchangeErr = exchange(proc.Stdin(), proc.Stdout())
		}
		_ = proc.Stdin().Close()
		close(exchanged)
	}()
	go func() {
		defer close(drained)
		raw, _ := io.ReadAll(io.LimitReader(proc.Stderr(), maxGitErrors))
		_, _ = io.Copy(io.Discard, proc.Stderr())
		message = string(raw)
		<-exchanged
		_, _ = io.Copy(io.Discard, proc.Stdout())
	}()
	select {
	case <-exchanged:
		if exchangeErr == nil {
			select {
			case <-exited:
			case <-ctx.Done():
			}
		}
	case <-ctx.Done():
	}

	// The owner stays responsible for a git that does not end, so nobody waits for it without a limit.
	owner := process.NewCleanupOwnerWithDrain(proc, drained)
	owner.BeginCleanup()
	limit, cancel := context.WithTimeout(context.Background(), gitReapTimeout)
	defer cancel()
	if state, err := owner.Await(limit); err != nil {
		return errors.Join(ctx.Err(), errGitNotStopped, state.TreeTerminationErr)
	}
	switch code := result().ExitCode; {
	case ctx.Err() != nil:
		return ctx.Err()
	case code != 0 && (exchangeErr == nil || errors.Is(exchangeErr, io.ErrUnexpectedEOF)):
		return &gitFailure{stderr: message}
	}
	return exchangeErr
}

// fetch downloads one commit without its history. git has no limit for the size
// of a download, so the size of the repository is checked meanwhile.
func (w *gitWork) fetch(ctx context.Context, repository, want string) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	finished := make(chan struct{})
	defer close(finished)
	go func() {
		ticker := time.NewTicker(fetchSizeCheck)
		defer ticker.Stop()
		for {
			select {
			case <-finished:
				return
			case <-ticker.C:
				if folderSize(w.repo) > w.limits.bytes {
					cancel(errRepositoryTooLarge)
					return
				}
			}
		}
	}()
	err := w.git(ctx, nil, "fetch", "--quiet", "--depth=1", "--no-tags", "--no-recurse-submodules", "--", repository, want)
	if cause := context.Cause(ctx); cause != nil {
		return cause
	}
	if err == nil && folderSize(w.repo) > w.limits.bytes {
		return errRepositoryTooLarge
	}
	return err
}

func folderSize(dir string) int64 {
	var total int64
	_ = filepath.WalkDir(dir, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if info, err := entry.Info(); err == nil && info.Mode().IsRegular() {
			total += info.Size()
		}
		return nil
	})
	return total
}

type repositoryFile struct {
	mode string
	id   string
	size int64
	path string
}

const (
	gitModeProgram = "100755"
	gitModeLink    = "120000"
	gitModeModule  = "160000"
)

// listFiles checks every name and the whole size before anything is written.
func (w *gitWork) listFiles(ctx context.Context, commit string) ([]repositoryFile, error) {
	var files []repositoryFile
	left := w.limits.bytes
	err := w.git(ctx, func(_ io.Writer, stdout io.Reader) error {
		lines := bufio.NewReaderSize(stdout, 8<<10)
		for {
			line, err := lines.ReadSlice(0)
			if errors.Is(err, io.EOF) && len(line) == 0 {
				return nil
			}
			if err != nil {
				return unsafeFiles("a path in the repository is too long")
			}
			file, err := parseTreeLine(string(line[:len(line)-1]))
			if err != nil {
				return err
			}
			if left -= file.size; left < 0 || len(files) >= w.limits.entries {
				return errRepositoryTooLarge
			}
			files = append(files, file)
		}
	}, "ls-tree", "-r", "-l", "-z", "--full-tree", commit)
	return files, err
}

func parseTreeLine(line string) (repositoryFile, error) {
	facts, name, _ := strings.Cut(line, "\t")
	fields := strings.Fields(facts)
	if len(fields) != 4 {
		return repositoryFile{}, unsafeFiles("git printed an unknown line")
	}
	file := repositoryFile{mode: fields[0], id: fields[2], path: name}
	if file.mode == gitModeModule {
		return file, &plugins.InstallError{Code: plugins.InstallHasSubmodule, Detail: fmt.Sprintf("%q is a submodule; a plugin has to contain all of its files", name)}
	}
	if reason := rules.DecideRepositoryFile(name); reason != "" {
		return file, unsafeFiles(fmt.Sprintf("%q: %s", name, reason))
	}
	size, err := strconv.ParseInt(fields[3], 10, 64)
	if err != nil || size < 0 {
		return file, unsafeFiles(fmt.Sprintf("%q has no size", name))
	}
	file.size = size
	return file, nil
}

func unsafeFiles(detail string) error {
	return &plugins.InstallError{Code: plugins.InstallUnsafeFiles, Detail: detail}
}

// writeFiles writes the links last, so no file can be written through one.
func (w *gitWork) writeFiles(ctx context.Context, files []repositoryFile, dir string) error {
	if err := os.Mkdir(dir, 0o755); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()

	links := map[string]string{}
	err = w.git(ctx, func(stdin io.Writer, stdout io.Reader) error {
		objects := bufio.NewReaderSize(stdout, 64<<10)
		for _, file := range files {
			if _, err := io.WriteString(stdin, file.id+"\n"); err != nil {
				return io.ErrUnexpectedEOF
			}
			header, err := objects.ReadString('\n')
			if err != nil {
				return io.ErrUnexpectedEOF
			}
			if header != fmt.Sprintf("%s blob %d\n", file.id, file.size) {
				return unsafeFiles(fmt.Sprintf("%q could not be read from the repository", file.path))
			}
			content := io.LimitReader(objects, file.size)
			if file.mode == gitModeLink {
				target, err := readLinkTarget(content, file)
				if err != nil {
					return err
				}
				links[file.path] = target
			} else if err := writeRepositoryFile(root, file, content); err != nil {
				return err
			}
			if _, err := objects.Discard(1); err != nil {
				return io.ErrUnexpectedEOF
			}
		}
		return nil
	}, "cat-file", "--batch")
	if err != nil {
		return err
	}
	for name, target := range links {
		if err := makeParent(root, name); err != nil {
			return err
		}
		if err := root.Symlink(target, filepath.FromSlash(name)); err != nil {
			return writeError(name, err)
		}
	}
	return nil
}

func readLinkTarget(content io.Reader, file repositoryFile) (string, error) {
	if file.size > 4096 {
		return "", unsafeFiles(fmt.Sprintf("link %q is too long", file.path))
	}
	target, err := io.ReadAll(content)
	if err != nil || int64(len(target)) != file.size {
		return "", io.ErrUnexpectedEOF
	}
	return string(target), nil
}

func writeRepositoryFile(root *os.Root, file repositoryFile, content io.Reader) error {
	if err := makeParent(root, file.path); err != nil {
		return err
	}
	mode := fs.FileMode(0o644)
	if file.mode == gitModeProgram {
		mode = 0o755
	}
	out, err := root.OpenFile(filepath.FromSlash(file.path), os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return writeError(file.path, err)
	}
	written, copyErr := io.Copy(out, content)
	if err := errors.Join(copyErr, out.Close()); err != nil {
		return err
	}
	if written != file.size {
		return io.ErrUnexpectedEOF
	}
	return nil
}

func makeParent(root *os.Root, name string) error {
	parent := filepath.Dir(filepath.FromSlash(name))
	if parent == "." {
		return nil
	}
	if err := root.MkdirAll(parent, 0o755); err != nil {
		return writeError(name, err)
	}
	return nil
}

func writeError(name string, err error) error {
	if errors.Is(err, fs.ErrExist) {
		return unsafeFiles(fmt.Sprintf("%q is there twice; names that differ only in letter case do not work on every system", name))
	}
	return fmt.Errorf("write %q: %w", name, err)
}

// gitError turns a failure into one with a code.
func gitError(ctx context.Context, err error) error {
	var known *plugins.InstallError
	var failed *gitFailure
	switch {
	case err == nil:
		return nil
	case errors.As(err, &known):
		return err
	case errors.Is(err, errRepositoryTooLarge):
		return &plugins.InstallError{Code: plugins.InstallTooLarge, Detail: err.Error(), Err: err}
	case errors.Is(err, errGitNotStopped):
		return &plugins.InstallError{Code: plugins.InstallFetchTimeout, Detail: errGitNotStopped.Error(), Err: err}
	case errors.Is(context.Cause(ctx), errGitTimeout):
		return &plugins.InstallError{Code: plugins.InstallFetchTimeout, Detail: errGitTimeout.Error(), Err: err}
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.As(err, &failed):
		return &plugins.InstallError{Code: classifyGitFailure(failed.stderr), Detail: cleanGitMessage(failed.stderr), Err: err}
	}
	return &plugins.InstallError{Code: plugins.InstallFetchFailed, Detail: err.Error(), Err: err}
}

var gitFailures = []struct {
	pattern *regexp.Regexp
	code    plugins.InstallCode
}{
	{regexp.MustCompile(`(?i)host key verification failed`), plugins.InstallHostKeyUnknown},
	{regexp.MustCompile(`(?i)could not resolve host|connection (refused|timed out|reset)|operation timed out|failed to connect|couldn't connect|network is unreachable|no route to host|operation too slow`), plugins.InstallHostUnreachable},
	{regexp.MustCompile(`(?i)returned error: 30\d|update url base from redirection`), plugins.InstallAddressMoved},
	{regexp.MustCompile(`(?i)couldn't find remote ref|not our ref|unadvertised object`), plugins.InstallVersionNotFound},
	{regexp.MustCompile(`(?i)returned error: 40[134]|authentication failed|could not read (username|password)|unable to get (username|password)|repository .*not found|permission denied|does not appear to be a git repository|does not exist|could not read from remote repository|access denied`), plugins.InstallNoAccess},
}

func classifyGitFailure(stderr string) plugins.InstallCode {
	for _, known := range gitFailures {
		if known.pattern.MatchString(stderr) {
			return known.code
		}
	}
	return plugins.InstallFetchFailed
}

// cleanGitMessage keeps the end of a message. A server can write into it, so
// control characters go.
func cleanGitMessage(stderr string) string {
	clean := strings.Map(func(r rune) rune {
		switch {
		case r == '\n':
			return ' '
		case r < ' ', r >= 0x7f && r < 0xa0:
			return -1
		}
		return r
	}, strings.ToValidUTF8(strings.TrimSpace(stderr), ""))
	const most = 400
	if runes := []rune(clean); len(runes) > most {
		clean = "…" + string(runes[len(runes)-most:])
	}
	return clean
}
