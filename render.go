package mz

import (
	"encoding/json"
	"math/big"
	"strconv"
	"strings"
	"time"
)

func (ev *evaluator) write(b *strings.Builder, s string) {
	if len(s) > ev.MaxString-b.Len() {
		ev.raise(limitError("string limit exceeded"))
	}
	ev.tick(1 + len(s)/16)
	b.WriteString(s)
}

// Stream into a bounded builder so shared subtrees cannot explode during marshaling.
func (ev *evaluator) render(v any, raw bool) string {
	if raw {
		switch x := v.(type) {
		case time.Time:
			return ev.str(x.Format(time.RFC3339Nano))
		case string:
			return ev.str(x)
		case nil:
			return "nil"
		case *procedure:
			return x.String()
		}
	}
	var b strings.Builder
	put := func(s string) { ev.write(&b, s) }
	var encode func(any, int)
	encode = func(v any, d int) {
		ev.checkDepth(d)
		switch x := v.(type) {
		case time.Time:
			put(strconv.Quote(x.Format(time.RFC3339Nano)))
		case *big.Int:
			ev.tick(len(x.Bits()))
			put(x.String())
		case []any:
			put("[")
			for i, y := range x {
				if i > 0 {
					put(",")
				}
				encode(y, d+1)
			}
			put("]")
		case map[string]any:
			put("{")
			for i, k := range sortedKeys(ev, x) {
				if i > 0 {
					put(",")
				}
				encode(k, d+1)
				put(":")
				encode(x[k], d+1)
			}
			put("}")
		case *errorValue:
			if !raw {
				ev.fail("cannot encode error as JSON")
			}
			put(x.Error())
		case Resource:
			if !raw {
				ev.fail("cannot encode resource as JSON")
			}
			put(x.String())
		case *procedure:
			if !raw {
				ev.fail("cannot encode function as JSON")
			}
			put(x.String())
		default:
			if s, ok := x.(string); ok {
				ev.str(s)
			}
			data, err := json.Marshal(v)
			if err != nil {
				ev.raise(err)
			}
			put(string(data))
			// A float written as bare digits would parse as an exact integer,
			// potentially different from the represented float above 2^53.
			if _, ok := v.(float64); ok && !raw && !strings.ContainsAny(string(data), ".eE") {
				put(".0")
			}
		}
	}
	encode(v, 0)
	return b.String()
}

func (ev *evaluator) stringify(args []any) any {
	if len(args) == 1 {
		return ev.render(args[0], true)
	}
	var b strings.Builder
	for _, v := range args {
		ev.write(&b, ev.render(v, true))
	}
	return b.String()
}
