# PicoLSP — High-Level Idea

**Status:** Early concept. All initial high-level questions have been decided
and are recorded below. The next steps are detailed specifications and a
phased implementation plan.

## Summary

PicoLSP is an editor-agnostic Language Server Protocol (LSP) server tailored
for Pico-8 development. Rather than treating Pico-8 code as stock Lua, it
understands Pico-8's custom Lua dialect, cartridge format, and constraints.

It will be written in Go and distributed as a static binary for easy
installation. Editor plugins (eventually for Neovim, VS Code, and others)
will provide a simple setup experience on top of the server.

## Why

Generic Lua tooling does not know about Pico-8's syntax extensions, built-in
API, `.p8` cartridge layout, or token and character budgets. Pico-8
developers who edit code outside the Pico-8 app currently have to bridge that
gap manually, and there is no shared, editor-agnostic foundation for tooling
that speaks Pico-8 natively.

## Goals

- **Pico-8-aware language support** — understand Pico-8's Lua flavor, not
  just standard Lua.
- **Autocomplete** — completion for Pico-8's Lua API (functions, constants,
  libraries, signatures, and documentation) and user code, including
  type-inference-driven completion.
- **Cartridge format support** — understand the Pico-8 text cartridge format,
  including its code sections/tabs and related source files.
- **Token and character limit feedback** — give developers timely feedback on
  Pico-8's code size limits.
- **LuaCATS annotations and type checking** — support LuaCATS type annotations
  for documenting and describing code, backed by type inference and full type
  checking.
- **Broad LSP coverage** — beyond the features above, cover hover, signature
  help, go-to-definition, document symbols, references, rename, workspace
  symbols, code actions, semantic tokens, inlay hints, folding, and
  formatting.
- **Editor agnostic** — a standard LSP server that works with any compatible
  editor; editor plugins are conveniences, not requirements.
- **Easy to install and set up** — a single static Go binary, with thin
  editor plugins for Neovim and VS Code.

## Likely non-goals (tentative)

- Replacing Pico-8's built-in sprite, map, music, or sound editors.
- Running, emulating, or debugging Pico-8 cartridges.
- General-purpose (non-Pico-8) Lua support.

## Intended users and workflow

Pico-8 developers who prefer to edit code in an external editor (Neovim, VS
Code, etc.) while keeping `.p8` cartridges — and possibly included source
files — as their primary source of truth, tracked in version control.

## Rough architecture (not yet designed)

- **Cartridge and source model** — reads `.p8` text cartridges into a
  lossless, code-focused cart model, resolves `#include`d source files, indexes
  carts across the workspace, and maps documents and LSP positions back to cart
  code.
- **Pico-8 Lua front end** — lexer/tokenizer, token counter, and
  error-tolerant parser for Pico-8's dialect.
- **Pico-8 API catalog** — structured data describing the built-in API and
  its documentation for the targeted Pico-8 version, authored in LuaCATS and
  embedded in the binary.
- **LuaCATS / type system** — parses annotation comments, builds a type model,
  and performs type inference and type checking.
- **Analysis** — symbols, diagnostics, completion/hover data, token/character
  budget calculations, and cross-file/workspace indexing for navigation,
  references, and rename.
- **LSP server** — JSON-RPC/LSP layer exposing capabilities to editors.
- **Editor plugins** — later, thin integrations for Neovim and VS Code.

Possible repository shape: Go server at the root (`cmd/`, `internal/`),
documentation in `docs/`, and editor plugins under `editors/` (to be
decided).

## Prior art and references

- Pico-8 manual and API reference (Lexaloffle).
- Existing Pico-8 language servers (for example, `jjant/pico8-ls`) as useful
  references for behavior, edge cases, and prior decisions.
- LuaCATS / LuaLS annotation conventions and specifications.

## Decisions so far

### Scope and depth (original question 1)

The following scope decisions were made during initial planning. They are
directional commitments; details will be refined in feature specs.

