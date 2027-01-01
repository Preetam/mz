# Files and workspaces

A workspace holds files independently of a session. A session holds definitions,
open resources and cached imports. Two sessions can share files while keeping
their definitions private.

## Using the REPL

Use Tab for completion, the arrow keys for in-memory history and Ctrl+C
to interrupt input or a running evaluation. The terminal highlights strings,
comments and matching delimiters on each line. Long JSON results are indented.
Piped input uses a plain line reader. Use `:help`, `:vars`, `:reset` or `:quit`
at an empty prompt. Reset closes the session and clears imports and definitions.
The workspace belongs to the host and survives a reset.

## CLI permissions

By default the CLI uses a fresh in-memory workspace. To grant local access,
place flags after the command and before its argument. Run these examples
from the repository root.

```sh
mkdir -p data reports
go run ./cmd/mz repl --allow-read=./data --allow-write=./reports
go run ./cmd/mz eval --allow-read=. '(fs.list "/examples")'
go run ./cmd/mz run --allow-read=. examples/accounts.mz
```

Each flag accepts one existing directory. A named directory mounts at its
basename, so the REPL command grants reads under `/data` and
writes and removals under `/reports`. The directory `.` mounts at `/`.
Grant both flags for the same directory to allow both operations. Setting
either flag replaces the memory workspace. Omitted permissions are denied.
Reading the entry script with `mz run` grants no additional file access.

Directory mounts use Go's `os.Root` to prevent paths or symlinks escaping a
grant. Use dedicated directories of regular files. Avoid devices, sensitive
hard links, bind mounts and directories writable by untrusted processes.
Writes and appends create missing parents inside the grant. The mount itself must already exist.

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

## Processing large files

`fs.read` returns one string (1 MiB by default). Use `csv.reduce` for large
CSV files and `fs.reduce-lines` for logs or JSON Lines. Both call
`(f accumulator record)` in file order. Only the accumulator needs to survive
between calls. Keep it small. Building a list with repeated `append` copies
the entire list each time.

Try the [report](../examples/workspace.mz) from the checkout using fresh input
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
records. N is in bytes. See [data processing limits](stdlib.md).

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

## Implementing a workspace

To use your own storage, implement [`mz.Workspace`](../workspace.go) and
pass it to `mz.Config.Workspace`. Paths are relative to the virtual root.
The root directory is `.`.

| Method | Backend responsibility |
| --- | --- |
| `Open` | Authorize the path and mode. Return an `mz.File` with an accurate size. |
| `List` | Return immediate child names. Enforce the entry limit while listing. |
| `Rename` | Check both paths. Preserve the destination if publication fails. |
| `Remove` | Authorize and remove a file, including discarded temporary files. |

An `*os.File` implements `mz.File`. Open files and directories for reading
with `os.O_RDONLY`. Use `mz.CreateFile` for exclusive creation and
`mz.AppendFile` for append or create. Reject unsupported modes and honor
cancellation during blocking I/O. Reads stop at the original size even when
a callback appends more data.

The host owns the workspace. In [memory](../workspace/memory.go), directories
disappear when empty. On [disk](../workspace/directory.go), they persist.
See the [shared backend tests](../workspace/workspace_test.go) for examples.

## Handling file errors

Run [settings.mz](../examples/settings.mz) from the repository root with an existing `data` directory.

```sh
go run ./cmd/mz run --allow-read=data examples/settings.mz
```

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
