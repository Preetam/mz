package mz

import (
	"math"
	"math/big"
)

// Limit even a single operation independently of the evaluation budget.
// The largest temporary is a product of two maxIntegerBits operands.
const maxIntegerBits = 4096

// Addition overflows when both operands have the opposite sign to the sum.
func addSmall(x, y int64) (int64, bool) {
	z := x + y
	return z, (x^z)&(y^z) >= 0
}

func compact(n *big.Int) any {
	if n.IsInt64() {
		return n.Int64()
	}
	return n
}

// Only integer-only operations opt into conversion. Mixed arithmetic
// still promotes to float. All finite float64 integers fit our bit limit.
func exactInteger(v any) any {
	f, ok := v.(float64)
	if !ok || math.Trunc(f) != f {
		return v
	}
	if f >= math.MinInt64 && f < 0x1p63 {
		return int64(f)
	}
	n, _ := big.NewFloat(f).Int(nil)
	return n
}

func isInteger(v any) bool {
	switch v.(type) {
	case int64, *big.Int:
		return true
	}
	return false
}

// Operands may be shared by closures and collections. Never use them as
// destinations for math/big operations.
func (ev *evaluator) operand(v any) *big.Int {
	if n, ok := v.(*big.Int); ok {
		ev.tick(len(n.Bits()))
		return n
	}
	return big.NewInt(v.(int64))
}

func (ev *evaluator) integerOp(op string, a, b any) any {
	x, xSmall := a.(int64)
	y, ySmall := b.(int64)
	if xSmall && ySmall {
		switch op {
		case "+":
			if z, ok := addSmall(x, y); ok {
				return z
			}
		case "-":
			if z := x - y; (x^y)&(x^z) >= 0 {
				return z
			}
		case "*":
			// MinInt64 / -1 wraps, so the usual division check misses this pair.
			if z := x * y; y == 0 || (y != -1 || x != math.MinInt64) && z/y == x {
				return z
			}
		case "div":
			if x != math.MinInt64 || y != -1 {
				return x / y
			}
		case "%":
			return x % y
		}
	}
	u, v := ev.operand(a), ev.operand(b)
	if op == "*" || op == "div" || op == "%" {
		ev.tick(len(u.Bits()) * len(v.Bits()))
	}
	var z big.Int
	switch op {
	case "+":
		z.Add(u, v)
	case "-":
		z.Sub(u, v)
	case "*":
		z.Mul(u, v)
	case "div":
		z.Quo(u, v)
	case "%":
		z.Rem(u, v)
	default:
		panic("unknown integer operation")
	}
	if z.BitLen() > maxIntegerBits {
		ev.raise(limitError("integer size limit exceeded"))
	}
	return compact(&z)
}
