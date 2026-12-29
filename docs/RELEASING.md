# Releasing PicoLSP

**Status:** Active (Phase 8)
**Target PICO-8 version:** 0.2.7
**Related docs:** [ROADMAP.md](ROADMAP.md), [PHASE_8.md](specs/PHASE_8.md),
[CONTRIBUTING.md](../CONTRIBUTING.md), [SECURITY.md](../SECURITY.md),
[BACKLOG.md](BACKLOG.md)

PicoLSP is a hobby side project with best-effort support: no guaranteed
timelines, response SLAs, or automatic releases. Supported versions are the
current released server/plugins and the latest stable PICO-8 release.

## 1. Versioning, tags, and pre-releases

- **Independent SemVer components:** server, Neovim plugin, and VS Code
  extension each have their own release version and tag. Versions stay in
  `v0.x` until the maintainer **manually** declares the project stable enough
  for `v1.0.0`; there is no automatic or time-based 1.0 trigger. Phases are not
  an automatic gate.
- **Pre-1.0 SemVer:** minor releases may include breaking changes (documented
  in the changelog/release notes); patches are fixes only. Breaking changes
  include CLI/config key/schema changes, diagnostic-code renames, and
  LSP/protocol-visible behavior changes (budget protocol bumps follow
  `docs/PROTOCOL.md`).
- **Tags:** server `v<X.Y.Z>` (root Go-module-compatible so
  `go install github.com/asimmons91/picolsp/cmd/picolsp@v<X.Y.Z>` works) in
  this repository. The standalone editor plugins live in
  `asimmons91/picolsp.nvim` and `asimmons91/picolsp-vscode` and use `v<X.Y.Z>`
  tags in their repositories. SemVer pre-release suffixes (`-alpha.N`,
  `-rc.N`) are allowed and produce GitHub Releases marked `prerelease: true`.
  **Tags are immutable once published:** never retag or move a released tag;
  fix forward with a new patch/pre-release.
- **Each tag creates one GitHub Release** with component-specific assets and
  notes (targeted PICO-8 version, compatibility/upgrade notes, verification
  instructions, checksum summary). Old server releases remain available.
- **Version strings in code:** `internal/version.Version` is the server SemVer
  without a leading `v` (default `dev`, overridden at build time with
  `-ldflags "-X github.com/asimmons91/picolsp/internal/version.Version=<ver>"`).
  `internal/version.PICO8Version` / `SUPPORTED_PICO8` is the single source of
  truth for the supported PICO-8 version (currently `0.2.7`), surfaced in
  `picolsp version --json` (`pico8Version`), `serverInfo`, release notes, and
  docs. `picolsp version`/`--version` keeps human output
  `picolsp <serverVersion> (PICO-8 <pico8Version>)`; `version --json` schema
  v1 reports `schemaVersion`, `serverVersion`, `pico8Version`, and
  `budgetProtocolVersions`.

## 2. Release artifacts, integrity, and distribution

### 2.1 Server release assets (tag `v<X.Y.Z>`)

Built by GoReleaser (`.goreleaser.yaml`) with `CGO_ENABLED=0`, `-trimpath`, and
`-s -w` for all six targets:

- `picolsp_<version>_<goos>_<goarch>.tar.gz` for `linux|darwin`,
  `picolsp_<version>_<goos>_<goarch>.zip` for `windows`
  (`goarch` = `amd64|arm64`). Archive root contains `picolsp`
  (`picolsp.exe` on Windows), `LICENSE`, and `README.md`.
- `checksums.txt`: `<64-hex-sha256>  <asset-filename>` lines for every archive
  and the SBOM; mandatory, and plugin downloaders verify against it.
- `picolsp_<version>_sbom.cdx.json`: CycloneDX JSON SBOM generated with Syft
  (Go modules/toolchain and repository component metadata).
- `checksums.txt.sigstore.json`: keyless Sigstore/cosign signature bundle for
  `checksums.txt` (GitHub Actions OIDC; optional for plugin operation).

**Verification:**

```sh
sha256sum -c checksums.txt
cosign verify-blob \
  --bundle checksums.txt.sigstore.json \
  --certificate-identity-regexp '^https://github\.com/asimmons91/picolsp/\.github/workflows/release\.yml@refs/tags/v' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  checksums.txt
```

Inspect the SBOM with any CycloneDX viewer or `jq . picolsp_*_sbom.cdx.json`.
No custom updater/TUF/reproducible-build infrastructure is used.

### 2.2 Plugin release assets

