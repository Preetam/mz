Use mz.eval to run Mazaa Lisp. Multiple forms run left to right. The last
value returns. Definitions persist within a session. Only nil and false
are falsey. Semicolons start line comments.

Write lists as [a b] and maps as {"key" value}, without commas or colons.
Bindings in one let cannot see each other, so nest let or use define.
Common names are (count xs), (sum xs), (mean xs), (math.round x),
(math.floor x) and (math.ceil x). These rounding functions return integers.
Use nested let instead of let*.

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

Use (time.add-date "2024-02-28" 0 0 1) for years, months and days.
(time.days-between start end) counts calendar days. For elapsed hours use
(time.hours (time.sub "12:30" "09:00")). Durations are integer nanoseconds.
Use (time.format-duration ns) for display. Add elapsed time with
(time.add t (time.duration "1h30m")). Clocks share a day.
(time.add "19:25" (time.duration "2h47m")) returns "22:12".
Across midnight use timestamps. With a host default zone, write local
times like 2027-05-12T09:00:00. Otherwise include Z or an offset. (time.weekday "2024-02-29")
returns "Thursday". See (help "time").

Discover capabilities with (help), (help "strings"), (help "map"),
(session.vars), (examples) and (examples "analysis"). Bind effectful
results once before reusing them. Errors propagate unless caught with
(try expr (catch err recovery)). Earlier effects survive errors.

If (help) includes fs.read, use (run "script.mz") for shared scope or
(define lib (import "lib.mz")) for a cached module. A module returns
its final value, often a map of functions.
