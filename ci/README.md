# Manual CI proposal — inactive

No workflow is installed, dispatched or authorized. `validation.yml.inactive` is a proposal outside `.github/workflows`. Before activation, obtain explicit owner approval of visibility, budget, runner/Go version, artifact handling and exact reviewed action commit SHAs; placeholders intentionally prevent activation as-is. Hosted runners can download tools and consume minutes. Never run untrusted PR code with credentials; no PR/push/schedule trigger, no secrets, no writes, no publication, no deployment. Use a vetted commit on a protected experimental branch after an audit of the public payload.

| Job | Proposed runner | Required evidence |
|---|---|---|
| Linux | ubuntu-24.04 | exact Go, Git, test JSONL, native Git fixtures, race, vet, build |
| Windows | windows-2025 | exact Go, Git, native portable contract tests, vet, build; Linux Git lab SKIP until Windows adapter exists |
| Both (later) | same matrix | sealed modernc driver probe, SQLite crash/concurrency and platform-specific worktree tests; separate acceptance gate |

Windows Server hosted test results are not proof of Windows 11 behavior, SmartScreen, GCM, reparse paths, installer, named-pipe ACL or process containment. Current Go code is a stdlib-only prototype; SQLite isn't linked. The proposal explicitly marks this. If the maintained dependency graph changes, modify CI to provision only a verified offline pack/vendor closure and enforce readonly sums; do not use blanket `go get`/floating dependencies. Setup action can fetch Go over network only after budget/network authorization. Artifact logs are synthetic, bounded and reviewed before upload; retention 7 days. No external runtime or publication. Real workflow syntax and action pins must be checked on a connected authorized environment; no CI validation claims today.
