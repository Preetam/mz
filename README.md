# Mazaa (mz)

Mazaa is an embeddable computational environment for AI agents. A Go host
can expose one tool, `mz.eval(source)`, and register capabilities as Lisp
functions. An agent can reuse data and programs across calls to that tool.
The runtime uses only the Go standard library. Build with Go 1.25 or later.
Only the CLI uses a third-party terminal editor (readline).

[Language specification](docs/language.md) · [Embedding](docs/embedding.md) ·
[Agent guide](docs/guide.md) · [Architecture](docs/architecture.md) ·
[Benchmarks](docs/benchmarks.md)

## Try it

Try the latest tagged release with Go 1.25 or later.

```sh
go run github.com/Preetam/mz/cmd/mz@latest repl
go run github.com/Preetam/mz/cmd/mz@latest eval '(+ 1 2)'
```

To run the checked-out version, start in the repository root.

```sh
go run ./cmd/mz repl
go run ./cmd/mz run examples/accounts.mz
go run ./cmd/mz run examples/factorial.mz
go run ./cmd/mz run examples/pipeline.mz
go run ./cmd/mz run examples/sales.mz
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

Hosts can include `mz.Guide()` in the tool description. The [agent guide](docs/guide.md)
contains a worked pipeline, discovery calls and advice on avoiding duplicate effects.

Run `(examples)` to list the bundled programs. `(examples "analysis")`
returns source text without executing it. A host can use `mz.Examples()`
to get a copy of the same name-to-source map for its tool description.
The notes, observations, workspace and scripts examples write files. Try them in a scratch workspace.
The CLI bundles the programs. The [CSV report](#processing-large-files) needs input files.

| Example | What it teaches |
| --- | --- |
| [notes](examples/notes.mz) | Back up a task list and archive completed work |
| [observations](examples/observations.mz) | Append JSON Lines and total saved observations |
| [settings](examples/settings.mz) | Recover from a missing file and preserve permission and JSON errors |
| [workspace](examples/workspace.mz) | Stream CSV exports into a report with separate read and write grants |
| [scripts](examples/scripts.mz) | Load a module and run a script in the caller’s scope |
| [analysis](examples/analysis.mz) | Parse JSON, summarize rows and rank results |
| [functions](examples/functions.mz) | Capture bounds in a closure and check results with an assertion |
| [sales](examples/sales.mz) | Turn a text report into totals by region |
| [accounts](examples/accounts.mz) | Filter records and extract fields |
| [pipeline](examples/pipeline.mz) | Thread a list through several calls |
| [factorial](examples/factorial.mz) | Apply a recursive function over a range |

## REPL and permissions

Use Tab for completion, the arrow keys for in-memory history and Ctrl+C
to interrupt input or a running evaluation. The terminal highlights strings,
comments and matching delimiters on each line. Long JSON results are indented.
Piped input uses a plain line reader. Use `:help`, `:vars`, `:reset` or `:quit`
at an empty prompt. Reset closes the session and clears imports and definitions.
The workspace belongs to the host and survives a reset.

By default the CLI uses a fresh in-memory workspace. To grant local access,
place flags after the command and before its argument.

```sh
mkdir -p data reports
go run ./cmd/mz repl --allow-read=./data --allow-write=./reports
go run ./cmd/mz eval --allow-read=. '(fs.list "/examples")'
go run ./cmd/mz run --allow-read=. examples/accounts.mz
```

Each flag accepts one existing directory. A named directory mounts at its
basename, so the first command after mkdir grants reads under `/data` and
writes and removals under `/reports`. The directory `.` mounts at `/`.
Grant both flags for the same directory to allow both operations. Setting
either flag replaces the memory workspace. Omitted permissions are denied.
Reading the entry script with `mz run` grants no additional file access.

Directory mounts use Go's `os.Root` to prevent paths or symlinks escaping a
grant. Use dedicated directories of regular files. Avoid devices, sensitive
hard links, bind mounts and directories writable by untrusted processes.
Writes and appends create missing
parents inside the grant. The mount itself must already exist.

## Workspaces and modules

An embedded runtime starts with no workspace. A host can supply one per
tenant or share a workspace across sessions. Import
`github.com/Preetam/mz/workspace` for the supplied implementations.

```go
files := &workspace.Memory{}
rt := mz.New(mz.Config{Workspace: files})
s := rt.NewSession()
defer s.Close()
```

For disk access, the host opens and closes the roots. For example,
`workspace.Directory{Reader: root}` grants read-only access at `/` using an
`*os.Root`. Implement `mz.Workspace` for other storage. The host is responsible
for authorization, storage quotas and concurrent access. Memory directories
are implicit. Workspace operations handle UTF-8 text.

```lisp
(fs.write "stats.mz"
  "(define spread (lambda (xs) (- (max xs) (min xs)))) {\"spread\" spread}")
