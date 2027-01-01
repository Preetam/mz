Mazaa evaluates Lisp forms in order and returns the last value.
Definitions persist within a session. Only nil and false are falsey.
Semicolons start line comments.

Write lists as [a b] and maps as {"key" value}, without commas or colons.
Bindings in one let cannot see each other, so nest let or use define.
Common names are (count xs), (sum xs), (mean xs), (math.round x),
(math.floor x) and (math.ceil x). These rounding functions return integers.

```lisp
(define rows [{"name" "A" "score" 42} {"name" "B" "score" 81}])
(-> rows
    (filter (lambda (x) (> x.score 50)))
    (sort-by "score" "desc")
    (pluck "name"))
; ["B"]
```

Calls take data first. Each pipeline stage inserts the prior result first.
Collections are immutable. Use (get row "key") or row.key. List indexes
start at zero. Use (if test yes no) and (let ((x expr)) body).

(time.add-date "2024-02-28" 0 0 1) adds one day. Arguments are years,
months, days. (time.days-between start end) counts calendar days.
(time.weekday "2024-02-29") returns "Thursday". Durations are nanoseconds.
(time.hours (time.sub "12:30" "09:00")) returns 3.5.
(time.add "19:25" (time.duration "2h47m")) returns "22:12".
Across midnight use timestamps. Include Z or an offset unless the host
sets a default zone. Use IANA zone names like Asia/Tokyo. See (help "time").

Discover capabilities with (help), (help "strings"), (help "map"),
(session.vars), (examples) and (examples "analysis"). Bind effectful
results once before reusing them. Errors propagate unless caught with
(try expr (catch err recovery)). Earlier effects survive errors.

Use (cond (test result) (test result) (true fallback)) for multiple branches.
See (examples "settings") for matching file errors with errors.is.
Check (help "fs") for file access. Stream big files with (csv.reduce path f initial)
or (fs.reduce-lines path f initial). f takes accumulator and row or line.
CSV rows include the header and contain strings. See (examples "workspace").
Use (fs.search path text) for line numbers and (fs.replace path old new)
for literal edits. Save reusable code with fs.write when permitted.

If (help) includes fs.read, use (run "script.mz") for shared scope or
(define lib (import "lib.mz")) for a cached module. A module returns
its final value, often a map of functions.
