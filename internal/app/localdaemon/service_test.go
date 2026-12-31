package localdaemon

import (
	"context"
	"errors"
	"testing"
	"time"
)

// fakeHost is a computer with at most one daemon.
type fakeHost struct {
	running    *Running
	inUse      bool
	next       *Running // answers after Launch
	endsAtOnce bool
	launchErr  error
	launches   int
	stops      int
	staysAlive bool
}

func (h *fakeHost) Look(context.Context) *Running {
	if h.running != nil {
		h.running.Stop = func(context.Context) error {
			h.stops++
			if !h.staysAlive {
				h.running, h.inUse = nil, false
			}
			return nil
		}
	}
	return h.running
}
func (h *fakeHost) DataInUse(context.Context) (bool, error) { return h.inUse, nil }
func (h *fakeHost) LogFile() string                         { return "/data/daemon.log" }
func (h *fakeHost) Launch(context.Context) (Started, error) {
	h.launches++
	ended := make(chan error, 1)
	if h.endsAtOnce {
		ended <- errors.New("exit status 1")
	} else {
		h.running = h.next
	}
	return Started{Ended: ended, Complaint: func() string { return "the database is damaged" }}, h.launchErr
}

func serviceOn(host *fakeHost) *Service {
	return &Service{Host: host, Version: "0.9.1", StartTimeout: 50 * time.Millisecond, StopTimeout: 50 * time.Millisecond, Poll: time.Millisecond}
}

func TestEnsure(t *testing.T) {
	mine := &Running{Version: "0.9.1"}
	for name, tc := range map[string]struct {
		host     fakeHost
		state    State
		problem  Problem
		detail   string
		launches int
		restart  bool
	}{
		"starts one when none runs":          {host: fakeHost{next: mine}, state: StateReady, launches: 1},
		"uses the one that runs":             {host: fakeHost{running: mine}, state: StateReady},
		"leaves an older one to the user":    {host: fakeHost{running: &Running{Version: "0.9.0"}}, state: StateOther, restart: true},
		"never offers to go back":            {host: fakeHost{running: &Running{Version: "0.9.2"}}, state: StateOther},
		"waits for one that does not answer": {host: fakeHost{inUse: true}, state: StateFailed, problem: ProblemNoAnswer},
		"says why it ended":                  {host: fakeHost{endsAtOnce: true}, state: StateFailed, problem: ProblemNotStarted, detail: "the database is damaged", launches: 1},
		"says that the program is missing":   {host: fakeHost{launchErr: ErrNoProgram}, state: StateFailed, problem: ProblemNoProgram, launches: 1},
	} {
		t.Run(name, func(t *testing.T) {
			service := serviceOn(&tc.host)
			if got := service.Status(); got.State != StateStarting {
				t.Fatalf("before the start: %+v", got)
			}
			service.Ensure(context.Background())
			got := service.Status()
			if got.State != tc.state || got.Problem != tc.problem || got.Detail != tc.detail || got.CanRestart != tc.restart {
				t.Errorf("%+v", got)
			}
			if tc.host.launches != tc.launches || tc.host.stops != 0 {
				t.Errorf("%d launches, %d stops", tc.host.launches, tc.host.stops)
			}
		})
	}
}

func TestEnsureTakesTheDaemonThatAnotherWindowStarted(t *testing.T) {
	host := &slowHost{fakeHost: &fakeHost{endsAtOnce: true}, answerAt: 6}
	service := serviceOn(host.fakeHost)
	service.Host = host
	// Between the look and the launch another window was faster.
	service.Changed = func(Status) { host.inUse = true }
	service.Ensure(context.Background())
	if got := service.Status(); got.State != StateReady {
		t.Fatalf("%+v", got)
	}
}

// slowHost has a daemon from the look number answerAt on.
type slowHost struct {
	*fakeHost
	answerAt int
	looks    int
}

func (h *slowHost) Look(ctx context.Context) *Running {
	if h.looks++; h.looks >= h.answerAt {
		return &Running{Version: "0.9.1"}
	}
	return h.fakeHost.Look(ctx)
}

func TestRestart(t *testing.T) {
	old := func() *Running { return &Running{Version: "0.9.0", Work: &Work{Agents: 2}} }
	t.Run("puts the new one in place", func(t *testing.T) {
		host := &fakeHost{running: old(), inUse: true, next: &Running{Version: "0.9.1"}}
		service := serviceOn(host)
		service.Ensure(context.Background())
		if got := service.Status(); got.Work == nil || got.Work.Agents != 2 {
			t.Fatalf("the work is not told: %+v", got)
		}
		service.Restart(context.Background())
		if got := service.Status(); got.State != StateReady || host.stops != 1 || host.launches != 1 {
			t.Fatalf("%+v, %d stops, %d launches", got, host.stops, host.launches)
		}
	})
	t.Run("starts nothing beside one that does not stop", func(t *testing.T) {
		host := &fakeHost{running: old(), inUse: true, staysAlive: true}
		service := serviceOn(host)
		service.Restart(context.Background())
		if got := service.Status(); got.Problem != ProblemNotStopped || host.launches != 0 {
			t.Fatalf("%+v, %d launches", got, host.launches)
		}
	})
	t.Run("never stops a newer one or the right one", func(t *testing.T) {
		for _, version := range []string{"0.9.2", "0.9.1"} {
			host := &fakeHost{running: &Running{Version: version}, inUse: true}
			serviceOn(host).Restart(context.Background())
			if host.stops != 0 || host.launches != 0 {
				t.Errorf("%s: %d stops, %d launches", version, host.stops, host.launches)
			}
		}
	})
}

func TestStop(t *testing.T) {
	t.Run("ends any version and lets nobody start another one", func(t *testing.T) {
		host := &fakeHost{running: &Running{Version: "0.9.2", Work: &Work{Terminals: 1}}, inUse: true, next: &Running{Version: "0.9.1"}}
		service := serviceOn(host)
		if work := service.Work(context.Background()); work == nil || work.Terminals != 1 {
			t.Fatalf("the work is not told: %+v", work)
		}
		if err := service.Stop(context.Background()); err != nil {
			t.Fatal(err)
		}
		service.Ensure(context.Background())
		if host.stops != 1 || host.launches != 0 {
			t.Fatalf("%d stops, %d launches", host.stops, host.launches)
		}
	})
	t.Run("has nothing to do without a daemon", func(t *testing.T) {
		if err := serviceOn(&fakeHost{}).Stop(context.Background()); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("lets the window go on after a failure", func(t *testing.T) {
		host := &fakeHost{running: &Running{Version: "0.9.1"}, inUse: true, staysAlive: true}
		service := serviceOn(host)
		if err := service.Stop(context.Background()); !errors.Is(err, ErrStillRuns) {
			t.Fatal(err)
		}
		service.Ensure(context.Background())
		if got := service.Status(); got.State != StateReady {
			t.Fatalf("%+v", got)
		}
	})
}
