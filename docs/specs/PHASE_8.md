# Phase 8 — Release Hardening, Distribution, and Maintenance

**Status:** Stable (Phase 8 implemented; see §11)
**Phase:** 8
**Target PICO-8 version:** 0.2.7
**Related docs:** [IDEA.md](../IDEA.md), [ROADMAP.md](../ROADMAP.md),
[PHASE_0.md](PHASE_0.md), [PHASE_7.md](PHASE_7.md),
[PROTOCOL.md](../PROTOCOL.md)

## 1. Purpose and scope

Phase 8 makes PicoLSP easy to install/update, trustworthy in CI, and
sustainable as a hobby project:

- SemVer release/versioning policy (stay `v0.x` until the maintainer manually
  declares v1.0), tag conventions, artifact naming/checksums/signatures/SBOM;
- GitHub Actions CI, quality gates, benchmark tracking, fuzz smoke, and
  dependency hygiene;
- PICO-8 stable-release tracking and update checklist;
- release process/checklist and clean-environment verification;
- community/docs/issue/security files and deferred-backlog management.

**Boundaries:** no new language/server features; Phase 7 plugin behaviors and
protocol are implemented as specified there. No timelines or team-size
assumptions: this is a hobby project with best-effort support.

## 2. Versioning, tags, and pre-releases

- **SemVer for every component**, independent releases in the monorepo.
  Versions **stay in `v0.x` until the maintainer manually declares the project
  stable enough for `v1.0`**; no automatic or time-based 1.0 trigger. Phase
  exit criteria are reference signals only.
- **Pre-1.0 semantics:** minor releases may include breaking changes
  (documented in changelog/release notes); patch releases are fixes only.
  Breaking changes include CLI/config key/schema changes, diagnostic code
  renames, LSP/protocol-visible behavior changes (protocol bumps follow Phase
  7 versioning).
- **Tags:**
  - server: root Go-module-compatible **`v<X.Y.Z>`** (e.g. `v0.3.0`,
    `v0.4.0-rc.1`), enabling
    `go install github.com/asimmons91/picolsp/cmd/picolsp@v0.3.0`;
  - VS Code extension: **`vscode/v<X.Y.Z>`**;
  - Neovim plugin: **`nvim/v<X.Y.Z>`**.
  SemVer pre-release suffixes allowed (`-alpha.N`, `-rc.N`); GitHub Release
  marked `prerelease: true`. Previews start once Phase 3 makes the server
  useful (marked `0.x` pre-1.0); plugins get previews after Phase 7.
- Each tag creates exactly one GitHub Release with component-specific assets
  and notes (targeted PICO-8 version, compatibility notes, upgrade notes).
  Tags are immutable once published: never retag/move a released tag; fix
  forward with a new patch/pre-release.
- **Version strings in code:** `internal/version.Version` = server SemVer
  without leading `v` (e.g. `0.3.0`, dev default `dev`), overridden at build
  time via `-ldflags -X github.com/asimmons91/picolsp/internal/version.Version=<version>`;
  `internal/version.PICO8Version` = supported PICO-8 version string
  (`"0.2.7"` until updated).
- **`picolsp version` / `--version` / `version --json`:**
  - human (existing behavior): `picolsp <serverVersion> (PICO-8 <pico8Version>)`
    (`dev` when unstamped);
  - `--json` (schema v1, Phase 7 addition):
    ```json
    {
      "schemaVersion": 1,
      "serverVersion": "0.3.0",
      "pico8Version": "0.2.7",
      "budgetProtocolVersions": [1]
    }
    ```
  - `initialize` `serverInfo`: `{ "name": "picolsp", "version":
    serverVersion }`.

## 3. Release artifacts, integrity, and distribution

### 3.1 Server release assets (per `v<X.Y.Z>` tag)

