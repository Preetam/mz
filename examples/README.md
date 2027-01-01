# Mazaa examples

Run a program from the repository root with `go run ./cmd/mz run examples/accounts.mz`.

Run `(examples)` to list the bundled programs. `(examples "analysis")`
returns source text without executing it. A host can use `mz.Examples()`
to get a copy of the same name-to-source map for its tool description.
The notes, observations, workspace and scripts examples write files. Try them in a scratch workspace.
The [CSV report](../docs/workspaces.md#processing-large-files) needs input files.

| Example | What it teaches |
| --- | --- |
| [notes](notes.mz) | Back up a task list and archive completed work |
| [observations](observations.mz) | Append JSON Lines and total saved observations |
| [settings](settings.mz) | Recover from a missing file and preserve permission and JSON errors |
| [workspace](workspace.mz) | Stream CSV exports into a report with separate read and write grants |
| [scripts](scripts.mz) | Load a module and run a script in the caller’s scope |
| [analysis](analysis.mz) | Parse JSON, summarize rows and rank results |
| [functions](functions.mz) | Capture bounds in a closure and check results with an assertion |
| [sales](sales.mz) | Turn a text report into totals by region |
| [accounts](accounts.mz) | Filter records and extract fields |
| [pipeline](pipeline.mz) | Thread a list through several calls |
| [factorial](factorial.mz) | Apply a recursive function over a range |
