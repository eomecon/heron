package config

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
)

// Dump returns every configuration field as "dotted.key: value" lines.
//
// It walks the structs reflectively and reads the yaml tags, so a field
// added to the config shows up here without touching this file. That matters
// because -print-config is how a user sees the merged result of layered
// config files plus overrides; a hand-written list silently drops fields and
// makes the config look authoritative when it is not.
//
// A value that spans lines is indented under its key so the output stays
// readable as a flat key/value listing.
func Dump(cfg Config) []string {
	var lines []string
	dumpStruct(reflect.ValueOf(cfg), "", &lines)
	return lines
}

// dumpStruct walks one struct level, appending "prefix.field: value" lines.
func dumpStruct(v reflect.Value, prefix string, lines *[]string) {
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		if field.PkgPath != "" {
			continue // unexported
		}
		name := field.Name
		tag := field.Tag.Get("yaml")
		if tag != "" {
			parts := strings.Split(tag, ",")
			if parts[0] == "-" {
				continue
			}
			if parts[0] != "" {
				name = parts[0]
			}
		}
		key := name
		if prefix != "" {
			key = prefix + "." + name
		}
		fv := v.Field(i)
		if fv.Kind() == reflect.Struct {
			dumpStruct(fv, key, lines)
			continue
		}
		value := formatValue(fv)
		if !strings.Contains(value, "\n") {
			*lines = append(*lines, key+": "+value)
			continue
		}
		// Multi-line value: keep the key on its own line and indent the body
		// so the listing stays parseable by eye.
		body := strings.Split(value, "\n")
		*lines = append(*lines, key+": |")
		for _, l := range body {
			if l == "" {
				*lines = append(*lines, "")
				continue
			}
			*lines = append(*lines, "  "+l)
		}
	}
}

// formatValue renders one value. Lists and maps go on one line so the output
// stays greppable; long lists are truncated rather than wrapped.
func formatValue(v reflect.Value) string {
	switch v.Kind() {
	case reflect.String:
		return v.String()
	case reflect.Bool:
		return fmt.Sprintf("%t", v.Bool())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return fmt.Sprintf("%d", v.Int())
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return fmt.Sprintf("%d", v.Uint())
	case reflect.Float32, reflect.Float64:
		return fmt.Sprintf("%g", v.Float())
	case reflect.Slice, reflect.Array:
		parts := make([]string, v.Len())
		for i := 0; i < v.Len(); i++ {
			parts[i] = formatValue(v.Index(i))
		}
		if len(parts) == 0 {
			return "[]"
		}
		return "[" + strings.Join(parts, " ") + "]"
	case reflect.Map:
		if v.Len() == 0 {
			return "{}"
		}
		keys := make([]string, 0, v.Len())
		for _, k := range v.MapKeys() {
			keys = append(keys, fmt.Sprintf("%v", k.Interface()))
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, k+"="+formatValue(v.MapIndex(reflect.ValueOf(k))))
		}
		return "{" + strings.Join(parts, " ") + "}"
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return "<nil>"
		}
		return formatValue(v.Elem())
	default:
		return fmt.Sprintf("%v", v.Interface())
	}
}
