package mz

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"
)

// Workspace names are slash-separated paths relative to the virtual root.
// Implementations shared by sessions must support concurrent calls.
// Open accepts os.O_RDONLY (including directories for Stat), CreateFile or
// AppendFile. List must enforce maxEntries before allocating the full result.
// Rename publishes a completed file and must preserve the destination on error.
type Workspace interface {
	Open(ctx context.Context, name string, flags int) (File, error)
	List(ctx context.Context, name string, maxEntries int) ([]string, error)
	Rename(ctx context.Context, from, to string) error
	Remove(ctx context.Context, name string) error
}

// File is satisfied by *os.File. Reads use Seek and Stat. Writes are sequential.
type File interface {
	fs.File
	io.Writer
	io.Seeker
}

const (
	CreateFile = os.O_WRONLY | os.O_CREATE | os.O_EXCL
	AppendFile = os.O_WRONLY | os.O_CREATE | os.O_APPEND
)

// ErrWorkspaceLimit indicates that a read or listing exceeded its budget.
var ErrWorkspaceLimit error = limitError("workspace limit exceeded")

var workspaceBuiltins = []builtin{
	{"fs.read path", "Read UTF-8 text up to MaxString bytes.", 1, 1, (*evaluator).readText},
	{"fs.write path text", "Replace a file with text.", 2, 2, (*evaluator).writeText},
	{"fs.append path text", "Append text verbatim, creating the file if absent.", 2, 2, (*evaluator).appendText},
	{"fs.read-at path offset count", "Read up to count bytes of UTF-8 at a byte offset.", 3, 3, (*evaluator).readAt},
	{"fs.write-at path offset text", "Overwrite bytes at offset in an existing file, preserving the remaining suffix.", 3, 3, (*evaluator).writeAt},
	{"fs.stat path", "Return name, size in bytes and directory flag.", 1, 1, (*evaluator).fileStat},
	{"fs.exists path", "Return false only for a missing path.", 1, 1, (*evaluator).fileExists},
	{"fs.copy from to", "Stream a file to a replacement destination.", 2, 2, (*evaluator).copyFile},
	{"fs.rename from to", "Move a file, replacing the destination.", 2, 2, func(ev *evaluator, a []any) any {
		ev.checkFile(ev.rename(ev.filename(a[0]), ev.filename(a[1])))
		return nil
	}},
	{"fs.remove path", "Remove a file.", 1, 1, func(ev *evaluator, a []any) any {
		name := ev.filename(a[0])
		ev.checkFile(ev.remove(ev.ctx, name))
		return nil
	}},
	{"fs.list path", "List child names in sorted order.", 1, 1, func(ev *evaluator, a []any) any {
		name := ev.filename(a[0])
		names, err := workspaceCall("list", func() ([]string, error) { return ev.Workspace.List(ev.ctx, name, ev.MaxCollection) })
		ev.checkFile(err)
		out := ev.importValue(names).([]any)
		slices.SortFunc(out, ev.compare)
		return out
	}},
	{"fs.search path text", "Return one-based line numbers containing literal text.", 2, 2, (*evaluator).searchFile},
	{"fs.replace path old new", "Replace all non-overlapping literal matches and return their count.", 3, 3, (*evaluator).replaceFile},
	{"fs.lines path f", "Call (f line) for each UTF-8 line and return nil.", 2, 2, (*evaluator).eachLine},
	{"fs.reduce-lines path f initial", "Stream UTF-8 lines through (f accumulator line), excluding LF or CRLF.", 3, 3, (*evaluator).reduceLines},
	{"csv.reduce path f initial", "Stream CSV rows including the header through (f accumulator fields). Fields are strings.", 3, 3, (*evaluator).reduceCSV},
}

// Workspace procedures use the active evaluator's storage. Only immutable
// definitions are shared across hosts, just like the standard library.
var workspaceLibrary = sync.OnceValues(func() (map[string]*procedure, map[string]any) {
	r := Runtime{funcs: maps.Clone(standardLibrary), bindings: standardBindings}
	for _, b := range workspaceBuiltins {
		name, p := b.procedure()
		if err := r.bind(name, p); err != nil {
			panic(err)
		}
		r.funcs[name] = p
	}
	for name, cause := range map[string]error{
		"fs.not-found":  fs.ErrNotExist, // v0.2 spelling
		"fs.not-exist":  fs.ErrNotExist,
		"fs.exist":      fs.ErrExist,
		"fs.permission": fs.ErrPermission,
	} {
		if err := r.RegisterError(name, cause); err != nil {
			panic(err)
		}
	}
	return r.funcs, r.bindings
})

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

func (ev *evaluator) readText(a []any) any {
	return ev.readFile(ev.filename(a[0]), ev.MaxString, ", use fs.reduce-lines or csv.reduce for larger files")
}

func (ev *evaluator) readFile(name string, maxBytes int, hint string) string {
	in := ev.input(name)
	defer ev.finishFile(in.file)
	if in.size > int64(maxBytes) {
		ev.raise(fmt.Errorf("%s exceeds %d bytes: %w%s", name, maxBytes, ErrWorkspaceLimit, hint))
	}
	return ev.readUTF8(in, name)
}

func (ev *evaluator) readUTF8(in io.Reader, name string) string {
	data, err := io.ReadAll(in)
	ev.checkFile(err)
	if !utf8.Valid(data) {
		ev.fail("invalid UTF-8 in %s", name)
	}
	return string(data)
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
	body, err := ev.parse(ev.readFile(name, ev.MaxSource, ""))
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
