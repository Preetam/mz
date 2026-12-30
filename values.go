package mz

import (
	"encoding/json"
	"errors"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"
)

func (ev *evaluator) function(value any) *procedure {
	f, ok := value.(*procedure)
	if !ok {
		ev.fail("expected function, got %s", typeName(value))
	}
	return f
}

func (ev *evaluator) text(v any) string {
	s, ok := v.(string)
	if !ok {
		ev.fail("expected string, got %s", typeName(v))
	}
	return ev.str(s)
}

func (ev *evaluator) list(v any) []any {
	x, ok := v.([]any)
	if !ok {
		ev.fail("expected list, got %s", typeName(v))
	}
	return x
}

func (ev *evaluator) object(v any) map[string]any {
	x, ok := v.(map[string]any)
	if !ok {
		ev.fail("expected map, got %s", typeName(v))
	}
	return x
}

func (ev *evaluator) integer(v any) int64 {
	v = exactInteger(v)
	if _, large := v.(*big.Int); large {
		ev.fail("expected integer fitting int64")
	}
	x, ok := v.(int64)
	if !ok {
		ev.fail("expected integer, got %s", typeName(v))
	}
	return x
}

func (ev *evaluator) checkDepth(d int) {
	ev.tick(1)
	if d > ev.MaxDepth {
		ev.raise(limitError("value depth limit exceeded"))
	}
}

// Use one ordering for discovery, collection traversal and serialization.
// Charge for comparisons as well as entries because keys may be long.
func sortedKeys[V any](ev *evaluator, o map[string]V) []string {
	ev.size(len(o))
	ks := make([]string, 0, len(o))
	for k := range o {
		ks = append(ks, k)
	}
	slices.SortFunc(ks, func(a, b string) int { return ev.compare(a, b) })
	return ks
}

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
		}
	}
	encode(v, 0)
	return b.String()
}

// Parse integer tokens first. Falling back to a float on integer overflow
// would silently round large IDs during a JSON round trip.
func (b *budget) parseNumber(s string) (any, error) {
	n, err := strconv.ParseInt(s, 10, 64)
	if err == nil {
		return n, nil
	}
	if errors.Is(err, strconv.ErrRange) && !strings.ContainsAny(s, ".eE") {
		digits := strings.TrimLeft(strings.TrimPrefix(strings.TrimPrefix(s, "-"), "+"), "0")
		// 4096 bits need at most 1234 decimal digits. Bound text before SetString.
		if len(digits) > 1234 {
			return nil, limitError("integer size limit exceeded")
		}
		if err := b.charge(len(digits)); err != nil {
			return nil, err
		}
		z, ok := new(big.Int).SetString(digits, 10)
		if !ok {
			return nil, strconv.ErrSyntax
		}
		if z.BitLen() > maxIntegerBits {
			return nil, limitError("integer size limit exceeded")
		}
		if s[0] == '-' {
			z.Neg(z)
		}
		return compact(z), nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if errors.Is(err, strconv.ErrRange) {
		return nil, errors.New("float out of range")
	}
	if err != nil {
		return nil, err
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return nil, errors.New("non-finite number")
	}
	return f, nil
}

func (ev *evaluator) number(v any) any {
	if numeric(v) {
		return v
	}
	s, ok := v.(string)
	if !ok {
		ev.fail("expected number")
	}
	n, err := ev.parseNumber(strings.TrimSpace(ev.str(s)))
	if errors.Is(err, strconv.ErrSyntax) {
		ev.fail("expected number")
	}
	if err != nil {
		ev.raise(err)
	}
	return n
}

func (ev *evaluator) real(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case *big.Int:
		ev.tick(len(x.Bits()))
		f, _ := x.Float64()
		return ev.finite(f)
	case int64:
		return float64(x)
	}
	ev.fail("expected number, got %s", typeName(v))
	return 0
}

func numeric(v any) bool {
	switch v.(type) {
	case int64, *big.Int, float64:
		return true
	}
	return false
}

func (ev *evaluator) compare(a, b any) int {
	ev.tick(1)
	switch x := a.(type) {
	case time.Time:
		y, ok := b.(time.Time)
		if !ok {
			ev.fail("cannot compare time with %s", typeName(b))
		}
		return x.Compare(y)
	}
	if s, ok := a.(string); ok {
		return strings.Compare(ev.str(s), ev.text(b))
	}
	if x, ok := a.(*big.Int); ok {
		if isInteger(b) {
			return ev.operand(x).Cmp(ev.operand(b))
		}
		return new(big.Float).SetInt(ev.operand(x)).Cmp(big.NewFloat(ev.real(b)))
	}
	if _, ok := b.(*big.Int); ok && numeric(a) {
		return -ev.compare(b, a)
	}
	if x, ok := a.(int64); ok {
		if y, ok := b.(int64); ok {
			if x < y {
				return -1
			}
			if x > y {
				return 1
			}
			return 0
		}
		return new(big.Float).SetInt64(x).Cmp(big.NewFloat(ev.real(b)))
	}
	if _, ok := b.(int64); ok && numeric(a) {
		return -ev.compare(b, a)
	}
	x, y := ev.real(a), ev.real(b)
	if x < y {
		return -1
	}
	if x > y {
		return 1
	}
	return 0
}

func (ev *evaluator) equal(a, b any, d int) bool {
	ev.checkDepth(d)
	if x, ok := a.(time.Time); ok {
		y, ok := b.(time.Time)
		return ok && x.Equal(y)
	}
	if numeric(a) && numeric(b) {
		return ev.compare(a, b) == 0
	}
	switch x := a.(type) {
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i, v := range x {
			if !ev.equal(v, y[i], d+1) {
				return false
			}
		}
		return true
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for _, k := range sortedKeys(ev, x) {
			v, ok := y[k]
			if !ok || !ev.equal(x[k], v, d+1) {
				return false
			}
		}
		return true
	case string:
		ev.str(x)
	}
	return a == b
}

func (ev *evaluator) calc(op string, a, b any) any {
	if op != "/" && isInteger(a) && isInteger(b) {
		return ev.integerOp(op, a, b)
	}
	u, v := ev.real(a), ev.real(b)
	switch op {
	case "+":
		return ev.finite(u + v)
	case "-":
		return ev.finite(u - v)
	case "*":
		return ev.finite(u * v)
	case "/":
		if v == 0 {
			ev.fail("division by zero")
		}
		return ev.finite(u / v)
	}
	panic("unknown arithmetic operator")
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