- **Baseline feature set — Option C (broad LSP parity).** Alongside the four
  core features, the target feature set includes hover, signature help, syntax
  diagnostics, go-to-definition, document symbols, references, rename,
  workspace symbols, code actions, semantic tokens, inlay hints, folding
  ranges, and formatting. Work will be delivered in phases, but all are in
  scope.
- **LuaCATS depth — Option C (full type checking).** LuaCATS support includes
  a type model, type inference, and type-checking diagnostics, not only
  annotation display. Pico-8 API definitions should be authored in LuaCATS
  where practical.
- **Diagnostic defaults — syntax, limits, type diagnostics, and recommended
  lint on by default.** By default, the server reports Pico-8 dialect syntax
  errors, token/character limit overages, and LuaCATS type-checking
  diagnostics (using type inference and the bundled API definitions). Phase
  10 adds the PICO-8-aware linter with default preset `recommended`
  (advisory warning/hint severities; `off` disables lint rules; `strict` is
  opt-in). This supersedes the earlier opt-in lint default and revises the
  earlier "high-confidence only" diagnostic default.
- **Completion — Option C (type-inference-driven).** Completion covers the
  Pico-8 API, statically visible user symbols, LuaCATS annotations, and types
  inferred through expressions, function returns, and containers.
- **File and source model — Option B (carts plus includes).** Root documents
  are `.p8` text cartridges. Files referenced with `#include` are analyzed in
  the context of the cart and contribute to its diagnostics and budget totals.
  Standalone `.lua` files are treated as Pico-8 Lua only when explicitly
  configured, never by content sniffing.

### Dialect, API, and limits (original question 2)

- **Target Pico-8 version — Option A (latest stable only).** The server
  targets the latest stable Pico-8 release only (0.2.7 at the time of this
  decision). Dialect rules, limits, and the API catalog are baked into the
  server binary and updated via server releases. There are no historical
  version profiles and no per-project target-version selection.
- **Dialect definition — Option B (layered in-repo specification).** Define
  Pico-8's Lua dialect in a versioned in-repo specification as Lua 5.2
  semantics via z8lua plus documented Pico-8 extensions, shorthands, and
  empirically verified quirks. Sources of truth are the Pico-8 manual, the
  z8lua reference implementation, and real Pico-8 behavior; community
  implementations (e.g. pico8-ls, p8tool) are cross-checks, not authorities.
  The parser may accept a superset for error recovery, but syntax diagnostics
  only reject constructs Pico-8 definitely rejects.
- **Token counting — Option B (exact specification plus golden fixtures).**
  Token-counting rules are specified in detail and implemented in the PicoLSP
  lexer, then verified against a checked-in corpus of carts whose counts were
  recorded from real Pico-8's `INFO` command. Counts are computed on the
  assembled, flattened program (tabs plus expanded includes), never per file.
  Token counting must work on incomplete code and independently of parse
  success.
- **Character counting — Option B (exact match to `INFO`).** Character counts
  match Pico-8's `INFO` count for the assembled program, with edge cases fixed
  by fixtures: comments and whitespace count, line endings, `-->8` tab
  markers, include-line replacement, and non-ASCII/P8SCII glyphs. Comments
  (including LuaCATS annotations) cost characters but not tokens, and budget
  reporting should reflect that. Pico-8's compressed-code size limit (relevant
  to `.p8.png`/`.rom` export) is deferred to a later optional addition.
- **Tabs and `#include` — Option B (assembled-program model).** A virtual
  assembled cart is built by concatenating tabs in order and replacing each
  `#include` line in place with its included content. Includes support `.lua`
  files, all tabs of a `.p8` cart, and a single tab (`.p8:N`); they resolve
  relative to the cart, are not recursive (a nested `#include` is a
  diagnostic), and contribute to the cart's token and character budgets.
  Positions map back to the real tabs/files for diagnostics, navigation, and
  edits. The cart is the compilation and budget unit; a `.lua` file included
  by multiple carts is analyzed separately in each cart's context.
