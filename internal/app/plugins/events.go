package plugins

import (
	"context"
	"errors"
	"fmt"
	"maps"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	domain "github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/plugins/rules"
	"github.com/MartinAndreev/conduit/internal/pluginsinfra"
)

const maxWaitingEvents = 256

// eventQueue has the events that one plugin did not get yet. It exists while
// its worker runs. Service.mu guards it.
type eventQueue struct {
	waiting []domain.Event
	missed  int
}

// Hear gives an event to the plugins that listen for it. It never waits for them.
func (s *Service) Hear(event domain.Event) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if s.closing {
			return nil
		}
		for id, mp := range s.plugins {
			if !mp.enabled || !mp.decision.MayRun() || !rules.DecideEventDelivery(event, mp.discovered.Manifest).Reaches() {
				continue
			}
			queue := s.queues[id]
			if queue == nil {
				queue = &eventQueue{}
				s.queues[id] = queue
				s.workers.Go(func() { s.deliverEvents(s.ctx, id, queue) })
			}
			queue.waiting = append(queue.waiting, event)
			if len(queue.waiting) > maxWaitingEvents {
				queue.waiting = queue.waiting[1:]
				queue.missed++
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
		var found bool
		_ = lockscope.WithMutexLock(&s.mu, func() error {
			if len(queue.waiting) == 0 || ctx.Err() != nil {
				delete(s.queues, pluginID)
				return nil
			}
			found = true
			event, queue.waiting = queue.waiting[0], queue.waiting[1:]
			missed, queue.missed = queue.missed, 0
			return nil
		})
		if !found {
			return
		}
		s.deliverEvent(ctx, pluginID, event, missed)
	}
}

func (s *Service) deliverEvent(ctx context.Context, pluginID string, event domain.Event, missed int) {
	err := s.withProcess(ctx, pluginID, func(host *pluginsinfra.ProcessHost, manifest domain.Manifest) error {
		// The plugin may have changed while the event waited.
		decision := rules.DecideEventDelivery(event, manifest)
		if !decision.Reaches() {
			return nil
		}
		return host.HandleEvent(ctx, s.eventMessage(ctx, event, decision.Kind == rules.EventDelivered, missed))
	})
	if err == nil || ctx.Err() != nil {
		return
	}
	host, hostErr := s.hostOf(pluginID)
	if hostErr != nil {
		return
	}
	reason := err.Error()
	if call := (*domain.CallError)(nil); errors.As(err, &call) {
		reason = call.Message
	}
	host.Note(fmt.Sprintf("the event %s was not handled: %s", event.Kind, reason))
}

func (s *Service) eventMessage(ctx context.Context, event domain.Event, withTexts bool, missed int) domain.EventMessage {
	message := domain.EventMessage{ID: event.ID, Kind: event.Kind, Time: event.Time, Missed: missed, Data: map[string]any{}}
	maps.Copy(message.Data, event.Data)
	if withTexts {
		for name, text := range event.Texts {
			message.Data[name] = text
		}
	}
	if conduit := s.connectedConduit(); conduit != nil {
		message.Project, message.Thread = conduit.Names(ctx, event.ProjectID, event.ThreadID)
	}
	return message
}
