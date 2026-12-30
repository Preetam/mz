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
		{"(+)", int64(0)},
		{"(sum [])", int64(0)},
		{"(sum [9223372036854775807 1])", int64(-9223372036854775808)},
		{"(+ 9007199254740993 -9007199254740992 0.5)", 1.5},
		{"(sum [0.5 2 3.5])", 6.0},
		{"(math.floor -2.1)", -3.0},
		{"(math.ceil 2.1)", 3.0},
		{"(math.round 2.5)", 3.0},
		{"(math.round -2.5)", -3.0},
		{"(math.round 9007199254740993)", int64(9007199254740993)},
		{"(math.floor 9223372036854775807)", int64(9223372036854775807)},
		{"(math.ceil -9223372036854775808)", int64(-9223372036854775808)},
		{"(math.sqrt 9)", 3.0},
		{"(math.pow 2 10)", 1024.0},
		{"(math.log 1)", 0.0},
		{"(math.exp 0)", 1.0},
		{"(math.clamp -4 0 10)", int64(0)},
		{"(math.clamp 9007199254740993 9007199254740992.0 9007199254740994)", int64(9007199254740993)},
		{"(math.clamp 9007199254740993 0 9007199254740992.0)", 9007199254740992.0},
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
		"(sum [1 2 false])":      "expected number",
		"(+ 1e308 1e308 -1e308)": "non-finite",
		"(math.sqrt -1)":         "sqrt", "(math.log 0)": "log", "(math.exp 10000)": "non-finite", "(math.pow -1 0.5)": "non-finite",
		`(math.floor "1")`: "expected number", "(math.clamp 1 3 2)": "bounds", `(math.clamp "b" "a" "z")`: "expected number",
	} {
		if _, err := rt.Eval(ctx, src); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %s", src, err, want)
		}
	}
}