- **API catalog — hand-curated LuaCATS definitions.** The API catalog is
  hand-curated from the manual and empirical verification, authored as
  LuaCATS definition files, and embedded in the binary. Because only the
  latest stable Pico-8 version is targeted, it is a single catalog snapshot
  rather than multi-version data. Pseudo-enums and numeric codes (button ids,
  `stat()` codes, colors, `extcmd` strings, etc.) are modeled as literal
  unions/aliases. Documentation summaries are written originally and link to
  the official manual rather than copying manual text verbatim. The catalog
  has validation tests and a per-Pico-8-release update checklist.

### Cartridge format and workspace (original question 3)

- **Supported formats — `.p8` text carts only.** `.p8.png` and `.p8.rom` are
  out of scope; binary cartridge formats are not read or written (opening one
  may produce a clear "unsupported cartridge format" message).
- **Cartridge understanding — code-focused lossless cart model with
  conservative structural validation.** Parse the header and all section
  delimiters losslessly, locate `__lua__` and its `-->8` tabs, and map
  positions precisely. Report conservative diagnostics for cart-structure
  problems that affect code (e.g. broken header, missing `__lua__`, malformed
  delimiters). Non-code sections are opaque payloads, not semantically
  validated. Accept older `.p8` header format versions that current Pico-8
  loads; the header `version N` is a cartridge format version, not the
  Pico-8 version.
- **Editing policy — code-only edits.** All server-originated edits (rename,
  formatting, code actions, etc.) are confined to Lua code regions, including
  included `.lua` files and tabs. The header, section delimiters, tab
  boundaries, and non-code sections are never modified and are preserved
  byte-for-byte (line endings, casing, spacing). Formatting reformats Lua code
  only and must respect `-->8` tab boundaries. Diagnostics may point at
  structural cart issues, but quick fixes never rewrite asset data.
- **File identification and association — extension + include graph + explicit
  opt-in.** `.p8` files are always Pico-8 carts. `.lua` files reached through a
  `#include` inherit the cart's context. Standalone `.lua` files are treated as
  Pico-8 Lua only when explicitly configured (server setting/glob or an
  editor-assigned Pico-8 Lua filetype/language ID); content sniffing is never
  used, so unrelated `.lua` files in mixed workspaces are left alone.
- **Workspace and project model — cart-centric workspace.** LSP workspace
  folders contain one or more `.p8` carts. Each cart plus its resolved include
  graph is one compilation and budget unit; diagnostics and budgets are
  reported per cart, and a `.lua` file included by multiple carts is analyzed
  separately in each cart's context. All carts in the workspace are indexed
  for workspace symbols and cross-cart navigation; cross-cart symbol
  relationships exist only through `#include` (including `.p8` and `.p8:N`).
  Include resolution stays Pico-8-compatible (relative to the cart,
  non-recursive). There is no project manifest; workspace folders plus
  optional exclude globs suffice, and single-file mode works when no folder is
  open.

### Limit feedback UX (original question 4)

- **Surface mechanisms — standard LSP baseline plus optional custom plugin
  hook.** Limit feedback is complete using standard LSP alone: a code-lens
  summary at the top of the cart's code section (used/limit tokens and
  characters), threshold/over-limit diagnostics, and an on-demand breakdown via
  hover/command. In addition, the server exposes a small documented optional
  notification/command carrying structured budget data so Neovim/VS Code
  plugins can render persistent status-bar items. Generic clients ignore the
  custom hook; its exact shape is finalized with the plugin work.
- **What is shown — cart totals plus on-demand breakdown.** The persistent
  summary shows cart totals for tokens and characters. On-demand detail lists
  each tab's and included file's contribution (sorted by size), which is
  especially useful because Pico-8's editor counter ignores `#include`d code.
  Per-function hotspots and token-saving suggestions are out of scope for now;
  compressed size remains deferred (see 2.4).
- **Thresholds, timing, severities — warning threshold plus over-limit
  error.** A warning diagnostic appears when usage crosses a configurable
  threshold (default 90% of each limit, evaluated separately for tokens and
  characters); an error diagnostic appears when `used > limit` (exactly at the
  limit is allowed). Messages include used, limit, and overage/remaining
  amounts, use stable diagnostic codes per metric, and update live on document
  changes. The summary is always visible and there is no extra info tier.
