package mz_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Preetam/mz"
	"github.com/Preetam/mz/workspace"
)

func TestExamples(t *testing.T) {
	want := map[string]string{
		"notes":        "[1]",
		"observations": "55",
		"workspace":    `{"East":25,"West":40}`,
		"settings":     `{"enabled":true,"limit":10}`,
		"scripts":      "25",
		"accounts":     `{"count":2,"names":["Bob","Carol"],"revenue":800}`,
		"analysis":     `{"leader":{"name":"Bob","total":70},"names":["Bob","Alice"],"revenue":105}`,
		"functions":    `{"all":6,"mean":73.66666666666667,"passing":[63,77,81]}`,
		"pipeline":     "50",
		"sales":        `{"North":20,"South":24}`,
		"factorial":    "[1,2,6,24,120,720,5040]",
	}
	programs := mz.Examples()
	if len(programs) != len(want) {
		t.Fatalf("found %d programs and %d expected results", len(programs), len(want))
	}
	names := make([]string, 0, len(programs))
	for name := range programs {
		names = append(names, name)
	}
	slices.Sort(names)
	rt := mz.New(mz.Config{Workspace: &workspace.Memory{}})
	catalog := rt.NewSession()
	defer catalog.Close()
	checkExample(t, catalog, "(examples)", `["`+strings.Join(names, `","`)+`"]`)
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile("examples/" + name + ".mz")
			if err != nil {
				t.Fatal(err)
			}
			if programs[name] != string(data) {
				t.Fatal("Go example differs from disk")
			}
			delete(programs, name)
			result, err := catalog.Eval(context.Background(), `(examples "`+name+`")`)
			if err != nil || result.Value != string(data) {
				t.Fatalf("retrieving example: %v, %v", result.Value, err)
			}
			session := rt.NewSession()
			if name == "workspace" {
				eval(t, session, `(fs.write "/data/sales.csv" "region,cents\nEast,25\nWest,40\n")`)
			}
			defer session.Close()
			checkExample(t, session, result.Value.(string), want[name])
		})
	}
	checkExample(t, catalog, "(session.vars)", "[]")
}

func TestExampleErrors(t *testing.T) {
	for _, tc := range []struct {
		cfg       mz.Config
		src, want string
	}{
		{mz.Config{}, `(examples "../README.md")`, "unknown example"},
		{mz.Config{MaxString: 16}, `(examples "sales")`, "string limit"},
		{mz.Config{MaxCollection: 1}, "(examples)", "collection limit"},
	} {
		_, err := mz.New(tc.cfg).Eval(context.Background(), tc.src)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v", tc.src, err)
		}
	}
}

func checkExample(t *testing.T, s *mz.Session, src, want string) {
	t.Helper()
	got, err := mz.New(mz.Config{}).Format(context.Background(), eval(t, s, src))
	if err != nil || got != want {
		t.Fatalf("got %q (%v), want %q", got, err, want)
	}
}

func TestAgentGuide(t *testing.T) {
	_, rest, ok := strings.Cut(mz.Guide(), "```lisp\n")
	src, _, closed := strings.Cut(rest, "```")
	if !ok || !closed {
		t.Fatal("missing guide example")
	}
	s := mz.New(mz.Config{}).NewSession()
	defer s.Close()
	checkExample(t, s, src, `["B"]`)
}

func TestSettingsExample(t *testing.T) {
	src := mz.Examples()["settings"]
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	rt := mz.New(mz.Config{Workspace: workspace.Directory{Writer: root}})
	if _, err := rt.Eval(t.Context(), src); !errors.Is(err, fs.ErrPermission) || !strings.Contains(err.Error(), "read access required") {
		t.Fatalf("lost permission failure: %v", err)
	}
	ws := &workspace.Memory{}
	rt = mz.New(mz.Config{Workspace: ws})
	if err := ws.Write(t.Context(), "data/settings.json", `{"enabled":false}`); err != nil {
		t.Fatal(err)
	}
	s := rt.NewSession()
	defer s.Close()
	checkExample(t, s, src, `{"enabled":false,"limit":10}`)
	if err := ws.Write(t.Context(), "data/settings.json", `{"enabled":`); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.Eval(t.Context(), src); err == nil || !strings.Contains(err.Error(), "JSON") {
		t.Fatalf("lost parse failure: %v", err)
	}
}
