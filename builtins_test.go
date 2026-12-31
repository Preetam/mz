package mz

import (
	"context"
	"errors"
	"maps"
	"strings"
	"testing"
)

func TestBuiltinCatalog(t *testing.T) {
	rt := New(Config{})
	result, err := rt.Eval(ctx, "(help)")
	if err != nil {
		t.Fatal(err)
	}
	entries := result.Value.([]any)
	if len(entries) != len(standardLibrary) {
		t.Fatalf("%d definitions, %d discoverable functions", len(standardLibrary), len(entries))
	}
	checkBuiltins(t, rt, builtins)
}

func checkBuiltins(t *testing.T, rt *Runtime, catalog []builtin) {
	t.Helper()
	for _, b := range catalog {
		name, _, _ := strings.Cut(b.signature, " ")
		if !validPath(name) || isSpecialForm(name) || b.run == nil || b.description == "" || b.minArgs < 0 || b.maxArgs < -1 || b.maxArgs >= 0 && b.maxArgs < b.minArgs {
			t.Errorf("invalid builtin %q", b.signature)
		}
		if b.minArgs > 0 {
			_, err := rt.Eval(ctx, "("+name+")")
			if err == nil || !strings.Contains(err.Error(), "expects") {
				t.Errorf("missing arity check for %s: %v", name, err)
			}
		}
	}
}

func TestWorkspaceCatalog(t *testing.T) {
	funcs, bindings := workspaceLibrary()
	rt := &Runtime{config: Config{}.withDefaults(), funcs: funcs, bindings: bindings}
	checkBuiltins(t, rt, workspaceBuiltins)
	if _, ok := standardBindings["fs"]; ok {
		t.Fatal("workspace leaked into standard bindings")
	}
}

func TestLibrarySource(t *testing.T) {
	rt := New(Config{})
	s := rt.NewSession()
	defer s.Close()
	check(t, s, `(source "first")`, `(lambda (xs) (get xs 0))`)
	check(t, s, `(source "sum")`, "nil")
	check(t, s, `(help "mean")`, `{"description":"Arithmetic mean of a nonempty list.","name":"mean","signature":"(mean xs)"}`)
	check(t, s, `(session.vars)`, "[]")
	if _, err := s.Eval(ctx, `(source "private")`); err == nil {
		t.Fatal("unknown name was accepted")
	}
	// Every bundled definition should have a discoverable, executable lambda.
	for _, name := range []string{"first", "last", "append", "mean", "empty?", "frequencies", "identity", "square", "compose", "complement"} {
		t.Run(name, func(t *testing.T) {
			result, err := rt.Eval(ctx, `(source "`+name+`")`)
			source, ok := result.Value.(string)
			if err != nil || !ok || !strings.HasPrefix(source, "(lambda ") {
				t.Fatalf("source = %v, err = %v", result.Value, err)
			}
			check(t, s, "(type "+source+")", "function")
		})
	}
}

func TestLibraryScope(t *testing.T) {
	rt := New(Config{})
	s := rt.NewSession()
	defer s.Close()
	check(t, s, `
 (define sum (lambda (xs) 99))
 (define get (lambda (xs n) "shadow"))
 (define identity (lambda (x) "shadow"))
 [(sum [1 2]) (mean [1 2]) (first [7]) (frequencies ["a" "b" "a"])]`, `[99,1.5,7,{"a":2,"b":1}]`)
	check(t, s, `(define first 0) (source "first")`, "(lambda (xs) (get xs 0))")
	other := rt.NewSession()
	defer other.Close()
	check(t, other, `[(first [4]) (sum [1 2]) (session.vars)]`, "[4,3,[]]")
	if err := rt.Register("mean xs", "Conflict", func(context.Context, []any) (any, error) { return nil, nil }); err == nil {
		t.Fatal("replaced library function")
	}
}

