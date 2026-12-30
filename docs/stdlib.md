# Working with application data

## Choose the representation first

| Workload | Start with | Boundary |
| --- | --- | --- |
| API response | `json.parse`, `get-in`, `select-keys` | A document fits in one string. A JSON array becomes a list. |
| Retry or page overlap | `unique-by` on a stable ID | First occurrence wins. Use a scalar key for large inputs. |
| Join | `index-by` once, then `get` per row | Map keys are strings. Duplicates fail. Use `group-by` for one-to-many. |
| Configuration | `merge`, `get` with a default | Merge is shallow. A stored false or nil survives a lookup. |
| Report | `sort-by`, `take`, `pluck` | Sorting computes every key once and retains all rows, even before `take`. |
| Money and IDs | Integer minor units, string IDs | `/`, `mean` and `math.pow` use float64. Keep leading zeros as text. |
| Timestamps | `time.parse` with a numeric offset or IANA zone | `time.unix` uses seconds. JSON preserves the offset but loses the zone rules. |
| Events or logs | `fs.reduce-lines` and `json.parse` per line | LF and CRLF are removed. A final unterminated line counts. |
| CSV | `csv.parse` for small inputs, `csv.reduce` for files | Quoted fields can contain newlines. Splitting lines first corrupts records. |
| Incremental output | `fs.append` with an explicit newline | A retry can duplicate output. The host manages quotas and concurrent writers. |

## Joining data

```lisp
(define customers (index-by [{"id" "01" "active" false}] "id"))
(define payments [{"id" 1 "customer" "01"} {"id" 1 "customer" "01"}
                  {"id" 2 "customer" "02"}])
(-> payments
    (unique-by "id")
    (map (lambda (p) (get-in customers [p.customer "active"] "unknown"))))
; [false "unknown"]
```

Repeated `find` scans the customer list for each payment. Building a map
with repeated `set` copies every earlier entry. Both can exhaust the budget
on a few thousand records. `index-by` builds one table. `unique` and
`unique-by` use a table for scalar keys, including mixed numeric types.
Lists and maps still require pairwise recursive equality.

## File processing

Both reducers start with the supplied initial value, return it for empty
input, and close the reader on success, error, cancellation or a limit.
The callback runs once per record in order. Its result becomes the next
accumulator. To bound memory, keep a small aggregate or write batches.
Even a streaming fold can exhaust memory if it retains every input.

CSV follows Go's `encoding/csv` conventions. Commas delimit fields, double
quotes escape quotes, blank lines are ignored and CRLF becomes LF, even
inside quotes. The first record sets the required width. All fields are
UTF-8 strings. Validate the header before indexing fields. No type inference
or automatic header removal occurs. `csv.stringify` takes rectangular rows
of strings and writes LF endings. Convert numeric columns explicitly with
`str`. CSV quoting does not prevent spreadsheet formula interpretation.

For file input, MaxString (default 1 MiB) limits each line's content or
each CSV record's input bytes, including delimiters, line endings and
skipped blank lines. MaxCollection (100,000) limits fields per row and
individual collections, not the total rows streamed. MaxSteps (1,000,000)
covers reading, parsing and callback execution. Read-ahead can charge work
before the corresponding callback. No fixed number of rows fits a budget.

Use [settings.mz](../examples/settings.mz) for optional input and
[workspace.mz](../examples/workspace.mz) for a strict report. Only handle
expected failures. For example, count rejected values inside a reducer
instead of replacing the whole result on error.

```lisp
(fs.reduce-lines "/data/amounts.txt"
  (lambda (state line)
    (let ((amount (try (number line) (catch e nil))))
      (if amount
        (set state "total" (+ state.total amount))
        (set state "rejected" (+ state.rejected 1)))))
  {"total" 0 "rejected" 0})
```

Malformed CSV structure stops the fold. A broken quote can consume later
physical lines. Errors identify the virtual path and one-based record.
Wrapping preserves `errors.is` matches. Limits and cancellation bypass
`catch`. A blocking host reader must honor the context itself.

## Reproducing the scale check

Generate a headerless fixture in an empty scratch directory. Each record
has four fields and spans two physical lines.

```sh
mkdir data
awk 'BEGIN { for(i=0;i<1000000;i++) printf "%d,\"West, US\",%d,\"hello\nline\"\r\n",i,i%100 }' > data/ledger.csv
mz eval --allow-read=data --max-steps=50000000 \
  '(csv.reduce "/data/ledger.csv" (lambda (total row) (+ total (number (get row 2)))) 0)'
# 49500000
```

The 34,788,890-byte fixture exceeds both whole-file and materialized-list
defaults. The default step budget also runs out on this program. Raising
only the work budget suffices. The automated test `TestLargeCSV` uses
110,000 records and checks that a whole-file read still fails.
