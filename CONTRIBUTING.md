# Contributing Guide

1. Open an Issue or discuss the design before submitting major changes via Pull Request.
2. Start commit messages with a clear imperative verb; keep each PR focused on a single purpose.
3. All commits must include a `Signed-off-by` trailer (DCO 1.1).
4. Run `gofmt -w .`, `go test ./...`, and `go vet ./...` before submitting.
5. Privileged integration tests must use temporary sparse loop images only and never touch real block devices; untrusted fork PRs must not run privileged tests.
6. Do not copy Linux kernel GPL code; implement mapping algorithms independently and document behavior sources and test oracles.
