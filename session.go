package mz

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
)

// ErrSessionClosed is returned by Eval after Close.
var ErrSessionClosed = errors.New("session closed")

// Session serializes evaluations in one persistent lexical environment.
// Use separate sessions for independent conversations.
type Session struct {
	mu        sync.Mutex
	rt        *Runtime
	root      *environment
	resources Resources
	modules   map[string]any
}

// NewSession creates an isolated environment that shares registered functions.
func (r *Runtime) NewSession() *Session {
	return &Session{
		rt:        r,
		root:      newEnvironment(nil),
		modules:   make(map[string]any),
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
	s.modules = nil
	return s.resources.closeAfter(0)
}

// Eval executes a program under the session lock. Earlier definitions survive later errors.
func (s *Session) Eval(ctx context.Context, src string) (Result, error) {
	return s.EvalSource(ctx, "", src)
}

// EvalSource labels source with a virtual filename for diagnostics and
// relative paths. The caller supplies the source. No file is opened here.
func (s *Session) EvalSource(ctx context.Context, name, src string) (res Result, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.root == nil {
		return res, ErrSessionClosed
	}
	ev := s.rt.newEvaluator(ctx)
	ev.pos.file = name
	ev.globals = s.root.values
	ev.resources = &s.resources
	ev.modules = s.modules
	body, err := ev.parse(src)
	if err != nil {
		return Result{}, err
	}
	defer recoverEval(&err)
	defer func() { res.Output = ev.out.String() }()
	res.Value = ev.exportValue(ev.sequence(body, s.root))
	return res, nil
}

var sessionBuiltins = []builtin{
	{"session.resources", "List open resource IDs and kinds in creation order.", 0, 0, (*evaluator).sessionResources},
	{"resource.close handle", "Close a session resource and invalidate its aliases.", 1, 1, (*evaluator).closeResource},
	{"session.vars", "List top-level bindings by name and type.", 0, 0, (*evaluator).sessionVars},
}

// Inspect bindings without traversing the data or closures they retain.
func (ev *evaluator) sessionVars(_ []any) any {
	names := sortedKeys(ev, ev.globals)
	entries := make([]any, len(names))
	for i, name := range names {
		entries[i] = map[string]any{"name": name, "type": typeName(ev.globals[name])}
	}
	return entries
}

func (ev *evaluator) sessionResources(_ []any) any {
	entries := ev.resources.entries
	ev.size(len(entries))
	out := make([]any, len(entries))
	for i, entry := range entries {
		key := entry.handle.key
		out[i] = map[string]any{"id": key.id, "kind": key.kind}
	}
	return out
}

func (ev *evaluator) closeResource(args []any) any {
	if err := ev.resources.Close(args[0]); err != nil {
		ev.raise(err)
	}
	return nil
}

// Names lists the available function names and session bindings for editors.
// It never evaluates user code or copies values out of the session.
func (s *Session) Names() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.root == nil {
		return nil
	}
	s.rt.mu.RLock()
	defer s.rt.mu.RUnlock()
	names := slices.Collect(maps.Keys(s.rt.funcs))
	names = append(names, slices.Collect(maps.Keys(s.root.values))...)
	slices.Sort(names)
	return slices.Compact(names)
}
