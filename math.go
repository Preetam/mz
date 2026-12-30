package mz

import "math"

var numberBuiltins = []builtin{
	{"+ numbers...", "Add numbers.", 0, -1, func(ev *evaluator, a []any) any { return ev.add(a, true) }},
	{"* numbers...", "Multiply numbers.", 0, -1, arithmetic("*")},
	{"- x rest...", "Negate x or subtract the remaining numbers.", 1, -1, arithmetic("-")},
	{"/ x y rest...", "Divide from left to right, returning a float.", 2, -1, arithmetic("/")},
	{"div x y", "Integer quotient truncated toward zero.", 2, 2, division(false)},
	{"% x y", "Remainder with the dividend's sign.", 2, 2, division(true)},

	{"abs x", "Absolute value.", 1, 1, (*evaluator).abs},
	{"min xs", "Smallest number or string in a list.", 1, 1, extreme("min")},
	{"max xs", "Largest number or string in a list.", 1, 1, extreme("max")},
	{"sum xs", "Sum a list of numbers.", 1, 1, (*evaluator).sum},

	{"math.floor x", "Round down to an integer value.", 1, 1, rounding(math.Floor)},
	{"math.ceil x", "Round up to an integer value.", 1, 1, rounding(math.Ceil)},
	{"math.round x", "Round to nearest, ties away from zero.", 1, 1, rounding(math.Round)},
	{"math.sqrt x", "Square root.", 1, 1, (*evaluator).sqrt},
	{"math.pow x y", "Raise x to the power y.", 2, 2, (*evaluator).pow},
	{"math.log x", "Natural logarithm.", 1, 1, (*evaluator).log},
	{"math.exp x", "Raise e to the power x.", 1, 1, (*evaluator).exp},
	{"math.clamp x lo hi", "Limit x to the inclusive bounds lo and hi.", 3, 3, (*evaluator).clamp},
}

func (ev *evaluator) integerOperand(v any, i int) any {
	n := exactInteger(v)
	if !isInteger(n) {
		ev.badArgument(i+1, "integer", v)
	}
	return n
}

func (ev *evaluator) integerArg(a []any, i int) int64 {
	return ev.integer(ev.integerOperand(a[i], i))
}

func division(remainder bool) func(*evaluator, []any) any {
	op := "div"
	if remainder {
		op = "%"
	}
	return func(ev *evaluator, a []any) any {
		x, y := ev.integerOperand(a[0], 0), ev.integerOperand(a[1], 1)
		if y == int64(0) {
			ev.fail("division by zero")
		}
		return ev.integerOp(op, x, y)
	}
}

// Converting an int64 to float64 just to round it would lose precision
// for integers above 2^53. Integer inputs already have no fractional part.
func rounding(round func(float64) float64) func(*evaluator, []any) any {
	return func(ev *evaluator, args []any) any {
		if isInteger(args[0]) {
			return args[0]
		}
		return exactInteger(round(ev.real(args[0])))
	}
}

func (ev *evaluator) sqrt(a []any) any {
	x := ev.real(a[0])
	if x < 0 {
		ev.fail("math.sqrt expects a nonnegative number")
	}
	return ev.finite(math.Sqrt(x))
}

func (ev *evaluator) pow(a []any) any {
	x, y := ev.real(a[0]), ev.real(a[1])
	return ev.finite(math.Pow(x, y))
}

func (ev *evaluator) log(a []any) any {
	x := ev.real(a[0])
	if x <= 0 {
		ev.fail("math.log expects a positive number")
	}
	return ev.finite(math.Log(x))
}

func (ev *evaluator) exp(a []any) any {
	return ev.finite(math.Exp(ev.real(a[0])))
}

func (ev *evaluator) clamp(a []any) any {
	for _, x := range a {
		if !numeric(x) {
			ev.fail("expected number, got %s", typeName(x))
		}
	}
	if ev.compare(a[1], a[2]) > 0 {
		ev.fail("math.clamp bounds are inverted")
	}
	if ev.compare(a[0], a[1]) < 0 {
		return a[1]
	}
	if ev.compare(a[0], a[2]) > 0 {
		return a[2]
	}
	return a[0]
}

func (ev *evaluator) abs(args []any) any {
	x := args[0]

	if ev.compare(int64(0), x) > 0 {
		return ev.calc("-", int64(0), x)
	}
	return x
}

func extreme(op string) func(*evaluator, []any) any {
	return func(ev *evaluator, args []any) any {
		xs := ev.list(args[0])
		ev.size(len(xs))
		if len(xs) == 0 {
			ev.fail("%s needs a nonempty list", op)
		}
		best := xs[0]
		for _, x := range xs {
			c := ev.compare(x, best)
			if op == "min" && c < 0 || op == "max" && c > 0 {
				best = x
			}
		}
		return best
	}
}

func (ev *evaluator) sum(args []any) any {
	xs := ev.list(args[0])
	ev.size(len(xs))
	return ev.add(xs, false)
}

// Keep ordinary sums unboxed until the first overflow or non-int64 value.
func (ev *evaluator) add(xs []any, arguments bool) any {
	var total int64
	for i, x := range xs {
		if n, ok := x.(int64); ok {
			if z, ok := addSmall(total, n); ok {
				ev.tick(1)
				total = z
				continue
			}
		}
		var result any = total
		for j, y := range xs[i:] {
			if arguments && !numeric(y) {
				ev.badArgument(i+j+1, "number", y)
			}
			ev.tick(1)
			result = ev.calc("+", result, y)
		}
		return result
	}
	return total
}

func arithmetic(op string) func(*evaluator, []any) any {
	return func(ev *evaluator, args []any) any { return ev.arithmetic(op, args) }
}

func (ev *evaluator) arithmetic(op string, a []any) any {
	offset := 1
	var v any = int64(0)
	if op == "*" {
		v = int64(1)
	} else if len(a) > 1 {
		v = a[0]
		if !numeric(v) {
			ev.badArgument(1, "number", v)
		}
		offset++
		a = a[1:]
	}
	for i, z := range a {
		ev.tick(1)
		if !numeric(z) {
			ev.badArgument(i+offset, "number", z)
		}
		v = ev.calc(op, v, z)
	}
	return v
}
