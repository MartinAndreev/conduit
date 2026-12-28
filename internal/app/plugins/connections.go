package plugins

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	credDomain "github.com/MartinAndreev/conduit/internal/credentials"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	domain "github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/plugins/rules"
	"github.com/MartinAndreev/conduit/internal/pluginsinfra"
)

// errMayBeSaved means that the file may still have a change that was taken back.
var errMayBeSaved = errors.New("the old connection could not be saved again")

var (
	// ErrNoConnections reports a plugin that does not declare connections.
	ErrNoConnections      = errors.New("plugin has no connections")
	ErrConnectionNotFound = errors.New("connection not found")
	// ErrConnectionChanged reports a connection that someone else changed meanwhile.
	ErrConnectionChanged = errors.New("the connection was changed meanwhile, try again")
)

// ConnectionError says which value of a connection is wrong.
type ConnectionError struct{ Decision rules.ConnectionDecision }

func (e *ConnectionError) Error() string { return e.Decision.Reason }

// ConnectionAccessError says why a connection did not get the wanted access.
type ConnectionAccessError struct {
	Decision rules.ConnectionAccessDecision
}

func (e *ConnectionAccessError) Error() string { return e.Decision.Reason }

// ConnectionInput is what a person entered. A secret that is left out keeps its
// value, an empty one is removed.
type ConnectionInput struct {
	Name    string
	Fields  map[string]any
	Secrets map[string]string
}

type connectionState struct {
	spec     domain.ConnectionsSpec
	current  domain.Connection
	others   []string
	host     *pluginsinfra.ProcessHost
	revision uint64
}

// connectionLocked returns what is needed to change a connection. id is empty
// for a new one. The fields are text of the plugin, so it needs the approval.
func (s *Service) connectionLocked(pluginID, id string) (connectionState, error) {
	mp, ok := s.plugins[pluginID]
	switch {
	case !ok:
		return connectionState{}, fmt.Errorf("%w: %s", ErrPluginNotFound, pluginID)
	case !mp.decision.MayRun():
		return connectionState{}, fmt.Errorf("%w: %s", ErrPluginUntrusted, pluginID)
	}
	backend := mp.discovered.Manifest.Backend
	if backend == nil || backend.Connections == nil {
		return connectionState{}, fmt.Errorf("%w: %s", ErrNoConnections, pluginID)
	}
	state := connectionState{spec: *backend.Connections, host: mp.host, revision: s.connectionRevision}
	found := id == ""
	for _, connection := range s.records[pluginID].Connections {
		if connection.ID == id {
			state.current, found = connection, true
			continue
		}
		state.others = append(state.others, connection.Name)
	}
	if !found {
		return connectionState{}, fmt.Errorf("%w: %s", ErrConnectionNotFound, id)
	}
	return state, nil
}

func (s *Service) connection(pluginID, id string) (connectionState, error) {
	if _, err := s.find(pluginID); err != nil {
		return connectionState{}, err
	}
	var state connectionState
	err := lockscope.WithMutexLock(&s.mu, func() error {
		var err error
		state, err = s.connectionLocked(pluginID, id)
		return err
	})
	return state, err
}

// Connections returns the connections of a plugin without their secrets.
func (s *Service) Connections(pluginID string) ([]domain.ConnectionView, error) {
	if _, err := s.find(pluginID); err != nil {
		return nil, err
	}
	var host *pluginsinfra.ProcessHost
	var spec domain.ConnectionsSpec
	var stored []domain.Connection
	if err := lockscope.WithMutexLock(&s.mu, func() error {
		mp, ok := s.plugins[pluginID]
		if !ok {
			return fmt.Errorf("%w: %s", ErrPluginNotFound, pluginID)
		}
		host, spec = mp.host, connectionsSpec(mp.discovered.Manifest)
		stored = slices.Clone(s.records[pluginID].Connections)
		return nil
	}); err != nil {
		return nil, err
	}
	out := make([]domain.ConnectionView, 0, len(stored))
	for _, connection := range stored {
		out = append(out, connectionView(host, spec, connection))
	}
	return out, nil
}

func connectionsSpec(m domain.Manifest) domain.ConnectionsSpec {
	if m.Backend == nil || m.Backend.Connections == nil {
		return domain.ConnectionsSpec{}
	}
	return *m.Backend.Connections
}

