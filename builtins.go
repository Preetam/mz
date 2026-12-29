package mz

import (
	"encoding/json"
	"io"
	"math"
	"strings"
	"unicode/utf8"
)

// Signatures double as the discovery catalog.
func (r *Runtime) builtins() {
	add := func(sig, desc string, lo, hi int) {
		name := strings.Fields(sig)[0]
		r.funcs[name] = &function{desc, "(" + sig + ")", func(m *machine, a []any) any {
			m.arity(sig, len(a), lo, hi)
			return m.builtin(name, a)
		}}
	}
	add("+ numbers...", "Add numbers.", 0, -1)
	add("* numbers...", "Multiply numbers.", 0, -1)
	add("- x rest...", "Negate x or subtract the remaining numbers.", 1, -1)
	add("/ x y rest...", "Divide from left to right, returning a float.", 2, -1)
	add("% x y", "Integer remainder.", 2, 2)
	for op, desc := range map[string]string{"=": "Equal, comparing collections recursively.", "!=": "Unequal.", "<": "Less than.", ">": "Greater than.", "<=": "Less than or equal.", ">=": "Greater than or equal."} {
		add(op+" x y", desc, 2, 2)
	}
	add("not x", "True for nil and false.", 1, 1)
	add("abs x", "Absolute value.", 1, 1)
	add("min xs", "Smallest number or string in a list.", 1, 1)
	add("max xs", "Largest number or string in a list.", 1, 1)
	add("sum xs", "Sum a list of numbers.", 1, 1)
	add("mean xs", "Arithmetic mean of a nonempty list.", 1, 1)
	add("type x", "Return the type name.", 1, 1)
	add("str x", "Convert a value to display text.", 1, 1)
	add("number x", "Parse numeric text or return a number.", 1, 1)
	add("count xs", "List length, map size or Unicode code point count.", 1, 1)
	add("get xs key", "Read a field or zero-based list index, default nil.", 2, 2)
	add("set xs key value", "Copy and update a map or list.", 3, 3)
	add("keys object", "Return sorted keys.", 1, 1)
	add("values object", "Return values in sorted key order.", 1, 1)
	add("merge objects...", "Combine maps, later fields win.", 0, -1)
	add("map xs f", "Apply f to each element.", 2, 2)
	add("filter xs predicate", "Keep matching elements.", 2, 2)
	add("reduce xs f initial", "Fold left using (f accumulator item).", 3, 3)
	add("find xs predicate", "First matching item or nil.", 2, 2)
	add("sort xs", "Stable ascending order of numbers or strings.", 1, 1)
	add("sort-by xs f", "Stable ascending order by (f item).", 2, 2)
	add("group-by xs f", "Group elements by string keys from f.", 2, 2)
	add("pluck xs key", "Read key from each element.", 2, 2)
	add("unique xs", "Keep first occurrence of each distinct item.", 1, 1)
	add("contains xs item", "Test list membership, map key or substring.", 2, 2)
	add("take xs n", "First n elements.", 2, 2)
	add("drop xs n", "Skip first n elements.", 2, 2)
	add("concat lists...", "Concatenate lists.", 0, -1)
	add("range [start] stop [step]", "Integers from start (default 0) up to exclusive stop. Default step 1.", 1, 3)
	add("split text separator", "Split a string into a list.", 2, 2)
	add("join xs separator", "Join strings.", 2, 2)
	add("trim text", "Strip surrounding whitespace.", 1, 1)
	add("lower text", "Convert to lowercase.", 1, 1)
	add("upper text", "Convert to uppercase.", 1, 1)
	add("replace text old new", "Replace all literal occurrences.", 3, 3)
	add("slice text start [end]", "Substring by code point, end exclusive.", 2, 3)
	add("json.parse text", "Decode one JSON value.", 1, 1)
	add("json.stringify x", "Encode JSON with sorted keys.", 1, 1)
	add("print args...", "Append a line to the evaluation output. Return nil.", 0, -1)
	add("assert condition [message]", "Fail if condition is false or nil.", 1, 2)
	add("error message", "Abort evaluation with a message.", 1, 1)
	add("help [name]", "Describe one function or list all functions.", 0, 1)
}

