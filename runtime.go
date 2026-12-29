// Package mz embeds a capability-based Lisp interpreter.
package mz

import (
	"context"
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
	r.builtins()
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
	v, err := f.Handler(m.ctx, m.exportValue(args).([]any))
	if err != nil {
		m.raise(err)
	}
	return m.importValue(v)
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
	return &machine{Config: r.config, ctx: ctx, steps: r.config.MaxSteps, pos: position{1, 1}, funcs: r.funcs}
}

// Interpreter errors unwind to Eval or Format. Capture the source position
// before deferred cleanup restores the caller's position.
func (m *machine) raise(err error)              { panic(&Error{m.pos.line, m.pos.col, err, false}) }
func (m *machine) fail(format string, a ...any) { m.raise(fmt.Errorf(format, a...)) }
func (m *machine) incomplete(msg string) {
	panic(&Error{m.pos.line, m.pos.col, fmt.Errorf("%s", msg), true})
}

func (m *machine) tick(n int) {
	if err := m.ctx.Err(); err != nil {
		m.raise(err)
	}
	if n > m.steps {
		m.fail("step limit exceeded")
	}
	m.steps -= n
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
		return res, fmt.Errorf("session closed")
	}
	m := s.rt.newMachine(ctx)
	defer m.catch(&err)
	defer func() { res.Output = m.out.String() }()
	body := m.parse(src)
	res.Value = m.exportValue(m.sequence(body, s.root))
	return res, nil
}

func (m *machine) catch(err *error) {
	// Unwind interpreter errors at the evaluation boundary.
	if v := recover(); v != nil {
		if e, ok := v.(*Error); ok {
			*err = e
		} else {
			*err = fmt.Errorf("%d:%d: evaluation failed: %v", m.pos.line, m.pos.col, v)
		}
	}
}

// Format renders a result for display using the runtime's limits.
func (r *Runtime) Format(ctx context.Context, v any) (text string, err error) {
	m := r.newMachine(ctx)
	defer m.catch(&err)
	return m.render(m.exportValue(v), true), nil
}
