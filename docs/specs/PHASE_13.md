# Phase 13 — Automatic Bugfix Server Updates for Editor Plugins

**Status:** Stable (Phase 13 implemented; see implementation record)
**Phase:** 13
**Target PICO-8 version:** 0.2.7
**Related docs:** [IDEA.md](../IDEA.md), [ROADMAP.md](../ROADMAP.md),
[PHASE_7.md](PHASE_7.md), [PHASE_8.md](PHASE_8.md),
[PHASE_12.md](PHASE_12.md), [RELEASING.md](../RELEASING.md),
[PROTOCOL.md](../PROTOCOL.md), [CONTRIBUTING.md](../CONTRIBUTING.md)

## 1. Purpose and resolved direction

Server patch releases (`X.Y.Z` → `X.Y.(Z+1)`) currently require a new
standalone plugin release to reach plugin users by default:

- **Neovim (`asimmons91/picolsp.nvim`):** `server_version` defaults to the
  exact `PINNED_SERVER_VERSION`; `auto_download` and `:PicoLSPUpdate` fetch
  that exact release. A new server patch is not selected until the plugin
  constant is bumped and a new plugin release is published.
- **VS Code (`asimmons91/picolsp-vscode`):** each VSIX bundles the server
  binary selected by `PINNED_SERVER_VERSION` at packaging time; the extension
  does not download binaries at runtime. A server patch requires a new VSIX.

Phase 13 lets the standalone plugins follow **stable bugfix releases of the
PicoLSP server within the plugin release's declared compatible server
series**, while still requiring a plugin release for server feature/minor or
major releases.

**User-confirmed direction:**

- Each plugin release declares a compatible server series (for example,
  plugin `0.6.x` declares server series `0.6`).
- While that series remains compatible, the plugin automatically checks for
  and downloads the latest stable server patch in the series (for example,
  server `0.6.1`, then `0.6.2`), without requiring a new plugin release for
  each server patch.
- A server feature/minor release (`0.7.0`) or major release (`1.0.0`) is not
  selected automatically. It requires a new plugin release that explicitly
  adopts the new compatible server series.
- Both standalone editor plugins are in scope.
- Existing published plugin tags (including `v0.6.0`) are immutable and
  cannot acquire this behavior retroactively. A one-time plugin release is
  required to bootstrap Phase 13; after that, future server patches in the
  adopted series can be picked up automatically.
- No `picolsp` server LSP/runtime behavior, protocol version, `.picolsp.json`
  key, or PICO-8 target version changes in this phase. Server patch releases
  remain SemVer bugfix releases.

**Normative invariants:**

