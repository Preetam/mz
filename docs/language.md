# Mazaa v0.1 language specification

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
maximum magnitude of 4096 bits. Other numbers use Go's finite float64 syntax, including decimal
exponents. Other tokens denote symbols. Binding names match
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
* `(let ((name expr) ...) body ...)` evaluates initializers in order in the
  outer scope. The new bindings are visible together in a fresh child scope.
  Duplicate names fail. The nonempty body returns its last result.
* `(do expr ...)` evaluates a sequence in the current scope. Empty `do` returns nil.
* `(if test yes no)` evaluates the test and only the selected branch.
  `and` stops on a falsey value and `or` on a truthy one. Otherwise they return
  their last operand. Empty `and` returns true and empty `or` returns false.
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

Tail calls reuse a call frame. Tail positions include the final expression
of a lambda, let, do or catch body, a selected if branch, the last operand
of `and` or `or`, and the final pipeline stage. Protected expressions and
resource bodies finish before their surrounding handler or cleanup exits.
All calls consume steps, including tail calls.

## Numbers and equality

Arithmetic operators are ordinary function bindings. Mazaa resolves the
name in lexical scope before evaluating arguments. Rebinding an operator
replaces the function for every call in that scope, regardless of argument
types. For example, `(let ((+ *)) (+ 3 4))` returns 12. Outside the
`let`, `(+ 3 4)` still returns 7.

Arithmetic folds left to right. `(+)` is 0, `(*)` is 1 and unary `-` negates.
Integer operations promote from int64 to exact large integers on overflow.
Results over 4096 bits fail with a limit error. JSON preserves integer tokens. The first floating operand promotes the running calculation
to float64. `/` always uses float64. Non-finite results and division by zero
fail.

Built-ins requiring integers accept whole floats such as 2.0 within
the same range. Fractional inputs require explicit rounding.
`math.floor`, `math.ceil` and `math.round` return integers, with ties
rounded away from zero by `math.round`.

`div` and `%` require integers. The quotient truncates toward zero. A nonzero
remainder has the dividend's sign. The quotient of minimum int64 and -1 is 2^63. For example, `(div -7 2)` returns -3
and `(% -7 2)` returns -1.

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

Use ISO dates (`YYYY-MM-DD`), RFC 3339 timestamps or local timestamps
when the host supplies a default location, and 24-hour clocks (`HH:MM` or `HH:MM:SS` with optional fractional
seconds). Times are immutable. Durations are ordinary integer nanoseconds.
`time.duration` and `time.sub` return integers. `time.add` takes a time
and a signed int64 count of nanoseconds. `time.parse` and `time.from-unix`
return times. JSON preserves durations as integers and encodes times as
RFC 3339 strings. Use `time.parse` to restore an instant after decoding.

### Parse and format

```lisp
(-> "29 Feb 2024 13:45"
    (time.parse "02 Jan 2006 15:04" "UTC")
    (time.add (time.duration "1h30m"))
    (time.format "Monday 3:04 PM"))  ; "Thursday 3:15 PM"

(time.from-unix 0)                 ; "1970-01-01T00:00:00Z"
(time.unix "1969-12-31T23:59:59.5Z")  ; -1
```

Layouts follow [Go's reference time](https://pkg.go.dev/time#Layout)
and are limited to 256 bytes. Parsing returns an RFC 3339 timestamp.
Prefer numeric offsets over abbreviations because Go can
interpret unknown abbreviations as zero offset. Formatting accepts
dates at midnight UTC and clocks on January 1 of year zero UTC.
Unix conversions use whole seconds, rounding down. Years must fit 0000–9999.

### Elapsed time

```lisp
(define start "2025-03-09T00:00:00-05:00")
(define end   "2025-03-10T00:00:00-04:00")
(time.days-between start end)                     ; 1
(time.hours (time.sub end start))     ; 23
(time.minutes (time.sub "12:30" "09:00"))  ; 210
(time.add start (time.sub end start))             ; "2025-03-09T23:00:00-05:00"
```

`time.sub` subtracts its second argument from its first, like `-`.
Two clocks share the same date. Adding nanoseconds to a clock returns
a clock with seconds and fractional seconds when needed. Use timestamps
to cross midnight or change zones. `time.format-duration` accepts fractional
nanoseconds for display, rounding ties away from zero.
Durations use Go units from ns through h. Differences beyond the Go
duration range (about 292 years) fail. The helpers `time.hours`, `time.minutes`,
`time.seconds`, `time.milliseconds` and `time.microseconds` convert int64
nanoseconds to fractional units as floats. Keep integer nanoseconds for
exact calculations. Use `div` for whole units.

```lisp
(define elapsed (+ (time.duration "1h") (time.duration "30m")))
(time.format-duration elapsed)         ; "1h30m0s"
(time.hours elapsed)                   ; 1.5
(div elapsed (time.duration "1m"))     ; 90
```

### Calendar time

```lisp
(time.add-date "2024-02-28" 0 0 1)  ; "2024-02-29"
(time.add-date "2024-01-31" 0 1 0)  ; "2024-03-02"
```

`time.weekday` returns an English name such as "Thursday" for a date
or timestamp, optionally projected into a supplied zone.

`time.add-date` applies signed years, months and days using Go's AddDate.
Date-only strings yield date-only strings. Timestamp inputs yield times.
February 31 normalizes into March. Component limits are 10,000 years,
120,000 months and 3,660,000 days. `time.days-between start end` counts
calendar days from start to end, ignoring time of day.

### Zones

UTC is built in. Hosts can set `Config.DefaultTimeLocation` and expose
additional names through `Config.TimeZones`. Mazaa never selects the
machine's local zone implicitly.

With a default location, write local timestamps like `2027-05-12T09:00:00`.
For example, in America/Los_Angeles this resolves to `2027-05-12T09:00:00-07:00`.
A numeric offset or Z fixes the instant. Mazaa displays that instant in the
configured location and uses its daylight saving rules for calendar math.
Without a default, include an offset or Z. Explicit offsets then stay intact.
Plain dates and clocks retain their written values.

Local timestamps in a skipped or repeated hour fail. Include the UTC offset
to identify the instant. Calendar shifts into such hours follow Go's AddDate
rules. A final zone argument overrides the default for that operation.
Native times retain their location. JSON preserves only the offset.

With New York registered as "NY", adding a day preserves local noon
across the spring transition.

```lisp
(define noon (time.parse "2025-03-08 12:00" "2006-01-02 15:04" "NY"))
(time.add-date noon 0 0 1)                ; "2025-03-09T12:00:00-04:00"
(time.add noon (time.duration "24h"))     ; "2025-03-09T13:00:00-04:00"
```

## Collections and effects

Collections are immutable. `(list a b)` builds `[a b]`. Pass `list` to
`map` to wrap each element in a singleton list. Indexes are zero-based. Missing fields and
out-of-range reads return nil. Invalid key types fail. List updates require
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
