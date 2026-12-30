package mz

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Error reports a one-based line and Unicode code-point column. Incomplete
// tells the REPL that a closing delimiter or quote is still expected.
type Error struct {
	File         string
	Line, Column int
	Cause        error
	Incomplete   bool
}

func (e *Error) Error() string {
	prefix := ""
	if e.File != "" {
		prefix = e.File + ":"
	}
	return fmt.Sprintf("%s%d:%d: %v", prefix, e.Line, e.Column, e.Cause)
}
func (e *Error) Unwrap() error { return e.Cause }

type position struct {
	line, col int
	file      string
}

func (p position) wrap(err error) *Error {
	return &Error{File: p.file, Line: p.line, Column: p.col, Cause: err}
}

type symbol string

type expression struct {
	position
	token    string
	children []expression
	value    any
}

type parser struct {
	source string
	cursor position
	limits *budget
}

// Parse the whole submission before running it. The REPL can retry incomplete
// input without repeating effects from earlier expressions.
func (ev *evaluator) parse(src string) ([]expression, error) {
	if err := ev.ctx.Err(); err != nil {
		return nil, ev.pos.wrap(err)
	}
	if len(src) > ev.MaxSource {
		return nil, ev.pos.wrap(limitError("source limit exceeded"))
	}
	if !utf8.ValidString(src) {
		return nil, ev.pos.wrap(errors.New("invalid UTF-8 source"))
	}
	p := parser{source: src, cursor: ev.pos, limits: &ev.budget}
	return p.read(expression{}, 0)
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

func (p *parser) skipSpace() {
	for p.source != "" {
		switch p.source[0] {
		case ' ', '\t', '\r', '\n', ',':
			p.advance()
		case ';':
			for p.source != "" && p.source[0] != '\n' {
				p.advance()
			}
		default:
			return
		}
	}
}

// An empty token marks the end of the submission.
func (p *parser) next() (expression, error) {
	p.skipSpace()
	x := expression{position: p.cursor}
	if p.source == "" {
		return x, nil
	}
	start := p.source
	switch p.advance() {
	case '(', ')', '[', ']', '{', '}':
	case '"':
		for {
			if p.source == "" {
				err := x.wrap(errors.New("unclosed string"))
				err.Incomplete = true
				return expression{}, err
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
		for p.source != "" && strings.IndexByte("()[]{}\",; \t\r\n", p.source[0]) < 0 {
			p.advance()
		}
	}
	x.token = start[:len(start)-len(p.source)]
	return x, nil
}

var closing = map[string]string{"(": ")", "[": "]", "{": "}"}

func (p *parser) read(open expression, depth int) ([]expression, error) {
	end := closing[open.token]
	var body []expression
	for {
		x, err := p.next()
		if err != nil {
			return nil, err
		}
		if x.token != "" {
			if err := p.limits.charge(1 + len(x.token)/16); err != nil {
				return nil, x.wrap(err)
			}
		}
		switch x.token {
		case end:
			return body, nil
		case "":
			err := x.wrap(fmt.Errorf("expected %s for %s opened at %d:%d", end, open.token, open.line, open.col))
			err.Incomplete = true
			return nil, err
		case ")", "]", "}":
			if end != "" {
				return nil, x.wrap(fmt.Errorf("unexpected %s, expected %s for %s opened at %d:%d", x.token, end, open.token, open.line, open.col))
			}
			return nil, x.wrap(fmt.Errorf("unexpected %s", x.token))
		case "(", "[", "{":
			if depth >= p.limits.MaxDepth {
				return nil, x.wrap(limitError("parse depth limit exceeded"))
			}
			x.children, err = p.read(x, depth+1)
			if err != nil {
				return nil, err
			}
			if x.token == "{" && len(x.children)%2 != 0 {
				return nil, x.wrap(errors.New("map needs key/value pairs"))
			}
		default:
			x.value, err = parseAtom(x.token, p.limits.MaxString)
			if err != nil {
				return nil, x.wrap(err)
			}
		}
		body = append(body, x)
	}
}

func parseAtom(s string, maxString int) (any, error) {
	switch s {
	case "nil":
		return nil, nil
	case "true":
		return true, nil
	case "false":
		return false, nil
	}
	if s[0] == '"' {
		v, err := strconv.Unquote(s)
		if err != nil || !utf8.ValidString(v) {
			return nil, errors.New("invalid string")
		}
		if len(v) > maxString {
			return nil, limitError("string limit exceeded")
		}
		return v, nil
	}
	n, err := parseNumber(s)
	if errors.Is(err, strconv.ErrSyntax) {
		return symbol(s), nil
	}
	return n, err
}
