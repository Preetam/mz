package mz

import (
	"encoding/json"
	"io"
	"slices"
	"strings"
)

// A negative maximum accepts any number of arguments above the minimum.
// Keep the signature used by help next to the arity enforced at call time.
type builtin struct {
	signature        string
	description      string
	minArgs, maxArgs int
	run              func(*evaluator, []any) any
}

var builtins = slices.Concat(coreBuiltins, listBuiltins, mapBuiltins, textBuiltins, numberBuiltins)

var coreBuiltins = []builtin{
	{"= x y", "Equal, comparing collections recursively.", 2, 2, func(ev *evaluator, a []any) any { return ev.equal(a[0], a[1], 0) }},
	{"!= x y", "Unequal.", 2, 2, func(ev *evaluator, a []any) any { return !ev.equal(a[0], a[1], 0) }},
	{"< x y", "Less than.", 2, 2, func(ev *evaluator, a []any) any { return ev.compare(a[0], a[1]) < 0 }},
	{"> x y", "Greater than.", 2, 2, func(ev *evaluator, a []any) any { return ev.compare(a[0], a[1]) > 0 }},
	{"<= x y", "Less than or equal.", 2, 2, func(ev *evaluator, a []any) any { return ev.compare(a[0], a[1]) <= 0 }},
	{">= x y", "Greater than or equal.", 2, 2, func(ev *evaluator, a []any) any { return ev.compare(a[0], a[1]) >= 0 }},

	{"not x", "True for nil and false.", 1, 1, func(ev *evaluator, a []any) any { return !truth(a[0]) }},
	{"type x", "Return the type name.", 1, 1, func(ev *evaluator, a []any) any { return typeName(a[0]) }},
	{"str x", "Convert a value to display text.", 1, 1, func(ev *evaluator, a []any) any { return ev.render(a[0], true) }},
	{"number x", "Parse numeric text or return a number.", 1, 1, func(ev *evaluator, a []any) any { return ev.number(a[0]) }},

	{"json.parse text", "Decode one JSON value.", 1, 1, (*evaluator).parseJSON},
	{"json.stringify x", "Encode JSON with sorted keys.", 1, 1, func(ev *evaluator, a []any) any { return ev.render(a[0], false) }},

	{"print args...", "Append a line to the evaluation output. Return nil.", 0, -1, (*evaluator).print},
	{"assert condition [message]", "Fail if condition is false or nil.", 1, 2, (*evaluator).assert},
	{"error message", "Abort evaluation with a message.", 1, 1, (*evaluator).failWithMessage},
	{"help [name]", "Describe a function, list a namespace, or list all functions.", 0, 1, (*evaluator).help},
	{"session.resources", "List open resource IDs and kinds in creation order.", 0, 0, (*evaluator).sessionResources},
	{"resource.close handle", "Close a session resource and invalidate its aliases.", 1, 1, (*evaluator).closeResource},
	{"session.vars", "List top-level bindings by name and type.", 0, 0, (*evaluator).sessionVars},

	{"contains xs item", "Test list membership, map key or substring.", 2, 2, (*evaluator).contains},
	{"count xs", "List length, map size or Unicode code point count.", 1, 1, (*evaluator).count},
	{"get xs key", "Read a field or zero-based list index, default nil.", 2, 2, func(ev *evaluator, a []any) any { return ev.get(a[0], a[1]) }},
	{"set xs key value", "Copy and update a map or list.", 3, 3, (*evaluator).set},
}

func (b builtin) call(ev *evaluator, args []any) any {
	ev.arity(b.signature, len(args), b.minArgs, b.maxArgs)
	return b.run(ev, args)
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
