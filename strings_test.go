package mz

import "testing"

func TestTextBuiltins(t *testing.T) {
	rt := New(Config{})
	s := rt.NewSession()
	defer s.Close()
	for src, want := range map[string]string{
		`(strings.split "a,,b," ",")`: `["a","","b",""]`,
		`(strings.split "界é" "")`:     `["界","é"]`,
		`(strings.split "" "")`:       `[]`,
		`[(strings.starts-with "é界xyz" "é") (strings.ends-with "é界xyz" "xyz") (strings.index-of "é界é" "é") (strings.index-of "é界é" "界é")]`: `[true,true,0,1]`,
		`[(strings.index-of "é界" "x") (strings.repeat "界" 3) (strings.repeat "x" 0)]`:                                                      `[null,"界界界",""]`,
		`(strings.fields " one\t two\nthree ")`:                                      `["one","two","three"]`,
		`[(strings.lines "a\r\nb\n\n") (strings.lines "") (strings.lines "last\r")]`: `[["a","b",""],[],["last\r"]]`,
		`[(strings.trim-prefix "foobar" "foo") (strings.trim-prefix "foobar" "bar") (strings.trim-suffix "foobar" "bar") (strings.trim-suffix "foobar" "foo")]`: `["bar","foobar","foo","foobar"]`,
	} {
		check(t, s, src, want)
	}
}

func TestTextBuiltinLimits(t *testing.T) {
	for _, tc := range []struct {
		config Config
		src    string
	}{
		{Config{}, `(strings.repeat "ab" -1)`},
		{Config{MaxString: 5}, `(strings.repeat "界" 2)`},
		{Config{}, `(strings.repeat "ab" 9223372036854775807)`},
		{Config{MaxCollection: 2}, `(strings.split "a,b,c" ",")`},
		{Config{MaxCollection: 2}, `(strings.fields "a b c")`},
		{Config{MaxCollection: 2}, `(strings.lines "a\nb\nc")`},
	} {
		if _, err := New(tc.config).Eval(ctx, tc.src); err == nil {
			t.Errorf("expected error for %s", tc.src)
		}
	}
}

func TestVariadicStr(t *testing.T) {
	s := New(Config{}).NewSession()
	defer s.Close()
	check(t, s, `(str)`, "")
	check(t, s, `(str 225 "m")`, "225m")
	check(t, s, `(str nil ":" true ":" [1 2])`, "nil:true:[1,2]")
	check(t, s, `(time.minutes (time.duration (str 225 "m")))`, "225")
	limited := New(Config{MaxString: 4})
	if _, err := limited.Eval(ctx, `(str "ab" "cde")`); err == nil {
		t.Fatal("expected combined string limit error")
	}
}
