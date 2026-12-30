package mz

import (
	"regexp"
	"strconv"
	"strings"
)

// Closures retain the frame itself so a recursive definition can see its
// own binding once the right-hand side has finished evaluating.
type environment struct {
	outer  *environment
	values map[string]any
}

func newEnvironment(outer *environment) *environment {
	return &environment{outer: outer, values: make(map[string]any)}
}

var forms = map[string]bool{"if": true, "define": true, "lambda": true, "let": true, "do": true, "and": true, "or": true, "->": true}
var identifier = regexp.MustCompile(`^[a-zA-Z_+*/%<>=!?-][a-zA-Z0-9_+*/%<>=!?-]*$`)

func validPath(name string) bool {
	for _, s := range strings.Split(name, ".") {
		_, err := strconv.ParseFloat(s, 64)
		if !identifier.MatchString(s) || s == "nil" || s == "true" || s == "false" || err == nil {
			return false
		}
	}
	return true
}

func (ev *evaluator) name(exp expression) string {
	ev.tick(len(exp.token) / 16)
	if strings.Contains(exp.token, ".") || !validPath(exp.token) || forms[exp.token] {
		ev.fail("invalid binding %q", exp.token)
	}
	return exp.token
}

func truth(v any) bool { return v != nil && v != false }

// A lexical root shadows the entire namespace. A missing field therefore
// never falls back to a host capability with the same dotted spelling.
func (ev *evaluator) lookup(name string, env *environment) any {
	ev.tick(len(name) / 16)
	parts := strings.Split(name, ".")
	for ; env != nil; env = env.outer {
		ev.tick(1)
		if v, ok := env.values[parts[0]]; ok {
			for _, k := range parts[1:] {
				v = ev.get(v, k)
			}
			return v
		}
	}
	if f := ev.funcs[name]; f != nil {
		return f
	}
	ev.fail("undefined symbol %s", name)
	return nil
}

func (ev *evaluator) sequence(expressions []expression, env *environment) any {
	var v any
	for _, exp := range expressions {
		v = ev.eval(exp, env)
	}
	return v
}

// A tail call carries evaluated arguments back to runCall. It never escapes
// into a binding, a collection, or a native handler.
type tailCall struct {
	pos    position
	callee any
	args   []any
}

// Use eval whenever the caller still has work to do with the result.
// Only tail positions can pass an unevaluated call back to the current loop.
func (ev *evaluator) eval(exp expression, env *environment) any {
	return ev.resolve(ev.tailEval(exp, env))
}

func (ev *evaluator) tailSequence(expressions []expression, env *environment) any {
	if len(expressions) == 0 {
		return nil
	}
	ev.sequence(expressions[:len(expressions)-1], env)
	return ev.tailEval(expressions[len(expressions)-1], env)
}

func (ev *evaluator) tailEval(exp expression, env *environment) any {
	old := ev.pos
	ev.pos = exp.position
	ev.depth++
	if ev.depth > ev.MaxDepth {
		ev.fail("evaluation depth limit exceeded")
	}
	defer func() { ev.pos = old; ev.depth-- }()
	ev.tick(1)
	a := exp.children
	switch exp.token {
	case "(":
		if len(a) == 0 {
			ev.fail("empty call")
		}
		if forms[a[0].token] {
			return ev.special(a[0].token, a[1:], env)
		}
		return ev.apply(a, env, nil)
	case "[":
		ev.size(len(a))
		vs := make([]any, len(a))
		for i, y := range a {
			vs[i] = ev.eval(y, env)
		}
		return vs
	case "{":
		ev.size(len(a) / 2)
		o := map[string]any{}
		for i := 0; i < len(a); i += 2 {
			k := ev.text(ev.eval(a[i], env))
			o[k] = ev.eval(a[i+1], env)
		}
		return o
	}
	v := exp.value
	if s, ok := v.(symbol); ok {
		return ev.lookup(string(s), env)
	}
	return v
}