- **Archives:** built with `CGO_ENABLED=0`, `-trimpath`, stripped with
  `-s -w` (GoReleaser or equivalent):
  - `picolsp_<version>_<goos>_<goarch>.tar.gz` for `linux|darwin` and
    `picolsp_<version>_<goos>_<goarch>.zip` for `windows`, for
    `goarch ∈ {amd64, arm64}` (six targets); `<version>` has no leading `v`.
  - Archive root contains `picolsp` (or `picolsp.exe` on Windows), `LICENSE`,
    and `README.md`. Optional raw binaries are not required (Phase 7 plugins
    extract archives with `tar`/`unzip`).
- **`checksums.txt`:** lines `<64-hex-sha256>  <asset-filename>` for every
  archive and the SBOM; mandatory; plugins verify against it.
- **Signatures:** keyless Sigstore/cosign signature bundle for
  `checksums.txt`: asset `checksums.txt.sigstore.json` (or `.sig`+`.pem`
  equivalent if tooling requires; naming fixed once in `.goreleaser.yaml` and
  docs). Signature verification is optional for plugin operation.
- **SBOM:** `picolsp_<version>_sbom.cdx.json` (CycloneDX JSON, generated in
  CI via Syft/GoReleaser) listing Go modules/toolchain; archived asset.
- Release notes list supported PICO-8 version, server version, verification
  instructions, compatibility/upgrade notes, and checksums summary.
- **Plugin releases:** `vscode/v<X.Y.Z>` attaches the six platform VSIXs
  `picolsp-<version>-<target>.vsix` (optionally a `checksums.txt` for them)
  and publishes to VS Code Marketplace (pre-release flag for 0.x/RC as
  configured) and optional Open VSX. `nvim/v<X.Y.Z>` publishes source
  release/notes (plugin pinned `PINNED_SERVER_VERSION` updated).

### 3.2 Distribution channels and integrity

- Owned canonical channels: GitHub Releases (server), VS Code
  Marketplace/VSIXs (+ optional Open VSX), Neovim plugin in monorepo (or
  mirror split if plugin managers require). `go install
  github.com/asimmons91/picolsp/cmd/picolsp@v<X.Y.Z>` documented and verified
  in release checks. README documents manual download + checksum
  verification.
- Community-maintained packages (Homebrew, Mason, AUR, Nix, etc.) are
  welcome; point them at release artifacts/checksums. No owned package
  managers beyond the above in Phase 8.
- Verification docs (`docs/RELEASING.md` or README section): `sha256sum -c
  checksums.txt`; optional `cosign verify-blob --bundle
  checksums.txt.sigstore.json checksums.txt` (identity/issuer documented when
  workflow is finalized); SBOM inspection note. No custom updater/TUF/
  reproducible-build infrastructure.
- Plugin downloaders use the exact asset/checksum naming above
  (Phase 7 §4.3/§5.5).

## 4. Release process and checklist (`docs/RELEASING.md`)

Document a maintainer checklist with these steps (hobby/best-effort, no
schedule):

1. **Preconditions:** CI green on `main`; all jobs/gates passing; changelog
   updated; protocol/schema compatibility reviewed; PICO-8 update checklist
   completed if targeted version changed (`SUPPORTED_PICO8`/`PICO8Version`
   updated); plugin pinned server versions/`MIN_SERVER_VERSION` updated if
   needed.
2. **Version bump:** update `internal/version.Version` (via tag/build ldflags,
   default remains `dev` in source), plugin `package.json`/changelogs/pinned
   constants as applicable; commit.
3. **Tag and push:** `git tag v<X.Y.Z>` (or `vscode/v...`, `nvim/v...`) on the
   verified commit; push tag; CI release workflow triggers automatically.
   Never move a tag after publish.
4. **Automated release build (server tag):** GoReleaser builds archives,
   `checksums.txt`, SBOM, cosign signature; creates GitHub Release (prerelease
   flag if SemVer pre-release) with notes. Plugin tags build/package/attach
   VSIXs and publish per secrets.
5. **Post-release verification (required, recorded as a dry-run checklist
   pass):**
   - download each server archive from the draft/published release, verify
     `checksums.txt` and signature bundle, run `picolsp version --json` on
     supported hosts (at least Linux + one other OS if available);
   - verify clean-environment installs: manual unpack + `picolsp version`;
     `go install ...@v<X.Y.Z>`; Neovim plugin install from tag with
     `auto_download` on/off; VS Code VSIX install and bundled binary run;
   - spot-check plugin/server version compatibility messages.