- **VS Code (`asimmons91/picolsp-vscode`, tag `v<X.Y.Z>`):** separate
  repository with its own CI, release workflow, and GitHub Release notes; six
  VSIXs `picolsp-<version>-<target>.vsix` (`win32-x64`, `win32-arm64`,
  `linux-x64`, `linux-arm64`, `darwin-x64`, `darwin-arm64`) plus
  `checksums.txt` for the VSIXs, attached to the GitHub Release. Each VSIX
  bundles the matching static server baseline binary from
  `PINNED_SERVER_VERSION`, downloaded and checksum-verified from the
  `asimmons91/picolsp` server release during packaging. With the default
  `picolsp.serverUpdatePolicy = "patch"`, the extension also discovers,
  verifies, and caches the latest stable compatible server series patch
  (`COMPATIBLE_SERVER_SERIES`, for example `0.6.x`) under extension global
  storage via the public GitHub Releases API, retaining the bundled baseline
  as offline/fallback (`"bundled"` disables runtime checks/downloads;
  `picolsp.binaryPath` stays an exact override). Server feature/minor/major
  releases require a new plugin release updating the compatible series.
  Marketplace/Open VSX publishing is intentionally not configured in the
  workflow (maintainer decision); users install the VSIX manually, or set
  `picolsp.binaryPath` on unsupported platforms. If publishing is added
  later, tokens must be maintainer-managed repository secrets and never
  committed. The monorepo `editors/vscode/` directory contains only a
  redirect README.
- **Neovim (`asimmons91/picolsp.nvim`, tag `v<X.Y.Z>`):** separate repository
  with its own GitHub Release notes; `COMPATIBLE_SERVER_SERIES` and
  `MIN_SERVER_VERSION` declare the compatible server series/floor, with
  `PINNED_SERVER_VERSION` as baseline/fallback. Default
  `server_version = "latest-patch"` resolves and verifies the latest stable
  same-series server patch via GitHub Releases API (24h metadata cache;
  exact SemVer pin and `auto_download = false` opt-out are supported); a
  bounded background startup check downloads newer patches for next-restart
  activation and `:PicoLSPUpdate` resolves/installs/restarts immediately.
  Plugin updates come from plugin manager updates; there is no plugin
  self-update or persistent background loop. Server feature/minor/major
  releases require a new plugin release updating the series. The monorepo
  `editors/neovim/` directory contains only a redirect README.

### 2.3 Distribution channels

Owned channels: GitHub Releases (static server binaries, VSIX assets, source
tags). `go install github.com/asimmons91/picolsp/cmd/picolsp@v<X.Y.Z>` is a
bonus channel. Community packages (Homebrew, Mason, AUR, Nix, etc.) are
welcome if they point at release artifacts/checksums; PicoLSP does not own
those packages. No external wiki, hosted docs site, or marketplace publishing
is required for the current release process.

## 3. Release process checklist

1. **Preconditions:** CI green on `main`; required checks passing; changelog
   updated; protocol/schema compatibility reviewed; PICO-8 update checklist
   completed if the targeted PICO-8 version changed. Server patch releases
   do not require plugin version/pin bumps when the current plugin release
   already declares the compatible series (`COMPATIBLE_SERVER_SERIES`); server
   feature/minor/major releases and protocol/min compatibility changes do
   require plugin releases updating the series, `MIN_SERVER_VERSION`, and
   baseline/bundled `PINNED_SERVER_VERSION` as applicable.
2. **Version bump:** update `CHANGELOG.md` and `MIN_SERVER_VERSION` as
   applicable (server source default stays `dev`; release version comes from
   the tag and build `-ldflags`). Commit and merge the bump on `main`. Neovim
   and VS Code plugin versions/changelogs/pinned constants are bumped in the
   standalone `asimmons91/picolsp.nvim` and `asimmons91/picolsp-vscode`
   repositories only when plugin code, the compatible server series, minimum
   compatibility, or bundled baseline changes; after the one-time Phase 13
   bootstrap release (`0.6.1`), compatible same-series server patches are
   selected automatically without new plugin releases.
3. **Tag and push:** create the tag on the verified commit:
   `git tag v<X.Y.Z>` in this repository, then push the tag. When cutting
   plugin releases too, release server `v*` before plugin tags (`v*` in both
   standalone editor plugin repositories) that bundle/download that server
   release. Never move a published tag.
4. **Automated release (`.github/workflows/release.yml`):**
   - server tag: run `mise run check` + lint, then `goreleaser release --clean`
     builds all six archives, `checksums.txt`, SBOM, and keyless cosign bundle
     via GitHub OIDC and creates the GitHub Release with notes/checksums/
     verification instructions;
   - editor plugin tags (`v*`) are released from the standalone
     `asimmons91/picolsp.nvim` and `asimmons91/picolsp-vscode` repositories'
     own workflows.
