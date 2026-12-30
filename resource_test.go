package mz_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"slices"
	"strings"
	"testing"

	"github.com/Preetam/mz"
)

// A reader's cursor, like a database cursor, belongs to the session.
func ExampleRuntime_RegisterWithResources() {
	rt := mz.New(mz.Config{MaxResources: 4})
	err := rt.RegisterWithResources("reader.open text", "Open a string reader.",
		func(_ context.Context, rs *mz.Resources, args []any) (any, error) {
			if len(args) != 1 {
				return nil, errors.New("expected text")
			}
			text, ok := args[0].(string)
			if !ok {
				return nil, errors.New("expected text")
			}
			return rs.Open("reader", func() (any, error) {
				return strings.NewReader(text), nil
			})
		})
	if err != nil {
		log.Fatal(err)
	}
	err = rt.RegisterWithResources("reader.next reader", "Read the next character.",
		func(_ context.Context, rs *mz.Resources, args []any) (any, error) {
			if len(args) != 1 {
				return nil, errors.New("expected one reader")
			}
			value, err := rs.Get(args[0], "reader")
			if err != nil {
				return nil, err
			}
			ch, _, err := value.(*strings.Reader).ReadRune()
			if errors.Is(err, io.EOF) {
				return nil, nil
			}
			return string(ch), err
		})
	if err != nil {
		log.Fatal(err)
	}
	s := rt.NewSession()
	defer s.Close()
	for _, src := range []string{
		`(define r (reader.open "Go"))`,
		`(reader.next r)`,
		`(reader.next r)`,
		`(resource.close r) (count (session.resources))`,
	} {
		result, err := s.Eval(context.Background(), src)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(result.Value)
	}
	// Output:
	// <reader #1>
	// G
	// o
	// 0
}

type closeFunc func() error

func (f closeFunc) Close() error { return f() }

func register(t *testing.T, rt *mz.Runtime, sig string, handler mz.ResourceHandler) {
	t.Helper()
	if err := rt.RegisterWithResources(sig, "Test capability", handler); err != nil {
		t.Fatal(err)
	}
}

func eval(t *testing.T, s *mz.Session, src string) any {
	t.Helper()
	result, err := s.Eval(context.Background(), src)
	if err != nil {
		t.Fatalf("%s: %v", src, err)
	}
	return result.Value
}

func wantError(t *testing.T, s *mz.Session, src, message string) {
	t.Helper()
	_, err := s.Eval(context.Background(), src)
	if err == nil || !strings.Contains(err.Error(), message) {
		t.Fatalf("%s: got %v, want %q", src, err, message)
	}
}