6. **Rollback/yank policy:** if a release is broken, do not retag; publish a
   fixed patch release (or mark GitHub release pre-release/yank notes); keep
   checksums/signatures intact; document incident briefly in release notes.
7. **Dry run:** before/at first release, run steps 1–5 using a release
   candidate tag (`v0.x.0-rc.1`) or local GoReleaser `--snapshot` to validate
   the pipeline; record results in the release checklist log.

## 5. CI, quality gates, fuzzing, and benchmarks

### 5.1 Workflows

- **`.github/workflows/ci.yml`** (pull_request, push main; minimal
  permissions; concurrency cancel-in-progress):
  - `fmt-vet`: `gofmt -l` check, `go vet ./...`.
  - `test` (`ubuntu-latest` only): runs `go test -race ./...` and
    build/CLI/`version --json` smoke; includes catalog/schema/config/CLI/LSP
    integration tests, schema validation (`docs/schemas/picolsp.schema.json`
    parity tests), and cart check. macOS and Windows test jobs were dropped
    by maintainer decision to keep CI simple; `cross-build` still compiles all
    six release targets.
  - `lint`: `golangci-lint` with checked-in `.golangci.yml` minimal linters
    (`govet`, `staticcheck`, `ineffassign`, `unused`, `errcheck` with
    documented exclusions), version pinned via `mise.toml`/action; blocking
    once noise is controlled. CI never auto-commits fixes.
  - `cross-build`: build `./cmd/picolsp` for all six targets
    (`CGO_ENABLED=0`, no upload).
  - `plugins`: Neovim headless test suite (`editors/neovim/tests`) and VS Code
    extension unit tests/lint/build (`editors/vscode`); VSIX packaging smoke
    for one target on PRs (full six-target packaging in release workflow).
  - `fuzz-smoke` (only on `main`/scheduled or on demand, non-blocking for
    PRs): run each fuzz target for a short fixed duration (default 30s per
    target; overridable input) using `go test -fuzz=... -fuzztime=...`;
    upload crash artifacts on failure.
  - `benchmark` (manual `workflow_dispatch` only; not PRs or `main` pushes):
    run the benchmark suite with `-count=10` on ubuntu-latest, compare against
    baseline from `benchmarks` branch via `benchstat`. **Gate:** fail on
    statistically significant (p ≤ 0.05) regression >25% in `sec/op` or >30%
    in `B/op`/`allocs/op` for any tracked benchmark; 15–25% time regressions
    reported as warnings; flaky/noisy results flagged for manual review. A
    dispatch on `main` updates the baseline file on the `benchmarks` branch
    after a successful gate. No external dashboard.
  - `govulncheck` (`golang.org/x/vuln/cmd/govulncheck`) and
    `.github/dependabot.yml` for Go modules/GitHub Actions/plugin deps
    (weekly schedule; no auto-merge).
  - Required status checks (branch protection, documented in
    `CONTRIBUTING.md`/`docs/RELEASING.md`): `fmt-vet`, `lint`, `test`,
    `cross-build`, `plugins`.
- **`.github/workflows/schedule.yml`** (scheduled/daily or weekly):
  fuzz-smoke run, `govulncheck`, benchmark baseline refresh optional; no PR
  blocking.
- **`.github/workflows/release.yml`** (triggered by tags `v*`, `vscode/v*`,
  `nvim/v*`; permissions: `contents: write`, `id-token: write` for cosign):
  - server tags: run full test/lint/build, GoReleaser release, SBOM, cosign
    sign `checksums.txt` (keyless GitHub OIDC), publish GitHub Release with
    notes/attachments;
  - `vscode/v*`: build/test extension, package six target VSIXs with bundled
    server binary from the compatible pinned server release, attach to
    release, publish Marketplace (`VSCE_PAT` secret; optional Open VSX
    `OVSX_PAT`);
  - `nvim/v*`: run Neovim tests, create GitHub Release with plugin notes.
  - Secrets (`VSCE_PAT`, optional `OVSX_PAT`) are maintainer-managed
    GitHub Actions secrets; absent optional secrets skip that publish step
    with a warning.
