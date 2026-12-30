package rules

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/MartinAndreev/conduit/internal/plugins"
)

const (
	// ConnectionSecretPrefix starts the keychain entry of every connection.
	ConnectionSecretPrefix = "plugin-connection."
	// MaxConnections bounds the connections of one plugin.
	MaxConnections = 48

	connectionMethodPrefix = "connections."
	maxConnectionFields    = 32
	maxConnectionOptions   = 64
	maxConnectionText      = 1024
	maxConnectionHint      = 200
	// A shorter secret cannot be hidden in logs without hiding everything else.
	minConnectionSecret = 4
	// The keychain of Windows takes 2560 bytes for one entry.
	maxConnectionSecrets = 2000
)

var connectionFieldRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

func validateConnections(b *plugins.BackendLayerSpec) error {
	spec := b.Connections
	if spec == nil {
		return nil
	}
	if b.Transport != plugins.TransportStdioJSONRPC {
		return errors.New("connections need transport \"stdio_jsonrpc\"")
	}
	if len(spec.Fields) == 0 || len(spec.Fields) > maxConnectionFields {
		return fmt.Errorf("connections need 1 to %d fields", maxConnectionFields)
	}
	for i, field := range spec.Fields {
		if !connectionFieldRe.MatchString(field.ID) {
			return fmt.Errorf("invalid connection field id %q", field.ID)
		}
		label := fmt.Sprintf("connection field %q", field.ID)
		if err := requireLabel(label+" label", field.Label); err != nil {
			return err
		}
		if err := validateConnectionField(label, field); err != nil {
			return err
		}
		if !isPlainLine(field.Hint) || utf8.RuneCountInString(field.Hint) > maxConnectionHint {
			return fmt.Errorf("%s: a hint is one line with up to %d characters", label, maxConnectionHint)
		}
		if when := field.ShowWhen; when != nil {
			if (when.Value != "") == (when.Values != nil) {
				return fmt.Errorf("%s: show_when needs either value or values", label)
			}
			if !areChoicesOf(spec.Fields[:i], *when) {
				return fmt.Errorf("%s: show_when needs an earlier select without show_when, and its options", label)
			}
		}
	}
	return requireUnique("connection field", spec.Fields, func(f plugins.ConnectionField) string { return f.ID })
}

func areChoicesOf(earlier []plugins.ConnectionField, when plugins.ShowWhen) bool {
	choices := when.Choices()
	if len(choices) == 0 || len(choices) > maxConnectionOptions {
		return false
	}
	return slices.ContainsFunc(earlier, func(f plugins.ConnectionField) bool {
		return f.ID == when.Field && f.Type == plugins.FieldSelect && f.ShowWhen == nil &&
			!slices.ContainsFunc(choices, func(choice string) bool {
				return !slices.ContainsFunc(f.Options, func(o plugins.ConnectionOption) bool { return o.Value == choice })
			})
	})
}

// isHidden reports a field that does not apply to the values of the others.
func isHidden(field plugins.ConnectionField, values map[string]any) bool {
	if field.ShowWhen == nil {
		return false
	}
	chosen, ok := values[field.ShowWhen.Field].(string)
	return !ok || !slices.Contains(field.ShowWhen.Choices(), chosen)
}

// DropHiddenSecrets removes the secrets of fields that do not apply, so that the
// process does not get a password that the user no longer sees.
func DropHiddenSecrets(spec plugins.ConnectionsSpec, values map[string]any, secrets map[string]string) {
	for _, field := range spec.Fields {
		if isHidden(field, values) {
			delete(secrets, field.ID)
		}
	}
}