5. **Post-release verification (required and recorded):** download release
   assets from the release; run `sha256sum -c checksums.txt` and optional
   cosign verification; run `picolsp version --json` on supported hosts
   (Linux plus another OS when available); verify clean-environment installs
   (manual unpack + run, `go install ...@v<X.Y.Z>`, standalone Neovim plugin
   from tag with default verified download and local PATH, standalone VS Code
   VSIX install with bundled binary and `binaryPath` override); for server
   patch releases verify compatible-series auto-resolution/download/fallback
   and feature/minor/major exclusion against the current plugin releases or
   fixture tests; spot-check plugin/server version compatibility messages.
6. **Rollback/yank policy:** if a release is broken, do not retag. Publish a
   fixed patch release (or mark the GitHub Release pre-release/add yank notes);
   keep checksums/signatures intact and briefly document the incident in the
   new release notes.
7. **Dry run:** before/at first release and after pipeline changes, run
   `mise run release-dry-run` (local snapshot artifacts + clean unpack +
   cosign local-key smoke + local `go install`), run the standalone VS Code
   package/verify commands in `asimmons91/picolsp-vscode`, and record results
   below. The dry-run script passes the latest valid server tag to GoReleaser
   explicitly for snapshot builds. Actual tag/release/publish steps are
   triggered only by the maintainer.

## 4. CI, quality gates, benchmarks, and fuzzing

### 4.1 Required checks and workflows

- `.github/workflows/ci.yml` (`pull_request`, `push` main, `workflow_dispatch`;
  minimal `contents: read` default, `contents: write` only on the benchmark
  job for baseline updates; concurrency cancel-in-progress):
  - `fmt-vet`: `mise run fmt-check`, `mise run vet`, `mise run test-scripts`
    (`node --test scripts/benchmark-gate.test.mjs`), and LSP spike vet/race
    tests (`spikes/lsp-hello`).
  - `lint`: `mise run lint` (`.golangci.yml` minimal linters `govet`,
    `staticcheck`, `ineffassign`, `unused`, `errcheck` with documented
    exclusions, plus `actionlint` on workflows).
  - `test`: `ubuntu-latest` runs `mise run race` and build + CLI/
    `version --json` smoke + cart check. macOS and Windows test jobs are
    intentionally omitted to keep CI simple; `cross-build` still verifies all
    six release targets compile.
  - `cross-build`: `mise run cross` (`CGO_ENABLED=0` all six targets).
  - `benchmark`: manual `workflow_dispatch` only (not pull requests or
    `main` pushes) to avoid consuming CI minutes on every merge; runs
    `go test -run '^$' -bench . -benchmem -count=10 ./internal/...`, fetches
    `latest.txt` from the `benchmarks` branch, compares with `benchstat` and
    `scripts/benchmark-gate.mjs`, and uploads artifacts. A dispatch on `main`
    also updates the baseline (creating the orphan `benchmarks` branch on
    first run); if the branch does not exist yet, it warns and skips the gate
    until the baseline is seeded.
  - `fuzz-smoke`: only `main` pushes and `workflow_dispatch` (non-blocking on
    PRs), default 30s per target; crash artifacts uploaded on failure.
  - `govulncheck`: `mise run vuln` (`govulncheck ./...` pinned in `mise.toml`).
- `.github/workflows/schedule.yml` (weekly Monday and manual dispatch):
  scheduled fuzz-smoke (30s per target) and govulncheck, non-blocking for PRs.
- `.github/workflows/release.yml`: server tag-triggered release job described
  above (`contents: write`, `id-token: write` for keyless cosign). The
  standalone editor plugins have their own release workflows.
- `.github/dependabot.yml`: weekly updates for Go modules and GitHub Actions;
  no auto-merge. Standalone editor plugin dependency updates are managed in
  their repositories.
- Required status checks once branch protection is enabled: `fmt-vet`,
  `lint`, `test`, and `cross-build`. Benchmark tracking is manual
  (`workflow_dispatch`), not required for PRs or `main` pushes; dispatch it on
  `main` when refreshing the baseline or checking performance.

### 4.2 Lint policy

`.golangci.yml` enables only `govet`, `staticcheck`, `ineffassign`, `unused`,
and `errcheck` (v2 config). Exclusions are documented inline: unchecked
CLI/stdout `fmt.Print*` writes, cleanup `Close`/`filepath.WalkDir` errors, a
small set of pre-existing test/helper findings, style/quick-fix staticcheck
groups, and pre-existing unused baseline declarations. New files and changed
code remain checked; CI never auto-commits fixes.

### 4.3 Benchmark tracking and gate

