package mz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"reflect"
	"time"
	"unicode/utf8"
)

// Handler implements a trusted host capability. Arguments are private copies.
// A handler may run concurrently in different sessions. It must honor ctx,
// validate its arguments and avoid re-entering the calling session.
type Handler func(ctx context.Context, args []any) (any, error)

// A handler may allocate several objects before returning an error, or
// return a value we cannot import. Only unwind its own allocations.
func (ev *evaluator) callHost(name string, handler ResourceHandler, args []any) any {
	copied := ev.exportValue(args).([]any)
	before := ev.resources.nextID
	value, err := handler.call(ev.ctx, ev.resources, name, copied)
	if before != ev.resources.nextID {
		defer ev.rollbackResources(before)
	}
	if err != nil {
		ev.raise(err)
	}
	return ev.importValue(value)
}

// Keep the original source location and cause, including cancellation.
func (ev *evaluator) rollbackResources(before int64) {
	if v := recover(); v != nil {
		cleanup := ev.resources.closeAfter(before)
		if failure, ok := v.(evalFailure); ok && cleanup != nil {
			failure.err.Cause = errors.Join(failure.err.Cause, cleanup)
		}
		panic(v)
	}
}

// Recover only around host code. An interpreter bug should fail its tests.
func (h ResourceHandler) call(ctx context.Context, resources *Resources, name string, args []any) (value any, err error) {
	defer recoverHostPanic("handler "+name, &err)
	return h(ctx, resources, args)
}

func (ev *evaluator) exportValue(v any) any { return ev.convert(v, toHost, 0) }
func (ev *evaluator) importValue(v any) any { return ev.convert(v, fromHost, 0) }

type direction int

const (
	toHost direction = iota
	fromHost
)

// Copy mutable containers in both directions. The depth check also bounds
// cyclic Go inputs. Opaque functions may leave a session but never enter one.
func (ev *evaluator) convert(v any, dir direction, depth int) any {
	ev.checkDepth(depth)
	switch x := v.(type) {
	case *errorValue:
		return x
	case Resource:
		if x.key == nil {
			ev.fail("invalid resource handle")
		}
		if dir == fromHost {
			if _, err := ev.resources.index(x); err != nil {
				ev.raise(err)
			}
		}
		return x
	case *procedure:
		if dir == fromHost {
			ev.fail("cannot import a function from Go")
		}
		return v
	case time.Time:
		// Keep the location, but remove the process-local monotonic reading.
		if dir == fromHost {
			return ev.defaultTime(x.Round(0))
		}
		return ev.checkedTime(x.Round(0))
	case nil, bool, int64:
		return v
	case float64:
		return ev.finite(x)
	case string:
		ev.str(x)
		if !utf8.ValidString(x) {
			ev.fail("invalid UTF-8")
		}
		return x
	case []any:
		ev.size(len(x))
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = ev.convert(item, dir, depth+1)
		}
		return out
	case map[string]any:
		ev.size(len(x))
		out := make(map[string]any, len(x))
		for key, item := range x {
			ev.convert(key, dir, depth+1)
			out[key] = ev.convert(item, dir, depth+1)
		}
		return out
	case *big.Int:
		if x == nil {
			ev.fail("nil integer")
		}
		if x.BitLen() > maxIntegerBits {
			ev.raise(limitError("integer size limit exceeded"))
		}
		ev.tick(len(x.Bits()))
		return compact(new(big.Int).Set(x))
	case json.Number:
		return ev.number(string(x))
	}
	// Ordinary interpreter values already have canonical types. Reflection
	// is only needed for typed slices, maps and scalars supplied by Go.
	r := reflect.ValueOf(v)
	switch r.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return r.Int()
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		if r.Uint() <= math.MaxInt64 {
			return int64(r.Uint())
		}
		return new(big.Int).SetUint64(r.Uint())
	case reflect.Float32, reflect.Float64:
		return ev.finite(r.Float())
	case reflect.String:
		return ev.convert(r.String(), dir, depth)
	case reflect.Bool:
		return r.Bool()
	case reflect.Slice, reflect.Array:
		ev.size(r.Len())
		out := make([]any, r.Len())
		for i := range out {
			out[i] = ev.convert(r.Index(i).Interface(), dir, depth+1)
		}
		return out
	case reflect.Map:
		if r.Type().Key().Kind() != reflect.String {
			break
		}
		ev.size(r.Len())
		out := make(map[string]any, r.Len())
		it := r.MapRange()
		for it.Next() {
			k := ev.convert(it.Key().String(), dir, depth+1).(string)
			out[k] = ev.convert(it.Value().Interface(), dir, depth+1)
		}
		return out
	}
	ev.fail("unsupported Go value %T", v)
	return nil
}

// Host panics may contain secrets. Keep recovery at callback boundaries,
// outside the evaluator, and never format the recovered payload.
func recoverHostPanic(operation string, err *error) {
	if recover() != nil {
		*err = fmt.Errorf("%s panicked", operation)
	}
}
