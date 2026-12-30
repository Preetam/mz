package mz

import "maps"

var mapBuiltins = []builtin{
	{"merge objects...", "Combine maps, later fields win.", 0, -1, (*evaluator).merge},
	{"keys object", "Return sorted keys.", 1, 1, (*evaluator).keys},
	{"values object", "Return values in sorted key order.", 1, 1, (*evaluator).values},

	{"get-in data path [default]", "Follow keys and indexes. A missing path uses the default (nil if omitted).", 2, 3, (*evaluator).getIn},
	{"set-in data path value", "Copy along an existing path and set its final key or index. An empty path replaces the root.", 3, 3, (*evaluator).setIn},
	{"select-keys object keys", "Keep the specified fields, skipping absent keys.", 2, 2, (*evaluator).selectKeys},
	{"omit object keys", "Remove the specified fields from a copy.", 2, 2, (*evaluator).omit},
	{"entries object", "Return [key value] pairs in sorted key order.", 1, 1, (*evaluator).entries},
	{"from-entries pairs", "Build a map from [key value] pairs. Later keys win.", 1, 1, (*evaluator).fromEntries},
	{"map-values object f", "Apply f to each value in sorted key order, preserving keys.", 2, 2, (*evaluator).mapValues},
}

func (ev *evaluator) getIn(args []any) any {
	value := args[0]
	path := ev.list(args[1])
	for i, key := range path {
		ev.tick(1)
		if value == nil {
			if len(args) == 3 {
				return args[2]
			}
			return nil
		}
		if i == len(path)-1 {
			return ev.get(value, key, args[2:]...)
		}
		value = ev.get(value, key)
	}
	return value
}

func (ev *evaluator) setIn(args []any) any {
	path := ev.list(args[1])
	if len(path) > ev.MaxDepth {
		ev.raise(limitError("path exceeds depth limit"))
	}
	// The path is data and can be much deeper than the source expression.
	// Walk it iteratively and rebuild only the containers on the path.
	ev.size(len(path))
	parents := make([]any, len(path))
	value := args[0]
	for i, key := range path {
		parents[i] = value
		if i+1 < len(path) {
			value = ev.get(value, key)
			if value == nil {
				ev.fail("missing or nil container at path index %d", i)
			}
		}
	}
	value = args[2]
	for i := len(path) - 1; i >= 0; i-- {
		value = ev.withValue(parents[i], path[i], value)
	}
	return value
}

func (ev *evaluator) selectKeys(args []any) any {
	object := ev.object(args[0])
	keys := ev.list(args[1])
	ev.size(len(keys))
	out := make(map[string]any, min(len(keys), len(object)))
	for _, key := range keys {
		name := ev.text(key)
		if value, ok := object[name]; ok {
			out[name] = value
		}
	}
	return out
}

func (ev *evaluator) omit(args []any) any {
	object := ev.object(args[0])
	ev.size(len(object))
	out := maps.Clone(object)
	keys := ev.list(args[1])
	ev.size(len(keys))
	for _, key := range keys {
		delete(out, ev.text(key))
	}
	return out
}

func (ev *evaluator) entries(args []any) any {
	object := ev.object(args[0])
	keys := sortedKeys(ev, object)
	out := make([]any, len(keys))
	for i, key := range keys {
		ev.size(2)
		out[i] = []any{key, object[key]}
	}
	return out
}

func (ev *evaluator) fromEntries(args []any) any {
	pairs := ev.list(args[0])
	ev.size(len(pairs))
	out := make(map[string]any, len(pairs))
	for i, item := range pairs {
		pair, ok := item.([]any)
		if !ok || len(pair) != 2 {
			ev.fail("expected [key value] at index %d", i)
		}
		out[ev.text(pair[0])] = pair[1]
	}
	return out
}

func (ev *evaluator) mapValues(args []any) any {
	object := ev.object(args[0])
	f := ev.function(args[1])
	keys := sortedKeys(ev, object)
	out := make(map[string]any, len(keys))
	for _, key := range keys {
		out[key] = ev.invoke(f, object[key])
	}
	return out
}
func (ev *evaluator) keys(args []any) any {
	o := ev.object(args[0])
	out := make([]any, 0, len(o))
	for _, k := range sortedKeys(ev, o) {
		out = append(out, k)
	}
	return out
}

func (ev *evaluator) values(args []any) any {
	o := ev.object(args[0])
	out := make([]any, 0, len(o))
	for _, k := range sortedKeys(ev, o) {
		out = append(out, o[k])
	}
	return out
}

func (ev *evaluator) merge(a []any) any {
	o := map[string]any{}

	for _, z := range a {
		for k, v := range ev.object(z) {
			ev.str(k)
			ev.tick(1)
			o[k] = v
			if len(o) > ev.MaxCollection {
				ev.raise(limitError("collection limit exceeded"))
			}
		}
	}
	return o
}
