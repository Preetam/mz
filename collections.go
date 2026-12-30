package mz

import (
	"maps"
	"slices"
	"strings"
	"unicode/utf8"
)

var collectionBuiltins = []builtin{
	{"contains xs item", "Test list membership, map key or substring.", 2, 2, (*evaluator).contains},
	{"count xs", "List length, map size or Unicode code point count.", 1, 1, (*evaluator).count},
	{"get xs key [default]", "Read a key or zero-based index. Only absent entries use the default (nil if omitted).", 2, 3, func(ev *evaluator, a []any) any { return ev.get(a[0], a[1], a[2:]...) }},
	{"set xs key value", "Copy and update a map or list.", 3, 3, (*evaluator).set},
}

func (ev *evaluator) get(x, key any, fallback ...any) any {
	switch v := x.(type) {
	case map[string]any:
		if item, ok := v[ev.text(key)]; ok {
			return item
		}
	case []any:
		i := ev.integer(key)
		if i >= 0 && i < int64(len(v)) {
			return v[i]
		}
	default:
		ev.fail("get requires list or map")
	}
	if len(fallback) > 0 {
		return fallback[0]
	}
	return nil
}

func (ev *evaluator) count(args []any) any {
	switch v := args[0].(type) {
	case string:
		return int64(utf8.RuneCountInString(ev.str(v)))
	case map[string]any:
		return int64(len(v))
	default:
		return int64(len(ev.list(v)))
	}
}

func (ev *evaluator) set(args []any) any {
	return ev.withValue(args[0], args[1], args[2])
}

// Collections may share immutable elements. Copy only the container being changed.
func (ev *evaluator) withValue(container, key, value any) any {
	if xs, ok := container.([]any); ok {
		i := ev.integer(key)
		if i < 0 || i >= int64(len(xs)) {
			ev.fail("index out of bounds")
		}
		ev.size(len(xs))
		out := slices.Clone(xs)
		out[i] = value
		return out
	}
	object := ev.object(container)
	name := ev.text(key)
	if _, exists := object[name]; !exists && len(object) >= ev.MaxCollection {
		ev.raise(limitError("collection limit exceeded"))
	}
	ev.size(len(object))
	out := maps.Clone(object)
	out[name] = value
	return out
}

func (ev *evaluator) contains(a []any) any {
	switch v := a[0].(type) {
	case string:
		return strings.Contains(ev.str(v), ev.text(a[1]))
	case map[string]any:
		_, ok := v[ev.text(a[1])]
		return ok
	}
	for _, item := range ev.list(a[0]) {
		if ev.equal(item, a[1], 0) {
			return true
		}
	}
	return false
}
