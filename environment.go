package mz

import (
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
	catalog := ev.funcs
	if env.library != nil {
		catalog = env.library
	}
	for ; env != nil; env = env.outer {
		ev.tick(1)
		if v, ok := env.values[root]; ok {
			for dotted {
				var field string
				field, path, dotted = strings.Cut(path, ".")
				v = ev.get(v, field)
			}
			return v
		}
	}
	if f := catalog[name]; f != nil {
		return f
	}
	ev.fail("undefined symbol %s", name)
	return nil
}
