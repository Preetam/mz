package mz

import (
	"bufio"
	"bytes"
	"io"
	"io/fs"
)

// Stream the original into a staged file. Close the reader before publishing,
// including when source and destination refer to the same file.
func (ev *evaluator) rewrite(from, to string, edit func(*stream, outputFile)) {
	ev.save(to, func(out outputFile) {
		in := ev.input(from)
		defer ev.finishFile(in.file)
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
		// The overwritten span must start and end on code point boundaries.
		skip := min(int64(len(text)), in.size-off)
		ev.readUTF8(io.LimitReader(in, skip), name)
		out.write([]byte(text))
		_, err = io.CopyN(out, in, in.remaining)
		ev.checkFile(err)
	})
	return nil
}

func (ev *evaluator) replaceFile(a []any) any {
	name, old, replacement := ev.filename(a[0]), []byte(ev.text(a[1])), []byte(ev.text(a[2]))
	if len(old) == 0 {
		ev.fail("empty search text")
	}
	var count int64
	ev.rewrite(name, name, func(in *stream, out outputFile) {
		count = ev.replaceMatches(in, out, old, replacement)
	})
	return count
}

// Preserve the last len(old)-1 unmatched bytes for the next read. A match
// can start in one chunk and end in the next, even across a UTF-8 boundary.
func (ev *evaluator) replaceMatches(in *stream, out io.Writer, old, replacement []byte) int64 {
	var count int64
	w := bufio.NewWriter(out)
	write := func(p []byte) {
		_, err := w.Write(p)
		ev.checkFile(err)
	}
	buf := make([]byte, max(32<<10, 2*len(old)))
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
	return count
}
