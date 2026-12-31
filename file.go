package mz

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
)

// Guard just the host call. Interpreter failures must still unwind normally.
func workspaceCall[T any](op string, call func() (T, error)) (value T, err error) {
	defer recoverHostPanic("workspace "+op, &err)
	return call()
}

func (ev *evaluator) checkFile(err error) {
	if err != nil {
		ev.raise(err)
	}
}

func (ev *evaluator) openFile(name string, flags int) (File, error) {
	return workspaceCall("open", func() (File, error) { return ev.Workspace.Open(ev.ctx, name, flags) })
}

func (ev *evaluator) remove(ctx context.Context, name string) (err error) {
	defer recoverHostPanic("workspace remove", &err)
	return ev.Workspace.Remove(ctx, name)
}

func (ev *evaluator) rename(from, to string) (err error) {
	ev.tick(1)
	defer recoverHostPanic("workspace rename", &err)
	return ev.Workspace.Rename(ev.ctx, from, to)
}

type metadata struct {
	size int64
	dir  bool
}

func statFile(f File) (metadata, error) {
	return workspaceCall("stat", func() (metadata, error) {
		st, err := f.Stat()
		if err != nil {
			return metadata{}, err
		}
		if st.IsDir() {
			return metadata{dir: true}, nil
		}
		if !st.Mode().IsRegular() || st.Size() < 0 {
			return metadata{}, fs.ErrInvalid
		}
		return metadata{size: st.Size()}, nil
	})
}

func (ev *evaluator) inspect(name string) (metadata, bool) {
	f, err := ev.openFile(name, os.O_RDONLY)
	if errors.Is(err, fs.ErrNotExist) {
		return metadata{}, false
	}
	ev.checkFile(err)
	defer ev.finishFile(f)
	st, err := statFile(f)
	ev.checkFile(err)
	return st, true
}

func (ev *evaluator) fileStat(a []any) any {
	name := ev.filename(a[0])
	st, ok := ev.inspect(name)
	if !ok {
		ev.raise(fs.ErrNotExist)
	}
	ev.size(3)
	return map[string]any{"name": path.Base(name), "size": st.size, "dir": st.dir}
}

func (ev *evaluator) fileExists(a []any) any {
	_, ok := ev.inspect(ev.filename(a[0]))
	return ok
}

// Freeze the read extent before calling user code that might append to it.
func (ev *evaluator) input(name string) *stream {
	f, err := ev.openFile(name, os.O_RDONLY)
	if err != nil {
		ev.fail("%s: %w", name, err)
	}
	st, err := statFile(f)
	if err != nil || st.dir {
		if err == nil {
			err = fs.ErrInvalid
		}
		ev.raise(errors.Join(err, closeFile(f)))
	}
	return &stream{file: f, ev: ev, size: st.size, remaining: st.size}
}

func (ev *evaluator) readAt(a []any) any {
	name, off, n := ev.filename(a[0]), ev.integer(a[1]), ev.integer(a[2])
	if off < 0 || n < 0 {
		ev.raise(fs.ErrInvalid)
	}
	if n > int64(ev.MaxString) {
		ev.raise(ErrWorkspaceLimit)
	}
	in := ev.input(name)
	defer ev.finishFile(in.file)
	if off >= in.size {
		return ""
	}
	_, err := workspaceCall("seek", func() (int64, error) { return in.file.Seek(off, io.SeekStart) })
	ev.checkFile(err)
	in.remaining = min(n, in.size-off)
	return ev.readUTF8(in, name)
}

type outputFile struct {
	file File
	ev   *evaluator
}

func (out outputFile) Write(p []byte) (int, error) {
	out.ev.tick(1 + len(p)/16)
	n, err := workspaceCall("write", func() (int, error) { return out.file.Write(p) })
	if err != nil {
		return 0, err
	}
	if n != len(p) {
		err = io.ErrShortWrite
	}
	return n, err
}

func (out outputFile) write(p []byte) {
	_, err := out.Write(p)
	out.ev.checkFile(err)
}

func (ev *evaluator) emit(f File, write func(outputFile)) {
	defer ev.finishFile(f)
	write(outputFile{f, ev})
}

// Publish only after the producer and Close succeed. Cleanup must still run
// when evaluation was canceled, including on a step limit panic.
func (ev *evaluator) save(name string, write func(outputFile)) {
	tmp := path.Join(path.Dir(name), ".mz-"+rand.Text())
	f, err := ev.openFile(tmp, CreateFile)
	ev.checkFile(err)
	published := false
	defer func() {
		if !published {
			_ = ev.remove(context.WithoutCancel(ev.ctx), tmp)
		}
	}()
	ev.emit(f, write)
	ev.checkFile(ev.rename(tmp, name))
	published = true
}

func (ev *evaluator) writeText(a []any) any {
	name, text := ev.filename(a[0]), ev.text(a[1])
	ev.save(name, func(out outputFile) { out.write([]byte(text)) })
	return nil
}

func (ev *evaluator) appendText(a []any) any {
	name, text := ev.filename(a[0]), ev.text(a[1])
	f, err := ev.openFile(name, AppendFile)
	ev.checkFile(err)
	ev.emit(f, func(out outputFile) { out.write([]byte(text)) })
	return nil
}