func writableConnections(m domain.Manifest, stored []domain.Connection) []string {
	var names []string
	for _, connection := range stored {
		if rules.ConnectionAccess(connectionsSpec(m), connection.Access) == domain.AccessWrite {
			names = append(names, connection.Name)
		}
	}
	return names
}

func connectionView(host *pluginsinfra.ProcessHost, spec domain.ConnectionsSpec, connection domain.Connection) domain.ConnectionView {
	view := domain.ConnectionView{Connection: connection}
	view.SecretRef = ""
	view.Access = rules.ConnectionAccess(spec, connection.Access)
	view.State, view.Error = host.ConnectionStatus(connection.ID)
	return view
}

// CreateConnection stores a new connection. It can only read.
func (s *Service) CreateConnection(ctx context.Context, pluginID string, in ConnectionInput) (domain.ConnectionView, error) {
	return s.putConnection(ctx, pluginID, "", in)
}

// UpdateConnection changes a connection. Writing goes off when it leads to
// another place than before.
func (s *Service) UpdateConnection(ctx context.Context, pluginID, id string, in ConnectionInput) (domain.ConnectionView, error) {
	if id == "" {
		return domain.ConnectionView{}, fmt.Errorf("%w: %q", ErrConnectionNotFound, id)
	}
	return s.putConnection(ctx, pluginID, id, in)
}

func (s *Service) putConnection(ctx context.Context, pluginID, id string, in ConnectionInput) (domain.ConnectionView, error) {
	state, err := s.connection(pluginID, id)
	if err != nil {
		return domain.ConnectionView{}, err
	}
	before, err := s.connectionSecrets(ctx, state.current)
	if err != nil && !errors.Is(err, credDomain.ErrNotFound) {
		return domain.ConnectionView{}, err
	}
	secrets := mergeSecrets(state.spec, before, in.Secrets)
	rules.DropHiddenSecrets(state.spec, in.Fields, secrets)
	decision := rules.DecideConnection(rules.ConnectionFacts{
		Spec: state.spec, Name: in.Name, Fields: in.Fields, Secrets: secrets, Others: state.others,
	})
	if decision.Kind != rules.ConnectionValid {
		return domain.ConnectionView{}, &ConnectionError{Decision: decision}
	}

	next := state.current
	next.Name, next.Fields = in.Name, decision.Fields
	next.SecretFields = slices.Sorted(maps.Keys(secrets))
	next.UpdatedAt = s.now()
	next.Access = rules.AccessAfterEdit(state.current, decision.Fields)
	if id == "" {
		next.ID, next.CreatedAt = randomID(), next.UpdatedAt
	}
	if len(secrets) == 0 || !maps.Equal(secrets, before) {
		if next.SecretRef, err = s.storeConnectionSecrets(ctx, secrets); err != nil {
			return domain.ConnectionView{}, err
		}
	}
	host, err := s.commitConnection(ctx, pluginID, id, state.current, &next)
	obsolete := state.current
	if err != nil {
		obsolete = next
	}
	if next.SecretRef != state.current.SecretRef && !errors.Is(err, errMayBeSaved) {
		// A leftover entry is only a warning: the connection itself is as it should be.
		_ = s.forgetSecrets(ctx, pluginID, []domain.Connection{obsolete})
	}
	if err != nil {
		return domain.ConnectionView{}, err
	}
	s.emit("plugin.updated", pluginID, "connections")
	return connectionView(host, state.spec, next), nil
}

// mergeSecrets applies what the user entered to the stored secrets. Secrets of
// fields that a new version of the plugin dropped go away.
func mergeSecrets(spec domain.ConnectionsSpec, stored, entered map[string]string) map[string]string {
	out := map[string]string{}
	for _, field := range spec.Fields {
		if value, ok := stored[field.ID]; ok && field.Type == domain.FieldSecret {
			out[field.ID] = value
		}
	}
	for id, value := range entered {
		out[id] = value
		if value == "" {
			delete(out, id)
		}
	}
	return out
}

