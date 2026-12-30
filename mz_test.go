package mz

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

var ctx = context.Background()

func check(t *testing.T, s *Session, src, want string) {
	t.Helper()
	r, err := s.Eval(ctx, src)
	if err != nil {
		t.Fatalf("%s: %v", src, err)
	}
	got, err := s.rt.Format(ctx, r.Value)
	if err != nil || got != want {
		t.Fatalf("%s: got %q (%v), want %q", src, got, err, want)
	}
}

func TestLanguage(t *testing.T) {
	rt := New(Config{})
	for src, want := range map[string]string{
		`(define add (lambda (x) (lambda (y) (+ x y))))
 (define f (add 5)) (let ((x 99)) (f 2))`: "7",
		`(define x 3) (let ((x 2) (y x)) (+ x y))`:                                       "5",
		`(do (define f (lambda (x) (define y (* 2 x)) y)) (f 4))`:                        "8",
		`[(and false (error "no")) (or 0 missing) (if nil x 1) (not "")]`:                "[false,0,1,false]",
		`(-> [1 2 3] (map (lambda (n) (* n n))) (reduce + 10))`:                          "24",
		`(define user {"address" {"city" "NY"}}) [user.address.city (get user "other")]`: `["NY",null]`,
		`(define json {"parse" 8}) json.parse`:                                           "8",
		`(define xs [3 1 2]) [(sort xs) (set xs 0 7) xs (get xs 8)]`:                     "[[1,2,3],[7,1,2],[3,1,2],null]",
		`(define xs [{"k" "b"} {"k" "a"} {"k" "a" "v" 2}])
 (-> xs (sort-by (lambda (x) x.k)) (group-by (lambda (x) x.k)))`: `{"a":[{"k":"a"},{"k":"a","v":2}],"b":[{"k":"b"}]}`,
		`(define x {"z" 1 "a" 2}) [(keys x) (values x) (merge x {"a" 9}) (set x "z" 0) x]`:                                             `[["a","z"],[2,1],{"a":9,"z":1},{"a":2,"z":0},{"a":2,"z":1}]`,
		`(unique [1 1.0 [2] [2] {"a" nil} {"b" nil}])`:                                                                                 `[1,[2],{"a":null},{"b":null}]`,
		`(concat (take (range 10) 2) (drop (range 5 0 -2) 1))`:                                                                         "[0,1,3,1]",
		`[(find [1 4 7] (lambda (x) (> x 2))) (contains [1 2] 2) (contains "abc" "bc")]`:                                               "[4,true,true]",
		`[(min [1 3]) (max [1 3]) (mean [1 2]) (abs -2) (% 7 2) (/ 3 2) (- 2)]`:                                                        "[1,3,1.5,2,1,1.5,-2]",
		`[(type 2) (type 2.0) (number "4") (str true) (> 9007199254740993 9007199254740992.0)]`:                                        `["integer","float",4,"true",true]`,
		`(-> " a-b " (strings.trim) (strings.upper) (strings.split "-") (strings.join ":") (strings.replace ":" "_") (strings.lower))`: "a_b",
		`[(count "é界") (strings.slice "aé界" 1 2) (strings.split "" "")]`:                                                               `[2,"é",[]]`,
		`(-> {"a" [nil true 1.25 9223372036854775807]} (json.stringify) (json.parse))`:                                                 `{"a":[null,true,1.25,9223372036854775807]}`,
		`(get (help "json.parse") "signature")`:                                                                                        "(json.parse text)",
		`(contains (pluck (help) "name") "map")`:                                                                                       "true",
	} {
		check(t, rt.NewSession(), src, want)
	}
}

func TestSession(t *testing.T) {
	rt := New(Config{})
	s := rt.NewSession()
	r, err := s.Eval(ctx, `(print "hi" 1) (define x [{"v" 42}])`)
	if err != nil || r.Output != "hi 1\n" {
		t.Fatal(r, err)
	}
	r.Value.([]any)[0].(map[string]any)["v"] = 0
	check(t, s, `(+ (get (get x 0) "v") 1)`, "43")
	if _, err := rt.Eval(ctx, "x"); err == nil {
		t.Fatal("leaked x")
	}
	s.Close()
	if _, err := s.Eval(ctx, "1"); !errors.Is(err, ErrSessionClosed) {
		t.Fatal("closed")
	}
}

