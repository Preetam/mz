package mz

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestSessionDiscovery(t *testing.T) {
	rt := New(Config{})
	s := rt.NewSession()
	defer s.Close()
	check(t, s, `(define rows [{"id" 1}])`, `[{"id":1}]`)
	check(t, s, `(define inspect (lambda (arg) (let ((temp 1)) (session.vars)))) (define empty nil)`, "nil")
	check(t, s, `(inspect "private")`, `[{"name":"empty","type":"nil"},{"name":"inspect","type":"function"},{"name":"rows","type":"list"}]`)
	check(t, s, `(define rows 2) (pluck (session.vars) "type")`, `["nil","function","integer"]`)
	other := rt.NewSession()
	defer other.Close()
	check(t, other, "(session.vars)", "[]")
}

func TestNamespaceHelp(t *testing.T) {
	rt := New(Config{MaxCollection: 8})
	handler := func(context.Context, []any) (any, error) { return nil, nil }
	for _, name := range []string{"store.write", "store.read.one", "stores.other"} {
		if err := rt.Register(name, "Test capability", handler); err != nil {
			t.Fatal(err)
		}
	}
	s := rt.NewSession()
	defer s.Close()
	check(t, s, `(pluck (help "json") "name")`, `["json.parse","json.stringify"]`)
	check(t, s, `(pluck (help "store") "name")`, `["store.read.one","store.write"]`)
	check(t, s, `(get (help "store.write") "signature")`, "(store.write)")
	if _, err := s.Eval(ctx, `(help "stor")`); err == nil {
		t.Fatal("matched partial namespace")
	}
	if err := rt.Register("store", "Exact match", handler); err != nil {
		t.Fatal(err)
	}
	check(t, s, `(get (help "store") "description")`, "Exact match")
}

func TestAccountPipeline(t *testing.T) {
	s := New(Config{}).NewSession()
	defer s.Close()
	check(t, s, `(define accounts [
 {"name" "A" "revenue" 12000}
 {"name" "B" "revenue" 20000}
 {"name" "C" "revenue" 20000}
 {"name" "D" "revenue" 9000}])
 (count accounts)`, "4")
	check(t, s, `(-> accounts
 (filter (lambda (a) (> a.revenue 10000)))
 (sort-by "revenue" "desc")
 (take 10)
 (pluck "name"))`, `["B","C","A"]`)
	check(t, s, `(pluck (sort-by accounts "revenue") "name")`, `["D","A","B","C"]`)
	check(t, s, `(pluck (sort-by accounts (lambda (a) a.name) "desc") "name")`, `["D","C","B","A"]`)
	check(t, s, `(pluck accounts "name")`, `["A","B","C","D"]`)
	for _, src := range []string{`(sort-by accounts "absent")`, `(sort-by [] nil)`, `(sort-by accounts "name" "bad")`} {
		if _, err := s.Eval(ctx, src); err == nil || !strings.Contains(err.Error(), "sort-by") {
			t.Errorf("%s: %v", src, err)
		}
	}
}

// Persisting a procedure must never freeze the caller's authorization.
func TestSavedCapabilityUsesCurrentContext(t *testing.T) {
	type permission struct{}
	denied := errors.New("permission denied")
	rt := New(Config{})
	err := rt.Register("reports.read", "Read report", func(ctx context.Context, _ []any) (any, error) {
		if ctx.Value(permission{}) != true {
			return nil, denied
		}
		return 42, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	s := rt.NewSession()
	defer s.Close()
	allowed := context.WithValue(ctx, permission{}, true)
	r, err := s.Eval(allowed, `(define read (lambda () (reports.read))) (read)`)
	if err != nil || r.Value != int64(42) {
		t.Fatal(r, err)
	}
	if _, err := s.Eval(ctx, "(read)"); !errors.Is(err, denied) {
		t.Fatalf("expected denial, got %v", err)
	}
}
