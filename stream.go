package mz

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// Keep the reader inside the call. No open handle escapes into a session.
type stream struct {
	file            File
	size, remaining int64
	ev              *evaluator
}

func (s stream) read(p []byte) (n int, err error) {
	defer recoverHostPanic("workspace read", &err)
	return s.file.Read(p)
}

func (s *stream) Read(p []byte) (n int, err error) {
	if err = s.ev.ctx.Err(); err != nil {
		return 0, err
	}
	if s.remaining == 0 {
		return 0, io.EOF
	}
	p = p[:min(s.remaining, int64(len(p)))]
	n, err = s.read(p)
	if n < 0 || n > len(p) {
		return 0, errors.New("invalid workspace read count")
	}
	// A parser can replace an underlying read error with a syntax error.
	// Abort here so limits always bypass catch.
	s.ev.tick(1 + n/16)
	s.remaining -= int64(n)
	if err == io.EOF && s.remaining != 0 {
		err = io.ErrUnexpectedEOF
	}
	if err != nil && err != io.EOF {
		return 0, err
	}
	return n, err
}

func closeFile(f File) (err error) {
	defer recoverHostPanic("workspace close", &err)
	return f.Close()
}

func (ev *evaluator) finishFile(f File) {
	ev.finishCleanup(recover(), closeFile(f))
}

type nextRecord func() (any, error)

func (ev *evaluator) linesFrom(in io.Reader) nextRecord {
	scanner := bufio.NewScanner(in)
	// Allow a full line plus CRLF, even with a small configured limit.
	scanner.Buffer(nil, ev.MaxString+2)
	return func() (any, error) {
		ok := scanner.Scan()
		if err := scanner.Err(); err != nil {
			if errors.Is(err, bufio.ErrTooLong) {
				ev.raise(fmt.Errorf("line exceeds MaxString (%d bytes): %w", ev.MaxString, ErrWorkspaceLimit))
			}
			return nil, err
		}
		if !ok {
			return nil, io.EOF
		}
		if !utf8.Valid(scanner.Bytes()) {
			ev.fail("invalid UTF-8")
		}
		return ev.str(scanner.Text()), nil
	}
}

func (ev *evaluator) reduceLines(a []any) any { return ev.reduceFile(a, ev.linesFrom) }
func (ev *evaluator) reduceCSV(a []any) any   { return ev.reduceFile(a, ev.csvRows) }

func (ev *evaluator) reduceFile(a []any, records func(io.Reader) nextRecord) any {
	name, f, acc := ev.filename(a[0]), ev.function(a[1]), a[2]
	ev.scan(name, records, func(_ int, row any) { acc = ev.invoke(f, acc, row) })
	return acc
}

func (ev *evaluator) scanLines(name string, visit func(int, string)) {
	ev.scan(name, ev.linesFrom, func(n int, row any) { visit(n, row.(string)) })
}

func (ev *evaluator) scan(name string, records func(io.Reader) nextRecord, visit func(int, any)) {
	in := ev.input(name)
	record := 1
	defer func() {
		failure := recover()
		if f, ok := failure.(evalFailure); ok {
			f.err.Cause = fmt.Errorf("%s: record %d: %w", name, record, f.err.Cause)
		}
		err := closeFile(in.file)
		if err != nil {
			err = fmt.Errorf("%s: %w", name, err)
		}
		ev.finishCleanup(failure, err)
	}()
	next := records(in)
	for ; ; record++ {
		row, err := next()
		if err == io.EOF {
			return
		}
		if err != nil {
			ev.raise(err)
		}
		ev.tick(1)
		visit(record, row)
	}
}

func (ev *evaluator) searchFile(a []any) any {
	query := ev.text(a[1])
	matches := []any{}
	ev.scanLines(ev.filename(a[0]), func(n int, line string) {
		if strings.Contains(line, query) {
			ev.checkSize(len(matches) + 1)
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
