package mz

import (
	"math/big"
	"slices"
	"time"
)

var listBuiltins = []builtin{
	{"list values...", "Build a list from the arguments, as in (map xs list).", 0, -1, func(ev *evaluator, a []any) any {
		ev.size(len(a))
		return append([]any{}, a...)
	}},
	{"range [start] stop [step]", "Integers from start (default 0) up to exclusive stop. Default step 1.", 1, 3, (*evaluator).integerRange},
	{"concat lists...", "Concatenate lists.", 0, -1, (*evaluator).concat},
	{"take xs n", "First n elements.", 2, 2, (*evaluator).take},
	{"drop xs n", "Skip first n elements.", 2, 2, (*evaluator).drop},

	{"reduce xs f initial", "Fold left using (f accumulator item).", 3, 3, (*evaluator).reduce},
	{"index-by xs key", "Build a lookup map by string field or function. Duplicate keys fail.", 2, 2, (*evaluator).indexBy},
	{"group-by xs key", "Group by a string field or a function returning a string.", 2, 2, (*evaluator).groupBy},
	{"sort xs", "Sort numbers, strings or times in ascending order. Ties are stable.", 1, 1, (*evaluator).sorted},
	{"sort-by xs key [order]", "Stable sort by a field name or function. Order is asc (default) or desc.", 2, 3, (*evaluator).sorted},
	{"map xs f", "Apply f to each element.", 2, 2, (*evaluator).mapList},
	{"filter xs predicate", "Keep matching elements.", 2, 2, (*evaluator).filter},
	{"pluck xs key", "Read key from each element.", 2, 2, (*evaluator).pluck},
	{"find xs predicate", "First matching item or nil.", 2, 2, (*evaluator).find},
	{"unique-by xs key", "Keep the first item for each distinct field or computed key.", 2, 2, (*evaluator).unique},
	{"unique xs", "Keep first occurrence of each distinct item.", 1, 1, (*evaluator).unique},

	{"reverse xs", "Return a list in reverse order.", 1, 1, (*evaluator).reverse},
	{"flatten xs", "Flatten one level of nested lists.", 1, 1, (*evaluator).flatten},
	{"zip xs ys", "Pair corresponding items up to the shorter list.", 2, 2, (*evaluator).zip},
	{"chunk xs n", "Split a list into chunks of n items.", 2, 2, (*evaluator).chunk},
	{"any xs predicate", "True when the predicate matches an item.", 2, 2, (*evaluator).any},
	{"all xs predicate", "True when the predicate matches every item.", 2, 2, (*evaluator).all},
}

func (ev *evaluator) reverse(a []any) any {
	xs := ev.list(a[0])
	ev.size(len(xs))
	out := slices.Clone(xs)
	slices.Reverse(out)
	return out
}

func (ev *evaluator) flatten(a []any) any {
	xs := ev.list(a[0])
	ev.size(len(xs))
	n := 0
	for _, x := range xs {
		if inner, ok := x.([]any); ok {
			if len(inner) > ev.MaxCollection-n {
				ev.raise(limitError("collection limit exceeded"))
			}
			n += len(inner)
		} else {
			if n >= ev.MaxCollection {
				ev.raise(limitError("collection limit exceeded"))
			}
			n++
		}
	}
	ev.size(n)
	out := make([]any, 0, n)
	for _, x := range xs {
		if inner, ok := x.([]any); ok {
			out = append(out, inner...)
		} else {
			out = append(out, x)
		}
	}
	return out
}

func (ev *evaluator) zip(a []any) any {
	xs, ys := ev.list(a[0]), ev.list(a[1])
	n := min(len(xs), len(ys))
	ev.size(n)
	out := make([]any, n)
	for i := range n {
		out[i] = []any{xs[i], ys[i]}
	}
	return out
}

