// Package localdaemon gives the desktop window the daemon that it needs.
package localdaemon

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/MartinAndreev/conduit/internal/daemon/rules"
	"github.com/MartinAndreev/conduit/internal/lockscope"
)

type State string

const (
	StateStarting State = "starting"
	StateReady    State = "ready"
	// StateOther means that the daemon is of another version. The user decides.
	StateOther  State = "other_version"
	StateFailed State = "failed"
)

// Problem says why there is no daemon, for a translated text.
type Problem string

const (
	ProblemNoProgram  Problem = "no_program"
	ProblemNotStarted Problem = "not_started"
	ProblemNoAnswer   Problem = "no_answer"
	ProblemNotStopped Problem = "not_stopped"
)

// ErrNoProgram means that there is no `conduit` beside the window.
var ErrNoProgram = errors.New("the program of the daemon is missing")

var (
	// ErrBusy means that the daemon starts or stops at the moment.
	ErrBusy = errors.New("the daemon is starting or stopping right now")
	// ErrStillRuns means that the daemon did not end in time.
	ErrStillRuns = errors.New("the daemon did not stop in time")
)

// Status is what the window shows until it can work.
type Status struct {
	State         State  `json:"state"`
	AppVersion    string `json:"app_version"`
	DaemonVersion string `json:"daemon_version,omitempty"`
	// CanRestart is false when the daemon is newer than the window.
	CanRestart bool `json:"can_restart"`
	// Work is nil when the daemon can't tell what it does.
	Work    *Work   `json:"work,omitempty"`
	Problem Problem `json:"problem,omitempty"`
	Detail  string  `json:"detail,omitempty"`
	LogFile string  `json:"log_file,omitempty"`
}

// Work is what stops with the daemon.
type Work struct {
	Agents    int `json:"agents"`
	Terminals int `json:"terminals"`
}

// Running is a daemon that answers.
type Running struct {
	Version     string
	Development bool
	Work        *Work
	Stop        func(context.Context) error
}

// Started is a daemon that this program launched.
type Started struct {
	// Ended gets a value when the daemon ends.
	Ended <-chan error
	// Complaint is what it said about its end.
	Complaint func() string
}

// Host is the computer that the daemon runs on.
type Host interface {
	// Look returns nil when no daemon answers.
	Look(ctx context.Context) *Running
	// DataInUse must not be asked while a daemon of ours starts: the answer takes the
	// lock for a moment.
	DataInUse(ctx context.Context) (bool, error)
	Launch(ctx context.Context) (Started, error)
	LogFile() string
}

type Service struct {
	Host         Host
	Version      string
	Development  bool
	StartTimeout time.Duration
	StopTimeout  time.Duration
	Poll         time.Duration
	// Changed is called with every new status.
	Changed func(Status)

	mu     sync.Mutex
	busy   bool
	status Status
}

// Status is the last known one.
func (s *Service) Status() Status {
	var status Status
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		status = s.status
		return nil
	})
	if status.State == "" {
		status = Status{State: StateStarting, AppVersion: s.Version}
	}
	return status
}

// Ensure starts the daemon when none runs. It never stops one.
func (s *Service) Ensure(ctx context.Context) {
	s.alone(func() { s.publish(s.ensure(ctx)) })
}

// Restart puts the daemon of this version in the place of another one. The user has
// to ask for it, because agents and terminals stop.
func (s *Service) Restart(ctx context.Context) {
	s.alone(func() { s.publish(s.restart(ctx)) })
}

// Work is what stops with the daemon. It is nil when nobody can tell.
func (s *Service) Work(ctx context.Context) *Work {
	if running := s.Host.Look(ctx); running != nil {
		return running.Work
	}
	return nil
}

// Stop ends the daemon of any version before the window quits. After it Ensure and
// Restart do nothing, so a page that lost its connection does not start another one.
func (s *Service) Stop(ctx context.Context) error {
	if !s.take() {
		return ErrBusy
	}
	if running := s.Host.Look(ctx); running != nil {
		if err := s.stop(ctx, running); err != nil {
			s.release()
			return err
		}
	}
	return nil
}

// alone skips a request while another one is at work.
func (s *Service) alone(do func()) {
	if !s.take() {
		return
	}
	defer s.release()
	do()
}

func (s *Service) take() (taken bool) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		taken = !s.busy
		s.busy = true
		return nil
	})
	return taken
}

