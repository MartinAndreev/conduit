package plugins

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	domain "github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/plugins/rules"
	"github.com/MartinAndreev/conduit/internal/pluginsinfra"
)

const (
	requestsPerMinute    = 60
	panelMessagesPerSec  = 10
	panelMessageBurst    = 50
	maxPanelMessageBytes = 64 << 10
	maxNotifyTitleRunes  = 120
	maxNotifyTextRunes   = 1000
	maxRequestTextBytes  = 32 << 10
	maxListedMessages    = 100

	// NotificationEvent and PanelMessageEvent are for the open windows only.
	NotificationEvent = "plugin.notification"
	PanelMessageEvent = "plugin.panel_message"
)

var panelMessageNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,63}$`)

// Conduit is what plugins may ask for. Implementations check that things exist
// and return *domain.RequestError for what the author can handle; permissions
// and limits are checked before.
type Conduit interface {
	// Names returns nil for what does not exist.
	Names(ctx context.Context, projectID, threadID string) (*domain.NamedRef, *domain.ThreadRef)
	AutomationsPaused(ctx context.Context) bool

	Projects(ctx context.Context) ([]domain.NamedRef, error)
	Threads(ctx context.Context, projectID string) ([]domain.ThreadItem, error)
	Bots(ctx context.Context, projectID string) ([]domain.NamedRef, error)
	WaitingApprovals(ctx context.Context) ([]domain.ApprovalItem, error)
	Messages(ctx context.Context, req domain.ListMessagesRequest) ([]domain.MessageItem, error)
	SendMessage(ctx context.Context, from domain.Caller, req domain.SendMessageRequest) (domain.SentMessage, error)
	Cards(ctx context.Context, req domain.ListCardsRequest) ([]domain.CardItem, error)
	CreateCard(ctx context.Context, req domain.CreateCardRequest) (domain.CardItem, error)
	MoveCard(ctx context.Context, from domain.Caller, req domain.MoveCardRequest) (domain.CardItem, error)
	// RunAgent returns when the turn is accepted. The turn ends with until, also
	// when it did not begin yet.
	RunAgent(ctx, until context.Context, from domain.Caller, req domain.RunAgentRequest) (domain.SentMessage, error)
}

// UseConduit connects the plugins with the rest of the daemon. Plugins start
// before the other services exist, so their requests wait for this.
func (s *Service) UseConduit(conduit Conduit) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if s.conduit == nil {
			s.conduit = conduit
			close(s.connected)
		}
		return nil
	})
}

func (s *Service) connectedConduit() Conduit {
	var conduit Conduit
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		conduit = s.conduit
		return nil
	})
	return conduit
}

func requestError(code domain.RequestErrorCode, format string, args ...any) *domain.RequestError {
	return &domain.RequestError{Code: code, Message: fmt.Sprintf(format, args...)}
}

// asking is a request that passed the checks.
type asking struct {
	from        domain.Caller
	permissions []domain.Permission
	conduit     Conduit
}

// answerRequest is the only way from the process of a plugin into Conduit.
func (s *Service) answerRequest(ctx context.Context, pluginID string, host *pluginsinfra.ProcessHost, method domain.RequestMethod, params json.RawMessage) (any, error) {
	select {
	case <-s.connected:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	asked, err := s.admitRequest(pluginID, host, method)
	if err != nil {
		return nil, err
	}
	conduit := asked.conduit
	switch method {
	case domain.RequestNotify:
		return handle(params, func(req domain.NotifyRequest) (any, error) { return nil, s.notify(asked.from, req) })
	case domain.RequestSendToPanel:
		return handle(params, func(req panelMessage) (any, error) { return nil, s.sendToPanels(pluginID, req) })
	case domain.RequestListProjects:
		return conduit.Projects(ctx)
	case domain.RequestListThreads:
		return handle(params, func(req domain.InProjectRequest) (any, error) { return conduit.Threads(ctx, req.ProjectID) })
	case domain.RequestListBots:
		return handle(params, func(req domain.InProjectRequest) (any, error) { return conduit.Bots(ctx, req.ProjectID) })
	case domain.RequestListApprovals:
		return s.waitingApprovals(ctx, asked)
	case domain.RequestListMessages:
		return handle(params, func(req domain.ListMessagesRequest) (any, error) {
			if req.Limit <= 0 || req.Limit > maxListedMessages {
				req.Limit = maxListedMessages
			}
			return conduit.Messages(ctx, req)
		})
	case domain.RequestSendMessage:
		return handle(params, func(req domain.SendMessageRequest) (any, error) {
			if err := checkText("text", req.Text); err != nil {
				return nil, err
			}
			return conduit.SendMessage(ctx, asked.from, req)
		})
	case domain.RequestListCards:
		return handle(params, func(req domain.ListCardsRequest) (any, error) { return conduit.Cards(ctx, req) })
	case domain.RequestCreateCard:
		return handle(params, func(req domain.CreateCardRequest) (any, error) { return conduit.CreateCard(ctx, req) })
	case domain.RequestMoveCard:
		return handle(params, func(req domain.MoveCardRequest) (any, error) { return moveCard(ctx, asked, req) })
	case domain.RequestRunAgent:
		return handle(params, func(req domain.RunAgentRequest) (any, error) { return s.runAgent(ctx, asked, req) })
	}
	return nil, requestError(domain.RequestUnknownMethod, "Conduit has no method %q", method)
}

func handle[P any](raw json.RawMessage, run func(P) (any, error)) (any, error) {
	var params P
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &params); err != nil {
			return nil, requestError(domain.RequestInvalidParams, "the parameters do not have the right form: %v", err)
		}
	}
	return run(params)
}

func checkText(name, text string) error {
	if strings.TrimSpace(text) == "" {
		return requestError(domain.RequestInvalidParams, "%s is missing", name)
	}
	if len(text) > maxRequestTextBytes {
		return requestError(domain.RequestInvalidParams, "%s is over %d KB", name, maxRequestTextBytes>>10)
	}
	return nil
}

// admitRequest checks that the asking process is the one that the user allowed,
// its permission, and how much it asks.
func (s *Service) admitRequest(pluginID string, host *pluginsinfra.ProcessHost, method domain.RequestMethod) (asking, error) {
	var out asking
	err := lockscope.WithMutexLock(&s.mu, func() error {
		mp, err := s.startableLocked(pluginID, host)
		if err != nil {
			return requestError(domain.RequestFailed, "the plugin may not run now")
		}
		m := mp.discovered.Manifest
		decision := rules.DecidePluginRequest(method, m.Permissions)
		switch decision.Kind {
		case rules.PluginRequestAllowed:
		case rules.PluginRequestNotPermitted:
			return requestError(domain.RequestPermissionDenied, "%s", decision.Reason)
		default:
			return requestError(domain.RequestUnknownMethod, "Conduit has no method %q", method)
		}
		usage := s.usageLocked(pluginID)
		if method == domain.RequestSendToPanel {
			if !usage.panelMessages.spend(s.now()) {
				return requestError(domain.RequestRateLimited, "more than %d messages for panels a second", panelMessagesPerSec)
			}
		} else if !usage.requests.spend(s.now()) {
			return requestError(domain.RequestRateLimited, "more than %d requests a minute", requestsPerMinute)
		}
		out = asking{from: domain.Caller{ID: m.ID, Name: m.Name}, permissions: m.Permissions, conduit: s.conduit}
		return nil
	})
	return out, err
}

// requestUsage is how much a plugin asked. It outlives its process, so that a
// restart does not give new limits. Service.mu guards it.
type requestUsage struct {
	requests      callBudget
	panelMessages callBudget
	// agents ends when the user no longer wants the agents that the plugin
	// started. The next start gets a new one.
	agents     context.Context
	stopAgents context.CancelFunc
}

func (s *Service) usageLocked(pluginID string) *requestUsage {
	usage := s.usage[pluginID]
	if usage == nil {
		usage = &requestUsage{
			requests:      newBudget(s.now(), requestsPerMinute/60.0, requestsPerMinute),
			panelMessages: newBudget(s.now(), panelMessagesPerSec, panelMessageBurst),
		}
		s.usage[pluginID] = usage
	}
	return usage
}

func (s *Service) waitingApprovals(ctx context.Context, asked asking) (any, error) {
	items, err := asked.conduit.WaitingApprovals(ctx)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(asked.permissions, domain.PermissionMessagesRead) {
		for i := range items {
			items[i].Text = ""
		}
	}
	return items, nil
}

// moveCard gives back only what the plugin may read.
func moveCard(ctx context.Context, asked asking, req domain.MoveCardRequest) (any, error) {
	card, err := asked.conduit.MoveCard(ctx, asked.from, req)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(asked.permissions, domain.PermissionCardsRead) {
		card = domain.CardItem{CardID: card.CardID, Key: card.Key, Status: card.Status, Version: card.Version}
	}
	return card, nil
}

// agentsLocked is the context of the agents that the plugin starts now.
func (s *Service) agentsLocked(pluginID string) context.Context {
	usage := s.usageLocked(pluginID)
	if usage.agents == nil || usage.agents.Err() != nil {
		usage.agents, usage.stopAgents = context.WithCancel(s.ctx)
	}
	return usage.agents
}

// stopAgentsLocked ends the turns that the plugin started, waiting or running.
func (s *Service) stopAgentsLocked(pluginID string) {
	if usage := s.usage[pluginID]; usage != nil && usage.stopAgents != nil {
		usage.stopAgents()
	}
}

// StopAgents ends the turns that plugins started, waiting or running. It is for
// the pause of all automations, which has to be readable before this call.
func (s *Service) StopAgents() {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		for id := range s.usage {
			s.stopAgentsLocked(id)
		}
		return nil
	})
}

func (s *Service) runAgent(ctx context.Context, asked asking, req domain.RunAgentRequest) (any, error) {
	if err := checkText("prompt", req.Prompt); err != nil {
		return nil, err
	}
	// This comes before the checks: a stop after them then ends the turn.
	var until context.Context
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		until = s.agentsLocked(asked.from.ID)
		return nil
	})
	allPaused := asked.conduit.AutomationsPaused(ctx)
	started := s.now()
	err := lockscope.WithMutexLock(&s.mu, func() error {
		record := s.records[asked.from.ID]
		var lastHour []time.Time
		for _, at := range record.AgentStarts {
			if started.Sub(at) < time.Hour {
				lastHour = append(lastHour, at)
			}
		}
		decision := rules.DecideAgentStart(rules.AgentStartFacts{
			StoppedByUser: record.AgentStartsStopped, AllPaused: allPaused, StartsLastHour: len(lastHour),
		})
		switch decision.Kind {
		case rules.AgentStartAllowed:
			// It counts before it happens, so that requests at the same time cannot pass together.
			record.AgentStarts = append(lastHour, started)
			s.records[asked.from.ID] = record
			return nil
		case rules.AgentStartOverHourlyCap:
			return requestError(domain.RequestRateLimited, "%s", decision.Reason)
		}
		return requestError(domain.RequestAgentsPaused, "%s", decision.Reason)
	})
	if err != nil {
		return nil, err
	}
	// Without this a new start of the daemon would give the plugin a new limit.
	if err := s.saveState(); err != nil {
		return nil, requestError(domain.RequestFailed, "the start could not be counted: %v", err)
	}
	return asked.conduit.RunAgent(ctx, until, asked.from, req)
}

// SetAgentStarts lets a plugin start agents, or stops it from doing so and ends
// those that it already started.
func (s *Service) SetAgentStarts(pluginID string, allowed bool) (domain.RuntimeSnapshot, error) {
	if _, err := s.find(pluginID); err != nil {
		return domain.RuntimeSnapshot{}, err
	}
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		record := s.records[pluginID]
		record.AgentStartsStopped = !allowed
		s.records[pluginID] = record
		if !allowed {
			s.stopAgentsLocked(pluginID)
		}
		return nil
	})
	if err := s.saveState(); err != nil {
		return domain.RuntimeSnapshot{}, err
	}
	s.emit("plugin.updated", pluginID, "agent_starts")
	return s.Get(pluginID)
}

func (s *Service) notify(from domain.Caller, req domain.NotifyRequest) error {
	title := strings.TrimSpace(req.Title)
	if title == "" {
		return requestError(domain.RequestInvalidParams, "title is missing")
	}
	switch req.Level {
	case "":
		req.Level = domain.NotifyInfo
	case domain.NotifyInfo, domain.NotifyWarning:
	default:
		return requestError(domain.RequestInvalidParams, "unknown level %q: use \"info\" or \"warning\"", req.Level)
	}
	s.showOnly(NotificationEvent, map[string]any{
		"plugin_id": from.ID, "plugin_name": from.Name,
		"title": firstRunes(title, maxNotifyTitleRunes), "text": firstRunes(strings.TrimSpace(req.Text), maxNotifyTextRunes),
		"level": req.Level, "project_id": req.ProjectID, "thread_id": req.ThreadID,
	})
	return nil
}

type panelMessage struct {
	Name string          `json:"name"`
	Data json.RawMessage `json:"data"`
}

func (s *Service) sendToPanels(pluginID string, message panelMessage) error {
	if !panelMessageNameRe.MatchString(message.Name) {
		return requestError(domain.RequestInvalidParams, "name has to be 1 to 64 letters, digits, '.', '_', ':' or '-'")
	}
	if len(message.Data) > maxPanelMessageBytes {
		return requestError(domain.RequestInvalidParams, "data is over %d KB", maxPanelMessageBytes>>10)
	}
	if len(message.Data) == 0 {
		message.Data = json.RawMessage("null")
	}
	var open bool
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		for _, session := range s.panelSessions {
			open = open || session.pluginID == pluginID
		}
		return nil
	})
	if open {
		s.showOnly(PanelMessageEvent, map[string]any{"plugin_id": pluginID, "name": message.Name, "data": message.Data})
	}
	return nil
}

func (s *Service) showOnly(kind string, payload any) {
	if s.publishTransient != nil {
		s.publishTransient(kind, payload)
	}
}

func firstRunes(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	return string([]rune(text)[:limit-1]) + "…"
}