func TestRegister(t *testing.T) {
	rt := New(Config{})
	s := rt.NewSession()
	f := func(c context.Context, a []any) (any, error) {
		if c != ctx || len(a) != 1 {
			return nil, errors.New("bad arguments")
		}
		xs := a[0].([]any)
		v := xs[0].(int64)
		xs[0] = nil
		return map[string][]int{"result": {int(v * 2)}}, nil
	}
	if err := rt.Register("example.double xs", "Double", f); err != nil {
		t.Fatal(err)
	}
	if rt.Register("example.double xs", "Double", f) == nil {
		t.Fatal("duplicate registration")
	}
	check(t, s, `(define xs [4]) [(example.double xs) xs (get (help "example.double") "description")]`, `[{"result":[8]},[4],"Double"]`)
	if _, err := s.Eval(ctx, `(example.double)`); err == nil {
		t.Fatal("expected native error")
	}
}

func TestLimits(t *testing.T) {
	c, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := New(Config{}).Eval(c, "1"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		c           Config
		src, reason string
	}{
		{Config{MaxDepth: 20}, `(define f (lambda () (+ 1 (f)))) (f)`, "depth"},
		{Config{MaxDepth: 2}, "[[[]]]", "depth"},
		{Config{MaxSteps: 100}, "(range 10000)", "step"},
		{Config{MaxSteps: 1000}, "(unique (range 100))", "step"},
		{Config{MaxCollection: 4}, "(range 5)", "collection"},
		{Config{MaxString: 8}, `(strings.replace "abc" "" "xyz")`, "string"},
		{Config{MaxOutput: 3}, `(print "abc")`, "output"},
		{Config{MaxSource: 3}, "true", "source"},
		{Config{MaxString: 128}, `(json.stringify (reduce (range 30) (lambda (x _) [x x]) []))`, "string"},
	} {
		if _, err := New(tc.c).Eval(ctx, tc.src); err == nil || !strings.Contains(err.Error(), tc.reason) {
			t.Errorf("%s: %v", tc.src, err)
		}
	}
}

func TestParser(t *testing.T) {
	p := parser{source: "; comment\n  [α, \"a;\\\"b\"]", cursor: position{1, 1, ""}}
	var tokens []string
	for {
		x, err := p.next()
		if err != nil {
			t.Fatal(err)
		}
		if x.token == "" {
			break
		}
		tokens = append(tokens, x.token)
		if x.token == "[" && x.position != (position{2, 3, ""}) {
			t.Fatal(x)
		}
	}
	if !reflect.DeepEqual(tokens, []string{"[", "α", `"a;\"b"`, "]"}) {
		t.Fatal(tokens)
	}
	rt := New(Config{})
	for _, src := range []string{`(if)`, `(+ 2]`, `{1}`, `{1 2}`, `"bad\q"`, `(lambda x x)`, `(let (x) x)`, `(1)`, `(get [] "a")`, `(set [] -1 2)`, `(/ 2 0)`, `(json.parse "1 2")`, `(range 2 3 0)`, `(assert false)`, `(error "bad")`, `missing`, `(map [] )`} {
		_, err := rt.Eval(ctx, "; first\n  "+src)
		var e *Error
		if !errors.As(err, &e) || e.Line != 2 || e.Column < 3 || e.Incomplete {
			t.Errorf("%s: %v", src, err)
		}
	}
}

func FuzzParse(f *testing.F) {
	for _, s := range []string{"(a [1])", ";c\n{", `"x\""`, ")))", "[λ]"} {
		f.Add(s)
	}
	rt := New(Config{MaxSteps: 5000, MaxSource: 8192, MaxDepth: 32})
	f.Fuzz(func(t *testing.T, src string) {
		_, err := rt.Eval(ctx, src)
		var e *Error
		if err != nil && !errors.As(err, &e) {
			t.Fatal(err)
		}
	})
}

func TestJSONLimits(t *testing.T) {
	for _, src := range []string{`(json.parse "[1,2,3]")`, `(json.parse "[[[[[[0]]]]]]")`, `(json.parse "[1,")`, `(json.parse "{")`} {
		if _, err := New(Config{MaxCollection: 2, MaxDepth: 5}).Eval(ctx, src); err == nil {
			t.Errorf("accepted %s", src)
		}
	}
}

