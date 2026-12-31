// Package workspace provides optional filesystem implementations for Mazaa.
package workspace

import (
	"context"
	"io/fs"
	"maps"
	"os"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Preetam/mz"
)

// Memory is a concurrent text workspace. The zero value is ready to use.
// Directories exist while they contain files.
type Memory struct {
	mu    sync.RWMutex
	files map[string]*strings.Builder
}

type info struct {
	name string
	size int64
	dir  bool
}

func (i info) Name() string { return path.Base(i.name) }
func (i info) Size() int64  { return i.size }
func (i info) IsDir() bool  { return i.dir }
func (i info) Mode() fs.FileMode {
	if i.dir {
		return fs.ModeDir | 0700
	}
	return 0600
}

func (i info) ModTime() time.Time { return time.Time{} }
func (i info) Sys() any           { return nil }

type handle struct {
	*strings.Reader
	meta   info
	owner  *Memory
	output *strings.Builder
}

func (f *handle) Stat() (fs.FileInfo, error) { return f.meta, nil }
func (f *handle) Close() error               { return nil }
func (f *handle) Write(p []byte) (int, error) {
	if f.output == nil {
		return 0, fs.ErrPermission
	}
	f.owner.mu.Lock()
	defer f.owner.mu.Unlock()
	n, err := f.output.Write(p)
	f.meta.size = int64(f.output.Len())
	return n, err
}

// Readers keep a fixed snapshot. Writers only append, so existing snapshots
// remain valid across writes, renames and removals.
func (m *Memory) Open(ctx context.Context, name string, flags int) (mz.File, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !fs.ValidPath(name) {
		return nil, fs.ErrInvalid
	}
	b := m.files[name]
	f := &handle{Reader: strings.NewReader(""), meta: info{name: name}}
	if b != nil {
		f.meta.size = int64(b.Len())
	}
	if flags == os.O_RDONLY {
		if b != nil {
			f.Reset(b.String())
			return f, nil
		}
		if !m.directory(name) {
			return nil, fs.ErrNotExist
		}
		f.meta.dir = true
		return f, nil
	}
	if flags != mz.CreateFile && flags != mz.AppendFile {
		return nil, fs.ErrInvalid
	}
	if b != nil && flags == mz.CreateFile {
		return nil, fs.ErrExist
	}
	if b == nil {
		if err := m.checkTarget(name); err != nil {
			return nil, err
		}
		if m.files == nil {
			m.files = make(map[string]*strings.Builder)
		}
		b = new(strings.Builder)
		m.files[name] = b
	}
	f.owner, f.output = m, b
	return f, nil
}

func (m *Memory) directory(name string) bool {
	if name == "." {
		return true
	}
	for f := range m.files {
		if strings.HasPrefix(f, name+"/") {
			return true
		}
	}
	return false
}

func (m *Memory) checkTarget(name string) error {
	if !fs.ValidPath(name) || m.directory(name) {
		return fs.ErrInvalid
	}
	for p := path.Dir(name); p != "."; p = path.Dir(p) {
		if m.files[p] != nil {
			return fs.ErrExist
		}
	}
	return nil
}

func (m *Memory) Rename(ctx context.Context, from, to string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if m.files[from] == nil {
		return fs.ErrNotExist
	}
	if err := m.checkTarget(to); err != nil {
		return err
	}
	b := m.files[from]
	delete(m.files, from)
	m.files[to] = b
	return nil
}

// Write seeds a memory workspace from Go.
func (m *Memory) Write(ctx context.Context, name, text string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := m.checkTarget(name); err != nil {
		return err
	}
	if m.files == nil {
		m.files = make(map[string]*strings.Builder)
	}
	b := new(strings.Builder)
	b.WriteString(text)
	m.files[name] = b
	return nil
}

func (m *Memory) Remove(ctx context.Context, name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, ok := m.files[name]; !ok {
		return fs.ErrNotExist
	}
	delete(m.files, name)
	return nil
}

func (m *Memory) List(ctx context.Context, name string, maxEntries int) ([]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	prefix := ""
	if name != "." {
		prefix = name + "/"
	}
	children := make(map[string]bool)
	for f := range m.files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if rel, ok := strings.CutPrefix(f, prefix); ok {
			child, _, _ := strings.Cut(rel, "/")
			children[child] = true
			if len(children) > maxEntries {
				return nil, mz.ErrWorkspaceLimit
			}
		}
	}
	if len(children) == 0 && name != "." {
		return nil, fs.ErrNotExist
	}
	return slices.Sorted(maps.Keys(children)), nil
}
