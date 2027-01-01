package mz_test

import (
	"context"
	"errors"
	"io/fs"

	"strings"
	"testing"

	"github.com/Preetam/mz"
	"github.com/Preetam/mz/workspace"
)

func TestLargeCSV(t *testing.T) {
	const rows = 110_000
	ws := &workspace.Memory{}
	// Larger than MaxString and MaxCollection. Only the work budget changes.
	if err := ws.Write(t.Context(), "data", strings.Repeat("1,\"a,b\nc\",12\r\n", rows)); err != nil {
		t.Fatal(err)
	}
	rt := mz.New(mz.Config{Workspace: ws, MaxSteps: 8_000_000})
	if _, err := rt.Eval(t.Context(), `(fs.read "data")`); !errors.Is(err, mz.ErrWorkspaceLimit) {
		t.Fatal(err)
	}
	result, err := rt.Eval(t.Context(), `(csv.reduce "data" (lambda (sum row) (+ sum (number (last row)))) 0)`)
	if err != nil || result.Value != int64(rows*12) {
		t.Fatal(result, err)
	}
}

type testStream struct {
	mz.File
	closed     bool
	brokenInfo bool
	closeErr   error
}

func (s *testStream) Stat() (fs.FileInfo, error) {
	info, err := s.File.Stat()
	if s.brokenInfo {
		return brokenInfo{info}, err
	}
	return info, err
}

func (s *testStream) Close() error {
	s.closed = true
	return errors.Join(s.File.Close(), s.closeErr)
}

type streamWorkspace struct {
	workspace.Memory
	input testStream
}

func newStreamWorkspace(t *testing.T, text string) *streamWorkspace {
	t.Helper()
	w := new(streamWorkspace)
	if err := w.Write(t.Context(), "input", text); err != nil {
		t.Fatal(err)
	}
	return w
}

func (w *streamWorkspace) Open(ctx context.Context, name string, flags int) (mz.File, error) {
	f, err := w.Memory.Open(ctx, name, flags)
	if err != nil {
		return nil, err
	}
	w.input.File = f
	return &w.input, nil
}

func TestStreamFailures(t *testing.T) {
	for _, tc := range []struct {
		op, data, callback, want string
		limit                    bool
	}{
		{"csv.reduce", "a,b\n3\n", "(lambda (n row) n)", "record 2", false},
		{"csv.reduce", "a,b\n1,\"unterminated", "(lambda (n row) n)", "line 2", false},
		{"csv.reduce", "a,\xff", "(lambda (n row) n)", "invalid UTF-8", false},
		{"csv.reduce", "a,b\n1,2", "(lambda (a row) (number (last row)))", "record 1", false},
		{"csv.reduce", "\"" + strings.Repeat("a\n", 60), "(lambda (n row) n)", "MaxString", true},
		{"csv.reduce", strings.Repeat("x,", 20) + "x", "(lambda (n row) n)", "collection limit", true},
		{"fs.reduce-lines", strings.Repeat("x", 100), "(lambda (n row) n)", "MaxString", true},
		{"fs.reduce-lines", "ok\n\xff", "(lambda (n row) n)", "record 2", false},
		{"fs.reduce-lines", strings.Repeat("a\n", 500), "(lambda (n line) (+ n 1))", "step limit", true},
	} {
		t.Run(tc.want, func(t *testing.T) {
			ws := newStreamWorkspace(t, tc.data)
			rt := mz.New(mz.Config{Workspace: ws, MaxString: 64, MaxCollection: 16, MaxSteps: 500})
			src := "(" + tc.op + " \"input\" " + tc.callback + " 0)"
			if tc.limit {
				src = "(try " + src + " (catch e nil))"
			}
			_, err := rt.Eval(t.Context(), src)
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "input: record") || !ws.input.closed {
				t.Fatalf("%s: %v, closed %t", src, err, ws.input.closed)
			}
		})
	}
}

func TestStreamCleanup(t *testing.T) {
	for _, cancelDuringRead := range []bool{true, false} {
		ctx, cancel := context.WithCancel(t.Context())
		closeErr := errors.New("close failed")
		ws := newStreamWorkspace(t, "one\ntwo\n")
		ws.input.closeErr = closeErr
		rt := mz.New(mz.Config{Workspace: ws})
		calls := 0
		err := rt.Register("accept acc line", "Consume a line.", func(context.Context, []any) (any, error) {
			calls++
			if cancelDuringRead {
				cancel()
			}
			return nil, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		_, err = rt.Eval(ctx, `(fs.reduce-lines "input" accept nil)`)
		cancel()
		if !ws.input.closed || !errors.Is(err, closeErr) || cancelDuringRead && (!errors.Is(err, context.Canceled) || calls != 1) {
			t.Fatal(calls, err)
		}
	}
}

func TestStreamBoundaries(t *testing.T) {
	ws := &workspace.Memory{}
	rt := mz.New(mz.Config{Workspace: ws, MaxString: 32})
	for _, op := range []string{"fs.reduce-lines", "csv.reduce"} {
		for _, data := range []string{"", strings.Repeat("a", 32), strings.Repeat("x", 30) + "\r\n", strings.Repeat("x\n", 16)} {
			if err := ws.Write(t.Context(), "input", data); err != nil {
				t.Fatal(err)
			}
			r, err := rt.Eval(t.Context(), "("+op+" \"input\" (lambda (n x) (+ n 1)) 0)")
			if err != nil || r.Value != int64(len(strings.Fields(data))) {
				t.Fatal(op, data, r, err)
			}
		}
	}
}

func TestCSVLimits(t *testing.T) {
	for _, src := range []string{
		`(csv.stringify [[(strings.repeat "x" 5000) (strings.repeat "y" 5000)]])`,
		`(csv.parse "a,b,c,d\n")`,
		`(csv.parse "a\nb\nc\nd\n")`,
	} {
		_, err := mz.New(mz.Config{MaxCollection: 3, MaxString: 6000}).Eval(t.Context(), src)
		if err == nil || !strings.Contains(err.Error(), "limit") {
			t.Errorf("%s: %v", src, err)
		}
	}
}

func TestWorkspaceDiscovery(t *testing.T) {
	rt := mz.New(mz.Config{Workspace: &workspace.Memory{}})
	_, err := rt.Eval(t.Context(), `(assert (contains csv "reduce")) (assert (contains (pluck (help "fs") "name") "fs.copy"))`)
	if err != nil {
		t.Fatal(err)
	}
}

func TestReadAndCloseFailure(t *testing.T) {
	ws := newStreamWorkspace(t, "invalid UTF-8: \xff")
	ws.input.closeErr = errors.New("close failed")
	_, err := mz.New(mz.Config{Workspace: ws}).Eval(t.Context(), `(fs.read "input")`)
	if !errors.Is(err, ws.input.closeErr) || !strings.Contains(err.Error(), "invalid UTF-8") {
		t.Fatal(err)
	}
}