func (ev *evaluator) chunk(a []any) any {
	xs, n := ev.list(a[0]), ev.integer(a[1])
	if n <= 0 {
		ev.fail("chunk size must be positive")
	}
	if len(xs) == 0 {
		return []any{}
	}
	// Clamp before converting to int, including on 32-bit hosts.
	width := int(min(n, int64(len(xs))))
	count := 1 + (len(xs)-1)/width
	ev.size(count)
	out := make([]any, 0, count)
	for len(xs) > 0 {
		end := min(len(xs), width)
		out = append(out, xs[:end:end])
		xs = xs[end:]
	}
	return out
}

func (ev *evaluator) any(a []any) any {
	xs, p := ev.list(a[0]), ev.function(a[1])
	for _, x := range xs {
		if truth(ev.invoke(p, x)) {
			return true
		}
	}
	return false
}

func (ev *evaluator) all(a []any) any {
	xs, p := ev.list(a[0]), ev.function(a[1])
	for _, x := range xs {
		if !truth(ev.invoke(p, x)) {
			return false
		}
	}
	return true
}
func (ev *evaluator) take(args []any) any {
	prefix, _ := ev.splitAt(args[0], args[1])
	return prefix
}

func (ev *evaluator) drop(args []any) any {
	_, suffix := ev.splitAt(args[0], args[1])
	return suffix
}

func (ev *evaluator) reduce(args []any) any {
	f := ev.function(args[1])
	xs := ev.list(args[0])

	v := args[2]
	for _, z := range xs {
		v = ev.invoke(f, v, z)
	}
	return v
}

func (ev *evaluator) indexBy(args []any) any {
	xs := ev.list(args[0])
	ev.size(len(xs))
	key := ev.selector("index-by", args[1])
	out := make(map[string]any, len(xs))
	for i, item := range xs {
		k := ev.text(key(i, item))
		if _, exists := out[k]; exists {
			ev.fail("index-by item %d has duplicate key %q", i, k)
		}
		out[k] = item
	}
	return out
}

func (ev *evaluator) groupBy(args []any) any {
	xs := ev.list(args[0])
	ev.size(len(xs))
	selector := ev.selector("group-by", args[1])
	groups := map[string]any{}
	for i, z := range xs {
		k := ev.text(selector(i, z))
		g, _ := groups[k].([]any)
		groups[k] = append(g, z)
	}
	return groups
}

func (ev *evaluator) mapList(args []any) any {
	f := ev.function(args[1])
	xs := ev.list(args[0])
	ev.size(len(xs))
	out := make([]any, 0, len(xs))
	for _, item := range xs {
		out = append(out, ev.invoke(f, item))
	}
	return out
}

func (ev *evaluator) filter(args []any) any {
	f := ev.function(args[1])
	xs := ev.list(args[0])
	ev.size(len(xs))
	out := make([]any, 0, len(xs))
	for _, item := range xs {
		if truth(ev.invoke(f, item)) {
			out = append(out, item)
		}
	}
	return out
}

func (ev *evaluator) pluck(args []any) any {
	xs := ev.list(args[0])
	ev.size(len(xs))
	out := make([]any, 0, len(xs))
	for _, item := range xs {
		out = append(out, ev.get(item, args[1]))
	}
	return out
}

func (ev *evaluator) find(args []any) any {
	f := ev.function(args[1])
	for _, item := range ev.list(args[0]) {
		if truth(ev.invoke(f, item)) {
			return item
		}
	}
	return nil
}

func (ev *evaluator) integerRange(a []any) any {
	out := []any{}

	start, end, step := int64(0), ev.integer(a[0]), int64(1)
	if len(a) > 1 {
		start, end = end, ev.integer(a[1])
	}
	if len(a) > 2 {
		step = ev.integer(a[2])
	}
	if step == 0 {
		ev.fail("zero range step")
	}
	for i := start; step > 0 && i < end || step < 0 && i > end; {
		if len(out) >= ev.MaxCollection {
			ev.raise(limitError("collection limit exceeded"))
		}
		ev.tick(1)
		out = append(out, i)
		// Stop if the next step would wrap around the int64 boundary.
		next := i + step
		if (next < i) == (step > 0) {
			break
		}
		i = next
	}
	return out
}