- Go toolchain installed via `mise` (`jdx/mise-action` as in Phase 0) so
  local/CI versions match.

### 5.2 Benchmark suite and fuzz targets

- **Tracked benchmarks** (in `internal/...` `_test.go`, deterministic
  synthetic inputs): lexer/parser/counters on max-size flat code
  (`BenchmarkLexMaxCart`, `BenchmarkParseMaxCart`,
  `BenchmarkCountTokensMaxCart`, `BenchmarkCountCharsMaxCart`), cart
  parse/assembly/source-map (`BenchmarkCartParse`, `BenchmarkAssembleCart`),
  analysis/budget/type-check (`BenchmarkAnalyzeMaxCart`,
  `BenchmarkTypeCheckMaxCart`), symbol queries (`BenchmarkCompletionMaxCart`,
  `BenchmarkHoverMaxCart`, `BenchmarkInlayHintsMaxCart`), workspace index/
  refactor (`BenchmarkWorkspaceIndexLarge`, `BenchmarkReferencesLarge`,
  `BenchmarkRenamePlanLarge`, `BenchmarkWorkspaceSymbolsLarge`), plus
  formatting/semantic-tokens on max-size cart. Baseline file format:
  `benchstat` text output stored at `benchmarks` branch root
  (`latest.txt`) plus per-PR artifact uploads.
- **Fuzz targets:** `FuzzLexer`, `FuzzParser`, `FuzzCountTokens`,
  `FuzzCountChars`, `FuzzCartParse`, `FuzzAssembly`, `FuzzLuaCATS` (type-
  expression/annotation parsing); each runs a fixed short budget (30s
  default) in scheduled/smoke runs; seed corpora come from testdata fixtures;
  crash artifacts uploaded and triaged into regression fixtures. No fuzz
  target runs on every PR blocking it.

## 6. PICO-8 stable-release tracking and update loop

- **Supported version:** `internal/version.PICO8Version` (`SUPPORTED_PICO8`)
  is the single source of truth, surfaced in `--version --json`,
  `serverInfo` release notes, and docs (README/spec header); currently
  `0.2.7`.
- **Tracking:** maintainer periodically checks the official manual/BBS/release
  notes when convenient; a `pico8_release` issue template lets users report
  new stable releases; no scraping/automation. Pre-release/beta PICO-8 builds
  are **not** targeted or supported; they may be explored in issues/branches
  without guarantees until upstream stable exists.
- **Update checklist (`docs/RELEASING.md` section, dry-run verified):**
  1. open tracking issue; record PICO-8 version/build/platform and changelog
     highlights;
  2. inspect manual/release notes for API, dialect/shorthand, token/character
     rules, cart format/header version, include behavior changes;
  3. run/patch probe fixtures for affected quirks (`API-*`, `CHAR-*`,
     `TOK-*`, `ID-*`, `NUM-*`, `SYN-*`, `INC-*`, `CART-*`, `META-*`);
     update `quirks.md`, `dialect.md`, `counting.md`, `cart-format.md`,
     `types.md` as needed;
  4. update catalog definitions/manifest/coverage checklist and oracle
     fixtures (refresh `INFO` captures and provenance for new PICO-8 version);
     bump `internal/version.PICO8Version` and spec target-version headers;
  5. run full tests, cross-build, catalog/type suites, fresh oracle/parser
     corpora, benchmarks;
  6. release a new server version (patch/minor depending on impact) with
     release notes naming the new supported PICO-8 version; update plugin
     `MIN_SERVER_VERSION`/pinned versions if needed. Even when nothing in
     API/dialect/limits changes, publish a small release (or at minimum a
     verified-version note update and release note) so the supported PICO-8
     version is explicit and `--version --json` reports it.
