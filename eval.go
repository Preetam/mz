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

func isSpecialForm(name string) bool {
	switch name {
	case "if", "define", "lambda", "let", "do", "and", "or", "->":
		return true
	}
	return false
}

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

func (ev *evaluator) bindingName(exp expression) string {
	ev.tick(len(exp.token) / 16)
	if strings.Contains(exp.token, ".") || !validPath(exp.token) || isSpecialForm(exp.token) {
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
	result := ev.tailEval(exp, env)
	if call, ok := result.(tailCall); ok {
		return ev.runCall(call)
	}
	return result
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
	children := exp.children
	switch exp.token {
	case "(":
		if len(children) == 0 {
			ev.fail("empty call")
		}
		if isSpecialForm(children[0].token) {
			return ev.special(children[0].token, children[1:], env)
		}
		return ev.prepareCall(children, env)
	case "[":
		ev.size(len(children))
		list := make([]any, len(children))
		for i, y := range children {
			list[i] = ev.eval(y, env)
		}
		return list
	case "{":
		ev.size(len(children) / 2)
		object := make(map[string]any, len(children)/2)
		for i := 0; i < len(children); i += 2 {
			k := ev.text(ev.eval(children[i], env))
			object[k] = ev.eval(children[i+1], env)
		}
		return object
	}
	v := exp.value
	if s, ok := v.(symbol); ok {
		return ev.lookup(string(s), env)
	}
	return v
}

// Evaluate arguments left to right. Pipeline stages supply the first
// argument as an already computed value, which may itself be nil.
func (ev *evaluator) prepareCall(parts []expression, env *environment, prefix ...any) tailCall {
	callee := ev.eval(parts[0], env)
	n := len(prefix) + len(parts) - 1
	ev.size(n)
	args := make([]any, len(prefix), n)
	copy(args, prefix)
	for _, arg := range parts[1:] {
		args = append(args, ev.eval(arg, env))
	}
	return tailCall{pos: ev.pos, callee: callee, args: args}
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
	switch {
	case n >= lo && (hi < 0 || n <= hi):
		return
	case hi == lo:
		ev.fail("%s expects %d arguments, got %d", name, lo, n)
	case hi < 0:
		ev.fail("%s expects at least %d arguments, got %d", name, lo, n)
	default:
		ev.fail("%s expects %d to %d arguments, got %d", name, lo, hi, n)
	}
}

func (ev *evaluator) special(op string, args []expression, env *environment) any {
	switch op {
	case "do":
		return ev.tailSequence(args, env)
	case "define":
		ev.arity(op, len(args), 2, 2)
		key := ev.bindingName(args[0])
		v := ev.eval(args[1], env)
		env.values[key] = v
		return v
	case "lambda":
		ev.arity(op, len(args), 2, -1)
		return ev.lambda(args[0], args[1:], env)
	case "let":
		ev.arity(op, len(args), 2, -1)
		if args[0].token != "(" {
			ev.fail("expected bindings")
		}
		local := newEnvironment(env)
		for _, b := range args[0].children {
			if b.token != "(" || len(b.children) != 2 {
				ev.fail("expected (name value)")
			}
			k := ev.bindingName(b.children[0])
			local.values[k] = ev.eval(b.children[1], env)
		}
		return ev.tailSequence(args[1:], local)
	case "if":
		ev.arity(op, len(args), 3, 3)
		if truth(ev.eval(args[0], env)) {
			return ev.tailEval(args[1], env)
		}
		return ev.tailEval(args[2], env)
	case "and", "or":
		var v any = op == "and"
		for i, exp := range args {
			if i == len(args)-1 {
				return ev.tailEval(exp, env)
			}
			v = ev.eval(exp, env)
			if truth(v) == (op == "or") {
				break
			}
		}
		return v
	case "->":
		ev.arity(op, len(args), 1, -1)
		if len(args) == 1 {
			return ev.tailEval(args[0], env)
		}
		value := ev.eval(args[0], env)
		for i := 1; i < len(args); i++ {
			stage := args[i]
			ev.pos = stage.position
			if stage.token != "(" || len(stage.children) == 0 {
				ev.fail("expected pipeline call")
			}
			call := ev.prepareCall(stage.children, env, value)
			if i == len(args)-1 {
				return call
			}
			value = ev.runCall(call)
		}
	}
	ev.fail("unknown special form %s", op)
	return nil
}

// Capture the lexical environment, but always use the evaluator supplied
// by the caller. A saved closure must not retain a previous Eval's context.
func (ev *evaluator) lambda(params expression, body []expression, env *environment) *procedure {
	if params.token != "(" {
		ev.fail("expected parameter list")
	}
	names := make([]string, 0, len(params.children))
	seen := map[string]bool{}
	for _, p := range params.children {
		name := ev.bindingName(p)
		if seen[name] {
			ev.fail("duplicate parameter %s", name)
		}
		seen[name] = true
		names = append(names, name)
	}
	return &procedure{call: func(ev *evaluator, args []any) any {
		ev.arity("lambda", len(args), len(names), len(names))
		local := newEnvironment(env)
		for i, name := range names {
			ev.tick(1 + len(name)/16)
			local.values[name] = args[i]
		}
		return ev.tailSequence(body, local)
	}}
}
