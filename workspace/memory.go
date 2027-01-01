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

func (f *handle) Stat() (fs.FileInfo, error) {
	meta := f.meta
	if f.output != nil {
		f.owner.mu.RLock()
		meta.size = int64(f.output.Len())
		f.owner.mu.RUnlock()
	}
	return meta, nil
}

func (f *handle) Close() error { return nil }

func (f *handle) Write(p []byte) (int, error) {
	if f.output == nil {
		return 0, fs.ErrPermission
	}
	f.owner.mu.Lock()
	defer f.owner.mu.Unlock()
	return f.output.Write(p)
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
	switch flags {
	case os.O_RDONLY:
		if b == nil && !m.directory(name) {
			return nil, fs.ErrNotExist
		}
		var text string
		if b != nil {
			text = b.String()
		}
		meta := info{name: name, size: int64(len(text)), dir: b == nil}
		return &handle{Reader: strings.NewReader(text), meta: meta}, nil
	case mz.CreateFile:
		if b != nil {
			return nil, fs.ErrExist
		}
	case mz.AppendFile:
		// Reuse the existing builder when present.
	default:
		return nil, fs.ErrInvalid
	}
	if b == nil {
		var err error
		b, err = m.create(name)
		if err != nil {
			return nil, err
		}
	}
	return &handle{Reader: strings.NewReader(""), meta: info{name: name}, owner: m, output: b}, nil
}

// The caller holds m.mu. Always allocate a fresh builder on replacement
// so readers and open append handles keep their original file.
func (m *Memory) create(name string) (*strings.Builder, error) {
	if err := m.checkTarget(name); err != nil {
		return nil, err
	}
	if m.files == nil {
		m.files = make(map[string]*strings.Builder)
	}
	b := new(strings.Builder)
	m.files[name] = b
	return b, nil
}

func (m *Memory) directory(name string) bool {
	if name == "." {
		return true
	}
	prefix := name + "/"
	for f := range m.files {
		if strings.HasPrefix(f, prefix) {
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
	b, err := m.create(name)
	if err != nil {
		return err
	}
	b.WriteString(text)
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
