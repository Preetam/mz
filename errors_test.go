package mz_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/Preetam/mz"
)

func TestErrorIdentity(t *testing.T) {
	rt := mz.New(mz.Config{})
	timeout := errors.New("timeout")
	if err := rt.RegisterError("http.timeout", timeout); err != nil {
		t.Fatal(err)
	}
	if err := rt.RegisterError("db.timeout", errors.New("timeout")); err != nil {
		t.Fatal(err)
	}
	if err := rt.RegisterError("http.timeout", timeout); err == nil {
		t.Fatal("duplicate sentinel")
	}
	register(t, rt, "http.get", func(context.Context, *mz.Resources, []any) (any, error) { return nil, fmt.Errorf("get: %w", timeout) })
	s := rt.NewSession()
	defer s.Close()
	eval(t, s, `(define err (try (http.get) (catch e e)))`)
	for src, want := range map[string]any{
		`(type err)`: "error", `(str err)`: "get: timeout", `(errors.is err http.timeout)`: true, `(errors.is err db.timeout)`: false,
		`(errors.is (errors.unwrap err) http.timeout)`: true, `(errors.unwrap http.timeout)`: nil,
		`(= (errors.new "x") (errors.new "x"))`: false, `(try false (catch e 1))`: false,
		`(try (try (error "x") (catch e (error e))) (catch e (str e)))`: "x",
		`(try (/ 1 0) (catch e (str e)))`:                               "division by zero",
	} {
		if got := eval(t, s, src); got != want {
			t.Errorf("%s: %v", src, got)
		}
	}
	if _, err := json.Marshal(eval(t, s, "err")); err == nil {
		t.Fatal("serialized error")
	}
	wantError(t, s, "(json.stringify [err])", "cannot encode error")
	_, err := s.Eval(context.Background(), `(error (errors.wrap err "report"))`)
	if !errors.Is(err, timeout) {
		t.Fatal(err)
	}
	wantError(t, s, "(try 1 (oops e e))", "catch")
	wantError(t, s, "(errors.is 1 2)", "expected error")
}

func TestScopedResources(t *testing.T) {
	rt := mz.New(mz.Config{MaxResources: 1, MaxOutput: 2})
	closed := 0
	register(t, rt, "open", func(_ context.Context, r *mz.Resources, _ []any) (any, error) {
		return r.Open("tab", func() (any, error) { return closeFunc(func() error { closed++; return nil }), nil })
	})
	s := rt.NewSession()
	defer s.Close()
	for i, src := range []string{
		`(with-resource (h (open)) 7)`,
		`(try (with-resource (h (open)) (error "oops")) (catch e 7))`,
		`(with-resource (h (open)) (resource.close h) 7)`,
	} {
		if got := eval(t, s, src); got != int64(7) || closed != i+1 {
			t.Fatal(got, closed)
		}
	}
	wantError(t, s, `(try (with-resource (h (open)) (print "hello")) (catch e 0))`, "output limit")
	wantError(t, s, `(try (with-resource (h (open)) (open)) (catch e 0))`, "resource limit")
	if closed != 5 {
		t.Fatal(closed)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	register(t, rt, "stop", func(context.Context, *mz.Resources, []any) (any, error) { cancel(); return nil, context.Canceled })
	_, err := s.Eval(ctx, `(try (with-resource (h (open)) (stop)) (catch e 0))`)
	if !errors.Is(err, context.Canceled) || closed != 6 {
		t.Fatal(err, closed)
	}
}

func TestNamespaceSnapshot(t *testing.T) {
	rt := mz.New(mz.Config{})
	s := rt.NewSession()
	defer s.Close()
	eval(t, s, `(define lib strings)`)
	register(t, rt, "strings.extra", func(context.Context, *mz.Resources, []any) (any, error) { return 42, nil })
	if eval(t, s, `(lib.upper "abc")`) != "ABC" || eval(t, s, "lib.extra") != nil || eval(t, s, "(strings.extra)") != int64(42) {
		t.Fatal("changed saved map")
	}
	wantError(t, s, "(str.upper 1)", "get requires")
}
