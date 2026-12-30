package mz

import (
	"maps"
	"slices"
)

var sessionBuiltins = []builtin{
	{"session.resources", "List open resource IDs and kinds in creation order.", 0, 0, (*evaluator).sessionResources},
	{"resource.close handle", "Close a session resource and invalidate its aliases.", 1, 1, (*evaluator).closeResource},
	{"session.vars", "List top-level bindings by name and type.", 0, 0, (*evaluator).sessionVars},
}

// Inspect bindings without traversing the data or closures they retain.
func (ev *evaluator) sessionVars(_ []any) any {
	names := sortedKeys(ev, ev.globals)
	entries := make([]any, len(names))
	for i, name := range names {
		entries[i] = map[string]any{"name": name, "type": typeName(ev.globals[name])}
	}
	return entries
}

func (ev *evaluator) sessionResources(_ []any) any {
	entries := ev.resources.entries
	ev.size(len(entries))
	out := make([]any, len(entries))
	for i, entry := range entries {
		key := entry.handle.key
		out[i] = map[string]any{"id": key.id, "kind": key.kind}
	}
	return out
}

func (ev *evaluator) closeResource(args []any) any {
	if err := ev.resources.Close(args[0]); err != nil {
		ev.raise(err)
	}
	return nil
}

// Names lists the available function names and session bindings for editors.
// It never evaluates user code or copies values out of the session.
func (s *Session) Names() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.root == nil {
		return nil
	}
	s.rt.mu.RLock()
	defer s.rt.mu.RUnlock()
	names := slices.Collect(maps.Keys(s.rt.funcs))
	names = append(names, slices.Collect(maps.Keys(s.root.values))...)
	slices.Sort(names)
	return slices.Compact(names)
}
