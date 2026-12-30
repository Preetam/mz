package main

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestREPL(t *testing.T) {
	var out, diag strings.Builder
	err := run(context.Background(), []string{"repl"}, strings.NewReader("(define x\n 42)\nmissing\n(+ x 1)\n"), &out, &diag)
	if err != nil || !strings.Contains(out.String(), "... 42\nmz> mz> 43") || !strings.Contains(diag.String(), "undefined") {
		t.Fatal(err, out.String(), diag.String())
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestOutputError(t *testing.T) {
	for _, args := range [][]string{{"eval", "1"}, {"eval", "(print 1)"}, {"repl"}} {
		err := run(context.Background(), args, strings.NewReader(""), brokenWriter{}, io.Discard)
		if !errors.Is(err, io.ErrClosedPipe) {
			t.Errorf("%v: %v", args, err)
		}
	}
}

func TestCommands(t *testing.T) {
	for _, tc := range []struct {
		args                   []string
		input, output, failure string
	}{
		{[]string{"eval", `(print "ready") (+ 1 2)`}, "", "ready\n3\n", ""},
		{[]string{"run", "../../examples/pipeline.mz"}, "", "50\n", ""},
		{[]string{"eval", "(missing)"}, "", "", "undefined symbol"},
		{[]string{"repl"}, "(+ 1\n", "mz> ... ", "expected )"},
		{[]string{"run"}, "", "", "usage:"},
	} {
		t.Run(tc.args[0], func(t *testing.T) {
			var out, diag strings.Builder
			err := run(context.Background(), tc.args, strings.NewReader(tc.input), &out, &diag)
			if (err == nil) != (tc.failure == "") || (err != nil && !strings.Contains(err.Error(), tc.failure)) || out.String() != tc.output || diag.Len() != 0 {
				t.Fatalf("%v: output %q, diagnostics %q, error %v", tc.args, out.String(), diag.String(), err)
			}
		})
	}
}
