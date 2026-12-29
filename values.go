package mz

import (
	"encoding/json"
	"math/big"

	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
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

// Use one ordering for discovery, collection traversal and serialization.
// Charge for comparisons as well as entries because keys may be long.
func sortedKeys[V any](m *machine, o map[string]V) []string {
	m.size(len(o))
	ks := make([]string, 0, len(o))
	for k := range o {
		ks = append(ks, k)
	}
	slices.SortFunc(ks, func(a, b string) int { return m.compare(a, b) })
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
			for i, k := range sortedKeys(m, x) {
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

// Parse integer tokens first. Falling back to a float on integer overflow
// would silently round large IDs during a JSON round trip.
func parseNumber(s string) (any, error) {
	n, err := strconv.ParseInt(s, 10, 64)
	if err == nil {
		return n, nil
	}
	if errors.Is(err, strconv.ErrRange) {
		return nil, errors.New("integer out of range")
	}
	f, err := strconv.ParseFloat(s, 64)
	if errors.Is(err, strconv.ErrRange) {
		return nil, errors.New("float out of range")
	}
	if err != nil {
		return nil, err
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return nil, errors.New("non-finite number")
	}
	return f, nil
}

func (m *machine) number(v any) any {
	if numeric(v) {
		return v
	}
	s, ok := v.(string)
	if !ok {
		m.fail("expected number")
	}
	n, err := parseNumber(strings.TrimSpace(m.str(s)))
	if errors.Is(err, strconv.ErrSyntax) {
		m.fail("expected number")
	}
	if err != nil {
		m.raise(err)
	}
	return n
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
		for _, k := range sortedKeys(m, x) {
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
	// Token returns only JSON scalars here. UseNumber preserves int64 precision.
	if n, ok := first.(json.Number); ok {
		return m.number(string(n))
	}
	if str, ok := first.(string); ok {
		return m.str(str)
	}
	return first
}
