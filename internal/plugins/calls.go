package plugins

import "encoding/json"

// CallErrorCode says why a call to a plugin process failed.
type CallErrorCode string

const (
	// CallUnavailable: the plugin is off, not approved or not running.
	CallUnavailable       CallErrorCode = "plugin_unavailable"
	CallMethodNotDeclared CallErrorCode = "method_not_declared"
	CallInvalidParams     CallErrorCode = "invalid_params"
	CallTimeout           CallErrorCode = "timeout"
	CallCancelled         CallErrorCode = "cancelled"
	CallAnswerTooLarge    CallErrorCode = "answer_too_large"
	CallInvalidAnswer     CallErrorCode = "invalid_answer"
	CallCrashed           CallErrorCode = "plugin_crashed"
	// CallFailed: the plugin itself answered with an error. RPCCode and Data are its own.
	CallFailed CallErrorCode = "plugin_error"
)

// CallError is a failed call to a plugin process, without secrets. Cause keeps
// the sentinel errors of this package and of context visible to errors.Is.
type CallError struct {
	Code    CallErrorCode   `json:"code"`
	Message string          `json:"message"`
	RPCCode int             `json:"rpc_code,omitempty"`
	Data    json.RawMessage `json:"data,omitempty"`
	Cause   error           `json:"-"`
}

func (e *CallError) Error() string { return e.Message }
func (e *CallError) Unwrap() error { return e.Cause }

// AgentTool is a tool of a running plugin as it is offered to agents. Name is
// unique among all tools; Tool is the name inside the plugin.
type AgentTool struct {
	Name        string          `json:"name"`
	PluginID    string          `json:"plugin_id"`
	PluginName  string          `json:"plugin_name"`
	Tool        string          `json:"tool"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"input_schema,omitempty"`
	Access      AccessMode      `json:"access"`
	// Connections are the names of the connections by their ids, for a person who
	// approves a call.
	Connections map[string]string `json:"-"`
}

// AgentToolCall asks to run a tool. Access is what the caller was allowed: a
// tool that writes does not run when only reading was allowed.
type AgentToolCall struct {
	Name      string
	Arguments json.RawMessage
	Access    AccessMode
}

// AgentToolAnswer is what a tool returned. Result is JSON of the plugin, Text
// and Images are the content blocks of an MCP server.
type AgentToolAnswer struct {
	PluginID string          `json:"plugin_id"`
	Tool     string          `json:"tool"`
	Result   json.RawMessage `json:"result,omitempty"`
	Text     []string        `json:"text,omitempty"`
	Images   []ToolImage     `json:"-"`
}

// ToolImage is a base64 image from an MCP server.
type ToolImage struct {
	Data     string
	MimeType string
}

// ServerTool is a tool that an MCP server lists.
type ServerTool struct {
	Name            string
	Description     string
	InputSchema     json.RawMessage
	ReadOnlyHint    *bool
	DestructiveHint *bool
	OpenWorldHint   *bool
	// Access is the decision of Conduit about the tool. Empty counts as writing.
	Access AccessMode
}
