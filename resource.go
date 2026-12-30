package mz

import (
	"context"
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"
)

// Resource is an opaque, comparable handle. It retains neither the object
// nor its session. The numeric ID is for display only.
type Resource struct{ key *resourceKey }

type resourceKey struct {
	kind string
	id   int64
}

func (r Resource) String() string {
	if r.key == nil {
		return "<invalid resource>"
	}
	return fmt.Sprintf("<%s #%d>", r.key.kind, r.key.id)
}

// MarshalJSON rejects lossy serialization of capabilities.
func (Resource) MarshalJSON() ([]byte, error) {
	return nil, errors.New("cannot encode resource as JSON")
}

type resourceEntry struct {
	handle Resource
	value  any
}

// Resources grants a handler access to its calling session's objects.
// Use it synchronously during the callback only. The session serializes
// callbacks, evaluation and cleanup under the same lock.
type Resources struct {
	limit   int
	opening int
	nextID  int64
	entries []resourceEntry
}

// ResourceHandler is a Handler with access to the session's resource table.
// Neither the table nor borrowed values may be retained after the call.
type ResourceHandler func(ctx context.Context, resources *Resources, args []any) (any, error)

// Open reserves a slot before calling acquire. On success the session owns
// the object and calls Close if it implements io.Closer. On error acquire
// remains responsible for anything it allocated. Use a distinct kind per type.
func (rs *Resources) Open(kind string, acquire func() (any, error)) (Resource, error) {
	if !validPath(kind) || acquire == nil {
		return Resource{}, errors.New("invalid resource kind or factory")
	}
	if len(rs.entries)+rs.opening >= rs.limit {
		return Resource{}, errors.New("session resource limit exceeded")
	}
	rs.opening++
	defer func() { rs.opening-- }()
	value, err := acquire()
	if err != nil {
		return Resource{}, err
	}
	switch v := reflect.ValueOf(value); v.Kind() {
	case reflect.Invalid:
		return Resource{}, errors.New("nil resource")
	case reflect.Chan, reflect.Func, reflect.Map, reflect.Pointer, reflect.Slice:
		if v.IsNil() {
			return Resource{}, errors.New("nil resource")
		}
	}
	rs.nextID++
	handle := Resource{key: &resourceKey{kind: kind, id: rs.nextID}}
	rs.entries = append(rs.entries, resourceEntry{handle: handle, value: value})
	return handle, nil
}

// IDs may coincide across sessions. Only key identity conveys authority.
// A small ordered slice keeps enumeration and reverse cleanup deterministic.
func (rs *Resources) index(handle any) (int, error) {
	h, ok := handle.(Resource)
	if !ok || h.key == nil {
		return -1, errors.New("expected resource handle")
	}
	for i, entry := range rs.entries {
		if entry.handle == h {
			return i, nil
		}
	}
	return -1, errors.New("resource is closed or belongs to another session")
}

// Get borrows a live object of the requested kind for this callback.
// Handlers must authorize each use independently of this ownership check.
func (rs *Resources) Get(handle any, kind string) (any, error) {
	i, err := rs.index(handle)
	if err != nil {
		return nil, err
	}
	entry := rs.entries[i]
	if entry.handle.key.kind != kind {
		return nil, fmt.Errorf("expected %s resource, got %s", kind, entry.handle.key.kind)
	}
	return entry.value, nil
}

// Close invalidates every alias before calling host code. A failed cleanup
// cannot cause a second call to the same closer at session shutdown.
func (rs *Resources) Close(handle any) error {
	i, err := rs.index(handle)
	if err != nil {
		return err
	}
	return rs.closeAt(i)
}

func (rs *Resources) closeAt(i int) (err error) {
	entry := rs.entries[i]
	rs.entries = slices.Delete(rs.entries, i, i+1)
	closer, ok := entry.value.(io.Closer)
	if !ok {
		return nil
	}
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("closing %s panicked: %v", entry.handle, v)
		}
	}()
	if err := closer.Close(); err != nil {
		return fmt.Errorf("closing %s: %w", entry.handle, err)
	}
	return nil
}

// A failed handler cannot return its new handles, so reclaim them. Earlier
// successful calls survive. Closing a session uses zero to release everything.
func (rs *Resources) closeAfter(id int64) error {
	var errs []error
	for len(rs.entries) > 0 {
		i := len(rs.entries) - 1
		if rs.entries[i].handle.key.id <= id {
			break
		}
		if err := rs.closeAt(i); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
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
