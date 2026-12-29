package mz

import (
	"regexp"
	"strconv"
	"strings"
)

var forms = map[string]bool{"if": true, "define": true, "lambda": true, "let": true, "do": true, "and": true, "or": true, "->": true}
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

func (m *machine) name(x expr) string {
	m.tick(len(x.token) / 16)
	if strings.Contains(x.token, ".") || !validPath(x.token) || forms[x.token] {
		m.fail("invalid binding %q", x.token)
	}
	return x.token
}

func truth(v any) bool { return v != nil && v != false }
func (m *machine) lookup(name string, e *env) any {
	m.tick(len(name) / 16)
	parts := strings.Split(name, ".")
	for ; e != nil; e = e.parent {
		m.tick(1)
		if v, ok := e.vars[parts[0]]; ok {
			for _, k := range parts[1:] {
				v = m.get(v, k)
			}
			return v
		}
	}
	if f := m.funcs[name]; f != nil {
		return f
	}
	m.fail("undefined symbol %s", name)
	return nil
}

func (m *machine) sequence(xs []expr, e *env) any {
	var v any
	for _, x := range xs {
		v = m.eval(x, e)
	}
	return v
}

func (m *machine) eval(x expr, e *env) any {
	old := m.pos
	m.pos = x.position
	m.depth++
	if m.depth > m.MaxDepth {
		m.fail("evaluation depth limit exceeded")
	}
	defer func() { m.pos = old; m.depth-- }()
	m.tick(1)
	a := x.children
	switch x.token {
	case "(":
		if len(a) == 0 {
			m.fail("empty call")
		}
		if forms[a[0].token] {
			return m.special(a[0].token, a[1:], e)
		}
		return m.apply(a, e, nil)
	case "[":
		m.size(len(a))
		vs := make([]any, len(a))
		for i, y := range a {
			vs[i] = m.eval(y, e)
		}
		return vs
	case "{":
		m.size(len(a) / 2)
		o := map[string]any{}
		for i := 0; i < len(a); i += 2 {
			k := m.text(m.eval(a[i], e))
			o[k] = m.eval(a[i+1], e)
		}
		return o
	}
	v := x.value
	if s, ok := v.(symbol); ok {
		return m.lookup(string(s), e)
	}
	return v
}

func (m *machine) apply(a []expr, e *env, args []any) any {
	f := m.eval(a[0], e)
	m.size(len(args) + len(a) - 1)
	for _, x := range a[1:] {
		args = append(args, m.eval(x, e))
	}
	return m.invoke(f, args...)
}

func (m *machine) invoke(v any, args ...any) any {
	m.tick(1)
	f, ok := v.(*function)
	if !ok {
		m.fail("expected function, got %T", v)
	}
	m.depth++
	if m.depth > m.MaxDepth {
		m.fail("call depth limit exceeded")
	}
	defer func() { m.depth-- }()
	return f.call(m, args)
}

func (m *machine) arity(name string, n, lo, hi int) {
	if n < lo || hi >= 0 && n > hi {
		m.fail("wrong argument count for %s (got %d)", name, n)
	}
}

func (m *machine) special(op string, a []expr, e *env) any {
	switch op {
	case "define":
		m.arity(op, len(a), 2, 2)
		key := m.name(a[0])
		v := m.eval(a[1], e)
		e.vars[key] = v
		return v
	case "lambda":
		m.arity(op, len(a), 2, -1)
		if a[0].token != "(" {
			m.fail("expected parameter list")
		}
		var names []string
		seen := map[string]bool{}
		for _, p := range a[0].children {
			k := m.name(p)
			if seen[k] {
				m.fail("duplicate parameter %s", k)
			}
			seen[k] = true
			names = append(names, k)
		}
		return &function{"", "", func(m *machine, args []any) any {
			m.arity("lambda", len(args), len(names), len(names))
			local := e.child()
			for i, k := range names {
				m.tick(1 + len(k)/16)
				local.vars[k] = args[i]
			}
			return m.sequence(a[1:], local)
		}}
	case "let":
		m.arity(op, len(a), 2, -1)
		if a[0].token != "(" {
			m.fail("expected bindings")
		}
		local := e.child()
		for _, b := range a[0].children {
			if b.token != "(" || len(b.children) != 2 {
				m.fail("expected (name value)")
			}
			k := m.name(b.children[0])
			local.vars[k] = m.eval(b.children[1], e)
		}
		return m.sequence(a[1:], local)
	case "if":
		m.arity(op, len(a), 3, 3)
		if truth(m.eval(a[0], e)) {
			return m.eval(a[1], e)
		}
		return m.eval(a[2], e)
	case "and", "or":
		var v any = op == "and"
		for _, x := range a {
			v = m.eval(x, e)
			if truth(v) == (op == "or") {
				break
			}
		}
		return v
	case "->":
		m.arity(op, len(a), 1, -1)
		v := m.eval(a[0], e)
		for _, x := range a[1:] {
			m.pos = x.position
			if x.token != "(" || len(x.children) == 0 {
				m.fail("expected pipeline call")
			}
			v = m.apply(x.children, e, []any{v})
		}
		return v
	}
	return m.sequence(a, e)
}
