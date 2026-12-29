package main

import (
	"context"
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
