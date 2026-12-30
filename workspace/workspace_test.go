package workspace

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Preetam/mz"
)

func TestBackends(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	for name, w := range map[string]mz.Workspace{"memory": &Memory{}, "disk": Directory{Reader: root, Writer: root}} {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			for _, k := range []string{"x", "y"} {
				if err := w.Write(ctx, k, "hello"); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := w.Read(ctx, "x", 4); !errors.Is(err, mz.ErrWorkspaceLimit) {
				t.Fatal(err)
			}
			if _, err := w.List(ctx, ".", 1); !errors.Is(err, mz.ErrWorkspaceLimit) {
				t.Fatal(err)
			}
			if v, err := w.Read(ctx, "x", 5); err != nil || v != "hello" {
				t.Fatal(v, err)
			}
			if err := w.Remove(ctx, "y"); err != nil {
				t.Fatal(err)
			}
			if names, err := w.List(ctx, ".", 2); err != nil || !slices.Equal(names, []string{"x"}) {
				t.Fatal(names, err)
			}
			if _, err := w.Read(ctx, "y", 5); !errors.Is(err, fs.ErrNotExist) {
				t.Fatal(err)
			}
		})
	}
}
func TestDirectoryIsolation(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "safe"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "secret"), []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(filepath.Join(dir, "safe"))
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	ro := Directory{Reader: root}
	wo := Directory{Writer: root}
	if err := ro.Write(ctx, "x", "no"); !errors.Is(err, fs.ErrPermission) {
		t.Fatal(err)
	}
	if err := ro.Remove(ctx, "x"); !errors.Is(err, fs.ErrPermission) {
		t.Fatal(err)
	}
	if _, err := wo.Read(ctx, "x", 50); !errors.Is(err, fs.ErrPermission) {
		t.Fatal(err)
	}
	if _, err := wo.List(ctx, ".", 5); !errors.Is(err, fs.ErrPermission) {
		t.Fatal(err)
	}
	if err := os.Symlink("..", filepath.Join(dir, "safe", "link")); err != nil {
		t.Skip(err)
	}
	for _, name := range []string{"../secret", "link/secret", "/secret"} {
		if _, err := ro.Read(ctx, name, 50); err == nil {
			t.Fatal(name)
		}
		if err := wo.Write(ctx, name, "bad"); err == nil {
			t.Fatal(name)
		}
		if err := wo.Remove(ctx, name); err == nil {
			t.Fatal(name)
		}
	}
}

func TestStreamingBackends(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	for name, w := range map[string]mz.Workspace{"disk": Directory{Reader: root, Writer: root}, "memory": &Memory{}} {
		t.Run(name, func(t *testing.T) {
			rt := mz.New(mz.Config{Workspace: w})
			result, err := rt.Eval(t.Context(), `
   (fs.append "logs/nested/events" "first\n")
   (fs.reduce-lines "logs/nested/events"
     (lambda (n line) (fs.append "logs/nested/events" "second\n") (+ n 1)) 0)
   (fs.read "logs/nested/events")`)
			if err != nil || result.Value != "first\nsecond\n" {
				t.Fatal(result, err)
			}
		})
	}
}
