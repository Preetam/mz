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

func (m *machine) collection(op string, a []any, x, y any) any {
	out := []any{}
	switch op {
	case "count":
		switch v := x.(type) {
		case string:
			return int64(utf8.RuneCountInString(m.str(v)))
		case map[string]any:
			return int64(len(v))
		default:
			return int64(len(m.list(x)))
		}
	case "get":
		return m.get(x, y)
	case "merge", "set":
		if op == "set" {
			if xs, ok := x.([]any); ok {
				i := m.integer(y)
				if i < 0 || i >= int64(len(xs)) {
					m.fail("index out of bounds")
				}
				m.size(len(xs))
				out = append(out, xs...)
				out[i] = a[2]
				return out
			}
			a = []any{x, map[string]any{m.text(y): a[2]}}
		}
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
	case "keys", "values":
		o := m.object(x)
		for _, k := range m.keys(o) {
			if op == "keys" {
				out = append(out, k)
			} else {
				out = append(out, o[k])
			}
		}
		return out
	case "range":
		start, end, step := int64(0), m.integer(x), int64(1)
		if len(a) > 1 {
			start, end = end, m.integer(y)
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
			next := i + step
			if (next < i) == (step > 0) {
				break
			}
			i = next
		}
		return out
	case "concat":
		for _, z := range a {
			xs := m.list(z)
			if len(xs) > m.MaxCollection-len(out) {
				m.fail("collection limit exceeded")
			}
			m.size(len(xs))
			out = append(out, xs...)
		}
		return out
	case "contains":
		switch v := x.(type) {
		case string:
			return strings.Contains(m.str(v), m.text(y))
		case map[string]any:
			_, ok := v[m.text(y)]
			return ok
		}
	}
	xs := m.list(x)
	m.size(len(xs))
	switch op {
	case "take", "drop":
		n := m.integer(y)
		if n < 0 {
			m.fail("negative count")
		}
		if n > int64(len(xs)) {
			n = int64(len(xs))
		}
		if op == "take" {
			return xs[:n]
		}
		return xs[n:]
	case "reduce":
		v := a[2]
		for _, z := range xs {
			v = m.invoke(y, v, z)
		}
		return v
	case "group-by":
		groups := map[string]any{}
		for _, z := range xs {
			k := m.text(m.invoke(y, z))
			g, _ := groups[k].([]any)
			groups[k] = append(g, z)
		}
		return groups
	case "sort", "sort-by":
		type pair struct{ key, value any }
		pairs := make([]pair, len(xs))
		for i, z := range xs {
			k := z
			if op == "sort-by" {
				k = m.invoke(y, z)
			}
			m.compare(k, k)
			pairs[i] = pair{k, z}
		}
		sort.SliceStable(pairs, func(i, j int) bool { return m.compare(pairs[i].key, pairs[j].key) < 0 })
		for _, p := range pairs {
			out = append(out, p.value)
		}
		return out
	}
items:
	for _, z := range xs {
		switch op {
		case "map":
			out = append(out, m.invoke(y, z))
		case "filter":
			if truth(m.invoke(y, z)) {
				out = append(out, z)
			}
		case "pluck":
			out = append(out, m.get(z, y))
		case "find":
			if truth(m.invoke(y, z)) {
				return z
			}
		case "contains":
			if m.equal(z, y, 0) {
				return true
			}
		case "unique":
			for _, v := range out {
				if m.equal(v, z, 0) {
					continue items
				}
			}
			out = append(out, z)
		}
	}
	if op == "find" {
		return nil
	}
	if op == "contains" {
		return false
	}
	return out
}