func (m *machine) builtin(op string, a []any) any {
	var x, y any
	if len(a) > 0 {
		x = a[0]
	}
	if len(a) > 1 {
		y = a[1]
	}
	switch op {
	case "+", "*", "-", "/", "%":
		var v any = int64(0)
		if op == "*" {
			v = int64(1)
		} else if op != "+" && len(a) > 1 {
			v = x
			a = a[1:]
		}
		for _, z := range a {
			m.tick(1)
			v = m.calc(op, v, z)
		}
		return v
	case "=", "!=":
		return m.equal(x, y, 0) == (op == "=")
	case "<":
		return m.compare(x, y) < 0
	case ">":
		return m.compare(x, y) > 0
	case "<=":
		return m.compare(x, y) <= 0
	case ">=":
		return m.compare(x, y) >= 0
	case "not":
		return !truth(x)
	case "abs":
		if x == int64(math.MinInt64) {
			m.fail("absolute value overflow")
		}
		if m.real(x) < 0 {
			return m.calc("-", int64(0), x)
		}
		return x
	case "sum", "mean", "min", "max":
		xs := m.list(x)
		m.size(len(xs))
		if len(xs) == 0 && op != "sum" {
			m.fail("%s needs a nonempty list", op)
		}
		if op == "min" || op == "max" {
			v := xs[0]
			for _, z := range xs {
				c := m.compare(z, v)
				if op == "min" && c < 0 || op == "max" && c > 0 {
					v = z
				}
			}
			return v
		}
		v := m.builtin("+", xs)
		if op == "mean" {
			return m.real(v) / float64(len(xs))
		}
		return v
	case "type":
		switch x.(type) {
		case nil:
			return "nil"
		case bool:
			return "boolean"
		case int64:
			return "integer"
		case float64:
			return "float"
		case string:
			return "string"
		case []any:
			return "list"
		case map[string]any:
			return "map"
		default:
			return "function"
		}
	case "str":
		return m.render(x, true)
	case "number":
		return m.number(x)
	case "json.parse":
		dec := json.NewDecoder(strings.NewReader(m.text(x)))
		dec.UseNumber()
		v := m.decode(dec, 0)
		if _, err := dec.Token(); err != io.EOF {
			m.fail("trailing JSON input")
		}
		return v
	case "json.stringify":
		return m.render(x, false)
	case "print":
		for i, v := range a {
			s := m.render(v, true)
			if i > 0 {
				s = " " + s
			}
			if len(s) >= m.MaxOutput-m.out.Len() {
				m.fail("output limit exceeded")
			}
			m.out.WriteString(s)
		}
		if m.out.Len() >= m.MaxOutput {
			m.fail("output limit exceeded")
		}
		m.out.WriteByte('\n')
		return nil
	case "assert":
		if !truth(x) {
			if len(a) == 1 {
				m.fail("assertion failed")
			}
			m.fail("%s", m.text(y))
		}
		return x
	case "error":
		m.fail("%s", m.text(x))
	case "help":
		info := func(k string) any {
			f := m.funcs[k]
			if f == nil {
				m.fail("unknown function %s", k)
			}
			return map[string]any{"name": k, "signature": f.sig, "description": f.desc}
		}
		if len(a) > 0 {
			return info(m.text(x))
		}
		o := map[string]any{}
		for k := range m.funcs {
			o[k] = info(k)
		}
		return m.collection("values", []any{o}, o, nil)
	case "split":
		s, sep := m.text(x), m.text(y)
		n := strings.Count(s, sep) + 1
		if sep == "" {
			n -= 2
		}
		m.size(n)
		out := make([]any, 0, n)
		for _, part := range strings.Split(s, sep) {
			out = append(out, part)
		}
		return out
	case "join":
		sep := m.text(y)
		var b strings.Builder
		for i, v := range m.list(x) {
			if i > 0 {
				m.write(&b, sep)
			}
			m.write(&b, m.text(v))
		}
		return b.String()
	case "trim":
		return strings.TrimSpace(m.text(x))
	case "upper":
		return m.str(strings.ToUpper(m.text(x)))
	case "lower":
		return m.str(strings.ToLower(m.text(x)))
	case "replace":
		s, old, newText := m.text(x), m.text(y), m.text(a[2])
		if delta := len(newText) - len(old); delta > 0 && strings.Count(s, old) > (m.MaxString-len(s))/delta {
			m.fail("string limit exceeded")
		}
		return m.str(strings.ReplaceAll(s, old, newText))
	case "slice":
		s := m.text(x)
		start, end := m.integer(y), int64(utf8.RuneCountInString(s))
		if len(a) == 3 {
			end = m.integer(a[2])
		}
		if start < 0 || end < start || end > int64(utf8.RuneCountInString(s)) {
			m.fail("invalid slice bounds")
		}
		return string([]rune(s)[start:end])
	}
	return m.collection(op, a, x, y)
}
