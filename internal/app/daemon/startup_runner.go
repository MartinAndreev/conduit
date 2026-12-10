package daemon

import (
	"context"
	"errors"
	"sync"

	"github.com/MartinAndreev/conduit/internal/app/startup"
	domain "github.com/MartinAndreev/conduit/internal/daemon"
	"github.com/MartinAndreev/conduit/internal/daemon/eventbus"
	"github.com/MartinAndreev/conduit/internal/lockscope"
)

var (
	ErrStartupBusy        = errors.New("startup operation is already active or has pending cleanup")
	ErrStartupUnavailable = errors.New("startup service is not configured")
)

// StartupInitializer matches internal/app/startup.Service.
type StartupInitializer interface {
	Initialize(context.Context, *startup.Progress) startup.Outcome
}

// StartupCoordinator owns single-flight startup execution inside the daemon,
// forwarding progress snapshots to the event bus and registering any unconfirmed
// probe cleanup with ProcessRegistry before signalling Drain completion.
type StartupCoordinator struct {
	initializer StartupInitializer
	bus         *eventbus.Bus
	processes   *ProcessRegistry

	mu         sync.Mutex
	draining   bool
	generation uint64
	state      domain.StartupState
	cancel     context.CancelFunc
	done       chan struct{}
}

func NewStartupCoordinator(init StartupInitializer, bus *eventbus.Bus, processes *ProcessRegistry) *StartupCoordinator {
	return &StartupCoordinator{
		initializer: init,
		bus:         bus,
		processes:   processes,
	}
}

// State returns a defensive copy of the current startup state.
func (c *StartupCoordinator) State() domain.StartupState {
	var copyState domain.StartupState
	_ = lockscope.WithMutexLock(&c.mu, func() error {
		copyState = cloneStartupState(c.state)
		return nil
	})
	return copyState
}

// Start launches a new startup.Initialize run asynchronously if none is active.
func (c *StartupCoordinator) Start(parent context.Context) (domain.StartupState, error) {
	if c.initializer == nil {
		return domain.StartupState{}, ErrStartupUnavailable
	}
	var runCtx context.Context
	var progress *startup.Progress
	var generation uint64
	var state domain.StartupState

	err := lockscope.WithMutexLock(&c.mu, func() error {
		if c.draining {
			return domain.ErrDraining
		}
		if c.state.Active || c.state.PendingCleanup {
			return ErrStartupBusy
		}
		c.generation++
		generation = c.generation
		runCtx, c.cancel = context.WithCancel(parent)
		c.done = make(chan struct{})
		progress = startup.NewProgress()
		c.state = domain.StartupState{
			Generation: generation,
			Active:     true,
			Snapshot:   domain.StartupSnapshotDTO{Status: string(startup.Running)},
		}
		state = cloneStartupState(c.state)
		return nil
	})
	if err != nil {
		return domain.StartupState{}, err
	}

	c.publishState(state)
	go c.run(runCtx, progress, generation)
	return state, nil
}

// Cancel cancels an in-flight startup operation, if any.
func (c *StartupCoordinator) Cancel() {
	var cancel context.CancelFunc
	_ = lockscope.WithMutexLock(&c.mu, func() error {
		cancel = c.cancel
		return nil
	})
	if cancel != nil {
		cancel()
	}
}

