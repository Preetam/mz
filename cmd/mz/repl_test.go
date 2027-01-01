package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Preetam/mz"
)

func TestPermissions(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.Mkdir("data", 0700); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"script.mz": `(import "child.mz")`, "child.mz": "42"} {
		if err := os.WriteFile(filepath.Join("data", name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		args         []string
		output, fail string
	}{
		{[]string{"run", "data/script.mz"}, "", "does not exist"},
		{[]string{"run", "--allow-read=data", "data/script.mz"}, "42\n", ""},
		{[]string{"eval", "--allow-read=data", `(fs.write "data/child.mz" "bad")`}, "", "permission"},
		{[]string{"eval", "--allow-read=.", `(fs.list "/data")`}, "[\"child.mz\",\"script.mz\"]\n", ""},
		{[]string{"eval", "--allow-write=data", `(fs.read "data/child.mz")`}, "", "permission"},
		{[]string{"eval", "--allow-write=data", `(fs.write "elsewhere" "bad")`}, "", "permission"},
		{[]string{"eval", "--allow-write=data", "--allow-read=data", `(fs.write "data/c" "hi") (fs.read "data/c")`}, "hi\n", ""},
		{[]string{"eval", "--allow-write=data", `(fs.remove "data/c")`}, "nil\n", ""},
		{[]string{"eval", "--bad", "42"}, "", "flag"},
		{[]string{"eval", "-42"}, "-42\n", ""},
		{[]string{"eval", "--", "-42"}, "-42\n", ""},
	} {
		var out bytes.Buffer
		err := run(context.Background(), tc.args, strings.NewReader(""), &out, io.Discard)
		if out.String() != tc.output || err == nil && tc.fail != "" || err != nil && (tc.fail == "" || !strings.Contains(err.Error(), tc.fail)) {
			t.Errorf("%v output=%q err=%v", tc.args, out.String(), err)
		}
	}
}

func TestEditor(t *testing.T) {
	s := mz.New(mz.Config{}).NewSession()
	defer s.Close()
	if _, err := s.Eval(t.Context(), "(define my-name 7)"); err != nil {
		t.Fatal(err)
	}
	sh := shell{session: s}
	for prefix, want := range map[string]string{"(strings.upp": "er", "(+ my-": "name", ":res": "et"} {
		got, _ := sh.Do([]rune(prefix), len(prefix))
		if len(got) != 1 || string(got[0]) != want {
			t.Fatal(prefix, got)
		}
	}
	line := string(sh.Paint([]rune(`(")" [1]) ; ]`), 0))
	if !strings.Contains(line, "\x1b[32m") || strings.Contains(line, "\x1b[31m") {
		t.Fatal(line)
	}
	if !strings.Contains(string(sh.Paint([]rune("(]"), 0)), "\x1b[31m") {
		t.Fatal("missing mismatch")
	}
}

func TestReplCommands(t *testing.T) {
	var out, diag bytes.Buffer
	in := strings.NewReader(":help\n(define x 1)\n:vars\n:reset\n:vars\nx\n:quit\n(print 99)\n")
	if err := run(t.Context(), []string{"repl"}, in, &out, &diag); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), commands) || !strings.Contains(out.String(), `"name":"x"`) || !strings.Contains(out.String(), "[]") || strings.Contains(out.String(), "99") || !strings.Contains(diag.String(), "undefined symbol x") {
		t.Fatal(out.String(), diag.String())
	}
}
