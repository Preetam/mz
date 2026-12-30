package mz

func isSpecialForm(name string) bool {
	switch name {
	case "try", "with-resource", "run", "import", "if", "define", "lambda", "let", "do", "and", "or", "->":
		return true
	}
	return false
}

func truth(v any) bool { return v != nil && v != false }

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
	parts  []expression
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

// The parser bounds each expression tree. Recursive calls can stack many
// trees, so also bound the total number of pending expressions on Go's stack.
const maxPendingExpressions = 4096

func (ev *evaluator) tailEval(exp expression, env *environment) any {
	old := ev.pos
	// Keep the call site for errors inside an embedded definition.
	if env.library == nil {
		ev.pos = exp.position
	}
	if ev.exprDepth >= maxPendingExpressions {
		ev.raise(limitError("pending expression depth limit exceeded"))
	}
	ev.exprDepth++
	defer func() { ev.pos = old; ev.exprDepth-- }()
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
	if env.library != nil {
		parts = nil
	}
	return tailCall{pos: ev.pos, callee: callee, args: args, parts: parts}
}

// Higher-order built-ins need a completed result for each callback.
func (ev *evaluator) invoke(v any, args ...any) any {
	return ev.runCall(tailCall{pos: ev.pos, callee: v, args: args})
}

// A chain of tail calls occupies one depth slot. Charge every iteration,
// including transitions between different mutually recursive functions.
func (ev *evaluator) runCall(call tailCall) any {
	old := ev.pos
	ev.callDepth++
	defer ev.finishCall(old, call, &call)
	if ev.callDepth > ev.MaxDepth {
		ev.pos = call.pos
		ev.raise(limitError("call depth limit exceeded"))
	}
	for {
		ev.pos = call.pos
		ev.tick(1)
		f := ev.function(call.callee)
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
	case "try":
		return ev.try(args, env)
	case "with-resource":
		return ev.withResource(args, env)
	case "run", "import":
		return ev.load(op, args, env)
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
		return ev.lambda("lambda", args[0], args[1:], env)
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
			if _, exists := local.values[k]; exists {
				ev.pos = b.position
				ev.fail("duplicate binding %s", k)
			}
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
			if env.library == nil {
				ev.pos = stage.position
			}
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
func (ev *evaluator) lambda(signature string, params expression, body []expression, env *environment) *procedure {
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
		ev.arity(signature, len(args), len(names), len(names))
		local := newEnvironment(env)
		for i, name := range names {
			ev.tick(1 + len(name)/16)
			local.values[name] = args[i]
		}
		return ev.tailSequence(body, local)
	}}
}
