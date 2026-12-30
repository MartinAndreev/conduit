package plugins

import "time"

// RequestMethod is something that the process of a plugin asks of Conduit.
type RequestMethod string

const (
	RequestNotify        RequestMethod = "conduit.notify"
	RequestListProjects  RequestMethod = "conduit.projects.list"
	RequestListThreads   RequestMethod = "conduit.threads.list"
	RequestListBots      RequestMethod = "conduit.bots.list"
	RequestListApprovals RequestMethod = "conduit.approvals.list"
	RequestListMessages  RequestMethod = "conduit.messages.list"
	RequestSendMessage   RequestMethod = "conduit.messages.send"
	RequestListCards     RequestMethod = "conduit.cards.list"
	RequestCreateCard    RequestMethod = "conduit.cards.create"
	RequestMoveCard      RequestMethod = "conduit.cards.move"
	RequestRunAgent      RequestMethod = "conduit.agents.run"
	RequestSendToPanel   RequestMethod = "conduit.panel.send"
)

// RequestErrorCode is stable, so that authors can handle it.
type RequestErrorCode string

const (
	RequestPermissionDenied RequestErrorCode = "permission_denied"
	RequestUnknownMethod    RequestErrorCode = "unknown_method"
	RequestInvalidParams    RequestErrorCode = "invalid_params"
	RequestNotFound         RequestErrorCode = "not_found"
	RequestRateLimited      RequestErrorCode = "rate_limited"
	RequestAgentsPaused     RequestErrorCode = "agents_paused"
	RequestFailed           RequestErrorCode = "failed"
)

// RequestError is the answer to a request that did not work.
type RequestError struct {
	Code    RequestErrorCode
	Message string
	Cause   error
}

func (e *RequestError) Error() string { return e.Message }
func (e *RequestError) Unwrap() error { return e.Cause }

// Caller is the plugin that asks.
type Caller struct {
	ID   string
	Name string
}

type NotifyLevel string

const (
	NotifyInfo    NotifyLevel = "info"
	NotifyWarning NotifyLevel = "warning"
)

type NotifyRequest struct {
	Title     string      `json:"title"`
	Text      string      `json:"text"`
	Level     NotifyLevel `json:"level"`
	ProjectID string      `json:"project_id"`
	ThreadID  string      `json:"thread_id"`
}

type InProjectRequest struct {
	ProjectID string `json:"project_id"`
}

type ThreadItem struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"`
}

type ApprovalItem struct {
	ApprovalID string     `json:"approval_id"`
	BotID      string     `json:"bot_id"`
	Tool       string     `json:"tool"`
	Project    *NamedRef  `json:"project,omitempty"`
	Thread     *ThreadRef `json:"thread,omitempty"`
	// Text is only for a plugin that may read messages.
	Text string `json:"text,omitempty"`
}

type ListMessagesRequest struct {
	ConversationID string `json:"conversation_id"`
	Limit          int    `json:"limit"`
}

type MessageItem struct {
	MessageID  string    `json:"message_id"`
	AuthorKind string    `json:"author_kind"`
	AuthorID   string    `json:"author_id"`
	Text       string    `json:"text"`
	Time       time.Time `json:"time"`
}

type SendMessageRequest struct {
	ProjectID string `json:"project_id"`
	ThreadID  string `json:"thread_id"`
	Text      string `json:"text"`
}

type SentMessage struct {
	ConversationID string `json:"conversation_id"`
	MessageID      string `json:"message_id"`
}

type ListCardsRequest struct {
	ProjectID string `json:"project_id"`
	Status    string `json:"status"`
}

type CreateCardRequest struct {
	ProjectID   string   `json:"project_id"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Status      string   `json:"status"`
	Labels      []string `json:"labels"`
}

type MoveCardRequest struct {
	ProjectID string `json:"project_id"`
	CardID    string `json:"card_id"`
	Status    string `json:"status"`
}

type CardItem struct {
	CardID      string   `json:"card_id"`
	Key         string   `json:"key"`
	Title       string   `json:"title"`
	Description string   `json:"description,omitempty"`
	Status      string   `json:"status"`
	Labels      []string `json:"labels,omitempty"`
	Version     int64    `json:"version"`
}

type RunAgentRequest struct {
	ProjectID string `json:"project_id"`
	ThreadID  string `json:"thread_id"`
	BotID     string `json:"bot_id"`
	Prompt    string `json:"prompt"`
}
