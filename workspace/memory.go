// Package workspace provides optional filesystem implementations for Mazaa.
package workspace

import (
	"context"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/Preetam/mz"
)

// Memory is a concurrent text workspace. The zero value is ready to use.
// Directories exist while they contain files.
type Memory struct {
	mu    sync.RWMutex
	files map[string]string
}

func (m *Memory) Read(ctx context.Context, name string, maxBytes int) (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	text, ok := m.files[name]
	if !ok {
		return "", fs.ErrNotExist
	}
	if len(text) > maxBytes {
		return "", mz.ErrWorkspaceLimit
	}
	return text, ctx.Err()
}
func (m *Memory) Write(ctx context.Context, name, text string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if !fs.ValidPath(name) || name == "." {
		return fs.ErrInvalid
	}
	if m.files == nil {
		m.files = make(map[string]string)
	}
	for f := range m.files {
		if strings.HasPrefix(f, name+"/") || strings.HasPrefix(name, f+"/") {
			return fs.ErrExist
		}
	}
	m.files[name] = text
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
