package mz

import (
	"cmp"
	"math/big"
	"slices"
	"strings"
	"time"
)

func (ev *evaluator) function(value any) *procedure {
	f, ok := value.(*procedure)
	if !ok {
		ev.fail("expected function, got %s", typeName(value))
	}
	return f
}

func (ev *evaluator) text(v any) string {
	s, ok := v.(string)
	if !ok {
		ev.fail("expected string, got %s", typeName(v))
	}
	return ev.str(s)
}

func (ev *evaluator) list(v any) []any {
	x, ok := v.([]any)
	if !ok {
		ev.fail("expected list, got %s", typeName(v))
	}
	return x
}

func (ev *evaluator) object(v any) map[string]any {
	x, ok := v.(map[string]any)
	if !ok {
		ev.fail("expected map, got %s", typeName(v))
	}
	return x
}

func (ev *evaluator) checkDepth(d int) {
	ev.tick(1)
	if d > ev.MaxDepth {
		ev.raise(limitError("value depth limit exceeded"))
	}
}

// Use one ordering for discovery, collection traversal and serialization.
// Charge for comparisons as well as entries because keys may be long.
func sortedKeys[V any](ev *evaluator, o map[string]V) []string {
	ev.size(len(o))
	ks := make([]string, 0, len(o))
	for k := range o {
		ks = append(ks, k)
	}
	slices.SortFunc(ks, func(a, b string) int { return ev.compare(a, b) })
	return ks
}

func (ev *evaluator) compare(a, b any) int {
	ev.tick(1)
	switch x := a.(type) {
	case time.Time:
		if y, ok := b.(time.Time); ok {
			return x.Compare(y)
		}
		ev.fail("cannot compare time with %s", typeName(b))
	case string:
		return strings.Compare(ev.str(x), ev.text(b))
	case int64:
		if y, ok := b.(int64); ok {
			return cmp.Compare(x, y)
		}
	}
	if isInteger(a) {
		if isInteger(b) {
			return ev.operand(a).Cmp(ev.operand(b))
		}
		// Converting the integer to float64 could erase differences above 2^53.
		return new(big.Float).SetInt(ev.operand(a)).Cmp(big.NewFloat(ev.real(b)))
	}
	if isInteger(b) && numeric(a) {
		return -ev.compare(b, a)
	}
	return cmp.Compare(ev.real(a), ev.real(b))
}

func (ev *evaluator) equal(a, b any, d int) bool {
	ev.checkDepth(d)
	if x, ok := a.(time.Time); ok {
		y, ok := b.(time.Time)
		return ok && x.Equal(y)
	}
	if numeric(a) && numeric(b) {
		return ev.compare(a, b) == 0
	}
	switch x := a.(type) {
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i, v := range x {
			if !ev.equal(v, y[i], d+1) {
				return false
			}
		}
		return true
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for _, k := range sortedKeys(ev, x) {
			v, ok := y[k]
			if !ok || !ev.equal(x[k], v, d+1) {
				return false
			}
		}
		return true
	case string:
		ev.str(x)
	}
	return a == b
}
