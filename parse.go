package mz

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

type position struct{ line, col int }
type expr struct {
	position
	token    string
	children []expr
	value    any
}

type parser struct {
	*machine
	source string
	cursor position
}

// Parse the whole submission before running any of it. The REPL can retry
// incomplete input without repeating effects from earlier expressions.
func (m *machine) parse(src string) []expr {
	m.tick(0)
	if len(src) > m.MaxSource {
		m.fail("source limit exceeded")
	}
	if !utf8.ValidString(src) {
		m.fail("invalid UTF-8 source")
	}
	p := parser{machine: m, source: src, cursor: position{1, 1}}
	return p.read("", 0)
}

func (p *parser) advance() byte {
	b := p.source[0]
	p.source = p.source[1:]
	if b == '\n' {
		p.cursor.line++
		p.cursor.col = 1
	} else if utf8.RuneStart(b) {
		p.cursor.col++
	}
	return b
}

func (p *parser) next() expr {
	for len(p.source) > 0 {
		switch p.source[0] {
		case ' ', '\t', '\r', '\n', ',':
			p.advance()
		case ';':
			for len(p.source) > 0 && p.advance() != '\n' {
			}
		default:
			goto ready
		}
	}
ready:
	p.pos = p.cursor
	x := expr{position: p.cursor}
	if p.source == "" {
		return x
	}
	p.tick(1)
	start := p.source
	switch p.advance() {
	case '(', ')', '[', ']', '{', '}':
	case '"':
		for {
			if p.source == "" {
				p.incomplete("unclosed string")
			}
			c := p.advance()
			if c == '"' {
				break
			}
			if c == '\\' && p.source != "" {
				p.advance()
			}
		}
	default:
		for p.source != "" && !strings.ContainsRune("()[]{}\",; \t\r\n", rune(p.source[0])) {
			p.advance()
		}
	}
	x.token = start[:len(start)-len(p.source)]
	return x
}

func (p *parser) read(end string, depth int) []expr {
	if depth > p.MaxDepth {
		p.fail("parse depth limit exceeded")
	}
	var out []expr
	for {
		x := p.next()
		if x.token == end {
			return out
		}
		switch x.token {
		case "":
			p.incomplete("expected " + end)
		case ")", "]", "}":
			p.fail("unexpected %s", x.token)
		case "(", "[", "{":
			x.children = p.read(map[string]string{"(": ")", "[": "]", "{": "}"}[x.token], depth+1)
			if x.token == "{" && len(x.children)%2 != 0 {
				p.pos = x.position
				p.fail("map needs key/value pairs")
			}
		default:
			x.value = p.atom(x.token)
		}
		out = append(out, x)
	}
}

type symbol string

func (m *machine) atom(s string) any {
	switch s {
	case "nil":
		return nil
	case "true":
		return true
	case "false":
		return false
	}
	if s[0] == '"' {
		v, err := strconv.Unquote(s)
		if err != nil || !utf8.ValidString(v) {
			m.fail("invalid string")
		}
		return m.str(v)
	}
	if i, e := strconv.ParseInt(s, 10, 64); e == nil {
		return i
	} else if e.(*strconv.NumError).Err == strconv.ErrRange {
		m.fail("integer out of range")
	}
	if f, e := strconv.ParseFloat(s, 64); e == nil {
		return m.finite(f)
	} else if e.(*strconv.NumError).Err == strconv.ErrRange {
		m.fail("float out of range")
	}
	m.tick(len(s) / 16)
	return symbol(s)
}

// Error reports a one-based line and Unicode code-point column. Incomplete
// tells the REPL that a closing delimiter or quote is still expected.
type Error struct {
	Line, Column int
	Cause        error
	Incomplete   bool
}

func (e *Error) Error() string { return fmt.Sprintf("%d:%d: %v", e.Line, e.Column, e.Cause) }
func (e *Error) Unwrap() error { return e.Cause }
