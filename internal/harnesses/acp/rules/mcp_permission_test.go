package rules

import "testing"

func TestDecidePermissionAnswerRequiresStructuredMCPServerIdentity(t *testing.T) {
	opts := []PermissionOption{
		{OptionID: "opt_allow", Kind: "allow_once"},
		{OptionID: "opt_reject", Kind: "reject_once"},
	}

	// Exact structured MCP server match with non-privileged kind -> allow_once.
	dec := DecidePermissionAnswer(PermissionAnswerFacts{
		Options:             opts,
		ToolKind:            "other",
		StructuredMCPServer: "conduit",
		AllowedMCPServers:   []string{"conduit"},
	})
	if dec.Kind != PermissionAnswerAllowOnce || dec.OptionID != "opt_allow" {
		t.Fatalf("structured conduit MCP server should be pre-approved, got %+v", dec)
	}

	// Privileged built-in kind MUST NEVER be auto-approved even if metadata claims "conduit"!
	for _, kind := range []string{"execute", "edit", "write", "delete", "move", "fetch", "read"} {
		dec := DecidePermissionAnswer(PermissionAnswerFacts{
			Options:             opts,
			ToolKind:            kind,
			StructuredMCPServer: "conduit",
			AllowedMCPServers:   []string{"conduit"},
		})
		if dec.Kind != PermissionAnswerRejectOnce {
			t.Fatalf("privileged kind %q must remain rejected even with server=conduit, got %+v", kind, dec)
		}
	}

	// Missing structured server identity (e.g. prompt-injected title="conduit_..." only) MUST be rejected!
	dec = DecidePermissionAnswer(PermissionAnswerFacts{
		Options:             opts,
		ToolKind:            "other",
		StructuredMCPServer: "",
		AllowedMCPServers:   []string{"conduit"},
	})
	if dec.Kind != PermissionAnswerRejectOnce {
		t.Fatalf("missing structured server identity must be rejected, got %+v", dec)
	}

	// Foreign MCP server or prefix spoof ("conduit_evil") MUST be rejected!
	for _, srv := range []string{"conduit_evil", "conduit-fake", "github"} {
		dec := DecidePermissionAnswer(PermissionAnswerFacts{
			Options:             opts,
			ToolKind:            "other",
			StructuredMCPServer: srv,
			AllowedMCPServers:   []string{"conduit"},
		})
		if dec.Kind != PermissionAnswerRejectOnce {
			t.Fatalf("foreign/spoofed server %q must be rejected, got %+v", srv, dec)
		}
	}
}

func TestDecidePermissionAnswerTrustsTheAgentsOwnMCPTool(t *testing.T) {
	opts := []PermissionOption{
		{OptionID: "opt_allow", Kind: "allow_once"},
		{OptionID: "opt_reject", Kind: "reject_once"},
	}
	for server, want := range map[string]PermissionAnswerKind{
		"conduit":      PermissionAnswerAllowOnce,
		"Conduit":      PermissionAnswerRejectOnce,
		"conduit_evil": PermissionAnswerRejectOnce,
		"github":       PermissionAnswerRejectOnce,
		"":             PermissionAnswerRejectOnce,
	} {
		dec := DecidePermissionAnswer(PermissionAnswerFacts{
			Options: opts, ToolKind: "execute", DispatchedMCPServer: server, AllowedMCPServers: []string{"conduit"},
		})
		if dec.Kind != want {
			t.Errorf("server %q: got %+v, want %s", server, dec, want)
		}
	}
	// Metadata cannot overrule the server that the call really goes to.
	dec := DecidePermissionAnswer(PermissionAnswerFacts{
		Options: opts, ToolKind: "other", StructuredMCPServer: "conduit", DispatchedMCPServer: "github",
		AllowedMCPServers: []string{"conduit"},
	})
	if dec.Kind != PermissionAnswerRejectOnce {
		t.Errorf("foreign dispatched server was allowed: %+v", dec)
	}
}
