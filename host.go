package mz

import (
	"encoding/json"
	"math"
	"reflect"
	"unicode/utf8"
)

func (m *machine) exportValue(v any) any { return m.convert(v, toHost, 0) }
func (m *machine) importValue(v any) any { return m.convert(v, fromHost, 0) }

type direction int

const (
	toHost direction = iota
	fromHost
)

// Copy mutable containers in both directions. The depth check also bounds
// cyclic Go inputs. Opaque functions may leave a session but never enter one.
func (m *machine) convert(v any, dir direction, depth int) any {
	m.checkDepth(depth)
	switch x := v.(type) {
	case *function:
		if dir == fromHost {
			m.fail("cannot import a function from Go")
		}
		return v
	case nil, bool, int64:
		return v
	case float64:
		return m.finite(x)
	case string:
		m.str(x)
		if !utf8.ValidString(x) {
			m.fail("invalid UTF-8")
		}
		return x
	case []any:
		m.size(len(x))
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = m.convert(item, dir, depth+1)
		}
		return out
	case map[string]any:
		m.size(len(x))
		out := make(map[string]any, len(x))
		for key, item := range x {
			m.convert(key, dir, depth+1)
			out[key] = m.convert(item, dir, depth+1)
		}
		return out
	case json.Number:
		return m.number(string(x))
	}
	// Ordinary interpreter values already have canonical types. Reflection
	// is only needed for typed slices, maps and scalars supplied by Go.
	r := reflect.ValueOf(v)
	switch r.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return r.Int()
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		if r.Uint() <= math.MaxInt64 {
			return int64(r.Uint())
		}
	case reflect.Float32, reflect.Float64:
		return m.finite(r.Float())
	case reflect.String:
		return m.convert(r.String(), dir, depth)
	case reflect.Bool:
		return r.Bool()
	case reflect.Slice, reflect.Array:
		m.size(r.Len())
		out := make([]any, r.Len())
		for i := range out {
			out[i] = m.convert(r.Index(i).Interface(), dir, depth+1)
		}
		return out
	case reflect.Map:
		if r.Type().Key().Kind() != reflect.String {
			break
		}
		m.size(r.Len())
		out := make(map[string]any, r.Len())
		it := r.MapRange()
		for it.Next() {
			k := m.convert(it.Key().String(), dir, depth+1).(string)
			out[k] = m.convert(it.Value().Interface(), dir, depth+1)
		}
		return out
	}
	m.fail("unsupported Go value %T", v)
	return nil
}
