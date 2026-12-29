package pluginsinfra

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
)

// maxUnknownFields is enough to see what is wrong with a manifest.
const maxUnknownFields = 10

// unknownFields names the fields of a JSON text that Conduit does not read. They
// are not an error, so that a plugin for a newer Conduit still loads.
func unknownFields(raw []byte, target any) []string {
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return nil
	}
	var found []string
	collectUnknownFields(value, reflect.TypeOf(target), "", &found)
	return found[:min(len(found), maxUnknownFields)]
}

func collectUnknownFields(value any, target reflect.Type, path string, found *[]string) {
	for target.Kind() == reflect.Pointer {
		target = target.Elem()
	}
	switch value := value.(type) {
	case map[string]any:
		if target.Kind() != reflect.Struct {
			return
		}
		for _, name := range slices.Sorted(maps.Keys(value)) {
			field, known := fieldByJSONName(target, name)
			switch {
			case known:
				collectUnknownFields(value[name], field, path+name+".", found)
			case name != "$schema":
				*found = append(*found, path+name)
			}
		}
	case []any:
		// Raw JSON is a slice too, and its content belongs to the plugin.
		if target.Kind() != reflect.Slice || target.Elem().Kind() == reflect.Uint8 {
			return
		}
		for i, item := range value {
			collectUnknownFields(item, target.Elem(), fmt.Sprintf("%s[%d].", strings.TrimSuffix(path, "."), i), found)
		}
	}
}

// fieldByJSONName compares like encoding/json, which ignores the case.
func fieldByJSONName(target reflect.Type, name string) (reflect.Type, bool) {
	for i := range target.NumField() {
		field := target.Field(i)
		tag, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if tag != "-" && tag != "" && strings.EqualFold(tag, name) {
			return field.Type, true
		}
	}
	return nil, false
}