// commitConnection replaces before with next, saves it and tells the process.
// Without next the connection goes away, without id it is a new one.
func (s *Service) commitConnection(ctx context.Context, pluginID, id string, before domain.Connection, next *domain.Connection) (*pluginsinfra.ProcessHost, error) {
	var state connectionState
	if err := lockscope.WithMutexLock(&s.connectionsMu, func() error {
		var err error
		state, err = s.saveConnection(pluginID, id, before, next)
		return err
	}); err != nil {
		return nil, err
	}
	change := pluginsinfra.ConnectionChange{OpenConnection: domain.OpenConnection{ID: id}, Removed: true}
	if next != nil {
		change = s.connectionChange(context.WithoutCancel(ctx), state.spec, *next)
	}
	change.Revision = state.revision
	state.host.ApplyConnection(change)
	return state.host, nil
}

// saveConnection changes the record and the file, or neither. connectionsMu is held.
func (s *Service) saveConnection(pluginID, id string, before domain.Connection, next *domain.Connection) (connectionState, error) {
	var state connectionState
	var previous []domain.Connection
	err := lockscope.WithMutexLock(&s.mu, func() error {
		var err error
		if state, err = s.connectionLocked(pluginID, id); err != nil {
			return err
		}
		if !reflect.DeepEqual(state.current, before) {
			return ErrConnectionChanged
		}
		if next != nil && (len(state.others) >= rules.MaxConnections ||
			slices.ContainsFunc(state.others, func(name string) bool { return strings.EqualFold(name, next.Name) })) {
			return ErrConnectionChanged
		}
		record := s.records[pluginID]
		previous = record.Connections
		record.Connections = slices.Clone(previous)
		i := slices.IndexFunc(previous, func(c domain.Connection) bool { return id != "" && c.ID == id })
		switch {
		case next == nil:
			record.Connections = slices.Delete(record.Connections, i, i+1)
		case i < 0:
			record.Connections = append(record.Connections, *next)
		default:
			record.Connections[i] = *next
		}
		s.records[pluginID] = record
		s.connectionRevision++
		state.revision = s.connectionRevision
		return nil
	})
	if err != nil {
		return state, err
	}
	err = s.saveState()
	if err == nil {
		return state, nil
	}
	var saved bool
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		// Only a change of a connection grows the revision, and only one runs at a
		// time. The plugin itself may have been removed meanwhile.
		if record, ok := s.records[pluginID]; ok && s.connectionRevision == state.revision {
			record.Connections = previous
			s.records[pluginID] = record
		}
		// Something else may have saved the state between the change and here.
		saved = s.savedRevision >= state.revision
		s.connectionRevision++
		return nil
	})
	if saved && s.saveState() != nil {
		_ = lockscope.WithMutexLock(&s.mu, func() error { s.unsaved = true; return nil })
		err = errors.Join(err, errMayBeSaved)
	}
	return state, err
}

// connectionChange prepares a stored connection for the process.
func (s *Service) connectionChange(ctx context.Context, spec domain.ConnectionsSpec, stored domain.Connection) pluginsinfra.ConnectionChange {
	change := pluginsinfra.ConnectionChange{OpenConnection: domain.OpenConnection{
		ID: stored.ID, Name: stored.Name, Access: rules.ConnectionAccess(spec, stored.Access),
	}}
	secrets, err := s.connectionSecrets(ctx, stored)
	if err != nil {
		change.Problem = "its secrets could not be read from the keychain: " + err.Error()
		return change
	}
	// The plugin may ask for other fields than when the user filled them in.
	decision := rules.DecideConnection(rules.ConnectionFacts{Spec: spec, Name: stored.Name, Fields: stored.Fields, Secrets: secrets})
	if decision.Kind != rules.ConnectionValid && decision.Kind != rules.ConnectionFieldUnknown {
		change.Problem = "it has to be edited: " + decision.Reason
		return change
	}
	change.Fields = map[string]any{}
	for _, field := range spec.Fields {
		if value, ok := stored.Fields[field.ID]; ok && field.Type != domain.FieldSecret {
			change.Fields[field.ID] = value
		}
		if secret, ok := secrets[field.ID]; ok && field.Type == domain.FieldSecret {
			change.Fields[field.ID] = secret
			change.Secrets = append(change.Secrets, secret)
		}
	}
	return change
}

