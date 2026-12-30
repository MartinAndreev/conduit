package pluginbridge

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	appbots "github.com/MartinAndreev/conduit/internal/app/bots"
	appchat "github.com/MartinAndreev/conduit/internal/app/chat"
	appkanban "github.com/MartinAndreev/conduit/internal/app/kanban"
	"github.com/MartinAndreev/conduit/internal/app/projects"
	appthreads "github.com/MartinAndreev/conduit/internal/app/threads"
	"github.com/MartinAndreev/conduit/internal/approvals"
	"github.com/MartinAndreev/conduit/internal/bots"
	"github.com/MartinAndreev/conduit/internal/chat"
	"github.com/MartinAndreev/conduit/internal/kanban"
	"github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/threads"
)

const maxListed = 500

type Projects interface {
	ReadCatalog(ctx context.Context) (projects.Catalog, error)
}

type Threads interface {
	GetThread(ctx context.Context, projectID, threadID string) (appthreads.ThreadDetail, error)
	ListThreads(ctx context.Context, filter threads.ThreadFilter) ([]threads.Thread, error)
}

type Bots interface {
	ListBots(ctx context.Context, ref appbots.ProjectRef) ([]bots.EffectiveBotProfile, error)
}

type Chat interface {
	Conversations
	OpenGroupChat(ctx context.Context, projectID, threadID string) (chat.Conversation, error)
	ListMessagesPage(ctx context.Context, conversationID string, beforeSeq int64, limit int) ([]chat.Message, bool, error)
	SendMessage(ctx context.Context, req appchat.SendMessageRequest) (appchat.SendMessageResult, error)
	PostPluginMessage(ctx context.Context, conversationID, pluginID, text string) (chat.Message, error)
}

type Approvals interface {
	ListApprovals(ctx context.Context, filter approvals.ApprovalFilter) ([]approvals.ApprovalCard, error)
}

type Cards interface {
	GetBoard(ctx context.Context, q appkanban.BoardQuery) (kanban.BoardView, error)
	CreateCard(ctx context.Context, req appkanban.CreateCardRequest) (kanban.Card, error)
	MoveCard(ctx context.Context, req appkanban.MoveCardRequest) (kanban.Card, error)
}

type Automations interface {
	GlobalPaused(ctx context.Context) (bool, error)
}

// Bridge does what plugins ask for with the services that the interface uses.
type Bridge struct {
	Catalog       Projects
	ThreadService Threads
	BotService    Bots
	Chat          Chat
	Approvals     Approvals
	CardService   Cards
	Automations   Automations
}

func refuse(code plugins.RequestErrorCode, format string, args ...any) error {
	return &plugins.RequestError{Code: code, Message: fmt.Sprintf(format, args...)}
}

// explain gives the errors of the services the codes that authors know.
func explain(err error) error {
	code := plugins.RequestFailed
	switch {
	case err == nil:
		return nil
	case errors.Is(err, threads.ErrNotFound), errors.Is(err, chat.ErrNotFound), errors.Is(err, kanban.ErrNotFound):
		code = plugins.RequestNotFound
	case errors.Is(err, threads.ErrInvalidRequest), errors.Is(err, chat.ErrInvalidRequest), errors.Is(err, kanban.ErrInvalidRequest),
		errors.Is(err, chat.ErrUnknownTarget):
		code = plugins.RequestInvalidParams
	case errors.Is(err, chat.ErrPaused):
		code = plugins.RequestAgentsPaused
	}
	return &plugins.RequestError{Code: code, Message: err.Error(), Cause: err}
}

func (b *Bridge) Names(ctx context.Context, projectID, threadID string) (*plugins.NamedRef, *plugins.ThreadRef) {
	if projectID == "" {
		return nil, nil
	}
	project, err := b.project(ctx, projectID)
	if err != nil {
		return nil, nil
	}
	if threadID == "" {
		return &project, nil
	}
	detail, err := b.ThreadService.GetThread(ctx, projectID, threadID)
	if err != nil {
		return &project, nil
	}
	return &project, &plugins.ThreadRef{ID: detail.Thread.ID, Title: detail.Thread.Title}
}

func (b *Bridge) AutomationsPaused(ctx context.Context) bool {
	paused, err := b.Automations.GlobalPaused(ctx)
	if err != nil {
		slog.Warn("the pause of the automations could not be read, so a plugin may not start an agent", "error", err)
	}
	return paused || err != nil
}

