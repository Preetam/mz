package mz

import (
	"encoding/json"
	"io"
	"math"
	"strings"
	"unicode/utf8"
)

// Each registration binds discovery metadata, arity and implementation.
// Handlers can index required arguments directly. A negative maximum means
// variadic. Native functions use the same catalog but validate their own args.
type builtin func(*machine, []any) any

func (r *Runtime) addBuiltin(sig, desc string, minArgs, maxArgs int, handle builtin) {
	name := strings.Fields(sig)[0]
	r.funcs[name] = &function{
		desc: desc, sig: "(" + sig + ")",
		call: func(m *machine, args []any) any {
			m.arity(sig, len(args), minArgs, maxArgs)
			return handle(m, args)
		},
	}
}

func (r *Runtime) builtins() {
	add := r.addBuiltin
	add("+ numbers...", "Add numbers.", 0, -1, func(m *machine, a []any) any {
		return m.arithmetic("+", a)
	})
	add("* numbers...", "Multiply numbers.", 0, -1, func(m *machine, a []any) any {
		return m.arithmetic("*", a)
	})
	add("- x rest...", "Negate x or subtract the remaining numbers.", 1, -1, func(m *machine, a []any) any {
		return m.arithmetic("-", a)
	})
	add("/ x y rest...", "Divide from left to right, returning a float.", 2, -1, func(m *machine, a []any) any {
		return m.arithmetic("/", a)
	})
	add("% x y", "Integer remainder.", 2, 2, func(m *machine, a []any) any {
		return m.arithmetic("%", a)
	})
	add("= x y", "Equal, comparing collections recursively.", 2, 2, func(m *machine, a []any) any {
		return m.equal(a[0], a[1], 0)
	})
	add("!= x y", "Unequal.", 2, 2, func(m *machine, a []any) any {
		return !m.equal(a[0], a[1], 0)
	})
	add("< x y", "Less than.", 2, 2, func(m *machine, a []any) any {
		return m.compare(a[0], a[1]) < 0
	})
	add("> x y", "Greater than.", 2, 2, func(m *machine, a []any) any {
		return m.compare(a[0], a[1]) > 0
	})
	add("<= x y", "Less than or equal.", 2, 2, func(m *machine, a []any) any {
		return m.compare(a[0], a[1]) <= 0
	})
	add(">= x y", "Greater than or equal.", 2, 2, func(m *machine, a []any) any {
		return m.compare(a[0], a[1]) >= 0
	})
	add("not x", "True for nil and false.", 1, 1, func(m *machine, a []any) any {
		return !truth(a[0])
	})
	add("abs x", "Absolute value.", 1, 1, func(m *machine, a []any) any {
		x := a[0]

		if x == int64(math.MinInt64) {
			m.fail("absolute value overflow")
		}
		if m.real(x) < 0 {
			return m.calc("-", int64(0), x)
		}
		return x
	})
	add("min xs", "Smallest number or string in a list.", 1, 1, func(m *machine, a []any) any {
		return m.aggregate("min", m.list(a[0]))
	})
	add("max xs", "Largest number or string in a list.", 1, 1, func(m *machine, a []any) any {
		return m.aggregate("max", m.list(a[0]))
	})
	add("sum xs", "Sum a list of numbers.", 1, 1, func(m *machine, a []any) any {
		return m.aggregate("sum", m.list(a[0]))
	})
	add("mean xs", "Arithmetic mean of a nonempty list.", 1, 1, func(m *machine, a []any) any {
		return m.aggregate("mean", m.list(a[0]))
	})
	add("type x", "Return the type name.", 1, 1, func(m *machine, a []any) any {
		return typeName(a[0])
	})
	add("str x", "Convert a value to display text.", 1, 1, func(m *machine, a []any) any {
		return m.render(a[0], true)
	})
	add("number x", "Parse numeric text or return a number.", 1, 1, func(m *machine, a []any) any {
		return m.number(a[0])
	})

	r.collectionBuiltins()

	add("split text separator", "Split a string into a list.", 2, 2, (*machine).split)
	add("join xs separator", "Join strings.", 2, 2, (*machine).join)
	add("trim text", "Strip surrounding whitespace.", 1, 1, func(m *machine, a []any) any {
		return strings.TrimSpace(m.text(a[0]))
	})
	add("upper text", "Convert to uppercase.", 1, 1, func(m *machine, a []any) any {
		return m.str(strings.ToUpper(m.text(a[0])))
	})
	add("lower text", "Convert to lowercase.", 1, 1, func(m *machine, a []any) any {
		return m.str(strings.ToLower(m.text(a[0])))
	})
	add("replace text old new", "Replace all literal occurrences.", 3, 3, (*machine).replace)
	add("slice text start [end]", "Substring by code point, end exclusive.", 2, 3, (*machine).slice)
	add("json.parse text", "Decode one JSON value.", 1, 1, (*machine).parseJSON)
	add("json.stringify x", "Encode JSON with sorted keys.", 1, 1, func(m *machine, a []any) any {
		return m.render(a[0], false)
	})
	add("print args...", "Append a line to the evaluation output. Return nil.", 0, -1, (*machine).print)
	add("assert condition [message]", "Fail if condition is false or nil.", 1, 2, func(m *machine, a []any) any {
		if !truth(a[0]) {
			if len(a) == 1 {
				m.fail("assertion failed")
			}
			m.fail("%s", m.text(a[1]))
		}
		return a[0]
	})
	add("error message", "Abort evaluation with a message.", 1, 1, func(m *machine, a []any) any {
		m.fail("%s", m.text(a[0]))
		return nil
	})
	add("help [name]", "Describe one function or list all functions.", 0, 1, (*machine).help)
}

