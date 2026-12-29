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
