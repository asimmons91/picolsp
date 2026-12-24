# Phase 7 — Editor Plugins and Custom Protocol

**Status:** Stable (Phase 7 implemented; see §10)
**Phase:** 7
**Target PICO-8 version:** 0.2.7
**Related docs:** [IDEA.md](../IDEA.md), [ROADMAP.md](../ROADMAP.md),
[PHASE_2.md](PHASE_2.md), [PHASE_6.md](PHASE_6.md),
[PROTOCOL.md](../PROTOCOL.md)

## 1. Purpose and scope

Phase 7 makes PicoLSP easy to set up in Neovim and VS Code while keeping the
server editor-agnostic:

- the optional, capability-negotiated budget protocol (`docs/PROTOCOL.md`):
  push notification `picolsp/budget` and pull command `picolsp.getBudget`,
  built on the Phase 2 budget snapshots;
- the Neovim plugin (first owned plugin) under `editors/neovim/`;
- the VS Code extension (second) under `editors/vscode/`;
- shared language-ID/opt-in behavior, status/command/log surfaces, version
  compatibility checks, download/update behavior, and plugin tests/packaging.

Both plugins are **thin adapters**: no language logic, no duplicated config
model (repo-shared settings remain `.picolsp.json`; plugin settings map onto
the server's `picolsp` section), no run/export/asset tooling. With the custom
budget protocol disabled, the standard LSP code lens/diagnostics/hover remain
complete budget feedback. Server remains fully functional without either
plugin.

## 2. Custom budget protocol (`docs/PROTOCOL.md`)

### 2.1 Names, negotiation, and capabilities

- Protocol version: integer `1` (namespace `picolsp`).
- **Client capability** (in `initialize` params):
  ```json
  "capabilities": {
    "experimental": {
      "picolsp": {
        "budget": { "versions": [1], "notifications": true }
      }
    }
  }
  ```
  `versions` is a non-empty array of supported protocol versions;
  `notifications` requests push updates.
- **Server capability** (in `InitializeResult.capabilities.experimental`):
  ```json
  "experimental": {
    "picolsp": {
      "budget": { "versions": [1], "notifications": true }
    }
  }
  ```
- **Negotiation:** compute the highest version in the intersection of client
  and server version lists. If the client capability is absent/invalid, no
  version is common, or server config `experimental.budgetNotifications` is
  `false`: no custom capabilities are advertised (`executeCommand` entry
  omitted), no custom messages are sent, standard LSP only. Otherwise (common
  version and config enabled; config default `true`; Phase 2 reserved key
  becomes active with schema default updated):
  - advertise `executeCommandProvider: { "commands": ["picolsp.getBudget"] }`
    (merge with any other commands if present);
  - send `picolsp/budget` notifications only when the client set
    `notifications: true`; if `notifications` is false, the pull command
    remains available but no push notifications are sent.
- Plugins treat unknown fields as compatible; servers/plugins ignore unknown
  JSON keys. Additive optional fields remain within v1; breaking changes bump
  `protocolVersion`/version list.

### 2.2 Budget snapshot payload

```json
{
  "protocolVersion": 1,
  "state": "updated",
  "unit": {
    "uri": "file:///work/game.p8",
    "name": "game.p8",
    "kind": "cart"
  },
  "tokens": {
    "used": 7420, "limit": 8192, "remaining": 772, "over": 0,
    "level": "ok"
  },
  "characters": {
    "used": 41200, "limit": 65535, "remaining": 24335, "over": 0,
    "level": "ok"
  },
  "warningThreshold": 90,
  "contributors": [
    {
      "label": "Tab 1 (init)", "kind": "cart-tab",
      "uri": "file:///work/game.p8", "tab": 0,
      "tokens": 3000, "chars": 18000
    },
    {
      "label": "lib.lua", "kind": "file",
      "uri": "file:///work/lib.lua",
      "tokens": 4420, "chars": 23200
    }
  ]
}
```

- `unit.kind`: `"cart"` (`.p8` cartridge) or `"standalone"` (standalone
  `.lua` unit). `unit.name` is the file basename. `unit.uri` is the unit's
  document URI (canonical `file://` URI).
- `remaining = max(limit - used, 0)`, `over = max(used - limit, 0)`.
- `level`: `"limit"` when `used > limit`; `"warning"` when not over limit,
  budget warnings are enabled, and `used*100 >= limit*warningThreshold`;
  otherwise `"ok"`.
- `contributors`: exactly the Phase 2 breakdown entries (sorted by tokens
  desc, chars desc, label asc, key asc; nonzero contributions only); `tab` is
  the 0-based tab ordinal present only for `kind: "cart-tab"`.
- `state: "removed"`: sent/returned when a unit is deleted/closed or ceases
  to have a budget context; payload contains only `protocolVersion`, `state`,
  `unit`; plugins delete the stored snapshot for that URI.

### 2.3 Notification, pull command, lifecycle

- **Notification `picolsp/budget`** (server → client, params = snapshot):
  pushed when a unit's snapshot is first analyzed/changed (budget, breakdown,
  levels, contributors), when a unit is removed (`state: "removed"`), and
  after config/meta changes affecting it. Updates are coalesced per analysis
  pass, skipped when the serialized snapshot is unchanged, and sent only for
  units whose state changed. Plugins store the latest snapshot per
  `unit.uri`.
