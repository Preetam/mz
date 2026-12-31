package mz

import (
	"errors"
	"math"
	"math/big"
	"strconv"
	"strings"
)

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

// Parse integer tokens first. Falling back to a float on integer overflow
// would silently round large IDs during a JSON round trip.
func (b *budget) parseNumber(s string) (any, error) {
	n, err := strconv.ParseInt(s, 10, 64)
	if err == nil {
		return n, nil
	}
	if errors.Is(err, strconv.ErrRange) && !strings.ContainsAny(s, ".eE") {
		digits := strings.TrimLeft(s, "+-0")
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
