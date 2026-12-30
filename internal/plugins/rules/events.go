package rules

import (
	"errors"
	"fmt"
	"slices"

	"github.com/MartinAndreev/conduit/internal/plugins"
)

// processPermissions are for the process of a plugin. The others are for its panels.
var processPermissions = []plugins.Permission{
	plugins.PermissionNotificationsCreate, plugins.PermissionThreadsRead, plugins.PermissionMessagesRead, plugins.PermissionMessagesSend,
	plugins.PermissionCardsRead, plugins.PermissionCardsWrite, plugins.PermissionAgentsRun,
}

// reservedMethodPrefixes are for calls that only Conduit makes, and for the
// requests of the plugin.
var reservedMethodPrefixes = []string{connectionMethodPrefix, "events.", "conduit."}

var validStartModes = []plugins.StartMode{"", plugins.StartAlways, plugins.StartOnDemand}

// validateListening checks when the process runs, and what it hears and asks.
func validateListening(m plugins.Manifest) error {
	talks := m.Backend != nil && m.Backend.Transport == plugins.TransportStdioJSONRPC
	if len(m.Events) > 0 && !talks {
		return errors.New("events need a backend with transport \"stdio_jsonrpc\"")
	}
	if err := requireUnique("event", m.Events, func(k plugins.EventKind) string { return string(k) }); err != nil {
		return err
	}
	for _, kind := range m.Events {
		if !slices.Contains(plugins.EventKinds(), kind) {
			return fmt.Errorf("unknown event %q", kind)
		}
	}
	for _, permission := range m.Permissions {
		if slices.Contains(processPermissions, permission) && !talks {
			return fmt.Errorf("permission %q needs a backend with transport \"stdio_jsonrpc\"", permission)
		}
	}
	return nil
}

func validateStart(b *plugins.BackendLayerSpec) error {
	if !slices.Contains(validStartModes, b.Start) {
		return fmt.Errorf("unknown start %q: use \"always\" or \"on_demand\"", b.Start)
	}
	if b.Start == plugins.StartOnDemand && b.Transport != plugins.TransportStdioJSONRPC {
		return errors.New("start \"on_demand\" needs transport \"stdio_jsonrpc\"")
	}
	if b.Start == plugins.StartOnDemand && len(b.Capabilities) > 0 {
		return errors.New("a provider with capabilities has to run always")
	}
	return nil
}

type EventDeliveryKind string

const (
	EventDelivered  EventDeliveryKind = "delivered"
	EventNotWanted  EventDeliveryKind = "not_wanted"
	EventOwnMessage EventDeliveryKind = "own_message"
)

type EventDeliveryDecision struct {
	Kind   EventDeliveryKind
	Reason string
	// WithNames, WithTexts and WithCardTitle say what the plugin may see of a
	// delivered event: the names of the project and the thread, what people and
	// agents wrote, and the title of the card.
	WithNames     bool
	WithTexts     bool
	WithCardTitle bool
}

// DecideEventDelivery says whether a plugin hears an event, and what it sees of it.
func DecideEventDelivery(event plugins.Event, m plugins.Manifest) EventDeliveryDecision {
	switch {
	case !slices.Contains(m.Events, event.Kind):
		return EventDeliveryDecision{Kind: EventNotWanted, Reason: "the manifest does not name the event"}
	case event.Kind == plugins.EventMessageCreated && event.PluginID == m.ID:
		return EventDeliveryDecision{Kind: EventOwnMessage, Reason: "the plugin wrote the message itself"}
	}
	return EventDeliveryDecision{
		Kind: EventDelivered, Reason: "the plugin listens for it",
		WithNames:     slices.Contains(m.Permissions, plugins.PermissionThreadsRead),
		WithTexts:     slices.Contains(m.Permissions, plugins.PermissionMessagesRead),
		WithCardTitle: slices.Contains(m.Permissions, plugins.PermissionCardsRead),
	}
}

type PluginRequestKind string

const (
	PluginRequestAllowed      PluginRequestKind = "allowed"
	PluginRequestNotPermitted PluginRequestKind = "not_permitted"
	PluginRequestUnknown      PluginRequestKind = "unknown"
)

type PluginRequestDecision struct {
	Kind   PluginRequestKind
	Reason string
}

// requestPermissions has the permission of every request. An empty one means
// that the request only touches the plugin itself.
var requestPermissions = map[plugins.RequestMethod]plugins.Permission{
	plugins.RequestNotify:        plugins.PermissionNotificationsCreate,
	plugins.RequestListProjects:  plugins.PermissionThreadsRead,
	plugins.RequestListThreads:   plugins.PermissionThreadsRead,
	plugins.RequestListBots:      plugins.PermissionThreadsRead,
	plugins.RequestListApprovals: plugins.PermissionThreadsRead,
	plugins.RequestListMessages:  plugins.PermissionMessagesRead,
	plugins.RequestSendMessage:   plugins.PermissionMessagesSend,
	plugins.RequestListCards:     plugins.PermissionCardsRead,
	plugins.RequestCreateCard:    plugins.PermissionCardsWrite,
	plugins.RequestMoveCard:      plugins.PermissionCardsWrite,
	plugins.RequestRunAgent:      plugins.PermissionAgentsRun,
	plugins.RequestSendToPanel:   "",
}

// DecidePluginRequest says whether the process of a plugin may ask for method.
func DecidePluginRequest(method plugins.RequestMethod, permissions []plugins.Permission) PluginRequestDecision {
	needed, known := requestPermissions[method]
	switch {
	case !known:
		return PluginRequestDecision{Kind: PluginRequestUnknown, Reason: "Conduit has no such method"}
	case needed == "":
		return PluginRequestDecision{Kind: PluginRequestAllowed, Reason: "only touches the plugin itself"}
	case !slices.Contains(permissions, needed):
		return PluginRequestDecision{Kind: PluginRequestNotPermitted, Reason: "the plugin does not have the permission " + string(needed)}
	}
	return PluginRequestDecision{Kind: PluginRequestAllowed, Reason: "the plugin has the permission"}
}

// MaxAgentStartsPerHour bounds what one plugin can cost the user by itself.
const MaxAgentStartsPerHour = 10

type AgentStartKind string

const (
	AgentStartAllowed       AgentStartKind = "allowed"
	AgentStartStoppedByUser AgentStartKind = "stopped_by_user"
	AgentStartAllPaused     AgentStartKind = "all_paused"
	AgentStartOverHourlyCap AgentStartKind = "over_hourly_cap"
)

type AgentStartFacts struct {
	// StoppedByUser: the user does not let this plugin start agents.
	StoppedByUser bool
	// AllPaused: the user paused all automations.
	AllPaused      bool
	StartsLastHour int
}

type AgentStartDecision struct {
	Kind   AgentStartKind
	Reason string
}

// DecideAgentStart says whether a plugin with the permission may start an agent now.
func DecideAgentStart(f AgentStartFacts) AgentStartDecision {
	switch {
	case f.StoppedByUser:
		return AgentStartDecision{Kind: AgentStartStoppedByUser, Reason: "the user does not let this plugin start agents now"}
	case f.AllPaused:
		return AgentStartDecision{Kind: AgentStartAllPaused, Reason: "all automations are paused"}
	case f.StartsLastHour >= MaxAgentStartsPerHour:
		return AgentStartDecision{Kind: AgentStartOverHourlyCap, Reason: fmt.Sprintf("the plugin already started %d agents in the last hour", f.StartsLastHour)}
	}
	return AgentStartDecision{Kind: AgentStartAllowed, Reason: "under the limits"}
}
