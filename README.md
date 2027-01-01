# Mazaa (mz)

Mazaa is a small Lisp you can embed in a Go application to give an AI agent
a programmable tool. The agent can load data once, keep it in a session and
ask follow-up questions without sending the full dataset back to the model.

The runtime uses only the Go standard library. Your application decides
which Go functions and files a program can access.

## Try it

With Go 1.25 or later, start a REPL without cloning the repository.

```sh
go run github.com/Preetam/mz/cmd/mz@latest repl
```

Paste this into the REPL to find customers with revenue above 200.

```lisp
(define accounts [
  {"name" "Alice" "revenue" 100}
  {"name" "Bob"   "revenue" 500}
  {"name" "Carol" "revenue" 300}
])

(define large (filter accounts (lambda (a) (> a.revenue 200))))
(pluck large "name")
; ["Bob","Carol"]
```

At the next prompt, reuse the filtered records.

```lisp
(-> large (pluck "revenue") (sum))
; 800
```

The pipeline `->` passes each result as the first argument of the next call.
Use `(help "pluck")` to look up a function, `(session.vars)` to see saved
bindings, and `:quit` to exit.

## Embed in Go

Run `go get github.com/Preetam/mz` in your Go module. Create a runtime for
the capabilities you want to share and a session for each conversation.

```go
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/Preetam/mz"
)

func main() {
	ctx := context.Background()
	rt := mz.New(mz.Config{})
	session := rt.NewSession()
	defer session.Close()

	if _, err := session.Eval(ctx, "(define prices [12 18 30])"); err != nil {
		log.Fatal(err)
	}
	result, err := session.Eval(ctx, "(mean prices)")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(result.Value) // 20
}
```

For a one-off calculation, use `rt.Eval(ctx, source)`. For an agent, route
the tool's source argument to `session.Eval` and include [`mz.Guide()`](docs/guide.md)
in the tool description. The last expression supplies `result.Value`.
Use `nil` as the final expression to keep a large result in the session
without returning it.

The [embedding guide](docs/embedding.md) shows how to register Go functions,
manage resources and handle errors.

## Files and permissions

An embedded runtime starts without file access. The CLI starts with a
temporary in-memory workspace. To give a script local access, grant specific
directories. From the repository root, try the CSV report.

```sh
scratch=$(mktemp -d)
mkdir "$scratch/data" "$scratch/reports"
printf 'region,cents\nEast,25\nWest,40\n' > "$scratch/data/sales.csv"
go run ./cmd/mz run --allow-read="$scratch/data" --allow-write="$scratch/reports" examples/workspace.mz
# {"East":25,"West":40}
```

The script can read under `/data` and write under `/reports`. Reading the
entry script grants no access to other files beside it. A durable workspace
lets programs save data and scripts across sessions. See [files and
workspaces](docs/workspaces.md) for paths, streaming and storage backends.

Mazaa enforces [execution limits](docs/embedding.md#execution-limits-and-trust)
and supports context cancellation. It provides application-level controls
without process or memory isolation. Host functions must enforce their own
permissions and quotas.

## Learn more

- [Runnable examples](examples/) cover notes, JSON Lines, CSV reports and reusable scripts.
- [Language guide](docs/language.md) covers syntax, scope, arithmetic and time.
- [Function reference](docs/functions.md) lists built-ins and shows how to discover host functions.
- [Working with data](docs/stdlib.md) covers joins and streaming large files.
- [Architecture](docs/architecture.md), [development](docs/development.md) and [benchmarks](docs/benchmarks.md) explain how to work on Mazaa.

Mazaa's syntax builds on [mini-lisp](https://github.com/Preetam/mini-lisp).
