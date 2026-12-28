package tui

import (
	"context"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	domaindaemon "github.com/MartinAndreev/conduit/internal/daemon"
	daemonclient "github.com/MartinAndreev/conduit/internal/daemon/client"
)

type wsState string

const (
	wsStateConnecting   wsState = "connecting"
	wsStateConnected    wsState = "connected"
	wsStateReconnecting wsState = "reconnecting"
	wsStateDisconnected wsState = "disconnected"
)

type wsConnectedMsg struct {
	stream EventStreamPort
}

type wsEnvelopeMsg struct {
	stream   EventStreamPort
	envelope domaindaemon.Envelope
}

type wsErrorMsg struct {
	err error
}

type wsReconnectTickMsg struct{}

func connectEventStreamCmd(ctx context.Context, backend WorkbenchBackend, afterCursor uint64, instanceID domaindaemon.InstanceID) tea.Cmd {
	return func() tea.Msg {
		if backend == nil {
			return wsErrorMsg{err: context.Canceled}
		}
		stream, err := backend.SubscribeEvents(ctx, daemonclient.SubscribeOptions{
			AfterCursor: afterCursor,
			InstanceID:  instanceID,
		})
		if err != nil {
			return wsErrorMsg{err: err}
		}
		return wsConnectedMsg{stream: stream}
	}
}

func readNextEnvelopeCmd(ctx context.Context, stream EventStreamPort) tea.Cmd {
	return func() tea.Msg {
		if stream == nil {
			return wsErrorMsg{err: context.Canceled}
		}
		env, err := stream.Next(ctx)
		if err != nil {
			return wsErrorMsg{err: err}
		}
		return wsEnvelopeMsg{stream: stream, envelope: env}
	}
}

func scheduleReconnectCmd(delay time.Duration) tea.Cmd {
	return tea.Tick(delay, func(time.Time) tea.Msg {
		return wsReconnectTickMsg{}
	})
}

// RefreshPlan is a pure deterministic decision describing which HTTP read
// models to refresh after receiving one daemon WebSocket envelope.
type RefreshPlan struct {
	FullResync     bool
	ReloadCatalog  bool
	ReloadThreads  bool
	ReloadChat     bool
	ReloadApproval bool
	ReloadTodos    bool
}

// DecideEventRefresh maps a daemon WebSocket envelope kind to the minimal HTTP
// snapshot refresh set (keeping the TUI strictly synchronized with Desktop GUI).
func DecideEventRefresh(kind string) RefreshPlan {
	switch {
	case kind == domaindaemon.KindStreamResyncRequired:
		return RefreshPlan{FullResync: true}
	case kind == domaindaemon.KindDaemonShuttingDown:
		return RefreshPlan{}
	case strings.HasPrefix(kind, "chat."):
		return RefreshPlan{ReloadChat: true}
	case strings.HasPrefix(kind, "approval.") || strings.HasPrefix(kind, "notification.") || strings.HasPrefix(kind, "assistant."):
		return RefreshPlan{ReloadApproval: true, ReloadChat: true}
	case strings.HasPrefix(kind, "thread.") || strings.HasPrefix(kind, "worktree.") || strings.HasPrefix(kind, "projects."):
		return RefreshPlan{ReloadCatalog: true, ReloadThreads: true, ReloadTodos: true}
	case strings.HasPrefix(kind, "workbench.") || strings.HasPrefix(kind, "pr.") || strings.HasPrefix(kind, "kanban."):
		return RefreshPlan{ReloadTodos: true}
	case strings.HasPrefix(kind, "bots."):
		return RefreshPlan{ReloadCatalog: true}
	default:
		return RefreshPlan{}
	}
}
