package mz

import (
	"fmt"
	"regexp"
	"strings"
)

// Error reports a one-based line and Unicode code-point column. Incomplete
// tells the REPL that a closing delimiter or quote is still expected.
type Error struct {
	File         string
	Line, Column int
	Cause        error
	Incomplete   bool
	Argument     int     // One-based argument index when known.
	Trace        []Frame // Innermost first. Tail calls reuse a frame.
}

// Frame identifies a call site in a Mazaa program.
type Frame struct {
	Function, File string
	Line, Column   int
}

func location(file string, line, col int) string {
	if file != "" {
		file += ":"
	}
	return fmt.Sprintf("%s%d:%d", file, line, col)
}

func (e *Error) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %v", location(e.File, e.Line, e.Column), e.Cause)
	for _, f := range e.Trace {
		fmt.Fprintf(&b, "\n  in %s at %s", f.Function, location(f.File, f.Line, f.Column))
	}
	return b.String()
}

func (e *Error) Unwrap() error { return e.Cause }

func (ev *evaluator) badArgument(n int, want string, v any) {
	err := ev.pos.wrap(fmt.Errorf("argument %d expected %s, got %s", n, want, typeName(v)))
	err.Argument = n
	panic(evalFailure{err})
}

func (e *Error) traceCall(entry, current tailCall) {
	if len(e.Trace) == 0 && e.Argument > 0 && current.parts != nil {
		// A pipeline supplies one implicit argument before the written ones.
		i := e.Argument
		if len(current.parts) == len(current.args) {
			i--
		}
		if i > 0 && i < len(current.parts) {
			pos := current.parts[i].position
			e.File, e.Line, e.Column = pos.file, pos.line, pos.col
		}
	}
	e.addFrame(current)
	if entry.pos != current.pos {
		e.addFrame(entry)
	}
}

func (e *Error) addFrame(c tailCall) {
	if len(e.Trace) >= 8 {
		return
	}
	name := ""
	if len(c.parts) > 0 {
		if sym, ok := c.parts[0].value.(symbol); ok {
			name = string(sym)
		}
	}
	if name == "" {
		if f, ok := c.callee.(*procedure); ok {
			name, _, _ = strings.Cut(f.signature, " ")
		}
	}
	if name == "" || len(name) > 80 {
		name = "lambda"
	}
	e.Trace = append(e.Trace, Frame{name, c.pos.file, c.pos.line, c.pos.col})
}

// Only suggest a rewrite for one operator between two numeric literals.
// This runs after lookup fails, so identifiers and parsing are unchanged.
const decimalLiteral = `[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?`

var infixArithmetic = regexp.MustCompile(`^(` + decimalLiteral + `)([-+*/])(` + decimalLiteral + `)$`)

// Suggest a unique catalog spelling one insertion, deletion, replacement
// or adjacent transposition away. Identifiers are ASCII.
func (ev *evaluator) undefined(name string) {
	if len(name) < 3 || len(name) > 80 {
		ev.fail("undefined symbol %s", name)
	}
	if parts := infixArithmetic.FindStringSubmatch(name); parts != nil {
		ev.fail("undefined symbol %s (did you mean (%s %s %s)?)", name, parts[2], parts[1], parts[3])
	}
	if len(ev.funcs) <= 512 && ev.steps > len(ev.funcs) {
		ev.tick(len(ev.funcs))
		hint := ""
		for candidate := range ev.funcs {
			if oneEdit(name, candidate) {
				if hint != "" {
					hint = ""
					break
				}
				hint = candidate
			}
		}
		if hint != "" {
			ev.fail("undefined symbol %s (did you mean %s?)", name, hint)
		}
	}
	ev.fail("undefined symbol %s", name)
}

func oneEdit(a, b string) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	if len(b)-len(a) > 1 {
		return false
	}
	for len(a) > 0 && a[0] == b[0] {
		a, b = a[1:], b[1:]
	}
	if len(a) < len(b) {
		return a == b[1:]
	}
	return len(a) > 0 && a[1:] == b[1:] || len(a) > 1 && a[0] == b[1] && a[1] == b[0] && a[2:] == b[2:]
}