func (b *Bridge) Projects(ctx context.Context) ([]plugins.NamedRef, error) {
	catalog, err := b.Catalog.ReadCatalog(ctx)
	if err != nil {
		return nil, explain(err)
	}
	out := make([]plugins.NamedRef, 0, len(catalog.Entries))
	for _, entry := range catalog.Entries {
		out = append(out, plugins.NamedRef{ID: string(entry.Project.ID), Name: entry.Project.Name})
	}
	return out, nil
}

func (b *Bridge) project(ctx context.Context, id string) (plugins.NamedRef, error) {
	all, err := b.Projects(ctx)
	if err != nil {
		return plugins.NamedRef{}, err
	}
	for _, project := range all {
		if project.ID == id {
			return project, nil
		}
	}
	return plugins.NamedRef{}, refuse(plugins.RequestNotFound, "there is no project %q", id)
}

func (b *Bridge) Threads(ctx context.Context, projectID string) ([]plugins.ThreadItem, error) {
	if _, err := b.project(ctx, projectID); err != nil {
		return nil, err
	}
	found, err := b.ThreadService.ListThreads(ctx, threads.ThreadFilter{ProjectID: projectID, Limit: maxListed})
	if err != nil {
		return nil, explain(err)
	}
	out := make([]plugins.ThreadItem, 0, len(found))
	for _, thread := range found {
		out = append(out, plugins.ThreadItem{ID: thread.ID, Title: thread.Title, Status: string(thread.Status)})
	}
	return out, nil
}

func (b *Bridge) Bots(ctx context.Context, projectID string) ([]plugins.NamedRef, error) {
	if projectID != "" {
		if _, err := b.project(ctx, projectID); err != nil {
			return nil, err
		}
	}
	found, err := b.BotService.ListBots(ctx, appbots.ProjectRef{ProjectID: projectID})
	if err != nil {
		return nil, explain(err)
	}
	out := make([]plugins.NamedRef, 0, len(found))
	for _, bot := range found {
		if bot.Enabled {
			out = append(out, plugins.NamedRef{ID: string(bot.ID), Name: bot.Name})
		}
	}
	return out, nil
}

func (b *Bridge) WaitingApprovals(ctx context.Context) ([]plugins.ApprovalItem, error) {
	cards, err := b.Approvals.ListApprovals(ctx, approvals.ApprovalFilter{Statuses: []approvals.Status{approvals.StatusPending}, Limit: maxListed})
	if err != nil {
		return nil, explain(err)
	}
	out := make([]plugins.ApprovalItem, 0, len(cards))
	for _, card := range cards {
		item := plugins.ApprovalItem{ApprovalID: card.ID, BotID: card.BotID, Tool: string(card.ToolName), Text: card.Summary}
		item.Project, item.Thread = b.Names(ctx, card.ProjectID, appchat.BaseThreadID(card.ThreadID))
		out = append(out, item)
	}
	return out, nil
}

func (b *Bridge) Messages(ctx context.Context, req plugins.ListMessagesRequest) ([]plugins.MessageItem, error) {
	if _, err := b.Chat.GetConversation(ctx, req.ConversationID); err != nil {
		return nil, explain(err)
	}
	messages, _, err := b.Chat.ListMessagesPage(ctx, req.ConversationID, 0, req.Limit)
	if err != nil {
		return nil, explain(err)
	}
	out := make([]plugins.MessageItem, 0, len(messages))
	for _, message := range messages {
		out = append(out, plugins.MessageItem{
			MessageID: message.ID, AuthorKind: string(message.AuthorKind), AuthorID: message.AuthorID,
			Text: message.Content, Time: message.CreatedAt,
		})
	}
	return out, nil
}

// openThread opens the chat of a thread that people still use.
func (b *Bridge) openThread(ctx context.Context, projectID, threadID string) (chat.Conversation, error) {
	if projectID == "" || threadID == "" {
		return chat.Conversation{}, refuse(plugins.RequestInvalidParams, "project_id and thread_id are needed")
	}
	detail, err := b.ThreadService.GetThread(ctx, projectID, threadID)
	if err != nil {
		return chat.Conversation{}, explain(err)
	}
	if detail.Thread.Status != threads.ThreadStatusActive {
		return chat.Conversation{}, refuse(plugins.RequestNotFound, "the thread %q is archived", threadID)
	}
	conversation, err := b.Chat.OpenGroupChat(ctx, projectID, threadID)
	return conversation, explain(err)
}

func (b *Bridge) SendMessage(ctx context.Context, from plugins.Caller, req plugins.SendMessageRequest) (plugins.SentMessage, error) {
	conversation, err := b.openThread(ctx, req.ProjectID, req.ThreadID)
	if err != nil {
		return plugins.SentMessage{}, err
	}
	message, err := b.Chat.PostPluginMessage(ctx, conversation.ID, from.ID, req.Text)
	if err != nil {
		return plugins.SentMessage{}, explain(err)
	}
	return plugins.SentMessage{ConversationID: conversation.ID, MessageID: message.ID}, nil
}

