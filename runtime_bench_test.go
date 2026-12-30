package mz_test

import (
	"context"
	"testing"

	"github.com/Preetam/mz"
	"github.com/Preetam/mz/workspace"
)

// Include parsing and host value conversion. Warm up definitions and the
// module cache once, outside the timed loop.
func BenchmarkSession(b *testing.B) {
	ctx := b.Context()
	files := &workspace.Memory{}
	rt := mz.New(mz.Config{Workspace: files})
	if err := rt.Register("host.echo x", "Return one argument.", func(_ context.Context, a []any) (any, error) { return a[0], nil }); err != nil {
		b.Fatal(err)
	}
	b.Run("create", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if err := rt.NewSession().Close(); err != nil {
				b.Fatal(err)
			}
		}
	})
	if err := files.Write(ctx, "answer.mz", "(* 6 7)"); err != nil {
		b.Fatal(err)
	}
	const setup = `
 (define x 21)
 (define row {"score" 42})
 (define twice (lambda (n) (+ n n)))
 (define add ((lambda (n) (lambda (m) (+ n m))) x))
 (define walk (lambda (n) (if (= n 0) 42 (walk (- n 1)))))
 (import "answer.mz")`
	for _, tc := range []struct{ name, src string }{
		{"lookup", "x"}, {"field", "row.score"}, {"integer", "(+ x x)"}, {"call", "(twice x)"}, {"closure", "(add x)"}, {"tail100", "(walk 100)"}, {"host", "(host.echo x)"}, {"catch", `(try (error "oops") (catch e 42))`}, {"importCached", `(import "answer.mz")`},
	} {
		b.Run(tc.name, func(b *testing.B) {
			s := rt.NewSession()
			defer s.Close()
			if _, err := s.Eval(ctx, setup); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				if _, err := s.Eval(ctx, tc.src); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
	b.Run("importCold", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := rt.Eval(ctx, `(import "answer.mz")`); err != nil {
				b.Fatal(err)
			}
		}
	})
}
