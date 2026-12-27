# Contributing

`unburn` uses only the Go standard library (zero external dependencies) and makes zero network calls.

Before opening a pull request:

```bash
go vet ./...
go test -race ./...
go build -o unburn ./cmd/unburn
./unburn selftest
```

Add a deterministic offline test case in `cmd/unburn/main.go` or the corresponding `*_test.go` file for any new transcript format or rule.
