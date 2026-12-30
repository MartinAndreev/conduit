package plugins

import (
	"encoding/json"
	"errors"
	"time"
)

type ConnectionFieldType string

const (
	FieldText    ConnectionFieldType = "text"
	FieldNumber  ConnectionFieldType = "number"
	FieldBoolean ConnectionFieldType = "boolean"
	FieldSelect  ConnectionFieldType = "select"
	FieldSecret  ConnectionFieldType = "secret"
)

// ConnectionOption is a choice of a select field. A plain string in the
// manifest is both the value and the label.
type ConnectionOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

func (o *ConnectionOption) UnmarshalJSON(raw []byte) error {
	if json.Unmarshal(raw, &o.Value) == nil {
		o.Label = o.Value
		return nil
	}
	type plain ConnectionOption
	if err := json.Unmarshal(raw, (*plain)(o)); err != nil {
		return errors.New("an option is a string or an object with value and label")
	}
	if o.Label == "" {
		o.Label = o.Value
	}
	return nil
}

// ConnectionField is one setting that the user fills in for each connection.
type ConnectionField struct {
	ID       string              `json:"id"`
	Label    string              `json:"label"`
	Type     ConnectionFieldType `json:"type"`
	Required bool                `json:"required,omitempty"`
	Options  []ConnectionOption  `json:"options,omitempty"`
	Default  any                 `json:"default,omitempty"`
	// Hint is a short text below the field.
	Hint string `json:"hint,omitempty"`
	// ShowWhen hides the field, and leaves it out, until another one has a value.
	ShowWhen *ShowWhen `json:"show_when,omitempty"`
}

// ShowWhen names one choice of a select field in Value, or several in Values.
type ShowWhen struct {
	Field  string   `json:"field"`
	Value  string   `json:"value,omitempty"`
	Values []string `json:"values,omitempty"`
}

// Choices are the values of the other field for which this one is shown.
func (w ShowWhen) Choices() []string {
	if w.Values != nil {
		return w.Values
	}
	return []string{w.Value}
}

// ConnectionsSpec lets the user make named connections for the plugin.
type ConnectionsSpec struct {
	Fields           []ConnectionField `json:"fields"`
	AllowWriteToggle bool              `json:"allow_write_toggle,omitempty"`
}

// Connection is what Conduit stores in its state file. Secrets are only in the
// OS keychain; SecretFields names the ones that are set.
type Connection struct {
	ID           string         `json:"id"`
	Name         string         `json:"name"`
	Fields       map[string]any `json:"fields,omitempty"`
	SecretFields []string       `json:"secret_fields,omitempty"`
	// SecretRef is the name of its keychain entry.
	SecretRef string     `json:"secret_ref,omitempty"`
	Access    AccessMode `json:"access"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

type ConnectionState string

const (
	// ConnectionClosed: the process does not run, so it has no connections.
	ConnectionClosed  ConnectionState = "closed"
	ConnectionOpening ConnectionState = "opening"
	ConnectionOpen    ConnectionState = "open"
	ConnectionFailed  ConnectionState = "failed"
)

// ConnectionView is a connection with its state in the running process.
type ConnectionView struct {
	Connection
	State ConnectionState `json:"state"`
	Error string          `json:"error,omitempty"`
}

// OpenConnection is the only message that carries secrets to a plugin process.
type OpenConnection struct {
	ID     string         `json:"id"`
	Name   string         `json:"name"`
	Fields map[string]any `json:"fields"`
	Access AccessMode     `json:"access"`
	// Secrets repeats the secret values, to hide them in everything that comes back.
	Secrets []string `json:"-"`
}
