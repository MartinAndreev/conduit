//go:build !unix

package terminalinfra

import (
	"context"
	"time"

	domain "github.com/MartinAndreev/conduit/internal/terminal"
)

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

type PTYProcess struct{}

func ResolveShell(requested string) string { return requested }

func StartPTY(_ SpawnSpec) (*PTYProcess, error) {
	return nil, domain.ErrPlatformUnsupported
}

func (p *PTYProcess) PID() int                 { return 0 }
func (p *PTYProcess) Shell() string            { return "" }
func (p *PTYProcess) Write(_ []byte) error     { return domain.ErrPlatformUnsupported }
func (p *PTYProcess) Resize(_, _ int) error    { return domain.ErrPlatformUnsupported }
func (p *PTYProcess) Done() <-chan struct{}    { ch := make(chan struct{}); close(ch); return ch }
func (p *PTYProcess) Close(_ context.Context) error { return nil }
func (p *PTYProcess) Snapshot() ([]byte, uint64, bool, bool, int) {
	return nil, 0, false, true, -1
}
func (p *PTYProcess) Subscribe() ([]byte, uint64, <-chan domain.OutputChunk, func()) {
	ch := make(chan domain.OutputChunk)
	close(ch)
	return nil, 0, ch, func() {}
}
