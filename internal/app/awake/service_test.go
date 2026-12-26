package awake

import (
	"path/filepath"
	"sync"
	"testing"
)

type fakeInhibitor struct {
	mu           sync.Mutex
	supported    bool
	active       bool
	keepScreenOn bool
	closed       bool
	applyCalls   int
}

func (f *fakeInhibitor) Apply(active bool, keepScreenOn bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.active = active
	f.keepScreenOn = keepScreenOn
	f.applyCalls++
	return nil
}

func (f *fakeInhibitor) Supported() bool     { return f.supported }
func (f *fakeInhibitor) BackendName() string { return "fake-inhibitor" }

func (f *fakeInhibitor) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.active = false
	f.closed = true
	return nil
}

func TestAwakeModesAgentLifecyclePersistenceAndClose(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), "awake-config.json")
	inh := &fakeInhibitor{supported: true}
	var events []Status

	svc := NewService(Config{
		StatePath: statePath,
		Inhibitor: inh,
		PublishLive: func(kind string, payload any) {
			if kind == "system.awake_updated" {
				if st, ok := payload.(Status); ok {
					events = append(events, st)
				}
			}
		},
	})

	// Initial default is Off · Inactive.
	if st := svc.Status(); st.Mode != ModeOff || st.Active || st.StatusLabel != "Off · Inactive" {
		t.Fatalf("unexpected initial status: %+v", st)
	}

	// Switch to Agent mode with KeepScreenOn=true -> Agent · Idle until work starts.
	modeAgent := ModeAgent
	screenOn := true
	st, err := svc.Update(UpdateRequest{Mode: &modeAgent, KeepScreenOn: &screenOn})
	if err != nil {
		t.Fatalf("Update agent: %v", err)
	}
	if st.Active || st.StatusLabel != "Agent · Idle" {
		t.Fatalf("expected Agent · Idle with no active work, got %+v", st)
	}

	// Bot turn starts -> Agent · Active + keepScreenOn passed to OS inhibitor.
	svc.SetWorkActive("turn:conv1:coder", true)
	st = svc.Status()
	if !st.Active || st.ActiveWorkCount != 1 || st.StatusLabel != "Agent · Active" {
		t.Fatalf("expected Agent · Active, got %+v", st)
	}
	if !inh.active || !inh.keepScreenOn {
		t.Fatalf("expected OS inhibitor active with keepScreenOn, got active=%v screen=%v", inh.active, inh.keepScreenOn)
	}

	// Bot turn finishes -> back to Agent · Idle & inhibitor released.
	svc.SetWorkActive("turn:conv1:coder", false)
	st = svc.Status()
	if st.Active || st.ActiveWorkCount != 0 || st.StatusLabel != "Agent · Idle" {
		t.Fatalf("expected Agent · Idle after turn ends, got %+v", st)
	}
	if inh.active {
		t.Fatal("expected OS inhibitor released when idle")
	}

	// Switch to On -> immediately On · Active.
	modeOn := ModeOn
	st, err = svc.Update(UpdateRequest{Mode: &modeOn})
	if err != nil {
		t.Fatalf("Update on: %v", err)
	}
	if !st.Active || st.StatusLabel != "On · Active" || !inh.active {
		t.Fatalf("expected On · Active, got %+v", st)
	}

	// Reload from disk into a fresh service -> restores ModeOn & KeepScreenOn=true!
	inh2 := &fakeInhibitor{supported: true}
	svc2 := NewService(Config{StatePath: statePath, Inhibitor: inh2})
	if st2 := svc2.Status(); st2.Mode != ModeOn || !st2.KeepScreenOn || !st2.Active {
		t.Fatalf("expected persisted On+KeepScreenOn restored, got %+v", st2)
	}
	_ = svc2.Close()

	// Close releases inhibitor cleanly.
	if err := svc.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if !inh.closed || inh.active {
		t.Fatal("expected inhibitor closed and inactive after svc.Close()")
	}
	if len(events) < 4 {
		t.Fatalf("expected live WS state updates, got %d", len(events))
	}
}