- Each plugin release declares `COMPATIBLE_SERVER_SERIES` (for example
  `"0.6"`) and a lower bound equal to `MIN_SERVER_VERSION`; plugin SemVer
  stays independent of server SemVer (§2 [OD-1](#od-1-compatible-series-contract)).
- Patch-following is default-on for both plugins. Exact pins/overrides remain
  exact, and users can opt out to pinned/bundled behavior
  (§2 [OD-2](#od-2-default-behavior-opt-out-and-exact-pin-semantics),
  [OD-9](#od-9-user-facing-configuration-commands-and-status)).
- Automatic checks/downloads happen asynchronously during startup/activation
  with a bounded check frequency; newly downloaded patches activate on the
  next server start/restart, while explicit update commands activate
  immediately and restart clients (§2
  [OD-3](#od-3-update-timing-lifecycle-and-consent)).
- Discovery uses the public GitHub Releases API with client-side SemVer
  filtering and no stored auth token; no server release-workflow manifest is
  added (§2 [OD-5](#od-5-discovery-mechanism-and-server-release-metadata)).
- Explicit user pins remain exact: a user-configured exact server version or
  explicit server binary override is never silently replaced by auto-update.
- Only official `asimmons91/picolsp` GitHub Releases assets are eligible;
  downloaded archives and checksums are verified, extracted binary/version
  metadata is validated, and installation fails closed on any
  missing/mismatched/unverified entry (§2
  [OD-7](#od-7-integrity-verification-and-candidate-fallback)).
- Discovery, network errors, rate limits, and offline conditions never block
  editor startup or break an already usable server binary; the plugin falls
  back to its cached/pinned/bundled server
  (§2 [OD-8](#od-8-failure-offline-prerelease-and-yanked-release-semantics)).
- Auto-selection never crosses the declared server series, never downgrades
  to an older patch, and never selects draft, prerelease, non-SemVer, or
  yanked/unpublished releases (§2
  [OD-1](#od-1-compatible-series-contract),
  [OD-8](#od-8-failure-offline-prerelease-and-yanked-release-semantics)).

**Boundaries / non-goals:**

- No automatic update of the editor plugins themselves; plugin updates remain
  plugin-manager/release driven (and VSIX installs remain GitHub Releases
  driven).
- No automatic adoption of server feature/minor or major releases.
- No server protocol/capability/catalog/lexer/parser/analysis changes and no
  new `.picolsp.json` or `picolsp.*` server settings. Plugin-side options are
  limited to `server_version`/`picolsp.serverUpdatePolicy` and the update
  command defined in §2/§6/§7.
- No new package-manager channel, Marketplace/Open VSX publishing change, or
  silent background daemon/update loop.
- No auto-rollback to an older server after a locally detected runtime
  failure; rollback/yank handling is limited to release selection and
  fallback rules defined in §4/§5/§8.
- No telemetry, analytics, release-channel/nightly selection, or
  user-supplied arbitrary update URLs.
- Cosign/Sigstore verification in the plugins is not mandatory in Phase 13;
  existing release signatures remain documented for manual/verification use
  (see [OD-7](#od-7-integrity-verification-and-candidate-fallback)).

## 2. Resolved decisions (OD-1 through OD-10)

All open decisions were resolved on 2026-12-26. The chosen behavior below is
normative for Phase 13.

| ID | Resolved decision |
|---|---|
| [OD-1](#od-1-compatible-series-contract) | Explicit per-plugin `COMPATIBLE_SERVER_SERIES` constant; lower bound `MIN_SERVER_VERSION`; plugin SemVer independent |
| [OD-2](#od-2-default-behavior-opt-out-and-exact-pin-semantics) | Patch-following default-on; exact pins/overrides remain exact; opt-out returns to pinned/bundled with no auto-check |
| [OD-3](#od-3-update-timing-lifecycle-and-consent) | Async startup/activation check once per session/TTL; download in background; activate next restart; explicit update command activates immediately |
| [OD-4](#od-4-vs-code-runtime-download-contract) | Reverse no-runtime-download contract; default verified runtime downloader; cache under `globalStorageUri`; bundled fallback |
| [OD-5](#od-5-discovery-mechanism-and-server-release-metadata) | Public GitHub Releases API with client-side SemVer filtering, TTL/ETag caching, no auth; no server manifest |
| [OD-6](#od-6-cache-storage-retention-and-concurrency) | Versioned cache (existing Neovim path / VS Code `globalStorageUri`), 24h metadata TTL, atomic locks, keep active + previous/baseline |
| [OD-7](#od-7-integrity-verification-and-candidate-fallback) | Mandatory `checksums.txt` SHA-256 + safe extraction + extracted binary/version JSON validation; skip incomplete candidate; fallback baseline; cosign optional |
| [OD-8](#od-8-failure-offline-prerelease-and-yanked-release-semantics) | Stable only; quiet log/fallback on failures/offline/yanked; no startup block/loop; no prerelease channel |
| [OD-9](#od-9-user-facing-configuration-commands-and-status) | Neovim `server_version = "latest-patch"` default; VS Code `picolsp.serverUpdatePolicy = "patch"` default/`"bundled"`; command `PicoLSP: Update Server`; info/health show version/source/series |
| [OD-10](#od-10-bootstrap-release-process-and-versioning-policy) | One-time plugin `0.6.1` release in both repos keeping compatible server series `0.6`; future `0.6.x` patches need no plugin release; `0.7.0`/`1.0.0` require new plugin releases; plugin self-update out of scope |

### OD-1: Compatible series contract

**Resolved:** add an explicit per-plugin constant
`COMPATIBLE_SERVER_SERIES = "0.6"` (name may be adapted to each language,
but the declared string and validation semantics are fixed). Validate that:

- the series equals the `MAJOR.MINOR` of both `MIN_SERVER_VERSION` and
  `PINNED_SERVER_VERSION`;
- `MIN_SERVER_VERSION` is the lower bound for auto-selection (same series,
  version `>= MIN_SERVER_VERSION`);
- `PINNED_SERVER_VERSION` remains the offline baseline/fallback and VS Code
  bundled baseline;
- plugin SemVer remains independent of server SemVer; a plugin patch/minor
  release may keep or update its declared series, but changing the series
  requires a plugin release.

### OD-2: Default behavior, opt-out, and exact-pin semantics

**Resolved:** latest same-series patch following is default-on for both
plugins. Exact SemVer server pins, `cmd`, and `picolsp.binaryPath` remain
exact and disable automatic selection. Users can opt out:

- **Neovim:** default `server_version = "latest-patch"`; setting an exact
  SemVer keeps exact-pin behavior; `auto_download = false` disables network
  checks/downloads and uses the pinned baseline (or exact pin) from cache.
- **VS Code:** default `picolsp.serverUpdatePolicy = "patch"`; setting
  `"bundled"` disables runtime downloads/checks; non-empty
  `picolsp.binaryPath` remains an exact user override.

### OD-3: Update timing, lifecycle, and consent

**Resolved:** startup/activation performs a bounded asynchronous check once
per session when cached discovery metadata is older than the metadata TTL
(24h; OD-6). If a newer compatible patch is available, it downloads in the
background while the current/bundled server remains in use; the newly
verified patch activates on the next server start/restart. Explicit update
commands (`:PicoLSPUpdate` / `PicoLSP: Update Server`) resolve and install the
latest compatible patch immediately, swap atomically, and restart active LSP
clients. Log/notify once on a successful install, update, or failure; never
block editor startup or create loops/background threads that outlive plugin
cleanup. This intentionally supersedes the prior plugin constraints in
Neovim AGENTS ("no silent background updates") and VS Code AGENTS/README ("no
runtime downloads"/"no silent background self-update") as recorded by
[OD-4](#od-4-vs-code-runtime-download-contract) and
[OD-9](#od-9-user-facing-configuration-commands-and-status).

### OD-4: VS Code runtime download contract

**Resolved:** reverse the locked "VS Code does not download binaries at
runtime" contract and add a default verified runtime downloader to the
extension:

- cache verified downloads under `context.globalStorageUri` (OD-6);
- resolution order: non-empty `picolsp.binaryPath` override → cached verified
  latest compatible patch → bundled VSIX baseline binary → clear error;
- download failures/offline states fall back to the bundled baseline without
  blocking activation;
- VSIXs continue to bundle the `PINNED_SERVER_VERSION` baseline for first
  run/offline/fallback and still require a new VSIX release when
  `COMPATIBLE_SERVER_SERIES`, `MIN_SERVER_VERSION`, or the baseline pin
  changes;
- the extension uses Node built-ins/runtime code (reuse the archive/checksum
  logic conceptualized in `scripts/archive.mjs` and
  `scripts/server-release.mjs`, bundled into `dist/extension.js`) with no
  dependency on external `tar`/`unzip` executables.

### OD-5: Discovery mechanism and server release metadata

**Resolved:** use the public GitHub Releases API
`GET https://api.github.com/repos/asimmons91/picolsp/releases?per_page=100`
(paginated as needed within a bounded request budget) with no stored auth
token and no server-side manifest/release-workflow changes. Validate the
response, filter client-side by strict SemVer and asset availability, cache
successful metadata for 24h/ETag reuse, and treat API failures/malformed
responses/rate limits per [OD-8](#od-8-failure-offline-prerelease-and-yanked-release-semantics).
A configurable mirror/auth mechanism is out of scope for Phase 13.

### OD-6: Cache, storage, retention, and concurrency

**Resolved:**

- Reuse Neovim's existing versioned cache
  `stdpath('data')/picolsp/<version>/picolsp[.exe]` and existing install
  lock; VS Code uses a versioned server cache under
  `context.globalStorageUri` with an atomic lock/single-flight protocol
  suitable for multiple windows.
- Metadata cache TTL is 24 hours (or ETag revalidation where supported); never
  persist failed/malformed discovery responses as valid metadata.
- Keep the currently selected version, `PINNED_SERVER_VERSION` baseline, and
  at most one previous verified version; prune older patch directories after
  a newer version activates, and clean temporary/staging directories after
  failures.
- Preserve executable permissions and never write outside the plugin
  cache/global storage.

### OD-7: Integrity verification and candidate fallback

**Resolved:** mandatory verification before activation:

- download/verify official `checksums.txt` from the selected release, require
  the exact archive entry, verify archive SHA-256, and extract with
  root-containment/path-traversal checks into a fresh staging directory;
- verify the extracted binary checksum when `checksums.txt` includes that
  entry; run `<binary> version --json` and require `serverVersion` equal to
  the selected version plus schema v1/PICO-8/protocol metadata compatible with
  the plugin constants before atomic activation;
- cosign/Sigstore verification is optional and documented only (plugins do
  not add mandatory cosign tooling in Phase 13);
- if the newest eligible release lacks the required host archive,
  `checksums.txt`, or checksum entry, skip to the next lower eligible patch;
  if no candidate is usable, fall back to the pinned/bundled/last-good
  binary. A checksum/signature/version mismatch never activates the bad
  binary; explicit updates return an error while automatic paths retain the
  last-good/baseline binary.

### OD-8: Failure, offline, prerelease, and yanked-release semantics

**Resolved:** stable-only selection with quiet fallback and logging:

- exclude drafts, prereleases (`prerelease: true`), non-`vX.Y.Z` tags,
  malformed versions, series/floor mismatches, and releases without required
  host assets;
- no prerelease/nightly channel in Phase 13;
- on API/network/timeout/rate-limit/malformed-response failure, use valid
  cached metadata and a verified cached binary if available; otherwise fall
  back to the pinned/bundled baseline; log/warn once per session/failure and
  never block startup or retry in a loop;
- retry discovery on the next TTL/manual update command; if a cached release
  was deleted/unpublished/yanked, keep using the already verified cached
  binary until a safe newer/fallback resolution is available and never install
  partial/unverified downloads;
- duplicate tags/pagination use deterministic highest-patch selection among
  valid stable entries; release asset names from API metadata may be used to
  skip incomplete candidates per OD-7.

### OD-9: User-facing configuration, commands, and status

**Resolved:** user-facing names and behavior:

- **Neovim:**
  - `server_version = "latest-patch"` default; exact SemVer strings retain
    exact-pin behavior; `auto_download = false` disables network
    checks/downloads and uses the pinned baseline/exact version from cache;
    `cmd`/`PATH` overrides keep highest precedence.
  - `:PicoLSPUpdate` resolves/installs the latest compatible patch (or exact
    configured version) and restarts clients; notification/log includes the
    actual resolved version.
  - `:PicoLSPInfo`, `:checkhealth picolsp`, and status/log messages expose the
    resolved server version, source (cmd/path/cache/download/bundled), and
    compatible series.
- **VS Code:**
  - setting `picolsp.serverUpdatePolicy` with values `"patch"` (default) and
    `"bundled"` (opt out, no runtime downloads/checks); `picolsp.binaryPath`
    remains the highest-precedence exact override.
  - command `PicoLSP: Update Server` resolves/installs the latest compatible
    patch, swaps atomically, and restarts active clients.
  - **Show Version Info**, status/log output expose resolved server version,
    source (binaryPath/cache/bundled), and compatible series.
- Both plugins document the one-time `0.6.1` bootstrap migration (existing
  `v0.6.0` users must install the new plugin release once) and opt-out/pin
  examples; update README/CHANGELOG/AGENTS and compatibility docs.

### OD-10: Bootstrap, release process, and versioning policy

**Resolved:**

- Both standalone plugin repositories cut a one-time `0.6.1` release
  introducing Phase 13 while declaring compatible server series `0.6` and
  keeping `MIN_SERVER_VERSION = 0.6.0` / baseline `0.6.0` unless a server
  series/minimum change is separately required.
- After that release, server `0.6.x` patch releases require no plugin release
  or pin bump. Server `0.7.0`/`1.0.0` (or any protocol/minimum bump) requires
  new plugin releases adopting the new series (for example plugin `0.7.0`
  declaring server series `0.7`).
- Plugin self-update remains out of scope.
- Update `docs/RELEASING.md` / plugin `AGENTS.md` / `CHANGELOG.md` /
  `README.md` to remove per-server-patch plugin bump assumptions, document the
  new release checklist/verification, and record bootstrap verification for
  both plugins.

## 3. Vocabulary and version model

- **Server version:** SemVer `MAJOR.MINOR.PATCH` without leading `v`; release
  tag is `vMAJOR.MINOR.PATCH` in `asimmons91/picolsp`. Stable releases have
  no prerelease suffix; pre-1.0 patches are fixes only per
  [`RELEASING.md`](../RELEASING.md) §1.
- **Server series:** `MAJOR.MINOR` (for example `0.6`), declared by the
  plugin's `COMPATIBLE_SERVER_SERIES` constant and validated against
  `MIN_SERVER_VERSION`/`PINNED_SERVER_VERSION` (OD-1).
- **Compatible patch:** a stable, published, non-draft/non-prerelease server
  release with the same series, version `>= MIN_SERVER_VERSION`, asset
  availability for the host platform (OD-7), and no prerelease/metadata
  suffix. Only numeric SemVer comparison is used (`0.6.10 > 0.6.9`); no
  lexical sorting.
- **Baseline server:** `PINNED_SERVER_VERSION`, used as Neovim's
  default/offline fallback and VS Code's bundled baseline. The baseline is
  always a valid fallback even when no network/discovery is available.
- **Exact pin:** an explicit user-selected server version/`binaryPath`/`cmd`
  that disables automatic selection for that runtime
  ([OD-2](#od-2-default-behavior-opt-out-and-exact-pin-semantics),
  [OD-9](#od-9-user-facing-configuration-commands-and-status)).
- **Candidate metadata:** validated discovery result containing series,
  stable version, release tag, and asset/base URL data; cached per OD-5/OD-6.

Example selection table for a plugin declaring series `0.6`, baseline
`0.6.0`, and lower bound `0.6.0`:

| Published server release | Eligible for plugin `0.6.x`? | Why |
|---|---:|---|
| `v0.6.0` | Yes (baseline) | Same series, stable |
| `v0.6.1` | Yes | Latest same-series patch |
| `v0.6.2` | Yes | Highest same-series patch |
| `v0.6.10` | Yes | Numeric SemVer: `10 > 2` |
| `v0.6.3-rc.1` | No | Prerelease |
| draft `v0.6.4` | No | Draft release |
| `v0.7.0` | No | Feature/minor release; new plugin release required |
| `v1.0.0` | No | Major release; new plugin release required |
| `v0.5.99` | No | Different/older series |

## 4. Discovery and candidate selection

1. Resolve the plugin's declared compatible series (OD-1), lower bound, and
   exact-pin/opt-out state (OD-2/OD-9).
2. If exact pin, `"bundled"` policy, `auto_download = false`, or
   `cmd`/`PATH`/`binaryPath` override is active as applicable, skip discovery
   and use the selected exact/baseline/bundled/cached behavior.
3. Reuse valid cached discovery metadata if within the 24h TTL (OD-5/OD-6);
   otherwise fetch the release listing from the GitHub Releases API endpoint
   in OD-5. Follow pagination within the bounded request budget; no auth
   token or custom URL is required/allowed by default.
4. Validate the response structurally (JSON list/object shape, tag strings,
   `draft`/`prerelease` booleans, assets array when present); reject malformed,
   truncated, rate-limited, or unexpected data and follow OD-8 fallback.
5. Filter candidates:
   - exclude drafts, prereleases, and non-`vMAJOR.MINOR.PATCH` tags;
   - require matching `MAJOR.MINOR` series and `PATCH` numerically compared;
   - require `version >= MIN_SERVER_VERSION`;
   - exclude candidates lacking the required host platform archive or
     `checksums.txt`/checksum entry when asset metadata is available, or skip
     on missing asset/checksum per OD-7;
   - never consider a lower patch as an "update" over a newer verified cached
     patch (no automatic downgrade).
6. Select the highest eligible patch deterministically. If none exists,
   retain the current/baseline/bundled server.
7. Persist successful metadata according to OD-6; never persist failed
   validation as valid metadata.
8. Compare selected version with the already cached/installed latest version.
   Download only if missing or newer; activate according to OD-3.

Discovery failures are non-fatal and must not produce repeated warnings on
every event; see OD-3/OD-8.

## 5. Download, verification, caching, and activation

### 5.1 Release asset contract

For selected server version `<version>` and target `(goos, goarch)`:

- Base URL:
  `https://github.com/asimmons91/picolsp/releases/download/v<version>/`
- Asset name: `picolsp_<version>_<goos>_<goarch>.tar.gz` for `linux`/`darwin`
  and `.zip` for `windows`, for `amd64`/`arm64` (same naming and
  `checksums.txt` contract as [PHASE_8.md](PHASE_8.md) §3.1 and
  [RELEASING.md](../RELEASING.md) §2.1).
- Download `checksums.txt` from the same release tag, parse exact
  `<64-hex-sha256>  <filename>` entries, require an entry for the archive
  name, compute SHA-256 of the downloaded archive, and refuse on
  missing/mismatched entries.
- Extract the archive with root-path containment checks (no writes outside
  staging directory, no traversal/symlink escape), verify the extracted
  `picolsp`/`picolsp.exe` entry when covered by `checksums.txt`, set
  executable permissions on Unix, and run `version --json` validation before
  activation (OD-7).
- Install atomically: staging directory → rename into versioned cache with
  backup/rollback on failure, cleanup of temp artifacts, and lock/single-flight
  behavior per OD-6.
- Never run a binary downloaded into a temporary directory or with a
  mismatched/unverified checksum/version. Never mutate a user-managed `cmd`,
  `picolsp.binaryPath`, or `PATH` binary.

### 5.2 Resolution order

- **Neovim:** explicit `opts.cmd` → `picolsp` on `PATH` → for
  `server_version = "latest-patch"` with `auto_download = true`: cached
  verified latest compatible patch → auto-download latest compatible patch
  (falling back to the pinned baseline from cache or download when discovery
  fails) → cached pinned baseline → error with actionable guidance. With
  `auto_download = false`, no network/discovery runs and the plugin uses the
  cached pinned baseline (for `"latest-patch"`) or cached exact version. An
  exact `server_version` skips discovery and uses/downloads only that exact
  version when `auto_download = true`.
- **VS Code:** non-empty `picolsp.binaryPath` → cached verified latest
  compatible patch → bundled VSIX baseline binary → clear error/notification.
  `picolsp.serverUpdatePolicy = "bundled"` skips runtime download/check
  behavior.

In both plugins, an explicit user override remains authoritative and disables
automatic network selection. A network/discovery/download/validation failure
must fall back to a usable cached/pinned/bundled binary where available; an
explicit update command reports failure without deleting the last good
binary.

### 5.3 Activation and rollback

- Newly installed versions activate on the next server start/restart for
  automatic downloads, or immediately with active-client restart for explicit
  update commands (OD-3).
- Keep the previous verified binary until the new binary passes verification
  and the atomic swap succeeds; restore it if swap/validation fails.
- Cache pruning must never remove the currently selected, baseline, or
  explicit-pin binary before a newer verified binary is active; retain at most
  the active, previous verified, and baseline versions (OD-6).
- No automatic downgrade based on runtime errors; recovery is via explicit
  pin/update command or a newer patch release (rollback/yank policy remains
  in [RELEASING.md](../RELEASING.md) §3).

## 6. Neovim plugin requirements (`asimmons91/picolsp.nvim`)

- `lua/picolsp/config.lua`:
  - add `COMPATIBLE_SERVER_SERIES = "0.6"` validated against
    `MIN_SERVER_VERSION`/`PINNED_SERVER_VERSION` (OD-1);
  - make `server_version` default `"latest-patch"`, accept exact SemVer pins,
    and update validation/`auto_download` semantics per OD-2/OD-9;
  - keep `MIN_SERVER_VERSION`, `PINNED_SERVER_VERSION`, protocol/PICO-8
    constants consistent; update tests/docs.
- `lua/picolsp/download.lua`:
  - add GitHub Releases API discovery/filtering/caching using injectable
    `deps` (`http_get`/file/JSON/semver helpers) so tests run offline;
  - reuse existing exact-version verified download/checksum/lock path; add
    selected-version resolution used by `ensure`/`update`;
  - verify extracted binary/version JSON and candidate fallback per OD-7.
- `lua/picolsp/binary.lua` / `init.lua`:
  - resolve latest compatible patch for `"latest-patch"` before cache/download
    lookup; honor exact pins and `auto_download = false` (pinned/exact cached
    only, no network/discovery);
  - preserve `cmd` → `PATH` → cache → download precedence and fallback;
  - implement async startup check once per session/TTL, non-blocking
    download/activation-next-restart lifecycle, and no lingering timers/loops
    (OD-3);
  - `:PicoLSPUpdate` resolves/installs the latest compatible patch (or exact
    configured version), swaps and restarts clients immediately, and reports
    the actual resolved version;
  - update `:PicoLSPInfo`/health/status/log output per OD-9.
- Tests (headless, no live network):
  - config resolution/validation for `"latest-patch"`/exact/opt-out and series
    consistency;
  - release-list fixtures select correct patch and reject wrong series,
    prerelease, draft, malformed, incomplete-asset, and disabled candidates;
  - checksum/path-traversal/download failure/atomic swap/rollback/stale-lock
    tests reuse existing downloader test patterns;
  - fake-time TTL/cache/offline/startup-async activation tests;
  - real-server integration gated on downloaded test binaries verifies
    end-to-end latest-patch selection/update/fallback;
  - README/CHANGELOG/AGENTS updates including one-time `0.6.1` bootstrap
    migration note and updated background-update constraint.

## 7. VS Code extension requirements (`asimmons91/picolsp-vscode`)

- `src/` runtime update module (for example `serverUpdate.ts` / downloader):
  - resolve compatible series/latest patch via GitHub Releases API discovery
    (OD-5) with 24h TTL metadata/cache and offline/fallback handling
    (OD-6/OD-8);
  - download/verify platform archive into `context.globalStorageUri` using
    Node `fetch`/`fs`/`crypto`/zlib archive readers (port/reuse
    `scripts/archive.mjs` and checksum logic from
    `scripts/server-release.mjs`; no shell dependency on `tar`/`unzip`);
  - perform atomic versioned cache install/cleanup/lock behavior, checksum
    verification, extracted binary/version JSON validation (OD-7);
  - never modify `picolsp.binaryPath` or a user-managed binary.
- `src/settings.ts` / `package.json`:
  - add `COMPATIBLE_SERVER_SERIES` constant and
    `picolsp.serverUpdatePolicy` setting/schema with `"patch"` default and
    `"bundled"` opt-out (OD-1/OD-2/OD-9), keeping `EXTENSION_VERSION`,
    `MIN_SERVER_VERSION`, `PINNED_SERVER_VERSION`, protocol constants synced;
  - keep `binaryPath` highest-precedence exact override and validate cached
    binary before use.
- `src/binary.ts` / `src/client.ts` / `src/extension.ts`:
  - resolution order per §5.2 and bundled fallback on offline/failure;
  - async startup/activation check/download per OD-3, no activation/LSP start
    blocking; activate newly downloaded patch on next extension/LSP
    start/restart; `PicoLSP: Update Server` activates immediately and restarts
    active clients;
  - version info/status/log output exposes resolved version, source, and
    series per OD-9; preserve existing compatibility checks against
    `MIN_SERVER_VERSION`/protocol versions.
- `src/test/` unit tests and extension-host integration:
  - inject fetch/cache/clock/platform for series filtering,
    prerelease/draft/non-SemVer/incomplete-asset rejection, checksum mismatch/
    missing entry, archive traversal, extracted binary/version validation,
    atomic install/rollback/prune, offline fallback, settings/default/override
    precedence, update command/restart/status/log behavior;
  - extension-host integration against gated real/fake server assets verifies
    bundled fallback, cached update selection, `binaryPath` precedence,
    commands/info/log output, and no network-failure crash;
  - README/CHANGELOG/AGENTS locked-contract updates and setting docs,
    including migration/security/offline details.

## 8. Server repository and release-process impact

- No `cmd/picolsp`, `internal/*`, LSP protocol, schema, catalog, fixture, or
  PICO-8 target changes are expected from Phase 13.
- Per OD-5, the server release workflow/`.goreleaser.yaml` assets remain
  unchanged (no update manifest); existing archives, `checksums.txt`,
  Cosign signature bundle, and SBOM remain the release contract.
- Update [RELEASING.md](../RELEASING.md) §3 release checklist:
  - server patch releases no longer require plugin `PINNED_SERVER_VERSION`
    bumps or plugin releases once the plugin release supports the series;
  - server minor/major releases require plugin releases adopting the new
    series, with compatibility/minimum-server checks;
  - one-time bootstrap plugin `0.6.1` release procedure and post-release
    verification of automatic patch selection/fallback;
  - record release verification results for the bootstrap and subsequent
    patch release.
- Update `docs/ROADMAP.md`, `AGENTS.md` (source-of-truth and plugin locked
  constraints for OD-3/OD-4), this spec status/change log, and relevant plugin
  README/CHANGELOG/AGENTS files.

## 9. Security and failure model

| Threat / failure | Required control |
|---|---|
| Forged/malicious release tag or discovery response | Only official `asimmons91/picolsp` repo releases, strict `vX.Y.Z` SemVer validation, no arbitrary URLs/user-supplied endpoints; verify checksums from the same release |
| Tampered archive/download (MITM/corrupt) | HTTPS, exact archive-name entry in `checksums.txt`, SHA-256 match, fail closed; cosign remains optional/documented |
| Malicious archive entries/path traversal/symlink | Extract into fresh staging dir with root containment checks; reject escaping paths |
| Wrong/fake binary | Verify extracted binary checksum when present and run `version --json` (`serverVersion`, schema, PICO-8 target, protocols) before activation |
| Cache poisoning/TOCTOU/concurrent installs | Versioned immutable directories, atomic staging/rename, lock/single-flight, permission validation, stale temp cleanup, verify before rename |
| Downgrade/replay of old patch | Highest patch only, no auto-downgrade, stable/non-draft filter; explicit pin required for older versions |
| API rate limit/malformed/offline response | 24h TTL/ETag cache, bounded timeout, structural validation, fallback to last-known verified cache/pinned/bundled; no startup block/loop |
| Release yanked/deleted after cache | Keep last verified cached binary or re-resolve; never execute partial/unverified download; document yank handling |
| Secret leakage/auth | No token storage/network requirement by default; do not log credentials |
| Disk exhaustion/permissions | Prune old versions, clean temp dirs, surface one actionable error, keep baseline working |

Additional invariants:

- JSON/HTTP/archive/version metadata is untrusted input: validate types,
  lengths, allowed schemes/hosts, paths, and semver before use.
- No shell string interpolation of remote data; use argument-vector process
  calls where subprocesses are unavoidable (Neovim curl/tar/unzip path), with
  fixed URLs and staged paths.
- Explicit update commands fail loudly; automatic paths fall back quietly
  with one log/warning and never terminate the LSP client.

## 10. Documentation and configuration impact

Update all user-visible docs consistently:

- Neovim README/CHANGELOG/AGENTS: compatible series, `latest-patch` default,
  exact pin/opt-out (`auto_download = false`), `:PicoLSPUpdate`/
  `:PicoLSPInfo`/health output, offline fallback, migration from `v0.6.0`
  requiring one plugin update, cache layout, security/checksum details, and
  updated startup-update constraint.
- VS Code README/CHANGELOG/AGENTS: runtime download contract change,
  `picolsp.serverUpdatePolicy` names/defaults, bundled fallback, `PicoLSP:
  Update Server`, version info/status, cache location, offline/failure
  behavior, migration note, packaging/verification impact, and updated
  runtime-download contract.
- Server docs: `docs/specs/PHASE_13.md` status/implementation record,
  `docs/ROADMAP.md`, `AGENTS.md` source-of-truth/locked-constraint updates,
  `docs/RELEASING.md` release checklist and verification records, and
  `CHANGELOG.md` only if user-visible server/release behavior changes.
- Keep docs concise, wrapped near 80 columns, no timelines/effort estimates,
  and link authoritative spec sections rather than duplicating tables.

## 11. Verification and test matrix

All automated tests must run without live network/GitHub access by injecting
HTTP/clock/platform/filesystem deps or fixture release responses; gated
real-release integration tests may run in CI/release checks.

### 11.1 Selection/discovery

- Plugin series `0.6`, baseline `0.6.0`: releases `0.6.0`, `0.6.1`, `0.6.2`,
  `0.6.10`, incomplete `0.6.11` (missing host archive/checksum entry),
  `0.7.0`, `1.0.0`, `0.6.3-rc.1`, draft `0.6.4`, and malformed tags → selects
  `0.6.10`, skipping the incomplete candidate; never selects
  `0.7.0`/`1.0.0`/prerelease/draft/malformed.
- No eligible newer release → keeps baseline/cached version; no downgrade.
- Exact pin/opt-out/`binaryPath`/`cmd`/`PATH` → no network check and exact/
  selected binary used as specified.
- Below-floor or wrong-series versions excluded.
- API 403/429/timeout/500, malformed JSON, empty/truncated pages, pagination
  limits, duplicate tags, cache TTL expiry/ETag reuse, concurrent checks.
- Prerelease/draft/deleted/yanked entries never activate; deterministic
  ordering for tie/duplicate cases.

### 11.2 Download/integrity/cache

- Successful download verifies `checksums.txt` exact asset entry, SHA-256,
  extraction, permissions, extracted binary/version JSON, and atomic cache
  install.
- Missing entry, mismatched hash, truncated archive, traversal/symlink
  archive, missing binary at root, invalid extracted binary/version mismatch
  → fail closed; last-good/baseline remains usable; temp files cleaned.
- Concurrent install attempts/lock contention/stale lock/partial failure
  rollback; no writes outside plugin cache/global storage.
- Cache prune keeps active/baseline/current pin and does not prune before
  verified newer activation; TTL/offline metadata behavior on both plugins.

### 11.3 Neovim

- Config resolution/default `latest-patch`/exact pin/opt-out validation;
  `cmd`/`PATH` precedence still wins; no network when explicit override is
  active; `auto_download = false` disables network checks/downloads.
- Fake HTTP release list/download proves latest patch resolved, checksum/
  version verified, cache path/download update path selected; `:PicoLSPUpdate`
  switches to new patch and reports actual version; failure preserves old
  binary and returns error; `:PicoLSPInfo`/health/statusline show selected
  source/version/series per OD-9.
- Startup async/TTL/next-restart activation and cleanup per OD-3; no loops/
  timers left running; no startup failure on offline.
- Real-server integration on gated binaries: existing exact-pin behavior,
  latest-patch selection, feature/minor exclusion/fixture, fallback; headless
  matrix remains Neovim `0.11.7`/`0.12.7`/`0.13.0`.

### 11.4 VS Code

- Unit tests for resolver/downloader/cache/settings with mocked fetch/clock/
  platform/fs; resolution order `binaryPath` > cached > bundled; default
  `"patch"` and `"bundled"` policy; runtime download verified/atomic/fallback;
  update command/status/version info/log output; all six target asset
  mappings.
- Extension-host smoke/integration against released or local fixture assets:
  first-run bundled fallback offline, cached patch selected when present,
  explicit override wins, update command/restart/messages work, existing
  language/client/save/lint/format behaviors remain green.

### 11.5 Release/process

- `mise run check`, `mise run test`, `go test ./...`, `go vet ./...` unchanged.
- Plugin suites: Neovim headless tests and VS Code typecheck/build/unit/
  extension-host tests pass; server release workflow unchanged per OD-5.
- Bootstrap verification: one-time plugin `0.6.1` release installed from a
  clean environment auto-selects a newer same-series server patch (for
  example plugin baseline `0.6.x` selecting server `0.6.(x+1)`), verifies
  checksum/version, propagates version to the LSP client, falls back offline,
  and ignores a higher feature/major server release; record in
  `docs/RELEASING.md` and plugin changelogs.

## 12. Implementation work packages

1. **Lock and record resolved decisions (done in this spec):** update §2 with
   chosen options, update locked constraints in both plugin AGENTS and
   source-of-truth docs.
2. **Shared discovery/selection fixtures and safety contract:** define release
   response fixtures, SemVer filter, cache metadata format, URL/asset mapping,
   and failure matrix (implemented independently in Lua/TypeScript; no new
   cross-repo shared runtime dependency).
3. **Neovim plugin implementation:** config/constants, discovery/download/
   cache/update lifecycle, binary resolution/fallback, commands/info/health,
   headless/integration tests, README/CHANGELOG/AGENTS.
4. **VS Code implementation:** runtime downloader/verifier/cache under global
   storage, settings/manifest/command/status/notifications, activation
   fallback/lifecycle, unit + extension-host tests, README/CHANGELOG/AGENTS
   and locked-contract update.
5. **Server/release docs and metadata:** release workflow unchanged; update
   `RELEASING.md` checklist/policy, `ROADMAP.md`/`AGENTS.md`/spec status/
   change log.
6. **Bootstrap and verification:** publish/test one-time plugin `0.6.1`
   release(s), verify automatic same-series patch update and feature/major
   exclusion, fallback/failure behavior, record verification in both repos
   and `docs/RELEASING.md`.

## 13. Exit criteria

- OD-1 through OD-10 behavior is implemented and recorded consistently in
  both plugins and affected server/plugin docs; plugin AGENTS locked
  constraints are updated consistently.
- Both plugins' declared compatible-series behavior is implemented and tested:
  - auto-selection picks the highest stable same-series patch `>=`
    `MIN_SERVER_VERSION` and never selects prerelease/draft/non-SemVer/
    incomplete/feature/minor/major tags;
  - exact pins/`cmd`/`PATH`/`binaryPath`/opt-out semantics work exactly as
    specified;
  - discovery/cache/download/checksum/extraction/binary+version validation/
    atomic-install/offline fallback and security failure cases pass automated
    tests;
  - update lifecycle/commands/notifications/status/version reporting match
    the spec and do not block editor startup or leak background loops.
- A one-time bootstrap plugin `0.6.1` release is verified to pick up a newer
  same-series server patch without a new plugin release, while a server
  feature/minor/major release requires and is handled by a new plugin release;
  verification is recorded in `docs/RELEASING.md`/plugin records.
- Server release checklist/docs state that server patch releases no longer
  require plugin pin/release bumps once the compatible series is supported;
  server minor/major release procedure requires plugin release adoption.
- Existing server and plugin CI/quality gates remain green; no protocol,
  schema, LSP behavior, PICO-8 target, or unrelated plugin behavior changes.

## 14. Deferred and follow-up candidates

- Automatic plugin self-update or plugin update checking (outside plugin
  managers/VSIX releases).
- Pre-release/nightly/opt-in update channels or channel switching.
- Multiple concurrently supported server series per plugin or user-defined
  version ranges beyond the declared series/exact pin.
- Signed update manifest/TUF-style metadata, mandatory cosign verification in
  plugins, or plugin-side Sigstore libraries.
- Enterprise mirror/proxy/offline registry configuration or authenticated
  GitHub API support.
- Automatic rollback to previous server after runtime failure or automatic
  selection of server feature/minor releases (explicitly non-goal unless a
  future phase reopens it).
- Telemetry/analytics, background update daemons/loops, or marketplace
  publishing changes for VS Code plugins.

## Implementation record (2026-12-26)

- **Server docs/release policy:** updated `docs/RELEASING.md` policy/checklist
  for compatible-series auto-updates (server patches no longer require plugin
  pin/release bumps once the series is supported; feature/minor/major or
  protocol/min changes require plugin releases), `docs/ROADMAP.md`,
  `AGENTS.md`, and this spec status/record. No server runtime, protocol,
  schema, catalog, fixture, or release-workflow changes were required.
- **Neovim (`asimmons91/picolsp.nvim`):** added
  `COMPATIBLE_SERVER_SERIES = "0.6"` and default
  `server_version = "latest-patch"` with exact pin/`auto_download = false`
  opt-out, GitHub Releases API discovery/filtering/24h metadata cache/stale
  fallback, cached highest-patch resolution, incomplete-candidate skip,
  SHA-256 + safe extraction + extracted `version --json` validation, cache
  retention (active/baseline/one previous), non-blocking scheduled startup
  check with next-restart activation, `:PicoLSPUpdate` immediate
  resolve/install/restart with actual version reporting, and
  `:PicoLSPInfo`/health series/source/version output; added Phase 13 unit
  tests (including bounded API pagination) and updated README/CHANGELOG/AGENTS.
  Headless suite: 56 passed; real-server integration with released test
  binaries: 63 passed.
- **VS Code (`asimmons91/picolsp-vscode`):** reversed the no-runtime-download
  contract and added `COMPATIBLE_SERVER_SERIES = "0.6"`,
  `picolsp.serverUpdatePolicy` (`patch` default/`bundled` opt-out), runtime
  GitHub Releases API discovery/24h cache, verified Node-only archive
  extraction (no external `tar`/`unzip`), SHA-256 + extracted `version --json`
  validation, `globalStorageUri` versioned cache with atomic locking/install/
  rollback/retention, `binaryPath` > cached patch > bundled fallback,
  `PicoLSP: Update Server` command with client restart, async activation
  check for next-start activation, version-info/log series/policy/source
  reporting, unit/server-update tests (including bounded API pagination), and
  README/CHANGELOG/AGENTS updates. Local `npm test` (`tsc`, esbuild, 36 vitest
  tests) passed; extension-host smoke/integration passed and was updated for
  new version-info fields.
- **Bootstrap releases:** one-time plugin `0.6.1` releases for the standalone
  Neovim and VS Code plugins were published alongside server `v0.6.2`, with
  asset/install and live Neovim latest-patch discovery/download verification
  recorded in `docs/RELEASING.md`.

## 15. Change log

- 2026-12-26: Initial Phase 13 draft spec: same-series automatic server
  bugfix updates for standalone Neovim/VS Code plugins, release-series
  policy, proposed discovery/download/verification/cache/lifecycle design,
  security/test matrix, work packages, exit criteria, and blocking open
  decisions OD-1 through OD-10.
- 2026-12-26: Resolved OD-1 through OD-10: explicit
  `COMPATIBLE_SERVER_SERIES` constant with `MIN_SERVER_VERSION` floor;
  default-on patch following with exact-pin/opt-out semantics; async
  startup checks with next-restart activation and immediate explicit update
  command; VS Code verified runtime downloader with `globalStorageUri` cache
  and bundled fallback; GitHub Releases API discovery; versioned cache keeping
  active + previous/baseline with 24h TTL; mandatory SHA-256 + extracted
  binary/version JSON validation with candidate skip and baseline fallback;
  stable-only quiet fallback/no prerelease channel; Neovim
  `server_version = "latest-patch"` / VS Code
  `picolsp.serverUpdatePolicy = "patch" | "bundled"` and
  `PicoLSP: Update Server`; one-time plugin `0.6.1` bootstrap releases for
  server series `0.6`. Updated status to Provisional (implementation
  pending).
- 2026-12-26: Implemented Phase 13 across the standalone Neovim and VS Code
  plugins and updated release policy/docs; spec status is Stable. Published
  bootstrap plugin `0.6.1` releases and server `v0.6.2`, with verification
  recorded in `docs/RELEASING.md`.

## 16. Resolved decision log

- 2026-12-26: All OD-1 through OD-10 resolved as recorded in §2; status
  changed from Draft to Provisional. No server runtime/protocol/config/schema
  or release-workflow changes result from these decisions; standalone plugin
  implementation and one-time `0.6.1` bootstrap releases remain to be done.
- 2026-12-26: Implementation completed across both standalone plugins and
  server release policy/docs; status changed to Stable. Bootstrap plugin
  `0.6.1` releases and server `v0.6.2` were published and verified.
