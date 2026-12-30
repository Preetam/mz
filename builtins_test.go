package mz

import (
	"strings"
	"testing"
)

func TestBuiltinCatalog(t *testing.T) {
	rt := New(Config{})
	result, err := rt.Eval(ctx, "(help)")
	if err != nil {
		t.Fatal(err)
	}
	entries := result.Value.([]any)
	if len(entries) != len(builtins) {
		t.Fatalf("%d definitions, %d discoverable functions", len(builtins), len(entries))
	}
	for _, b := range builtins {
		name, _, _ := strings.Cut(b.signature, " ")
		if !validPath(name) || isSpecialForm(name) || b.run == nil || b.description == "" || b.minArgs < 0 || b.maxArgs < -1 || b.maxArgs >= 0 && b.maxArgs < b.minArgs {
			t.Errorf("invalid builtin %q", b.signature)
		}
		if b.minArgs > 0 {
			_, err := rt.Eval(ctx, "("+name+")")
			if err == nil || !strings.Contains(err.Error(), "expects") {
				t.Errorf("missing arity check for %s: %v", name, err)
			}
		}
	}
}
