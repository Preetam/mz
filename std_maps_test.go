package mz

import (
	"strings"
	"testing"
)

func TestMapTransforms(t *testing.T) {
	s := New(Config{}).NewSession()
	defer s.Close()
	check(t, s, `(define data {"users" [{"name" "Sam" "active" nil}]})
 (define changed (set-in data ["users" 0 "name"] "Kit"))
 [(get-in data ["users" 0 "name"]) (get-in changed ["users" 0 "name"])]`, `["Sam","Kit"]`)
	check(t, s, `[(get-in data ["absent" "key"]) (get-in data ["users" 8])
 (get-in data ["users" 0 "active" "key"]) (get-in 1 []) (set-in data [] 2)]`, `[null,null,null,1,2]`)
	check(t, s, `(-> data (get-in ["users" 0]) (select-keys ["active" "missing" "name"])
 (omit ["name" "missing"]) (set-in ["a.b"] 5))`, `{"a.b":5,"active":null}`)
	check(t, s, `(-> {"z" 2 "a" 1} (entries))`, `[["a",1],["z",2]]`)
	check(t, s, `(-> (zip ["a" "b" "a"] [1 2 3]) (from-entries))`, `{"a":3,"b":2}`)
	check(t, s, `(-> [{"group" "a"} {"group" "b"} {"group" "a"}]
 (group-by "group") (map-values count))`, `{"a":2,"b":1}`)
	check(t, s, `(-> data (entries) (from-entries) (= data))`, "true")
	r, err := s.Eval(ctx, `(map-values {"z" 3 "a" 1 "b" 2} (lambda (x) (print x) x))`)
	if err != nil || r.Output != "1\n2\n3\n" {
		t.Fatal(r.Output, err)
	}
}

func TestMapTransformErrors(t *testing.T) {
	rt := New(Config{})
	for _, src := range []string{
		`(set-in {} ["absent" "x"] 1)`, `(set-in [1] [1] 3)`,
		`(get-in [1] ["x"])`, `(get-in {} 1)`, `(select-keys {} [1])`,
		`(omit {} [1])`, `(from-entries [["bad"]])`, `(from-entries [[1 2]])`,
		`(map-values {} nil)`, `(group-by [{}] "a")`, `(group-by [] nil)`,
	} {
		if _, err := rt.Eval(ctx, src); err == nil {
			t.Errorf("accepted %s", src)
		}
	}
	for _, tc := range []struct {
		config    Config
		src, want string
	}{
		{Config{MaxCollection: 3}, `(set-in {"a" 1 "b" 2 "c" 3} ["d"] 4)`, "collection limit"},
		{Config{MaxDepth: 6}, `(set-in [] (range 10) 1)`, "depth limit"},
		{Config{MaxSteps: 200}, `(map-values (from-entries (zip (map (range 500) string) (range 500))) string)`, "step limit"},
	} {
		if _, err := New(tc.config).Eval(ctx, tc.src); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v", tc.src, err)
		}
	}
}
