package mz

import (
	"context"
	"testing"
)

// Compare the native loops with equivalent Mazaa code. Keep parsing,
// input construction and copying the output to Go out of the timed loop.
func BenchmarkStandardLibrary(b *testing.B) {
	const setup = `
 (define xs (range 1000))
 (define rows (map xs (lambda (n) {"n" n})))
 (define mz-sum (lambda (xs) (reduce xs + 0)))
 (define mz-pluck (lambda (xs key) (map xs (lambda (row) (get row key)))))`
	rt := New(Config{})
	s := rt.NewSession()
	defer s.Close()
	ctx := context.Background()
	if _, err := s.Eval(ctx, setup); err != nil {
		b.Fatal(err)
	}
	for _, tc := range []struct{ name, source string }{
		{"sum/go", "(sum xs)"},
		{"sum/mz", "(mz-sum xs)"},
		{"pluck/go", `(pluck rows "n")`},
		{"pluck/mz", `(mz-pluck rows "n")`},
		{"first/mz", "(first xs)"},
		{"last/mz", "(last xs)"},
		{"mean/mz", "(mean xs)"},
		{"append/mz", "(append xs 5)"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			ev := rt.newEvaluator(ctx)
			program, err := ev.parse(tc.source)
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				ev.steps = ev.MaxSteps
				ev.eval(program[0], s.root)
			}
		})
	}
}

func BenchmarkParse(b *testing.B) {
	rt := New(Config{})
	src := Examples()["analysis"]
	b.ReportAllocs()
	for b.Loop() {
		if _, err := rt.newEvaluator(b.Context()).parse(src); err != nil {
			b.Fatal(err)
		}
	}
}