func TestResourceOwnership(t *testing.T) {
	rt := mz.New(mz.Config{MaxResources: 1})
	var acquired, closed int
	register(t, rt, "test.open", func(_ context.Context, rs *mz.Resources, _ []any) (any, error) {
		return rs.Open("test", func() (any, error) {
			acquired++
			return closeFunc(func() error { closed++; return nil }), nil
		})
	})
	register(t, rt, "test.use handle kind", func(_ context.Context, rs *mz.Resources, args []any) (any, error) {
		_, err := rs.Get(args[0], args[1].(string))
		return true, err
	})
	s := rt.NewSession()
	defer s.Close()
	h := eval(t, s, "(define h (test.open))")
	if _, ok := h.(mz.Resource); !ok {
		t.Fatalf("got %T", h)
	}
	if _, err := json.Marshal(h); err == nil {
		t.Fatal("Go JSON encoded a handle")
	}
	eval(t, s, "(define alias (get [h] 0))")
	if eval(t, s, `(and (= alias h) (= (type alias) "resource") (test.use h "test"))`) != true {
		t.Fatal("alias failed")
	}
	if text, err := rt.Format(context.Background(), h); err != nil || text != "<test #1>" {
		t.Fatal(text, err)
	}
	if eval(t, s, `(json.stringify (session.resources))`) != `[{"id":1,"kind":"test"}]` {
		t.Fatal("unexpected metadata")
	}
	wantError(t, s, `(test.use h "different")`, "expected different")
	wantError(t, s, `(resource.close 1)`, "expected resource")
	wantError(t, s, `(resource.close {"kind" "test" "id" 1})`, "expected resource")
	wantError(t, s, `(json.stringify [h])`, "cannot encode resource")
	wantError(t, s, "(test.open)", "resource limit")
	if acquired != 1 {
		t.Fatal("factory ran despite quota")
	}

	other := rt.NewSession()
	defer other.Close()
	otherHandle := eval(t, other, "(define h (test.open))")
	if otherHandle == h {
		t.Fatal("two sessions shared identity")
	}
	if err := rt.Register("echo", "Echo nested handle", func(context.Context, []any) (any, error) {
		return map[string]any{"handles": []any{h}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	wantError(t, other, "(echo)", "another session")
	if eval(t, s, `(get (get (echo) "handles") 0)`) != h {
		t.Fatal("lost identity on round trip")
	}
	eval(t, s, "(resource.close alias)")
	if closed != 1 {
		t.Fatal(closed)
	}
	fresh := eval(t, s, "(test.open)")
	if fresh == h {
		t.Fatal("reused identity")
	}
	wantError(t, s, `(test.use h "test")`, "closed")
	wantError(t, s, "(resource.close h)", "closed")
	wantError(t, s, "(echo)", "closed")
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil || closed != 2 {
		t.Fatal(closed, err)
	}
	if eval(t, other, `(test.use h "test")`) != true {
		t.Fatal("other session affected")
	}
}

func TestCleanupOrderAndErrors(t *testing.T) {
	var order []int64
	failed := errors.New("failed close")
	rt := mz.New(mz.Config{})
	register(t, rt, "test.open id", func(_ context.Context, rs *mz.Resources, args []any) (any, error) {
		id := args[0].(int64)
		return rs.Open("test", func() (any, error) {
			return closeFunc(func() error {
				order = append(order, id)
				switch id {
				case 2:
					panic("panic in Close")
				case 3:
					return failed
				}
				return nil
			}), nil
		})
	})
	s := rt.NewSession()
	eval(t, s, "(test.open 1) (test.open 2) (test.open 3)")
	err := s.Close()
	if !errors.Is(err, failed) || strings.Contains(err.Error(), "panic in Close") || !strings.Contains(err.Error(), "panicked") || !slices.Equal(order, []int64{3, 2, 1}) {
		t.Fatal(order, err)
	}
	order = nil
	_, err = rt.Eval(context.Background(), `(test.open 3) (error "evaluation failed")`)
	if !errors.Is(err, failed) || !strings.Contains(err.Error(), "evaluation failed") || !slices.Equal(order, []int64{3}) {
		t.Fatal(order, err)
	}
	order = nil
	_, err = rt.Eval(context.Background(), `(resource.close (test.open 3))`)
	if !errors.Is(err, failed) || !slices.Equal(order, []int64{3}) {
		t.Fatal(order, err)
	}
}

func TestFailedResourceHandler(t *testing.T) {
	for _, mode := range []string{"error", "panic", "cancel", "invalid result"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			rt := mz.New(mz.Config{})
			closed := 0
			register(t, rt, "open fail", func(_ context.Context, rs *mz.Resources, args []any) (any, error) {
				h, err := rs.Open("test", func() (any, error) {
					return closeFunc(func() error { closed++; return nil }), nil
				})
				if err != nil || args[0] == false {
					return h, err
				}
				switch mode {
				case "error":
					return nil, errors.New("failed")
				case "panic":
					panic("failed")
				case "cancel":
					cancel()
				case "invalid result":
					return make(chan int), nil
				}
				return h, nil
			})
			s := rt.NewSession()
			defer s.Close()
			eval(t, s, "(define saved (open false))")
			_, err := s.Eval(ctx, "(open true)")
			if err == nil || closed != 1 {
				t.Fatal(closed, err)
			}
			if mode == "cancel" && !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
			if eval(t, s, `(pluck (session.resources) "id")`).([]any)[0] != int64(1) {
				t.Fatal("lost earlier handle")
			}
			eval(t, s, "(resource.close saved)")
			if closed != 2 {
				t.Fatal(closed)
			}
		})
	}
}

func TestResourceRollbackPreservesBothErrors(t *testing.T) {
	rt := mz.New(mz.Config{MaxResources: 1})
	failed := errors.New("setup failed")
	cleanup := errors.New("cleanup failed")
	register(t, rt, "test.open", func(_ context.Context, rs *mz.Resources, _ []any) (any, error) {
		_, err := rs.Open("test", func() (any, error) {
			return closeFunc(func() error { return cleanup }), nil
		})
		if err != nil {
			return nil, err
		}
		return nil, failed
	})
	s := rt.NewSession()
	defer s.Close()
	_, err := s.Eval(context.Background(), "\n  (test.open)")
	var loc *mz.Error
	if !errors.Is(err, failed) || !errors.Is(err, cleanup) || !errors.As(err, &loc) || loc.Line != 2 || loc.Column != 3 {
		t.Fatalf("expected both errors at 2:3, got %v", err)
	}
	if eval(t, s, "(count (session.resources))") != int64(0) {
		t.Fatal("failed cleanup retained handle")
	}
}

func TestResourceQuotaReservation(t *testing.T) {
	rt := mz.New(mz.Config{MaxResources: 1})
	called := false
	register(t, rt, "test.nested", func(_ context.Context, rs *mz.Resources, _ []any) (any, error) {
		return rs.Open("outer", func() (any, error) {
			return rs.Open("inner", func() (any, error) {
				called = true
				return 1, nil
			})
		})
	})
	s := rt.NewSession()
	defer s.Close()
	wantError(t, s, "(test.nested)", "resource limit")
	if called {
		t.Fatal("nested factory exceeded resource quota")
	}
}