- **Configurability — presentation configurable, limits fixed.** Token and
  character limits remain Pico-8's real values and are not user-overridable.
  Warning threshold(s), enabling/disabling budget warnings, and visibility of
  summary surfaces are configurable. Where settings live is covered by the
  configuration model (item 6).
- **Scope and anchoring — cart-level diagnostics on the cart document.**
  Threshold/over-limit diagnostics live on the `.p8` cart document (anchored at
  the `__lua__` header or first code line), with `relatedInformation` pointing
  to the largest contributing tabs/files. They are republished when any
  contributing file changes. Included `.lua` files show their own contribution
  and parent cart totals in the detail view but do not duplicate cart-level
  diagnostics. A configured standalone `.lua` file is its own unit with
  diagnostics anchored in itself. The optional plugin notification carries the
  cart budget so plugins can show it while editing included files.

### LuaCATS and type system (original question 5)

- **Annotation surface — documented, staged subset aligned with
  LuaLS/LuaCATS.** Pin a reference version of LuaLS's annotation conventions
  and specify the supported subset in-repo, expanding it over time. Candidate
  initial set: `@class`, `@field`, `@type`, `@alias`, `@enum`, `@param`,
  `@return`, `@overload`, `@deprecated`, `@meta`, `@generic`, `@vararg`,
  `@cast`, and `@diagnostic` directives; module/package tags (`@module`,
  `@package`, `@source`) are not relevant to Pico-8 and are deferred along
  with `@operator`, visibility tags, `@see`, and `@nodiscard` unless needed.
  Unknown or unimplemented tags are preserved as comments and silently
  ignored.
- **Type system and inference — pragmatic structural typing.** Support
  `nil`, `boolean`, a single 16:16 fixed-point `number` (no int/float split;
  range/precision are not statically checked), `string`, `table`, `function`,
  and `thread` (coroutines), plus literal types, unions, optionals,
  aliases/enums, classes/fields, table shapes, function types with
  optional/vararg parameters and multiple returns, overloads, generics, and
  `any`/unknown. Inference covers expressions, assignments, table
  constructors, calls (including `self`/colon methods), and returns;
  annotations guide or override inference, and unannotated parameters or
  unknown values degrade quietly to `any`. Pico-8 standard-Lua library types
  do not exist; string methods, coroutine helpers, and callbacks come from
  the API catalog. Metatable `__index`/operator behavior is honored where
  annotated and otherwise treated permissively.
- **Strictness and diagnostic policy — balanced default.** Check annotated and
  inferred-known code; report definite mismatches; leave unknowns silent.
  Categories have stable codes and are independently tunable or suppressible;
  examples include argument type/count mismatch, return mismatch, assignment
  mismatch, invalid operation/operator, unknown field on a known class/table,
  not-callable/not-indexable, and undefined global/typo detection. Definite
  mismatches default to error; lower-confidence categories may default to
  warning. Unannotated parameters are `any`, dynamic table writes open the
  table shape rather than causing errors, metatable/dynamic escapes fall back
  to `any`, and each category can be disabled or severity-adjusted. A stricter
  preset may come later but is not the default.
- **Built-in and user-supplied definitions.** The hand-curated Pico-8 API
  catalog (authored in LuaCATS, embedded in the binary) is always available
  for the targeted Pico-8 version. In addition, users can explicitly point
  the server at `---@meta` stub files via configuration to describe their own
  libraries; those meta files are analyzed outside cart token/character
  budgets. Inline annotations in `.p8` carts and included `.lua` files
  continue to work. User/cart declarations take precedence over or extend
  built-ins predictably, with conflicts diagnosed rather than silently merged.
  No automatic discovery of arbitrary community stubs.
