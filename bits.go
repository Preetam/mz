package mz

// Bit operations use the same signed 64-bit representation as arithmetic.
// Right shift extends the sign, including for counts of 64 or greater.
var bitBuiltins = []builtin{
	{"bits.and x y", "Bitwise AND.", 2, 2, integers(func(x, y int64) int64 { return x & y })},
	{"bits.or x y", "Bitwise OR.", 2, 2, integers(func(x, y int64) int64 { return x | y })},
	{"bits.xor x y", "Bitwise exclusive OR.", 2, 2, integers(func(x, y int64) int64 { return x ^ y })},
	{"bits.not x", "Invert all 64 bits.", 1, 1, func(ev *evaluator, a []any) any { return ^ev.integerArg(a, 0) }},
	{"bits.shift-left x n", "Shift left by n nonnegative bits.", 2, 2, shift(true)},
	{"bits.shift-right x n", "Arithmetic right shift by n nonnegative bits.", 2, 2, shift(false)},
}

func integers(op func(int64, int64) int64) func(*evaluator, []any) any {
	return func(ev *evaluator, a []any) any { return op(ev.integerArg(a, 0), ev.integerArg(a, 1)) }
}

func shift(left bool) func(*evaluator, []any) any {
	return func(ev *evaluator, a []any) any {
		x, n := ev.integerArg(a, 0), ev.integerArg(a, 1)
		if n < 0 {
			ev.fail("negative shift count")
		}
		if left {
			return x << n
		}
		return x >> n
	}
}