func TestLibraryCallbacks(t *testing.T) {
	rt := New(Config{})
	err := rt.Register("host.double n", "Double", func(_ context.Context, args []any) (any, error) { return args[0].(int64) * 2, nil })
	if err != nil {
		t.Fatal(err)
	}
	s := rt.NewSession()
	defer s.Close()
	check(t, s, `(source "host.double")`, "nil")
	check(t, s, `(define f (compose square host.double)) (map [2 3] f)`, "[16,36]")
	check(t, s, `(filter ["" "hi" ""] (complement empty?))`, `["hi"]`)
	check(t, s, `[(empty? {}) (empty? []) (empty? "x") (identity nil)]`, "[true,true,false,null]")
	check(t, s, `(define xs [1]) [(append xs [2]) xs (mean [2.5 3.5])]`, "[[1,[2]],[1],3]")
	// The private scope cannot resolve host names on its own.
	ev := rt.newEvaluator(ctx)
	env := newEnvironment(nil)
	env.library = maps.Clone(standardLibrary)
	if err := ev.loadDefinitions("; Probe.\n(define probe (lambda () (host.double 5)))", env); err != nil {
		t.Fatal(err)
	}
	s.root.values["probe"] = env.library["probe"]
	if _, err := s.Eval(ctx, "(probe)"); err == nil || !strings.Contains(err.Error(), "undefined symbol host.double") {
		t.Fatal(err)
	}
}

func TestLibraryErrors(t *testing.T) {
	rt := New(Config{})
	for _, call := range []string{"(first 1)", "(last {})", "(mean [])", "(mean [true])", "(append 1 2)", "(mean)", "(frequencies [1])"} {
		_, err := rt.Eval(ctx, "\n  "+call)
		var loc *Error
		if !errors.As(err, &loc) || loc.Line != 2 || loc.Column != 3 {
			t.Errorf("%s: expected error at 2:3, got %v", call, err)
		}
	}
	for _, tc := range []struct {
		cfg       Config
		src, want string
	}{
		{Config{MaxSteps: 8}, "(square 2)", "step limit"},
		{Config{MaxString: 8}, `(source "mean")`, "string limit"},
		{Config{MaxCollection: 2}, "(append [1 2] 3)", "collection limit"},
	} {
		_, err := New(tc.cfg).Eval(ctx, tc.src)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: expected %s, got %v", tc.src, tc.want, err)
		}
	}
}

func TestInvalidLibraryDefinitions(t *testing.T) {
	for _, src := range []string{"(define x (lambda () 1))", "; Bad\n(define x 1)", "; Bad\n(define sum (lambda () 1))", "; Bad\n(define x (lambda (a a) 1))", "(print 1)", "("} {
		ev := New(Config{}).newEvaluator(ctx)
		env := newEnvironment(nil)
		env.library = maps.Clone(standardLibrary)
		if err := ev.loadDefinitions(src, env); err == nil {
			t.Errorf("accepted %q", src)
		}
	}
}

func TestStandardNamespaces(t *testing.T) {
	s := New(Config{}).NewSession()
	defer s.Close()
	check(t, s, `(-> "  tea coffee  " (strings.fields) (map strings.upper) (strings.join ", "))`, "TEA, COFFEE")
	check(t, s, `(-> [4 9 16] (map math.sqrt) (map str))`, `["2","3","4"]`)
	check(t, s, `(pluck (help "math") "name")`, `["math.ceil","math.clamp","math.exp","math.floor","math.log","math.pow","math.round","math.sqrt"]`)
	check(t, s, `(count (help "strings"))`, "15")
	check(t, s, `(get (help "strings.split") "signature")`, "(strings.split text separator)")
	for name := range standardLibrary {
		prefix, short, ok := strings.Cut(name, ".")
		if ok && (prefix == "math" || prefix == "strings") && (standardLibrary[short] != nil || standardLibrary[prefix] != nil) {
			t.Errorf("%s conflicts with a global function", name)
		}
	}
	check(t, s, `(let ((strings {"upper" "field"})) strings.upper)`, "field")
}
