package plugins

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	domain "github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/plugins/rules"
	"github.com/MartinAndreev/conduit/internal/pluginsinfra"
)

const maxParamsBytes = 4 << 20

// CallBackend runs a method that the manifest of an enabled and approved plugin
// declares, for a panel of the plugin. For an MCP server the method is a tool,
// and the answer is its tool result. The call ends with ctx or after the timeout
// of the method. Every error is a *domain.CallError.
func (s *Service) CallBackend(ctx context.Context, pluginID, method string, params json.RawMessage) (json.RawMessage, error) {
	if len(params) > maxParamsBytes || (len(params) > 0 && !json.Valid(params)) {
		return nil, &domain.CallError{Code: domain.CallInvalidParams, Message: "the parameters are too large or not valid JSON"}
	}
	var answer json.RawMessage
	err := s.withProcess(ctx, pluginID, func(host *pluginsinfra.ProcessHost, manifest domain.Manifest) error {
		if err := checkDeclared(manifest, method, host.ServerTools()); err != nil {
			return err
		}
		var err error
		answer, err = host.CallDeclared(ctx, method, params)
		return err
	})
	return answer, err
}

func (s *Service) callable(pluginID string) (*pluginsinfra.ProcessHost, domain.Manifest, error) {
	var host *pluginsinfra.ProcessHost
	var manifest domain.Manifest
	_, err := s.find(pluginID)
	if err == nil {
		err = lockscope.WithMutexLock(&s.mu, func() error {
			mp, ok := s.plugins[pluginID]
			if !ok {
				return fmt.Errorf("%w: %s", ErrPluginNotFound, pluginID)
			}
			if _, err := s.startableLocked(pluginID, mp.host); err != nil {
				return err
			}
			host, manifest = mp.host, mp.discovered.Manifest
			return nil
		})
	}
	if err != nil {
		return nil, domain.Manifest{}, &domain.CallError{Code: domain.CallUnavailable, Message: err.Error(), Cause: err}
	}
	return host, manifest, nil
}

func checkDeclared(m domain.Manifest, method string, fromServer []domain.ServerTool) error {
	refuse := func(reason string) error {
		return &domain.CallError{Code: domain.CallMethodNotDeclared, Message: fmt.Sprintf("plugin %s: method %q %s", m.ID, method, reason)}
	}
	if m.Backend == nil {
		return refuse("is not declared")
	}
	i := slices.IndexFunc(m.Backend.Methods, func(declared domain.MethodSpec) bool { return declared.Name == method })
	if i < 0 {
		return refuse("is not declared")
	}
	if m.Backend.Transport != domain.TransportMCPStdio || m.Backend.Methods[i].Access == domain.AccessWrite {
		return nil
	}
	// The human approved a method that reads. The server may say otherwise.
	for _, tool := range fromServer {
		if tool.Name == method && tool.Access != domain.AccessRead {
			return refuse("is declared for reading, but the tool of the server counts as writing; see \"conduit plugin docs process\"")
		}
	}
	return nil
}

func agentToolsLocked(mp *managedPlugin) []domain.AgentTool {
	if !mp.enabled || !mp.decision.MayRun() || !mp.host.HasOutOfProcessRuntime() {
		return nil
	}
	if !offersTools(mp) {
		return nil
	}
	return rules.AgentToolsOf(mp.discovered.Manifest, mp.host.ServerTools())
}

// AgentTools returns the tools of all plugins that run or start on demand. It never waits.
func (s *Service) AgentTools() []domain.AgentTool {
	var tools []domain.AgentTool
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		for id, mp := range s.plugins {
			names := map[string]string{}
			for _, connection := range s.records[id].Connections {
				names[connection.ID] = connection.Name
			}
			for _, tool := range agentToolsLocked(mp) {
				tool.Connections = names
				tools = append(tools, tool)
			}
		}
		return nil
	})
	return rules.SelectAgentTools(tools)
}

// CallAgentTool runs a tool of a plugin for an agent.
func (s *Service) CallAgentTool(ctx context.Context, call domain.AgentToolCall) (domain.AgentToolAnswer, error) {
	tools := s.AgentTools()
	i := slices.IndexFunc(tools, func(tool domain.AgentTool) bool { return tool.Name == call.Name })
	if i < 0 {
		return domain.AgentToolAnswer{}, &domain.CallError{Code: domain.CallUnavailable, Message: fmt.Sprintf("the plugin of %s is not running", call.Name), Cause: domain.ErrPluginNotRunning}
	}
	tool := tools[i]
	if tool.Access != domain.AccessRead && call.Access != domain.AccessWrite {
		return domain.AgentToolAnswer{}, &domain.CallError{Code: domain.CallUnavailable, Message: tool.Name + " now changes data and needs an approval"}
	}
	var answer domain.AgentToolAnswer
	err := s.withProcess(ctx, tool.PluginID, func(host *pluginsinfra.ProcessHost, manifest domain.Manifest) error {
		target := tool.Tool
		for _, declared := range manifest.Contributes.Tools {
			if declared.Name != tool.Tool {
				continue
			}
			if declared.Access != tool.Access {
				return &domain.CallError{Code: domain.CallUnavailable, Message: tool.Name + " has changed, ask again"}
			}
			target = declared.Method
		}
		var err error
		answer, err = host.CallTool(ctx, target, call.Arguments)
		return err
	})
	answer.PluginID, answer.Tool = tool.PluginID, tool.Tool
	return answer, err
}
