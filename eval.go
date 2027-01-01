package mz

func isSpecialForm(name string) bool {
	switch name {
	case "try", "with-resource", "run", "import", "if", "cond", "define", "lambda", "let", "do", "and", "or", "->":
		return true
	}
	return false
}

func truth(v any) bool { return v != nil && v != false }

// eval always returns a value. In tail position, the caller can instead
// return the result of tailEval directly and let runCall reuse its frame.
func (ev *evaluator) eval(exp expression, env *environment) any {
	return ev.complete(ev.tailEval(exp, env))
}

func (ev *evaluator) sequence(body []expression, env *environment) any {
	return ev.complete(ev.tailSequence(body, env))
}

// Only the last expression can pass a call back to the enclosing function.
func (ev *evaluator) tailSequence(body []expression, env *environment) any {
	if len(body) == 0 {
		return nil
	}
	last := len(body) - 1
	for _, exp := range body[:last] {
		ev.eval(exp, env)
	}
	return ev.tailEval(body[last], env)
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
	defer func() {
		ev.exprDepth--
		ev.pos = old
	}()
	ev.tick(1)
	children := exp.children
	switch exp.token {
	case "(":
		if len(children) == 0 {
			ev.fail("empty call")
		}
		return ev.application(children, env)
	case "[":
		ev.size(len(children))
		list := make([]any, len(children))
		for i, item := range children {
			list[i] = ev.eval(item, env)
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

// Special forms control evaluation of their arguments. Ordinary calls
// evaluate every argument before returning a prepared call.
func (ev *evaluator) application(parts []expression, env *environment) any {
	op, args := parts[0].token, parts[1:]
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
		local := ev.letScope(args[0], env)
		return ev.tailSequence(args[1:], local)
	case "if":
		ev.arity(op, len(args), 3, 3)
		if truth(ev.eval(args[0], env)) {
			return ev.tailEval(args[1], env)
		}
		return ev.tailEval(args[2], env)
	case "cond":
		return ev.cond(args, env)
	case "and", "or":
		return ev.shortCircuit(op, args, env)
	case "->":
		ev.arity(op, len(args), 1, -1)
		return ev.pipeline(args, env)
	}
	return ev.prepareCall(parts, env)
}

func (ev *evaluator) cond(clauses []expression, env *environment) any {
	for _, clause := range clauses {
		if clause.token != "(" || len(clause.children) != 2 {
			ev.pos = clause.position
			ev.fail("cond expects (test result) pairs")
		}
		test, result := clause.children[0], clause.children[1]
		if truth(ev.eval(test, env)) {
			return ev.tailEval(result, env)
		}
	}
	return nil
}

// Each binding extends the previous scope, just like nested lets. A closure
// created by an initializer cannot capture a later binding.
func (ev *evaluator) letScope(bindings expression, outer *environment) *environment {
	if bindings.token != "(" {
		ev.fail("expected bindings")
	}
	if len(bindings.children) == 0 {
		return newEnvironment(outer)
	}
	local := outer
	seen := make(map[string]bool)
	for _, binding := range bindings.children {
		if binding.token != "(" || len(binding.children) != 2 {
			ev.fail("expected (name value)")
		}
		name := ev.bindingName(binding.children[0])
		if seen[name] {
			ev.pos = binding.position
			ev.fail("duplicate binding %s", name)
		}
		seen[name] = true
		value := ev.eval(binding.children[1], local)
		local = newEnvironment(local)
		local.values[name] = value
	}
	return local
}

func (ev *evaluator) shortCircuit(op string, args []expression, env *environment) any {
	if len(args) == 0 {
		return op == "and"
	}
	stopOn := op == "or"
	last := len(args) - 1
	for _, arg := range args[:last] {
		value := ev.eval(arg, env)
		if truth(value) == stopOn {
			return value
		}
	}
	return ev.tailEval(args[last], env)
}

// Every stage needs the preceding value. Leave the final result in tail
// position, including the input itself when the pipeline has no stages.
func (ev *evaluator) pipeline(args []expression, env *environment) any {
	result := ev.tailEval(args[0], env)
	for _, stage := range args[1:] {
		value := ev.complete(result)
		if env.library == nil {
			ev.pos = stage.position
		}
		if stage.token != "(" || len(stage.children) == 0 {
			ev.fail("expected pipeline call")
		}
		result = ev.prepareCall(stage.children, env, value)
	}
	return result
}
