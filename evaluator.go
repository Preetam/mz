package mz

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"
)

// An evaluator lives for one evaluation. Closures capture environments only,
// so invoking a saved function always uses the current budget and context.
type evaluator struct {
	resources *Resources
	files     hostWorkspace
	lastZone  *time.Location
	budget
	pos                  position
	callDepth, exprDepth int
	out                  strings.Builder
	bindings, modules    map[string]any
	loading              map[string]bool
	funcs                map[string]*procedure
	globals              map[string]any // Session bindings only, never lambda or let locals.
}

func (r *Runtime) newEvaluator(ctx context.Context) *evaluator {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return &evaluator{
		files:    hostWorkspace{backend: r.config.Workspace},
		budget:   budget{Config: r.config, ctx: ctx, steps: r.config.MaxSteps},
		pos:      position{line: 1, col: 1},
		funcs:    r.funcs,
		bindings: r.bindings,
	}
}

// Like encoding/json, recursive evaluation uses a private panic type to
// unwind through callbacks (including sort comparators) that cannot return
// errors. Only this type is translated back into an error at the API boundary.
type evalFailure struct{ err *Error }

func (ev *evaluator) check(err error) {
	if err != nil {
		ev.raise(err)
	}
}

func (ev *evaluator) raise(err error) {
	panic(evalFailure{ev.pos.wrap(err)})
}

func (ev *evaluator) fail(format string, args ...any) {
	ev.raise(fmt.Errorf(format, args...))
}

func recoverEval(err *error) {
	if v := recover(); v != nil {
		failure, ok := v.(evalFailure)
		if !ok {
			panic(v)
		}
		*err = failure.err
	}
}

// Parsing and execution draw from one budget. The parser needs no access
// to the session, registered procedures or output.
type budget struct {
	Config
	ctx   context.Context
	steps int
}

func (b *budget) charge(n int) error {
	if err := b.ctx.Err(); err != nil {
		return err
	}
	if n > b.steps {
		return limitError("step limit exceeded")
	}
	b.steps -= n
	return nil
}

func (ev *evaluator) tick(n int) {
	if err := ev.charge(n); err != nil {
		ev.raise(err)
	}
}

// checkSize bounds incremental growth when work is already charged per item.
func (ev *evaluator) checkSize(n int) {
	if n > ev.MaxCollection || n < 0 {
		ev.raise(limitError("collection limit exceeded"))
	}
}

func (ev *evaluator) size(n int) {
	ev.checkSize(n)
	ev.tick(n)
}

func (ev *evaluator) str(s string) string {
	if len(s) > ev.MaxString {
		ev.raise(limitError("string limit exceeded"))
	}
	ev.tick(len(s) / 16)
	return s
}

func (ev *evaluator) finite(n float64) float64 {
	if math.IsInf(n, 0) || math.IsNaN(n) {
		ev.fail("non-finite number")
	}
	return n
}
