# Embedding Mazaa in Go

Create one runtime for a set of host capabilities and one session for each
independent conversation. Pass the source from your agent tool to
`session.Eval`. The host chooses the tool name.

```go
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math/big"

	"github.com/Preetam/mz"
)

func double(_ context.Context, args []any) (any, error) {
	if len(args) != 1 {
		return nil, errors.New("expected one argument")
	}
	var n big.Int
	switch x := args[0].(type) {
	case int64:
		n.SetInt64(x)
	case *big.Int:
		n.Set(x)
	default:
		return nil, errors.New("expected an integer")
	}
	return n.Mul(&n, big.NewInt(2)), nil
}

func main() {
	ctx := context.Background()
	rt := mz.New(mz.Config{MaxSteps: 100_000})
	if err := rt.Register("example.double x", "Double an integer.", double); err != nil {
		log.Fatal(err)
	}

	session := rt.NewSession()
	defer session.Close()
	if _, err := session.Eval(ctx, "(define x 42)"); err != nil {
		log.Fatal(err)
	}
	result, err := session.Eval(ctx, "(+ x 1)")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(result.Value)

	once, err := rt.Eval(ctx, "(example.double 5)")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(once.Value)
}
```

The example prints `43` and `10`. [The runnable Go example](../example_test.go)
is checked by `go test ./...`.

* `Register` takes a signature without parentheses, a description and an
  `mz.Handler`. The first word is the name used for lookup. The rest documents
  the arguments shown by `help`. Handlers validate their own argument count
  and types, so variadic functions work too.
* `Result.Value` and handler arguments use nil, bool, int64, float64, string,
  `time.Time`, `[]any`, `map[string]any`, and opaque `mz.Resource` handles. Functions display as `<function>`.
  Use `rt.Format(ctx, value)` for CLI-style display. JSON encoding excludes functions, handles and errors.
* Time values discard monotonic readings on import. Set
  `Config.DefaultTimeLocation` to a host-loaded `*time.Location` to interpret
  local timestamps and display instants there. Leave it nil to preserve
  incoming offsets and require explicit zones for timestamps.
  Times must fit RFC 3339. A Go `time.Duration` becomes an
  `int64` nanosecond count in Mazaa and in handler arguments.
* Lists and maps are deep-copied at the host boundary. Handlers can return
  nested slices, arrays, string-keyed maps, ordinary numeric types and
  `json.Number`. Integers outside int64 use `*big.Int` (up to 4096 bits), copied
  in both directions. Functions cannot be imported from Go.
* `Result.Output` contains text from `print`, including output before an error.
  Errors carry a one-based line and column. Use `errors.As` with `*mz.Error`
  and `errors.Is` for wrapped cancellation or handler errors.
* Evaluations on a session are serialized. Different sessions can run concurrently.
  Each evaluation sees a snapshot of registered functions. Synchronize any
  host state they share. A handler must avoid re-entering its own session.
* Parsing finishes before evaluation begins. Runtime errors leave completed
  definitions and host effects in place. Close a session to release its bindings.
  Subsequent calls to `Eval` return `mz.ErrSessionClosed`.

## State and authority

| Lifetime | Owner | What survives |
| --- | --- | --- |
| Evaluation | Evaluator | The context, work budget and output apply to one call. |
| Session | Embedding application | Definitions, imports, closures and resources survive model calls and conversation compaction while the same session stays open. |
| Workspace | Host | The host selects memory or durable storage and controls its lifetime. |

A runtime supplies the same registered capabilities to every session it creates.
Use separate runtimes for different capability sets and separate sessions for
different users or tenants. A handler should check authorization on every call
using the current context. A saved closure uses that context too. Revoking
permission cannot erase data already saved in a session. Close the session
when that data must no longer be available.

Keep credentials, approvals and scheduling in the host. Integrations can
register functions under dotted names without changes to the evaluator.
Plugin loading remains future work.

## Session resources

Use `RegisterWithResources` when a handler needs to keep a Go object alive
across evaluations. For example, a host can register an in-memory reader.
Run `go test -run ExampleRuntime_RegisterWithResources` to try the
[complete Go example](../resource_test.go). These functions are supplied by
that example host and are unavailable in the standalone CLI.

```lisp
(define r (reader.open "Go")) ; <reader #1>
(reader.next r)               ; G
(reader.next r)               ; o
(type r)                      ; resource
(session.resources)           ; [{"id":1,"kind":"reader"}]
(resource.close r)            ; nil
```

- A resource handler receives the current context, a borrowed
  `*mz.Resources` and its arguments. Use the table synchronously during the
  call. Ordinary `Register` handlers see opaque handles only.
- `rs.Open(kind, acquire)` reserves a quota slot before running the factory.
  Use a distinct kind such as `"reader"` per Go type. A successful factory
  transfers ownership to the session. A failed factory cleans up its own work.
- `rs.Get(args[0], "reader")` checks the handle's identity, session, lifetime
  and kind before returning the Go object. Authorize the operation separately
  on each call. Never retain a borrowed object after the handler returns.
- Handles compare by identity. IDs and display strings cannot be used as
  handles. Only metadata from `session.resources` is JSON-serializable.
  Keep a binding to each handle you intend to use or close explicitly.
- `(resource.close r)` and `rs.Close(r)` invalidate all aliases and free the
  slot. Rebinding a variable leaves the resource open. If a handler fails
  or its result cannot be imported, Mazaa closes objects opened by that
  handler. Completed calls remain in effect if a later expression fails.
- `Session.Close()` releases remaining objects in reverse creation order.
  It calls `io.Closer.Close` once per owned closer and returns combined
  cleanup errors. Closers must bound their own work and avoid re-entering
  the session. `Runtime.Eval` closes its temporary session before returning.


## Error diagnostics

`errors.As(err, &loc)` with `var loc *mz.Error` provides the virtual filename,
one-based line and code-point column. `loc.Argument` is one-based when known
and zero otherwise. `loc.Trace` contains up to eight call sites starting
with the innermost. Tail recursion omits intermediate steps.
Use `errors.Is` on the returned Go error to detect a cause even when
cleanup also failed.

Handler, workspace and resource closer panics are reported without their payloads.
Ordinary errors returned by host code can be inspected by the program.
Keep secrets out of messages and wrapped causes. Authorize each use of a
capability and set quotas for data retained across evaluations.


## Execution limits and trust

| Config field | Default | Scope |
| --- | ---: | --- |
| MaxSteps | 1,000,000 | Work per evaluation |
| MaxDepth | 256 | Active calls, file loads, syntax and data nesting, each counted separately |
| MaxOutput | 65,536 | Bytes captured from print |
| MaxCollection | 100,000 | Entries per collection or argument list |
| MaxString | 1,048,576 | Bytes per string, including serialization |
| MaxSource | 1,048,576 | Source bytes per submission or loaded file |
| MaxResources | 64 | Live host objects per session |

Nonpositive settings select defaults. Steps charge for parsing, calls, loops,
comparisons, string processing and host-boundary copies. Cancellation is
cooperative. Native handlers must observe their context and bound their own
work. Programs have no general access to files, networking, a shell,
environment variables or dynamic Go execution. Named time zones use Go’s
`time.LoadLocation`, which can consult `ZONEINFO` and system zone files.

This is an application-level sandbox. It offers no hard memory or process
isolation. Definitions can accumulate across evaluations. Hosts should limit
session lifetimes and only register capabilities they intend to expose.

See [workspaces](workspaces.md) for storage backends and file permissions.
