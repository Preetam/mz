package mz

// A tail call carries evaluated arguments back to runCall. It never escapes
// into a binding, a collection, or a native handler.
type tailCall struct {
	pos    position
	callee any
	parts  []expression
	args   []any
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

// A tail position yields either a value or a call with evaluated arguments.
// Complete the call only when its caller needs the value.
func (ev *evaluator) complete(result any) any {
	if call, ok := result.(tailCall); ok {
		return ev.runCall(call)
	}
	return result
}

// A chain of tail calls uses one depth slot. Keep the entry and current
// calls for diagnostics without retaining the intermediate frames.
func (ev *evaluator) runCall(entry tailCall) any {
	current := entry
	caller := ev.pos
	ev.callDepth++
	defer func() {
		ev.callDepth--
		ev.pos = caller
		if failure := recover(); failure != nil {
			if f, ok := failure.(evalFailure); ok {
				f.err.traceCall(entry, current)
			}
			panic(failure)
		}
	}()

	ev.pos = entry.pos
	if ev.callDepth > ev.MaxDepth {
		ev.raise(limitError("call depth limit exceeded"))
	}
	for {
		ev.tick(1)
		f := ev.function(current.callee)
		result := f.call(ev, current.args)
		next, ok := result.(tailCall)
		if !ok {
			return result
		}
		current = next
		ev.pos = current.pos
	}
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
