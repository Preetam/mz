package mz_test

import (
	"context"
	"errors"
	"io/fs"
	"strings"
	"testing"

	"github.com/Preetam/mz"
	"github.com/Preetam/mz/workspace"
)

func TestModules(t *testing.T) {
	ctx := context.Background()
	mem := &workspace.Memory{}
	put := func(name, text string) {
		t.Helper()
		if err := mem.Write(ctx, name, text); err != nil {
			t.Fatal(err)
		}
	}
	rt := mz.New(mz.Config{Workspace: mem})
	s := rt.NewSession()
	defer s.Close()
	other := rt.NewSession()
	defer other.Close()
	put("lib/tools.mz", `(define private 5)
 {"add" (lambda (x) (+ private x))
 "load" (lambda () (import "child.mz"))
 "missing" (errors.new "missing")}`)
	put("lib/child.mz", `(fs.read "../note")`)
	put("note", "hello")
	eval(t, s, `(define tools (import "/lib/tools.mz"))`)
	if eval(t, s, "(tools.add 7)") != int64(12) || eval(t, s, "(tools.load)") != "hello" {
		t.Fatal("lost module context")
	}
	wantError(t, s, "private", "undefined")
	if eval(t, s, `(errors.is tools.missing (get (import "lib/../lib/tools.mz") "missing"))`) != true {
		t.Fatal("uncached module")
	}
	put("lib/tools.mz", "false")
	if eval(t, other, `(import "lib/tools.mz")`) != false {
		t.Fatal("session cache leaked")
	}
	put("lib/tools.mz", "7")
	if eval(t, other, `(import "lib/tools.mz")`) != false {
		t.Fatal("false was not cached")
	}
	put("script.mz", "(define n (+ n 1))")
	eval(t, s, "(define n 2)")
	wantError(t, s, `(import "script.mz")`, "undefined symbol n")
	if eval(t, s, `(run "script.mz") (run "script.mz") n`) != int64(4) {
		t.Fatal("run did not share scope")
	}
	put("a", `(import "b")`)
	put("b", `(import "./a")`)
	wantError(t, s, `(import "a")`, "b:1:1: circular")
	put("b", "\n(")
	_, err := s.Eval(ctx, `(import "a")`)
	var loc *mz.Error
	if !errors.As(err, &loc) || loc.File != "b" || loc.Line != 2 || loc.Incomplete {
		t.Fatal(err)
	}
	put("b", "nil")
	if eval(t, s, `(import "a")`) != nil {
		t.Fatal("cached failed import")
	}
	put("b", "2")
	put("a", "3")
	if eval(t, s, `(import "a")`) != nil {
		t.Fatal("nil was not cached")
	}
}

func TestWorkspaceLimits(t *testing.T) {
	ctx := context.Background()
	s := mz.New(mz.Config{}).NewSession()
	defer s.Close()
	wantError(t, s, `(fs.read "file")`, "undefined")
	wantError(t, s, `(import "file")`, "no workspace")
	mem := &workspace.Memory{}
	for name, text := range map[string]string{"huge": strings.Repeat("x", 100), "slow": "(sum (range 500))"} {
		if err := mem.Write(ctx, name, text); err != nil {
			t.Fatal(err)
		}
	}
	s2 := mz.New(mz.Config{Workspace: mem, MaxString: 16, MaxSource: 64, MaxSteps: 120, MaxCollection: 50}).NewSession()
	defer s2.Close()
	for _, src := range []string{`(fs.read "huge")`, `(import "huge")`, `(run "slow")`} {
		wantError(t, s2, "(try "+src+" (catch e 42))", "limit")
	}
	if eval(t, s2, `(try (fs.read "../a") (catch e (errors.is e fs.permission)))`) != true {
		t.Fatal("traversal")
	}
	if eval(t, s2, `(try (fs.read "x") (catch e (errors.is e fs.not-found)))`) != true {
		t.Fatal("missing")
	}
}

type panickingWorkspace struct{ workspace.Memory }

func (*panickingWorkspace) Open(context.Context, string, int) (mz.File, error) {
	panic("sensitive detail")
}

func TestWorkspacePanic(t *testing.T) {
	s := mz.New(mz.Config{Workspace: &panickingWorkspace{}}).NewSession()
	defer s.Close()
	for _, src := range []string{`(try (fs.read "x") (catch e (str e)))`, `(try (import "x") (catch e (str e)))`} {
		if got := eval(t, s, src); got != "x: workspace open panicked" {
			t.Fatal(got)
		}
	}
}

func TestLoadDepth(t *testing.T) {
	s := mz.New(mz.Config{Workspace: &workspace.Memory{}, MaxDepth: 2}).NewSession()
	defer s.Close()
	eval(t, s, `(fs.write "a" "(run \"b\")") (fs.write "b" "(import \"c\")") (fs.write "c" "42")`)
	wantError(t, s, `(run "a")`, "load depth limit")
	if got := eval(t, s, `(run "b")`); got != int64(42) {
		t.Fatalf("got %v", got)
	}
}

func TestWorkspaceIsolation(t *testing.T) {
	first := mz.New(mz.Config{Workspace: &workspace.Memory{}})
	second := mz.New(mz.Config{Workspace: &workspace.Memory{}})
	if _, err := first.Eval(t.Context(), `(fs.write "note" "private")`); err != nil {
		t.Fatal(err)
	}
	result, err := second.Eval(t.Context(), `(fs.exists "note")`)
	if err != nil || result.Value != false {
		t.Fatal(result, err)
	}
}

// FileInfo is also supplied by the host. A panic here must neither escape
// evaluation nor leave the file open.
type brokenInfo struct{ fs.FileInfo }

func (brokenInfo) Size() int64 { panic("private metadata") }

func TestWorkspaceMetadataPanic(t *testing.T) {
	for _, op := range []string{"fs.read", "fs.stat", "fs.exists"} {
		w := newStreamWorkspace(t, "data")
		w.input.brokenInfo = true
		rt := mz.New(mz.Config{Workspace: w})
		result, err := rt.Eval(t.Context(), `(try (`+op+` "input") (catch e (str e)))`)
		if err != nil || result.Value != "workspace stat panicked" || !w.input.closed {
			t.Errorf("%s: %v, %v, closed=%t", op, result, err, w.input.closed)
		}
	}
}
