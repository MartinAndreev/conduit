//go:build unix

// Package terminalinfra implements real OS PTY-backed terminal sessions with
// bounded scrollback buffers, non-blocking fanout streaming, and deterministic
// process-group cleanup (SIGTERM -> SIGKILL) so closing a tab or stopping the
// daemon never leaks shell or child processes.
package terminalinfra

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	domain "github.com/MartinAndreev/conduit/internal/terminal"
	"github.com/creack/pty"
)

const (
	defaultRingBufferBytes = 256 * 1024
	defaultCloseGrace      = 600 * time.Millisecond
	subscriberBufferSize   = 128
)

// SpawnSpec configures a real PTY process launch.
type SpawnSpec struct {
	ID         domain.ID
	Cwd        string
	Shell      string
	Cols       int
	Rows       int
	Env        []string
	ScrubEnv   bool
	CloseGrace time.Duration
	OnExit     func(exitCode int, exitedAt time.Time)
}

// PTYProcess owns one live OS PTY master fd, child shell process group,
// bounded scrollback ring buffer, and live subscriber fanout.
type PTYProcess struct {
	id         domain.ID
	shell      string
	cmd        *exec.Cmd
	ptmx       *os.File
	closeGrace time.Duration
	onExit     func(exitCode int, exitedAt time.Time)

	mu          sync.Mutex
	ring        *RingBuffer
	subs        map[uint64]chan domain.OutputChunk
	nextSubID   uint64
	closed      bool
	exited      bool
	exitCode    int
	exitedAt    time.Time
	pid         int
	waitDone    chan struct{}
	closeCalled bool
}

// ResolveShell returns the requested shell if executable, or falls back to
// $SHELL -> /bin/zsh -> /bin/bash -> /bin/sh.
func ResolveShell(requested string) string {
	candidates := []string{
		strings.TrimSpace(requested),
		strings.TrimSpace(os.Getenv("SHELL")),
		"/bin/zsh",
		"/bin/bash",
		"/bin/sh",
	}
	for _, c := range candidates {
		if c == "" {
			continue
		}
		if path, err := exec.LookPath(c); err == nil && path != "" {
			return path
		}
	}
	return "/bin/sh"
}

// scrubBotPTYEnv strips daemon auth tokens, cloud/VCS/AI API keys, and Conduit
// runtime paths from bot-created PTY shells while keeping standard toolchain
// variables needed to build and test code.
func scrubBotPTYEnv(environ []string) []string {
	out := make([]string, 0, len(environ))
	for _, entry := range environ {
		k, _, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		upper := strings.ToUpper(strings.TrimSpace(k))
		if upper == "" {
			continue
		}
		if strings.HasPrefix(upper, "CONDUIT_") ||
			strings.HasPrefix(upper, "AWS_") ||
			strings.HasPrefix(upper, "GITHUB_") ||
			strings.HasPrefix(upper, "GH_") ||
			strings.HasPrefix(upper, "GITLAB_") ||
			strings.HasPrefix(upper, "LINEAR_") ||
			strings.HasPrefix(upper, "JIRA_") ||
			strings.HasPrefix(upper, "ATLASSIAN_") ||
			strings.HasPrefix(upper, "ANTHROPIC_") ||
			strings.HasPrefix(upper, "OPENAI_") ||
			strings.HasPrefix(upper, "GEMINI_") ||
			strings.HasPrefix(upper, "GOOGLE_API_") ||
			strings.HasPrefix(upper, "CLOUDFLARE_") ||
			strings.HasPrefix(upper, "TURSO_") ||
			strings.Contains(upper, "SECRET") ||
			strings.Contains(upper, "TOKEN") ||
			strings.Contains(upper, "API_KEY") ||
			strings.Contains(upper, "PASSWORD") {
			continue
		}
		out = append(out, entry)
	}
	return out
}

