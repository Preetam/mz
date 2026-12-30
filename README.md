# Mazaa (mz)

Mazaa is an embeddable computational environment for AI agents. A Go host
can expose one tool, `mz.eval(source)`, and register capabilities as Lisp
functions. An agent can reuse data and programs across calls to that tool.
The library and CLI use only the Go standard library (Go 1.22+).

## Try it

```sh
go build -o mz ./cmd/mz
./mz eval '(+ 1 2)'
./mz run examples/accounts.mz
./mz run examples/factorial.mz
./mz run examples/pipeline.mz
./mz run examples/sales.mz
./mz repl
```

The REPL keeps definitions between submissions and prompts with `...` for
unclosed delimiters. Send EOF to exit. Scripts and REPL submissions return
the last expression, or nil for empty input. The CLI prints captured output
followed by the result and sends errors to stderr.

```lisp
; Only the rows above the threshold contribute.
(define accounts [
  {"name" "Alice" "revenue" 100}
  {"name" "Bob"   "revenue" 500}
  {"name" "Carol" "revenue" 300}
])
(define large (filter accounts (lambda (a) (> a.revenue 200))))
{"count" (count large)
 "revenue" (sum (pluck large "revenue"))
 "names" (pluck large "name")}
; {"count":2,"names":["Bob","Carol"],"revenue":800}
```

## Learning Mazaa from examples

Run `(examples)` to list the bundled programs. `(examples "analysis")`
returns source text without executing it. A host can use `mz.Examples()`
to get a copy of the same name-to-source map for its tool description.
The binary includes all six programs and needs no access to the checkout.

| Example | What it teaches |
| --- | --- |
| [analysis](examples/analysis.mz) | Parse JSON, summarize rows and rank results |
| [functions](examples/functions.mz) | Capture bounds in a closure and check results with an assertion |
| [sales](examples/sales.mz) | Turn a text report into totals by region |
| [accounts](examples/accounts.mz) | Filter records and extract fields |
| [pipeline](examples/pipeline.mz) | Thread a list through several calls |
| [factorial](examples/factorial.mz) | Apply a recursive function over a range |

## Continuing a computation

Run these as separate submissions to the same REPL or Go session.

```lisp
(define accounts [{"name" "Alice" "revenue" 100}
                  {"name" "Bob" "revenue" 500}
                  {"name" "Carol" "revenue" 300}])
```

```lisp
(session.vars)
; [{"name":"accounts","type":"list"}]
```

```lisp
(-> accounts
    (filter (lambda (a) (> a.revenue 200)))
    (sort-by "revenue" "desc")
    (take 10)
    (pluck "name"))
; ["Bob","Carol"]
```

`session.vars` lists top-level bindings in name order. It excludes local
bindings and registered functions. Read a binding by evaluating its name.
`define` returns the full bound value. The host decides what to forward
to the model.

## Embed

Create one runtime for a set of host capabilities and one session for each
independent conversation. An agent tool named `mz.eval` can pass its source
straight to `session.Eval`.

