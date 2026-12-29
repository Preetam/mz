package mz

import (
	"encoding/json"
	"reflect"
	"unicode/utf8"
)

func (m *machine) exportValue(v any) any { return m.convert(v, toHost) }
func (m *machine) importValue(v any) any { return m.convert(v, fromHost) }

type direction int

const (
	toHost direction = iota
	fromHost
)

// Copy mutable containers in both directions. The depth check also bounds
// cyclic Go inputs. Opaque functions may leave a session but never enter one.
func (m *machine) convert(value any, dir direction) any {
	var visit func(any, int) any
	visit = func(v any, d int) any {
		m.checkDepth(d)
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
		case json.Number:
			return m.number(string(x))
		}
		r := reflect.ValueOf(v)
		switch r.Kind() {
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			return r.Int()
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			if int64(r.Uint()) >= 0 {
				return int64(r.Uint())
			}
		case reflect.Float32, reflect.Float64:
			return m.finite(r.Float())
		case reflect.String:
			return visit(r.String(), d)
		case reflect.Bool:
			return r.Bool()
		case reflect.Slice, reflect.Array:
			m.size(r.Len())
			out := make([]any, r.Len())
			for i := range out {
				out[i] = visit(r.Index(i).Interface(), d+1)
			}
			return out
		case reflect.Map:
			if r.Type().Key().Kind() != reflect.String {
				break
			}
			m.size(r.Len())
			out := map[string]any{}
			it := r.MapRange()
			for it.Next() {
				k := visit(it.Key().String(), d+1).(string)
				out[k] = visit(it.Value().Interface(), d+1)
			}
			return out
		}
		m.fail("unsupported Go value %T", v)
		return nil
	}

	return visit(value, 0)
}