func (b *Bridge) Cards(ctx context.Context, req plugins.ListCardsRequest) ([]plugins.CardItem, error) {
	if _, err := b.project(ctx, req.ProjectID); err != nil {
		return nil, err
	}
	if req.Status != "" && !kanban.ValidStatus(kanban.Status(req.Status)) {
		return nil, refuse(plugins.RequestInvalidParams, "unknown status %q", req.Status)
	}
	board, err := b.CardService.GetBoard(ctx, appkanban.BoardQuery{ProjectID: req.ProjectID})
	if err != nil {
		return nil, explain(err)
	}
	out := []plugins.CardItem{}
	for _, card := range board.Cards {
		if req.Status != "" && string(card.Status) != req.Status {
			continue
		}
		out = append(out, plugins.CardItem{
			CardID: card.ID, Key: card.Key, Title: card.Title, Description: card.Description,
			Status: string(card.Status), Labels: card.Labels, Version: card.Version,
		})
		if len(out) == maxListed {
			break
		}
	}
	return out, nil
}

func cardItem(card kanban.Card) plugins.CardItem {
	return plugins.CardItem{
		CardID: card.ID, Key: card.Key, Title: card.Title, Description: card.Description,
		Status: string(card.Status), Labels: card.Labels, Version: card.Version,
	}
}

func (b *Bridge) CreateCard(ctx context.Context, req plugins.CreateCardRequest) (plugins.CardItem, error) {
	if _, err := b.project(ctx, req.ProjectID); err != nil {
		return plugins.CardItem{}, err
	}
	if req.Status == "" {
		req.Status = string(kanban.StatusBacklog)
	}
	card, err := b.CardService.CreateCard(ctx, appkanban.CreateCardRequest{
		ProjectID: req.ProjectID, Title: req.Title, Description: req.Description, Status: kanban.Status(req.Status), Labels: req.Labels,
	})
	if err != nil {
		return plugins.CardItem{}, explain(err)
	}
	return cardItem(card), nil
}

func (b *Bridge) MoveCard(ctx context.Context, from plugins.Caller, req plugins.MoveCardRequest) (plugins.CardItem, error) {
	card, err := b.CardService.MoveCard(ctx, appkanban.MoveCardRequest{
		ProjectID: req.ProjectID, CardID: req.CardID, TargetStatus: kanban.Status(req.Status), AtEnd: true, ByPlugin: from.ID,
	})
	if err != nil {
		return plugins.CardItem{}, explain(err)
	}
	return cardItem(card), nil
}

// RunAgent starts exactly one bot. The prompt goes in as a quote: names in it
// then call nobody else, and the bot sees which words are not of the user. The
// turn ends with until, also when it still waits for its place.
func (b *Bridge) RunAgent(ctx, until context.Context, from plugins.Caller, req plugins.RunAgentRequest) (plugins.SentMessage, error) {
	bot := strings.TrimPrefix(strings.TrimSpace(req.BotID), "@")
	known, err := b.Bots(ctx, req.ProjectID)
	if err != nil {
		return plugins.SentMessage{}, err
	}
	found := false
	for _, candidate := range known {
		found = found || candidate.ID == bot
	}
	if !found {
		return plugins.SentMessage{}, refuse(plugins.RequestNotFound, "there is no agent %q that is on", bot)
	}
	conversation, err := b.openThread(ctx, req.ProjectID, req.ThreadID)
	if err != nil {
		return plugins.SentMessage{}, err
	}
	sent, err := b.Chat.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID:  conversation.ID,
		AuthorID:        chat.PluginAuthor(from.ID),
		Origin:          appchat.OriginPlugin,
		ChainDepth:      1,
		Content:         fmt.Sprintf("@%s, the plugin “%s” asks:\n\n%s", bot, plainName(from.Name), quote(req.Prompt)),
		ExplicitTargets: []string{bot},
		Async:           true,
		Until:           until,
	})
	if err != nil {
		return plugins.SentMessage{}, explain(err)
	}
	return plugins.SentMessage{ConversationID: conversation.ID, MessageID: sent.UserMessage.ID}, nil
}

func quote(text string) string {
	text = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(strings.TrimSpace(text))
	return "> " + strings.ReplaceAll(text, "\n", "\n> ")
}

// plainName keeps the name of a plugin from calling a bot.
func plainName(name string) string { return strings.ReplaceAll(name, "@", "") }