- Old server releases remain available for users pinned to older PICO-8
  versions (no historical profiles added; latest-stable-only policy remains).

## 7. Deferred backlog management

- Maintain `docs/BACKLOG.md` (linked from ROADMAP) with the agreed
  demand-driven ranked candidates, each with: title, motivation/demand
  notes, rough scope, status (`candidate` / `exploring` / `scheduled` /
  `parked` / `rejected`), dependencies, and links to issues. No commitments
  or ordering guarantees beyond the ranked list; revisit by user demand.
- Initial ranked order (from roadmap decisions):
  1. compressed-code size feedback (PICO-8 `INFO` compressed size for
     `.p8.png`/`.rom` export);
  2. opt-in stricter type-checking/lint preset and optional lint categories
     (`deprecated` on, unused variables/style opt-in);
  3. token optimization analytics (per-function hotspots, token-saving
     hints);
  4. read-only `.p8.png`/`.p8.rom` import/view (decode code for viewing/
     diagnostics; no writing);
  5. historical PICO-8 version profiles (only if latest-stable-only policy is
     deliberately revisited);
  6. richer plugin features (run/export integration, asset viewing, etc.) as
     separate optional/community plugins, not core scope.
- Staying non-goals unless re-decided: writing binary cart formats, semantic
  validation/editing of non-code sections, cart emulation/running/debugging,
  general-purpose Lua support.

## 8. Documentation and community workflow

### 8.1 Documentation deliverables

- Canonical Markdown docs in repo: `README.md` (overview, quick start for
  manual binary + both plugins, install/verification, link map, support
  statement), `docs/IDEA.md`, `docs/ROADMAP.md`, `docs/PROTOCOL.md`,
  `docs/RELEASING.md`, `docs/BACKLOG.md`, `docs/schemas/
  picolsp.schema.json`, `docs/specs/` (phase + domain specs + quirks),
  plugin READMEs under `editors/*`, root `CHANGELOG.md` (Keep a Changelog
  format with `Unreleased` and per-version sections labeled `Server`,
  `Neovim`, `VS Code`), `LICENSE`. No external wiki; rendered docs site
  (GitHub Pages/static) only if repo Markdown outgrows itself later.
- README/CHANGELOG must clearly state hobby/best-effort support, no SLA/
  timelines, supported = current server release + latest stable PICO-8.

### 8.2 Community files (exact set)

- `CONTRIBUTING.md`: dev setup via `mise`/`mise.toml` tasks, how to run
  tests/fuzz/benchmarks/plugin tests, spec/fixture/quirks update workflow,
  PR expectations (small focused changes, tests/fixtures, update specs when
  behavior changes), no CLA and no DCO sign-off required, best-effort review,
  issue/report guidance.
- `CODE_OF_CONDUCT.md`: Contributor Covenant v2.1 with maintainer contact
  channel filled by maintainer (GitHub profile/email chosen by maintainer; no
  hardcoded placeholder left in published file).
- `SECURITY.md`: supported versions (latest server/plugins), use GitHub
  private vulnerability reporting (repository security advisories; no email
  exposure), what to include (repro cart, versions, impact), no bug bounty/
  SLA.
- `.github/ISSUE_TEMPLATE/`: `bug_report.yml` (required fields: PICO-8
  version/build, server version, plugin/editor versions, OS, minimal repro
  cart or `#include` files, logs/steps), `feature_request.yml` (problem/use
  case, alternatives), `pico8_release.yml` (new stable PICO-8 version/build
  report), plus `config.yml` links. `.github/PULL_REQUEST_TEMPLATE.md`
  checklist (tests, fixtures/specs updated, changelog if user-visible).
- GitHub Discussions not enabled initially; revisit if Q&A volume warrants.
  Label taxonomy documented in CONTRIBUTING/RELEASING (`bug`, `enhancement`,
  `spec`, `fixtures`, `pico8-update`, `plugins`, `good first issue`, etc.).
- No separate forum; no telemetry.

## 9. Verification and exit criteria

Phase 8 is complete when:

