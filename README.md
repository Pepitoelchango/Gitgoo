# GitAutoSync - Go Edition

Orion Software | 0.0.4-exp | Experimental source | Production HOLD

GitAutoSync is an independent Windows-first experiment for safe Git custody, recovery, synchronization and agent interoperability. This is not an installable or production-ready application. No external repositories or remote credentials are accepted by the CLI. No real synchronization, daemon, installer, UI, SQLite driver or Windows-native Git adapter exists yet.

## Current experimental evidence

- Private checkpoint and separate staged/worktree capture, isolated restoration, compare-and-swap, and local-only two-clone synchronization and crash-recovery fixtures on Linux.
- Portable Guardian observation scheduling: event coalescing, watcher-loss handling, bounded backoff, duplicate and stale-completion rejection. No active filesystem watcher or automatic Git writes.
- Batched Git path query: two subprocesses reduced to one in a synthetic Linux fixture; Unicode and spaces tested. Native Windows measurements pending.
- 30 Go tests and 96 subtests passed on Linux (126 total), including the final affected-package rerun. Race detection and vet passed; Windows x64 binaries cross-compiled. Windows-native execution is unverified.

## Reproduce locally

Experimental test toolchain: Go 1.23.2 and Git 2.47.3, Linux amd64. Maintained release toolchain candidates: Go 1.27.4 and modernc.org/sqlite v1.64.0, not yet installed or fully adjudicated. No external Go modules are required by this source snapshot.

```
go test -count=1 ./...
go test -race -count=1 ./...
go vet ./...
go build ./cmd/gitautosync
```

The Git lab is deliberately disabled on Windows; the portable logic can be compiled for Windows x64. Do not install or distribute these experimental binaries. See WINDOWS_PERFORMANCE.md for native acceptance gates. The CI proposal is inactive and no workflows are enabled. The SQL fixture is not a SQLite binding. Source code is published for development; no open-source redistribution license is granted by this snapshot pending a license decision.

This is a reviewed public source snapshot; private integration documentation, local history, logs, internal upstream artifacts, credentials and binaries are excluded.
