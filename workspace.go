package mz

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
	"unicode/utf8"
)

// Workspace supplies text files under one virtual root. Names are clean,
// slash-separated, and relative to the root ("." for the root directory).
// Implementations shared across sessions must support concurrent calls.
// Bound reads in bytes and directory listings in entries before allocating.
type Workspace interface {
	Read(ctx context.Context, name string, maxBytes int) (string, error)
	Write(ctx context.Context, name, text string) error
	Remove(ctx context.Context, name string) error
	List(ctx context.Context, name string, maxEntries int) ([]string, error)
}

// ErrWorkspaceLimit indicates that a read or listing exceeded its budget.
var ErrWorkspaceLimit error = limitError("workspace limit exceeded")

func (r *Runtime) installWorkspace() {
	r.config.Workspace = guardedWorkspace{r.config.Workspace}
	r.funcs = maps.Clone(r.funcs)
	for _, b := range []builtin{
		{"fs.read path", "Read UTF-8 text.", 1, 1, func(ev *evaluator, a []any) any { return ev.readFile(ev.filename(a[0]), ev.MaxString) }},
		{"fs.write path text", "Write UTF-8 text, returning nil.", 2, 2, func(ev *evaluator, a []any) any {
			if err := ev.Workspace.Write(ev.ctx, ev.filename(a[0]), ev.text(a[1])); err != nil {
				ev.raise(err)
			}
			return nil
		}},
		{"fs.remove path", "Remove a file.", 1, 1, func(ev *evaluator, a []any) any {
			if err := ev.Workspace.Remove(ev.ctx, ev.filename(a[0])); err != nil {
				ev.raise(err)
			}
			return nil
		}},
		{"fs.list path", "List child names in sorted order.", 1, 1, func(ev *evaluator, a []any) any {
			names, err := ev.Workspace.List(ev.ctx, ev.filename(a[0]), ev.MaxCollection)
			if err != nil {
				ev.raise(err)
			}
			out := ev.importValue(names).([]any)
			slices.SortFunc(out, ev.compare)
			return out
		}},
	} {
		name, _, _ := strings.Cut(b.signature, " ")
		p := &procedure{signature: b.signature, description: b.description, call: b.call}
		if err := r.bind(name, p); err != nil {
			panic(err)
		}
		r.funcs[name] = p
	}
	if err := r.RegisterError("fs.not-found", fs.ErrNotExist); err != nil {
		panic(err)
	}
	if err := r.RegisterError("fs.permission", fs.ErrPermission); err != nil {
		panic(err)
	}
}

// Source positions stay with closures, so a module's relative paths keep
// their original meaning when the closure is called in a later evaluation.
func (ev *evaluator) filename(x any) string {
	name := ev.text(x)
	if name == "" || strings.ContainsAny(name, "\\\x00") {
		ev.raise(fs.ErrInvalid)
	}
	if strings.HasPrefix(name, "/") {
		name = strings.TrimLeft(name, "/")
	} else {
		name = path.Join(path.Dir(ev.pos.file), name)
	}
	name = path.Clean(name)
	if !fs.ValidPath(name) {
		ev.raise(fs.ErrPermission)
	}
	return ev.str(name)
}

func (ev *evaluator) readFile(name string, maxBytes int) string {
	text, err := ev.Workspace.Read(ev.ctx, name, maxBytes)
	if err != nil {
		ev.raise(err)
	}
	if len(text) > maxBytes {
		ev.raise(ErrWorkspaceLimit)
	}
	ev.tick(1 + len(text)/16)
	if !utf8.ValidString(text) {
		ev.fail("invalid UTF-8 in %s", name)
	}
	return text
}

func (ev *evaluator) load(op string, args []expression, env *environment) any {
	ev.arity(op, len(args), 1, 1)
	if ev.Workspace == nil {
		ev.fail("no workspace configured")
	}
	name := ev.filename(ev.eval(args[0], env))
	if op == "import" {
		if v, ok := ev.modules[name]; ok {
			return v
		}
		env = newEnvironment(nil)
	}
	if ev.loading == nil {
		ev.loading = make(map[string]bool)
	}
	if ev.loading[name] {
		ev.fail("circular load of %s", name)
	}
	// run and import are special forms, so they do not enter runCall.
	if len(ev.loading) >= ev.MaxDepth {
		ev.raise(limitError("load depth limit exceeded"))
	}
	ev.loading[name] = true
	defer delete(ev.loading, name)
	old := ev.pos
	defer func() { ev.pos = old }()
	ev.pos = position{1, 1, name}
	body, err := ev.parse(ev.readFile(name, ev.MaxSource))
	if err != nil {
		// A broken file cannot be completed by typing another line at the REPL.
		var loc *Error
		if errors.As(err, &loc) {
			loc.Incomplete = false
			panic(evalFailure{loc})
		}
		ev.raise(err)
	}
	v := ev.sequence(body, env)
	if op == "import" {
		ev.modules[name] = v
	}
	return v
}

// Guard only application calls. Parsing and evaluating loaded source still
// follow exactly the same failure path as a top-level submission.
type guardedWorkspace struct{ Workspace }

func (w guardedWorkspace) Read(ctx context.Context, name string, n int) (text string, err error) {
	defer recoverHostPanic("workspace read", &err)
	return w.Workspace.Read(ctx, name, n)
}
func (w guardedWorkspace) List(ctx context.Context, name string, n int) (names []string, err error) {
	defer recoverHostPanic("workspace list", &err)
	return w.Workspace.List(ctx, name, n)
}
func (w guardedWorkspace) Write(ctx context.Context, name, text string) (err error) {
	defer recoverHostPanic("workspace write", &err)
	return w.Workspace.Write(ctx, name, text)
}
func (w guardedWorkspace) Remove(ctx context.Context, name string) (err error) {
	defer recoverHostPanic("workspace remove", &err)
	return w.Workspace.Remove(ctx, name)
}
