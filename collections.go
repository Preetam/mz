package mz

import (
	"sort"
	"strings"
	"unicode/utf8"
)

func (m *machine) get(x, key any) any {
	switch v := x.(type) {
	case map[string]any:
		return v[m.text(key)]
	case []any:
		i := m.integer(key)
		if i >= 0 && i < int64(len(v)) {
			return v[i]
		}
		return nil
	}
	m.fail("get requires list or map")
	return nil
}

// Collection handlers may share immutable elements. Allocate a fresh
// container before changing any entry, including when the input is a slice.
func (r *Runtime) collectionBuiltins() {
	add := r.addBuiltin
	add("count xs", "List length, map size or Unicode code point count.", 1, 1, func(m *machine, a []any) any {
		switch v := a[0].(type) {
		case string:
			return int64(utf8.RuneCountInString(m.str(v)))
		case map[string]any:
			return int64(len(v))
		default:
			return int64(len(m.list(v)))
		}
	})
	add("get xs key", "Read a field or zero-based list index, default nil.", 2, 2, func(m *machine, a []any) any { return m.get(a[0], a[1]) })
	add("set xs key value", "Copy and update a map or list.", 3, 3, (*machine).set)
	add("merge objects...", "Combine maps, later fields win.", 0, -1, (*machine).merge)
	add("keys object", "Return sorted keys.", 1, 1, func(m *machine, a []any) any {
		o := m.object(a[0])
		out := make([]any, 0, len(o))
		for _, k := range sortedKeys(m, o) {
			out = append(out, k)
		}
		return out
	})
	add("values object", "Return values in sorted key order.", 1, 1, func(m *machine, a []any) any {
		o := m.object(a[0])
		out := make([]any, 0, len(o))
		for _, k := range sortedKeys(m, o) {
			out = append(out, o[k])
		}
		return out
	})
	add("range [start] stop [step]", "Integers from start (default 0) up to exclusive stop. Default step 1.", 1, 3, (*machine).integerRange)
	add("concat lists...", "Concatenate lists.", 0, -1, (*machine).concat)
	add("contains xs item", "Test list membership, map key or substring.", 2, 2, (*machine).contains)
	add("take xs n", "First n elements.", 2, 2, func(m *machine, a []any) any {
		prefix, _ := m.splitAt(a[0], a[1])
		return prefix
	})
	add("drop xs n", "Skip first n elements.", 2, 2, func(m *machine, a []any) any {
		_, suffix := m.splitAt(a[0], a[1])
		return suffix
	})
	add("reduce xs f initial", "Fold left using (f accumulator item).", 3, 3, func(m *machine, a []any) any {
		xs := m.list(a[0])

		v := a[2]
		for _, z := range xs {
			v = m.invoke(a[1], v, z)
		}
		return v
	})
	add("group-by xs f", "Group elements by string keys from f.", 2, 2, func(m *machine, a []any) any {
		xs := m.list(a[0])

		groups := map[string]any{}
		for _, z := range xs {
			k := m.text(m.invoke(a[1], z))
			g, _ := groups[k].([]any)
			groups[k] = append(g, z)
		}
		return groups
	})
	add("sort xs", "Stable ascending order of numbers or strings.", 1, 1, (*machine).sorted)
	add("sort-by xs f", "Stable ascending order by (f item).", 2, 2, (*machine).sorted)
	add("map xs f", "Apply f to each element.", 2, 2, func(m *machine, a []any) any {
		xs := m.list(a[0])
		m.size(len(xs))
		out := make([]any, 0, len(xs))
		for _, item := range xs {
			out = append(out, m.invoke(a[1], item))
		}
		return out
	})
	add("filter xs predicate", "Keep matching elements.", 2, 2, func(m *machine, a []any) any {
		xs := m.list(a[0])
		m.size(len(xs))
		out := make([]any, 0, len(xs))
		for _, item := range xs {
			if truth(m.invoke(a[1], item)) {
				out = append(out, item)
			}
		}
		return out
	})
	add("pluck xs key", "Read key from each element.", 2, 2, func(m *machine, a []any) any {
		xs := m.list(a[0])
		m.size(len(xs))
		out := make([]any, 0, len(xs))
		for _, item := range xs {
			out = append(out, m.get(item, a[1]))
		}
		return out
	})
	add("find xs predicate", "First matching item or nil.", 2, 2, func(m *machine, a []any) any {
		for _, item := range m.list(a[0]) {
			if truth(m.invoke(a[1], item)) {
				return item
			}
		}
		return nil
	})
	add("unique xs", "Keep first occurrence of each distinct item.", 1, 1, (*machine).unique)
}

