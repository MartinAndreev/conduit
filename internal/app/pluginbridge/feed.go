// Package pluginbridge connects plugins with the rest of the daemon: it turns
// the events of the daemon into the ones that plugins hear, and does what
// plugins ask for.
package pluginbridge

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"

	appapprovals "github.com/MartinAndreev/conduit/internal/app/approvals"
	appchat "github.com/MartinAndreev/conduit/internal/app/chat"
	appkanban "github.com/MartinAndreev/conduit/internal/app/kanban"
	apppullrequests "github.com/MartinAndreev/conduit/internal/app/pullrequests"
	appthreads "github.com/MartinAndreev/conduit/internal/app/threads"
	"github.com/MartinAndreev/conduit/internal/approvals"
	"github.com/MartinAndreev/conduit/internal/chat"
	"github.com/MartinAndreev/conduit/internal/daemon"
	"github.com/MartinAndreev/conduit/internal/daemon/eventbus"
	"github.com/MartinAndreev/conduit/internal/kanban"
	"github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/threads"
)

const (
	maxEventTextBytes = 16 << 10
	// The text of an answer comes in the event before the end of the turn.
	maxKeptAnswers = 64
)

// Conversations tells where a message belongs.
type Conversations interface {
	GetConversation(ctx context.Context, conversationID string) (chat.Conversation, error)
}

// Feed gives the events of the daemon to plugins.
type Feed struct {
	conversations Conversations
	hear          func(plugins.Event)

	cancel context.CancelFunc
	done   chan struct{}
	// answers are the texts of the last messages of agents, by their id.
	answers map[string]string
	order   []string
}

// StartFeed listens to the bus until Close. It hears everything that is
// published after it returns.
func StartFeed(bus *eventbus.Bus, conversations Conversations, hear func(plugins.Event)) *Feed {
	ctx, cancel := context.WithCancel(context.Background())
	f := newFeed(conversations, hear)
	f.cancel = cancel
	head, _ := bus.SnapshotWindow()
	subscription, err := bus.Subscribe(eventbus.SubscribeRequest{InstanceID: bus.InstanceID(), AfterCursor: head})
	go func() {
		defer close(f.done)
		if err == nil {
			f.follow(ctx, bus, subscription, head)
		}
	}()
	return f
}

func newFeed(conversations Conversations, hear func(plugins.Event)) *Feed {
	return &Feed{conversations: conversations, hear: hear, done: make(chan struct{}), answers: map[string]string{}}
}

func (f *Feed) Close() error {
	f.cancel()
	<-f.done
	return nil
}

// follow subscribes again when it was too slow, from where it stopped.
func (f *Feed) follow(ctx context.Context, bus *eventbus.Bus, subscription *eventbus.Subscription, cursor uint64) {
	for {
		for _, envelope := range subscription.Replay() {
			cursor = envelope.Cursor
			f.translate(ctx, envelope)
		}
		var err error
		for err == nil {
			var envelope daemon.Envelope
			if envelope, err = subscription.Next(ctx); err == nil {
				cursor = envelope.Cursor
				f.translate(ctx, envelope)
			}
		}
		subscription.Close()
		if !errors.Is(err, daemon.ErrSlowConsumer) {
			return
		}
		subscription, err = bus.Subscribe(eventbus.SubscribeRequest{InstanceID: bus.InstanceID(), AfterCursor: cursor})
		if err != nil {
			return
		}
	}
}

func (f *Feed) translate(ctx context.Context, envelope daemon.Envelope) {
	translate, ok := translations[envelope.Kind]
	if !ok {
		return
	}
	event, heard, err := translate(ctx, f, envelope.Payload)
	if err != nil {
		slog.Warn("an event could not be given to plugins", "kind", envelope.Kind, "error", err)
		return
	}
	if !heard {
		return
	}
	event.ID, event.Time = string(envelope.EventID), envelope.OccurredAt
	for name, text := range event.Texts {
		event.Texts[name] = chat.TruncateUTF8Bytes(text, maxEventTextBytes)
	}
	f.hear(event)
}

