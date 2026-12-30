// Package eventbus provides the daemon's monotonic cursor event hub with
// bounded ring-buffer replay, atomic replay-to-live handoff, and explicit
// slow-consumer backpressure.
package eventbus

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/MartinAndreev/conduit/internal/daemon"
	"github.com/MartinAndreev/conduit/internal/daemon/rules"
	"github.com/MartinAndreev/conduit/internal/id"
	"github.com/MartinAndreev/conduit/internal/lockscope"
)

const (
	DefaultBufferCapacity     = 4096
	DefaultSubscriberCapacity = 256
)

// Options configures a Bus instance. Zero values use safe bounded defaults.
type Options struct {
	BufferCapacity     int
	SubscriberCapacity int
	Now                func() time.Time
}

// SubscribeRequest specifies a client's desired resume point.
type SubscribeRequest struct {
	InstanceID  daemon.InstanceID
	AfterCursor uint64
}

// Bus owns the daemon-wide monotonic cursor, retained ring buffer, and active
// live subscribers.
type Bus struct {
	instanceID  daemon.InstanceID
	bufferCap   int
	subCap      int
	now         func() time.Time

	mu          sync.Mutex
	head        uint64
	ring        []daemon.Envelope
	ringStart   int
	ringCount   int
	closed      bool
	nextSubID   uint64
	subscribers map[uint64]*Subscription
}

