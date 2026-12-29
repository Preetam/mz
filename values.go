package mz

import (
	"encoding/json"
	"math/big"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

func (m *machine) text(v any) string {
	s, ok := v.(string)
	if !ok {
		m.fail("expected string, got %T", v)
	}
	return m.str(s)
}

func (m *machine) list(v any) []any {
	x, ok := v.([]any)
	if !ok {
		m.fail("expected list, got %T", v)
	}
	return x
}

func (m *machine) object(v any) map[string]any {
	x, ok := v.(map[string]any)
	if !ok {
		m.fail("expected map, got %T", v)
	}
	return x
}

func (m *machine) integer(v any) int64 {
	x, ok := v.(int64)
	if !ok {
		m.fail("expected integer, got %T", v)
	}
	return x
}

func (m *machine) checkDepth(d int) {
	m.tick(1)
	if d > m.MaxDepth {
		m.fail("value depth limit exceeded")
	}
}

// Copy at host boundaries. Normalize typed Go slices and maps as well as JSON.
func (m *machine) copy(v any, d int) any {
	m.checkDepth(d)
	switch x := v.(type) {
	case *function:
		if m.importing {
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
		return m.copy(r.String(), d)
	case reflect.Bool:
		return r.Bool()
	case reflect.Slice, reflect.Array:
		m.size(r.Len())
		out := make([]any, r.Len())
		for i := range out {
			out[i] = m.copy(r.Index(i).Interface(), d+1)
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
			k := m.copy(it.Key().String(), d+1).(string)
			out[k] = m.copy(it.Value().Interface(), d+1)
		}
		return out
	}
	m.fail("unsupported Go value %T", v)
	return nil
}

func (m *machine) keys(o map[string]any) []string {
	m.size(len(o))
	ks := make([]string, 0, len(o))
	for k := range o {
		ks = append(ks, k)
	}
	sort.Slice(ks, func(i, j int) bool { return m.compare(ks[i], ks[j]) < 0 })
	return ks
}

func (m *machine) write(b *strings.Builder, s string) {
	if len(s) > m.MaxString-b.Len() {
		m.fail("string limit exceeded")
	}
	m.tick(1 + len(s)/16)
	b.WriteString(s)
}

// Stream into a bounded builder so shared subtrees cannot explode during marshaling.
func (m *machine) render(v any, raw bool) string {
	if raw {
		switch x := v.(type) {
		case string:
			return m.str(x)
		case nil:
			return "nil"
		case *function:
			return x.String()
		}
	}
	var b strings.Builder
	put := func(s string) { m.write(&b, s) }
	var encode func(any, int)
	encode = func(v any, d int) {
		m.checkDepth(d)
		switch x := v.(type) {
		case []any:
			put("[")
			for i, y := range x {
				if i > 0 {
					put(",")
				}
				encode(y, d+1)
			}
			put("]")
		case map[string]any:
			put("{")
			for i, k := range m.keys(x) {
				if i > 0 {
					put(",")
				}
				encode(k, d+1)
				put(":")
				encode(x[k], d+1)
			}
			put("}")
		case *function:
			if !raw {
				m.fail("cannot encode function as JSON")
			}
			put(x.String())
		default:
			if s, ok := x.(string); ok {
				m.str(s)
			}
			data, err := json.Marshal(v)
			if err != nil {
				m.raise(err)
			}
			put(string(data))
		}
	}
	encode(v, 0)
	return b.String()
}

func (m *machine) number(v any) any {
	switch x := v.(type) {
	case int64, float64:
		return v
	case string:
		s := strings.TrimSpace(m.str(x))
		if i, e := strconv.ParseInt(s, 10, 64); e == nil {
			return i
		} else if e.(*strconv.NumError).Err == strconv.ErrRange {
			m.fail("integer out of range")
		}
		if f, e := strconv.ParseFloat(s, 64); e == nil {
			return m.finite(f)
		}
	}
	m.fail("expected number")
	return nil
}

func (m *machine) real(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int64:
		return float64(x)
	}
	m.fail("expected number, got %T", v)
	return 0
}

func numeric(v any) bool {
	switch v.(type) {
	case int64, float64:
		return true
	}
	return false
}

func (m *machine) compare(a, b any) int {
	m.tick(1)
	if s, ok := a.(string); ok {
		return strings.Compare(m.str(s), m.text(b))
	}
	if x, ok := a.(int64); ok {
		if y, ok := b.(int64); ok {
			if x < y {
				return -1
			}
			if x > y {
				return 1
			}
			return 0
		}
		return new(big.Float).SetInt64(x).Cmp(big.NewFloat(m.real(b)))
	}
	if _, ok := b.(int64); ok && numeric(a) {
		return -m.compare(b, a)
	}
	x, y := m.real(a), m.real(b)
	if x < y {
		return -1
	}
	if x > y {
		return 1
	}
	return 0
}

func (m *machine) equal(a, b any, d int) bool {
	m.checkDepth(d)
	if numeric(a) && numeric(b) {
		return m.compare(a, b) == 0
	}
	switch x := a.(type) {
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i, v := range x {
			if !m.equal(v, y[i], d+1) {
				return false
			}
		}
		return true
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for _, k := range m.keys(x) {
			v, ok := y[k]
			if !ok || !m.equal(x[k], v, d+1) {
				return false
			}
		}
		return true
	case string:
		m.str(x)
	}
	return a == b
}

func (m *machine) calc(op string, a, b any) any {
	x, i := a.(int64)
	y, j := b.(int64)
	if i && j {
		switch op {
		case "+":
			return x + y
		case "-":
			return x - y
		case "*":
			return x * y
		case "%":
			if y == 0 {
				m.fail("division by zero")
			}
			return x % y
		}
	}
	u, v := m.real(a), m.real(b)
	switch op {
	case "+":
		return m.finite(u + v)
	case "-":
		return m.finite(u - v)
	case "*":
		return m.finite(u * v)
	case "/":
		if v == 0 {
			m.fail("division by zero")
		}
		return m.finite(u / v)
	}
	m.fail("expected integers for %%")
	return nil
}

// Read JSON incrementally to apply the same bounds as language literals.
func (m *machine) decode(dec *json.Decoder, depth int) any {
	m.checkDepth(depth)
	token := func() json.Token {
		v, err := dec.Token()
		if err != nil {
			m.fail("JSON at byte %d: %v", dec.InputOffset(), err)
		}
		return v
	}
	first := token()
	switch first {
	case json.Delim('['):
		xs := []any{}
		for dec.More() {
			if len(xs) >= m.MaxCollection {
				m.fail("collection limit exceeded")
			}
			xs = append(xs, m.decode(dec, depth+1))
		}
		token()
		return xs
	case json.Delim('{'):
		obj := map[string]any{}
		for dec.More() {
			key := m.text(token())
			if _, exists := obj[key]; !exists && len(obj) >= m.MaxCollection {
				m.fail("collection limit exceeded")
			}
			obj[key] = m.decode(dec, depth+1)
		}
		token()
		return obj
	}
	return m.copy(first, depth)
}
