package mz

import "math"

var numberBuiltins = []builtin{
	{"+ numbers...", "Add numbers.", 0, -1, arithmetic("+")},
	{"* numbers...", "Multiply numbers.", 0, -1, arithmetic("*")},
	{"- x rest...", "Negate x or subtract the remaining numbers.", 1, -1, arithmetic("-")},
	{"/ x y rest...", "Divide from left to right, returning a float.", 2, -1, arithmetic("/")},
	{"% x y", "Integer remainder.", 2, 2, arithmetic("%")},

	{"abs x", "Absolute value.", 1, 1, (*evaluator).abs},
	{"min xs", "Smallest number or string in a list.", 1, 1, aggregate("min")},
	{"max xs", "Largest number or string in a list.", 1, 1, aggregate("max")},
	{"sum xs", "Sum a list of numbers.", 1, 1, aggregate("sum")},
	{"mean xs", "Arithmetic mean of a nonempty list.", 1, 1, aggregate("mean")},

	{"floor x", "Round down to an integer value.", 1, 1, rounding(math.Floor)},
	{"ceil x", "Round up to an integer value.", 1, 1, rounding(math.Ceil)},
	{"round x", "Round to nearest, ties away from zero.", 1, 1, rounding(math.Round)},
	{"sqrt x", "Square root.", 1, 1, (*evaluator).sqrt},
	{"pow x y", "Raise x to the power y.", 2, 2, (*evaluator).pow},
	{"log x", "Natural logarithm.", 1, 1, (*evaluator).log},
	{"exp x", "Raise e to the power x.", 1, 1, (*evaluator).exp},
	{"clamp x lo hi", "Limit x to the inclusive bounds lo and hi.", 3, 3, (*evaluator).clamp},
}

// Converting an int64 to float64 just to round it would lose precision
// for integers above 2^53. Integer inputs already have no fractional part.
func rounding(round func(float64) float64) func(*evaluator, []any) any {
	return func(ev *evaluator, args []any) any {
		if n, ok := args[0].(int64); ok {
			return n
		}
		return round(ev.real(args[0]))
	}
}

func (ev *evaluator) sqrt(a []any) any {
	x := ev.real(a[0])
	if x < 0 {
		ev.fail("sqrt expects a nonnegative number")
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
		ev.fail("log expects a positive number")
	}
	return ev.finite(math.Log(x))
}

func (ev *evaluator) exp(a []any) any {
	return ev.finite(math.Exp(ev.real(a[0])))
}

func (ev *evaluator) clamp(a []any) any {
	for _, x := range a {
		if !numeric(x) {
			ev.fail("expected number, got %T", x)
		}
	}
	if ev.compare(a[1], a[2]) > 0 {
		ev.fail("clamp bounds are inverted")
	}
	if ev.compare(a[0], a[1]) < 0 {
		return a[1]
	}
	if ev.compare(a[0], a[2]) > 0 {
		return a[2]
	}
	return a[0]
}

func aggregate(op string) func(*evaluator, []any) any {
	return func(ev *evaluator, args []any) any { return ev.aggregate(op, ev.list(args[0])) }
}

func (ev *evaluator) abs(args []any) any {
	x := args[0]

	if x == int64(math.MinInt64) {
		ev.fail("absolute value overflow")
	}
	if ev.real(x) < 0 {
		return ev.calc("-", int64(0), x)
	}
	return x
}

func (ev *evaluator) aggregate(op string, xs []any) any {
	ev.size(len(xs))
	if len(xs) == 0 && op != "sum" {
		ev.fail("%s needs a nonempty list", op)
	}
	if op == "min" || op == "max" {
		v := xs[0]
		for _, z := range xs {
			c := ev.compare(z, v)
			if op == "min" && c < 0 || op == "max" && c > 0 {
				v = z
			}
		}
		return v
	}
	v := ev.arithmetic("+", xs)
	if op == "mean" {
		return ev.real(v) / float64(len(xs))
	}
	return v
}
func arithmetic(op string) func(*evaluator, []any) any {
	return func(ev *evaluator, args []any) any { return ev.arithmetic(op, args) }
}

func (ev *evaluator) arithmetic(op string, a []any) any {
	var v any = int64(0)
	if op == "*" {
		v = int64(1)
	} else if op != "+" && len(a) > 1 {
		v = a[0]
		a = a[1:]
	}
	for _, z := range a {
		ev.tick(1)
		v = ev.calc(op, v, z)
	}
	return v
}
