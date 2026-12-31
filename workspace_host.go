package mz

import (
	"context"
	"io/fs"
)

// Only host calls run under recovery. In particular, evaluation limits and
// errors from Mazaa callbacks must unwind through the normal evaluator path.
type hostWorkspace struct{ backend Workspace }

func (w hostWorkspace) Open(ctx context.Context, name string, flags int) (file hostFile, err error) {
	defer recoverHostPanic("workspace open", &err)
	file.backend, err = w.backend.Open(ctx, name, flags)
	return file, err
}

func (w hostWorkspace) List(ctx context.Context, name string, limit int) (names []string, err error) {
	defer recoverHostPanic("workspace list", &err)
	return w.backend.List(ctx, name, limit)
}

func (w hostWorkspace) Rename(ctx context.Context, from, to string) (err error) {
	defer recoverHostPanic("workspace rename", &err)
	return w.backend.Rename(ctx, from, to)
}

func (w hostWorkspace) Remove(ctx context.Context, name string) (err error) {
	defer recoverHostPanic("workspace remove", &err)
	return w.backend.Remove(ctx, name)
}

type hostFile struct{ backend File }

func (f hostFile) Read(p []byte) (n int, err error) {
	defer recoverHostPanic("workspace read", &err)
	return f.backend.Read(p)
}

func (f hostFile) Write(p []byte) (n int, err error) {
	defer recoverHostPanic("workspace write", &err)
	return f.backend.Write(p)
}

func (f hostFile) Seek(offset int64, whence int) (pos int64, err error) {
	defer recoverHostPanic("workspace seek", &err)
	return f.backend.Seek(offset, whence)
}

func (f hostFile) Close() (err error) {
	defer recoverHostPanic("workspace close", &err)
	return f.backend.Close()
}

type metadata struct {
	size int64
	dir  bool
}

// FileInfo methods also belong to the host. Copy just what Mazaa needs.
func (f hostFile) Stat() (meta metadata, err error) {
	defer recoverHostPanic("workspace stat", &err)
	info, err := f.backend.Stat()
	if err != nil {
		return metadata{}, err
	}
	if info.IsDir() {
		return metadata{dir: true}, nil
	}
	size := info.Size()
	if !info.Mode().IsRegular() || size < 0 {
		return metadata{}, fs.ErrInvalid
	}
	return metadata{size: size}, nil
}