1. **Release pipeline:** `.goreleaser.yaml`/release workflow builds all six
   archives, `checksums.txt`, SBOM, and cosign signature bundle from a tag
   (verified with a dry-run/pre-release tag); assets match §3.1; release
   notes include targeted PICO-8 version/verification instructions.
2. **Clean-environment verification:** install instructions verified from a
   clean environment for manual unpack (checksum + optional signature + run
   `version --json`), `go install ...@v<X.Y.Z>`, Neovim plugin tag install
   (both PATH and verified download), and VS Code VSIX install (bundled
   binary + `binaryPath` override); results recorded.
3. **CI gates:** `ci.yml` jobs (`fmt-vet`, `lint`, `test` matrix,
   `cross-build`, `plugins`, manual `benchmark` job, scheduled fuzz/vuln) are
   enforced/documented; `.golangci.yml`, benchmark baseline branch, fuzz
   task script, Dependabot config exist and work.
4. **PICO-8 update loop:** `docs/RELEASING.md` contains the update checklist
   and release checklist; a dry run of the update checklist is executed and
   recorded (can use the current 0.2.7 state/checklist walkthrough).
5. **Backlog & community:** `docs/BACKLOG.md` ranked candidates recorded;
   `CONTRIBUTING.md`, `CODE_OF_CONDUCT.md`, `SECURITY.md`, issue/PR templates,
   `CHANGELOG.md`, README support statement exist and are complete (no
   placeholders); docs/schemas/protocol/spec links verified.
6. **Versioning policy:** tags naming and `v0.x`-until-maintainer-v1.0 policy
   documented in `docs/RELEASING.md`; `SUPPORTED_PICO8` surfaced in
   `--version --json`/docs.

## 10. Out of scope for Phase 8

- Automatic/time-based v1.0 declaration (manual maintainer decision only);
  owned Homebrew/Mason/AUR packages; custom updater/TUF/reproducible builds;
  hosted benchmark dashboards; docs site (until needed); GitHub Discussions
  (until needed); telemetry; new language features (all feature work belongs
  to earlier phases or the deferred backlog).

## 11. Implementation notes

- **Release tooling:** `.goreleaser.yaml` builds six `CGO_ENABLED=0`,
  `-trimpath`, `-s -w` static-server archives named
  `picolsp_<version>_<goos>_<goarch>.{tar.gz,zip}` with archive-root
  `picolsp`/`picolsp.exe`, `LICENSE`, `README.md`; `checksums.txt` covers all
  archives plus `picolsp_<version>_sbom.cdx.json` (Syft CycloneDX JSON with
  `picolsp` metadata/version and Go module components); `signs` config signs
  `checksums.txt` into `checksums.txt.sigstore.json` (keyless GitHub OIDC in
  CI; local-key smoke in the dry run). `scripts/verify-release-assets.mjs`
  checks archive roots, checksums, SBOM, and host binary output;
  `scripts/release-dry-run.sh` runs config check, snapshot build, verification,
  cosign local-key smoke, clean unpack, and a fresh local `go install`.
- **CI/quality:** `.github/workflows/ci.yml` has `fmt-vet` (plus LSP spike
  vet/race tests), `lint`, `test` (ubuntu-latest race tests + build/CLI
  smoke), `cross-build`, `plugins`
  (Neovim headless; VS Code unit/build, Xvfb extension-host smoke, one-target
  VSIX packaging/verification), `benchmark` (manual `workflow_dispatch` only,
  CPU-agnostic `benchstat -ignore cpu` comparison via
  `scripts/benchmark-gate.mjs`, skipping `sec/op` timing gates with a warning
  when the runner `cpu:` differs from baseline while keeping allocation gates,
  artifact upload, main-dispatch baseline update to orphan `benchmarks` branch
  via `scripts/publish-benchmark-baseline.sh`; warns/skips when baseline
  absent),
  main/dispatch `fuzz-smoke`, and `govulncheck`. `.github/workflows/schedule.yml`
  runs weekly/manual fuzz-smoke and govulncheck. `.github/dependabot.yml`
  covers Go modules, Actions, and `editors/vscode` npm dependencies.
  `.golangci.yml` (v2) enables only `govet`, `staticcheck`, `ineffassign`,
  `unused`, `errcheck` with documented exclusions for existing CLI/cleanup
  patterns and baseline findings; `actionlint` validates workflows.
