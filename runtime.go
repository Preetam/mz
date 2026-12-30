// Package mz embeds a capability-based Lisp interpreter.
package mz

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"sync"
)

// Config sets runtime limits. Nonpositive fields select defaults.
type Config struct {
	MaxSteps      int // Work budget, including collection and string processing.
	MaxDepth      int // Parser nesting, evaluation stack and nested values.
	MaxOutput     int // Bytes captured from print.
	MaxCollection int // Elements per collection.
	MaxString     int // Bytes per string.
	MaxSource     int // Bytes per program.
	MaxResources  int // Live resources per session.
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
	funcs  map[string]*procedure
}

// ErrSessionClosed is returned by Eval after Close.
var ErrSessionClosed = errors.New("session closed")

// Session serializes evaluations in one persistent lexical environment.
// Use separate sessions for independent conversations.
type Session struct {
	mu        sync.Mutex
	rt        *Runtime
	root      *environment
	resources Resources
}

type procedure struct {
	description, signature string
	call                   func(*evaluator, []any) any
}

func (*procedure) String() string { return "<function>" }

// New builds a runtime with the standard function catalog.
func New(c Config) *Runtime {
	defaultTo := func(field *int, d int) {
		if *field <= 0 {
			*field = d
		}
	}
	defaultTo(&c.MaxSteps, 1_000_000)
	defaultTo(&c.MaxDepth, 256)
	defaultTo(&c.MaxOutput, 64<<10)
	defaultTo(&c.MaxCollection, 100_000)
	defaultTo(&c.MaxString, 1<<20)
	defaultTo(&c.MaxSource, 1<<20)
	defaultTo(&c.MaxResources, 64)
	r := &Runtime{config: c, funcs: make(map[string]*procedure, len(builtins))}
	for _, b := range builtins {
		name, _, _ := strings.Cut(b.signature, " ")
		r.funcs[name] = &procedure{description: b.description, signature: b.signature, call: b.call}
	}
	return r
}

// Register exposes a Go handler to all sessions starting with their next Eval.
// The first word of signature is the function name, as in "example.double x".
// The remaining words document arguments for help. The handler validates them.
func (r *Runtime) Register(signature, description string, handler Handler) error {
	if handler == nil {
		return errors.New("nil handler")
	}
	return r.RegisterWithResources(signature, description, func(ctx context.Context, _ *Resources, args []any) (any, error) {
		return handler(ctx, args)
	})
}

// RegisterWithResources registers a capability that may create, borrow or
// close session resources. Its signature follows the same rules as Register.
func (r *Runtime) RegisterWithResources(signature, description string, handler ResourceHandler) error {
	signature = strings.TrimSpace(signature)
	name, _, _ := strings.Cut(signature, " ")
	if !validPath(name) || isSpecialForm(name) || strings.ContainsAny(signature, "()\r\n\t") {
		return fmt.Errorf("invalid function signature %q", signature)
	}
	if handler == nil || strings.TrimSpace(description) == "" {
		return fmt.Errorf("function %q requires a handler and description", name)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.funcs[name]; exists {
		return fmt.Errorf("function %q already registered", name)
	}

	// Publish a new map so evaluations can keep their snapshot without
	// holding the runtime lock while calling into host code.
	r.funcs = maps.Clone(r.funcs)
	r.funcs[name] = &procedure{
		signature:   signature,
		description: description,
		call: func(ev *evaluator, args []any) any {
			return ev.callHost(name, handler, args)
		},
	}
	return nil
}

// NewSession creates an isolated environment that shares registered functions.
func (r *Runtime) NewSession() *Session {
	return &Session{
		rt:        r,
		root:      newEnvironment(nil),
		resources: Resources{limit: r.config.MaxResources},
	}
}

// Close waits for any evaluation and closes live resources in reverse order.
// It attempts every cleanup and combines failures with errors.Join.
// Repeated calls are safe. Eval returns an error after Close.
func (s *Session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.root = nil
	return s.resources.closeAfter(0)
}

// Eval runs a program in a temporary session. It closes all resources before
// returning, even handles contained in the result. Use NewSession to reuse them.
func (r *Runtime) Eval(ctx context.Context, src string) (result Result, err error) {
	s := r.NewSession()
	defer func() {
		if closeErr := s.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	return s.Eval(ctx, src)
}

// Eval executes a program under the session lock. Earlier definitions survive later errors.
func (s *Session) Eval(ctx context.Context, src string) (res Result, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.root == nil {
		return res, ErrSessionClosed
	}
	ev := s.rt.newEvaluator(ctx)
	ev.globals = s.root.values
	ev.resources = &s.resources
	body, err := ev.parse(src)
	if err != nil {
		return Result{}, err
	}
	defer recoverEval(&err)
	defer func() { res.Output = ev.out.String() }()
	res.Value = ev.exportValue(ev.sequence(body, s.root))
	return res, nil
}

// Format renders a result for display using the runtime's limits.
func (r *Runtime) Format(ctx context.Context, v any) (text string, err error) {
	ev := r.newEvaluator(ctx)
	defer recoverEval(&err)
	return ev.render(ev.exportValue(v), true), nil
}
