package mz

import (
	"encoding/json"
	"io"
	"math"
	"strings"
	"unicode/utf8"
)

// A negative maximum accepts any number of arguments above the minimum.
// Keep the signature used by help next to the arity enforced at call time.
type builtin struct {
	signature        string
	description      string
	minArgs, maxArgs int
	run              func(*evaluator, []any) any
}

var builtins = []builtin{
	{"+ numbers...", "Add numbers.", 0, -1, arithmetic("+")},
	{"* numbers...", "Multiply numbers.", 0, -1, arithmetic("*")},
	{"- x rest...", "Negate x or subtract the remaining numbers.", 1, -1, arithmetic("-")},
	{"/ x y rest...", "Divide from left to right, returning a float.", 2, -1, arithmetic("/")},
	{"% x y", "Integer remainder.", 2, 2, arithmetic("%")},

	{"= x y", "Equal, comparing collections recursively.", 2, 2, func(ev *evaluator, a []any) any { return ev.equal(a[0], a[1], 0) }},
	{"!= x y", "Unequal.", 2, 2, func(ev *evaluator, a []any) any { return !ev.equal(a[0], a[1], 0) }},
	{"< x y", "Less than.", 2, 2, func(ev *evaluator, a []any) any { return ev.compare(a[0], a[1]) < 0 }},
	{"> x y", "Greater than.", 2, 2, func(ev *evaluator, a []any) any { return ev.compare(a[0], a[1]) > 0 }},
	{"<= x y", "Less than or equal.", 2, 2, func(ev *evaluator, a []any) any { return ev.compare(a[0], a[1]) <= 0 }},
	{">= x y", "Greater than or equal.", 2, 2, func(ev *evaluator, a []any) any { return ev.compare(a[0], a[1]) >= 0 }},

	{"not x", "True for nil and false.", 1, 1, func(ev *evaluator, a []any) any { return !truth(a[0]) }},
	{"abs x", "Absolute value.", 1, 1, (*evaluator).abs},
	{"min xs", "Smallest number or string in a list.", 1, 1, aggregate("min")},
	{"max xs", "Largest number or string in a list.", 1, 1, aggregate("max")},
	{"sum xs", "Sum a list of numbers.", 1, 1, aggregate("sum")},
	{"mean xs", "Arithmetic mean of a nonempty list.", 1, 1, aggregate("mean")},

	{"type x", "Return the type name.", 1, 1, func(ev *evaluator, a []any) any { return typeName(a[0]) }},
	{"str x", "Convert a value to display text.", 1, 1, func(ev *evaluator, a []any) any { return ev.render(a[0], true) }},
	{"number x", "Parse numeric text or return a number.", 1, 1, func(ev *evaluator, a []any) any { return ev.number(a[0]) }},

	{"split text separator", "Split a string into a list.", 2, 2, (*evaluator).split},
	{"join xs separator", "Join strings.", 2, 2, (*evaluator).join},
	{"trim text", "Strip surrounding whitespace.", 1, 1, func(ev *evaluator, a []any) any { return strings.TrimSpace(ev.text(a[0])) }},
	{"upper text", "Convert to uppercase.", 1, 1, func(ev *evaluator, a []any) any { return ev.str(strings.ToUpper(ev.text(a[0]))) }},
	{"lower text", "Convert to lowercase.", 1, 1, func(ev *evaluator, a []any) any { return ev.str(strings.ToLower(ev.text(a[0]))) }},
	{"replace text old new", "Replace all literal occurrences.", 3, 3, (*evaluator).replace},
	{"slice text start [end]", "Substring by code point, end exclusive.", 2, 3, (*evaluator).slice},

	{"json.parse text", "Decode one JSON value.", 1, 1, (*evaluator).parseJSON},
	{"json.stringify x", "Encode JSON with sorted keys.", 1, 1, func(ev *evaluator, a []any) any { return ev.render(a[0], false) }},

	{"print args...", "Append a line to the evaluation output. Return nil.", 0, -1, (*evaluator).print},
	{"assert condition [message]", "Fail if condition is false or nil.", 1, 2, (*evaluator).assert},
	{"error message", "Abort evaluation with a message.", 1, 1, (*evaluator).failWithMessage},
	{"help [name]", "Describe a function, list a namespace, or list all functions.", 0, 1, (*evaluator).help},
	{"session.resources", "List open resource IDs and kinds in creation order.", 0, 0, (*evaluator).sessionResources},
	{"resource.close handle", "Close a session resource and invalidate its aliases.", 1, 1, (*evaluator).closeResource},
	{"session.vars", "List top-level bindings by name and type.", 0, 0, (*evaluator).sessionVars},

	{"count xs", "List length, map size or Unicode code point count.", 1, 1, (*evaluator).count},
	{"get xs key", "Read a field or zero-based list index, default nil.", 2, 2, func(ev *evaluator, a []any) any { return ev.get(a[0], a[1]) }},
	{"set xs key value", "Copy and update a map or list.", 3, 3, (*evaluator).set},
	{"merge objects...", "Combine maps, later fields win.", 0, -1, (*evaluator).merge},
	{"keys object", "Return sorted keys.", 1, 1, (*evaluator).keys},
	{"values object", "Return values in sorted key order.", 1, 1, (*evaluator).values},

	{"range [start] stop [step]", "Integers from start (default 0) up to exclusive stop. Default step 1.", 1, 3, (*evaluator).integerRange},
	{"concat lists...", "Concatenate lists.", 0, -1, (*evaluator).concat},
	{"contains xs item", "Test list membership, map key or substring.", 2, 2, (*evaluator).contains},
	{"take xs n", "First n elements.", 2, 2, (*evaluator).take},
	{"drop xs n", "Skip first n elements.", 2, 2, (*evaluator).drop},

	{"reduce xs f initial", "Fold left using (f accumulator item).", 3, 3, (*evaluator).reduce},
	{"group-by xs f", "Group elements by string keys from f.", 2, 2, (*evaluator).groupBy},
	{"sort xs", "Stable ascending order of numbers or strings.", 1, 1, (*evaluator).sorted},
	{"sort-by xs key [order]", "Stable sort by a field name or function. Order is asc (default) or desc.", 2, 3, (*evaluator).sorted},
	{"map xs f", "Apply f to each element.", 2, 2, (*evaluator).mapList},
	{"filter xs predicate", "Keep matching elements.", 2, 2, (*evaluator).filter},
	{"pluck xs key", "Read key from each element.", 2, 2, (*evaluator).pluck},
	{"find xs predicate", "First matching item or nil.", 2, 2, (*evaluator).find},
	{"unique xs", "Keep first occurrence of each distinct item.", 1, 1, (*evaluator).unique},
}

