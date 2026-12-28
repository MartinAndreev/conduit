package daemon

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/app/startup"
	domain "github.com/MartinAndreev/conduit/internal/daemon"
	"github.com/MartinAndreev/conduit/internal/lockscope"
)

type fakeLockHandle struct {
	mu               sync.Mutex
	socketPath       string
	published        *domain.RuntimeInfo
	cleanedArtifacts bool
	released         bool
	publishErr       error
}

func (f *fakeLockHandle) PrepareUnixSocket(context.Context) (string, error) { return f.socketPath, nil }
func (f *fakeLockHandle) PublishDescriptor(_ context.Context, info domain.RuntimeInfo) error {
	if f.publishErr != nil {
		return f.publishErr
	}
	_ = lockscope.WithMutexLock(&f.mu, func() error {
		cp := info
		f.published = &cp
		return nil
	})
	return nil
}
func (f *fakeLockHandle) CleanupArtifacts(context.Context) error {
	_ = lockscope.WithMutexLock(&f.mu, func() error { f.cleanedArtifacts = true; return nil })
	return nil
}
func (f *fakeLockHandle) Release() error {
	_ = lockscope.WithMutexLock(&f.mu, func() error { f.released = true; return nil })
	return nil
}

type fakeLocker struct {
	handle LockHandle
	err    error
}

func (f fakeLocker) Acquire(context.Context) (LockHandle, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.handle, nil
}

type fakeTransport struct {
	started    atomic.Bool
	shutdown   atomic.Bool
	startErr   error
	shutErr    error
	httpURL    string
	unixSocket string
}

func (f *fakeTransport) Start(_ context.Context, sock string, _ string) (TransportEndpoints, error) {
	if f.startErr != nil {
		return TransportEndpoints{}, f.startErr
	}
	f.started.Store(true)
	return TransportEndpoints{UnixSocket: sock, HTTPURL: f.httpURL}, nil
}
func (f *fakeTransport) Shutdown(context.Context) error {
	f.shutdown.Store(true)
	return f.shutErr
}

type fakeManagedCleanup struct {
	mu        sync.Mutex
	began     bool
	complete  bool
	done      chan struct{}
	blockWait bool
}