func (ev *evaluator) apply(a []expression, env *environment, args []any) any {
	f := ev.eval(a[0], env)
	ev.size(len(args) + len(a) - 1)
	for _, exp := range a[1:] {
		args = append(args, ev.eval(exp, env))
	}
	return tailCall{ev.pos, f, args}
}

func (ev *evaluator) resolve(v any) any {
	if call, ok := v.(tailCall); ok {
		return ev.runCall(call)
	}
	return v
}

// Higher-order built-ins need a completed result for each callback.
func (ev *evaluator) invoke(v any, args ...any) any {
	return ev.runCall(tailCall{ev.pos, v, args})
}

// A chain of tail calls occupies one depth slot. Charge every iteration,
// including transitions between different mutually recursive functions.
func (ev *evaluator) runCall(call tailCall) any {
	old := ev.pos
	ev.depth++
	defer func() { ev.depth--; ev.pos = old }()
	for {
		ev.pos = call.pos
		ev.tick(1)
		if ev.depth > ev.MaxDepth {
			ev.fail("call depth limit exceeded")
		}
		f, ok := call.callee.(*procedure)
		if !ok {
			ev.fail("expected function, got %T", call.callee)
		}
		result := f.call(ev, call.args)
		next, ok := result.(tailCall)
		if !ok {
			return result
		}
		call = next
	}
}

func (ev *evaluator) arity(name string, n, lo, hi int) {
	if n < lo || hi >= 0 && n > hi {
		ev.fail("wrong argument count for %s (got %d)", name, n)
	}
}

func (ev *evaluator) special(op string, a []expression, env *environment) any {
	switch op {
	case "do":
		return ev.tailSequence(a, env)
	case "define":
		ev.arity(op, len(a), 2, 2)
		key := ev.name(a[0])
		v := ev.eval(a[1], env)
		env.values[key] = v
		return v
	case "lambda":
		ev.arity(op, len(a), 2, -1)
		if a[0].token != "(" {
			ev.fail("expected parameter list")
		}
		var names []string
		seen := map[string]bool{}
		for _, p := range a[0].children {
			k := ev.name(p)
			if seen[k] {
				ev.fail("duplicate parameter %s", k)
			}
			seen[k] = true
			names = append(names, k)
		}
		return &procedure{call: func(ev *evaluator, args []any) any {
			ev.arity("lambda", len(args), len(names), len(names))
			local := newEnvironment(env)
			for i, k := range names {
				ev.tick(1 + len(k)/16)
				local.values[k] = args[i]
			}
			return ev.tailSequence(a[1:], local)
		}}
	case "let":
		ev.arity(op, len(a), 2, -1)
		if a[0].token != "(" {
			ev.fail("expected bindings")
		}
		local := newEnvironment(env)
		for _, b := range a[0].children {
			if b.token != "(" || len(b.children) != 2 {
				ev.fail("expected (name value)")
			}
			k := ev.name(b.children[0])
			local.values[k] = ev.eval(b.children[1], env)
		}
		return ev.tailSequence(a[1:], local)
	case "if":
		ev.arity(op, len(a), 3, 3)
		if truth(ev.eval(a[0], env)) {
			return ev.tailEval(a[1], env)
		}
		return ev.tailEval(a[2], env)
	case "and", "or":
		var v any = op == "and"
		for i, exp := range a {
			if i == len(a)-1 {
				return ev.tailEval(exp, env)
			}
			v = ev.eval(exp, env)
			if truth(v) == (op == "or") {
				break
			}
		}
		return v
	case "->":
		ev.arity(op, len(a), 1, -1)
		if len(a) == 1 {
			return ev.tailEval(a[0], env)
		}
		v := ev.eval(a[0], env)
		for i, exp := range a[1:] {
			ev.pos = exp.position
			if exp.token != "(" || len(exp.children) == 0 {
				ev.fail("expected pipeline call")
			}
			v = ev.apply(exp.children, env, []any{v})
			if i < len(a)-2 {
				v = ev.resolve(v)
			}
		}
		return v
	}
	ev.fail("unknown special form %s", op)
	return nil
}
