# Performance benchmarks

These historical measurements used Mazaa v0.1 with Go 1.24.4 on linux/amd64, AMD EPYC 9V74, GOMAXPROCS=3.
Use these numbers to choose experiments. Timings vary by machine and load.
CI has no timing thresholds.

```sh
go test -run '^$' -bench . -benchmem -benchtime=200ms .
```

Session measurements include parsing and the host boundary. The cached
import reuses a session. The cold import includes opening and closing one.
Parse measures a fresh evaluator reading the analysis example. The library
benchmarks evaluate pre-parsed expressions with 1,000-item inputs and exclude
copying the result to Go. The mz variants of sum and pluck are reference
implementations for comparison. Both shipped operations use Go.

| Benchmark | ns/op | bytes/op | allocs/op |
| --- | ---: | ---: | ---: |
| StandardLibrary/sum/go | 5906 | 120 | 3 |
| StandardLibrary/sum/mz | 114888 | 40432 | 1984 |
| StandardLibrary/pluck/go | 25467 | 16536 | 4 |
| StandardLibrary/pluck/mz | 648450 | 521338 | 6015 |
| StandardLibrary/first/mz | 1049 | 600 | 7 |
| StandardLibrary/last/mz | 1297 | 856 | 13 |
| StandardLibrary/mean/mz | 7909 | 1000 | 17 |
| StandardLibrary/append/mz | 7860 | 17064 | 11 |
| Parse | 18489 | 17440 | 270 |
| Session/create | 158.0 | 200 | 4 |
| Session/lookup | 737.6 | 435 | 8 |
| Session/field | 623.1 | 480 | 8 |
| Session/integer | 2305 | 1416 | 24 |
| Session/call | 1764 | 1437 | 23 |
| Session/closure | 1810 | 1428 | 23 |
| Session/tail100 | 113595 | 74116 | 917 |
| Session/host | 1621 | 1064 | 22 |
| Session/catch | 4443 | 3110 | 50 |
| Session/importCached | 1132 | 800 | 15 |
| Session/importCold | 3133 | 2576 | 36 |
