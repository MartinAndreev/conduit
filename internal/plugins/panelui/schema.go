// Package panelui describes the components that a plugin panel can use.
// components.json is the only list of them: the runtime, the types for authors
// and the interface are all checked against it.
package panelui

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
)

//go:embed components.json
var componentsJSON []byte

//go:embed icons.json
var iconsJSON []byte

type Limits struct {
	Nodes int `json:"nodes"`
	Depth int `json:"depth"`
	Bytes int `json:"bytes"`
}

type TypeKind string

const (
	TypeString  TypeKind = "string"
	TypeNumber  TypeKind = "number"
	TypeBoolean TypeKind = "boolean"
	TypeEnum    TypeKind = "enum"
	TypeHandler TypeKind = "handler"
	TypeNode    TypeKind = "node"
	TypeArray   TypeKind = "array"
	TypeObject  TypeKind = "object"
	TypeRecord  TypeKind = "record"
	TypeRef     TypeKind = "ref"
)

// Type is the type of a prop or of a value inside one.
type Type struct {
	Kind     TypeKind `json:"type"`
	Required bool     `json:"required"`
	// Nullable lets a value be null.
	Nullable bool `json:"nullable"`
	// MaxItems bounds a list or a record of data. Its items are not counted as
	// elements of the panel.
	MaxItems int             `json:"maxItems"`
	Enum     []any           `json:"-"`
	Args     []string        `json:"args"`
	Items    *Type           `json:"items"`
	Fields   map[string]Type `json:"fields"`
	Values   *Type           `json:"-"`
	Ref      string          `json:"ref"`
}

// UnmarshalJSON reads "values", which is a list for an enum and a type for a record.
func (t *Type) UnmarshalJSON(raw []byte) error {
	type plain Type
	var in struct {
		plain
		Values json.RawMessage `json:"values"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&in); err != nil {
		return err
	}
	*t = Type(in.plain)
	switch t.Kind {
	case TypeEnum:
		return json.Unmarshal(in.Values, &t.Enum)
	case TypeRecord:
		t.Values = &Type{}
		return json.Unmarshal(in.Values, t.Values)
	}
	return nil
}

type ChildrenKind string

const (
	ChildrenNone  ChildrenKind = "none"
	ChildrenText  ChildrenKind = "text"
	ChildrenNodes ChildrenKind = "nodes"
)

type Component struct {
	Children ChildrenKind    `json:"children"`
	Props    map[string]Type `json:"props"`
}

type Schema struct {
	Version    int                  `json:"version"`
	Limits     Limits               `json:"limits"`
	Types      map[string]Type      `json:"types"`
	Components map[string]Component `json:"components"`
}

var load = sync.OnceValue(func() Schema {
	var schema Schema
	if err := json.Unmarshal(componentsJSON, &schema); err != nil {
		panic(fmt.Sprintf("panelui: components.json: %v", err))
	}
	return schema
})

var icons = sync.OnceValue(func() []string {
	var names []string
	if err := json.Unmarshal(iconsJSON, &names); err != nil {
		panic(fmt.Sprintf("panelui: icons.json: %v", err))
	}
	return names
})

// Icons returns the names of the icons that a plugin can use.
func Icons() []string { return slices.Clone(icons()) }

// Load returns the schema. Callers must not change it.
func Load() Schema { return load() }

// JSON returns components.json.
func JSON() []byte { return bytes.Clone(componentsJSON) }