- **Fuzz/benchmarks:** added `FuzzLuaCATS`, renamed assembly fuzz target to
  `FuzzAssembly`, split counting benchmarks to
  `BenchmarkCountTokensMaxCart`/`BenchmarkCountCharsMaxCart`, added
  `BenchmarkCartParse`, and renamed tracked benchmarks to the §5.2 names
  (`BenchmarkLexMaxCart`, `BenchmarkParseMaxCart`, `BenchmarkAssembleCart`,
  `BenchmarkCompletionMaxCart`, `BenchmarkInlayHintsMaxCart`,
  `BenchmarkWorkspaceIndexLarge`, `BenchmarkReferencesLarge`,
  `BenchmarkRenamePlanLarge`, `BenchmarkWorkspaceSymbolsLarge`,
  `BenchmarkFormattingMaxCart`, `BenchmarkSemanticTokensMaxCart`).
  `scripts/fuzz-smoke.sh` runs all seven targets with `FUZZTIME`/duration
  override; `scripts/benchmark-gate.mjs` parses benchstat CSV (ignoring
  ungated `B/s` tables) with 25% sec/op fail, 15-25% sec/op warning, 30%
  B/op/allocs/op fail gates and Node unit tests.
- **Maintainer decisions recorded during implementation:** local release dry
  run is used for validation before publication, while tags, GitHub Releases,
  and plugin publishing are triggered separately by the maintainer; VS Code
  release assets are attached to GitHub Releases only (no Marketplace/Open VSX
  publishing steps); `CODE_OF_CONDUCT.md` contact is the maintainer GitHub
  profile `@asimmons91` (no email); benchmark baseline is seeded/updated by a
  manual CI `workflow_dispatch` on `main`, with missing-baseline warning/skip;
  local validation tools pinned in `mise.toml` (`goreleaser 2.20.7`, `golangci-lint 2.16.0`,
  `cosign 3.1.7`, `syft 1.58.0`, `actionlint 1.7.12`, `govulncheck v1.11.0`,
  `benchstat` pseudo-version, `neovim 0.13.0`); CI test execution is
  Linux-only (macOS/Windows test runners dropped to keep CI simple, while
  `cross-build` still compiles all six release targets).
- **Docs/community:** added `CHANGELOG.md`, `docs/RELEASING.md` (versioning,
  artifacts/verification, release checklist, CI gates, benchmark/fuzz policy,
  PICO-8 update checklist + 0.2.7 dry-run record, clean-env verification and
  local dry-run record, rollback/support), `docs/BACKLOG.md`, `CONTRIBUTING.md`,
  `CODE_OF_CONDUCT.md` (Contributor Covenant v2.1), `SECURITY.md` (GitHub
  private vulnerability reporting), issue forms (`bug_report.yml`,
  `feature_request.yml`, `pico8_release.yml`, `config.yml`), PR template,
  updated `README.md` quick start/link map/support statement, and
  `internal/version.SUPPORTED_PICO8` alias. `README`/docs link map verified;
  local checks (`mise run check`, `lint`, `vuln`, `cross`, `test-scripts`,
  `fuzz-smoke` 1s smoke, `release-dry-run`), Neovim 20 tests, VS Code 17 unit
  tests + extension-host smoke + six VSIX packaging/verification, clean-unpack,
  local `go install`, and clean VSIX install checks passed on Linux amd64.
- **Deferred/not executed by decision:** immutable tags, GitHub Release
  creation, keyless OIDC signing in CI, published server assets for VSIX
  download, post-release verification from published artifacts, and
  marketplace/Open VSX publishing. A manual CI `benchmark` dispatch on `main`
  will seed the `benchmarks` branch; PRs and `main` pushes skip benchmarks.