// StartPTY launches an interactive shell inside a real PTY with its own
// session/process group (Setsid + Setctty via creack/pty).
func StartPTY(spec SpawnSpec) (*PTYProcess, error) {
	shell := ResolveShell(spec.Shell)
	cmd := exec.Command(shell)
	cmd.Dir = spec.Cwd

	var env []string
	if spec.ScrubEnv {
		env = scrubBotPTYEnv(os.Environ())
	} else {
		env = append([]string(nil), os.Environ()...)
	}
	env = append(env,
		"TERM=xterm-256color",
		"COLORTERM=truecolor",
		"CONDUIT_TERMINAL_ID="+string(spec.ID),
	)
	if len(spec.Env) > 0 {
		env = append(env, spec.Env...)
	}
	cmd.Env = env

	ws := &pty.Winsize{
		Cols: uint16(spec.Cols),
		Rows: uint16(spec.Rows),
	}
	ptmx, err := pty.StartWithSize(cmd, ws)
	if err != nil {
		return nil, fmt.Errorf("start pty (%s): %w", shell, err)
	}

	grace := spec.CloseGrace
	if grace <= 0 {
		grace = defaultCloseGrace
	}

	p := &PTYProcess{
		id:         spec.ID,
		shell:      shell,
		cmd:        cmd,
		ptmx:       ptmx,
		closeGrace: grace,
		onExit:     spec.OnExit,
		ring:       NewRingBuffer(defaultRingBufferBytes),
		subs:       make(map[uint64]chan domain.OutputChunk),
		pid:        cmd.Process.Pid,
		waitDone:   make(chan struct{}),
	}

	go p.readLoop()
	go p.waitLoop()
	return p, nil
}

func (p *PTYProcess) PID() int      { return p.pid }
func (p *PTYProcess) Shell() string { return p.shell }

func (p *PTYProcess) readLoop() {
	buf := make([]byte, 8192)
	for {
		n, err := p.ptmx.Read(buf)
		if n > 0 {
			chunk := make([]byte, n)
			copy(chunk, buf[:n])
			now := time.Now().UTC()
			var (
				seq  uint64
				subs []chan domain.OutputChunk
			)
			_ = lockscope.WithMutexLock(&p.mu, func() error {
				seq = p.ring.Append(chunk)
				subs = make([]chan domain.OutputChunk, 0, len(p.subs))
				for _, ch := range p.subs {
					subs = append(subs, ch)
				}
				return nil
			})
			msg := domain.OutputChunk{
				TerminalID: p.id,
				Seq:        seq,
				Data:       chunk,
				Text:       string(chunk),
				OccurredAt: now,
			}
			for _, ch := range subs {
				select {
				case ch <- msg:
				default:
					// Drop oldest frame for slow consumer rather than blocking PTY I/O.
					select {
					case <-ch:
					default:
					}
					select {
					case ch <- msg:
					default:
					}
				}
			}
		}
		if err != nil {
			return
		}
	}
}

func (p *PTYProcess) waitLoop() {
	err := p.cmd.Wait()
	exitCode := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = -1
		}
	}
	now := time.Now().UTC()
	var onExit func(int, time.Time)
	_ = lockscope.WithMutexLock(&p.mu, func() error {
		p.exited = true
		p.exitCode = exitCode
		p.exitedAt = now
		onExit = p.onExit
		return nil
	})
	_ = p.ptmx.Close()
	close(p.waitDone)
	if onExit != nil {
		onExit(exitCode, now)
	}
}

// Write delivers interactive bytes or bot commands into the PTY master.
func (p *PTYProcess) Write(data []byte) error {
	var closed bool
	_ = lockscope.WithMutexLock(&p.mu, func() error {
		closed = p.closed || p.exited
		return nil
	})
	if closed {
		return domain.ErrClosed
	}
	_, err := p.ptmx.Write(data)
	if err != nil {
		return fmt.Errorf("write pty: %w", err)
	}
	return nil
}

