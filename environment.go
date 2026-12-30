package mz

import (
	"fmt"
	"maps"
	"regexp"
	"strconv"
	"strings"
)

// Closures retain the frame itself so a recursive definition can see its
// own binding once the right-hand side has finished evaluating.
type environment struct {
	outer   *environment
	library map[string]*procedure // Only bundled code has a fixed, host-free catalog.
	values  map[string]any
}

func newEnvironment(outer *environment) *environment {
	env := &environment{outer: outer, values: make(map[string]any)}
	if outer != nil {
		env.library = outer.library
	}
	return env
}

var identifier = regexp.MustCompile(`^[a-zA-Z_+*/%<>=!?-][a-zA-Z0-9_+*/%<>=!?-]*$`)

func validPath(name string) bool {
	for _, s := range strings.Split(name, ".") {
		_, err := strconv.ParseFloat(s, 64)
		if !identifier.MatchString(s) || s == "nil" || s == "true" || s == "false" || err == nil {
			return false
		}
	}
	return true
}

func (ev *evaluator) bindingName(exp expression) string {
	ev.tick(len(exp.token) / 16)
	if strings.Contains(exp.token, ".") || !validPath(exp.token) || isSpecialForm(exp.token) {
		ev.fail("invalid binding %q", exp.token)
	}
	return exp.token
}

// A lexical root shadows the entire namespace. A missing field therefore
// never falls back to a host capability with the same dotted spelling.
func (ev *evaluator) lookup(name string, env *environment) any {
	ev.tick(len(name) / 16)
	root, path, dotted := strings.Cut(name, ".")
	base := ev.bindings
	if env.library != nil {
		base = nil
	}
	value, found := base[root]
	for ; env != nil; env = env.outer {
		ev.tick(1)
		if v, ok := env.values[root]; ok {
			value, found = v, true
			break
		}
	}
	if !found {
		ev.fail("undefined symbol %s", name)
	}
	for dotted {
		var field string
		field, path, dotted = strings.Cut(path, ".")
		value = ev.get(value, field)
	}
	return value
}

// Namespace maps are ordinary values. The flat catalog serves discovery.
func makeBindings(catalog map[string]*procedure) map[string]any {
	r := Runtime{bindings: make(map[string]any)}
	for name, f := range catalog {
		if err := r.bind(name, f); err != nil {
			panic(err)
		}
	}
	return r.bindings
}

// Copy the path so saved namespace values and concurrent evaluations retain
// their original bindings when the host adds a new capability.
func (r *Runtime) bind(name string, value any) error {
	parts := strings.Split(name, ".")
	if !validPath(name) || isSpecialForm(parts[0]) || len(parts) > 256 {
		return fmt.Errorf("invalid binding %q", name)
	}
	base := maps.Clone(r.bindings)
	m := base
	for _, key := range parts[:len(parts)-1] {
		child, ok := m[key].(map[string]any)
		if !ok && m[key] != nil {
			return fmt.Errorf("%q is not a namespace", key)
		}
		child = maps.Clone(child)
		if child == nil {
			child = make(map[string]any)
		}
		m[key] = child
		m = child
	}
	key := parts[len(parts)-1]
	if m[key] != nil {
		return fmt.Errorf("%q already registered", name)
	}
	m[key] = value
	r.bindings = base
	return nil
}