// loadConnections gives all connections to a process that just started.
func (s *Service) loadConnections(ctx context.Context, pluginID string, apply func(pluginsinfra.ConnectionChange)) {
	var spec *domain.ConnectionsSpec
	var stored []domain.Connection
	var revision uint64
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if mp, ok := s.plugins[pluginID]; ok && mp.discovered.Manifest.Backend != nil {
			spec = mp.discovered.Manifest.Backend.Connections
		}
		stored, revision = slices.Clone(s.records[pluginID].Connections), s.connectionRevision
		return nil
	})
	if spec == nil {
		return
	}
	for _, connection := range stored {
		change := s.connectionChange(ctx, *spec, connection)
		change.Revision = revision
		apply(change)
	}
}

func (s *Service) connectionSecrets(ctx context.Context, connection domain.Connection) (map[string]string, error) {
	if connection.SecretRef == "" {
		return nil, nil
	}
	raw, err := s.creds.Hidden(ctx, connection.SecretRef)
	if err != nil {
		return nil, err
	}
	var secrets map[string]string
	if json.Unmarshal([]byte(raw), &secrets) != nil {
		return nil, errors.New("the keychain entry is damaged")
	}
	return secrets, nil
}

// keychainTimeout is enough for a person to unlock the keychain.
const keychainTimeout = 2 * time.Minute

// storeConnectionSecrets writes a new keychain entry and returns its name, so a
// connection never has the secrets of a change that did not happen.
func (s *Service) storeConnectionSecrets(ctx context.Context, secrets map[string]string) (string, error) {
	if len(secrets) == 0 {
		return "", nil
	}
	raw, err := json.Marshal(secrets)
	if err != nil {
		return "", err
	}
	ref := rules.ConnectionSecretPrefix + randomID()
	ctx, cancel := context.WithTimeout(ctx, keychainTimeout)
	defer cancel()
	err = s.creds.SetHidden(ctx, ref, string(raw))
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		err = fmt.Errorf("the keychain of the system did not answer; look for its window and try again: %w", ctx.Err())
	}
	return ref, err
}

func randomID() string {
	var raw [8]byte
	_, _ = rand.Read(raw[:])
	return hex.EncodeToString(raw[:])
}

// SetConnectionAccess turns writing on or off. confirmed means that a person saw
// the warning about what can be lost.
func (s *Service) SetConnectionAccess(ctx context.Context, pluginID, id string, access domain.AccessMode, confirmed bool) (domain.ConnectionView, error) {
	state, err := s.connection(pluginID, id)
	if err != nil {
		return domain.ConnectionView{}, err
	}
	if id == "" {
		return domain.ConnectionView{}, fmt.Errorf("%w: %q", ErrConnectionNotFound, id)
	}
	decision := rules.DecideConnectionAccess(rules.ConnectionAccessFacts{Spec: state.spec, Wanted: access, Confirmed: confirmed})
	if decision.Kind != rules.ConnectionReadOnly && decision.Kind != rules.ConnectionReadWrite {
		return domain.ConnectionView{}, &ConnectionAccessError{Decision: decision}
	}
	next := state.current
	next.Access, next.UpdatedAt = access, s.now()
	host, err := s.commitConnection(ctx, pluginID, id, state.current, &next)
	if err != nil {
		return domain.ConnectionView{}, err
	}
	s.emit("plugin.updated", pluginID, "connections")
	return connectionView(host, state.spec, next), nil
}

// DeleteConnection closes a connection and forgets it with its secrets.
func (s *Service) DeleteConnection(ctx context.Context, pluginID, id string) error {
	state, err := s.connection(pluginID, id)
	if err != nil {
		return err
	}
	if id == "" {
		return fmt.Errorf("%w: %q", ErrConnectionNotFound, id)
	}
	if _, err := s.commitConnection(ctx, pluginID, id, state.current, nil); err != nil {
		return err
	}
	s.emit("plugin.updated", pluginID, "connections")
	return s.forgetSecrets(ctx, pluginID, []domain.Connection{state.current})
}

func (s *Service) forgetSecrets(ctx context.Context, pluginID string, connections []domain.Connection) error {
	var errs []error
	for _, connection := range connections {
		if connection.SecretRef == "" {
			continue
		}
		if err := s.creds.DeleteHidden(context.WithoutCancel(ctx), connection.SecretRef); err != nil {
			err = fmt.Errorf("the secret of connection %q of plugin %s is still in the keychain as %q: %w", connection.Name, pluginID, connection.SecretRef, err)
			s.warn(err.Error())
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (s *Service) warn(text string) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.warnings = append(s.warnings, text)
		return nil
	})
}