(define stats (import "stats.mz"))
(stats.spread [3 8 2]) ; 6
```

* `(run "file.mz")` evaluates the file in the caller's current scope each time.
* `(import "file.mz")` evaluates it in a fresh scope with the same standard
  library and host capabilities. The final expression is the module value.
  A map exposes selected bindings. Closures retain private definitions.
* Successful imports, including nil, are cached by normalized virtual path
  for the life of the session. Editing a file leaves cached imports intact.
  Failed loads can be retried. Circular loads raise an error.
* Paths use slashes. Absolute paths start at the virtual root. Relative paths
  resolve beside the defining source file, including in saved closures.
  `Session.EvalSource(ctx, "lib/main.mz", src)` gives supplied text a virtual
  filename. Plain `Eval` starts at the root.
* Nested execution shares the caller's cancellation, step, depth and output
  limits. Each source file is subject to MaxSource. `fs.read` uses MaxString.

### Processing large files

`fs.read` returns one string (1 MiB by default). Use `csv.reduce` for large
CSV files and `fs.reduce-lines` for logs or JSON Lines. Both call
`(f accumulator record)` in file order. Only the accumulator needs to survive
between calls. Keep it small. Building a list with repeated `append` copies
the entire list each time.

Try the [report](examples/workspace.mz) from the checkout using fresh input
and output directories.

```sh
mkdir -p data reports
printf 'region,cents\nEast,25\n"West, US",40\n' > data/jan.csv
printf 'region,cents\nEast,-2\n' > data/feb.csv
go run ./cmd/mz run --allow-read=data --allow-write=reports examples/workspace.mz
cat reports/sales/summary.json
# {"East":23,"West, US":40}
```

The report validates each header, uses integer cents and writes once after
all inputs pass. A bad amount gives the filename and record number. Previous
writes survive later failures. See [file operations](#file-operations) for replacement guarantees.

```lisp
; Count failed requests without building a list of events.
(fs.reduce-lines "/data/events.jsonl"
  (lambda (n line)
    (if (>= (get (json.parse line) "status") 500) (+ n 1) n))
  0)
```

Streaming keeps the per-string and per-collection limits. Total work still
counts. For larger jobs, set `--max-steps=80000000` after the CLI command or
set `Config.MaxSteps`. Use `--max-string=N` or `Config.MaxString` for wider
records. N is in bytes. See [data processing limits](docs/stdlib.md).

## File operations

Paths resolve relative to the current script. A leading slash starts at the
workspace root. Use `(help "fs")` for signatures.

| Operation | Behavior |
| --- | --- |
| `fs.list`, `fs.stat`, `fs.exists` | Sorted child names, metadata (`name`, byte `size`, `dir`), or presence. Permission errors propagate. |
| `fs.read`, `fs.write`, `fs.append` | Read or replace UTF-8 text, or append verbatim. Include your own newline. |
| `fs.copy`, `fs.rename`, `fs.remove` | Copy or move a file over the destination, or delete a file. |
| `fs.lines`, `fs.reduce-lines` | Visit each line for effects or fold lines into a result. |
| `fs.search`, `fs.replace` | Find one-based line numbers containing literal text, or replace all non-overlapping matches and return the count. |
| `fs.read-at`, `fs.write-at` | Read up to a byte count or overwrite bytes at a zero-based offset. Use UTF-8 boundaries. |

```lisp
(fs.write "notes/tasks" "buy milk\ncall Sam\n")
(fs.search "notes/tasks" "Sam")        ; [2]
(fs.replace "notes/tasks" "Sam" "Jo")  ; 1
(fs.read-at "notes/tasks" 9 7)         ; "call Jo"
```

Reads at or beyond EOF return an empty string. Offset writes require an
existing file and can extend it from any position through EOF. They stream
a replacement, so changing one byte costs a full file copy. Search bounds
each line by MaxString and the result by MaxCollection.

Write, copy, replace and offset writes stage a sibling file, close it,
then rename it over the target. Failures before publication leave the old
file intact. Temporary file cleanup is best effort. Local replacements
create a new file with mode 0600 subject to umask. Atomic visibility depends
on the backend and platform. There is no crash durability guarantee or
writer locking. Appends go directly to the file and can partially succeed.

### Custom workspaces in v0.3

The [Workspace interface](workspace.go) now requires Open, List, Rename and
Remove. Replace the old Read, Write, Append and optional streaming methods
with Open returning an `mz.File` (`*os.File` works). Handle `os.O_RDONLY`
for files and directories, `mz.CreateFile` for exclusive creation and
`mz.AppendFile` for append or create. Supply accurate file sizes. Reads
stop at the original size even when a callback appends more data.

Check both names on rename, including the final destination of staged writes.
Enforce limits on listings and storage, honor cancellation during blocking
I/O and reject unsupported modes. The host owns the workspace and its lifetime.
Memory directories disappear when empty. Local directories persist.

## Errors and cleanup

Run [settings.mz](examples/settings.mz) with `go run ./cmd/mz run --allow-read=data examples/settings.mz`.
Only a missing settings file selects defaults.


```lisp
(json.parse
  (try (fs.read "/data/settings.json")
    (catch err
      (cond
        ((errors.is err fs.not-found) "{}")
        ((errors.is err fs.permission)
          (error (errors.wrap err "read access required for settings")))
        (true (error err))))))