- **Pico-8 interactions, scoping, and malformed annotations.** Annotations
  follow the assembled-cart scope: tabs and `#include`d files form one chunk,
  so top-level declarations are visible across tabs/includes per normal
  language scoping; each cart is a separate context, and meta files inject
  definitions into that cart's context. Malformed syntax in recognized
  annotations produces a configurable low-severity diagnostic (warning/hint),
  never an error, and the annotation is skipped without breaking checking.
  Unknown tags remain silent for forward compatibility with LuaLS;
  `---@diagnostic` directives work per LuaLS semantics. Inline annotations
  are comments and count toward the character budget (not tokens) with no
  special exemption.

### Architecture and technical choices (original question 6)

- **Parser and syntax tree — hand-written pure-Go front end.** Build a
  PICO-8 lexer, lossless CST (preserving comments, whitespace, `-->8` markers,
  and `#include` lines), and error-tolerant parser in Go, modeled on z8lua's
  grammar and PICO-8's shorthand/preprocessor behavior. Every node/token
  carries byte offsets mapped back to source file/tab. Token counting runs on
  the lexer independently of parse success, following the exact counting
  spec. Parser recovers at statement boundaries and never crashes. Full
  reparse per change (plus content-hash caching) is used initially instead of
  incremental reparsing, since carts are small; the design stays
  snapshot-friendly so incremental reuse can be added later if benchmarks
  justify it. z8lua is the reference implementation; community tools
  (pico8parse/pico8-ls, p8tool, `asimmons91/pico-lsp`) are cross-checks only.
- **Go LSP stack — `go.lsp.dev/protocol` + `go.lsp.dev/jsonrpc2`.** Use the
  typed LSP 3.18 server/client dispatchers and `UnimplementedServer` pattern,
  after a short integration spike to confirm the dependency is suitable (with
  `sourcegraph/jsonrpc2` + hand-written typed structs as fallback). **stdio**
  is the primary transport with logs on stderr/file, plus an optional debug
  transport flag. **Full document sync** is used for v1 with immutable
  per-version analysis snapshots, concurrent request handling, and context
  cancellation; incremental sync is revisited only if benchmarks require it.
  Position encoding prefers UTF-8 when the client supports it and falls back
  to UTF-16; internal offsets are bytes converted at the protocol boundary.
- **Configuration — hybrid LSP settings + optional `.picolsp.json`.** Pull
  settings via `workspace/configuration` per workspace folder, and support an
  optional workspace-root project config file named **`.picolsp.json`**
  sharing the same schema as the LSP settings. Precedence: built-in defaults <
  `.picolsp.json` < editor/user LSP settings. The config file is watched for
  changes, validated against a checked-in JSON schema, and invalid config
  falls back gracefully (notification/log, never a crash). Configurable
  surface is limited to decisions already made: standalone `.lua` association
  globs, meta-file paths/globs, workspace excludes, budget warning
  thresholds/toggles, code-lens summary visibility, type-diagnostic
  severities/toggles, and enabling the optional custom budget notification.
  PICO-8 version, token/char limits, and include resolution are not
  configurable.
- **Repository and release model — monorepo with independent releases.** Go
  module at the repo root: `cmd/picolsp`, `internal/...` packages (`cart`,
  `lexer`, `parser`, counting, `types`, `analysis`, `lsp`, `config`, embedded
  API catalog), `docs/`, `testdata/`, and `editors/neovim` +
  `editors/vscode`. Server and plugins use independent SemVer releases; each
  server release records its targeted PICO-8 version and reports its own
  version via `serverInfo` and `--version`. Pure-Go static binaries
  (`CGO_ENABLED=0`) are built with GoReleaser/CI for linux, darwin, and
  windows on amd64/arm64, with archives and checksums. Ecosystem-specific
  plugin repos can be mirrored/split from the monorepo later if required. Small
  non-LSP subcommands (e.g. `picolsp tokens`, `picolsp check`) are included
  for CI and fixture generation.
