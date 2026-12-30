package mz

import (
	"context"
	"strings"
	"testing"
)

func TestListBuiltins(t *testing.T) {
	rt := New(Config{})
	for src, want := range map[string]string{
		`[(first []) (last []) (first [3 4]) (last [3 4])]`: "[null,null,3,4]",
		`(append [1 2] 3)`:           "[1,2,3]",
		`(reverse [1 2 3])`:          "[3,2,1]",
		`(flatten [1 [2 [3]] [] 4])`: "[1,2,[3],4]",
		`(zip [1 2 3] ["a" "b"])`:    `[[1,"a"],[2,"b"]]`,
		`(chunk [1 2 3 4 5] 2)`:      "[[1,2],[3,4],[5]]",
		`[(any [1 2 3] (lambda (x) (= x 2))) (all [2 4] (lambda (x) true))]`: "[true,true]",
		`(chunk [1 2] 9223372036854775807)`:                                  "[[1,2]]",
	} {
		check(t, rt.NewSession(), src, want)
	}
}

func TestListPredicates(t *testing.T) {
	calls := 0
	rt := New(Config{})
	if err := rt.Register("test.record x", "Record callback calls.", func(_ context.Context, _ []any) (any, error) {
		calls++
		return int64(calls), nil
	}); err != nil {
		t.Fatal(err)
	}
	s := rt.NewSession()
	defer s.Close()
	check(t, s, `[(any [] not) (all [] not)]`, "[false,true]")
	check(t, s, `(any [1 2 3] (lambda (x) (= (test.record x) 2)))`, "true")
	if calls != 2 {
		t.Fatalf("any invoked predicate %d times, want 2", calls)
	}
	check(t, s, `(all [1 2 3] (lambda (x) (< (test.record x) 3)))`, "false")
	if calls != 3 {
		t.Fatalf("all did not stop after the first false result, calls = %d", calls)
	}
	for _, src := range []string{`(any [] 1)`, `(all [] 1)`} {
		if _, err := s.Eval(ctx, src); err == nil || !strings.Contains(err.Error(), "expected function") {
			t.Errorf("%s: got %v", src, err)
		}
	}
}

func TestListLimits(t *testing.T) {
	for _, src := range []string{`(append [1 2] 3)`, `(flatten [[1 2] [3]])`, `(zip [1 2 3] [4 5 6])`, `(chunk [1 2 3] 1)`} {
		rt := New(Config{MaxCollection: 2})
		if _, err := rt.Eval(ctx, src); err == nil || !strings.Contains(err.Error(), "collection limit") {
			t.Errorf("%s: got %v", src, err)
		}
	}
	for _, src := range []string{`(chunk [] 0)`, `(chunk [] -1)`} {
		if _, err := New(Config{}).Eval(ctx, src); err == nil {
			t.Errorf("%s: expected error", src)
		}
	}
}
