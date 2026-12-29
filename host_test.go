package mz

import (
	"context"
	"strings"
	"testing"
)

// Registration during a callback must neither deadlock nor change lookup
// halfway through the program that triggered it.
func TestCatalogSnapshot(t *testing.T) {
	rt := New(Config{})
	s := rt.NewSession()
	defer s.Close()
	later := Function{Signature: "(later)", Description: "Return 42", Handler: func(context.Context, []any) (any, error) { return 42, nil }}
	install := Function{Signature: "(install)", Description: "Install later", Handler: func(context.Context, []any) (any, error) {
		return nil, rt.Register("later", later)
	}}
	if err := rt.Register("install", install); err != nil {
		t.Fatal(err)
	}
	check(t, s, `(install) (contains (pluck (help) "name") "later")`, "false")
	check(t, s, `[(later) (get (help "later") "signature")]`, `[42,"(later)"]`)
}

func TestHostValueBoundary(t *testing.T) {
	rt := New(Config{MaxDepth: 20})
	var result any
	err := rt.Register("load", Function{Signature: "(load)", Description: "Read a host value", Handler: func(context.Context, []any) (any, error) { return result, nil }})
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