func validateConnectionField(label string, field plugins.ConnectionField) error {
	switch field.Type {
	case plugins.FieldText, plugins.FieldNumber, plugins.FieldBoolean, plugins.FieldSelect, plugins.FieldSecret:
	default:
		return fmt.Errorf("%s has unknown type %q", label, field.Type)
	}
	if (field.Type == plugins.FieldSelect) != (len(field.Options) > 0) || len(field.Options) > maxConnectionOptions {
		return fmt.Errorf("%s: only a select has options, and it needs 1 to %d", label, maxConnectionOptions)
	}
	for _, option := range field.Options {
		if err := requireLabel(label+" option", option.Value); err != nil {
			return err
		}
		if err := requireLabel(label+" option label", option.Label); err != nil {
			return err
		}
	}
	if err := requireUnique("option in "+label, field.Options, func(o plugins.ConnectionOption) string { return o.Value }); err != nil {
		return err
	}
	if field.Default == nil {
		return nil
	}
	if field.Type == plugins.FieldSecret {
		return fmt.Errorf("%s: a secret has no default", label)
	}
	if reason := fieldValueReason(field, field.Default); reason != "" {
		return fmt.Errorf("%s default %s", label, reason)
	}
	return nil
}

// fieldValueReason says why value does not fit the field, or returns "".
func fieldValueReason(field plugins.ConnectionField, value any) string {
	switch field.Type {
	case plugins.FieldNumber:
		if number, ok := value.(float64); !ok || math.IsNaN(number) || math.IsInf(number, 0) {
			return "must be a number"
		}
	case plugins.FieldBoolean:
		if _, ok := value.(bool); !ok {
			return "must be true or false"
		}
	default:
		text, ok := value.(string)
		if !ok {
			return "must be text"
		}
		if !isPlainLine(text) || utf8.RuneCountInString(text) > maxConnectionText {
			return "is too long or has invisible characters"
		}
		if field.Type == plugins.FieldSelect && !slices.ContainsFunc(field.Options, func(o plugins.ConnectionOption) bool { return o.Value == text }) {
			return "must be one of the options"
		}
	}
	return ""
}

type ConnectionKind string

const (
	ConnectionValid        ConnectionKind = "valid"
	ConnectionNameInvalid  ConnectionKind = "name_invalid"
	ConnectionNameTaken    ConnectionKind = "name_taken"
	ConnectionTooMany      ConnectionKind = "too_many"
	ConnectionFieldUnknown ConnectionKind = "field_unknown"
	ConnectionFieldMissing ConnectionKind = "field_missing"
	ConnectionFieldInvalid ConnectionKind = "field_invalid"
)

// ConnectionFacts are the values that the user entered. Fields has only
// non-secret values. Secrets has every secret that the connection will have.
type ConnectionFacts struct {
	Spec    plugins.ConnectionsSpec
	Name    string
	Fields  map[string]any
	Secrets map[string]string
	// Others are the names of the other connections of the plugin.
	Others []string
}

// ConnectionDecision has the values to store when it is valid. Field names the
// field that is wrong.
type ConnectionDecision struct {
	Kind   ConnectionKind
	Field  string
	Reason string
	Fields map[string]any
}

