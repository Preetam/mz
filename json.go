package mz

import (
	"encoding/json"
	"io"
	"strings"
)

var jsonBuiltins = []builtin{
	{"json.parse text", "Decode one JSON value.", 1, 1, (*evaluator).parseJSON},
	{"json.stringify x", "Encode JSON with sorted keys.", 1, 1, func(ev *evaluator, a []any) any { return ev.render(a[0], false) }},
}

func (ev *evaluator) parseJSON(a []any) any {
	dec := json.NewDecoder(strings.NewReader(ev.text(a[0])))
	dec.UseNumber()
	v := ev.decode(dec, 0)
	if _, err := dec.Token(); err != io.EOF {
		ev.fail("trailing JSON input")
	}
	return v
}

// Read JSON incrementally to apply the same bounds as language literals.
func (ev *evaluator) decode(dec *json.Decoder, depth int) any {
	ev.checkDepth(depth)
	token := func() json.Token {
		v, err := dec.Token()
		if err != nil {
			ev.fail("JSON at byte %d: %v", dec.InputOffset(), err)
		}
		return v
	}
	first := token()
	switch first {
	case json.Delim('['):
		xs := []any{}
		for dec.More() {
			if len(xs) >= ev.MaxCollection {
				ev.raise(limitError("collection limit exceeded"))
			}
			xs = append(xs, ev.decode(dec, depth+1))
		}
		token()
		return xs
	case json.Delim('{'):
		obj := map[string]any{}
		for dec.More() {
			key := ev.text(token())
			if _, exists := obj[key]; !exists && len(obj) >= ev.MaxCollection {
				ev.raise(limitError("collection limit exceeded"))
			}
			obj[key] = ev.decode(dec, depth+1)
		}
		token()
		return obj
	}
	// Token returns only JSON scalars here. UseNumber preserves integer precision.
	if n, ok := first.(json.Number); ok {
		return ev.number(string(n))
	}
	if str, ok := first.(string); ok {
		return ev.str(str)
	}
	return first
}