- Tracked benchmarks include `BenchmarkLexMaxCart`, `BenchmarkParseMaxCart`,
  `BenchmarkCountTokensMaxCart`, `BenchmarkCountCharsMaxCart`,
  `BenchmarkCartParse`, `BenchmarkAssembleCart`, `BenchmarkAnalyzeMaxCart`,
  `BenchmarkTypeCheckMaxCart`, `BenchmarkCompletionMaxCart`,
  `BenchmarkHoverMaxCart`, `BenchmarkInlayHintsMaxCart`,
  `BenchmarkWorkspaceIndexLarge`, `BenchmarkReferencesLarge`,
  `BenchmarkRenamePlanLarge`, `BenchmarkWorkspaceSymbolsLarge`, plus
  formatting/semantic-token benchmarks on max-size carts.
- Baseline format: raw `go test -bench . -benchmem -count=10 ./internal/...`
  output stored as `latest.txt` at the root of the orphan `benchmarks` branch
  (with a short README), updated deliberately by a manual CI `benchmark`
  dispatch on `main`.
- Gate (`scripts/benchmark-gate.mjs`): fail on statistically significant
  (p ≤ 0.05) `sec/op` regression > 25%; 15–25% `sec/op` regressions are
  warnings; fail on significant `B/op` or `allocs/op` regression > 30%.
  Missing baseline warns/skips until seeded; non-significant large regressions
  are reported as warnings for manual review. `benchstat -ignore cpu` is used
  so baseline/current pair across GitHub runner CPU models; when the runner
  `cpu:` differs from the baseline, `sec/op` timing checks are skipped with a
  warning while `B/op`/`allocs/op` gates remain enforced. Manual benchmark
  dispatch artifacts contain current/baseline/comparison files.

### 4.4 Fuzz targets

`scripts/fuzz-smoke.sh [duration]` (or `FUZZTIME`) runs each target for a
fixed short budget (default `30s`): `FuzzLexer`, `FuzzParser`,
`FuzzCountTokens`, `FuzzCountChars`, `FuzzCartParse`, `FuzzAssembly`,
`FuzzLuaCATS`, seeded from `testdata/` fixtures. Crash artifacts under
`internal/**/testdata/fuzz/**` are uploaded by workflows on failure; no fuzz
target blocks PRs.

## 5. PICO-8 stable-release tracking and update checklist

Maintainer periodically checks the official manual/BBS/release notes when
convenient; users can report a new stable release via the `pico8_release` issue
template. No scraping/automation. Pre-release/beta PICO-8 builds are not
targeted or supported; they may be explored in issues/branches without
guarantees until upstream stable exists.

On a new stable release:

1. Open a tracking issue; record PICO-8 version/build/platform and changelog
   highlights.
2. Inspect manual/release notes for API, dialect/shorthand, token/character
   count rules, cart format/header version, include behavior, and editor/plugin
   target-version changes.
3. Run/patch probe fixtures for affected quirks (`API-*`, `CHAR-*`, `TOK-*`,
   `ID-*`, `NUM-*`, `SYN-*`, `INC-*`, `CART-*`, `META-*`); update
   `docs/specs/quirks.md`, `dialect.md`, `counting.md`, `cart-format.md`, and
   `types.md` as needed.
4. Update catalog definitions/manifest/coverage checklist and oracle fixtures
   (refresh `INFO` captures/provenance for the new PICO-8 version); bump
   `internal/version.PICO8Version` (and `SUPPORTED_PICO8` alias), catalog
   manifest `pico8Version`, and spec target-version headers.
5. Run full tests, cross-build, catalog/type suites, fresh oracle/parser
   corpora, fuzzing smoke, and benchmarks.
6. Release a new server version (patch/minor depending on impact) with release
   notes naming the new supported PICO-8 version; update plugin
   `MIN_SERVER_VERSION`/compatible series/pinned versions if the PICO-8
   support change requires a plugin release (compatible same-series server
   patches are otherwise auto-selected). Even releases with no
   API/dialect/limit change get a small release or verified-version note
   update so the supported version is explicit in `version --json` and docs.

**Update-checklist dry run (2026-12-23, current 0.2.7 state):**

- Checked `internal/version/version.go` (`PICO8Version`/`SUPPORTED_PICO8` =
  `0.2.7`), `internal/catalog/data/manifest.json` (`pico8Version: "0.2.7"`),
  `docs/specs/*.md` headers, `README.md`, plugin `config.lua`/`settings.ts`
  target constants (`0.2.7`), and `picolsp version --json`
  (`pico8Version: "0.2.7"`). No stable PICO-8 release newer than 0.2.7 is
  targeted; no probes/catalog/oracle updates were required. The dry-run
  walkthrough confirmed the checklist steps point at real files/commands;
  `mise run check` and the catalog/type suites passed.

