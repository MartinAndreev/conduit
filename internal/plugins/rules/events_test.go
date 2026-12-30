package rules

import (
	"slices"
	"strings"
	"testing"

	"github.com/MartinAndreev/conduit/internal/plugins"
)

func TestValidateManifestChecksEventsAndStart(t *testing.T) {
	cases := map[string]struct {
		change func(*plugins.Manifest)
		want   string
	}{
		"events": {func(m *plugins.Manifest) { m.Events = plugins.EventKinds() }, ""},
		"on demand": {func(m *plugins.Manifest) {
			m.Backend.Start, m.Backend.Capabilities = plugins.StartOnDemand, nil
		}, ""},
		"process permission": {func(m *plugins.Manifest) { m.Permissions = processPermissions }, ""},
		"unknown event":      {func(m *plugins.Manifest) { m.Events = []plugins.EventKind{"turn.done"} }, `unknown event "turn.done"`},
		"event twice": {func(m *plugins.Manifest) {
			m.Events = []plugins.EventKind{plugins.EventCIFailed, plugins.EventCIFailed}
		}, "ci.failed"},
		"events without a process": {func(m *plugins.Manifest) {
			m.Backend, m.Contributes.Tools, m.Events = nil, nil, []plugins.EventKind{plugins.EventCIFailed}
		}, "events need a backend"},
		"permission without a process": {func(m *plugins.Manifest) {
			m.Backend, m.Contributes.Tools, m.Permissions = nil, nil, []plugins.Permission{plugins.PermissionAgentsRun}
		}, "needs a backend"},
		"unknown start":           {func(m *plugins.Manifest) { m.Backend.Start = "never" }, `unknown start "never"`},
		"on demand with provider": {func(m *plugins.Manifest) { m.Backend.Start = plugins.StartOnDemand }, "has to run always"},
		"on demand MCP server": {func(m *plugins.Manifest) {
			m.Backend.Start, m.Backend.Capabilities, m.Backend.Transport = plugins.StartOnDemand, nil, plugins.TransportMCPStdio
		}, "on_demand"},
		"method of Conduit": {func(m *plugins.Manifest) { m.Backend.Methods[0].Name = "events.handle" }, "events."},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			m := fullManifest()
			c.change(&m)
			err := ValidateManifest(m)
			if c.want == "" && err != nil {
				t.Fatal(err)
			}
			if c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
				t.Fatalf("error = %v, want %q", err, c.want)
			}
		})
	}
}

func TestDecideEventDelivery(t *testing.T) {
	wants := func(kind plugins.EventKind, permissions ...plugins.Permission) plugins.Manifest {
		return plugins.Manifest{ID: "acme.listener", Events: []plugins.EventKind{kind}, Permissions: permissions}
	}
	message := plugins.Event{Kind: plugins.EventMessageCreated, PluginID: "acme.listener"}
	cases := map[string]struct {
		event    plugins.Event
		manifest plugins.Manifest
		want     EventDeliveryKind
	}{
		"not in the manifest": {plugins.Event{Kind: plugins.EventCardMoved}, wants(plugins.EventCIFailed), EventNotWanted},
		"without permission":  {plugins.Event{Kind: plugins.EventCardMoved}, wants(plugins.EventCardMoved), EventDelivered},
		"own message":         {message, wants(plugins.EventMessageCreated, plugins.PermissionMessagesRead), EventOwnMessage},
		"message of another plugin": {
			plugins.Event{Kind: plugins.EventMessageCreated, PluginID: "acme.other"},
			wants(plugins.EventMessageCreated, plugins.PermissionMessagesRead), EventDelivered,
		},
	}
	for name, c := range cases {
		got := DecideEventDelivery(c.event, c.manifest)
		if got.Kind != c.want || got.Reason == "" {
			t.Errorf("%s: %+v, want %s", name, got, c.want)
		}
	}

	type sight struct{ names, texts, title bool }
	for name, c := range map[string]struct {
		permissions []plugins.Permission
		want        sight
	}{
		"nothing":  {},
		"threads":  {[]plugins.Permission{plugins.PermissionThreadsRead}, sight{names: true}},
		"messages": {[]plugins.Permission{plugins.PermissionMessagesRead}, sight{texts: true}},
		"cards":    {[]plugins.Permission{plugins.PermissionCardsRead}, sight{title: true}},
		"writing is not reading": {
			permissions: []plugins.Permission{plugins.PermissionCardsWrite, plugins.PermissionMessagesSend},
		},
	} {
		got := DecideEventDelivery(plugins.Event{Kind: plugins.EventCardMoved}, wants(plugins.EventCardMoved, c.permissions...))
		if (sight{got.WithNames, got.WithTexts, got.WithCardTitle}) != c.want {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}

func TestDecidePluginRequest(t *testing.T) {
	for method, needed := range requestPermissions {
		got := DecidePluginRequest(method, nil)
		if needed == "" {
			if got.Kind != PluginRequestAllowed {
				t.Errorf("%s: %+v", method, got)
			}
			continue
		}
		if got.Kind != PluginRequestNotPermitted || !strings.Contains(got.Reason, string(needed)) {
			t.Errorf("%s without permission: %+v", method, got)
		}
		if got = DecidePluginRequest(method, []plugins.Permission{needed}); got.Kind != PluginRequestAllowed {
			t.Errorf("%s with permission: %+v", method, got)
		}
	}
	if got := DecidePluginRequest("conduit.approvals.approve", processPermissions); got.Kind != PluginRequestUnknown {
		t.Errorf("a plugin may approve: %+v", got)
	}
}

func TestDecideAgentStart(t *testing.T) {
	cases := map[AgentStartKind]AgentStartFacts{
		AgentStartAllowed:       {StartsLastHour: MaxAgentStartsPerHour - 1},
		AgentStartOverHourlyCap: {StartsLastHour: MaxAgentStartsPerHour},
		AgentStartAllPaused:     {AllPaused: true},
		AgentStartStoppedByUser: {StoppedByUser: true, AllPaused: true, StartsLastHour: MaxAgentStartsPerHour},
	}
	for want, facts := range cases {
		if got := DecideAgentStart(facts); got.Kind != want || got.Reason == "" {
			t.Errorf("%+v: %+v, want %s", facts, got, want)
		}
	}
}

func TestApprovalNamesNewEvents(t *testing.T) {
	facts, stored := approvedFacts(plugins.Origin{Kind: plugins.OriginManual})
	m := fullManifest()
	m.Events = []plugins.EventKind{plugins.EventMessageCreated}
	facts.ContentHash, facts.Grants = "sha256:2", GrantsOf(DescribeAccess(m))
	got := DecideApproval(facts, stored)
	want := plugins.ApprovalChange{Kind: plugins.ChangeEvent, To: "message.created"}
	if got.MayRun() || !slices.Contains(got.Changes, want) {
		t.Fatalf("decision = %+v", got)
	}
}
