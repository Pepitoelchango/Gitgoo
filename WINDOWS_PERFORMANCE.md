# Windows 11 x64: engineering and performance gates (EXP04)

Platform priority: Windows 11 x64, normal user, NTFS first. Linux is the disposable regression laboratory, not the release target. No production enrollment, service, scheduler, named pipe, or watcher has been activated.

## Implemented experiment

- `internal/guardian` is a single-owner deterministic schedule for read-only observations. No workers, channels, per-event allocations, timers, polling, filesystem reads, or Git subprocesses inside the state machine. It retains one pending burst per project, preserves arrivals during a probe, suppresses duplicate in-flight probes, limits deferral, and backs off failures. Startup, periodic audit, lost events and retries require full observation. A caller must own the schedule, supply monotonic time, and preserve uncertainty; this component grants no mutation or publication permission.
- Candidate lab policy: settle 2 s, max event deferral 30 s, idle audit 5 min, observation retry 2 s to 60 s. A max deferral only permits a read-only probe, not a claim of stable files. Values are experiment defaults, subject to native measurements and user policy. Do not retry uncertain writes through this scheduler.
- One `git rev-parse` call reads common directory and index path in a fixed synthetic fixture, replacing two calls. Strict parsing, malformed output rejection and real Unicode/space path comparison. This is a path observation, not physical identity or atomicity. Linux-only mutable lab stays disabled on Windows.
- Benchmarks: Local benchmark median: 2.599 ms separate vs 1.078 ms batched; notification scheduling 0 allocations per event. Raw laboratory evidence is not included in the public source snapshot. Measure on target hardware before claiming desktop performance. CPU nanoseconds for pure scheduling do not include filesystem I/O or Git.

## Windows integration design and acceptance (not implemented)

1. One event-driven coordinator, bounded work queue and concurrency; defer work while a repository is busy. Use the maintained Windows watcher implementation after dependency verification. Microsoft documents loss of buffered change notifications; overflow/zero-byte or enumeration error triggers full reconciliation, not silent omission. Watcher silence never authorizes writes. Measure idle wakes/CPU/RSS/disk reads and event storms for 1/10/50 disposable projects. No full-tree scan on each event. Bound logs, retention, output and queues. Profile before adding caches, and invalidate caches on changed identities or uncertain observations.
2. Resolve approved absolute Git for Windows/MinGit executable, constrain environment, avoid cmd.exe/PowerShell wrappers and inherited unsafe configuration. Preserve required Windows environment and explicitly handle CRLF, Unicode, long paths, case-insensitive aliases, locked files and sharing violations. Compare native Git process counts, median/p95 latency, and bytes read; prefer bounded batched stable Git output where it preserves validation. Do not use filesystem path string equality as a security boundary; validate handle-based file identity and reparse points; block unproven scopes.
3. Use approved Windows Job Object containment for subprocess trees; prove assignment, child cleanup, timeout, process death and subsequent reconciliation. A timed-out external write stays uncertain. Avoid administrator rights, AV exclusions and security-policy changes.
4. Use bounded, overlapped named-pipe I/O, explicit DACL/logon SID, reject remote clients and separate read-only from mutating permissions. No busy polling. Test spoofed/foreign sessions and broken connections before integration. A same-user process with direct storage access remains outside a cooperative lock's protection.
5. Wails desktop is a client; closing it must not destroy the engine's state or start another writer. Native test cold/warm startup, idle CPU/RSS, UI latency, suspend/resume, process exit, shutdown and restart, disk-full and power-loss simulation. No measurements from this Linux lab count as Windows-native acceptance. Use current supported Windows Git/Go, verify credentials and WebView2 separately; do not ship old experimental toolchain binaries.

Official references reviewed 2026-12-05:
- https://learn.microsoft.com/windows/win32/api/winbase/nf-winbase-readdirectorychangesw
- https://learn.microsoft.com/en-us/windows/win32/procthread/job-objects
- https://learn.microsoft.com/en-us/windows/win32/ipc/named-pipe-security-and-access-rights
- https://learn.microsoft.com/en-us/windows/win32/api/namedpipeapi/nf-namedpipeapi-createnamedpipew

Final hardening: `Begin` issues a nonzero instance-local claim generation. `Complete` rejects stale/duplicate generations before changing the schedule. This is a coordinator invariant, not durable ownership or an authentication token. A replaced schedule must discard callbacks from its old instance.

EXP05: in a Linux microbenchmark of the in-memory reservation status method, three runs measured 60.08–61.82 ns/op, zero allocations. No Git process, JSON encoding, IPC, database or filesystem I/O was included. Native Windows performance remains unmeasured. The model keeps ownership during uncertain operations and never evicts operation IDs automatically. The bounded read-only JSON contract has no transport or authentication.
