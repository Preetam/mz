package mz

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// Registration during a callback must neither deadlock nor change lookup
// halfway through the program that triggered it.
func TestCatalogSnapshot(t *testing.T) {
	rt := New(Config{})
	s := rt.NewSession()
	defer s.Close()
	err := rt.Register("install", "Install later", func(context.Context, []any) (any, error) {
		return nil, rt.Register("later", "Return 42", func(context.Context, []any) (any, error) {
			return 42, nil
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	check(t, s, `(install) (contains (pluck (help) "name") "later")`, "false")
	check(t, s, `[(later) (get (help "later") "signature")]`, `[42,"(later)"]`)
}

func TestHostValueBoundary(t *testing.T) {
	rt := New(Config{MaxDepth: 20})
	var result any
	err := rt.Register("load", "Read a host value", func(context.Context, []any) (any, error) { return result, nil })
	if err != nil {
		t.Fatal(err)
	}
	s := rt.NewSession()
	defer s.Close()
	data := map[string][]int{"items": {1, 2}}
	result = data
	check(t, s, "(define saved (load))", `{"items":[1,2]}`)
	data["items"][0] = 99
	check(t, s, "saved.items", "[1,2]")

	closure, err := rt.Eval(ctx, "(lambda () 42)")
	if err != nil {
		t.Fatal(err)
	}
	cycle := map[string]any{}
	cycle["self"] = cycle
	for _, tc := range []struct {
		value any
		want  string
	}{
		{[]any{closure.Value}, "cannot import a function"},
		{cycle, "depth limit"},
		{map[int]string{1: "x"}, "unsupported Go value"},
	} {
		result = tc.value
		if _, err := s.Eval(ctx, "(load)"); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("expected %q, got %v", tc.want, err)
		}
	}
	check(t, s, "saved.items", "[1,2]")
}

func TestSortKeyEffects(t *testing.T) {
	r, err := New(Config{}).Eval(ctx, `(sort-by [3 1 2] (lambda (x) (print x) x))`)
	if err != nil || r.Output != "3\n1\n2\n" {
		t.Fatalf("output %q, error %v", r.Output, err)
	}
}

func TestHandlerPanic(t *testing.T) {
	rt := New(Config{})
	err := rt.Register("broken", "Panic in the host", func(context.Context, []any) (any, error) {
		panic("boom")
	})
	if err != nil {
		t.Fatal(err)
	}
	s := rt.NewSession()
	defer s.Close()
	r, err := s.Eval(context.Background(), "(print 1)\n(broken)")
	var loc *Error
	if !errors.As(err, &loc) || loc.Line != 2 || strings.Contains(err.Error(), "boom") || !strings.Contains(err.Error(), "panicked") || r.Output != "1\n" {
		t.Fatalf("output %q, error %v", r.Output, err)
	}
	check(t, s, "(+ 1 2)", "3")
}

func TestInterpreterPanicIsVisible(t *testing.T) {
	s := New(Config{}).NewSession()
	defer s.Close()
	// Simulate a broken internal function, distinct from a registered callback.
	s.root.values["broken"] = &procedure{call: func(*evaluator, []any) any { panic("internal bug") }}
	defer func() {
		if got := recover(); got != "internal bug" {
			t.Fatalf("unexpected panic value %v", got)
		}
	}()
	_, _ = s.Eval(context.Background(), "(broken)")
}

func TestRegisterSignature(t *testing.T) {
	rt := New(Config{})
	identity := func(_ context.Context, args []any) (any, error) {
		if len(args) != 1 {
			return nil, errors.New("expected one argument")
		}
		return args[0], nil
	}
	for _, signature := range []string{"", "(echo x)", "if x", "bad..name x", "json.parse x", "x\ny"} {
		if err := rt.Register(signature, "Echo", identity); err == nil {
			t.Errorf("accepted %q", signature)
		}
	}
	if err := rt.Register("example.echo x", "Echo", identity); err != nil {
		t.Fatal(err)
	}
	if err := rt.Register("example.echo y", "Duplicate", identity); err == nil {
		t.Fatal("accepted duplicate name with different parameters")
	}
	s := rt.NewSession()
	defer s.Close()
	check(t, s, `(get (help "example.echo") "signature")`, "(example.echo x)")
	check(t, s, `(-> nil (example.echo) (type))`, "nil")
}

func TestSavedClosureUsesCallingContext(t *testing.T) {
	rt := New(Config{})
	s := rt.NewSession()
	defer s.Close()
	first, cancel := context.WithCancel(context.Background())
	_, err := s.Eval(first, `(define add (lambda (x) (+ x 1)))`)
	cancel()
	if err != nil {
		t.Fatal(err)
	}
	check(t, s, "(add 41)", "42")
}
