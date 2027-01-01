# Architecture

## Follow one call

1. [Session.EvalSource](../session.go) locks one session and snapshots the
   runtime catalog under a short read lock. Registering another capability
   copies the modified namespace path. A saved namespace map stays unchanged.
2. [The reader](../parse.go) consumes the whole UTF-8 source and attaches
   file positions to expressions. It shares a [budget](../evaluator.go)
   with execution. An incomplete REPL submission runs no program code.
3. [The evaluator](../eval.go) resolves a root through [lexical environments](../environment.go)
   and selects fields on ordinary maps. Closures retain scopes, never an old
   evaluation context. In tail position a form can
   return a prepared call. The [call loop](../call.go) runs it in the same
   frame. An expression that needs the result first starts a nested call.
4. [The Go boundary](../host.go) copies collections, checks limits and
   validates handles. [Resources](../resource.go) belong to the session.
   A failed acquisition or value conversion rolls back newly opened handles.
5. An evaluation failure unwinds to a [handler](../errors.go) or the session
   boundary. [Diagnostics](../diagnostics.go) gather a bounded trace while
   unwinding. Internal interpreter panics remain visible to Go tests.

## Where to add behavior

* Add language syntax only when evaluation order or binding rules require it.
  Specify the behavior in [language.md](language.md) and write a
  [conformance program](../tests/).
* Keep compositions in [std/](../std/). The [loader](../builtins.go) parses
  the bundled definitions once, captures a private environment and derives
  discovery metadata. Numeric and collection loops live in Go so they can
  charge the caller for actual work and avoid per-item interpreter overhead.
* Register effects in the host. The optional [workspace](../workspace.go)
  resolves virtual paths at the source location. The host supplies storage
  and permissions. [Host adapters](../workspace_host.go) contain panics from
  storage and file metadata. Keep budget checks and callbacks outside these
  adapters so interpreter failures retain their original cause and location.
  Only successful imports enter the session cache.
* The [CLI](../cmd/mz/) owns terminal editing, interrupts and local grants.
  Embedders have no dependency on the terminal editor.

## Changing execution engines

Use the public session API to run the same conformance files. Compare
values, output, host call order, error identity and cleanup before comparing
[performance](benchmarks.md). Keep cancellation and budget checks within
long-running operations. Session definitions and completed effects survive
later failures, so automatic retries can duplicate writes.