func (b builtin) call(ev *evaluator, args []any) any {
	ev.arity(b.signature, len(args), b.minArgs, b.maxArgs)
	return b.run(ev, args)
}

func arithmetic(op string) func(*evaluator, []any) any {
	return func(ev *evaluator, args []any) any { return ev.arithmetic(op, args) }
}

func aggregate(op string) func(*evaluator, []any) any {
	return func(ev *evaluator, args []any) any { return ev.aggregate(op, ev.list(args[0])) }
}

func (ev *evaluator) abs(args []any) any {
	x := args[0]

	if x == int64(math.MinInt64) {
		ev.fail("absolute value overflow")
	}
	if ev.real(x) < 0 {
		return ev.calc("-", int64(0), x)
	}
	return x
}

func (ev *evaluator) assert(args []any) any {
	if !truth(args[0]) {
		if len(args) == 1 {
			ev.fail("assertion failed")
		}
		ev.fail("%s", ev.text(args[1]))
	}
	return args[0]
}

func (ev *evaluator) failWithMessage(args []any) any {
	ev.fail("%s", ev.text(args[0]))
	return nil
}

func (ev *evaluator) arithmetic(op string, a []any) any {
	var v any = int64(0)
	if op == "*" {
		v = int64(1)
	} else if op != "+" && len(a) > 1 {
		v = a[0]
		a = a[1:]
	}
	for _, z := range a {
		ev.tick(1)
		v = ev.calc(op, v, z)
	}
	return v
}