## 6. Clean-environment verification and dry-run record

**Local release dry run (2026-12-23, Linux amd64, Go 1.27.5, GoReleaser
2.20.7, cosign 3.1.7, syft 1.58.0):**

- `mise run release-dry-run`:
  - `goreleaser check`: configuration valid (`.goreleaser.yaml`).
  - `goreleaser release --snapshot --clean --skip=publish,sign`: built all six
    target binaries/archives, `checksums.txt` (7 lines), and CycloneDX 1.7
    SBOM (`picolsp_<snapshot>_sbom.cdx.json`, including
    Go module components such as `github.com/go-json-experiment/json`).
  - `scripts/verify-release-assets.mjs`: every archive root contains
    `picolsp`/`picolsp.exe`, `LICENSE`, and `README.md`; checksums match;
    SBOM valid; host archive binary reports matching
    `picolsp <snapshot> (PICO-8 0.2.7)` and `version --json` schema v1 with
    budget protocol `[1]`.
  - Cosign local-key smoke: `cosign sign-blob --bundle` and `cosign verify-blob`
    passed for `dist/checksums.txt`; the GoReleaser `signs` pipeline was also
    validated separately with an ephemeral key and `COSIGN_PASSWORD=` (keyless
    GitHub OIDC signing is wired in `release.yml` and cannot be exercised
    locally without a tag/OIDC token).
  - Clean unpack: `sha256sum -c checksums.txt` and extracted host binary
    `version`/`version --json` passed.
  - Local `go install ./cmd/picolsp` into fresh `GOBIN`/`GOPATH`/`GOCACHE`
    produced a runnable binary reporting `picolsp dev (PICO-8 0.2.7)` (source
    default `dev`; tagged `go install ...@vX.Y.Z` is also a source build and
    reports `dev`, verified for `v0.4.0` below).
- Plugin/clean-install checks recorded in Phase 7 and re-run for this branch:
  Neovim 25 headless tests pass (including PATH/cmd/cache resolution, LazyVim
  filetype detection, and mocked verified download/checksum failures); VS Code
  17 unit tests, extension-host smoke (real server + older-server
  compatibility), and
  six-target VSIX packaging/verification pass; VSIX bundles are verified by
  `scripts/verify-packages.mjs` (archive inspection and host `version --json`).
  Clean-environment plugin checks also exercised: a snapshot server unpacked
  into a temp `PATH` was resolved by the Neovim plugin (`source == "path"`,
  `version --json` correct); a locally packaged `linux-x64` VSIX was
  installed with `code --install-extension --extensions-dir <temp>` and its
  bundled binary ran `version --json` reporting `0.4.0`; the VS Code
  extension-host smoke exercised `picolsp.binaryPath` override with real
  server/older-server versions. Marketplace/Open VSX publishing is
  intentionally not configured or exercised.
- `mise run check`, `mise run lint`, `mise run vuln`, `mise run cross`,
  `mise run test-scripts`, and `FUZZTIME=1s mise run fuzz-smoke` passed locally
  (CI defaults fuzz to 30s per target). Benchmark gate scripts are unit-tested;
  a manual CI `benchmark` dispatch on `main` auto-seeds the `benchmarks`
  branch on its first run and warns/skips comparison until it exists.

**Tag-triggered steps not exercised by the local dry run:** pushing tags,
creating GitHub Releases, keyless OIDC signing, downloading a published server
release for VSIX bundling, and plugin tag releases. Run the checklist above
for each publication.

**Initial release verification (2026-12-23, `v0.4.0`):**

- Published server `v0.4.0` (six archives, `checksums.txt`, CycloneDX SBOM,
  and keyless cosign bundle). The initial server workflow created the draft
  release and uploaded all assets, then failed on a duplicate
  `checksums.txt.sigstore.json` upload from `release.extra_files`; that entry
  was removed in PR #23, the verified draft was published unchanged, and
  future tags use the fixed configuration.
- Downloaded all server assets: `sha256sum -c checksums.txt` and keyless
  `cosign verify-blob` against `checksums.txt.sigstore.json` passed. The host
  `linux_amd64` archive binary reports `picolsp 0.4.0 (PICO-8 0.2.7)` and
  `version --json` schema v1 with budget protocol `[1]`.
- `go install github.com/asimmons91/picolsp/cmd/picolsp@v0.4.0` succeeded into
  fresh Go caches; as expected for an unstamped source build it reports `dev`.