// Drain marks the coordinator draining, cancels any active startup run, and
// waits within ctx for the runner goroutine to finish and hand off any pending
// cleanup observer to ProcessRegistry.
func (c *StartupCoordinator) Drain(ctx context.Context) error {
	var cancel context.CancelFunc
	var done chan struct{}
	_ = lockscope.WithMutexLock(&c.mu, func() error {
		c.draining = true
		cancel = c.cancel
		done = c.done
		return nil
	})
	if cancel != nil {
		cancel()
	}
	if done == nil {
		return nil
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *StartupCoordinator) run(ctx context.Context, progress *startup.Progress, generation uint64) {
	resultCh := make(chan startup.Outcome, 1)
	go func() {
		resultCh <- c.initializer.Initialize(ctx, progress)
	}()

	for {
		select {
		case <-progress.Changed():
			if snap, ok := progress.Latest(); ok {
				c.acceptSnapshot(generation, snap)
			}
		case outcome := <-resultCh:
			progress.Close()
			c.finish(generation, outcome)
			return
		}
	}
}

func (c *StartupCoordinator) acceptSnapshot(generation uint64, snap startup.Snapshot) {
	var updated domain.StartupState
	var changed bool
	_ = lockscope.WithMutexLock(&c.mu, func() error {
		if generation != c.generation || !c.state.Active || snap.Revision <= c.state.Snapshot.Revision {
			return nil
		}
		c.state.Snapshot = toStartupSnapshotDTO(snap)
		updated = cloneStartupState(c.state)
		changed = true
		return nil
	})
	if changed {
		c.publishState(updated)
	}
}

func (c *StartupCoordinator) finish(generation uint64, outcome startup.Outcome) {
	var finalState domain.StartupState
	var pending startup.CleanupObserver
	var cleanupID string
	var done chan struct{}

	_ = lockscope.WithMutexLock(&c.mu, func() error {
		if generation != c.generation {
			return nil
		}
		if outcome.Snapshot.Revision >= c.state.Snapshot.Revision {
			c.state.Snapshot = toStartupSnapshotDTO(outcome.Snapshot)
		}
		c.state.Active = false
		c.cancel = nil
		if outcome.PendingCleanup != nil && !outcome.PendingCleanup.Latest().Complete {
			c.state.PendingCleanup = true
			pending = outcome.PendingCleanup
			cleanupID = "startup-probe-" + outcome.Snapshot.OperationID
		}
		finalState = cloneStartupState(c.state)
		done = c.done
		return nil
	})

	// Register pending cleanup BEFORE closing done so Shutdown's subsequent
	// ProcessRegistry.ShutdownAll is guaranteed to observe it.
	if pending != nil {
		if c.processes != nil {
			c.processes.Register(cleanupID, NewStartupCleanup(pending))
		}
		go c.observeCleanup(generation, cleanupID, pending)
	}
	if done != nil {
		close(done)
	}
	c.publishState(finalState)
}

func (c *StartupCoordinator) observeCleanup(generation uint64, cleanupID string, observer startup.CleanupObserver) {
	<-observer.Done()
	if c.processes != nil {
		c.processes.Unregister(cleanupID)
	}
	var updated domain.StartupState
	var changed bool
	_ = lockscope.WithMutexLock(&c.mu, func() error {
		if generation != c.generation {
			return nil
		}
		c.state.PendingCleanup = !observer.Latest().Complete
		updated = cloneStartupState(c.state)
		changed = true
		return nil
	})
	if changed {
		c.publishState(updated)
	}
}

func (c *StartupCoordinator) publishState(state domain.StartupState) {
	if c.bus == nil {
		return
	}
	_, _ = c.bus.Publish(domain.KindStartupUpdated, state)
}

func cloneStartupState(s domain.StartupState) domain.StartupState {
	s.Snapshot = cloneSnapshotDTO(s.Snapshot)
	return s
}

func cloneSnapshotDTO(s domain.StartupSnapshotDTO) domain.StartupSnapshotDTO {
	s.Steps = append([]domain.StartupStepDTO(nil), s.Steps...)
	s.Observations = append([]domain.StartupObservationDTO(nil), s.Observations...)
	s.Diagnostics = append([]domain.StartupDiagnosticDTO(nil), s.Diagnostics...)
	return s
}

func toStartupSnapshotDTO(s startup.Snapshot) domain.StartupSnapshotDTO {
	dto := domain.StartupSnapshotDTO{
		OperationID: s.OperationID,
		Revision:    s.Revision,
		Status:      string(s.Status),
		ConfigPath:  s.ConfigPath,
	}
	if len(s.Steps) > 0 {
		dto.Steps = make([]domain.StartupStepDTO, len(s.Steps))
		for i, st := range s.Steps {
			dto.Steps[i] = domain.StartupStepDTO{
				ID:     string(st.ID),
				Status: string(st.Status),
				Reason: st.Reason,
			}
		}
	}
	if len(s.Observations) > 0 {
		dto.Observations = make([]domain.StartupObservationDTO, len(s.Observations))
		for i, obs := range s.Observations {
			dto.Observations[i] = domain.StartupObservationDTO{
				Harness: string(obs.Harness),
				Kind:    string(obs.Discovery.Kind),
				Path:    obs.Discovery.Path,
				Version: obs.Discovery.Version,
				Capabilities: domain.StartupCapabilitiesDTO{
					SessionProtocol: obs.Capabilities.SessionProtocol,
					Authentication:  obs.Capabilities.Authentication,
					Models:          obs.Capabilities.Models,
				},
			}
		}
	}
	if len(s.Diagnostics) > 0 {
		dto.Diagnostics = make([]domain.StartupDiagnosticDTO, len(s.Diagnostics))
		for i, diag := range s.Diagnostics {
			dto.Diagnostics[i] = domain.StartupDiagnosticDTO{
				Code:     diag.Code,
				Severity: string(diag.Severity),
				Step:     string(diag.Step),
				Harness:  string(diag.Harness),
				Details:  diag.Details,
			}
		}
	}
	return dto
}