```go
package main

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/Preetam/mz"
)

func double(_ context.Context, args []any) (any, error) {
	if len(args) != 1 {
		return nil, errors.New("expected one argument")
	}
	n, ok := args[0].(int64)
	if !ok {
		return nil, errors.New("expected an integer")
	}
	return 2 * n, nil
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

The example prints `43` and `10`. [The runnable Go example](example_test.go)
is checked by `go test ./...`.

* `Register` takes a signature without parentheses, a description and an
  `mz.Handler`. The first word is the name used for lookup. The rest documents
  the arguments shown by `help`. Handlers validate their own argument count
  and types, so variadic functions work too.
* `Result.Value` and handler arguments use nil, bool, int64, float64, string,
  `[]any`, `map[string]any`, and opaque `mz.Resource` handles. Functions display as `<function>`.
  Use `rt.Format(ctx, value)` for CLI-style display. JSON encoding excludes functions and handles.
* Lists and maps are deep-copied at the host boundary. Handlers can return
  nested slices, arrays, string-keyed maps, ordinary numeric types and
  json.Number. Integers must fit int64. Functions cannot be imported from Go.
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
| Session | Embedding application | Definitions, closures and resources survive model calls and conversation compaction while the same session stays open. |
| Workspace | Host | Durable storage across restarts is outside the current runtime. |

A runtime supplies the same registered capabilities to every session it creates.
Use separate runtimes for different capability sets and separate sessions for
different users or tenants. A handler should check authorization on every call
using the current context. A saved closure uses that context too. Revoking
permission cannot erase data already saved in a session. Close the session
when that data must no longer be available.

Keep credentials, approvals and scheduling in the host. Integrations can
register functions under dotted names without changes to the evaluator.
Durable programs and plugin loading are future work.

## Session resources

Use `RegisterWithResources` when a handler needs to keep a Go object alive
across evaluations. For example, a host can register an in-memory reader.
Run `go test -run ExampleRuntime_RegisterWithResources` to try the
[complete Go example](resource_test.go). These functions are supplied by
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

## Language

The call syntax follows [mini-lisp](https://github.com/Preetam/mini-lisp).
The scanner tracks source locations and distinguishes incomplete input from
mismatched delimiters. Whitespace and commas separate tokens. A semicolon
starts a line comment. Double-quoted strings use Go escapes and valid UTF-8.

```lisp
nil true false 42 3.14 "hello"
[1 (+ 1 1) 3]
{"name" "Preetam" "age" 33}
```

* Calls evaluate the function and arguments left to right. Lists and maps
  evaluate their entries. Map keys must evaluate to strings. Last key wins.
* `(define name value)` binds in the current scope and returns the value.
  `(lambda (params...) body...)` captures a lexical environment, including
  subsequent definitions in that scope. This permits recursion. Calls create
  a fresh scope and require the exact parameter count.
  Tail calls use constant call-stack space, including mutual recursion.
  Tail positions include the selected branch of `if`, the final expression of
  a lambda, `let`, or `do`, the last operand of `and` or `or`, and the last
  pipeline stage. Every call still consumes steps and checks cancellation.
  Non-tail recursion remains subject to the depth limit.
* `(let ((x expr) (y expr)) body...)` evaluates initializers in the outer
  environment and runs the body in a child scope. `(do expr...)` sequences
  expressions in the current scope. Both return the last result.
* Only nil and false are falsey. `(if test yes no)` evaluates one branch.
  `and` and `or` short-circuit and return the deciding operand. Empty calls
  to these forms return true and false respectively.
* `(-> xs (filter f) (map g) (sum))` means `(sum (map (filter xs f) g))`.
  Each stage is an ordinary call with the prior value inserted first.
* Bindings cannot contain dots. A lexically bound first segment always
  selects field access, so `user.name` means `(get user "name")`. Otherwise
  the entire name is looked up in the function catalog. Binding `json`
  shadows the namespace, even when the map lacks a `parse` field.
  Use `get` for keys containing dots.
* Integer arithmetic uses Go int64 wraparound. Mixed arithmetic and division
  use float64. Remainder takes integers. Zero divisors and non-finite numbers
  fail. Equality compares nested data by value and functions by identity.
  JSON integer tokens retain int64 precision. Integral floats may serialize
  as integers.

## Function discovery

Use global functions for arithmetic, conversions and collection pipelines.
Use `(help "str")` and `(help "math")` to explore the string and math libraries.
The global `string` function converts a value to display text.

```lisp
(-> "  tea coffee  " (str.fields) (map str.upper) (str.join ", ")) ; "TEA, COFFEE"
(-> [4 9 16] (map math.sqrt) (map string)) ; ["2","3","4"]
```

`(help)` returns the function catalog in name order, including host functions.
`(help "json")` lists functions under `json.`, including nested namespaces.
An exact function name takes precedence over a namespace. Unknown names
produce an error. For example, `(pluck (help "json") "name")` returns
`["json.parse","json.stringify"]`.

`(help "map")` returns a single record like this one.

```json
{"name":"map","signature":"(map xs f)","description":"Apply f to each element."}
```

| Group | Functions |
| --- | --- |
| Numbers | `+` `-` `*` `/` `%` `abs` `min` `max` `sum` `mean` `square` |
| Math | `math.floor` `math.ceil` `math.round` `math.sqrt` `math.pow` `math.log` `math.exp` `math.clamp` |
| Functions | `identity` `compose` `complement` |
| Predicates | `empty?` `=` `!=` `<` `>` `<=` `>=` `not` |
| Conversion | `type` `string` `number` `json.parse` `json.stringify` |
| Access | `count` `get` `set` `get-in` `set-in` `contains` |
| Maps | `keys` `values` `merge` `entries` `from-entries` `select-keys` `omit` `map-values` `frequencies` |
| Lists | `first` `last` `append` `reverse` `flatten` `zip` `chunk` `take` `drop` `concat` `range` |
| Transformations | `map` `filter` `reduce` `find` `sort` `sort-by` `group-by` `pluck` `unique` `any` `all` |
| Strings | `str.split` `str.join` `str.trim` `str.lower` `str.upper` `str.replace` `str.slice` `str.repeat` `str.fields` `str.lines` |
| String matching | `str.starts-with` `str.ends-with` `str.trim-prefix` `str.trim-suffix` `str.index-of` |
| Resources | `session.resources` `resource.close` |
| Diagnostics | `session.vars` `help` `examples` `source` `print` `assert` `error` |

Collections are immutable. List indexes start at zero. Missing reads yield nil.
List updates require an existing index. Map traversal through keys and values
uses sorted keys. Sorts are stable and accept numeric or string keys.
`sort-by` accepts a string field name or a function and an optional order
of `"asc"` (default) or `"desc"`. Field names are literal map keys. Missing
or nil sort keys raise an error. Equal keys retain input order in both directions.
`group-by` also takes a field name or a function. Group keys must be strings. Unique keeps first occurrences using deep comparisons
and can take quadratic work. `range` and `str.slice` exclude the end. String `count`
and `str.slice` use Unicode code points.

```lisp
(define times (lambda (n) (lambda (x) (* x n))))
(-> (range 1 5) (map (times 2)) (reduce + 0)) ; 20
```

### Standard library

Go primitives live in `std_*.go`, grouped by subject. Use Go for operations
that need direct access to values, enforce limits or run a tight loop, like
`sum` and `pluck`. Write short compositions in [std/](std/) as ordinary
`define` forms with a one-line description immediately above each lambda.
The parameters and comment supply the signature and description for `help`.
Application capabilities belong in host registrations.

Go embeds these files in the binary. Mazaa parses them once at startup.
Each call uses the caller's budget. Library names resolve in a private
scope shared by all runtimes, so redefining `sum` in a session leaves
`mean` unchanged. Programs can pass host functions as callbacks.

`source` returns the library lambda as executable text with normalized
spacing. It returns nil for Go functions and reports an error for unknown
names. Like `help`, it looks in the catalog, ignoring session bindings.

```lisp
(source "first") ; "(lambda (xs) (get xs 0))"
((compose square count) [1 2 3]) ; 9
(-> ["tea" "" "tea" "coffee"]
    (filter (complement empty?))
    (frequencies)) ; {"coffee":1,"tea":2}