- Published `vscode/v0.4.0` (six VSIXs plus `checksums.txt`). Downloaded and
  verified all VSIX checksums; the `linux-x64` VSIX bundled binary reports
  server `0.4.0` (`version --json`), and `code --install-extension` with a
  temporary `--extensions-dir` installed `asimmons91.picolsp@0.4.0` from
  `picolsp-0.4.0-linux-x64.vsix`.
- Published `nvim/v0.4.0` source tag Release. Extracted the tagged plugin into
  fresh runtime/XDG directories, enabled `auto_download = true` with
  `server_version = "0.4.0"`, and opened the quickstart cart: the plugin
  downloaded and checksum-verified the server archive from the `v0.4.0`
  release, launched the client, and rendered
  `PICO-8 55/8192 tok · 351/65535 ch`.
- Host verification was Linux `amd64`; all six server/VSIX targets were built
  and checksum-verified in CI/release workflows.

**Release verification (2026-12-24, `v0.5.0`):**

- Pre-release dry run: `mise run release-dry-run` passed with snapshot
  `0.4.0-SNAPSHOT-438eb25` after explicitly selecting the latest server tag
  for GoReleaser (all six archives, checksums, CycloneDX 1.7 SBOM, asset
  verification, ephemeral-key cosign smoke, clean unpack, and local
  `go install`). PR #30 passed all required CI checks (fmt-vet, lint, test,
  cross-build, plugins, govulncheck; manual benchmark/fuzz skipped). Neovim
  headless tests (36) and VS Code typecheck/build/unit tests (18) passed
  locally; the local VS Code extension-host smoke test also passed.
- Published server `v0.5.0` (six archives, `checksums.txt`, CycloneDX SBOM,
  and keyless cosign bundle). Downloaded all release assets;
  `sha256sum -c checksums.txt` and keyless `cosign verify-blob` against
  `checksums.txt.sigstore.json` passed. The host `linux_amd64` archive binary
  reports `picolsp 0.5.0 (PICO-8 0.2.7)` and `version --json` schema v1 with
  budget protocol `[1]`.
- `go install github.com/asimmons91/picolsp/cmd/picolsp@v0.5.0` succeeded into
  fresh Go caches; as expected for an unstamped source build it reports `dev`.
- Published `vscode/v0.5.0` (six VSIXs plus `checksums.txt`). Downloaded and
  verified all VSIX checksums; the `linux-x64` VSIX bundled binary reports
  server `0.5.0` (`version --json`), and `code --install-extension` with a
  temporary `--extensions-dir` installed `asimmons91.picolsp@0.5.0` from
  `picolsp-0.5.0-linux-x64.vsix`.
- Published `nvim/v0.5.0` source tag Release. Extracted the tagged plugin into
  fresh runtime/XDG directories, enabled `auto_download = true` with
  `server_version = "0.5.0"`, and opened the quickstart cart: the plugin
  downloaded and checksum-verified the server archive from the `v0.5.0`
  release, launched the client, and rendered
  `PICO-8 55/8192 tok · 351/65535 ch`; plugin/server info reported `0.5.0`.
- Host verification was Linux `amd64`; all six server/VSIX targets were built
  and checksum-verified in the release workflows.

**Release verification (2026-12-26, `v0.6.0`):**

- Pre-release dry run: `mise run release-dry-run` passed with snapshot
  `0.5.0-SNAPSHOT-4489fd5` before tagging (all six archives, checksums,
  CycloneDX 1.7 SBOM, asset verification, ephemeral-key cosign smoke, clean
  unpack, and local `go install`). Server release-prep PR #38 passed all
  required CI checks (fmt-vet, lint, test, cross-build, govulncheck; manual
  benchmark/fuzz skipped). Standalone Neovim release-prep PR #4 and VS Code
  release-prep PR #6 passed CI against published server `0.6.0` and `0.4.0`;
  locally Neovim headless tests (57) and VS Code typecheck/build/unit tests
  (26) plus extension-host smoke passed against the `0.6.0` server binary.
- Published server `v0.6.0` (six archives, `checksums.txt`, CycloneDX SBOM,
  and keyless cosign bundle). Downloaded all release assets;
  `sha256sum -c checksums.txt` and keyless `cosign verify-blob` against
  `checksums.txt.sigstore.json` passed. The host `linux_amd64` archive binary
  reports `picolsp 0.6.0 (PICO-8 0.2.7)` and `version --json` schema v1 with
  budget protocol `[1]`.
- `go install github.com/asimmons91/picolsp/cmd/picolsp@v0.6.0` succeeded into
  fresh Go caches; as expected for an unstamped source build it reports `dev`.
