package mz_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Preetam/mz"
	"github.com/Preetam/mz/workspace"
)

// Each file is a standalone program. The suite only depends on the public
// host API so another evaluator can run the same corpus.
func TestConformance(t *testing.T) {
	paths, err := filepath.Glob("tests/*.mz")
	if err != nil || len(paths) == 0 {
		t.Fatalf("conformance files: %v", err)
	}
	for _, file := range paths {
		t.Run(filepath.Base(file), func(t *testing.T) {
			src, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			s := mz.New(mz.Config{Workspace: &workspace.Memory{}}).NewSession()
			defer s.Close()
			result, err := s.EvalSource(t.Context(), file, string(src))
			if err != nil {
				t.Fatal(err)
			}
			if result.Value != true {
				t.Fatalf("expected a final passing assertion, got %v", result.Value)
			}
		})
	}
}

func TestCallbackOrder(t *testing.T) {
	rt := mz.New(mz.Config{})
	for _, tc := range []struct{ src, output string }{
		{`(map [3 2 1] print)`, "3\n2\n1\n"},
		{`(filter [3 2 1] print)`, "3\n2\n1\n"},
		{`(reduce [3 2 1] (lambda (a b) (print a b) (+ a b)) 0)`, "0 3\n3 2\n5 1\n"},
		{`(map-values {"b" 1 "a" 2} print)`, "2\n1\n"},
		{`(any [1 2 3] (lambda (x) (print x) (= x 2)))`, "1\n2\n"},
	} {
		result, err := rt.Eval(t.Context(), tc.src)
		if err != nil || result.Output != tc.output {
			t.Errorf("%s: got %q, %v", tc.src, result.Output, err)
		}
	}
}
