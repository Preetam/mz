package mz

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"math/big"
	"slices"
	"strings"
	"time"
)

// A negative maximum accepts any number of arguments above the minimum.
// Keep the signature used by help next to the arity enforced at call time.
type builtin struct {
	signature        string
	description      string
	minArgs, maxArgs int
	run              func(*evaluator, []any) any
}

var builtins = slices.Concat(
	bitBuiltins, errorBuiltins, coreBuiltins, collectionBuiltins, listBuiltins, mapBuiltins,
	textBuiltins, numberBuiltins, timeBuiltins, csvBuiltins, jsonBuiltins, debugBuiltins, sessionBuiltins,
)

var coreBuiltins = []builtin{
	{"= x y", "Equal, comparing collections recursively.", 2, 2, func(ev *evaluator, a []any) any { return ev.equal(a[0], a[1], 0) }},
	{"!= x y", "Unequal.", 2, 2, func(ev *evaluator, a []any) any { return !ev.equal(a[0], a[1], 0) }},
	{"< x y", "Less than.", 2, 2, func(ev *evaluator, a []any) any { return ev.compare(a[0], a[1]) < 0 }},
	{"> x y", "Greater than.", 2, 2, func(ev *evaluator, a []any) any { return ev.compare(a[0], a[1]) > 0 }},
	{"<= x y", "Less than or equal.", 2, 2, func(ev *evaluator, a []any) any { return ev.compare(a[0], a[1]) <= 0 }},
	{">= x y", "Greater than or equal.", 2, 2, func(ev *evaluator, a []any) any { return ev.compare(a[0], a[1]) >= 0 }},

	{"not x", "True for nil and false.", 1, 1, func(ev *evaluator, a []any) any { return !truth(a[0]) }},
	{"type x", "Return the type name.", 1, 1, func(ev *evaluator, a []any) any { return typeName(a[0]) }},
	{"str values...", "Join display text without separators. With no arguments return an empty string.", 0, -1, (*evaluator).stringify},
	{"number x", "Parse numeric text or return a number.", 1, 1, func(ev *evaluator, a []any) any { return ev.number(a[0]) }},
}

func (b builtin) procedure() (string, *procedure) {
	name, _, _ := strings.Cut(b.signature, " ")
	return name, &procedure{description: b.description, signature: b.signature, call: b.call}
}

func (b builtin) call(ev *evaluator, args []any) any {
	ev.arity(b.signature, len(args), b.minArgs, b.maxArgs)
	return b.run(ev, args)
}

func typeName(x any) string {
	switch x.(type) {
	case *errorValue:
		return "error"
	case nil:
		return "nil"
	case bool:
		return "boolean"
	case time.Time:
		return "time"
	case int64, *big.Int:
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
				ev.checkSize(len(catalog) + 1)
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

//go:embed std/*.mz
var libraryFiles embed.FS

// Bootstrap once, before a host can register capabilities. All runtimes
// share these read-only procedures. Every invocation gets a fresh local
// environment and consumes the caller's evaluation budget.
var standardLibrary, standardBindings = loadStandardLibrary()

func loadStandardLibrary() (map[string]*procedure, map[string]any) {
	catalog := make(map[string]*procedure, len(builtins))
	for _, b := range builtins {
		name, proc := b.procedure()
		if catalog[name] != nil {
			panic("duplicate built-in: " + name)
		}
		catalog[name] = proc
	}
	rt := Runtime{config: Config{}.withDefaults(), funcs: catalog}
	env := newEnvironment(nil)
	env.library = catalog
	paths, err := fs.Glob(libraryFiles, "std/*.mz")
	if err != nil {
		panic(err)
	}
	for _, path := range paths {
		ev := rt.newEvaluator(context.Background())
		data, err := libraryFiles.ReadFile(path)
		if err == nil {
			err = ev.loadDefinitions(string(data), env)
		}
		if err != nil {
			panic(fmt.Errorf("mz: %s: %w", path, err))
		}
	}
	env.values = makeBindings(catalog)
	return catalog, env.values
}

// Library files are ordinary Mazaa definitions with a one-line doc comment.
// Only lambda definitions may run at startup. No application code runs here.
func (ev *evaluator) loadDefinitions(src string, env *environment) (err error) {
	body, err := ev.parse(src)
	if err != nil {
		return err
	}
	defer recoverEval(&err)
	lines := strings.Split(src, "\n")
	for _, def := range body {
		ev.pos = def.position
		parts := def.children
		if def.token != "(" || len(parts) != 3 || parts[0].token != "define" {
			ev.fail("expected (define name (lambda ...))")
		}
		name := ev.bindingName(parts[1])
		if env.library[name] != nil {
			ev.fail("duplicate definition %s", name)
		}
		lambda := parts[2]
		if lambda.token != "(" || len(lambda.children) < 3 || lambda.children[0].token != "lambda" {
			ev.fail("expected lambda for %s", name)
		}
		if def.line < 2 {
			ev.fail("missing description for %s", name)
		}
		doc, ok := strings.CutPrefix(strings.TrimSpace(lines[def.line-2]), ";")
		if !ok || strings.TrimSpace(doc) == "" {
			ev.fail("missing description for %s", name)
		}
		params := lambda.children[1]
		signature := name
		for _, param := range params.children {
			signature += " " + param.token
		}
		proc := ev.lambda(signature, params, lambda.children[2:], env)
		proc.signature = signature
		proc.description = strings.TrimSpace(doc)
		proc.source = lambda.source()
		env.library[name] = proc
	}
	return nil
}

// Reconstruct executable source from the original tokens, preserving escapes
// and literal types without retaining user program text in closures.
func (exp expression) source() string {
	end, compound := closing[exp.token]
	if !compound {
		return exp.token
	}
	parts := make([]string, len(exp.children))
	for i, child := range exp.children {
		parts[i] = child.source()
	}
	return exp.token + strings.Join(parts, " ") + end
}

func (ev *evaluator) source(args []any) any {
	name := ev.text(args[0])
	proc := ev.funcs[name]
	if proc == nil {
		ev.fail("unknown function %q", name)
	}
	if proc.source == "" {
		return nil
	}
	return ev.str(proc.source)
}
