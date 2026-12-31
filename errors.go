package mz

import (
	"context"
	"errors"
	"fmt"
)

// Limits unwind past language handlers. Only Eval may turn them into a result.
type limitError string

func (e limitError) Error() string { return string(e) }

// A pointer keeps the language value comparable even for a Go error with a
// slice inside. Only the host chooses which Go errors to expose.
type errorValue struct {
	err    error
	origin *Error
}

func (e *errorValue) Error() string { return e.err.Error() }
func (e *errorValue) Unwrap() error { return e.err }
func (e *errorValue) MarshalJSON() ([]byte, error) {
	return nil, errors.New("cannot encode error as JSON")
}

// finishCleanup is called from a deferred function after recover. Keep the
// original trace and expose both causes if evaluation and cleanup failed.
func (ev *evaluator) finishCleanup(failure any, err error) {
	if failure == nil {
		if err != nil {
			ev.raise(err)
		}
		return
	}
	if f, ok := failure.(evalFailure); ok && err != nil {
		f.err.Cause = errors.Join(f.err.Cause, err)
	}
	panic(failure)
}

// RegisterError exposes a sentinel, for example fs.ErrNotExist as fs.not-found.
func (r *Runtime) RegisterError(name string, err error) error {
	if err == nil {
		return errors.New("nil error")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.bind(name, &errorValue{err: err})
}

func (ev *evaluator) asError(x any) error {
	e, ok := x.(*errorValue)
	if !ok {
		ev.fail("expected error, got %s", typeName(x))
	}
	return e.err
}

var errorBuiltins = []builtin{
	{"errors.new message", "Create a distinct error value.", 1, 1, func(ev *evaluator, a []any) any { return &errorValue{err: errors.New(ev.text(a[0]))} }},
	{"errors.is err target", "Match a sentinel through wrapped errors.", 2, 2, func(ev *evaluator, a []any) any { return errors.Is(ev.asError(a[0]), ev.asError(a[1])) }},
	{"errors.wrap err message", "Add context while preserving the cause.", 2, 2, func(ev *evaluator, a []any) any {
		cause, msg := ev.asError(a[0]), ev.text(a[1])
		if len(cause.Error()) > ev.MaxString-len(msg)-2 {
			ev.raise(limitError("string limit exceeded"))
		}
		ev.str(cause.Error())
		return &errorValue{err: fmt.Errorf("%s: %w", msg, cause)}
	}},
	{"errors.unwrap err", "Get the immediate cause or nil.", 1, 1, func(ev *evaluator, a []any) any {
		if cause := errors.Unwrap(ev.asError(a[0])); cause != nil {
			return &errorValue{err: cause}
		}
		return nil
	}},
}

func (ev *evaluator) try(args []expression, env *environment) any {
	ev.arity("try", len(args), 2, 2)
	c := args[1].children
	if args[1].token != "(" || len(c) < 3 || c[0].token != "catch" {
		ev.fail("expected (catch name body...)")
	}
	name := ev.bindingName(c[1])
	v, err := ev.protect(args[0], env)
	if err == nil {
		return v
	}
	local := newEnvironment(env)
	local.values[name] = &errorValue{err: err.Cause, origin: err}
	return ev.tailSequence(c[2:], local)
}

// Complete the protected expression, including tail calls, before leaving
// the handler. Errors raised by the catch body belong to the next outer try.
func (ev *evaluator) protect(body expression, env *environment) (v any, err *Error) {
	defer func() {
		if p := recover(); p != nil {
			f, ok := p.(evalFailure)
			var limit limitError
			if !ok || ev.ctx.Err() != nil || errors.As(f.err, &limit) || errors.Is(f.err, context.Canceled) || errors.Is(f.err, context.DeadlineExceeded) {
				panic(p)
			}
			err = f.err
		}
	}()
	return ev.eval(body, env), nil
}

func (ev *evaluator) withResource(args []expression, env *environment) any {
	ev.arity("with-resource", len(args), 2, -1)
	pair := args[0].children
	if args[0].token != "(" || len(pair) != 2 {
		ev.fail("expected (name acquisition)")
	}
	name := ev.bindingName(pair[0])
	h := ev.eval(pair[1], env)
	if _, err := ev.resources.index(h); err != nil {
		ev.raise(err)
	}
	defer func() {
		failure := recover()
		var err error
		// An explicit close in the body already invalidated every alias.
		if i, openErr := ev.resources.index(h); openErr == nil {
			err = ev.resources.closeAt(i)
		}
		ev.finishCleanup(failure, err)
	}()
	local := newEnvironment(env)
	local.values[name] = h
	return ev.sequence(args[1:], local)
}
