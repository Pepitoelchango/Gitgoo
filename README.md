# GitAutoSync - Go Edition

Orion Software | 0.0.7-exp | Experimental source | Production HOLD

GitAutoSync is an independent Windows-first experiment for safe Git custody, recovery, synchronization and agent interoperability. This is not an installable or production-ready application. No external repositories or remote credentials are accepted by the CLI. No real synchronization, daemon, installer, UI, SQLite driver or Windows-native Git adapter exists yet.

## Current experimental evidence

- Private checkpoint and separate staged/worktree capture, isolated restoration, compare-and-swap, and local-only two-clone synchronization and crash-recovery fixtures on Linux.
- Portable Guardian observation scheduling: event coalescing, watcher-loss handling, bounded backoff, duplicate and stale-completion rejection. No active filesystem watcher or automatic Git writes.
- Batched Git path query: two subprocesses reduced to one in a synthetic Linux fixture; Unicode and spaces tested. Native Windows measurements pending.
- 50 Go tests and 203 subtests passed on Linux (253 total). Race detection passed on the three changed packages; Linux and Windows-target vet passed. Windows x64 CLI and test binaries cross-compiled. Windows-native execution is unverified.
- Bounded in-memory repository reservations, replay and stale-owner rejection, linked-worktree contention and timeout quarantine. A read-only JSON status contract with a caller-adapter scope; no transport or authentication.
- Independent SQLite reservation schema experiment: seven tests using installed Python SQLite, including concurrent connections and controlled process death. This is not a Go database driver, durable Go coordinator or production migration.

## Reproduce locally

Experimental test toolchain: Go 1.23.2 and Git 2.47.3, Linux amd64. Maintained release toolchain candidates: Go 1.27.4 and modernc.org/sqlite v1.64.0, not yet installed or fully adjudicated. No external Go modules are required by this source snapshot.

```
go test -count=1 ./...
go test -race -count=1 ./...
go vet ./...
go build ./cmd/gitautosync
python3 storage/test_schema.py
python3 storage/test_reservations.py
python3 storage/test_checkpoints.py
```

The Git lab is deliberately disabled on Windows; the read-only identity lab is a separate Windows experiment, compiled but not run natively. the portable logic can be compiled for Windows x64. Do not install or distribute these experimental binaries. See WINDOWS_PERFORMANCE.md for native acceptance gates. The CI proposal is inactive and no workflows are enabled. The SQL fixture is not a SQLite binding. Source code is published for development; no open-source redistribution license is granted by this snapshot pending a license decision.

This is a reviewed public source snapshot; private integration documentation, local history, logs, internal upstream artifacts, credentials and binaries are excluded.

## EXP06 and EXP07 additions

- Windows path validation and read-only directory identity probe; bounded read-only message framing; normalized single-receipt fixture gate. No production authentication or AutoDev contract compatibility is claimed.
- Single-instance checkpoint coordinator: intent before effect, exact observation before confirmation, no blind retries, and read-only recovery. Actual Git tested with a test-only volatile reservation store.
- Driver-independent database/sql adapter source and transactional v3 schema: atomic reservation+intent, immutable observation+release, exact ticket identity and bounded pending inventory. Nine SQL tests passed independently via Python SQLite 3.46.1, including six transaction-boundary process kills and two combined Git/SQLite process kills. No Go SQLite driver linked or tested. No live daemon, native writer containment, verified migration runner, GUI or installer exists.
