package mz

import (
	"encoding/csv"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

var csvBuiltins = []builtin{
	{"csv.parse text", "Read rectangular CSV into lists of strings, including any header.", 1, 1, (*evaluator).parseCSV},
	{"csv.stringify rows", "Encode equal-width lists of strings as CSV with LF line endings.", 1, 1, (*evaluator).stringifyCSV},
}

// Limit the input BEFORE Read, since a quoted field can span the entire
// file. InputOffset counts consumed bytes, excluding buffered lookahead.
func (ev *evaluator) csvRows(in io.Reader) nextRecord {
	limit := int64(ev.MaxString)
	src := &io.LimitedReader{R: in, N: limit + 1}
	r := csv.NewReader(src)
	r.ReuseRecord = true
	return func() (any, error) {
		start := r.InputOffset()
		fields, err := r.Read()
		consumed := r.InputOffset() - start
		if consumed > limit {
			ev.raise(fmt.Errorf("CSV record exceeds MaxString (%d bytes): %w", limit, ErrWorkspaceLimit))
		}
		src.N += consumed
		if err != nil {
			return nil, err
		}
		ev.size(len(fields))
		row := make([]any, len(fields))
		for i, field := range fields {
			if !utf8.ValidString(field) {
				ev.fail("invalid UTF-8 in column %d", i+1)
			}
			row[i] = field
		}
		return row, nil
	}
}

func (ev *evaluator) parseCSV(a []any) any {
	next := ev.csvRows(strings.NewReader(ev.text(a[0])))
	rows := []any{}
	for {
		row, err := next()
		if err == io.EOF {
			return rows
		}
		if err != nil {
			ev.raise(err)
		}
		if len(rows) >= ev.MaxCollection {
			ev.raise(limitError("collection limit exceeded"))
		}
		rows = append(rows, row)
	}
}

type csvOutput struct {
	ev  *evaluator
	buf strings.Builder
}

func (out *csvOutput) Write(p []byte) (int, error) {
	out.ev.write(&out.buf, string(p))
	return len(p), nil
}

func (ev *evaluator) stringifyCSV(a []any) any {
	out := &csvOutput{ev: ev}
	w := csv.NewWriter(out)
	var fields []string
	for i, item := range ev.list(a[0]) {
		row := ev.list(item)
		ev.size(len(row))
		if i == 0 {
			fields = make([]string, len(row))
		}
		if len(row) == 0 || len(row) != len(fields) {
			ev.fail("CSV row %d must have %d fields", i+1, max(1, len(fields)))
		}
		for j, field := range row {
			fields[j] = ev.text(field)
		}
		// Go skips blank lines on read, so quote a lone empty field.
		if len(fields) == 1 && fields[0] == "" {
			w.Flush()
			ev.write(&out.buf, "\"\"\n")
		} else if err := w.Write(fields); err != nil {
			ev.raise(err)
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		ev.raise(err)
	}
	return out.buf.String()
}