- Published standalone `asimmons91/picolsp-vscode` tag `v0.6.0` (six VSIXs
  plus `checksums.txt`; the first release-workflow run hit a transient
  extension-host format-on-save timeout, and rerunning the failed job on the
  same immutable tag succeeded). Downloaded and verified all VSIX checksums;
  the `linux-x64` VSIX bundled binary reports server `0.6.0`
  (`version --json`), and `code --install-extension` with temporary
  `--extensions-dir`/`--user-data-dir` installed `asimmons91.picolsp@0.6.0`
  from `picolsp-0.6.0-linux-x64.vsix`.
- Published standalone `asimmons91/picolsp.nvim` source tag Release `v0.6.0`.
  Extracted the tagged plugin into fresh runtime/XDG directories and opened
  the quickstart cart with default `auto_download = true`: the plugin
  downloaded and checksum-verified the server archive from `v0.6.0`, launched
  the client, rendered `PICO-8 55/8192 tok · 351/65535 ch`, and reported
  plugin/server `0.6.0`, minimum/pinned server `0.6.0`, and budget protocol
  `[1]`.
- Host verification was Linux `amd64`; all six server/VSIX targets were built
  and checksum-verified in the release workflows.

**Release verification (2026-12-26, `v0.6.1`):**

- Pre-release dry run: `mise run release-dry-run` passed with snapshot
  `0.6.0-SNAPSHOT-2e22e00` before tagging (all six archives, checksums,
  CycloneDX 1.7 SBOM, asset verification, ephemeral-key cosign smoke, clean
  unpack, and local `go install`). Server release-prep PR #42 passed all
  required CI checks (fmt-vet, lint, test, cross-build, govulncheck; manual
  benchmark/fuzz skipped), and `main` CI passed on tag commit `095c8c7`.
- Published server `v0.6.1` (six archives, `checksums.txt`, CycloneDX SBOM,
  and keyless cosign bundle). Downloaded all release assets;
  `sha256sum -c checksums.txt` and keyless `cosign verify-blob` against
  `checksums.txt.sigstore.json` passed. The host `linux_amd64` archive binary
  reports `picolsp 0.6.1 (PICO-8 0.2.7)` and `version --json` schema v1 with
  budget protocol `[1]`, and `tokens`/`check` on the quickstart cart matched
  expected output.
- `go install github.com/asimmons91/picolsp/cmd/picolsp@v0.6.1` succeeded into
  fresh Go caches; as expected for an unstamped source build it reports `dev`.
- Standalone plugins were not re-released for this server patch:
  `picolsp-vscode` and `picolsp.nvim` remain at `v0.6.0` with
  `MIN_SERVER_VERSION`/`PINNED_SERVER_VERSION` at `0.6.0`. Server `0.6.1` is
  compatible with both; Neovim users can opt in with
  `server_version = "0.6.1"` and `:PicoLSPUpdate`, and VS Code users can set
  `picolsp.binaryPath`, while default plugin downloads/VSIXs stay on `0.6.0`
  until plugin pin bumps and releases. Plugin clean-install verification
  remains covered by the `v0.6.0` record above.
- Host verification was Linux `amd64`; all six server targets were built and
  checksum-verified in the release workflow.

**Release verification (2026-12-26, server `v0.6.2` + plugins `v0.6.1`):**

- Pre-release dry run: `mise run release-dry-run` passed with snapshot
  `0.6.1-SNAPSHOT-f45f67e` before tagging (all six archives, checksums,
  CycloneDX 1.7 SBOM, asset verification, ephemeral-key cosign smoke, clean
  unpack, and local `go install`). Release-prep PRs passed CI: server #46,
  Neovim #6, VS Code #8; tags were published server-first on verified merged
  commits (`v0.6.2` = `eed2ddb`, `picolsp.nvim` `v0.6.1` = `13ac8c7`,
  `picolsp-vscode` `v0.6.1` = `eb780e8`), and all three release workflows
  succeeded.
- Published server `v0.6.2` (six archives, `checksums.txt`, CycloneDX SBOM,
  and keyless cosign bundle). Downloaded all release assets;
  `sha256sum -c checksums.txt` and keyless `cosign verify-blob` against
  `checksums.txt.sigstore.json` passed. The host `linux_amd64` archive binary
  reports `picolsp 0.6.2 (PICO-8 0.2.7)` and `version --json` schema v1 with
  budget protocol `[1]`; SBOM is CycloneDX 1.7 with 32 components.
- `go install github.com/asimmons91/picolsp/cmd/picolsp@v0.6.2` succeeded into
  fresh Go caches; as expected for an unstamped source build it reports `dev`.
