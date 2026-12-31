package main

import (
	"errors"
	"os"
	"path/filepath"
)

// Mount each explicitly granted directory by basename. Only "." mounts
// at the virtual root. Paths never imply access to a parent directory.
func mount(dir string) (*os.Root, string, error) {
	if dir == "" {
		return nil, "", nil
	}
	prefix := filepath.Base(dir)
	if filepath.Clean(dir) == "." {
		prefix = ""
	} else if prefix == ".." || prefix == string(filepath.Separator) {
		return nil, "", errors.New("use a named directory or .")
	}
	root, err := os.OpenRoot(dir)
	return root, prefix, err
}

// Reading an entry script grants no access to its siblings. Only label it
// with a virtual directory when it belongs to the explicit read mount.
func scriptName(filename, readDir, prefix string) string {
	base := filepath.Base(filename)
	if readDir == "" {
		return base
	}
	dir, err := filepath.Abs(readDir)
	if err != nil {
		return base
	}
	file, err := filepath.Abs(filename)
	if err != nil {
		return base
	}
	rel, err := filepath.Rel(dir, file)
	if err != nil || !filepath.IsLocal(rel) {
		return base
	}
	return filepath.ToSlash(filepath.Join(prefix, rel))
}

func sameDirectory(a, b *os.Root) bool {
	x, err := a.Stat(".")
	if err != nil {
		return false
	}
	y, err := b.Stat(".")
	return err == nil && os.SameFile(x, y)
}
