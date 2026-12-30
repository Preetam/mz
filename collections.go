package mz

import (
	"slices"
	"strings"
	"unicode/utf8"
)

func (ev *evaluator) get(x, key any) any {
	switch v := x.(type) {
	case map[string]any:
		return v[ev.text(key)]
	case []any:
		i := ev.integer(key)
		if i >= 0 && i < int64(len(v)) {
			return v[i]
		}
		return nil
	}
	ev.fail("get requires list or map")
	return nil
}

// Collection handlers may share immutable elements. Allocate a fresh
// container before changing any entry, including when the input is a slice.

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

func (ev *evaluator) keys(args []any) any {
	o := ev.object(args[0])
	out := make([]any, 0, len(o))
	for _, k := range sortedKeys(ev, o) {
		out = append(out, k)
	}
	return out
}

func (ev *evaluator) values(args []any) any {
	o := ev.object(args[0])
	out := make([]any, 0, len(o))
	for _, k := range sortedKeys(ev, o) {
		out = append(out, o[k])
	}
	return out
}

func (ev *evaluator) take(args []any) any {
	prefix, _ := ev.splitAt(args[0], args[1])
	return prefix
}

func (ev *evaluator) drop(args []any) any {
	_, suffix := ev.splitAt(args[0], args[1])
	return suffix
}

func (ev *evaluator) reduce(args []any) any {
	xs := ev.list(args[0])

	v := args[2]
	for _, z := range xs {
		v = ev.invoke(args[1], v, z)
	}
	return v
}

func (ev *evaluator) groupBy(args []any) any {
	xs := ev.list(args[0])

	groups := map[string]any{}
	for _, z := range xs {
		k := ev.text(ev.invoke(args[1], z))
		g, _ := groups[k].([]any)
		groups[k] = append(g, z)
	}
	return groups
}

func (ev *evaluator) mapList(args []any) any {
	xs := ev.list(args[0])
	ev.size(len(xs))
	out := make([]any, 0, len(xs))
	for _, item := range xs {
		out = append(out, ev.invoke(args[1], item))
	}
	return out
}

func (ev *evaluator) filter(args []any) any {
	xs := ev.list(args[0])
	ev.size(len(xs))
	out := make([]any, 0, len(xs))
	for _, item := range xs {
		if truth(ev.invoke(args[1], item)) {
			out = append(out, item)
		}
	}
	return out
}

func (ev *evaluator) pluck(args []any) any {
	xs := ev.list(args[0])
	ev.size(len(xs))
	out := make([]any, 0, len(xs))
	for _, item := range xs {
		out = append(out, ev.get(item, args[1]))
	}
	return out
}

func (ev *evaluator) find(args []any) any {
	for _, item := range ev.list(args[0]) {
		if truth(ev.invoke(args[1], item)) {
			return item
		}
	}
	return nil
}

func (ev *evaluator) set(a []any) any {
	if xs, ok := a[0].([]any); ok {
		i := ev.integer(a[1])
		if i < 0 || i >= int64(len(xs)) {
			ev.fail("index out of bounds")
		}
		ev.size(len(xs))
		out := append([]any{}, xs...)
		out[i] = a[2]
		return out
	}
	return ev.merge([]any{a[0], map[string]any{ev.text(a[1]): a[2]}})
}

func (ev *evaluator) merge(a []any) any {
	o := map[string]any{}

	for _, z := range a {
		for k, v := range ev.object(z) {
			ev.str(k)
			ev.tick(1)
			o[k] = v
			if len(o) > ev.MaxCollection {
				ev.fail("collection limit exceeded")
			}
		}
	}
	return o
}

func (ev *evaluator) integerRange(a []any) any {
	out := []any{}

	start, end, step := int64(0), ev.integer(a[0]), int64(1)
	if len(a) > 1 {
		start, end = end, ev.integer(a[1])
	}
	if len(a) > 2 {
		step = ev.integer(a[2])
	}
	if step == 0 {
		ev.fail("zero range step")
	}
	for i := start; step > 0 && i < end || step < 0 && i > end; {
		if len(out) >= ev.MaxCollection {
			ev.fail("collection limit exceeded")
		}
		ev.tick(1)
		out = append(out, i)
		// Stop if the next step would wrap around the int64 boundary.
		next := i + step
		if (next < i) == (step > 0) {
			break
		}
		i = next
	}
	return out
}

func (ev *evaluator) concat(a []any) any {
	out := []any{}

	for _, z := range a {
		xs := ev.list(z)
		if len(xs) > ev.MaxCollection-len(out) {
			ev.fail("collection limit exceeded")
		}
		ev.size(len(xs))
		out = append(out, xs...)
	}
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

// Compute each key once, in input order. A key function may have host
// effects, so running it inside the comparator would change program behavior.
func (ev *evaluator) sorted(args []any) any {
	items := ev.list(args[0])
	ev.size(len(items))
	descending := false
	if len(args) == 3 {
		switch ev.text(args[2]) {
		case "asc":
		case "desc":
			descending = true
		default:
			ev.fail("sort-by order must be asc or desc")
		}
	}

	var key any
	if len(args) > 1 {
		key = args[1]
		switch key.(type) {
		case string, *procedure:
		default:
			ev.fail("sort-by expects a field name or function")
		}
	}

	type pair struct{ key, value any }
	pairs := make([]pair, len(items))
	for i, item := range items {
		k := item
		switch selector := key.(type) {
		case string:
			k = ev.get(item, selector)
			if k == nil {
				ev.fail("sort-by item %d has missing or nil field %q", i, selector)
			}
		case *procedure:
			k = ev.invoke(selector, item)
		}
		ev.compare(k, k) // Validate singleton inputs too.
		pairs[i] = pair{k, item}
	}
	slices.SortStableFunc(pairs, func(a, b pair) int {
		if descending {
			return ev.compare(b.key, a.key)
		}
		return ev.compare(a.key, b.key)
	})
	out := make([]any, len(items))
	for i, p := range pairs {
		out[i] = p.value
	}
	return out
}

func (ev *evaluator) unique(a []any) any {
	out := []any{}
items:
	for _, item := range ev.list(a[0]) {
		for _, seen := range out {
			if ev.equal(seen, item, 0) {
				continue items
			}
		}
		out = append(out, item)
	}
	return out
}

// Both views share storage safely because updates always copy the input.
func (ev *evaluator) splitAt(value, count any) ([]any, []any) {
	xs := ev.list(value)
	n := ev.integer(count)
	if n < 0 {
		ev.fail("negative count")
	}
	n = min(n, int64(len(xs)))
	return xs[:n:n], xs[n:]
}