func TestCancellationDuringMap(t *testing.T) {
	c, cancel := context.WithCancel(ctx)
	defer cancel()
	rt := New(Config{})
	calls := 0
	err := rt.Register("stop x", "Cancel", func(context.Context, []any) (any, error) {
		calls++
		cancel()
		return nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = rt.Eval(c, "(map (range 1000) stop)")
	if !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatal(err, calls)
	}
}

func TestConcurrentSession(t *testing.T) {
	s := New(Config{}).NewSession()
	defer s.Close()
	check(t, s, "(define counter 0)", "0")
	done := make(chan error, 20)
	for i := 0; i < cap(done); i++ {
		go func() { _, err := s.Eval(ctx, "(define counter (+ counter 1))"); done <- err }()
	}
	for i := 0; i < cap(done); i++ {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	check(t, s, "counter", "20")
}

func TestTailCalls(t *testing.T) {
	s := New(Config{MaxDepth: 16}).NewSession()
	defer s.Close()
	check(t, s, `
 (define sum-to (lambda (n acc)
   (if (= n 0) acc (sum-to (- n 1) (+ acc n)))))
 (sum-to 10000 0)`, "50005000")
	check(t, s, `
 (define even (lambda (n) (or (= n 0) (odd (- n 1)))))
 (define odd (lambda (n)
   (and (> n 0) (let ((x n)) (do nil (-> x (- 1) (even)))))))
 (map [1000 1001] even)`, "[true,false]")
	check(t, s, `
 (define keep (lambda (n f)
   (if (= n 0) (f) (keep (- n 1) (lambda () n)))))
 (keep 100 nil)`, "1")
}

func TestTailCallLimits(t *testing.T) {
	rt := New(Config{MaxDepth: 12, MaxSteps: 10000})
	_, err := rt.Eval(ctx, `(define loop (lambda () (loop))) (loop)`)
	if err == nil || !strings.Contains(err.Error(), "step limit") {
		t.Fatal(err)
	}
	c, cancel := context.WithCancel(ctx)
	defer cancel()
	err = rt.Register("watch n", "Cancel at 100", func(_ context.Context, a []any) (any, error) {
		if a[0] == int64(100) {
			cancel()
		}
		return nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = rt.Eval(c, `(define loop (lambda (n) (watch n) (loop (+ n 1)))) (loop 0)`)
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestTailCallLocation(t *testing.T) {
	_, err := New(Config{}).Eval(ctx, `(define f (lambda (n)
  (if (= n 0)
    (/ 1 0)
    (f (- n 1)))))
(f 500)`)
	var loc *Error
	if !errors.As(err, &loc) || loc.Line != 3 || loc.Column != 5 {
		t.Fatal(err)
	}
}

func TestParseErrors(t *testing.T) {
	rt := New(Config{})
	for _, tc := range []struct {
		src        string
		column     int
		incomplete bool
	}{
		{"[1", 3, true},
		{"[α )", 4, false},
		{"  \"abc", 3, true},
		{strings.Repeat("9", 1235), 1, false},
		{"1e9999", 1, false},
	} {
		t.Run(tc.src, func(t *testing.T) {
			_, err := rt.newEvaluator(context.Background()).parse(tc.src)
			var loc *Error
			if !errors.As(err, &loc) || loc.Column != tc.column || loc.Incomplete != tc.incomplete {
				t.Fatalf("got %v, want column %d, incomplete %t", err, tc.column, tc.incomplete)
			}
		})
	}
}

func TestCallDepth(t *testing.T) {
	s := New(Config{MaxDepth: 16}).NewSession()
	defer s.Close()
	// At the base case, 15 active lambdas and the comparison use 16 slots.
	for _, body := range []string{"(+ 1 (f (- n 1)))", "(+ 1 (do (let () (f (- n 1)))))"} {
		check(t, s, "(define f (lambda (n) (if (= n 0) 0 "+body+"))) (f 14)", "14")
		if _, err := s.Eval(ctx, "(f 15)"); err == nil || !strings.Contains(err.Error(), "call depth limit") {
			t.Fatalf("%s: %v", body, err)
		}
	}
}

func TestRecursiveFactorial(t *testing.T) {
	s := New(Config{}).NewSession()
	defer s.Close()
	check(t, s, `(define fact (lambda (n) (if (<= n 1) 1 (* n (fact (- n 1))))))
 (= (fact 100) (reduce (range 1 101) * 1))`, "true")
}

func TestPendingExpressions(t *testing.T) {
	// Each call leaves 32 additions pending, well below the parser limit.
	body := strings.Repeat("(+ 1 ", 32) + "(f)" + strings.Repeat(")", 32)
	_, err := New(Config{}).Eval(ctx, "(define f (lambda () "+body+")) (f)")
	if err == nil || !strings.Contains(err.Error(), "pending expression depth limit") {
		t.Fatal(err)
	}
}