- **Command `picolsp.getBudget`** (client → server via
  `workspace/executeCommand`): argument array `[{"uri": "<document URI>"}]`;
  response `{"protocolVersion": 1, "snapshots": [BudgetSnapshot...]}`:
  - `.p8` cart document → `[snapshot]` for that cart;
  - `.lua` included by parent carts → snapshots of each parent cart sorted by
    `unit.uri` ascending (no `removed` entries);
  - configured standalone `.lua` (not included by any cart) → its own
    snapshot;
  - binary cart, unrelated/inert `.lua`, unknown URI → empty `snapshots`;
    invalid/missing argument → JSON-RPC `InvalidParams`.
  Pull does not force analysis for unopened unrelated documents beyond what
  the workspace snapshot already knows; open documents are always analyzed.
- Ordering: notifications are ordered per unit as emitted; plugins override
  stored state by latest `unit.uri`. Protocol is read-only display data; no
  client → server budget mutations.

## 3. Shared language IDs, attachment, and opt-in behavior

- `.p8` documents always use language ID/filetype **`pico8`**.
- Standalone PICO-8 `.lua` opt-in uses **`pico8-lua`** as explicit language
  ID/filetype (or server-side `files.standaloneLuaGlobs` matching).
- Neovim's default `lua_attachment = "auto"` detects `.lua` files inside a
  `.p8` workspace (a `.p8` cart in the same directory or an ancestor) as
  `pico8-lua`, so PicoLSP attaches and `lua_ls` does not in PICO-8 projects;
  `.lua` outside a `.p8` workspace remains `lua` for `lua_ls`. Included `.lua`
  files opened as `pico8-lua` remain parent-cart-only.