- **Testing and conformance — layered automated tests with recorded oracles.**
  Layers: unit tests for cart/lexer/parser/counting/types/config/position
  mapping; golden fixtures (example carts + hand-crafted edge cases) with
  token/char counts recorded from real PICO-8 `INFO`, annotated with PICO-8
  version, covering tabs, includes, comments, LuaCATS, Unicode/P8SCII glyphs,
  CRLF, missing sections, and malformed carts; a parser-acceptance corpus
  asserting valid carts produce zero syntax errors; Go native fuzzing on cart
  and Lua parsing with no-panic/progress invariants; LSP integration tests
  over in-memory pipes/stdio with scripted JSON-RPC sessions plus verification
  against at least two independent LSP clients; API-catalog and type-checker
  suites; worst-case cart benchmarks. Live PICO-8 differential testing is not
  run in CI (proprietary/licensed); fixtures are refreshed by maintainers
  against real PICO-8 when adding cases or bumping the targeted version.

### Editor plugins (original question 7)

- **Editor priority and rollout — both owned, Neovim first.** Both Neovim and
  VS Code plugins are first-class, owned plugins in the monorepo. Server
  development is not blocked on plugins (headless LSP integration tests keep
  it moving). Once the server's core feature set is usable, ship the Neovim
  plugin as the reference client because it is thin and fast to exercise in a
  real editor, then ship the VS Code extension once real-world UX and the
  custom protocol are validated. Other editors can be community-supported.
- **Plugin scope — thin adapters.** Plugins only handle editor integration:
  registering filetypes/language IDs (`.p8` as Pico-8 cart, opt-in Pico-8 Lua
  for `.lua`), launching the server over stdio, exposing settings matching the
  server schema, binary discovery/install/update, logs/status, and rendering
  the budget summary from the optional custom notification. Language logic
  stays entirely in the server. Repo-shared settings live in `.picolsp.json`;
  plugins do not duplicate the config model. Plugins bundle minimal
  syntax/filetype assets (enough to recognize `.p8` sections/tabs and activate
  before the server attaches); Pico-8-aware highlighting is delegated to the
  server's semantic tokens, reusing permissively licensed grammars where
  sensible. Budget display has a graceful fallback to standard code lens/hover
  when the custom hook is unavailable. Thin commands only (restart server,
  show logs, show budget breakdown, open docs/API reference); no run/export or
  asset tooling in v1.
- **Custom capability policy — standard LSP complete plus minimal optional
  negotiated methods.** Every core feature works through standard LSP alone.
  Custom methods are opt-in, capability-negotiated via client
  capability/initialization option, versioned, documented in a protocol spec
  (e.g. `docs/PROTOCOL.md`), and never editor-specific. In practice the custom
  surface is limited to the structured budget notification/command from
  decision 4.1. When disabled or unknown, the server silently skips custom
  methods; generic clients lose nothing; server and plugin versions degrade
  gracefully.
- **Binary installation and updates — editor-appropriate managed
  installation.** GitHub Releases (static binaries + checksums) remain the
  canonical distribution. VS Code: platform-specific VSIX packages bundle the
  matching static binary by default (offline-friendly, version-locked), with a
  setting to override the binary path. Neovim: discover `picolsp` on `PATH`
  or a Mason-style package first, with an opt-in auto-download of the pinned
  server release (checksum-verified, cached under `stdpath("data")`) and a
  path override. No silent background self-updates: updates arrive via
  extension/plugin upgrades or an explicit update command/plugin update.
  Downloaded binaries are checksum-verified. Servers expose `--version` and
  `serverInfo.version`; plugins check a minimum compatible server version and
  report clear errors/warnings on mismatch; each server release records its
  targeted Pico-8 version. Both plugins respect the binary path override and
  log server stderr for troubleshooting.

## Status and next steps

All seven original high-level questions are resolved (see "Decisions so far"
above). The next phase is turning these decisions into detailed specifications
and a phased implementation plan, including:

- Pico-8 dialect, exact token/character counting, and `.p8` cart-format specs.
- The hand-curated Pico-8 API catalog authored in LuaCATS.
- LuaCATS subset and type-system specification.
- `.picolsp.json` schema and the optional budget notification protocol.
- Recording oracle fixture counts from real Pico-8.
- Phased milestones and the first implementation slice.
