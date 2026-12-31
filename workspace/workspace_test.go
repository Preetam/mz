package workspace

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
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
				if err := write(ctx, w, k, "hello"); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := read(ctx, w, "x", 4); !errors.Is(err, mz.ErrWorkspaceLimit) {
				t.Fatal(err)
			}
			if _, err := w.List(ctx, ".", 1); !errors.Is(err, mz.ErrWorkspaceLimit) {
				t.Fatal(err)
			}
			if v, err := read(ctx, w, "x", 5); err != nil || v != "hello" {
				t.Fatal(v, err)
			}
			if err := w.Remove(ctx, "y"); err != nil {
				t.Fatal(err)
			}
			if names, err := w.List(ctx, ".", 2); err != nil || !slices.Equal(names, []string{"x"}) {
				t.Fatal(names, err)
			}
			if _, err := read(ctx, w, "y", 5); !errors.Is(err, fs.ErrNotExist) {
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
	if err := write(ctx, ro, "x", "no"); !errors.Is(err, fs.ErrPermission) {
		t.Fatal(err)
	}
	if err := ro.Remove(ctx, "x"); !errors.Is(err, fs.ErrPermission) {
		t.Fatal(err)
	}
	if _, err := read(ctx, wo, "x", 50); !errors.Is(err, fs.ErrPermission) {
		t.Fatal(err)
	}
	if _, err := wo.List(ctx, ".", 5); !errors.Is(err, fs.ErrPermission) {
		t.Fatal(err)
	}
	if err := os.Symlink("..", filepath.Join(dir, "safe", "link")); err != nil {
		t.Skip(err)
	}
	for _, name := range []string{"../secret", "link/secret", "/secret"} {
		if _, err := read(ctx, ro, name, 50); err == nil {
			t.Fatal(name)
		}
		if err := write(ctx, wo, name, "bad"); err == nil {
			t.Fatal(name)
		}
		if err := wo.Rename(ctx, name, "inside"); err == nil {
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

func write(ctx context.Context, w mz.Workspace, path, text string) error {
	f, err := w.Open(ctx, path, mz.CreateFile)
	if err != nil {
		return err
	}
	_, err = io.WriteString(f, text)
	return errors.Join(err, f.Close())
}

func read(ctx context.Context, w mz.Workspace, path string, n int) (string, error) {
	rt := mz.New(mz.Config{Workspace: w, MaxString: n})
	result, err := rt.Eval(ctx, fmt.Sprintf("(fs.read %q)", path))
	if err != nil {
		return "", err
	}
	return result.Value.(string), nil
}

func TestWorkspaceOperations(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	for name, w := range map[string]mz.Workspace{"memory": &Memory{}, "directory": Directory{Reader: root, Writer: root}} {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			rt := mz.New(mz.Config{Workspace: w})
			_, err := rt.Eval(ctx, `
 (assert (not (fs.exists "missing")))
 (assert (try (fs.stat "missing") (catch e (errors.is e fs.not-exist))))
 (fs.write "notes/todo" "AB\nCD\n")
 (assert (= (fs.stat "notes/todo") {"size" 6 "name" "todo" "dir" false}))
 (assert (get (fs.stat "notes") "dir"))
 (fs.copy "notes/todo" "a")
 (fs.rename "a" "other/b")
 (assert (not (fs.exists "a")))
 (fs.write-at "other/b" 3 "XY")
 (assert (= (fs.read-at "other/b" 3 99) "XY\n"))
 (assert (= (fs.read "notes/todo") "AB\nCD\n"))
 (assert (= (fs.search "other/b" "Y") [2]))
 (fs.lines "other/b" (lambda (s) (fs.append "log" s)))
 (assert (= (fs.read "log") "ABXY"))
 (fs.write "unicode" "é!")
 (assert (try (do (fs.write-at "unicode" 1 "x") false) (catch e true)))
 (assert (= (fs.read "unicode") "é!"))
 (assert (try (do (fs.read-at "unicode" 0 1) false) (catch e true)))
 (fs.write "boundary" (str (strings.repeat "a" 32767) "XYZXYZ"))
 (assert (= (fs.replace "boundary" "XYZ" "q") 2))
 (assert (= (fs.read-at "boundary" 32766 5) "aqq"))
 (fs.write "scripts/answer.mz" "(define answer 42)")
 `)
			if err != nil {
				t.Fatal(err)
			}
			result, err := mz.New(mz.Config{Workspace: w}).Eval(ctx, `(run "scripts/answer.mz") answer`)
			if err != nil || result.Value != int64(42) {
				t.Fatal(result, err)
			}
			// Leave room for one 32 KiB chunk, then exhaust the budget.
			if _, err := rt.Eval(ctx, `(fs.append "boundary" (strings.repeat "b" 4096))`); err != nil {
				t.Fatal(err)
			}
			limited := mz.New(mz.Config{Workspace: w, MaxSteps: 4150, MaxString: 32})
			_, err = limited.Eval(ctx, `(fs.copy "boundary" "log")`)
			if err == nil || !strings.Contains(err.Error(), "step limit") {
				t.Fatal(err)
			}
			result, err = rt.Eval(ctx, `(fs.read "log")`)
			if err != nil || result.Value != "ABXY" {
				t.Fatal(result, err)
			}
			names, err := w.List(ctx, ".", 20)
			if err != nil {
				t.Fatal(err)
			}
			for _, name := range names {
				if strings.HasPrefix(name, ".mz-") {
					t.Fatal(name)
				}
			}
		})
	}
}

type failingRename struct{ mz.Workspace }

func (f failingRename) Rename(context.Context, string, string) error { return fs.ErrPermission }

func TestFailedPublish(t *testing.T) {
	w := &Memory{}
	if err := w.Write(t.Context(), "original", "keep"); err != nil {
		t.Fatal(err)
	}
	rt := mz.New(mz.Config{Workspace: failingRename{w}})
	_, err := rt.Eval(t.Context(), `
 (assert (try (fs.write "original" "lose") (catch e (errors.is e fs.permission))))
 (assert (= (fs.list "/") ["original"]))
 (assert (= (fs.read "original") "keep"))`)
	if err != nil {
		t.Fatal(err)
	}
}

func TestRenameGrants(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	d := Directory{Writer: root, WritePrefix: "allowed"}
	rt := mz.New(mz.Config{Workspace: d})
	_, err = rt.Eval(t.Context(), `
 (fs.write "/allowed/file" "hello")
 (assert (try (fs.exists "/allowed/file") (catch e (errors.is e fs.permission))))
 (assert (try (fs.rename "/allowed/file" "/other/file") (catch e (errors.is e fs.permission))))
 (assert (try (fs.rename "/other/file" "/allowed/file") (catch e (errors.is e fs.permission))))
 `)
	if err != nil {
		t.Fatal(err)
	}
}

type cancelOnClose struct {
	mz.Workspace
	cancel context.CancelFunc
}

type cancelFile struct {
	mz.File
	cancel context.CancelFunc
}

func (f cancelFile) Close() error {
	err := f.File.Close()
	f.cancel()
	return err
}

func (w cancelOnClose) Open(ctx context.Context, name string, flags int) (mz.File, error) {
	f, err := w.Workspace.Open(ctx, name, flags)
	if err != nil {
		return nil, err
	}
	return cancelFile{f, w.cancel}, nil
}

func TestCancelBeforeRename(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	w := &Memory{}
	if err := w.Write(ctx, "note", "old"); err != nil {
		t.Fatal(err)
	}
	rt := mz.New(mz.Config{Workspace: cancelOnClose{w, cancel}})
	_, err := rt.Eval(ctx, `(fs.write "note" "new")`)
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if v, err := read(t.Context(), w, "note", 10); err != nil || v != "old" {
		t.Fatal(v, err)
	}
	if names, err := w.List(t.Context(), ".", 1); err != nil || !slices.Equal(names, []string{"note"}) {
		t.Fatal(names, err)
	}
}