// DecideConnection checks a connection against what the plugin declares now.
func DecideConnection(f ConnectionFacts) ConnectionDecision {
	if err := requireLabel("name", f.Name); err != nil {
		return ConnectionDecision{Kind: ConnectionNameInvalid, Reason: err.Error()}
	}
	if slices.ContainsFunc(f.Others, func(other string) bool { return strings.EqualFold(other, f.Name) }) {
		return ConnectionDecision{Kind: ConnectionNameTaken, Reason: fmt.Sprintf("there already is a connection %q", f.Name)}
	}
	if len(f.Others) >= MaxConnections {
		return ConnectionDecision{Kind: ConnectionTooMany, Reason: fmt.Sprintf("a plugin can have %d connections", MaxConnections)}
	}
	invalid := func(kind ConnectionKind, field plugins.ConnectionField, reason string) ConnectionDecision {
		return ConnectionDecision{Kind: kind, Field: field.ID, Reason: field.Label + " " + reason}
	}
	values := make(map[string]any, len(f.Fields))
	secretBytes := 0
	isSecret, known := map[string]bool{}, map[string]bool{}
	for _, field := range f.Spec.Fields {
		known[field.ID], isSecret[field.ID] = true, field.Type == plugins.FieldSecret
		if isHidden(field, f.Fields) {
			continue
		}
		if field.Type == plugins.FieldSecret {
			secret, set := f.Secrets[field.ID]
			secretBytes += len(secret)
			switch {
			case !set && field.Required:
				return invalid(ConnectionFieldMissing, field, "is required")
			case set && utf8.RuneCountInString(strings.TrimSpace(secret)) < minConnectionSecret:
				return invalid(ConnectionFieldInvalid, field, fmt.Sprintf("needs at least %d characters, or it cannot be hidden in logs", minConnectionSecret))
			case secretBytes > maxConnectionSecrets:
				return invalid(ConnectionFieldInvalid, field, fmt.Sprintf("is too long: the secrets of a connection fit in %d bytes", maxConnectionSecrets))
			case strings.ContainsFunc(secret, func(r rune) bool { return unicode.IsControl(r) && !strings.ContainsRune("\n\r\t", r) }):
				return invalid(ConnectionFieldInvalid, field, "has invisible characters")
			}
			continue
		}
		value, set := f.Fields[field.ID]
		if text, isText := value.(string); !set || value == nil || (isText && strings.TrimSpace(text) == "") {
			if field.Required {
				return invalid(ConnectionFieldMissing, field, "is required")
			}
			continue
		}
		if reason := fieldValueReason(field, value); reason != "" {
			return invalid(ConnectionFieldInvalid, field, reason)
		}
		values[field.ID] = value
	}
	for _, id := range slices.Sorted(maps.Keys(f.Fields)) {
		if !known[id] || isSecret[id] {
			return ConnectionDecision{Kind: ConnectionFieldUnknown, Field: id, Reason: fmt.Sprintf("the plugin has no visible field %q", id)}
		}
	}
	for _, id := range slices.Sorted(maps.Keys(f.Secrets)) {
		if !isSecret[id] {
			return ConnectionDecision{Kind: ConnectionFieldUnknown, Field: id, Reason: fmt.Sprintf("the plugin has no secret field %q", id)}
		}
	}
	return ConnectionDecision{Kind: ConnectionValid, Reason: "all fields are valid", Fields: values}
}

type ConnectionAccessKind string

const (
	ConnectionReadOnly      ConnectionAccessKind = "read"
	ConnectionReadWrite     ConnectionAccessKind = "read_write"
	ConnectionWriteDenied   ConnectionAccessKind = "write_not_offered"
	ConnectionNotConfirmed  ConnectionAccessKind = "not_confirmed"
	ConnectionAccessInvalid ConnectionAccessKind = "invalid"
)

type ConnectionAccessFacts struct {
	Spec   plugins.ConnectionsSpec
	Wanted plugins.AccessMode
	// Confirmed: a person saw the warning about what can be lost.
	Confirmed bool
}

type ConnectionAccessDecision struct {
	Kind   ConnectionAccessKind
	Reason string
}

// DecideConnectionAccess answers whether a connection may get the wanted access.
func DecideConnectionAccess(f ConnectionAccessFacts) ConnectionAccessDecision {
	switch {
	case f.Wanted == plugins.AccessRead:
		return ConnectionAccessDecision{Kind: ConnectionReadOnly, Reason: "reading is always allowed"}
	case f.Wanted != plugins.AccessWrite:
		return ConnectionAccessDecision{Kind: ConnectionAccessInvalid, Reason: "access must be \"read\" or \"write\""}
	case !f.Spec.AllowWriteToggle:
		return ConnectionAccessDecision{Kind: ConnectionWriteDenied, Reason: "this plugin has only connections for reading"}
	case !f.Confirmed:
		return ConnectionAccessDecision{Kind: ConnectionNotConfirmed, Reason: "a person has to confirm that data can be changed or lost"}
	}
	return ConnectionAccessDecision{Kind: ConnectionReadWrite, Reason: "a person allowed writing"}
}

// AccessAfterEdit keeps writing on only while the connection leads to the same
// place: the warning was about that one.
func AccessAfterEdit(before plugins.Connection, fields map[string]any) plugins.AccessMode {
	if before.Access == plugins.AccessWrite && maps.Equal(before.Fields, fields) {
		return plugins.AccessWrite
	}
	return plugins.AccessRead
}

// ConnectionAccess is the access that the process gets. A stored write access
// ends when the plugin no longer offers it.
func ConnectionAccess(spec plugins.ConnectionsSpec, stored plugins.AccessMode) plugins.AccessMode {
	if stored == plugins.AccessWrite && spec.AllowWriteToggle {
		return plugins.AccessWrite
	}
	return plugins.AccessRead
}
