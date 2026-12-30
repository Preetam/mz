package mz

import "testing"

func TestTextBuiltins(t *testing.T) {
	rt := New(Config{})
	s := rt.NewSession()
	defer s.Close()
	for src, want := range map[string]string{
		`[(starts-with "é界xyz" "é") (ends-with "é界xyz" "xyz") (index-of "é界é" "é") (index-of "é界é" "界é")]`:                      `[true,true,0,1]`,
		`[(index-of "é界" "x") (repeat "界" 3) (repeat "x" 0)]`:                                                                   `[null,"界界界",""]`,
		`(fields " one\t two\nthree ")`:                                                                                         `["one","two","three"]`,
		`[(lines "a\r\nb\n\n") (lines "") (lines "last\r")]`:                                                                    `[["a","b",""],[],["last\r"]]`,
		`[(trim-prefix "foobar" "foo") (trim-prefix "foobar" "bar") (trim-suffix "foobar" "bar") (trim-suffix "foobar" "foo")]`: `["bar","foobar","foo","foobar"]`,
	} {
		check(t, s, src, want)
	}
}

func TestTextBuiltinLimits(t *testing.T) {
	for _, tc := range []struct {
		config Config
		src    string
	}{
		{Config{}, `(repeat "ab" -1)`},
		{Config{MaxString: 5}, `(repeat "界" 2)`},
		{Config{}, `(repeat "ab" 9223372036854775807)`},
		{Config{MaxCollection: 2}, `(fields "a b c")`},
		{Config{MaxCollection: 2}, `(lines "a\nb\nc")`},
	} {
		if _, err := New(tc.config).Eval(ctx, tc.src); err == nil {
			t.Errorf("expected error for %s", tc.src)
		}
	}
}