```

The catch body runs in a child scope only on failure. A normal false or nil
result passes through. Earlier definitions, writes and other completed
effects remain. Bind effectful results once before reusing them. Mazaa
never retries an operation automatically.

`errors.new` creates a distinct sentinel even for identical messages.
`error` raises a string or error value. `errors.wrap` adds context,
`errors.is` follows Go error chains, and `errors.unwrap` returns the immediate
single cause or nil. Use `str` for display. Errors cannot be serialized to JSON.

A host can expose an identity with `rt.RegisterError("http.timeout", timeout)`
and return a Go error wrapping that sentinel. Only return errors whose
messages and causes are safe for programs to inspect. A configured workspace
provides `fs.not-exist` (also `fs.not-found`), `fs.exist` and `fs.permission`. Cancellation, deadlines and
interpreter limits bypass catch. Syntax errors in a submission are reported
before execution.

Use `with-resource` to close a handle on success, failure or cancellation.
For example, given a host that provides browser operations:

```lisp
(with-resource (tab (browser.open "/offers"))
  (browser.title tab))
```

An explicit close inside the body also works. The body completes before
cleanup, so calls inside a protected or resource scope consume stack depth.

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

```go
rt := mz.New(mz.Config{})
session := rt.NewSession()
defer session.Close()
result, err := session.Eval(ctx, "(+ 40 2)")
```

The [embedding guide](docs/embedding.md) includes a complete Go program,
native capability registration, resource ownership and structured diagnostics.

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
  Tail positions include the selected branch of `if` or `cond`, the final expression of
  a lambda, `let`, or `do`, the last operand of `and` or `or`, and the last
  pipeline stage. Every call still consumes steps and checks cancellation.
  Non-tail recursion remains subject to the depth limit.
* `(let ((x expr) (y expr)) body...)` evaluates initializers in the outer
  environment and runs the body in a child scope. `(do expr...)` sequences
  expressions in the current scope. Both return the last result.
* Only nil and false are falsey. `(if test yes no)` evaluates one branch.
  `(cond (test result) ...)` returns the first matching result or nil.
  `and` and `or` short-circuit and return the deciding operand. Empty calls
  to these forms return true and false respectively.
* `(-> xs (filter f) (map g) (sum))` means `(sum (map (filter xs f) g))`.
  Each stage is an ordinary call with the prior value inserted first.
* Dots always select fields. `user.name` means `(get user "name")`, and
  `math.sqrt` means `(get math "sqrt")`. Host registration constructs ordinary
  namespace maps. A lexical binding shadows an entire namespace. Use `get`
  for literal keys containing dots. Binding names cannot contain dots.
* Integer arithmetic is exact up to 4096 bits. Mixed arithmetic and division
  use float64. `div` truncates toward zero and `%` retains the dividend’s
  sign. Zero divisors and non-finite numbers fail.
* Equality compares nested data by value and functions by identity.
  JSON integer tokens retain full precision. Integral floats may serialize
  as integers.

## Function discovery

Use global functions for arithmetic, conversions and collection pipelines.
Use `(help "strings")` and `(help "math")` to explore the string and math libraries.
`str` joins display values without separators. `(str 225 "m")` returns `"225m"`.

```lisp
(-> "  tea coffee  " (strings.fields) (map strings.upper) (strings.join ", ")) ; "TEA, COFFEE"
(-> [4 9 16] (map math.sqrt) (map str)) ; ["2","3","4"]
```

`(help)` returns the function catalog in name order, including host functions.
`(help "json")` lists functions under `json.`, including nested namespaces.
A name cannot be both a function and a namespace. Unknown names
produce an error. For example, `(pluck (help "json") "name")` returns
`["json.parse","json.stringify"]`.

`(help "map")` returns a single record like this one.

```json
{"name":"map","signature":"(map xs f)","description":"Apply f to each element."}
```

| Group | Functions |
| --- | --- |
| Numbers | `+` `-` `*` `/` `div` `%` `abs` `min` `max` `sum` `mean` `square` |
| Bits | `bits.and` `bits.or` `bits.xor` `bits.not` `bits.shift-left` `bits.shift-right` |
| Time | `time.parse` `time.format` `time.weekday` `time.duration` `time.format-duration` `time.hours` `time.minutes` `time.seconds` `time.milliseconds` `time.microseconds` `time.add` `time.sub` `time.add-date` `time.days-between` `time.unix` `time.from-unix` |
| Math | `math.floor` `math.ceil` `math.round` `math.sqrt` `math.pow` `math.log` `math.exp` `math.clamp` |
| Functions | `identity` `compose` `complement` |
| Predicates | `empty?` `=` `!=` `<` `>` `<=` `>=` `not` |
| Conversion | `type` `str` `number` `json.parse` `json.stringify` |
| Access | `count` `get` `set` `get-in` `set-in` `contains` |
| Maps | `keys` `values` `merge` `entries` `from-entries` `select-keys` `omit` `map-values` `frequencies` |
| Lists | `list` `first` `last` `append` `reverse` `flatten` `zip` `chunk` `take` `drop` `concat` `range` |
| Transformations | `map` `filter` `reduce` `find` `sort` `sort-by` `group-by` `index-by` `pluck` `unique` `unique-by` `any` `all` |
| Strings | `strings.split` `strings.join` `strings.trim` `strings.lower` `strings.upper` `strings.replace` `strings.slice` `strings.repeat` `strings.fields` `strings.lines` |
| String matching | `strings.starts-with` `strings.ends-with` `strings.trim-prefix` `strings.trim-suffix` `strings.index-of` |
| Errors | `errors.new` `errors.is` `errors.wrap` `errors.unwrap` |
| CSV | `csv.parse` `csv.stringify` |
| Workspace (optional) | [`fs.*`](#file-operations) `csv.reduce` |
| Resources | `session.resources` `resource.close` |
| Diagnostics | `session.vars` `help` `examples` `source` `print` `assert` `error` |

Collections are immutable. List indexes start at zero. Missing reads yield nil.
List updates require an existing index. Map traversal through keys and values
uses sorted keys. Sorts are stable and accept numbers, strings or times.
`sort-by` accepts a string field name or a function and an optional order
of `"asc"` (default) or `"desc"`. Field names are literal map keys. Missing
or nil sort keys raise an error. Equal keys retain input order in both directions.
`group-by` also takes a field name or a function. Group keys must be
strings. `index-by` builds a lookup map and rejects duplicate keys.
`unique` keeps first occurrences. For large records use `unique-by` with
a scalar field or function to avoid pairwise collection comparisons.
`range` and `strings.slice` exclude the end. String `count`
and `strings.slice` use Unicode code points.

```lisp
(define times (lambda (n) (lambda (x) (* x n))))
(-> (range 1 5) (map (times 2)) (reduce + 0)) ; 20
```

### Standard library

Go primitives live in files like `lists.go` and `maps.go`. Use Go for operations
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
- `strings.fields` splits on runs of Unicode whitespace. `strings.lines` recognizes LF and
  CRLF and preserves interior blank lines. `strings.index-of` returns a code point
  index or nil. `strings.repeat` takes a nonnegative integer.
- `math.floor`, `math.ceil` and `math.round` return integers. Ties round
  away from zero. `math.clamp` uses inclusive bounds. `math.sqrt`, `math.pow`, `math.log`
  (natural logarithm) and `math.exp` use float64 and reject non-finite results.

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

## Development

Run `go test -run TestConformance .` for the [language suite](tests/).
Each file runs as a standalone program with a fresh memory workspace and
must finish with a passing assertion.

[CI](.github/workflows/ci.yml) checks pull requests and pushes to main on
Go 1.25 and stable. It builds the CLI with CGO disabled, runs tests with
coverage and runs vet. Formatting uses Go 1.25 to keep the style consistent
across releases. Stable also checks races and runs the parser fuzzer.
When adding a program to `examples/`, add its expected result to
`examples_test.go`. Each program runs in a fresh session.

```sh
gofmt -l .
CGO_ENABLED=0 go build ./cmd/mz
go test -cover ./...
go vet ./...
go test -race ./...
go test -run '^$' -bench . -benchmem
go test -fuzz=FuzzParse -fuzztime=10s
```