```

`frequencies` counts strings. `empty?` accepts lists, maps and strings.
`identity` returns its argument unchanged.

### Working with records

The [sales example](examples/sales.mz) splits a text report into rows,
groups them by region and computes one total per group. For already parsed
records, the whole calculation is a single pipeline.

```lisp
(-> [{"region" "North" "amount" 12.5}
     {"region" "South" "amount" 24}
     {"region" "North" "amount" 7.5}]
    (group-by "region")
    (map-values (lambda (rows) (sum (pluck rows "amount")))))
; {"North":20,"South":24}
```

`map-values` visits values in sorted key order. `entries` produces sorted
`[key value]` pairs. `from-entries` keeps the last value for each key.
`select-keys` and `omit` take a list of field names and ignore missing keys.

```lisp
(define data {"items" [{"name" "tea" "price" 5}]})
(define updated (set-in data ["items" 0 "price"] 6))
[(get-in data ["items" 0 "price"]) (get-in updated ["items" 0 "price"])]
; [5,6]
```

Paths use literal keys and zero-based indexes. `get-in` returns nil for
a missing step. `set-in` needs existing intermediate containers and list
indexes, and may add a final map key. An empty path refers to the root.

### Lists, text and numbers

- `first` and `last` return nil for empty lists. `append` adds one item.
  `flatten` removes one level of list nesting. `zip` stops at the shorter
  input. `chunk` accepts a positive size and keeps the final partial chunk.
- `any` and `all` evaluate predicates left to right and stop once the answer
  is known. On empty lists they return false and true respectively.
- `str.fields` splits on runs of Unicode whitespace. `str.lines` recognizes LF and
  CRLF and preserves interior blank lines. `str.index-of` returns a code point
  index or nil. `str.repeat` takes a nonnegative integer.
- `math.floor`, `math.ceil` and `math.round` preserve the input numeric type. Ties round
  away from zero. `math.clamp` uses inclusive bounds. `math.sqrt`, `math.pow`, `math.log`
  (natural logarithm) and `math.exp` use float64 and reject non-finite results.

## Execution limits and trust

| Config field | Default | Scope |
| --- | ---: | --- |
| MaxSteps | 1,000,000 | Work per evaluation |
| MaxDepth | 256 | Parsing, evaluation stack and nested data |
| MaxOutput | 65,536 | Bytes captured from print |
| MaxCollection | 100,000 | Entries per collection or argument list |
| MaxString | 1,048,576 | Bytes per string, including serialization |
| MaxSource | 1,048,576 | Source bytes per evaluation |
| MaxResources | 64 | Live host objects per session |

Nonpositive settings select defaults. Steps charge for parsing, calls, loops,
comparisons, string processing and host-boundary copies. Cancellation is
cooperative. Native handlers must observe their context and bound their own
work. The interpreter supplies no filesystem, network, shell, environment or
dynamic Go execution primitives. Only the CLI reads a script path.

This is an application-level sandbox. It offers no hard memory or process
isolation. Definitions can accumulate across evaluations. Hosts should limit
session lifetimes and only register capabilities they intend to expose.

## Development

[CI](.github/workflows/ci.yml) checks pull requests and pushes to main on
Go 1.22 and stable. It builds the CLI with CGO disabled, runs tests with
coverage and runs vet. Formatting uses Go 1.22 to keep the style consistent
across releases. Stable also checks races and runs the parser fuzzer.
When adding a program to `examples/`, add its expected result to
`examples_test.go`. Each program runs in a fresh session.

```sh
gofmt -l .
CGO_ENABLED=0 go build ./cmd/mz
go test -cover ./...
go vet ./...
go test -race ./...
go test -run '^$' -bench BenchmarkStandardLibrary -benchmem
go test -fuzz=FuzzParse -fuzztime=10s
```