func newFakeCleanup(blockWait bool) *fakeManagedCleanup {
	return &fakeManagedCleanup{done: make(chan struct{}), blockWait: blockWait}
}
func (f *fakeManagedCleanup) BeginCleanup() {
	_ = lockscope.WithMutexLock(&f.mu, func() error {
		if f.began {
			return nil
		}
		f.began = true
		if !f.blockWait {
			f.complete = true
			close(f.done)
		}
		return nil
	})
}
func (f *fakeManagedCleanup) FinishLater() {
	_ = lockscope.WithMutexLock(&f.mu, func() error {
		if f.complete {
			return nil
		}
		f.complete = true
		close(f.done)
		return nil
	})
}
func (f *fakeManagedCleanup) Done() <-chan struct{} { return f.done }
func (f *fakeManagedCleanup) Complete() bool {
	var ok bool
	_ = lockscope.WithMutexLock(&f.mu, func() error { ok = f.complete; return nil })
	return ok
}
func (f *fakeManagedCleanup) Await(ctx context.Context) error {
	select {
	case <-f.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestServiceLifecycleAndCleanShutdown(t *testing.T) {
	lh := &fakeLockHandle{socketPath: "/tmp/test.sock"}
	tr := &fakeTransport{httpURL: "http://127.0.0.1:43210"}
	svc, err := New(Config{
		Locker:          fakeLocker{handle: lh},
		ShutdownTimeout: time.Second,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	info, err := svc.Start(context.Background(), tr)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if svc.State() != domain.StateRunning {
		t.Fatalf("state = %q, want running", svc.State())
	}
	if info.AuthToken == "" || info.InstanceID == "" || info.HTTPURL != tr.httpURL {
		t.Fatalf("unexpected RuntimeInfo: %+v", info)
	}

	fastProc := newFakeCleanup(false)
	svc.Processes().Register("proc-1", fastProc)

	// Concurrent idempotent Shutdown calls must both return clean report.
	var wg sync.WaitGroup
	reports := make([]domain.ShutdownReport, 2)
	for i := range reports {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			reports[idx] = svc.Shutdown(context.Background())
		}(i)
	}
	wg.Wait()

	for i, r := range reports {
		if !r.Complete || r.Err != nil {
			t.Fatalf("report[%d] = %+v, want complete without error", i, r)
		}
	}
	if svc.State() != domain.StateStopped {
		t.Fatalf("state after shutdown = %q, want stopped", svc.State())
	}
	if !tr.shutdown.Load() || !lh.released || !lh.cleanedArtifacts {
		t.Fatalf("expected transport shutdown, artifact cleanup, and lock release")
	}
}

func TestBoundedShutdownPreservesPendingCleanupObserver(t *testing.T) {
	lh := &fakeLockHandle{}
	tr := &fakeTransport{httpURL: "http://127.0.0.1:43211"}
	svc, err := New(Config{
		Locker:          fakeLocker{handle: lh},
		ShutdownTimeout: 80 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := svc.Start(context.Background(), tr); err != nil {
		t.Fatalf("Start: %v", err)
	}

	stuck := newFakeCleanup(true)
	svc.Processes().Register("stuck-child", stuck)

	start := time.Now()
	report := svc.Shutdown(context.Background())
	elapsed := time.Since(start)

	if elapsed > time.Second {
		t.Fatalf("Shutdown was not bounded: took %v", elapsed)
	}
	if report.Complete {
		t.Fatalf("expected incomplete ShutdownReport when child cleanup times out")
	}
	if len(report.Pending) != 1 || report.Pending[0].ID != "stuck-child" {
		t.Fatalf("unexpected pending cleanups: %+v", report.Pending)
	}
	if !errors.Is(report.CleanupErr, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded in CleanupErr, got %v", report.CleanupErr)
	}

	// Verify observer stays observable and eventually reports completion.
	stuck.FinishLater()
	select {
	case <-report.Pending[0].Observer.Done():
		if !report.Pending[0].Observer.Complete() {
			t.Fatalf("expected observer to report Complete after FinishLater")
		}
	case <-time.After(time.Second):
		t.Fatalf("pending observer never signalled Done")
	}
}

func TestStartFailsFastOnLockContention(t *testing.T) {
	tr := &fakeTransport{httpURL: "http://127.0.0.1:43212"}
	svc, err := New(Config{
		Locker: fakeLocker{err: domain.ErrAlreadyRunning},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_, err = svc.Start(context.Background(), tr)
	if !errors.Is(err, domain.ErrAlreadyRunning) {
		t.Fatalf("Start err = %v, want ErrAlreadyRunning", err)
	}
	if tr.started.Load() {
		t.Fatalf("transport must not start when lock acquisition fails")
	}
}

type fakeStartupObserver struct {
	mu       sync.Mutex
	complete bool
	done     chan struct{}
}

func newFakeStartupObserver() *fakeStartupObserver {
	return &fakeStartupObserver{done: make(chan struct{})}
}
func (o *fakeStartupObserver) Latest() startup.CleanupObservation {
	var c bool
	_ = lockscope.WithMutexLock(&o.mu, func() error { c = o.complete; return nil })
	return startup.CleanupObservation{Complete: c}
}
func (o *fakeStartupObserver) Done() <-chan struct{} { return o.done }
func (o *fakeStartupObserver) Await(ctx context.Context) (startup.CleanupObservation, error) {
	select {
	case <-o.done:
		return o.Latest(), nil
	case <-ctx.Done():
		return o.Latest(), ctx.Err()
	}
}
func (o *fakeStartupObserver) Finish() {
	_ = lockscope.WithMutexLock(&o.mu, func() error {
		if !o.complete {
			o.complete = true
			close(o.done)
		}
		return nil
	})
}

type blockingStartupInit struct {
	started  chan struct{}
	observer *fakeStartupObserver
}

func (b blockingStartupInit) Initialize(ctx context.Context, _ *startup.Progress) startup.Outcome {
	close(b.started)
	<-ctx.Done()
	return startup.Outcome{
		Snapshot:       startup.Snapshot{OperationID: "op-stuck", Revision: 2, Status: startup.Cancelled},
		Err:            ctx.Err(),
		PendingCleanup: b.observer,
	}
}

func TestShutdownCapturesStartupPendingCleanupBeforeReturning(t *testing.T) {
	lh := &fakeLockHandle{}
	tr := &fakeTransport{httpURL: "http://127.0.0.1:43215"}
	obs := newFakeStartupObserver()
	init := blockingStartupInit{started: make(chan struct{}), observer: obs}

	svc, err := New(Config{
		Locker:          fakeLocker{handle: lh},
		Startup:         init,
		ShutdownTimeout: 120 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := svc.Start(context.Background(), tr); err != nil {
		t.Fatalf("Start: %v", err)
	}

	if _, err := svc.StartStartup(); err != nil {
		t.Fatalf("StartStartup: %v", err)
	}
	<-init.started

	// Concurrent second StartStartup must fail with ErrStartupBusy.
	if _, err := svc.StartStartup(); !errors.Is(err, ErrStartupBusy) {
		t.Fatalf("second StartStartup err = %v, want ErrStartupBusy", err)
	}

	// Shutdown cancels startup, waits for finish() to register PendingCleanup,
	// and reports the unconfirmed startup probe cleanup instead of falsely succeeding.
	report := svc.Shutdown(context.Background())
	if report.Complete {
		t.Fatalf("expected incomplete shutdown report while startup probe cleanup is pending")
	}
	if len(report.Pending) != 1 || report.Pending[0].ID != "startup-probe-op-stuck" {
		t.Fatalf("expected startup-probe-op-stuck in Pending, got %+v", report.Pending)
	}
	obs.Finish()
	select {
	case <-report.Pending[0].Observer.Done():
	case <-time.After(time.Second):
		t.Fatalf("startup cleanup observer never completed")
	}
}
