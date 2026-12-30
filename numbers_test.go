package mz

import (
	"strings"
	"testing"
)

func TestNumberBuiltins(t *testing.T) {
	rt := New(Config{})
	for _, tc := range []struct {
		src  string
		want any
	}{
		{"(floor -2.1)", -3.0},
		{"(ceil 2.1)", 3.0},
		{"(round 2.5)", 3.0},
		{"(round -2.5)", -3.0},
		{"(round 9007199254740993)", int64(9007199254740993)},
		{"(floor 9223372036854775807)", int64(9223372036854775807)},
		{"(ceil -9223372036854775808)", int64(-9223372036854775808)},
		{"(sqrt 9)", 3.0},
		{"(pow 2 10)", 1024.0},
		{"(log 1)", 0.0},
		{"(exp 0)", 1.0},
		{"(clamp -4 0 10)", int64(0)},
		{"(clamp 9007199254740993 9007199254740992.0 9007199254740994)", int64(9007199254740993)},
		{"(clamp 9007199254740993 0 9007199254740992.0)", 9007199254740992.0},
	} {
		r, err := rt.Eval(ctx, tc.src)
		if err != nil || r.Value != tc.want {
			t.Errorf("%s: got %v (%T), %v, want %v (%T)", tc.src, r.Value, r.Value, err, tc.want, tc.want)
		}
	}
}

func TestNumberBuiltinErrors(t *testing.T) {
	rt := New(Config{})
	for src, want := range map[string]string{
		"(sqrt -1)": "sqrt", "(log 0)": "log", "(exp 10000)": "non-finite", "(pow -1 0.5)": "non-finite",
		`(floor "1")`: "expected number", "(clamp 1 3 2)": "bounds", `(clamp "b" "a" "z")`: "expected number",
	} {
		if _, err := rt.Eval(ctx, src); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %s", src, err, want)
		}
	}
}
