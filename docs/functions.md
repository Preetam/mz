# Function reference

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
| Workspace (optional) | [`fs.*`](workspaces.md#file-operations) `csv.reduce` |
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

## Standard library

Go primitives live in files like `lists.go` and `maps.go`. Use Go for operations
that need direct access to values, enforce limits or run a tight loop, like
`sum` and `pluck`. Write short compositions in [std/](../std/) as ordinary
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

## Working with records

The [sales example](../examples/sales.mz) splits a text report into rows,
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

## Lists, text and numbers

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
