// Package daemon composes the headless Conduit daemon lifecycle, single-writer
// lock ownership, bounded process cleanup, and application service coordination.
package daemon

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/MartinAndreev/conduit/internal/app/startup"
	domain "github.com/MartinAndreev/conduit/internal/daemon"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/process"
)

// ManagedCleanup abstracts a single-owner bounded process cleanup whose
// completion may outlive a caller's deadline.
type ManagedCleanup interface {
	BeginCleanup()
	Await(context.Context) error
	Done() <-chan struct{}
	Complete() bool
}

// ProcessRegistry tracks all owned process cleanups active inside the daemon so
// graceful shutdown terminates and reaps them within a shared bounded budget.
type ProcessRegistry struct {
	mu       sync.Mutex
	draining bool
	items    map[string]ManagedCleanup
}

func NewProcessRegistry() *ProcessRegistry {
	return &ProcessRegistry{items: make(map[string]ManagedCleanup)}
}

// Register adds a managed cleanup owner under id. If the registry is already
// draining, cleanup is initiated immediately so the process is never abandoned.
func (r *ProcessRegistry) Register(id string, cleanup ManagedCleanup) {
	if id == "" || cleanup == nil {
		return
	}
	var startNow bool
	_ = lockscope.WithMutexLock(&r.mu, func() error {
		r.items[id] = cleanup
		startNow = r.draining
		return nil
	})
	if startNow {
		cleanup.BeginCleanup()
	}
}

// Unregister removes an already-completed cleanup owner from active tracking.
func (r *ProcessRegistry) Unregister(id string) {
	_ = lockscope.WithMutexLock(&r.mu, func() error {
		delete(r.items, id)
		return nil
	})
}

// ShutdownAll initiates cleanup on every registered owner and waits concurrently
// until all finish or ctx expires. Any owner still incomplete at deadline stays
// registered and is returned in pending for caller observability.
func (r *ProcessRegistry) ShutdownAll(ctx context.Context) ([]domain.PendingCleanup, error) {
	type entry struct {
		id      string
		cleanup ManagedCleanup
	}
	var snapshot []entry
	_ = lockscope.WithMutexLock(&r.mu, func() error {
		r.draining = true
		snapshot = make([]entry, 0, len(r.items))
		for id, c := range r.items {
			snapshot = append(snapshot, entry{id: id, cleanup: c})
		}
		return nil
	})

	if len(snapshot) == 0 {
		return nil, nil
	}

	type result struct {
		id      string
		cleanup ManagedCleanup
		err     error
	}
	results := make([]result, len(snapshot))
	var wg sync.WaitGroup
	for i, item := range snapshot {
		item.cleanup.BeginCleanup()
		wg.Add(1)
		go func(idx int, e entry) {
			defer wg.Done()
			err := e.cleanup.Await(ctx)
			results[idx] = result{id: e.id, cleanup: e.cleanup, err: err}
		}(i, item)
	}
	wg.Wait()

	var pending []domain.PendingCleanup
	var errs []error
	for _, res := range results {
		if res.err != nil {
			errs = append(errs, fmt.Errorf("cleanup %s: %w", res.id, res.err))
		}
		if res.cleanup.Complete() {
			r.Unregister(res.id)
		} else {
			pending = append(pending, domain.PendingCleanup{ID: res.id, Observer: res.cleanup})
		}
	}
	return pending, errors.Join(errs...)
}

type processOwnerAdapter struct {
	owner *process.CleanupOwner
}

// NewProcessCleanup adapts internal/process.CleanupOwner for ProcessRegistry.
func NewProcessCleanup(owner *process.CleanupOwner) ManagedCleanup {
	return processOwnerAdapter{owner: owner}
}

func (a processOwnerAdapter) BeginCleanup()         { a.owner.BeginCleanup() }
func (a processOwnerAdapter) Done() <-chan struct{} { return a.owner.Done() }
func (a processOwnerAdapter) Complete() bool {
	st := a.owner.Latest()
	return st.Complete && st.RootReaped && st.RootResult.ReleaseErr == nil
}
func (a processOwnerAdapter) Await(ctx context.Context) error {
	state, err := a.owner.Await(ctx)
	var reapErr error
	if state.Complete && !state.RootReaped && state.RootResult.ReleaseErr == nil {
		reapErr = errors.New("process cleanup finished without confirming root reap")
	}
	return errors.Join(err, state.TreeTerminationErr, state.PipeCloseErr, state.StdinCloseErr, state.RootResult.ReleaseErr, reapErr)
}

type startupObserverAdapter struct {
	observer startup.CleanupObserver
}

// NewStartupCleanup adapts internal/app/startup.CleanupObserver for ProcessRegistry.
func NewStartupCleanup(observer startup.CleanupObserver) ManagedCleanup {
	return startupObserverAdapter{observer: observer}
}

func (a startupObserverAdapter) BeginCleanup()         {}
func (a startupObserverAdapter) Done() <-chan struct{} { return a.observer.Done() }
func (a startupObserverAdapter) Complete() bool        { return a.observer.Latest().Complete }
func (a startupObserverAdapter) Await(ctx context.Context) error {
	obs, err := a.observer.Await(ctx)
	return errors.Join(err, obs.Err, obs.TreeTerminationErr, obs.PipeCloseErr, obs.StdinCloseErr, obs.ResourceReleaseErr)
}