func (m *machine) set(a []any) any {
	if xs, ok := a[0].([]any); ok {
		i := m.integer(a[1])
		if i < 0 || i >= int64(len(xs)) {
			m.fail("index out of bounds")
		}
		m.size(len(xs))
		out := append([]any{}, xs...)
		out[i] = a[2]
		return out
	}
	return m.merge([]any{a[0], map[string]any{m.text(a[1]): a[2]}})
}

func (m *machine) merge(a []any) any {
	o := map[string]any{}

	for _, z := range a {
		for k, v := range m.object(z) {
			m.str(k)
			m.tick(1)
			o[k] = v
			if len(o) > m.MaxCollection {
				m.fail("collection limit exceeded")
			}
		}
	}
	return o
}

func (m *machine) integerRange(a []any) any {
	out := []any{}

	start, end, step := int64(0), m.integer(a[0]), int64(1)
	if len(a) > 1 {
		start, end = end, m.integer(a[1])
	}
	if len(a) > 2 {
		step = m.integer(a[2])
	}
	if step == 0 {
		m.fail("zero range step")
	}
	for i := start; step > 0 && i < end || step < 0 && i > end; {
		if len(out) >= m.MaxCollection {
			m.fail("collection limit exceeded")
		}
		m.tick(1)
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

func (m *machine) concat(a []any) any {
	out := []any{}

	for _, z := range a {
		xs := m.list(z)
		if len(xs) > m.MaxCollection-len(out) {
			m.fail("collection limit exceeded")
		}
		m.size(len(xs))
		out = append(out, xs...)
	}
	return out
}

func (m *machine) contains(a []any) any {
	switch v := a[0].(type) {
	case string:
		return strings.Contains(m.str(v), m.text(a[1]))
	case map[string]any:
		_, ok := v[m.text(a[1])]
		return ok
	}
	for _, item := range m.list(a[0]) {
		if m.equal(item, a[1], 0) {
			return true
		}
	}
	return false
}

// Compute each key once, in input order. A key function may have host
// effects, so running it inside the comparator would change program behavior.
func (m *machine) sorted(a []any) any {
	xs := m.list(a[0])
	m.size(len(xs))
	out := make([]any, 0, len(xs))

	type pair struct{ key, value any }
	pairs := make([]pair, len(xs))
	for i, z := range xs {
		k := z
		if len(a) == 2 {
			k = m.invoke(a[1], z)
		}
		m.compare(k, k) // Validate singleton inputs too.
		pairs[i] = pair{k, z}
	}
	sort.SliceStable(pairs, func(i, j int) bool { return m.compare(pairs[i].key, pairs[j].key) < 0 })
	for _, p := range pairs {
		out = append(out, p.value)
	}
	return out
}

func (m *machine) unique(a []any) any {
	out := []any{}
items:
	for _, item := range m.list(a[0]) {
		for _, seen := range out {
			if m.equal(seen, item, 0) {
				continue items
			}
		}
		out = append(out, item)
	}
	return out
}

// Both views share storage safely because updates always copy the input.
func (m *machine) splitAt(value, count any) ([]any, []any) {
	xs := m.list(value)
	n := m.integer(count)
	if n < 0 {
		m.fail("negative count")
	}
	n = min(n, int64(len(xs)))
	return xs[:n:n], xs[n:]
}