// New creates a new bounded Bus for one daemon incarnation.
func New(instanceID daemon.InstanceID, opts Options) *Bus {
	bufCap := opts.BufferCapacity
	if bufCap <= 0 {
		bufCap = DefaultBufferCapacity
	}
	subCap := opts.SubscriberCapacity
	if subCap <= 0 {
		subCap = DefaultSubscriberCapacity
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	return &Bus{
		instanceID:  instanceID,
		bufferCap:   bufCap,
		subCap:      subCap,
		now:         nowFn,
		ring:        make([]daemon.Envelope, bufCap),
		subscribers: make(map[uint64]*Subscription),
	}
}

// InstanceID returns the daemon instance owning this bus.
func (b *Bus) InstanceID() daemon.InstanceID { return b.instanceID }

// SnapshotWindow returns the current head cursor and oldest retained cursor (0 when empty).
func (b *Bus) SnapshotWindow() (head, oldest uint64) {
	_ = lockscope.WithMutexLock(&b.mu, func() error {
		head = b.head
		if b.ringCount > 0 {
			oldest = b.ring[b.ringStart].Cursor
		}
		return nil
	})
	return head, oldest
}

// Publish marshals payload to JSON and emits a new cursor-ordered envelope.
func (b *Bus) Publish(kind string, payload any) (daemon.Envelope, error) {
	raw, err := encodePayload(kind, payload)
	if err != nil {
		return daemon.Envelope{}, err
	}
	return b.PublishRaw(kind, raw)
}

// PublishTransient emits an event that only the current subscribers get whole.
// A replay has it with an empty payload, so frequent large events keep no memory
// and the cursors have no gap.
func (b *Bus) PublishTransient(kind string, payload any) (daemon.Envelope, error) {
	raw, err := encodePayload(kind, payload)
	if err != nil {
		return daemon.Envelope{}, err
	}
	return b.publish(kind, raw, json.RawMessage(`{}`))
}

func encodePayload(kind string, payload any) (json.RawMessage, error) {
	if payload == nil {
		return json.RawMessage(`{}`), nil
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode event %q payload: %w", kind, err)
	}
	return encoded, nil
}

// PublishRaw emits an envelope with a pre-encoded JSON payload. It never blocks
// on slow subscribers: overflowing subscribers are detached and terminated with
// daemon.ErrSlowConsumer.
func (b *Bus) PublishRaw(kind string, payload json.RawMessage) (daemon.Envelope, error) {
	if len(payload) == 0 {
		payload = json.RawMessage(`{}`)
	} else {
		payload = append(json.RawMessage(nil), payload...)
	}
	return b.publish(kind, payload, payload)
}

func (b *Bus) publish(kind string, payload, retained json.RawMessage) (daemon.Envelope, error) {
	if kind == "" {
		return daemon.Envelope{}, errors.New("event kind is required")
	}
	eventID, err := id.New("evt")
	if err != nil {
		return daemon.Envelope{}, err
	}
	occurredAt := b.now()

	var env daemon.Envelope
	err = lockscope.WithMutexLock(&b.mu, func() error {
		if b.closed {
			return daemon.ErrDraining
		}
		b.head++
		env = daemon.Envelope{
			Cursor:         b.head,
			InstanceID:     b.instanceID,
			EventID:        eventID,
			Kind:           kind,
			OccurredAt:     occurredAt,
			PayloadVersion: daemon.EnvelopePayloadVersion,
			Payload:        payload,
		}
		kept := env
		kept.Payload = retained
		b.appendRingLocked(kept)
		for subID, sub := range b.subscribers {
			select {
			case sub.ch <- env:
			default:
				sub.terminateLocked(daemon.ErrSlowConsumer)
				delete(b.subscribers, subID)
			}
		}
		return nil
	})
	return env, err
}

// Subscribe atomically evaluates the cursor replay rule, copies any missed
// buffered events, and registers a live channel under the same mutex scope so
// no events are lost or duplicated across the replay-to-live boundary.
func (b *Bus) Subscribe(req SubscribeRequest) (*Subscription, error) {
	var sub *Subscription
	err := lockscope.WithMutexLock(&b.mu, func() error {
		if b.closed {
			return daemon.ErrDraining
		}
		var oldest uint64
		hasBuffered := b.ringCount > 0
		if hasBuffered {
			oldest = b.ring[b.ringStart].Cursor
		}
		decision := rules.DecideCursorReplay(rules.CursorReplayFacts{
			CurrentInstanceID:   string(b.instanceID),
			RequestedInstanceID: string(req.InstanceID),
			AfterCursor:         req.AfterCursor,
			HeadCursor:          b.head,
			OldestCursor:        oldest,
			HasBufferedEvents:   hasBuffered,
		})

		var replay []daemon.Envelope
		if decision.Kind == rules.ReplayFromBuffer {
			replay = b.copyAfterLocked(req.AfterCursor)
		}

		b.nextSubID++
		sub = &Subscription{
			bus:      b,
			id:       b.nextSubID,
			hello:    daemon.HelloPayload{InstanceID: b.instanceID, HeadCursor: b.head, OldestCursor: oldest},
			decision: decision,
			replay:       replay,
			ch:           make(chan daemon.Envelope, b.subCap),
			consumerDone: make(chan struct{}),
		}
		b.subscribers[sub.id] = sub
		return nil
	})
	return sub, err
}

// Close closes the bus and terminates all active subscribers with daemon.ErrDraining.
func (b *Bus) Close() {
	_ = lockscope.WithMutexLock(&b.mu, func() error {
		if b.closed {
			return nil
		}
		b.closed = true
		for subID, sub := range b.subscribers {
			sub.terminateLocked(daemon.ErrDraining)
			delete(b.subscribers, subID)
		}
		return nil
	})
}

func (b *Bus) appendRingLocked(env daemon.Envelope) {
	if b.ringCount < b.bufferCap {
		idx := (b.ringStart + b.ringCount) % b.bufferCap
		b.ring[idx] = env
		b.ringCount++
		return
	}
	b.ring[b.ringStart] = env
	b.ringStart = (b.ringStart + 1) % b.bufferCap
}

func (b *Bus) copyAfterLocked(after uint64) []daemon.Envelope {
	result := make([]daemon.Envelope, 0, b.ringCount)
	for i := 0; i < b.ringCount; i++ {
		env := b.ring[(b.ringStart+i)%b.bufferCap]
		if env.Cursor > after {
			result = append(result, env)
		}
	}
	return result
}

// Subscription delivers replayed events followed by live events for one client.
type Subscription struct {
	bus          *Bus
	id           uint64
	hello        daemon.HelloPayload
	decision     rules.CursorReplayDecision
	replay       []daemon.Envelope
	ch           chan daemon.Envelope
	consumerDone chan struct{}

	// Guarded by bus.mu.
	closed         bool
	consumerClosed bool
	terminalErr    error
}

// Hello returns the initial stream cursor window captured atomically at Subscribe time.
func (s *Subscription) Hello() daemon.HelloPayload { return s.hello }

// Decision returns the cursor replay policy decision made at Subscribe time.
func (s *Subscription) Decision() rules.CursorReplayDecision { return s.decision }

// Replay returns a defensive copy of the buffered events missed before live handoff.
func (s *Subscription) Replay() []daemon.Envelope {
	return append([]daemon.Envelope(nil), s.replay...)
}

// Next waits for the next live event after the Replay slice. Returns io.EOF
// when closed by the consumer, daemon.ErrSlowConsumer on overflow, or
// daemon.ErrDraining when the daemon shuts down.
func (s *Subscription) Next(ctx context.Context) (daemon.Envelope, error) {
	select {
	case <-ctx.Done():
		return daemon.Envelope{}, ctx.Err()
	case <-s.consumerDone:
		return daemon.Envelope{}, io.EOF
	case env, ok := <-s.ch:
		if ok {
			return env, nil
		}
		var terminal error
		_ = lockscope.WithMutexLock(&s.bus.mu, func() error {
			terminal = s.terminalErr
			return nil
		})
		if terminal != nil {
			return daemon.Envelope{}, terminal
		}
		return daemon.Envelope{}, io.EOF
	}
}

// Close detaches the subscription from the bus. It is safe to call concurrently.
func (s *Subscription) Close() {
	_ = lockscope.WithMutexLock(&s.bus.mu, func() error {
		if !s.consumerClosed {
			s.consumerClosed = true
			close(s.consumerDone)
		}
		if s.closed {
			return nil
		}
		delete(s.bus.subscribers, s.id)
		s.terminateLocked(io.EOF)
		return nil
	})
}

func (s *Subscription) terminateLocked(err error) {
	if s.closed {
		return
	}
	s.closed = true
	s.terminalErr = err
	close(s.ch)
}
