package mz

import (
	"context"
	"math/big"
	"strings"
	"testing"
)

func TestExactIntegers(t *testing.T) {
	s := New(Config{}).NewSession()
	defer s.Close()
	check(t, s, `(define fact (lambda (n) (if (<= n 1) 1 (* n (fact (- n 1))))))
 [(fact 20) (fact 21) (fact 50)]`, "[2432902008176640000,51090942171709440000,30414093201713378043612608166064768844377641568960512000000000000]")
	for src, want := range map[string]string{
		`(sum [9223372036854775807 1])`:                         "9223372036854775808",
		`(- -9223372036854775808 1)`:                            "-9223372036854775809",
		`(+ -9223372036854775808 -1)`:                           "-9223372036854775809",
		`(- -9223372036854775808)`:                              "9223372036854775808",
		`(* -9223372036854775808 -1)`:                           "9223372036854775808",
		`(abs -9223372036854775808)`:                            "9223372036854775808",
		`(% -9223372036854775809 10)`:                           "-9",
		`(div 18446744073709551616 2)`:                          "9223372036854775808",
		`(> 9223372036854775809 9223372036854775808.0)`:         "true",
		`(< 9223372036854775807 9223372036854775808)`:           "true",
		`(= 9223372036854775808.0 9223372036854775808)`:         "true",
		`(type (math.round (fact 50)))`:                         "integer",
		`(= (fact 50) (json.parse (json.stringify (fact 50))))`: "true",
		`(+ 9223372036854775808 -9223372036854775807 0.5)`:      "1.5",
		`(bits.not (- 9223372036854775808 1))`:                  "-9223372036854775808",
	} {
		check(t, s, src, want)
	}
}

func TestLargeIntegerCopies(t *testing.T) {
	rt := New(Config{})
	original := new(big.Int).Lsh(big.NewInt(1), 64)
	if err := rt.Register("large", "Return a large integer.", func(context.Context, []any) (any, error) { return original, nil }); err != nil {
		t.Fatal(err)
	}
	s := rt.NewSession()
	defer s.Close()
	r, err := s.Eval(ctx, "(define n (large)) n")
	if err != nil {
		t.Fatal(err)
	}
	original.SetInt64(1)
	r.Value.(*big.Int).SetInt64(2)
	check(t, s, "n", "18446744073709551616")
}

func TestLargeIntegerLimits(t *testing.T) {
	const square = `(reduce (range 12) (lambda (x i) (* x x)) 2)`
	for _, tc := range []struct {
		src   string
		steps int
		want  string
	}{
		{square, 0, "integer size limit"},
		{square, 800, "step limit"},
		{"(bits.not 9223372036854775808)", 0, "int64"},
		{"(number \"" + strings.Repeat("9", 1234) + "\")", 0, "integer size limit"},
	} {
		_, err := New(Config{MaxSteps: tc.steps}).Eval(ctx, tc.src)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("want %s, got %v", tc.want, err)
		}
	}
}