// Resize updates the PTY window dimensions and delivers SIGWINCH to the child group.
func (p *PTYProcess) Resize(cols, rows int) error {
	var closed bool
	_ = lockscope.WithMutexLock(&p.mu, func() error {
		closed = p.closed || p.exited
		return nil
	})
	if closed {
		return domain.ErrClosed
	}
	return pty.Setsize(p.ptmx, &pty.Winsize{
		Cols: uint16(cols),
		Rows: uint16(rows),
	})
}

// Snapshot returns the buffered raw output, latest sequence, and exit state.
func (p *PTYProcess) Snapshot() (raw []byte, lastSeq uint64, truncated bool, exited bool, exitCode int) {
	_ = lockscope.WithMutexLock(&p.mu, func() error {
		raw, lastSeq, truncated = p.ring.Snapshot()
		exited = p.exited
		exitCode = p.exitCode
		return nil
	})
	return raw, lastSeq, truncated, exited, exitCode
}

// Subscribe returns the current raw scrollback snapshot, a live output channel,
// and an unsubscribe function.
func (p *PTYProcess) Subscribe() (snapshot []byte, lastSeq uint64, ch <-chan domain.OutputChunk, unsubscribe func()) {
	subCh := make(chan domain.OutputChunk, subscriberBufferSize)
	var subID uint64
	_ = lockscope.WithMutexLock(&p.mu, func() error {
		snapshot, lastSeq, _ = p.ring.Snapshot()
		p.nextSubID++
		subID = p.nextSubID
		p.subs[subID] = subCh
		return nil
	})
	unsub := func() {
		_ = lockscope.WithMutexLock(&p.mu, func() error {
			delete(p.subs, subID)
			return nil
		})
	}
	return snapshot, lastSeq, subCh, unsub
}

// Done closes once the underlying child process has exited and been reaped.
func (p *PTYProcess) Done() <-chan struct{} { return p.waitDone }

// Close terminates the PTY and its entire child process group with bounded
// SIGTERM -> SIGKILL escalation so no background or subshell processes leak.
func (p *PTYProcess) Close(ctx context.Context) error {
	var alreadyClosed bool
	var pid int
	_ = lockscope.WithMutexLock(&p.mu, func() error {
		p.closed = true
		alreadyClosed = p.closeCalled
		p.closeCalled = true
		pid = p.pid
		return nil
	})

	// Always close PTY master (delivers SIGHUP to foreground group).
	_ = p.ptmx.Close()

	if !alreadyClosed && pid > 0 {
		// Signal the entire process group (-pid), since creack/pty uses Setsid=true.
		_ = syscall.Kill(-pid, syscall.SIGTERM)
	}

	grace := p.closeGrace
	if deadline, ok := ctx.Deadline(); ok {
		rem := time.Until(deadline)
		if rem <= 0 {
			grace = 0
		} else if rem/2 < grace {
			grace = rem / 2
		}
	}

	if grace > 0 {
		timer := time.NewTimer(grace)
		select {
		case <-p.waitDone:
			timer.Stop()
			return nil
		case <-ctx.Done():
			timer.Stop()
		case <-timer.C:
		}
	} else {
		select {
		case <-p.waitDone:
			return nil
		default:
		}
	}

	// Escalate to SIGKILL on the entire process group if still alive.
	if pid > 0 {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}

	killWait := time.NewTimer(1500 * time.Millisecond)
	defer killWait.Stop()
	select {
	case <-p.waitDone:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-killWait.C:
		return fmt.Errorf("timed out waiting for pty pid %d to exit after SIGKILL", pid)
	}
}

// Ensure PTYProcess satisfies io.Closer for convenience if needed.
var _ io.Closer = (*closeAdapter)(nil)

type closeAdapter struct{ p *PTYProcess }

func (c *closeAdapter) Close() error { return c.p.Close(context.Background()) }