type translation func(ctx context.Context, f *Feed, payload json.RawMessage) (event plugins.Event, heard bool, err error)

// from decodes the payload first. The types are those that the services send.
func from[P any](build func(ctx context.Context, f *Feed, payload P) (plugins.Event, bool, error)) translation {
	return func(ctx context.Context, f *Feed, raw json.RawMessage) (plugins.Event, bool, error) {
		var payload P
		if err := json.Unmarshal(raw, &payload); err != nil {
			return plugins.Event{}, false, err
		}
		return build(ctx, f, payload)
	}
}

var translations = map[string]translation{
	appchat.EventChatBotTurnStarted:   from(turnStarted),
	appchat.EventChatBotTurnComplete:  from(turnCompleted),
	appchat.EventChatMessageCreated:   from(messageCreated),
	appapprovals.EventApprovalCreated: from(approvalRequested),
	appapprovals.EventApprovalUpdated: from(approvalResolved),
	appkanban.EventCardCreated:        from(cardEvent(plugins.EventCardCreated)),
	appkanban.EventCardUpdated:        from(cardEvent(plugins.EventCardUpdated)),
	appkanban.EventCardMoved:          from(cardMoved),
	appthreads.EventThreadCreated:     from(threadEvent(plugins.EventThreadCreated)),
	appthreads.EventThreadArchived:    from(threadEvent(plugins.EventThreadArchived)),
	apppullrequests.EventPRUpdated:    from(pullRequestUpdated),
	apppullrequests.EventCIFailed:     from(checksFailed),
}

type turnPayload struct {
	ConversationID string `json:"conversation_id"`
	ProjectID      string `json:"project_id"`
	ThreadID       string `json:"thread_id"`
	BotID          string `json:"bot_id"`
	Status         string `json:"status"`
	Error          string `json:"error"`
	MessageID      string `json:"message_id"`
	TriggerID      string `json:"trigger_id"`
}

func (p turnPayload) event(kind plugins.EventKind) plugins.Event {
	return plugins.Event{
		Kind: kind, ProjectID: p.ProjectID, ThreadID: appchat.BaseThreadID(p.ThreadID),
		Data:  map[string]any{"conversation_id": p.ConversationID, "bot_id": p.BotID, "trigger_message_id": p.TriggerID},
		Texts: map[string]string{},
	}
}

func turnStarted(_ context.Context, _ *Feed, p turnPayload) (plugins.Event, bool, error) {
	return p.event(plugins.EventTurnStarted), true, nil
}

func turnCompleted(ctx context.Context, f *Feed, p turnPayload) (plugins.Event, bool, error) {
	if p.ProjectID == "" {
		// A turn that failed before it started names only its conversation.
		conversation, err := f.conversations.GetConversation(ctx, p.ConversationID)
		if err != nil {
			return plugins.Event{}, false, err
		}
		p.ProjectID, p.ThreadID = conversation.ProjectID, conversation.ThreadID
	}
	event := p.event(plugins.EventTurnCompleted)
	event.Data["status"] = p.Status
	if p.MessageID != "" {
		event.Data["message_id"] = p.MessageID
		event.Texts["text"] = f.takeAnswer(p.MessageID)
	}
	if p.Error != "" {
		event.Texts["error"] = p.Error
	}
	return event, true, nil
}

func messageCreated(ctx context.Context, f *Feed, m chat.Message) (plugins.Event, bool, error) {
	conversation, err := f.conversations.GetConversation(ctx, m.ConversationID)
	if err != nil {
		return plugins.Event{}, false, err
	}
	if m.AuthorKind == chat.AuthorBot {
		f.keepAnswer(m.ID, m.Content)
	}
	author, _ := chat.PluginOfAuthor(m.AuthorID)
	return plugins.Event{
		Kind: plugins.EventMessageCreated, ProjectID: conversation.ProjectID, ThreadID: appchat.BaseThreadID(conversation.ThreadID),
		PluginID: author,
		Data: map[string]any{
			"conversation_id": m.ConversationID, "message_id": m.ID, "author_kind": m.AuthorKind, "author_id": m.AuthorID,
		},
		Texts: map[string]string{"text": m.Content},
	}, true, nil
}