- Published standalone `asimmons91/picolsp.nvim` `v0.6.1` source-tag release.
  Extracted the tag into fresh runtime/XDG directories and opened the
  quickstart cart with default setup (`auto_download = true`,
  `server_version = "latest-patch"`): the plugin discovered/downloaded and
  checksum/version-verified server `v0.6.2` into its versioned cache, exposed
  `Server binary source: download`, `Server version: 0.6.2`, compatible series
  `0.6`, and produced statusline `PICO-8 55/8192 tok · 351/65535 ch` with
  budget protocol `[1]`.
- Published standalone `asimmons91/picolsp-vscode` `v0.6.1` (six VSIXs plus
  `checksums.txt`). Downloaded and verified all VSIX checksums; the host
  `linux-x64` VSIX manifest reports extension version `0.6.1` and its bundled
  baseline binary reports server `0.6.0`; `code --install-extension` with
  temporary extension/user-data directories installed
  `asimmons91.picolsp@0.6.1`. Runtime compatible-patch discovery/verification/
  caching/fallback behavior is covered by the Phase 13 server-update unit
  tests and extension-host smoke suite run in the release workflow.
- Host verification was Linux `amd64`; all six server targets and all six
  VSIX targets were built and checksum-verified in the release workflows.

**Release verification (2026-12-29, server `v0.7.0` + plugins `v0.7.0`):**

- Pre-release dry run: `mise run release-dry-run` passed with snapshot
  `0.6.2-SNAPSHOT-fa5844a` before tagging (all six archives, checksums,
  CycloneDX 1.7 SBOM, asset verification, ephemeral-key cosign smoke, clean
  unpack, and local `go install`). Release-prep PRs passed CI: server #51,
  Neovim #7, VS Code #9; tags were published server-first on verified merged
  commits (`v0.7.0` = `e461814`, `picolsp.nvim` `v0.7.0` = `8002a73`,
  `picolsp-vscode` `v0.7.0` = `5ba0f3e`), and all three release workflows
  succeeded.
- Published server `v0.7.0` (six archives, `checksums.txt`, CycloneDX SBOM,
  and keyless cosign bundle). Downloaded all release assets;
  `sha256sum -c checksums.txt` and keyless `cosign verify-blob` against
  `checksums.txt.sigstore.json` passed. The host `linux_amd64` archive binary
  reports `picolsp 0.7.0 (PICO-8 0.2.7)` and `version --json` schema v1 with
  budget protocol `[1]`; SBOM is CycloneDX 1.7 with 32 components; `tokens`
  and `check` on the quickstart cart reported `55 tokens, 351 chars` and
  exited 0.
- `go install github.com/asimmons91/picolsp/cmd/picolsp@v0.7.0` succeeded into
  fresh Go caches; as expected for an unstamped source build it reports `dev`.
- Published standalone `asimmons91/picolsp.nvim` `v0.7.0` source-tag release.
  Local headless tests (64, including real-server `0.7.0`/`0.4.0` integration)
  passed. Extracted the tag into fresh runtime/XDG directories and opened the
  quickstart cart with default setup (`auto_download = true`,
  `server_version = "latest-patch"`): initial resolution discovered/downloaded
  and checksum/version-verified server `v0.7.0` into its versioned cache
  (`Server binary source: download`), the client attached and produced
  statusline `PICO-8 55/8192 tok · 351/65535 ch`, and info reported
  plugin/server `0.7.0`, compatible series `0.7`, minimum/pinned server
  `0.7.0`, and budget protocol `[1]`.
- Published standalone `asimmons91/picolsp-vscode` `v0.7.0` (six VSIXs plus
  `checksums.txt`). Local unit tests (36) passed; CI extension-host smoke and
  linux-x64 packaging smoke passed. Downloaded and verified all VSIX
  checksums; the host `linux-x64` VSIX manifest reports extension version
  `0.7.0` and its bundled baseline binary reports server `0.7.0`;
  `code --install-extension` with temporary extension/user-data directories
  installed `asimmons91.picolsp@0.7.0`. Runtime compatible-patch discovery/
  verification/caching/fallback behavior is covered by the Phase 13
  server-update unit tests and extension-host smoke suite run in the release
  workflow.
- Host verification was Linux `amd64`; all six server targets and all six
  VSIX targets were built and checksum-verified in the release workflows.

## 7. Support expectations and maintenance

- PicoLSP is a hobby project: issues/PRs are handled best-effort with no SLA,
  guaranteed response time, or support for historical PICO-8 versions.
- Support the current server/plugin release and latest stable PICO-8 only.
- Deferred ideas and non-goals live in [BACKLOG.md](BACKLOG.md); security
  reporting is in [SECURITY.md](../SECURITY.md); contribution/workflow details
  are in [CONTRIBUTING.md](../CONTRIBUTING.md).