func (ev *evaluator) aggregate(op string, xs []any) any {
	ev.size(len(xs))
	if len(xs) == 0 && op != "sum" {
		ev.fail("%s needs a nonempty list", op)
	}
	if op == "min" || op == "max" {
		v := xs[0]
		for _, z := range xs {
			c := ev.compare(z, v)
			if op == "min" && c < 0 || op == "max" && c > 0 {
				v = z
			}
		}
		return v
	}
	v := ev.arithmetic("+", xs)
	if op == "mean" {
		return ev.real(v) / float64(len(xs))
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
	case Resource:
		return "resource"
	default:
		return "function"
	}
}

func (ev *evaluator) split(a []any) any {
	s, sep := ev.text(a[0]), ev.text(a[1])
	// Split on an empty separator produces one item per code point.
	var n int
	if sep == "" {
		n = utf8.RuneCountInString(s)
	} else {
		n = strings.Count(s, sep) + 1
	}
	ev.size(n)
	out := make([]any, 0, n)
	for _, part := range strings.Split(s, sep) {
		out = append(out, part)
	}
	return out
}

func (ev *evaluator) join(a []any) any {
	sep := ev.text(a[1])
	var b strings.Builder
	for i, v := range ev.list(a[0]) {
		if i > 0 {
			ev.write(&b, sep)
		}
		ev.write(&b, ev.text(v))
	}
	return b.String()
}

func (ev *evaluator) replace(a []any) any {
	s, old, newText := ev.text(a[0]), ev.text(a[1]), ev.text(a[2])
	// Check expansion before allocating. Division avoids overflowing a product.
	if delta := len(newText) - len(old); delta > 0 && strings.Count(s, old) > (ev.MaxString-len(s))/delta {
		ev.fail("string limit exceeded")
	}
	return ev.str(strings.ReplaceAll(s, old, newText))
}

func (ev *evaluator) slice(a []any) any {
	s := ev.text(a[0])
	length := int64(utf8.RuneCountInString(s))
	start, end := ev.integer(a[1]), length
	if len(a) == 3 {
		end = ev.integer(a[2])
	}
	if start < 0 || end < start || end > length {
		ev.fail("invalid slice bounds")
	}
	return string([]rune(s)[start:end])
}

func (ev *evaluator) parseJSON(a []any) any {
	dec := json.NewDecoder(strings.NewReader(ev.text(a[0])))
	dec.UseNumber()
	v := ev.decode(dec, 0)
	if _, err := dec.Token(); err != io.EOF {
		ev.fail("trailing JSON input")
	}
	return v
}

func (ev *evaluator) print(a []any) any {
	for i, v := range a {
		s := ev.render(v, true)
		if i > 0 {
			s = " " + s
		}
		if len(s) >= ev.MaxOutput-ev.out.Len() {
			ev.fail("output limit exceeded")
		}
		ev.out.WriteString(s)
	}
	if ev.out.Len() >= ev.MaxOutput {
		ev.fail("output limit exceeded")
	}
	ev.out.WriteByte('\n')
	return nil
}

func (p *procedure) describe(name string) map[string]any {
	return map[string]any{
		"name":        name,
		"signature":   "(" + p.signature + ")",
		"description": p.description,
	}
}

func (ev *evaluator) help(args []any) any {
	catalog := ev.funcs
	if len(args) > 0 {
		name := ev.text(args[0])
		if proc, ok := catalog[name]; ok {
			return proc.describe(name)
		}

		// Match complete namespace segments. Filter before sorting so a small
		// namespace can be queried even when the full catalog exceeds the limit.
		prefix := name + "."
		catalog = make(map[string]*procedure)
		for key, proc := range ev.funcs {
			ev.tick(1 + len(key)/16)
			if strings.HasPrefix(key, prefix) {
				if len(catalog) >= ev.MaxCollection {
					ev.fail("collection limit exceeded")
				}
				catalog[key] = proc
			}
		}
		if len(catalog) == 0 {
			ev.fail("unknown function or namespace %q", name)
		}
	}
	names := sortedKeys(ev, catalog)
	entries := make([]any, len(names))
	for i, name := range names {
		entries[i] = catalog[name].describe(name)
	}
	return entries
}

// Inspect bindings without traversing the data or closures they retain.
func (ev *evaluator) sessionVars(_ []any) any {
	names := sortedKeys(ev, ev.globals)
	entries := make([]any, len(names))
	for i, name := range names {
		entries[i] = map[string]any{"name": name, "type": typeName(ev.globals[name])}
	}
	return entries
}
