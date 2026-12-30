package mz

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

var textBuiltins = []builtin{
	{"strings.split text separator", "Split a string into a list.", 2, 2, (*evaluator).split},
	{"strings.join xs separator", "Join strings.", 2, 2, (*evaluator).join},
	{"strings.trim text", "Strip surrounding whitespace.", 1, 1, func(ev *evaluator, a []any) any { return strings.TrimSpace(ev.text(a[0])) }},
	{"strings.upper text", "Convert to uppercase.", 1, 1, func(ev *evaluator, a []any) any { return ev.str(strings.ToUpper(ev.text(a[0]))) }},
	{"strings.lower text", "Convert to lowercase.", 1, 1, func(ev *evaluator, a []any) any { return ev.str(strings.ToLower(ev.text(a[0]))) }},
	{"strings.replace text old new", "Replace all literal occurrences.", 3, 3, (*evaluator).replace},
	{"strings.slice text start [end]", "Substring by code point, end exclusive.", 2, 3, (*evaluator).slice},

	{"strings.starts-with text prefix", "Test whether text begins with prefix.", 2, 2, func(ev *evaluator, a []any) any {
		return strings.HasPrefix(ev.text(a[0]), ev.text(a[1]))
	}},
	{"strings.ends-with text suffix", "Test whether text ends with suffix.", 2, 2, func(ev *evaluator, a []any) any {
		return strings.HasSuffix(ev.text(a[0]), ev.text(a[1]))
	}},
	{"strings.index-of text substring", "Return the zero-based Unicode code point index of substring, or nil.", 2, 2, (*evaluator).indexOf},
	{"strings.repeat text n", "Repeat text n times.", 2, 2, (*evaluator).repeatText},
	{"strings.fields text", "Split text on Unicode whitespace.", 1, 1, (*evaluator).fields},
	{"strings.lines text", "Split text on LF or CRLF, omitting a trailing empty line.", 1, 1, (*evaluator).lines},
	{"strings.trim-prefix text prefix", "Remove prefix when text begins with it.", 2, 2, func(ev *evaluator, a []any) any {
		s, prefix := ev.text(a[0]), ev.text(a[1])
		return ev.str(strings.TrimPrefix(s, prefix))
	}},
	{"strings.trim-suffix text suffix", "Remove suffix when text ends with it.", 2, 2, func(ev *evaluator, a []any) any {
		s, suffix := ev.text(a[0]), ev.text(a[1])
		return ev.str(strings.TrimSuffix(s, suffix))
	}},
}

func (ev *evaluator) indexOf(a []any) any {
	s, sub := ev.text(a[0]), ev.text(a[1])
	i := strings.Index(s, sub)
	if i < 0 {
		return nil
	}
	return int64(utf8.RuneCountInString(s[:i]))
}

func (ev *evaluator) repeatText(a []any) any {
	s, n := ev.text(a[0]), ev.integer(a[1])
	if n < 0 {
		ev.fail("strings.repeat count must be nonnegative")
	}
	if n == 0 || len(s) == 0 {
		return ""
	}
	if n > int64(ev.MaxString/len(s)) {
		ev.raise(limitError("string limit exceeded"))
	}
	ev.tick(len(s) * int(n) / 16)
	return strings.Repeat(s, int(n))
}

func (ev *evaluator) fields(a []any) any {
	s := ev.text(a[0])
	count := 0
	inField := false
	for _, r := range s {
		if unicode.IsSpace(r) {
			inField = false
		} else if !inField {
			count++
			inField = true
		}
	}
	ev.size(count)
	parts := strings.Fields(s)
	out := make([]any, 0, count)
	for _, part := range parts {
		out = append(out, part)
	}
	return out
}

func (ev *evaluator) lines(args []any) any {
	text := ev.text(args[0])
	n := strings.Count(text, "\n")
	if text != "" && !strings.HasSuffix(text, "\n") {
		n++
	}
	ev.size(n)
	out := make([]any, 0, n)
	for text != "" {
		line, rest, hasLF := strings.Cut(text, "\n")
		if hasLF {
			line = strings.TrimSuffix(line, "\r")
		}
		out = append(out, line)
		text = rest
	}
	return out
}

func (ev *evaluator) split(a []any) any {
	s, sep := ev.text(a[0]), ev.text(a[1])
	// Split on an empty separator produces one item per code point.
	var n int
	if sep == "" {
		n = utf8.RuneCountInString(s)
	} else {
		n = strings.Count(s, sep) + 1
	}
	ev.size(n)
	out := make([]any, 0, n)
	for _, part := range strings.Split(s, sep) {
		out = append(out, part)
	}
	return out
}

func (ev *evaluator) join(a []any) any {
	sep := ev.text(a[1])
	var b strings.Builder
	for i, v := range ev.list(a[0]) {
		if i > 0 {
			ev.write(&b, sep)
		}
		ev.write(&b, ev.text(v))
	}
	return b.String()
}

func (ev *evaluator) replace(a []any) any {
	s, old, newText := ev.text(a[0]), ev.text(a[1]), ev.text(a[2])
	// Check expansion before allocating. Division avoids overflowing a product.
	if delta := len(newText) - len(old); delta > 0 && strings.Count(s, old) > (ev.MaxString-len(s))/delta {
		ev.raise(limitError("string limit exceeded"))
	}
	return ev.str(strings.ReplaceAll(s, old, newText))
}

func (ev *evaluator) slice(a []any) any {
	s := ev.text(a[0])
	length := int64(utf8.RuneCountInString(s))
	start, end := ev.integer(a[1]), length
	if len(a) == 3 {
		end = ev.integer(a[2])
	}
	if start < 0 || end < start || end > length {
		ev.fail("invalid slice bounds")
	}
	return string([]rune(s)[start:end])
}
