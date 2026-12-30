package mz

import "testing"

func TestTextBuiltins(t *testing.T) {
	rt := New(Config{})
	s := rt.NewSession()
	defer s.Close()
	for src, want := range map[string]string{
		`[(str.starts-with "é界xyz" "é") (str.ends-with "é界xyz" "xyz") (str.index-of "é界é" "é") (str.index-of "é界é" "界é")]`: `[true,true,0,1]`,
		`[(str.index-of "é界" "x") (str.repeat "界" 3) (str.repeat "x" 0)]`:                                                  `[null,"界界界",""]`,
		`(str.fields " one\t two\nthree ")`:                              `["one","two","three"]`,
		`[(str.lines "a\r\nb\n\n") (str.lines "") (str.lines "last\r")]`: `[["a","b",""],[],["last\r"]]`,
		`[(str.trim-prefix "foobar" "foo") (str.trim-prefix "foobar" "bar") (str.trim-suffix "foobar" "bar") (str.trim-suffix "foobar" "foo")]`: `["bar","foobar","foo","foobar"]`,
	} {
		check(t, s, src, want)
	}
}

func TestTextBuiltinLimits(t *testing.T) {
	for _, tc := range []struct {
		config Config
		src    string
	}{
		{Config{}, `(str.repeat "ab" -1)`},
		{Config{MaxString: 5}, `(str.repeat "界" 2)`},
		{Config{}, `(str.repeat "ab" 9223372036854775807)`},
		{Config{MaxCollection: 2}, `(str.fields "a b c")`},
		{Config{MaxCollection: 2}, `(str.lines "a\nb\nc")`},
	} {
		if _, err := New(tc.config).Eval(ctx, tc.src); err == nil {
			t.Errorf("expected error for %s", tc.src)
		}
	}
}
