package pluginsinfra

import (
	"context"
	"fmt"
	"time"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/plugins"
)

const (
	methodOpenConnection  = "connections.open"
	methodCloseConnection = "connections.close"

	openConnectionTimeout = 30 * time.Second
	// Reading a secret can wait for the user to unlock the keychain.
	loadConnectionsTimeout = 2 * time.Minute
)

// ConnectionLoader passes every connection of the plugin to apply.
type ConnectionLoader func(ctx context.Context, apply func(ConnectionChange))

// ConnectionChange is the wanted state of one connection in the process.
type ConnectionChange struct {
	plugins.OpenConnection
	// Revision orders the changes: an older one never replaces a newer one.
	Revision uint64
	Removed  bool
	// Problem is why the connection cannot be opened, e.g. a missing secret.
	Problem string
}

type hostConnection struct {
	revision uint64
	sent     bool
	state    plugins.ConnectionState
	problem  string
}

// ConnectionStatus returns the state of a connection in the running process.
func (h *ProcessHost) ConnectionStatus(id string) (plugins.ConnectionState, string) {
	state, problem := plugins.ConnectionClosed, ""
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		if known, ok := h.connections[id]; ok && h.conn != nil {
			state, problem = known.state, known.problem
		}
		return nil
	})
	return state, problem
}

// ApplyConnection opens, reopens or closes a connection in the running process.
// Without a process it does nothing: the next start loads all connections.
func (h *ProcessHost) ApplyConnection(change ConnectionChange) {
	var (
		conn        *rpcConn
		secrets     *redactor
		closing     *rpcCall
		opening     *rpcCall
		unreachable error
	)
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		known, exists := h.connections[change.ID]
		if h.conn == nil || (exists && change.Revision <= known.revision) {
			return nil
		}
		conn, secrets = h.conn, h.secrets
		secrets.add(change.Secrets...)
		next := &hostConnection{revision: change.Revision, state: plugins.ConnectionClosed}
		h.connections[change.ID] = next
		if exists && known.sent {
			closing, unreachable = conn.begin(methodCloseConnection, map[string]any{"id": change.ID})
		}
		switch {
		case change.Removed || unreachable != nil:
		case change.Problem != "":
			next.state, next.problem = plugins.ConnectionFailed, change.Problem
		default:
			next.state, next.sent = plugins.ConnectionOpening, true
			opening, unreachable = conn.begin(methodOpenConnection, change.OpenConnection)
		}
		return nil
	})
	if conn == nil {
		return
	}
	if closing != nil {
		go func() { _, _ = awaitConnection(conn, closing) }()
	}
	if unreachable != nil {
		// The process may still hold a connection that was taken away from it.
		h.abandon(conn, fmt.Errorf("connections could not be changed: %w", unreachable))
		return
	}
	if opening == nil {
		h.changed("connections")
		return
	}
	go func() {
		_, err := awaitConnection(conn, opening)
		h.finishOpen(change, secrets, err)
	}()
}

func awaitConnection(conn *rpcConn, call *rpcCall) (any, error) {
	ctx, cancel := context.WithTimeout(context.Background(), openConnectionTimeout)
	defer cancel()
	return conn.await(ctx, call)
}

func (h *ProcessHost) finishOpen(change ConnectionChange, secrets *redactor, err error) {
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		known, ok := h.connections[change.ID]
		if !ok || known.revision != change.Revision || h.secrets != secrets {
			return nil
		}
		known.state = plugins.ConnectionOpen
		if err != nil {
			known.state, known.problem = plugins.ConnectionFailed, secrets.err(err).Error()
		}
		return nil
	})
	h.changed("connections")
}

// openConnections sends all connections before the first call from outside.
func (h *ProcessHost) openConnections(conn *rpcConn) {
	defer conn.markReady()
	if h.loadConnections == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), loadConnectionsTimeout)
	defer cancel()
	go func() {
		select {
		case <-conn.done:
			cancel()
		case <-ctx.Done():
		}
	}()
	h.loadConnections(ctx, h.ApplyConnection)
}