func (s *Service) release() {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.busy = false
		return nil
	})
}

func (s *Service) publish(status Status) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.status = status
		return nil
	})
	if s.Changed != nil {
		s.Changed(status)
	}
}

func (s *Service) ensure(ctx context.Context) Status {
	running := s.Host.Look(ctx)
	inUse := false
	if running == nil {
		var err error
		if inUse, err = s.Host.DataInUse(ctx); err != nil {
			return s.failed(ProblemNotStarted, err.Error())
		}
	}
	switch s.decide(running, inUse).Kind {
	case rules.LocalDaemonStart:
		return s.start(ctx)
	case rules.LocalDaemonWait:
		s.publish(s.starting())
		return s.waitForAnswer(ctx, nil)
	default:
		return s.found(running)
	}
}

func (s *Service) restart(ctx context.Context) Status {
	running := s.Host.Look(ctx)
	if running == nil || s.decide(running, true).Kind != rules.LocalDaemonReplace {
		return s.ensure(ctx)
	}
	s.publish(s.starting())
	if err := s.stop(ctx, running); err != nil {
		return s.failed(ProblemNotStopped, err.Error())
	}
	return s.start(ctx)
}

// stop waits until the data is free, because then the daemon is really gone.
func (s *Service) stop(ctx context.Context, running *Running) error {
	if err := running.Stop(ctx); err != nil {
		return err
	}
	var problem error
	stopped := s.waitFor(ctx, s.StopTimeout, func() bool {
		inUse, err := s.Host.DataInUse(ctx)
		problem = err
		return err == nil && !inUse
	})
	if stopped {
		return nil
	}
	if problem != nil {
		return problem
	}
	return ErrStillRuns
}

func (s *Service) start(ctx context.Context) Status {
	s.publish(s.starting())
	started, err := s.Host.Launch(ctx)
	if errors.Is(err, ErrNoProgram) {
		return s.failed(ProblemNoProgram, "")
	}
	if err != nil {
		return s.failed(ProblemNotStarted, err.Error())
	}
	return s.waitForAnswer(ctx, &started)
}

// waitForAnswer also waits for a daemon that somebody else starts at the same time:
// then ours ends, and the data is in use.
func (s *Service) waitForAnswer(ctx context.Context, started *Started) Status {
	var running *Running
	var ended bool
	s.waitFor(ctx, s.StartTimeout, func() bool {
		if running = s.Host.Look(ctx); running != nil {
			return true
		}
		if started == nil {
			return false
		}
		select {
		case <-started.Ended:
			inUse, err := s.Host.DataInUse(ctx)
			ended = err != nil || !inUse
			if !ended {
				started = nil
			}
		default:
		}
		return ended
	})
	switch {
	case running != nil:
		return s.found(running)
	case ended:
		return s.failed(ProblemNotStarted, started.Complaint())
	default:
		return s.failed(ProblemNoAnswer, "")
	}
}

func (s *Service) decide(running *Running, inUse bool) rules.LocalDaemonDecision {
	facts := rules.LocalDaemonFacts{DataInUse: inUse, AppVersion: s.Version, AppIsDevelopment: s.Development}
	if running != nil {
		facts.Answers = true
		facts.DaemonVersion = running.Version
		facts.DaemonIsDevelopment = running.Development
	}
	return rules.DecideLocalDaemon(facts)
}

func (s *Service) found(running *Running) Status {
	status := Status{State: StateReady, AppVersion: s.Version, DaemonVersion: running.Version}
	switch s.decide(running, true).Kind {
	case rules.LocalDaemonReplace:
		status.State, status.CanRestart, status.Work = StateOther, true, running.Work
	case rules.LocalDaemonNewer:
		status.State = StateOther
	}
	return status
}

func (s *Service) starting() Status { return Status{State: StateStarting, AppVersion: s.Version} }

func (s *Service) failed(problem Problem, detail string) Status {
	return Status{State: StateFailed, AppVersion: s.Version, Problem: problem, Detail: detail, LogFile: s.Host.LogFile()}
}

func (s *Service) waitFor(ctx context.Context, timeout time.Duration, done func() bool) bool {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	ticker := time.NewTicker(s.Poll)
	defer ticker.Stop()
	for !done() {
		select {
		case <-ctx.Done():
			return false
		case <-ticker.C:
		}
	}
	return true
}
