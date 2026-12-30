package eventbus

import (
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/daemon"
	"github.com/MartinAndreev/conduit/internal/daemon/rules"
)

func TestMonotonicPublishAndAtomicReplayToLiveHandoff(t *testing.T) {
	bus := New("daemon-1", Options{BufferCapacity: 256, SubscriberCapacity: 256})
	defer bus.Close()

	// Emit initial events before subscriber connects.
	for i := 0; i < 10; i++ {
		env, err := bus.Publish("approval.requested", map[string]int{"index": i})
		if err != nil {
			t.Fatalf("Publish %d: %v", i, err)
		}
		if env.Cursor != uint64(i+1) {
			t.Fatalf("cursor = %d, want %d", env.Cursor, i+1)
		}
	}

	// Simulate concurrent publishing while a reconnecting client subscribes at cursor=4.
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 10; i < 60; i++ {
			if _, err := bus.Publish("approval.updated", map[string]int{"index": i}); err != nil {
				t.Errorf("concurrent Publish %d: %v", i, err)
				return
			}
		}
	}()

	sub, err := bus.Subscribe(SubscribeRequest{InstanceID: "daemon-1", AfterCursor: 4})
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	defer sub.Close()

	if sub.Decision().Kind != rules.ReplayFromBuffer {
		t.Fatalf("Decision = %q, want ReplayFromBuffer", sub.Decision().Kind)
	}

	seen := make([]uint64, 0, 56)
	for _, env := range sub.Replay() {
		seen = append(seen, env.Cursor)
	}

	wg.Wait()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for len(seen) < 56 {
		env, err := sub.Next(ctx)
		if err != nil {
			t.Fatalf("Next after %d events: %v", len(seen), err)
		}
		seen = append(seen, env.Cursor)
	}

	for i, c := range seen {
		want := uint64(5 + i)
		if c != want {
			t.Fatalf("seen[%d] = %d, want strictly contiguous %d (full slice len=%d)", i, c, want, len(seen))
		}
	}
}

func TestRingBufferOverflowRequiresResync(t *testing.T) {
	bus := New("daemon-1", Options{BufferCapacity: 4, SubscriberCapacity: 8})
	defer bus.Close()

	for i := 0; i < 10; i++ {
		if _, err := bus.Publish("test.event", map[string]int{"i": i}); err != nil {
			t.Fatalf("Publish %d: %v", i, err)
		}
	}
	head, oldest := bus.SnapshotWindow()
	if head != 10 || oldest != 7 {
		t.Fatalf("window = (head=%d, oldest=%d), want (10, 7)", head, oldest)
	}

	expired, err := bus.Subscribe(SubscribeRequest{InstanceID: "daemon-1", AfterCursor: 5})
	if err != nil {
		t.Fatalf("Subscribe expired: %v", err)
	}
	defer expired.Close()
	if expired.Decision().Kind != rules.ReplayResyncRequired || expired.Decision().ReasonCode != "cursor_expired" {
		t.Fatalf("expired decision = %+v, want cursor_expired", expired.Decision())
	}

	exactEdge, err := bus.Subscribe(SubscribeRequest{InstanceID: "daemon-1", AfterCursor: 6})
	if err != nil {
		t.Fatalf("Subscribe edge: %v", err)
	}
	defer exactEdge.Close()
	if exactEdge.Decision().Kind != rules.ReplayFromBuffer {
		t.Fatalf("edge decision = %+v, want ReplayFromBuffer", exactEdge.Decision())
	}
	replay := exactEdge.Replay()
	if len(replay) != 4 || replay[0].Cursor != 7 || replay[3].Cursor != 10 {
		t.Fatalf("unexpected edge replay: %+v", replay)
	}

	wrongInstance, err := bus.Subscribe(SubscribeRequest{InstanceID: "daemon-old", AfterCursor: 9})
	if err != nil {
		t.Fatalf("Subscribe wrong instance: %v", err)
	}
	defer wrongInstance.Close()
	if wrongInstance.Decision().Kind != rules.ReplayResyncRequired || wrongInstance.Decision().ReasonCode != "instance_changed" {
		t.Fatalf("wrong instance decision = %+v, want instance_changed", wrongInstance.Decision())
	}
}

