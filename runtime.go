// Package mz embeds a capability-based Lisp interpreter.
package mz

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"strings"
	"sync"
)

// Config sets per-evaluation limits. Nonpositive fields select defaults.
type Config struct {
	MaxSteps      int // Work budget, including collection and string processing.
	MaxDepth      int // Parser nesting, evaluation stack and nested values.
	MaxOutput     int // Bytes captured from print.
	MaxCollection int // Elements per collection.
	MaxString     int // Bytes per string.
	MaxSource     int // Bytes per program.
}

// Function describes a trusted host capability. Handler receives private copies
// of collection arguments and must validate its arguments and honor cancellation.
// Different sessions may call it concurrently. It must not re-enter its session.
type Function struct {
	Description, Signature string
	Handler                func(context.Context, []any) (any, error)
}

// Result contains the final value and captured print output. Output remains
// available on failure. The caller owns all maps and slices in Value.
type Result struct {
	Value  any
	Output string
}

// Runtime shares limits and registered capabilities across isolated sessions.
// Construct it with New. Its methods are safe for concurrent use.
type Runtime struct {
	mu     sync.RWMutex
	config Config
	funcs  map[string]*function
}

// Session serializes evaluations in one persistent lexical environment.
// Use separate sessions for independent conversations.
type Session struct {
	mu   sync.Mutex
	rt   *Runtime
	root *env
}

type function struct {
	desc, sig string
	call      func(*machine, []any) any
}

func (*function) String() string { return "<function>" }

// New builds a runtime with the standard function catalog.
func New(c Config) *Runtime {
	defaultTo := func(field *int, d int) {
		if *field <= 0 {
			*field = d
		}
	}
	defaultTo(&c.MaxSteps, 1_000_000)
	defaultTo(&c.MaxDepth, 256)
	defaultTo(&c.MaxOutput, 65536)
	defaultTo(&c.MaxCollection, 100000)
	defaultTo(&c.MaxString, 1<<20)
	defaultTo(&c.MaxSource, 1<<20)
	r := &Runtime{config: c, funcs: map[string]*function{}}
	r.installBuiltins()
	return r
}

// Register exposes a trusted handler. Signatures document usage and are not parsed.
func (r *Runtime) Register(name string, f Function) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !validPath(name) || forms[name] {
		return fmt.Errorf("invalid function name %q", name)
	}
	if r.funcs[name] != nil {
		return fmt.Errorf("function %q already registered", name)
	}
	if f.Handler == nil || f.Description == "" || f.Signature == "" {
		return fmt.Errorf("function %q requires a handler, description and signature", name)
	}

	// Registration is rare. Publish a new map so every running program keeps
	// a consistent catalog without copying it on each Eval or locking in callbacks.
	r.funcs = maps.Clone(r.funcs)
	r.funcs[name] = &function{desc: f.Description, sig: f.Signature, call: f.invoke}
	return nil
}

// This is the sole crossing point for native calls. No handler can mutate
// an argument retained by a closure or inject a closure from another session.
func (f Function) invoke(m *machine, args []any) any {
	v, err := f.call(m.ctx, m.exportValue(args).([]any))
	if err != nil {
		m.raise(err)
	}
	return m.importValue(v)
}

// Keep recovery local to the host callback. Conversion and interpreter bugs
// must remain visible to Go tests and fuzzers.
func (f Function) call(ctx context.Context, args []any) (value any, err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("handler %s panicked: %v", f.Signature, v)
		}
	}()
	return f.Handler(ctx, args)
}

// NewSession creates an isolated environment that shares registered functions.
func (r *Runtime) NewSession() *Session { return &Session{rt: r, root: newEnv(nil)} }

// Close waits for the current evaluation and releases the session's bindings.
// Repeated calls are safe. Eval returns an error after Close.
func (s *Session) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.root = nil
}

// Eval runs a program in a temporary session.
func (r *Runtime) Eval(ctx context.Context, src string) (Result, error) {
	s := r.NewSession()
	defer s.Close()
	return s.Eval(ctx, src)
}

// A machine lives for one evaluation. Closures capture environments only,
// so invoking a saved function always uses the current budget and context.
type machine struct {
	Config
	ctx          context.Context
	pos          position
	steps, depth int
	out          strings.Builder
	funcs        map[string]*function
}

func (r *Runtime) newMachine(ctx context.Context) *machine {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return &machine{
		Config: r.config,
		ctx:    ctx,
		steps:  r.config.MaxSteps,
		pos:    position{line: 1, col: 1},
		funcs:  r.funcs,
	}
}

// Like encoding/json, recursive evaluation uses a private panic type to
// unwind through callbacks (including sort comparators) that cannot return
// errors. Only this type is translated back into an error at the API boundary.
type evalFailure struct{ err *Error }

func (m *machine) raise(err error) {
	panic(evalFailure{m.pos.wrap(err)})
}

func (m *machine) fail(format string, args ...any) {
	m.raise(fmt.Errorf(format, args...))
}

func recoverEval(err *error) {
	if v := recover(); v != nil {
		failure, ok := v.(evalFailure)
		if !ok {
			panic(v)
		}
		*err = failure.err
	}
}

func (m *machine) charge(n int) error {
	if err := m.ctx.Err(); err != nil {
		return err
	}
	if n > m.steps {
		return errors.New("step limit exceeded")
	}
	m.steps -= n
	return nil
}

func (m *machine) tick(n int) {
	if err := m.charge(n); err != nil {
		m.raise(err)
	}
}

func (m *machine) size(n int) {
	if n > m.MaxCollection || n < 0 {
		m.fail("collection limit exceeded")
	}
	m.tick(n)
}

func (m *machine) str(s string) string {
	if len(s) > m.MaxString {
		m.fail("string limit exceeded")
	}
	m.tick(len(s) / 16)
	return s
}

func (m *machine) finite(n float64) float64 {
	if math.IsInf(n, 0) || math.IsNaN(n) {
		m.fail("non-finite number")
	}
	return n
}

// Eval executes a program under the session lock. Earlier definitions survive later errors.
func (s *Session) Eval(ctx context.Context, src string) (res Result, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.root == nil {
		return res, errors.New("session closed")
	}
	m := s.rt.newMachine(ctx)
	body, err := m.parse(src)
	if err != nil {
		return Result{}, err
	}
	defer recoverEval(&err)
	defer func() { res.Output = m.out.String() }()
	res.Value = m.exportValue(m.sequence(body, s.root))
	return res, nil
}

// Format renders a result for display using the runtime's limits.
func (r *Runtime) Format(ctx context.Context, v any) (text string, err error) {
	m := r.newMachine(ctx)
	defer recoverEval(&err)
	return m.render(m.exportValue(v), true), nil
}