// Size the result first. Appending a single item to a large list should
// copy the input only once, even when there is no spare slice capacity.
func (ev *evaluator) concat(args []any) any {
	n := 0
	for _, arg := range args {
		size := len(ev.list(arg))
		if size > ev.MaxCollection-n {
			ev.raise(limitError("collection limit exceeded"))
		}
		n += size
	}
	ev.size(n)
	out := make([]any, 0, n)
	for _, arg := range args {
		out = append(out, arg.([]any)...)
	}
	return out
}

// Keyed operations accept a literal field or a computed key.
func (ev *evaluator) selector(op string, key any) func(int, any) any {
	switch k := key.(type) {
	case string:
		return func(i int, item any) any {
			value := ev.get(item, k)
			if value == nil {
				ev.fail("%s item %d has missing or nil field %q", op, i, k)
			}
			return value
		}
	case *procedure:
		return func(_ int, item any) any { return ev.invoke(k, item) }
	default:
		ev.fail("%s expects a field name or function", op)
		return nil
	}
}

// Compute each key once, in input order. A key function may have host
// effects, so running it inside the comparator would change program behavior.
func (ev *evaluator) sorted(args []any) any {
	items := ev.list(args[0])
	ev.size(len(items))
	descending := false
	if len(args) == 3 {
		switch ev.text(args[2]) {
		case "asc":
		case "desc":
			descending = true
		default:
			ev.fail("sort-by order must be asc or desc")
		}
	}

	var selector func(int, any) any
	if len(args) > 1 {
		selector = ev.selector("sort-by", args[1])
	}

	type pair struct{ key, value any }
	pairs := make([]pair, len(items))
	for i, item := range items {
		k := item
		if selector != nil {
			k = selector(i, item)
		}
		ev.compare(k, k) // Validate singleton inputs too.
		pairs[i] = pair{k, item}
	}
	slices.SortStableFunc(pairs, func(a, b pair) int {
		if descending {
			return ev.compare(b.key, a.key)
		}
		return ev.compare(a.key, b.key)
	})
	out := make([]any, len(items))
	for i, p := range pairs {
		out[i] = p.value
	}
	return out
}

func (ev *evaluator) unique(a []any) any {
	xs := ev.list(a[0])
	ev.size(len(xs))
	var key func(int, any) any
	if len(a) == 2 {
		key = ev.selector("unique-by", a[1])
	}
	seen := make(map[any]bool)
	var collections []any
	out := []any{}
items:
	for i, item := range xs {
		k := item
		if key != nil {
			k = key(i, item)
		}
		// Normalize scalar keys so Go map lookup agrees with Mazaa equality.
		// Containers still need recursive comparison, including opaque leaves.
		switch x := exactInteger(k).(type) {
		case []any, map[string]any:
			for _, prev := range collections {
				if ev.equal(prev, x, 0) {
					continue items
				}
			}
			collections = append(collections, x)
			out = append(out, item)
			continue
		case time.Time:
			k = x.UTC()
		case *big.Int:
			type integerKey string
			ev.tick(len(x.Bits()))
			k = integerKey(x.Text(16))
		case string:
			k = ev.str(x)
		default:
			k = x
		}
		if !seen[k] {
			seen[k] = true
			out = append(out, item)
		}
	}
	return out
}

// Both views share storage safely because updates always copy the input.
func (ev *evaluator) splitAt(value, count any) ([]any, []any) {
	xs := ev.list(value)
	n := ev.integer(count)
	if n < 0 {
		ev.fail("negative count")
	}
	n = min(n, int64(len(xs)))
	return xs[:n:n], xs[n:]
}