func TestSlowConsumerBackpressureDoesNotBlockFastConsumer(t *testing.T) {
	bus := New("daemon-1", Options{BufferCapacity: 16, SubscriberCapacity: 2})
	defer bus.Close()

	slow, err := bus.Subscribe(SubscribeRequest{})
	if err != nil {
		t.Fatalf("Subscribe slow: %v", err)
	}
	defer slow.Close()

	fast, err := bus.Subscribe(SubscribeRequest{})
	if err != nil {
		t.Fatalf("Subscribe fast: %v", err)
	}
	defer fast.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	// Publish 5 events while draining only fast; slow must overflow without blocking Publish.
	for i := 0; i < 5; i++ {
		if _, err := bus.Publish("approval.requested", map[string]int{"i": i}); err != nil {
			t.Fatalf("Publish %d: %v", i, err)
		}
		if _, err := fast.Next(ctx); err != nil {
			t.Fatalf("fast.Next %d: %v", i, err)
		}
	}

	// Drain slow's buffered items then observe ErrSlowConsumer.
	var gotSlowErr error
	for i := 0; i < 5; i++ {
		_, err := slow.Next(ctx)
		if err != nil {
			gotSlowErr = err
			break
		}
	}
	if !errors.Is(gotSlowErr, daemon.ErrSlowConsumer) {
		t.Fatalf("slow consumer terminal error = %v, want ErrSlowConsumer", gotSlowErr)
	}
}

func TestBusCloseTerminatesSubscribersWithDraining(t *testing.T) {
	bus := New("daemon-1", Options{})
	sub, err := bus.Subscribe(SubscribeRequest{})
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}

	bus.Close()

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, err = sub.Next(ctx)
	if !errors.Is(err, daemon.ErrDraining) {
		t.Fatalf("Next after Close = %v, want ErrDraining", err)
	}
	if _, err := bus.Publish("after.close", nil); !errors.Is(err, daemon.ErrDraining) {
		t.Fatalf("Publish after Close = %v, want ErrDraining", err)
	}
	sub.Close()

	// Verify consumer-initiated close returns io.EOF.
	bus2 := New("daemon-2", Options{})
	defer bus2.Close()
	sub2, err := bus2.Subscribe(SubscribeRequest{})
	if err != nil {
		t.Fatalf("Subscribe2: %v", err)
	}
	sub2.Close()
	_, err = sub2.Next(ctx)
	if !errors.Is(err, io.EOF) {
		t.Fatalf("Next after sub.Close = %v, want io.EOF", err)
	}
}

func TestTransientEventsAreWholeOnlyForCurrentSubscribers(t *testing.T) {
	bus := New("daemon-1", Options{})
	defer bus.Close()
	live, err := bus.Subscribe(SubscribeRequest{InstanceID: "daemon-1"})
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	if _, err = bus.Publish("plugin.updated", map[string]int{"n": 1}); err != nil {
		t.Fatal(err)
	}
	if _, err = live.Next(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err = bus.PublishTransient("plugin.panel_message", map[string]int{"row": 1}); err != nil {
		t.Fatal(err)
	}
	if _, err = bus.Publish("plugin.updated", map[string]int{"n": 2}); err != nil {
		t.Fatal(err)
	}
	got, err := live.Next(t.Context())
	if err != nil || string(got.Payload) != `{"row":1}` {
		t.Fatalf("live = %s, %v", got.Payload, err)
	}

	replayed, err := bus.Subscribe(SubscribeRequest{InstanceID: "daemon-1", AfterCursor: got.Cursor - 1})
	if err != nil {
		t.Fatal(err)
	}
	defer replayed.Close()
	kept := replayed.Replay()
	if len(kept) != 2 || kept[0].Kind != "plugin.panel_message" || string(kept[0].Payload) != "{}" || string(kept[1].Payload) != `{"n":2}` {
		t.Fatalf("replay = %+v", kept)
	}
}