func (f *Feed) keepAnswer(id, text string) {
	f.answers[id] = text
	f.order = append(f.order, id)
	if len(f.order) > maxKeptAnswers {
		delete(f.answers, f.order[0])
		f.order = f.order[1:]
	}
}

func (f *Feed) takeAnswer(id string) string {
	text := f.answers[id]
	delete(f.answers, id)
	return text
}

func approvalEvent(kind plugins.EventKind, card approvals.ApprovalCard) plugins.Event {
	return plugins.Event{
		Kind: kind, ProjectID: card.ProjectID, ThreadID: appchat.BaseThreadID(card.ThreadID),
		Data: map[string]any{"approval_id": card.ID, "bot_id": card.BotID, "tool": card.ToolName},
	}
}

func approvalRequested(_ context.Context, _ *Feed, card approvals.ApprovalCard) (plugins.Event, bool, error) {
	event := approvalEvent(plugins.EventApprovalRequested, card)
	event.Texts = map[string]string{"text": card.Summary}
	return event, true, nil
}

// resolutions names what the user decided. How an approved action went later is
// not a decision, so the other states are no event.
var resolutions = map[approvals.Status]string{
	approvals.StatusExecuting: "approved",
	approvals.StatusDismissed: "dismissed",
	approvals.StatusExpired:   "expired",
}

func approvalResolved(_ context.Context, _ *Feed, card approvals.ApprovalCard) (plugins.Event, bool, error) {
	status, decided := resolutions[card.Status]
	if !decided {
		return plugins.Event{}, false, nil
	}
	event := approvalEvent(plugins.EventApprovalResolved, card)
	event.Data["status"] = status
	return event, true, nil
}

func cardEvent(kind plugins.EventKind) func(context.Context, *Feed, kanban.Card) (plugins.Event, bool, error) {
	return func(_ context.Context, _ *Feed, card kanban.Card) (plugins.Event, bool, error) {
		return plugins.Event{Kind: kind, ProjectID: card.ProjectID, ThreadID: card.LinkedThreadID, Data: map[string]any{
			"card_id": card.ID, "key": card.Key, "status": card.Status, "version": card.Version,
		}, CardTitle: card.Title}, true, nil
	}
}

type cardMovedPayload struct {
	Card       kanban.Card `json:"card"`
	FromStatus string      `json:"from_status"`
}

func cardMoved(ctx context.Context, f *Feed, p cardMovedPayload) (plugins.Event, bool, error) {
	event, _, err := cardEvent(plugins.EventCardMoved)(ctx, f, p.Card)
	event.Data["from_status"] = p.FromStatus
	return event, true, err
}

func threadEvent(kind plugins.EventKind) func(context.Context, *Feed, threads.Thread) (plugins.Event, bool, error) {
	return func(_ context.Context, _ *Feed, thread threads.Thread) (plugins.Event, bool, error) {
		return plugins.Event{Kind: kind, ProjectID: thread.ProjectID, ThreadID: thread.ID}, true, nil
	}
}

type pullRequestPayload struct {
	ProjectID string `json:"project_id"`
	ThreadID  string `json:"thread_id"`
	Provider  string `json:"provider"`
	Number    int    `json:"number"`
	Action    string `json:"action"`
}

func pullRequestUpdated(_ context.Context, _ *Feed, p pullRequestPayload) (plugins.Event, bool, error) {
	return plugins.Event{Kind: plugins.EventPRUpdated, ProjectID: p.ProjectID, ThreadID: p.ThreadID, Data: map[string]any{
		"provider": p.Provider, "number": p.Number, "action": p.Action,
	}}, true, nil
}

func checksFailed(_ context.Context, _ *Feed, p apppullrequests.CIFailure) (plugins.Event, bool, error) {
	return plugins.Event{Kind: plugins.EventCIFailed, ProjectID: p.ProjectID, ThreadID: p.ThreadID, Data: map[string]any{
		"number": p.PRNumber, "branch": p.Branch, "checks": p.Checks,
	}}, true, nil
}
