# Offline preparation — candidate toolchain only

Status: proposed producer flow; directory seal/verify tested on synthetic bytes. Real Go and SQLite payload NOT acquired, no network used. Do not distribute private source or install tools globally. No bypass of DNS, TLS, OS restrictions or checksum checks. Go 1.27.4 and modernc.org/sqlite v1.64.0 remain candidates, not adjudicated for release.

## 1. Prepare in a separately authorized connected environment

- Use official https://go.dev/dl/ release metadata for exact linux-amd64 and windows-amd64 archives. Capture SHA-256 from the official release metadata, independently compare bytes, record source URL and version. Review provenance, license and current advisories; no download from an untrusted mirror. Keep archives unmodified.
- Use the authenticated official toolchain in a disposable staging environment, without administrator rights. Set GOTOOLCHAIN=local, GOWORK=off and a fresh GOMODCACHE. Reject replacements and local paths. Copy the two `.in` probe templates as `go.mod` and `main.go` to a new probe module directory (do not change Gitgoo's go.mod). With explicitly approved network access, use the public Go proxy and checksum database (`GOPROXY=https://proxy.golang.org`, `GOSUMDB=sum.golang.org`, no direct fallback; clear private/exclusion overrides). Never use personal credentials. Execute `go mod tidy`, `go mod download -json all`, `go list -m -json all`, `go mod verify`. Review every selected version and sums, transitive license notices and vulnerability results. Fail on toolchain mismatch, missing checksums, unresolved advisory/license or replacements; do not guess a version.
- Capture the full selected module proxy closure from the fresh cache's `cache/download` directory: `.info`, `.mod`, `.zip` for every dependency required by Linux/Windows, including platform-only modules. Use a fresh temporary cache to prove each target resolves with only those files. Include the final `go.mod`, `go.sum`, module inventory, the probe source and provenance. Record official toolchain digests separately from the manifest. No fabricated go.sum; the candidate `.in` is only a starting point. If tidy changes Go or driver version, block and adjudicate instead of accepting drift.
- Stage the following directory (no symlinks, junctions, or hardlinks):

```
pack/
  payload/go/go1.27.4.linux-amd64.tar.gz
  payload/go/go1.27.4.windows-amd64.zip
  payload/probe/go.mod
  payload/probe/go.sum
  payload/probe/main.go
  payload/modules.json
  payload/provenance.json
  payload/licenses/...
  payload/proxy/<module>/@v/<version>.{info,mod,zip}
```

`provenance.json` should identify the producer, toolchain official digests and sources, module checksum verification, dependency graph digest, advisory/ license review and tested OS targets. Record actual evidence, not a self-asserted success flag. Review before packaging. `python3 seal_pack.py <staging>` writes `manifest.json` exclusively and reports its SHA-256. Transfer the trusted digest separately through an authenticated channel; a hash delivered only inside the same archive is not a trust anchor. The manifest is deterministic for the same bytes. This verifier checks integrity and inventory, not official provenance, module closure or license compliance; those are separate gates. The operator need not be the owner.

## 2. Consume without network

- Use the existing secure archive ingestion/extraction facility into an exclusive staging directory, never blindly extract arbitrary archives. Preserve OS download markers. Verify `python3 verify_pack.py <staging> --trusted-manifest-sha256 <trusted digest>`. This reads only; no installation or code execution. No protection against concurrent hostile replacement: use a sealed, access-controlled staging area and reverify just before use. Do not treat successful verification as authorization to execute arbitrary bytes.
- Compare archive bytes with the separately recorded official SHA-256. After review, unpack the approved Go archive into a new private tools directory (do not overwrite a toolchain), select its absolute `go` path and check `go version`/`go env GOROOT` and target. No global PATH changes. Validate actual Go version exactly 1.27.4.
- Copy sealed probe sources into a disposable writable module directory and retain original file hashes. Use a fresh cache, `GOTOOLCHAIN=local`, `GOWORK=off`, `GOPROXY=file://<absolute URI of verified payload/proxy>` (generate URI via pathlib.Path.as_uri, no fallback), `GONOPROXY=none`, `GONOSUMDB=none`, `GOPRIVATE=`, `GOVCS=*:off`, `CGO_ENABLED=0`. `GOSUMDB=off` is allowed ONLY in this sealed offline phase: trust the already authenticated and frozen go.sum from step 1; never skip checksum comparison during connected preparation. No DNS workaround or external service. Set `GOFLAGS=-mod=readonly` for builds. Check `go mod download -json all`, `go mod verify`, `go list -m -json all` against the selected module graph; check go.mod/go.sum bytes unchanged. A missing module or sum is a hard failure, never add a fallback. Build and run the probe on each native OS, record toolchain, executable hashes, SQLite source ID and journal mode. The `.in` probe currently has syntax formatted only, no build/run evidence.
- For Gitgoo integration after successful probe: copy the adjudicated graph into the project's own reviewed go.mod/go.sum, repeat exact closure verification with its actual imports, run transactional migration, reopen, concurrency and abrupt-crash tests using database/sql. Keep WAL disabled until exact embedded SQLite correction and tests are established. Wails and frontend need a separate reviewed lock and offline package process; do not assume this Go bundle covers them.

No packaging, network, CI activation or tool installation was performed for real artifacts in this increment. No independent proof of actual candidate compatibility yet.
