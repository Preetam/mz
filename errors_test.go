package mz_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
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

func TestRethrowLocation(t *testing.T) {
	s := mz.New(mz.Config{}).NewSession()
	defer s.Close()
	_, err := s.EvalSource(t.Context(), "read.mz", `(define saved (try (+ 1 "oops") (catch e e)))`)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		_, err = s.Eval(t.Context(), "(error saved)")
		var loc *mz.Error
		if !errors.As(err, &loc) || loc.File != "read.mz" || loc.Line != 1 || loc.Argument != 2 || len(loc.Trace) != 2 {
			t.Fatal(err)
		}
	}
}

func TestCleanupAndBodyFailures(t *testing.T) {
	rt := mz.New(mz.Config{})
	body, cleanup := errors.New("body"), errors.New("cleanup")
	if err := rt.RegisterError("body", body); err != nil {
		t.Fatal(err)
	}
	closed := 0
	register(t, rt, "acquire", func(_ context.Context, r *mz.Resources, _ []any) (any, error) {
		return r.Open("tab", func() (any, error) { return closeFunc(func() error { closed++; return cleanup }), nil })
	})
	_, err := rt.Eval(t.Context(), "(with-resource (h (acquire)) (error body))")
	if !errors.Is(err, body) || !errors.Is(err, cleanup) || closed != 1 {
		t.Fatal(err, closed)
	}
}

func TestDiagnostics(t *testing.T) {
	rt := mz.New(mz.Config{})
	s := rt.NewSession()
	defer s.Close()
	wantError(t, s, `720.0/1.1`, "did you mean (/ 720.0 1.1)?")
	wantError(t, s, `-1e-3*2`, "did you mean (* -1e-3 2)?")
	for _, src := range []string{"1+2+3", "2026-01-02", "price/2"} {
		if _, err := s.Eval(t.Context(), src); err == nil || strings.Contains(err.Error(), "did you mean") {
			t.Errorf("%s: %v", src, err)
		}
	}
	wantError(t, s, `(fliter [] identity)`, "did you mean filter?")
	wantError(t, s, `(let ((x 0) (x 1)) x)`, "duplicate binding")
	for _, tc := range []struct {
		source string
		column int
	}{
		{`(+ 1 "bad")`, 6}, {`(-> 1 (+ "bad"))`, 10},
	} {
		_, err := s.EvalSource(t.Context(), "test.mz", tc.source)
		var loc *mz.Error
		if !errors.As(err, &loc) || loc.Column != tc.column || loc.Argument != 2 || len(loc.Trace) == 0 || loc.Trace[0].Function != "+" {
			t.Fatal(err)
		}
	}
	_, err := s.Eval(t.Context(), `(define f (lambda (n) (if (= n 0) (error "bad") (+ 1 (f (- n 1)))))) (f 20)`)
	var loc *mz.Error
	if !errors.As(err, &loc) || len(loc.Trace) != 8 {
		t.Fatal(err)
	}
}

func TestPipelineRecovery(t *testing.T) {
	rt := mz.New(mz.Config{MaxDepth: 12})
	result, err := rt.Eval(t.Context(), `
 (define trace (lambda (x) (print x) x))
 (define fail (lambda (x) (error "stop")))
 (define attempt (lambda (n)
   (try (-> (trace n) (+ 1) (trace) (fail) (trace))
        (catch err (if (= n 0) "done" (attempt (- n 1)))))))
 (attempt 20)`)
	if err != nil {
		t.Fatal(err)
	}
	if result.Value != "done" {
		t.Fatalf("got %v", result.Value)
	}
	var want strings.Builder
	for n := 20; n >= 0; n-- {
		fmt.Fprintln(&want, n)
		fmt.Fprintln(&want, n+1)
	}
	if result.Output != want.String() {
		t.Fatalf("unexpected evaluation order: %q", result.Output)
	}
}
