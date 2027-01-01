# Development

Run `go test -run TestConformance .` for the [language suite](../tests/).
Each file runs as a standalone program with a fresh memory workspace and
must finish with a passing assertion.

[CI](../.github/workflows/ci.yml) checks pull requests and pushes to main on
Go 1.25 and stable. It builds the CLI with CGO disabled, runs tests with
coverage and runs vet. Formatting uses Go 1.25 to keep the style consistent
across releases. Stable also checks races and runs the parser fuzzer.
When adding a program to `examples/`, add its expected result to
`examples_test.go`. Each program runs in a fresh session.

```sh
gofmt -l .
CGO_ENABLED=0 go build ./cmd/mz
go test -cover ./...
go vet ./...
go test -race ./...
go test -run '^$' -bench . -benchmem
go test -fuzz=FuzzParse -fuzztime=10s
```
