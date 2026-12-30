package mz

import "slices"

var debugBuiltins = []builtin{
	{"print args...", "Append a line to the evaluation output. Return nil.", 0, -1, (*evaluator).print},
	{"assert condition [message]", "Fail if condition is false or nil.", 1, 2, (*evaluator).assert},
	{"error value", "Raise an error or message.", 1, 1, (*evaluator).failWithMessage},
	{"source name", "Return a Mazaa library lambda as text, or nil for native code.", 1, 1, (*evaluator).source},
	{"examples [name]", "List example names or return the source of a runnable program.", 0, 1, (*evaluator).examples},
	{"help [name]", "Describe a function, list a namespace, or list all functions.", 0, 1, (*evaluator).help},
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
	if e, ok := args[0].(*errorValue); ok {
		if e.origin != nil {
			// A saved error can be raised repeatedly. Never append to its original trace.
			loc := *e.origin
			loc.Trace = slices.Clone(loc.Trace)
			panic(evalFailure{&loc})
		}
		ev.raise(e.err)
	}
	ev.fail("%s", ev.text(args[0]))
	return nil
}

func (ev *evaluator) print(a []any) any {
	for i, v := range a {
		s := ev.render(v, true)
		if i > 0 {
			s = " " + s
		}
		if len(s) >= ev.MaxOutput-ev.out.Len() {
			ev.raise(limitError("output limit exceeded"))
		}
		ev.out.WriteString(s)
	}
	if ev.out.Len() >= ev.MaxOutput {
		ev.raise(limitError("output limit exceeded"))
	}
	ev.out.WriteByte('\n')
	return nil
}