func (m *machine) arithmetic(op string, a []any) any {
	var v any = int64(0)
	if op == "*" {
		v = int64(1)
	} else if op != "+" && len(a) > 1 {
		v = a[0]
		a = a[1:]
	}
	for _, z := range a {
		m.tick(1)
		v = m.calc(op, v, z)
	}
	return v
}

func (m *machine) aggregate(op string, xs []any) any {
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
	v := m.arithmetic("+", xs)
	if op == "mean" {
		return m.real(v) / float64(len(xs))
	}
	return v
}

func typeName(x any) string {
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
}

func (m *machine) split(a []any) any {
	s, sep := m.text(a[0]), m.text(a[1])
	// Split on an empty separator produces one item per code point.
	var n int
	if sep == "" {
		n = utf8.RuneCountInString(s)
	} else {
		n = strings.Count(s, sep) + 1
	}
	m.size(n)
	out := make([]any, 0, n)
	for _, part := range strings.Split(s, sep) {
		out = append(out, part)
	}
	return out
}

func (m *machine) join(a []any) any {
	sep := m.text(a[1])
	var b strings.Builder
	for i, v := range m.list(a[0]) {
		if i > 0 {
			m.write(&b, sep)
		}
		m.write(&b, m.text(v))
	}
	return b.String()
}

func (m *machine) replace(a []any) any {
	s, old, newText := m.text(a[0]), m.text(a[1]), m.text(a[2])
	// Check expansion before allocating. Division avoids overflowing a product.
	if delta := len(newText) - len(old); delta > 0 && strings.Count(s, old) > (m.MaxString-len(s))/delta {
		m.fail("string limit exceeded")
	}
	return m.str(strings.ReplaceAll(s, old, newText))
}

func (m *machine) slice(a []any) any {
	s := m.text(a[0])
	length := int64(utf8.RuneCountInString(s))
	start, end := m.integer(a[1]), length
	if len(a) == 3 {
		end = m.integer(a[2])
	}
	if start < 0 || end < start || end > length {
		m.fail("invalid slice bounds")
	}
	return string([]rune(s)[start:end])
}

func (m *machine) parseJSON(a []any) any {
	dec := json.NewDecoder(strings.NewReader(m.text(a[0])))
	dec.UseNumber()
	v := m.decode(dec, 0)
	if _, err := dec.Token(); err != io.EOF {
		m.fail("trailing JSON input")
	}
	return v
}

func (m *machine) print(a []any) any {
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
}

func (m *machine) help(a []any) any {
	info := func(k string) any {
		f := m.funcs[k]
		if f == nil {
			m.fail("unknown function %s", k)
		}
		return map[string]any{"name": k, "signature": f.sig, "description": f.desc}
	}
	if len(a) > 0 {
		return info(m.text(a[0]))
	}

	names := sortedKeys(m, m.funcs)
	entries := make([]any, len(names))
	for i, name := range names {
		entries[i] = info(name)
	}
	return entries
}
