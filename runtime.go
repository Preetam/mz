// Package mz embeds a capability-based Lisp interpreter.
package mz

import (
	"context"
	"fmt"
	"math"
	"strings"
	"sync"
	"unicode/utf8"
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

type Function struct {
	Description, Signature string
	Handler                func(context.Context, []any) (any, error)
}

type Result struct {
	Value  any
	Output string
}

type Runtime struct {
	mu     sync.RWMutex
	config Config
	funcs  map[string]*function
}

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

type env struct {
	parent *env
	vars   map[string]any
}

func (e *env) child() *env { return &env{e, map[string]any{}} }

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
	if !validPath(name) || forms[name] || r.funcs[name] != nil || f.Handler == nil || f.Description == "" || f.Signature == "" {
		return fmt.Errorf("invalid or duplicate function %q", name)
	}
	r.funcs[name] = &function{f.Description, f.Signature, func(m *machine, args []any) any {
		v, err := f.Handler(m.ctx, m.copy(args, 0).([]any))
		if err != nil {
			m.raise(err)
		}
		m.importing = true
		result := m.copy(v, 0)
		m.importing = false
		return result
	}}
	return nil
}

// NewSession creates an isolated environment that shares registered functions.
func (r *Runtime) NewSession() *Session { return &Session{rt: r, root: (*env)(nil).child()} }

func (s *Session) Close() { s.mu.Lock(); defer s.mu.Unlock(); s.root = nil }

// Eval runs a program in a temporary session.
func (r *Runtime) Eval(ctx context.Context, src string) (Result, error) {
	s := r.NewSession()
	defer s.Close()
	return s.Eval(ctx, src)
}

type machine struct {
	Config
	ctx          context.Context
	pos          position
	steps, depth int
	importing    bool
	out          strings.Builder
	funcs        map[string]*function
}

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
	r := s.rt
	m := &machine{Config: r.config, ctx: ctx, steps: r.config.MaxSteps, pos: position{1, 1}, funcs: map[string]*function{}}
	defer m.catch(&err)
	defer func() { res.Output = m.out.String() }()
	m.tick(0)
	if len(src) > m.MaxSource || !utf8.ValidString(src) {
		m.fail("source too large or invalid UTF-8")
	}
	r.mu.RLock()
	for k, v := range r.funcs {
		m.funcs[k] = v
	}
	r.mu.RUnlock()
	p := parser{m, src, m.pos}
	body := p.read("", 0)
	res.Value = m.copy(m.sequence(body, s.root), 0)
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
	m := &machine{Config: r.config, ctx: ctx, steps: r.config.MaxSteps, pos: position{1, 1}}
	defer m.catch(&err)
	return m.render(m.copy(v, 0), true), nil
}
