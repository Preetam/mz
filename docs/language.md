# Mazaa v0.2 language specification

The [conformance programs](../tests/) exercise the rules below. Run them
with `go test -run TestConformance .`. The [catalog](../README.md#function-discovery)
lists standard functions. Hosts can supply additional capabilities.

## Source and values

```text
program    = expression*
expression = atom | string | "(" expression* ")"
           | "[" expression* "]" | "{" (expression expression)* "}"
```

Source is UTF-8. Spaces, tabs, CR, LF and commas separate tokens. A semicolon
outside a string starts a comment to LF or EOF. Delimiters and quotes also
separate tokens. Double-quoted strings use Go interpreted string escapes and
must decode to valid UTF-8. A literal newline inside a string is invalid.
The reader parses the complete submission before executing its first form.
An unmatched opening delimiter or unfinished string at EOF permits more
input at the REPL. A mismatched closer is an immediate error.

Atoms are scanned to the next separator, delimiter, quote or comment.
`nil`, `true` and `false` are literals. Signed decimal integers have a
maximum magnitude of 4096 bits. Other numbers use Go's finite float64
syntax, including decimal exponents. Other tokens denote symbols. Binding names match
`[a-zA-Z_+*/%<>=!?-][a-zA-Z0-9_+*/%<>=!?-]*`, excluding literals,
numeric tokens and special forms. Names are case sensitive.

`type` returns one of `nil`, `boolean`, `integer`, `float`, `string`, `list`,
`map`, `time`, `function`, `error` or `resource`. Only nil and false are falsey.
An empty string, empty collection and zero are all truthy.

## Evaluation and binding

Evaluate top-level forms in order. The program returns the final result or
nil for an empty input. A list evaluates its elements from left to right.
A map evaluates each key before its value, in source order. Keys must be
strings. Duplicate keys retain the last value. Earlier effects still occur.

A nonempty parenthesized expression evaluates the callee first, then each
argument once, left to right, then applies the resulting function. Empty
calls fail. A special form in callee position controls evaluation directly.
Special forms cannot be passed as values.

* `(define name value)` evaluates value, then binds or replaces name in the
  current scope and returns the value. A failed initializer leaves earlier
  effects in place. A definition in a child scope shadows an outer binding.
* `(lambda (p ...) body ...)` requires distinct parameters and at least one
  body expression. A call creates a child of the captured lexical scope,
  binds exactly one argument to each parameter and returns the last body
  result. A closure captures a live scope, including later definitions
  and replacements. This enables self-recursion and mutual recursion.
* `(let ((name expr) ...) body ...)` binds names from left to right.
  Each initializer sees earlier bindings. A closure created there retains
  that scope, even if a later binding shadows a name. Before v0.3.1, all
  initializers used the outer scope.
  Duplicate names fail. The nonempty body returns its last result.
* `(do expr ...)` evaluates a sequence in the current scope. Empty `do` returns nil.
* `(if test yes no)` evaluates the test and only the selected branch.
  `and` stops on a falsey value and `or` on a truthy one. Otherwise they return
  their last operand. Empty `and` returns true and empty `or` returns false.
* `(cond (test result) ...)` evaluates tests in order. The first truthy
  test selects its result and skips all remaining clauses. No match,
  including an empty `cond`, returns nil. Use `(true fallback)` last for a
  default and `do` for a result with multiple expressions.
* `(-> input (f args ...) (g))` evaluates input once, then calls f with
  that value first, then calls g with the result. Stages must be ordinary
  calls. A pipeline with only an input returns it.
* A symbol resolves in the nearest lexical scope, then the runtime's
  snapshot of standard and host bindings. `a.b.c` selects b from a, then c
  from that result. Each selection uses the rules of `get`. Namespace maps
  follow the same rules as user maps. Use `get` for literal keys with dots.

```lisp
(define x 10)
(define read-x (lambda () x))
(define x 20)
(let ((x 30)) [(read-x) x])  ; [20,30]
```

Each active function call, including a built-in or callback, counts once
toward `MaxDepth`. Arguments evaluate before the callee takes a slot.
Syntax, data and file loads each have their own `MaxDepth` count.
A separate stack guard caps pending expressions across calls at 4,096.

Tail calls reuse a call frame. Tail positions include the final expression
of a lambda, let, do or catch body, a selected `if` or `cond` branch, the last operand
of `and` or `or`, and the final pipeline stage. Protected expressions and
resource bodies finish before their surrounding handler or cleanup exits.
All calls consume steps, including tail calls.

## Numbers and equality

Operators are ordinary function bindings. For example, `(let ((+ *)) (+ 3 4))`
returns 12. Outside the `let`, `(+ 3 4)` still returns 7.

Arithmetic folds left to right. `(+)` is 0, `(*)` is 1 and unary `-` negates.
Integer results promote beyond int64 and fail above 4096 bits. The first
float promotes the running calculation to float64. `/` always returns a
float. Division by zero and non-finite results fail.

Integer arguments accept whole floats within range. `math.floor`,
`math.ceil` and `math.round` return integers. `math.round` breaks ties
away from zero. `div` truncates toward zero and `%` keeps the dividend's
sign. For example, `(div -7 2)` returns -3 and `(% -7 2)` returns -1.

Bit operations, indexes and range arguments require signed int64 inputs.
`bits.and`, `bits.or`, `bits.xor` and `bits.not` operate on the 64-bit
two's-complement representation. `bits.shift-left` discards high bits and
`bits.shift-right` extends the sign. Counts must be nonnegative integers. Counts
of 64 or more yield zero except when shifting a negative number right,
which yields -1.

Numeric equality and ordering compare the represented numbers exactly,
including mixed integer and floating values beyond 2^53. Strings compare
by UTF-8 byte order without normalization. Lists compare element by element
in order. Maps compare by keys and recursively equal values, independently
of insertion order. Functions and handles compare by identity. Use
`errors.is` for error matching across wrappers. Other distinct types compare
unequal. Ordering accepts pairs of numbers, strings or times.
Times compare by instant.

`str` joins the display text of its arguments without separators.
`(str)` returns `""`, `(str nil)` returns `"nil"`, and `(str 225 "m")`
returns `"225m"`. The string limit applies to the combined result.

## Dates and times

| Input | Example | Meaning |
| --- | --- | --- |
| Date | `"2024-02-29"` | Calendar day |
| Clock | `"19:25"` | Time of day, optionally with seconds and fractions |
| Timestamp | `"2027-05-12T09:00:00-07:00"` | Instant with a numeric offset or Z |
| Local timestamp | `"2027-05-12T09:00:00"` | Instant in the host's default location |

`time.parse` returns an immutable time. Without a layout it reads timestamps.
Clock layouts `15:04` and `15:04:05` use UTC unless given an explicit zone.
The date layout `2006-01-02` uses the configured location or UTC.
Parsing and formatting accept [Go layouts](https://pkg.go.dev/time#Layout)
up to 256 bytes. Prefer numeric offsets. Abbreviations such as PST must match
the supplied or default zone at that instant. Formatting treats dates as midnight UTC and
clocks as January 1 of year zero UTC.

```lisp
(-> "29 Feb 2024 13:45"
    (time.parse "02 Jan 2006 15:04" "UTC")
    (time.add (time.duration "1h30m"))
    (time.format "Monday 3:04 PM"))  ; "Thursday 3:15 PM"
```

`time.unix` rounds down to whole Unix seconds. `time.from-unix` converts
them back to a time. JSON encodes times as RFC 3339 strings with years
0000–9999. Use `time.parse` to restore the instant after decoding.

### Elapsed time

Durations are integer nanoseconds. `time.duration` accepts Go units from
ns through h. `time.sub` returns the first instant minus the second and
fails if the difference exceeds int64 (about 292 years). Two clocks
share a day. Use timestamps to cross midnight.

```lisp
(define elapsed (+ (time.duration "1h") (time.duration "30m")))
(time.format-duration elapsed)            ; "1h30m0s"
(time.hours elapsed)                      ; 1.5
(div elapsed (time.duration "1m"))        ; 90
(time.minutes (time.sub "12:30" "09:00")) ; 210
(time.add "19:25" elapsed)                ; "20:55"
```

`time.hours`, `time.minutes`, `time.seconds`, `time.milliseconds` and
`time.microseconds` accept integer or fractional nanoseconds and return floats.
You can scale a duration directly, as in `(time.hours (/ (time.duration "5h1m2s") 1.75))`.
Only
`time.format-duration` rounds fractional nanoseconds, with ties away from zero.

### Calendar time

`time.add-date` adds signed years, months and days with Go's AddDate
normalization. Date strings yield date strings and timestamps yield times.
Component limits are 10,000 years, 120,000 months and 3,660,000 days.

```lisp
(time.add-date "2024-01-31" 0 1 0) ; "2024-03-02"
(time.weekday "2024-02-29")       ; "Thursday"

(define start "2025-03-09T00:00:00-05:00")
(define end   "2025-03-10T00:00:00-04:00")
(time.days-between start end)     ; 1 calendar day
(time.hours (time.sub end start)) ; 23 elapsed hours
```

### Zones

Use UTC or an IANA name such as `Asia/Tokyo`. Empty names and `Local` are invalid.
The CLI includes fallback zone data. Embedders can add the same fallback
with `import _ "time/tzdata"` in their main package.
An explicit zone argument overrides the default for both interpreting local
timestamps and displaying instants. With no default, timestamps
need an offset or Z and retain that offset.

`Config.DefaultTimeLocation` sets the location for local timestamps,
display and calendar math. Explicit offsets still identify the same instant.
For example, with America/Los_Angeles configured, local noon stays at noon
when adding one day across the spring transition.

```lisp
(define noon (time.parse "2027-03-13T12:00:00"))
(time.add-date noon 0 0 1)              ; 2027-03-14T12:00:00-07:00
(time.add noon (time.duration "24h"))    ; 2027-03-14T13:00:00-07:00
```

Skipped and repeated local input times require an explicit offset.
Calendar shifts into those hours follow Go's AddDate rules. Native times
retain location rules. JSON preserves only the offset.

## Collections and effects

Collections are immutable. `(list a b)` builds `[a b]`. Pass `list` to
`map` to wrap each element in a singleton list. Indexes are zero-based.
Missing fields and out-of-range reads return nil. `get` and `get-in` accept
an optional default for missing paths. A present final nil or false is
preserved. Like other arguments, the default evaluates eagerly.
Invalid key types fail. List updates require
an existing index. Map updates may add keys. Strings count Unicode code
points. `range` and `strings.slice` exclude their end.

List callbacks execute sequentially from left to right. `reduce` calls
`(f accumulator item)`. `find`, `any` and `all` short-circuit. `sort-by`
computes keys in input order and preserves ties in either direction.
`keys`, `values`, `entries` and `map-values` traverse sorted keys.
A host function can have effects. Repeating a call repeats its effects.

## Failure and ownership

`error` raises a message or error value. `errors.new` constructs an opaque
identity. Equal messages can have distinct identities. `errors.wrap`
adds a message and keeps a cause. `errors.is` follows Go error chains.
`errors.unwrap` returns a single immediate cause or nil.

`(try expr (catch name body ...))` returns the ordinary result, including
nil or false, or evaluates the handler in a child scope with name bound
to the caught error. Handler failures propagate outward. Rethrowing the
same caught value retains its original location. Cancellation, deadlines
and interpreter limits bypass catch. Completed effects survive later errors.

`(with-resource (name acquisition) body ...)` acquires a live session handle,
binds it in a child scope and closes it when the body exits, even on failure
or cancellation. Explicitly closing it inside the body prevents a second
close. If both body and cleanup fail, the error chain includes both.
Remaining session resources close in reverse acquisition order.

## Loading programs

`(run path)` evaluates the file in the caller's scope on each invocation.
`(import path)` evaluates the file in a fresh scope with standard and host
bindings. The module's final value is cached by normalized path per session,
including nil and false. Active cycles fail. An unsuccessful load is not
cached. An importer's locals are inaccessible to a module.

Files require a host workspace. Paths beginning with / use its virtual root.
Relative paths resolve beside the source containing the operation, even in
closures called later. Paths cannot escape the root. Nested programs share
the evaluation's context, work limits and output. Each file is parsed as a
whole. A syntax failure in a loaded file is a load failure for its caller.
