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

func (ev *evaluator) rename(from, to string) {
	ev.tick(1)
	ev.check(ev.files.Rename(ev.ctx, from, to))
}

// Only a missing path counts as absent. A failed stat or close must still
// reach the caller, even when it only asked whether the file exists.
func (ev *evaluator) inspect(name string) (metadata, bool) {
	f, err := ev.files.Open(ev.ctx, name, os.O_RDONLY)
	if errors.Is(err, fs.ErrNotExist) {
		return metadata{}, false
	}
	ev.check(err)
	defer ev.cleanup(f.Close)
	st, err := f.Stat()
	ev.check(err)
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
	_, exists := ev.inspect(ev.filename(a[0]))
	return exists
}

// Freeze the read extent before calling user code that might append to it.
func (ev *evaluator) input(name string) *stream {
	f, err := ev.files.Open(ev.ctx, name, os.O_RDONLY)
	if err != nil {
		ev.fail("%s: %w", name, err)
	}
	st, err := f.Stat()
	if st.dir {
		err = fs.ErrInvalid
	}
	if err != nil {
		ev.raise(errors.Join(err, f.Close()))
	}
	return &stream{name: name, file: f, ev: ev, size: st.size, remaining: st.size}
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
	defer ev.cleanup(in.Close)
	if off >= in.size {
		return ""
	}
	in.seek(off)
	return ev.readUTF8(io.LimitReader(in, n), name)
}

type outputFile struct {
	file hostFile
	ev   *evaluator
}

func (out outputFile) Write(p []byte) (int, error) {
	out.ev.tick(1 + len(p)/16)
	n, err := out.file.Write(p)
	if err != nil {
		return 0, err
	}
	if n != len(p) {
		err = io.ErrShortWrite
	}
	return n, err
}

func (out outputFile) copyN(in io.Reader, n int64) {
	_, err := io.CopyN(out, in, n)
	out.ev.check(err)
}

func (out outputFile) write(p []byte) {
	_, err := out.Write(p)
	out.ev.check(err)
}

func (ev *evaluator) emit(f hostFile, write func(outputFile)) {
	defer ev.cleanup(f.Close)
	write(outputFile{f, ev})
}

// Publish only after the producer and Close succeed. Cleanup must still run
// when evaluation was canceled, including on a step limit panic.
func (ev *evaluator) save(name string, write func(outputFile)) {
	tmp := path.Join(path.Dir(name), ".mz-"+rand.Text())
	f, err := ev.files.Open(ev.ctx, tmp, CreateFile)
	ev.check(err)
	published := false
	defer func() {
		if !published {
			_ = ev.files.Remove(context.WithoutCancel(ev.ctx), tmp)
		}
	}()
	ev.emit(f, write)
	ev.rename(tmp, name)
	published = true
}

func (ev *evaluator) writeText(a []any) any {
	name, text := ev.filename(a[0]), ev.text(a[1])
	ev.save(name, func(out outputFile) { out.write([]byte(text)) })
	return nil
}

func (ev *evaluator) appendText(a []any) any {
	name, text := ev.filename(a[0]), ev.text(a[1])
	f, err := ev.files.Open(ev.ctx, name, AppendFile)
	ev.check(err)
	ev.emit(f, func(out outputFile) { out.write([]byte(text)) })
	return nil
}