- Plain `lua` documents:
  - included by a discovered cart → analyzed in parent cart context
    (diagnostics on the `.lua` document; budget via parent carts' snapshots);
  - neither included nor opted-in → server inert (no diagnostics/features);
  - plain `lua` `didOpen` never opts a file into standalone mode.
- Plugins attach the server to:
  - all `pico8` buffers;
  - all `pico8-lua` buffers (explicit opt-in even without Pico-8 workspace
    markers; standalone unit);
  - `lua` buffers only when attachment is enabled and the buffer belongs to a
    Pico-8 project (see plugin options below); unrelated `.lua` files remain
    untouched for other Lua tooling. No content sniffing in server or plugins.
- Opt-in mechanisms:
  - Neovim: automatic workspace `.lua` detection under `lua_attachment =
    "auto"`, filetype `pico8-lua` (via `ftdetect`/filetype rules or
    `:PicoLSPEnableLua`), `files.standaloneLuaGlobs` config;
  - VS Code: language mode `pico8-lua` via `files.associations` or
    `Pico-8: Enable for this Lua File` command, `files.standaloneLuaGlobs`.

## 4. Neovim plugin (`editors/neovim/`)

### 4.1 Structure and requirements

- Minimum **Neovim 0.11+**; uses built-in `vim.lsp.config()`/`vim.lsp.enable()`
  and `vim.system`; no dependency on `nvim-lspconfig`, Mason, or statusline
  plugins.
- Layout: `README.md`, `plugin/picolsp.lua` (load guard), `ftdetect/picolsp.lua`
  (bootstrap-safe `.p8`/workspace `.lua` detection), `lua/picolsp/init.lua`,
  `config.lua`, `binary.lua`, `download.lua`, `filetype.lua`, `statusline.lua`,
  `commands.lua`, `health.lua` (`:checkhealth`), `tests/minimal_init.lua` and
  headless test specs. README includes a LazyVim/lazy.nvim recipe (local
  `editors/neovim` `dir` spec, lualine, LuaLS coexistence); a future standalone
  plugin repository is not part of this phase.

### 4.2 Setup and options

`require('picolsp').setup(opts)` with defaults:

| Option | Default | Meaning |
|---|---|---|
| `cmd` | `nil` | Explicit server binary path override (string) |
| `settings` | `{}` | Table returned for server `picolsp` configuration section (merged by server precedence) |
| `auto_download` | `false` | Opt-in verified download of pinned/configured server release when no binary is found |
| `server_version` | pinned constant | Release version used for auto-download/update (defaults to plugin's `PINNED_SERVER_VERSION`) |
| `lua_attachment` | `"auto"` | `"auto"`: detect `.lua` in a `.p8` workspace as `pico8-lua` and fallback-attach plain `lua` buffers whose project root has `.p8`/`.picolsp.json`; `"always"`: keep plain `lua` and attach all `lua` buffers (server remains inert for unrelated); `"never"`: keep plain `lua` and disable automatic `.lua` detection/attachment; only `pico8`/`pico8-lua` |
| `statusline` | `{ enabled = true, format = nil }` | Enables exported statusline function; optional `format(snapshot, state)` override |
| `server_log_level` | `"warn"` | Passed as `--log-level` to server |
| `log_file` | `nil` | Override server log path (default cache path) |

- `setup` registers: filetype rules (also in `ftdetect/picolsp.lua`):
  `.p8` → `pico8`, `.lua` → `pico8-lua` inside a `.p8` workspace when
  `lua_attachment = "auto"` and `lua` otherwise; upgrades already-loaded `.p8`
  buffers and (under `"auto"`) workspace `.lua` buffers; optional
  treesitter/syntax alias for `pico8`/`pico8-lua` to Lua highlighting;
  `vim.lsp.config('picolsp', ...)` with command wrapping binary resolution,
  `root_dir` discovery (nearest ancestor containing `.picolsp.json` or any
  `.p8` file; `pico8-lua` falls back to file's directory; otherwise `nil`),
  `settings`/`workspace/configuration` handling returning `{ picolsp =
  opts.settings }` for section `picolsp`, filetypes `pico8`, `pico8-lua`
  (and `lua` when attachment allows); `vim.lsp.enable('picolsp')`; commands
  below.
- `:PicoLSPEnableLua` sets the current buffer's filetype to `pico8-lua` and
  attaches/ensures the client.
- `:checkhealth picolsp` reports setup, `.p8` filetype registration, `.lua`
  detection policy, LSP config/enabled state, binary/server version, active
  clients, log path, and stored snapshot count.
- No default keybindings; README documents suggested mappings, statusline
  snippets (default statusline, lualine, heirline), and the LazyVim recipe.

### 4.3 Binary discovery, download, update, security

- Resolution order: `opts.cmd` → `picolsp` executable on `PATH` (covers
  Mason/system installs; no owned Mason package) → cached
  `stdpath('data')/picolsp/<version>/picolsp` (`.exe` on Windows) → if
  `auto_download` true download the pinned/configured version (below),
  otherwise show a clear error notification with install instructions and
  leave standard Neovim usable. Discovery/download failure never prevents
  Neovim startup.
- **Download contract:** HTTPS GET from
  `https://github.com/asimmons91/picolsp/releases/download/v<version>/`:
  - asset `picolsp_<version>_<goos>_<goarch>.tar.gz` (Linux/Darwin) or
    `.zip` (Windows), where `goos` is `linux|darwin|windows` and `goarch` is
    `amd64|arm64` mapped from Neovim's OS/arch; archive contains
    `picolsp`/`picolsp.exe` plus license/readme at archive root;
  - `checksums.txt` with one `<64-hex-sha256>  <asset-filename>` line per
    asset; download `checksums.txt`, verify archive SHA-256 using
    `vim.fn.sha256` (fail closed, delete temp on mismatch/missing entry);
  - extract with system `tar`/`unzip` into a temp dir under cache, locate
    binary, verify its sha256 against the release's matching binary checksum
    line if published (else archive hash covers it), `chmod +x`, atomically
    rename into `<cache>/<version>/picolsp[.exe]` under a cross-process
    install lock; clean only the downloader's own temp/staging/backup files
    without removing other cached versions or foreign temp dirs; apply a
    timeout to network/archive/version probes; require `curl` (documented
    prerequisite) and extractor; errors are clear notifications and keep any
    previous binary intact.
- **Auto-download** runs only at setup/start when `auto_download=true` and no
  binary exists (or pinned version missing in cache); never in background
  loops. `:PicoLSPUpdate` explicitly re-downloads the configured/pinned
  version with verification and swaps only on success; if `opts.cmd` is set,
  it refuses to overwrite and reports the override. Plugin upgrades change
  `PINNED_SERVER_VERSION`; a successful update stops/waits matching clients
  before swap and restarts loaded matching buffers; cache cleanup is limited
  to downloader-owned stale temp/staging files so concurrent/other cached
  versions remain intact. No silent self-update.
- Server stderr is captured to `log_file` or
  `stdpath('cache')/picolsp/picolsp.log` (directory created; log starts with
  timestamp/version header, append per session).

### 4.4 Commands, statusline, logs

- Commands (user commands, no default mappings): `:PicoLSPRestart`,
  `:PicoLSPLog` (open log file), `:PicoLSPBudget` (Markdown breakdown
  scratch buffer for active buffer/context), `:PicoLSPInfo` (plugin, server,
  PICO-8, protocol versions), `:PicoLSPUpdate`, `:PicoLSPEnableLua`.
- **Statusline API:** `require('picolsp').statusline(bufnr)` returns the
  compact text or `""`; `require('picolsp').status(bufnr)` returns structured
  `{ text, snapshots, primary }` or `nil`; user event `PicoLSPBudget` fires on
  snapshot/active-context changes (documented `data.uri`); highlight groups
  `PicoLSPBudgetOk`/`PicoLSPBudgetWarn`/`PicoLSPBudgetOver` default-link to
  `Normal`/`DiagnosticWarn`/`DiagnosticError`.
- Active-context selection and compact format are shared with VS Code (§6).
- `:PicoLSPBudget` renders the canonical Markdown breakdown (§6.3) for all
  snapshots relevant to the active buffer (cart/standalone: one; included
  `.lua`: each parent cart section with totals, table, and this-file
  contribution).

## 5. VS Code extension (`editors/vscode/`)

### 5.1 Layout and manifest

- TypeScript extension using `vscode-languageclient`; bundled with esbuild
  (`main: ./dist/extension.js`). Layout: `package.json`, `tsconfig.json`,
  `src/extension.ts`, `src/client.ts`, `src/binary.ts`, `src/status.ts`,
  `src/breakdown.ts`, `src/settings.ts`, `syntaxes/pico8.tmLanguage.json`,
  `language-configuration.json`, `scripts/package-targets.*`, tests,
  `README.md`, `CHANGELOG.md`, `LICENSE`.
- `engines.vscode`: recent stable baseline **`^1.150.0`** (exact value
  recorded at implementation together with the pinned
  `vscode-languageclient` major version).
- Contributions:
  - languages: `pico8` (`.p8`, alias PICO-8, configuration
    `./language-configuration.json`), `pico8-lua` (alias PICO-8 Lua, same
    configuration; no extension claims so users map via `files.associations`
    or the enable command);
  - grammars: both languages → `source.pico8` (`syntaxes/
    pico8.tmLanguage.json`, self-authored minimal grammar covering cart
    section headers, `-->8`, PICO-8 comments `--`/`//`/long comments,
    keywords/operators/numbers/strings, doc tags; deep highlighting via
    server semantic tokens);
  - `language-configuration.json`: line comments `--` and `//`, brackets,
    auto-closing pairs, surrounding pairs, indentation rules;
  - commands (§5.4) and menus/command palette entries;
  - `configuration` settings (§5.3) with `scope: "resource"`;
  - `picolsp.trace.server` (`off`/`messages`/`verbose`, default `off`) for
    language-client tracing.
- Activation events: `onLanguage:pico8`, `onLanguage:pico8-lua`,
  `workspaceContains:**/*.p8`, `workspaceContains:**/.picolsp.json` (plus
  implicit command/language contributions). No activation for arbitrary Lua
  workspaces without Pico-8 markers.

### 5.2 Language attachment and client setup

- Start one `LanguageClient` with document selector: `pico8`, `pico8-lua`,
  and (when `picolsp.files.attachToLua` is true and the window contains
  Pico-8 project markers `.p8`/`.picolsp.json`) `{ language: "lua", pattern:
  "**/*.lua" }`. Server remains inert for unrelated `.lua`.
- `picolsp.enableForCurrentFile` sets the active editor's language to
  `pico8-lua` (standalone opt-in); README documents `files.associations`
  globs alternative. `pico8-lua` buffers start the client even without
  workspace markers (standalone mode).
- Client sends `picolsp` settings via `workspace/configuration` and
  advertises the budget protocol capability (§2.1) only when
  `picolsp.experimental.budgetNotifications` is enabled; disabling it omits
  the custom capability entirely (standard LSP only).
- Logs and server stderr go to output channel **`PicoLSP`**; plugin
  lifecycle/version/errors logged there; `showLogs` reveals it.

### 5.3 Settings contribution

Flattened `picolsp.*` keys mapped to server `picolsp` section (defaults
matching Phase 2/6 spec; `picolsp.binaryPath` and `picolsp.files.attachToLua`
are extension-only and not sent to server):

| Key | Type | Default |
|---|---|---|
| `picolsp.binaryPath` | string | `""` (use bundled binary) |
| `picolsp.files.standaloneLuaGlobs` | string[] | `[]` |
| `picolsp.files.attachToLua` | boolean | `true` |
| `picolsp.workspace.exclude` | string[] | `[]` |
| `picolsp.metaFiles` | string[] | `[]` |
| `picolsp.budget.warningThreshold` | integer 1–100 | `90` |
| `picolsp.budget.warnings` | boolean | `true` |
| `picolsp.budget.codeLens` | boolean | `true` |
| `picolsp.diagnostics.severities` | object | `{}` |
| `picolsp.inlayHints.types` | boolean | `true` |
| `picolsp.inlayHints.parameterNames` | boolean | `true` |
| `picolsp.experimental.budgetNotifications` | boolean | `true` |
| `picolsp.trace.server` | enum off/messages/verbose | `off` |

- `.picolsp.json` is read by the server and is not duplicated in VS Code
  settings UI; settings UI JSON schema/descriptions come from the
  configuration contribution.

### 5.4 Commands, status bar, breakdown, logs

- Commands (IDs/titles): `picolsp.restartServer` ("PicoLSP: Restart Language
  Server"), `picolsp.showLogs` ("PicoLSP: Show Logs"),
  `picolsp.showBudgetBreakdown` ("PicoLSP: Show Budget Breakdown"),
  `picolsp.showVersionInfo` ("PicoLSP: Show Version Info"),
  `picolsp.openDocumentation` ("PicoLSP: Open Documentation"),
  `picolsp.enableForCurrentFile` ("Pico-8: Enable for this Lua File"). No
  default keybindings.
- One status-bar item created on activation, shown only when the active
  editor has a PICO-8 context; text = shared compact format (§6.1); tooltip =
  Markdown breakdown for relevant unit(s); command =
  `picolsp.showBudgetBreakdown`; updated from pushed `picolsp/budget`
  snapshots (pull command on activation/active-editor change to seed state).
- Broken-down Markdown opens as an untitled Markdown document via
  `workspace.openTextDocument({language:"markdown", content})` +
  `showTextDocument` (read-only preview/editor); Neovim uses a Markdown
  scratch buffer.
- Version info command shows extension version, server version (initialize
  `serverInfo.version` / `picolsp version --json`), target PICO-8 version,
  and budget protocol versions.

### 5.5 Bundled binary, packaging, publishing

- Binary resolution order: non-empty `picolsp.binaryPath` (validated
  executable; version-checked) → bundled
  `bin/<target>/picolsp[.exe]` inside extension installation dir matching
  `process.platform`/`process.arch` → error notification with install
  instructions (VS Code does not download binaries at runtime).
- Platform-specific VSIX targets: `win32-x64`, `win32-arm64`, `linux-x64`,
  `linux-arm64`, `darwin-x64`, `darwin-arm64`, each packaged with
  `vsce package --target <target>` bundling the matching stripped static
  binary from the compatible server release plus extension files/README/
  LICENSE/CHANGELOG. Unsupported platforms require `picolsp.binaryPath`.
- Publishing: publisher ID from the maintainer account (e.g. `asimmons91`,
  recorded in `package.json`), VS Code Marketplace PAT secret in CI (Phase 8
  workflow), pre-release channel flag for pre-1.0 builds; optional Open VSX
  publishing via `ovsx` when credentials exist. Extension is MIT-licensed;
  self-authored grammar carries no third-party attribution (record NOTICE
  only if a permissively licensed grammar is reused).

## 6. Shared status and breakdown formats

### 6.1 Active-context selection

- `.p8` cart buffer → snapshot for that cart.
- Included `.lua` buffer → snapshots of all parent carts sorted by
  `unit.uri` ascending; **primary** = first; if more than one, status text
  appends ` (+N)` where `N = len(snapshots) - 1`.
- Standalone `.lua` (configured/included-free or `pico8-lua`) → its own
  `kind: "standalone"` snapshot.
- Other/unrelated buffers → no status item (`""`/hidden).
- Multiple open carts: selection follows the active editor/buffer; no
  workspace aggregation.

### 6.2 Compact status text

Shared format used by both plugins (and `statusline()`):

```text
<prefix> <tokenUsed>/<tokenLimit> tok · <charUsed>/<charLimit> ch<flags><parents>
```

- `prefix`: `PICO-8` for `kind: "cart"`, `PICO-8 (standalone)` for
  standalone.
- `flags`: `" !"` if either metric `level == "warning"`, `" !!"` if either
  `level == "limit"`, else `""`.
- `parents`: `" (+N)"` only for included `.lua` with multiple parent carts.
- Warning/limit levels also drive plugin styling (Neovim highlight groups;
  VS Code status bar background `statusBarItem.warningBackground` / error
  background via `ThemeColor`).

### 6.3 Markdown breakdown document

Shared content from snapshots (one section per snapshot):

```markdown
# PICO-8 Budget — game.p8

**Tokens:** 7420 / 8192 (772 remaining)
**Characters:** 41200 / 65535 (24335 remaining)
**Warning threshold:** 90%

| Contributor | Kind | Tokens | Characters |
|---|---|---:|---:|
| Tab 1 (init) | cart-tab | 3000 | 18000 |
| lib.lua | file | 4420 | 23200 |
| **Total** | | **7420** | **41200** |
```

When over limit: `**Tokens:** 8290 / 8192 (98 over)`; for included `.lua`
breakdowns include a summary line `This file contributes: <tokens> tokens,
<chars> characters (occurrences: <n>)` for that contributor and a section per
parent cart; standalone title uses `PICO-8 (standalone)`. Breakdown data comes
from the snapshot `contributors` only (no extra server call beyond pull).

## 7. Version compatibility and update behavior

- Plugin constants: `MIN_SERVER_VERSION` (SemVer, e.g. `"0.4.0"`, chosen at
  implementation) and supported budget protocol versions `[1]`.
- On server start/initialize, plugins inspect `serverInfo.version` and
  server experimental capability versions:
  - server version < `MIN_SERVER_VERSION` or no common protocol version →
    show a clear error notification naming plugin version, required minimum
    server version, and detected version/upgrade instructions; custom budget
    features are disabled (status falls back to standard code lens/hover/
    diagnostics, which remain complete); standard LSP features stay enabled
    if the server initialized;
  - server newer than plugin/min undefined: allowed; features negotiated by
    capabilities;
  - unparseable/missing `serverInfo.version`: warn once, proceed cautiously
    (custom protocol only if capabilities negotiate).
- Server-side `--version --json` (Phase 7 CLI addition):
  `{"schemaVersion":1,"serverVersion":"<semver>","pico8Version":"0.2.7","budgetProtocolVersions":[1]}`
  (plain `picolsp version`/`--version` human output unchanged; no leading `v`
  in `serverVersion`). Plugins use it for `Info`/version checks where needed.
- Update UX: no silent background self-updates. VS Code binary updates come
  with extension/marketplace updates (bundled) or user-managed
  `binaryPath`; Neovim updates via plugin updates (new pinned version) or
  explicit `:PicoLSPUpdate`; failed downloads/checksum mismatches leave the
  previous working binary and notify clearly.

## 8. Testing, packaging, publishing, and verification

- **Protocol tests:** server unit/integration tests with mock clients:
  negotiation combinations (absent capability, no common version,
  `notifications` false, config disabled, common v1), notification
  payload schema/levels/remaining/over/contributors, coalescing/skip-unchanged
  behavior, removal notifications, pull command responses for cart/included
  `.lua`/standalone/inert/unknown/invalid args; `picolsp version --json`.
  `docs/PROTOCOL.md` contains schema/examples/versioning matching §2.
- **Neovim tests:** headless harness `nvim --headless -u
  tests/minimal_init.lua` with a minimal Lua assert/test runner; fake/stub
  server binary for downloader/unit tests (checksum verification success/
  failure/partial download, archive extraction mapping, PATH/cmd/cache
  resolution with mocked `vim.system`/downloader) and a real built server for
  integration (filetype/ftdetect detection including `pico8-lua` versus `lua`,
  stdio start, settings response, statusline formatting/selection, commands,
  version mismatch); headless tests also cover `:checkhealth` messages.
- **VS Code tests:** unit tests for settings mapping, snapshot storage/
  active-context selection, compact/breakdown formatting, version checks;
  extension-host integration smoke test launching the real server via
  packaged/unpacked extension; package verification for all six targets
  (`vsce ls`/unzip inspection confirming matching binary and running
  `--version`); manual smoke checklist for install/override/status/commands/
  logs/fallback.
- **Release artifacts & CI hooks (Phase 8 integration):** Neovim plugin source
  in monorepo (tag `nvim/vX.Y.Z`); VS Code VSIXs named
  `picolsp-<version>-<target>.vsix` attached to `vscode/vX.Y.Z` release and
  published via Marketplace/optional Open VSX with maintainer-provided
  secrets/publisher ID; server release assets per §4.3/Phase 8.
- **Exit verification:** matches ROADMAP Phase 7 exit criteria: plugins
  install/setup/status work, bundled/overridden binaries run, standard LSP
  budget feedback works with custom hook disabled, version mismatch messages
  clear, install flows documented/tested, server works without plugins.

## 9. Out of scope for Phase 7

- Run/export/asset tooling, asset previews, editor-specific language logic,
  custom language features beyond LSP, background auto-updates, telemetry.
- Publishing credentials/accounts themselves (maintainer-provided secrets);
  Phase 8 release automation beyond hooks listed here.
- Budget protocol features beyond snapshots/pull (no diagnostic pushes, no
  editing commands, no multi-user state).

## 10. Implementation notes

- **Server protocol:** `internal/lsp/budget_protocol.go` implements capability
  negotiation, `picolsp/budget` notifications, `picolsp.getBudget` pull, and
  runtime config gating; `internal/analysis`/`internal/assembly` carry
  contributor occurrence counts; `internal/version` exports budget protocol
  version `1`; `cmd/picolsp` adds `version --json` / `--version --json`
  (schema v1). `internal/lsp/budget_protocol_test.go` covers the negotiation matrix,
  payload fields/levels/remaining/over, unchanged-snapshot skipping, changed
  and removed notifications, occurrence counts, mixed-root config gating,
  runtime disabling with `RequestFailed`, pull responses for carts/included
  `.lua`/standalone/inert/binary/unknown URIs, and `InvalidParams` argument
  validation. `docs/PROTOCOL.md` is finalized with
  `docs/schemas/picolsp-budget.schema.json`; the additive optional
  `occurrences` contributor field is documented in v1.
- **Resolved decisions:**
  - Protocol/config negotiation: plugins omit their budget client capability
    when their own `picolsp.experimental.budgetNotifications` setting is
    false; the server reads workspace-root `.picolsp.json` at `initialize`
    and omits custom capabilities when all roots explicitly disable the
    protocol. Mixed roots advertise globally and gate per unit at runtime.
    Runtime disabling stops notifications immediately and makes
    `picolsp.getBudget` return `RequestFailed` with a clear configuration
    message; re-enabling emits fresh snapshots.
  - Version/publishing constants: server minimum and plugin pinned server
    version `0.4.0`; Neovim and VS Code plugin versions `0.4.0`;
    VS Code publisher/extension ID `asimmons91.picolsp`; VS Code
    `engines.vscode` `^1.150.0` with `vscode-languageclient` `^12.0.0`.
  - Neovim: Neovim 0.11+ built-in `vim.lsp.config()`/`vim.lsp.enable()`;
    snapshot storage/active-context selection/compact text/Markdown breakdown
    in `lua/picolsp/statusline.lua`; checksum-verified downloader uses
    `curl` + `tar`/`unzip` with timeouts, `vim.fn.sha256`, atomic cache swaps
    under an install lock, and ownership-scoped cleanup; server logs append to
    the cache log with a
    timestamped header and POSIX stderr redirection; commands registered by
    `setup()`; expanded `:checkhealth picolsp` reports filetype/LSP config
    state. LazyVim/lazy.nvim support lives in `ftdetect/picolsp.lua`,
    `lua/picolsp/filetype.lua`, and README docs; because the plugin remains in
    the monorepo `editors/neovim/` subdirectory, the recipe uses a local `dir`
    spec rather than URL installs. Under default `lua_attachment = "auto"`,
    `.lua` under a `.p8` workspace is detected as `pico8-lua` (LuaLS stays out)
    and other `.lua` remains `lua`; `"never"`/`"always"` keep plain `lua`.
    Headless tests use
    `nvim --headless -u tests/minimal_init.lua -l tests/run.lua` (25 passing
    with Neovim 0.13.0).
  - VS Code: extension settings flatten `picolsp.*` keys and map onto the
    server section via a custom `workspace/configuration` middleware that
    sends only explicitly configured overrides (preserving `.picolsp.json`
    precedence for unset keys) and excludes `binaryPath`,
    `files.attachToLua`, and `trace.server`; server
    stderr/logs go to the `PicoLSP` log output channel; esbuild bundles
    `dist/extension.js`; six target VSIXs are staged with only their matching
    `bin/<target>/picolsp[.exe]`. `scripts/package-targets.mjs` supports local
    stripped `CGO_ENABLED=0` cross-builds (default) and checksum-verified
    release archive downloads (`--release`);
    `scripts/verify-packages.mjs` inspects all six VSIXs and runs
    `version --json` on the host target. Unit tests (`vitest`) cover settings
    mapping/validation, SemVer/compatibility checks, snapshot storage/active
    selection/compact text, Markdown breakdown, and binary resolution;
    extension-host smoke tests launch VS Code against the real built server
    (including custom-disabled standard LSP fallback and old-server version
    mismatch handling); verification: 17 VS Code unit tests, 20 Neovim
    headless tests, extension-host smoke passed on VS Code 1.151.1 under
    Xvfb, and all six VSIXs packaged/verified with local stripped static
    builds and host `version --json` execution; Go `mise run check` (fmt,
    vet, race, build, spike, CLI smoke) and `mise run cross` pass.
- **Docs/assets:** `editors/README.md`, `editors/neovim/README.md`, and
  `editors/vscode/README.md` document setup, settings, commands/statusline
  snippets, language opt-in, download/update security, compatibility,
  packaging, tests, and manual smoke checklists. The VS Code grammar and
  language configuration are self-authored (no third-party attribution); the
  extension is MIT-licensed. `docs/specs/config.md` and
  `docs/schemas/picolsp.schema.json` mark `experimental.budgetNotifications`
  active.
- **Deferred to Phase 8:** CI plugin jobs, release upload workflows,
  Marketplace/Open VSX account secrets and publishing, and release notes/tag
  dry runs. Tests/packaging run locally now; `mise.toml` pins Node
  `24.24.0` in addition to Go `1.27.5`.
