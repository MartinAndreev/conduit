package plugins

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"time"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	domain "github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/plugins/rules"
	"github.com/MartinAndreev/conduit/internal/pluginsinfra"
)

const (
	maxWaitingEvents = 256
	// defaultStartPatience is longer than the restarts after crashes and the
	// start after an update take.
	defaultStartPatience = 30 * time.Second
	startChecks          = 100 * time.Millisecond
)

// errNotListening reports a plugin that is off or gone. Nothing is kept for it.
var errNotListening = errors.New("the plugin does not listen any more")

// eventQueue has the events that one plugin did not get yet, and is kept while
// it has something to tell the plugin. Service.mu guards it.
type eventQueue struct {
	waiting []domain.Event
	missed  int
	working bool
	// absent: the process did not run for the last event, and its log says so.
	absent bool
}

func (q *eventQueue) forget() { q.waiting, q.missed, q.absent = nil, 0, false }

// Hear gives an event to the plugins that listen for it. It never waits for them.
func (s *Service) Hear(event domain.Event) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if s.closing {
			return nil
		}
		for id, mp := range s.plugins {
			if !mp.enabled || !mp.decision.MayRun() || rules.DecideEventDelivery(event, mp.discovered.Manifest).Kind != rules.EventDelivered {
				continue
			}
			queue := s.queues[id]
			if queue == nil {
				queue = &eventQueue{}
				s.queues[id] = queue
			}
			queue.waiting = append(queue.waiting, event)
			if len(queue.waiting) > maxWaitingEvents {
				queue.waiting = queue.waiting[1:]
				queue.missed++
			}
			if !queue.working {
				queue.working = true
				s.workers.Go(func() { s.deliverEvents(s.ctx, id, queue) })
			}
		}
		return nil
	})
}

// deliverEvents gives the events of one plugin to it, in order, until none waits.
func (s *Service) deliverEvents(ctx context.Context, pluginID string, queue *eventQueue) {
	for {
		var event domain.Event
		var missed int
		var absent, found bool
		_ = lockscope.WithMutexLock(&s.mu, func() error {
			if len(queue.waiting) == 0 || ctx.Err() != nil {
				queue.working = false
				if queue.missed == 0 && !queue.absent && s.queues[pluginID] == queue {
					delete(s.queues, pluginID)
				}
				return nil
			}
			found = true
			event, queue.waiting = queue.waiting[0], queue.waiting[1:]
			missed, absent = queue.missed, queue.absent
			return nil
		})
		if !found {
			return
		}
		err := s.deliverEvent(ctx, pluginID, event, missed, absent)
		if ctx.Err() != nil {
			continue
		}
		notSent := errors.Is(err, domain.ErrCallNotSent)
		_ = lockscope.WithMutexLock(&s.mu, func() error {
			switch {
			case errors.Is(err, errNotListening):
				queue.forget()
			case notSent:
				queue.missed++
				queue.absent = true
			default:
				queue.missed = max(0, queue.missed-missed)
				queue.absent = false
			}
			return nil
		})
		switch {
		case err == nil, errors.Is(err, errNotListening), notSent && absent:
		case notSent:
			s.noteFor(pluginID, "events do not reach the plugin, because it does not run: "+reasonOf(err))
		default:
			s.noteFor(pluginID, fmt.Sprintf("the event %s was not handled: %s", event.Kind, reasonOf(err)))
		}
	}
}

// deliverEvent gives one event to the process. The error is ErrCallNotSent when
// the process does not run.
func (s *Service) deliverEvent(ctx context.Context, pluginID string, event domain.Event, missed int, absent bool) error {
	patience := time.Now().Add(s.startPatience)
	if absent {
		// It was waited for once. Events must not wait again, each for as long.
		patience = time.Now()
	}
	for {
		if err := s.awaitListener(ctx, pluginID, patience); err != nil {
			return err
		}
		err := s.withProcess(ctx, pluginID, func(host *pluginsinfra.ProcessHost, manifest domain.Manifest) error {
			// The plugin may have changed while the event waited.
			decision := rules.DecideEventDelivery(event, manifest)
			if decision.Kind != rules.EventDelivered {
				return nil
			}
			return host.HandleEvent(ctx, s.eventMessage(ctx, event, decision, missed))
		})
		if !errors.Is(err, domain.ErrCallNotSent) || time.Now().After(patience) || s.startsOnDemand(pluginID) {
			return err
		}
	}
}

// awaitListener waits for a process that runs always, while it starts, is
// updated or starts again after a crash. One on demand is woken by the call.
func (s *Service) awaitListener(ctx context.Context, pluginID string, patience time.Time) error {
	for {
		var off, ready, stopped bool
		var state domain.LifecycleState
		_ = lockscope.WithMutexLock(&s.mu, func() error {
			mp := s.plugins[pluginID]
			if off = mp == nil || !mp.enabled || !mp.decision.MayRun(); off {
				return nil
			}
			state, _, _, _, _, _, _, _, _ = mp.host.RuntimeStatus()
			ready = mp.discovered.Manifest.StartsOnDemand() || state == domain.StateRunning
			stopped = mp.stopped
			return nil
		})
		switch {
		case off:
			return errNotListening
		case ready:
			return nil
		case stopped, !time.Now().Before(patience):
			return &domain.CallError{Code: domain.CallUnavailable, Message: "it is " + string(state), Cause: domain.ErrCallNotSent}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(startChecks):
		}
	}
}

func (s *Service) startsOnDemand(pluginID string) bool {
	var onDemand bool
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		mp := s.plugins[pluginID]
		onDemand = mp != nil && mp.discovered.Manifest.StartsOnDemand()
		return nil
	})
	return onDemand
}

func (s *Service) noteFor(pluginID, line string) {
	if host, err := s.hostOf(pluginID); err == nil {
		host.Note(line)
	}
}

func reasonOf(err error) string {
	if call := (*domain.CallError)(nil); errors.As(err, &call) {
		return call.Message
	}
	return err.Error()
}

// eventMessage cuts an event to what the plugin may see.
func (s *Service) eventMessage(ctx context.Context, event domain.Event, sees rules.EventDeliveryDecision, missed int) domain.EventMessage {
	message := domain.EventMessage{ID: event.ID, Kind: event.Kind, Time: event.Time, Missed: missed, Data: map[string]any{}}
	maps.Copy(message.Data, event.Data)
	if sees.WithTexts {
		for name, text := range event.Texts {
			message.Data[name] = text
		}
	}
	if sees.WithCardTitle && event.CardTitle != "" {
		message.Data["title"] = event.CardTitle
	}
	conduit := s.connectedConduit()
	switch {
	case sees.WithNames && conduit != nil:
		message.Project, message.Thread = conduit.Names(ctx, event.ProjectID, event.ThreadID)
	case event.ProjectID != "":
		message.Project = &domain.NamedRef{ID: event.ProjectID}
		if event.ThreadID != "" {
			message.Thread = &domain.ThreadRef{ID: event.ThreadID}
		}
	}
	return message
}
