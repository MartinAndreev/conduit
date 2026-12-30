package plugins

import (
	"slices"
	"time"
)

// EventKind names something that happens in Conduit and that plugins may hear.
// The names and the data are a promise to authors, so they do not follow the
// events that Conduit uses inside.
type EventKind string

const (
	EventTurnStarted       EventKind = "turn.started"
	EventTurnCompleted     EventKind = "turn.completed"
	EventMessageCreated    EventKind = "message.created"
	EventApprovalRequested EventKind = "approval.requested"
	EventApprovalResolved  EventKind = "approval.resolved"
	EventCardCreated       EventKind = "card.created"
	EventCardUpdated       EventKind = "card.updated"
	EventCardMoved         EventKind = "card.moved"
	EventThreadCreated     EventKind = "thread.created"
	EventThreadArchived    EventKind = "thread.archived"
	EventPRUpdated         EventKind = "pr.updated"
	EventCIFailed          EventKind = "ci.failed"
)

var eventKinds = []EventKind{
	EventTurnStarted, EventTurnCompleted, EventMessageCreated, EventApprovalRequested, EventApprovalResolved,
	EventCardCreated, EventCardUpdated, EventCardMoved, EventThreadCreated, EventThreadArchived, EventPRUpdated, EventCIFailed,
}

// EventKinds lists all events in the order of the documentation.
func EventKinds() []EventKind { return slices.Clone(eventKinds) }

// StartMode says when the process of a plugin runs.
type StartMode string

const (
	StartAlways   StartMode = "always"
	StartOnDemand StartMode = "on_demand"
)

// NamedRef is a project or a thread with the name that people know it by.
type NamedRef struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

type ThreadRef struct {
	ID    string `json:"id"`
	Title string `json:"title,omitempty"`
}

// Event is one event before it is cut to what a plugin may see. Texts holds
// what people and agents wrote, by the name that it gets in the data.
type Event struct {
	ID        string
	Kind      EventKind
	Time      time.Time
	ProjectID string
	ThreadID  string
	// PluginID is the plugin that caused the event, when one did.
	PluginID string
	Data     map[string]any
	Texts    map[string]string
	// CardTitle is the title of the card that the event is about.
	CardTitle string
}

// EventMessage is what events.handle of a plugin gets.
type EventMessage struct {
	ID      string         `json:"id"`
	Kind    EventKind      `json:"kind"`
	Time    time.Time      `json:"time"`
	Missed  int            `json:"missed,omitempty"`
	Project *NamedRef      `json:"project,omitempty"`
	Thread  *ThreadRef     `json:"thread,omitempty"`
	Data    map[string]any `json:"data"`
}
