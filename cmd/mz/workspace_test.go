package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkspaceReport(t *testing.T) {
	script, err := filepath.Abs("../../examples/workspace.mz")
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	for _, dir := range []string{"data", "reports"} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(name, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("data/a.csv", "region,cents\r\nEast,25\r\n\"West, US\",40\r\n")
	write("data/b.csv", "region,cents\nEast,-2")
	write("data/notes.txt", "ignore")
	invoke := func(failure string, args ...string) string {
		t.Helper()
		var out bytes.Buffer
		err := run(t.Context(), args, strings.NewReader(""), &out, io.Discard)
		if err == nil && failure != "" || err != nil && (failure == "" || !strings.Contains(err.Error(), failure)) {
			t.Fatalf("%v: %v", args, err)
		}
		return out.String()
	}
	report := []string{"run", "--allow-read=data", "--allow-write=reports", script}
	const want = `{"East":23,"West, US":40}` + "\n"
	if got := invoke("", report...); got != want {
		t.Fatal(got)
	}
	write("data/b.csv", "region,cents\nEast,unknown")
	invoke("b.csv: record 2", report...)
	// A new process can read the last good report after a failed refresh.
	if got := invoke("", "eval", "--allow-read=reports", `(fs.read "/reports/sales/summary.json")`); got != want {
		t.Fatal(got)
	}
	invoke("permission", "eval", "--allow-write=data", `(csv.reduce "data/a.csv" append [])`)
	invoke("permission", "eval", "--allow-read=data", `(fs.append "data/a.csv" "x")`)
	invoke("permission", "eval", "--allow-read=data", `(fs.reduce-lines "/reports/sales/summary.json" append [])`)
	invoke("step limit", "eval", "--max-steps=50", "(count (range 100))")
	invoke("exceeds 16 bytes", "eval", "--allow-read=data", "--max-string=16", `(fs.read "data/a.csv")`)
}

func TestSavedReport(t *testing.T) {
	script, err := filepath.Abs("../../examples/scripts.mz")
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	for _, args := range [][]string{
		{"run", "--allow-read=.", "--allow-write=.", script},
		{"run", "--allow-read=.", "reports/report.mz"},
	} {
		var out bytes.Buffer
		if err := run(t.Context(), args, strings.NewReader(""), &out, io.Discard); err != nil || out.String() != "25\n" {
			t.Fatalf("%v: %s %v", args, out.String(), err)
		}
	}
}
