package mz

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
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

func (ev *evaluator) rename(from, to string) {
	ev.tick(1)
	err := func() (err error) {
		defer recoverHostPanic("workspace rename", &err)
		return ev.Workspace.Rename(ev.ctx, from, to)
	}()
	ev.checkFile(err)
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
	defer stream{file: f, ev: ev}.finish()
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
	in := stream{file: f, ev: ev}
	st, err := statFile(f)
	if err != nil || st.dir {
		if err == nil {
			err = fs.ErrInvalid
		}
		ev.raise(errors.Join(err, in.Close()))
	}
	in.size = st.size
	in.remaining = st.size
	return &in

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
	defer in.finish()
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
	defer stream{file: f, ev: ev}.finish()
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
	f, err := ev.openFile(name, AppendFile)
	ev.checkFile(err)
	ev.emit(f, func(out outputFile) { out.write([]byte(text)) })
	return nil
}

func (ev *evaluator) rewrite(from, to string, edit func(*stream, outputFile)) {
	ev.save(to, func(out outputFile) {
		in := ev.input(from)
		defer in.finish()
		edit(in, out)
	})
}

func (ev *evaluator) copyFile(a []any) any {
	ev.rewrite(ev.filename(a[0]), ev.filename(a[1]), func(in *stream, out outputFile) {
		_, err := io.CopyN(out, in, in.size)
		ev.checkFile(err)
	})
	return nil
}

func (ev *evaluator) writeAt(a []any) any {
	name, off, text := ev.filename(a[0]), ev.integer(a[1]), ev.text(a[2])
	ev.rewrite(name, name, func(in *stream, out outputFile) {
		if off < 0 || off > in.size {
			ev.raise(fs.ErrInvalid)
		}
		_, err := io.CopyN(out, in, off)
		ev.checkFile(err)
		skip := min(int64(len(text)), in.size-off)
		ev.readUTF8(io.LimitReader(in, skip), name)
		out.write([]byte(text))
		_, err = io.CopyN(out, in, in.size-off-skip)
		ev.checkFile(err)
	})
	return nil
}

// Retain only the possible prefix of a match across chunk boundaries.
func (ev *evaluator) replaceFile(a []any) any {
	name, old, replacement := ev.filename(a[0]), []byte(ev.text(a[1])), []byte(ev.text(a[2]))
	if len(old) == 0 {
		ev.fail("empty search text")
	}
	var count int64
	ev.rewrite(name, name, func(in *stream, out outputFile) {
		w := bufio.NewWriter(out)
		write := func(p []byte) {
			_, err := w.Write(p)
			ev.checkFile(err)
		}
		buf := make([]byte, max(32768, 2*len(old)))
		kept := 0
		for in.remaining > 0 {
			chunk := buf[kept:]
			n, err := io.ReadFull(in, chunk[:min(int64(len(chunk)), in.remaining)])
			ev.checkFile(err)
			data := buf[:kept+n]
			for {
				before, after, found := bytes.Cut(data, old)
				if !found {
					break
				}
				write(before)
				write(replacement)
				count++
				data = after
			}
			kept = 0
			if in.remaining > 0 {
				kept = min(len(data), len(old)-1)
			}
			write(data[:len(data)-kept])
			copy(buf, data[len(data)-kept:])
		}
		ev.checkFile(w.Flush())
	})
	return count
}

func (ev *evaluator) searchFile(a []any) any {
	query := ev.text(a[1])
	matches := []any{}
	ev.scanLines(ev.filename(a[0]), func(n int, line string) {
		if strings.Contains(line, query) {
			if len(matches) >= ev.MaxCollection {
				ev.raise(limitError("collection limit exceeded"))
			}
			matches = append(matches, int64(n))
		}
	})
	return matches
}

func (ev *evaluator) eachLine(a []any) any {
	f := ev.function(a[1])
	ev.scanLines(ev.filename(a[0]), func(_ int, line string) { ev.invoke(f, line) })
	return nil
}
