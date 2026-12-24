# Configuration

PicoLSP reads shared project configuration from a single workspace-root
`.picolsp.json` and accepts per-user overrides from the editor's LSP settings
section `picolsp`.

## Precedence and scope

Effective configuration is merged per key in this order (lowest to highest):

1. built-in defaults
2. workspace-root `.picolsp.json`
3. editor/user LSP settings returned by `workspace/configuration` for section
   `picolsp`, scoped to the workspace folder

Rules:

- Only the **workspace-root** `.picolsp.json` is read for each workspace
  folder; nested `.picolsp.json` files are ignored.
- Arrays replace lower layers; `diagnostics.severities` merges key-wise.
- Multi-root workspaces keep independent configuration per folder; the deepest
  matching folder owns a file, and a nested folder's config is not shadowed by
  its parent.
- Invalid JSON or an unreadable config file ignores the whole file and keeps
  defaults/editor settings, with a non-fatal warning. Unknown keys or invalid
  values warn and fall back per key; sibling valid keys still apply.
- Config changes are watched and trigger a workspace refresh; warnings are
  deduplicated and shown as one `window/showMessage` warning per changed set.
- The `picolsp` CLI locates config by walking upward from a checked file to
  the nearest `.git` boundary (or filesystem root) and uses the outermost
  `.picolsp.json` found in that range. It applies defaults + file config (no
  editor settings layer).

The machine-readable schema is
[`docs/schemas/picolsp.schema.json`](schemas/picolsp.schema.json)
(draft 2020-12, `additionalProperties: false`). Add an optional `$schema`
entry for editor completion; the server validates and ignores it:

```json
{
  "$schema": "https://raw.githubusercontent.com/asimmons91/picolsp/main/docs/schemas/picolsp.schema.json"
}
```

## Example `.picolsp.json`

```json
{
  "$schema": "https://raw.githubusercontent.com/asimmons91/picolsp/main/docs/schemas/picolsp.schema.json",
  "files": {
    "standaloneLuaGlobs": ["src/**/*.lua", "tools/*.lua"]
  },
  "workspace": {
    "exclude": ["vendor/**", "build"]
  },
  "metaFiles": ["*.meta.lua", "types/**/*.meta.lua"],
  "budget": {
    "warningThreshold": 85,
    "warnings": true,
    "codeLens": true
  },
  "diagnostics": {
    "severities": {
      "token-threshold": "information",
      "char-limit": "error",
      "undefined-global": "warning",
      "deprecated": "hint"
    }
  },
  "inlayHints": {
    "types": true,
    "parameterNames": false
  },
  "lint": {
    "preset": "recommended"
  },
  "formatter": {
    "columnWidth": 80,
    "lineEndings": "preserve",
    "quoteStyle": "autoPreferDouble",
    "callParentheses": "none",
    "spaceAfterFunctionNames": "never",
    "blockNewlineGaps": "never",
    "collapseSimpleStatement": "never",
    "sortRequires": false
  },
  "experimental": {
    "budgetNotifications": true
  }
}
```

A runnable project using `metaFiles` is in
[`examples/quickstart/`](../examples/quickstart/).

## Keys and defaults

| Key | Type | Default | Purpose |
|---|---|---|---|
| `files.standaloneLuaGlobs` | string[] | `[]` | POSIX-style globs relative to the workspace folder opting `.lua` files into standalone analysis |
| `workspace.exclude` | string[] | `[]` | POSIX-style globs excluding paths from cart/standalone/meta discovery |
| `metaFiles` | string[] | `[]` | POSIX-style globs relative to the workspace folder loading user LuaCATS meta stubs |
| `budget.warningThreshold` | integer 1–100 | `90` | Percentage of token/character limit that triggers advisory threshold warnings |
| `budget.warnings` | boolean | `true` | Enables advisory threshold warnings; over-limit diagnostics remain enabled |
| `budget.codeLens` | boolean | `true` | Shows budget summary code lenses on carts/standalone units/included-file contexts |
| `diagnostics.severities` | map code → severity | `{}` | Overrides default severity for budget, type/annotation, and lint codes |
| `inlayHints.types` | boolean | `true` | Shows inferred type inlay hints for unannotated declarations |
| `inlayHints.parameterNames` | boolean | `true` | Shows parameter-name inlay hints at resolved call arguments |
| `formatter.columnWidth` | integer 0–1000 | `80` | Approximate display-column width for wrapping; `0` disables width-driven wrapping |
| `formatter.lineEndings` | `preserve`/`unix`/`windows` | `preserve` | Line-ending output for code regions |
| `formatter.quoteStyle` | `autoPreferDouble`/`autoPreferSingle`/`forceDouble`/`forceSingle` | `autoPreferDouble` | Short-string quote normalization |
| `formatter.callParentheses` | `always`/`noSingleString`/`noSingleTable`/`none`/`input` | `none` | Parentheses normalization for single string/table call sugar (default token-minimizing) |
| `formatter.spaceAfterFunctionNames` | `never`/`definitions`/`calls`/`always` | `never` | Space before function/call parentheses |
| `formatter.blockNewlineGaps` | `never`/`preserve` | `never` | Blank-line gaps at block edges |
| `formatter.collapseSimpleStatement` | `never`/`input`/`functionOnly`/`conditionalOnly`/`always` | `never` | Collapse eligible simple standard blocks to one line |
| `formatter.sortRequires` | boolean | `false` | Sort consecutive top-level `local NAME = require(...)` blocks |
| `lint.preset` | `off`/`recommended`/`strict` | `recommended` | Lint rule preset; `off` disables lint, `strict` adds stricter checks |
| `lint.options.*` | per-rule object | see below | Per-rule lint options (`empty-if`, `empty-loop`, `shadowed-local`, `unused-local`, `unused-parameter`, `unscoped-global-write`, `cyclomatic-complexity`, `multiple-statements`) |
| `experimental.budgetNotifications` | boolean | `true` | Enables the optional custom budget protocol used by bundled plugin status bars/breakdown snapshots |

### `files.standaloneLuaGlobs`

Standalone `.lua` analysis is opt-in: plain Lua files are not analyzed unless
they are included by a discovered cart or matched by these globs. Hidden
directories, excluded paths, meta files, and files included by a cart are not
treated as standalone units. Cart participation wins over standalone mode.
Editor plugins also have an explicit `pico8-lua` mode and an enable command
for the current buffer.

### `workspace.exclude`

Excludes match file and directory paths relative to the workspace folder.
Excluding a directory prunes its subtree (`vendor` and `vendor/**` both hide
that subtree). Explicit `#include` targets are still followed in read-only
mode even outside roots/excludes. Hidden directories (`.`-prefixed) are
skipped by a fixed rule independent of this list.

### Glob syntax

All glob keys use the same POSIX-style syntax relative to the workspace
folder:

- `*` and `?` do not cross `/`; `**` crosses path segments (`**/` matches zero
  or more leading segments)
- `[...]` character classes; `\` escapes a literal character on every platform
- No brace expansion (`{a,b}`) or `!` negation
- Invalid patterns produce a configuration warning and are ignored

### `metaFiles`

Meta files are user-authored LuaCATS stubs defining workspace-specific types
and APIs (for example PICO-8 engine extensions or game globals):

```lua
---@meta
---@class Player
---@field x number
---@field y number
---@field speed number

---@param message string
function draw_message(message) end
```

- Meta files are loaded per workspace folder and injected into carts and
  standalone units owned by that folder (included `.lua` files inherit the
  cart's meta context).
- Explicit `metaFiles` entries are treated as meta stubs even without an
  explicit `---@meta` marker. Stub bodies are not checked for runtime
  diagnostics.
- Meta files never count toward cart token/character budgets and are not
  merged into assembled cart code.
- Precedence: embedded catalog (lowest) < workspace meta files < inline cart
  declarations/annotations (highest). Definitions participate in completion,
  hover, definitions, signature help, and type checking.
- Malformed annotations/conflicts and syntax errors in meta files are reported
  on the meta document itself, even when the meta file is not open.

### `budget.*`

PICO-8 limits are fixed at **8192 tokens** and **65535 characters** for the
assembled program (all cart tabs and expanded top-level includes). At the
warning threshold, `token-threshold`/`char-threshold` diagnostics appear;
over the limit, `token-limit`/`char-limit` errors appear. `budget.warnings =
false` additionally suppresses the threshold codes regardless of
`diagnostics.severities` overrides; limit diagnostics remain active.
`budget.codeLens = false` hides budget summary lenses while hover breakdowns
remain available.

### `diagnostics.severities`

Accepted values: `error`, `warning`, `information`, `hint`, `off`. Unknown
codes or values warn and are ignored. Budget/type/annotation codes:

| Code | Default | Notes |
|---|---|---|
| `token-threshold` | warning | Advisory token budget threshold |
| `token-limit` | error | Over token limit |
| `char-threshold` | warning | Advisory character budget threshold |
| `char-limit` | error | Over character limit |
| `param-type-mismatch` | error | Argument/self/generic constraint mismatch |
| `missing-parameter` | error | Missing required argument |
| `redundant-parameter` | warning | Extra argument not accepted by a signature |
| `return-type-mismatch` | error | Return value does not match annotation |
| `assign-type-mismatch` | error | Assignment/initializer/field mismatch |
| `operator-type-mismatch` | error | Invalid operator operands |
| `not-callable` | error | Calling a non-callable value |
| `not-indexable` | error | Indexing a non-indexable value |
| `unknown-field` | warning | Missing field on closed class/table shape |
| `undefined-global` | warning | Global not defined in cart/meta/catalog |
| `cast-type-mismatch` | warning | `@cast` incompatible with concrete type |
| `deprecated` | off | Reference to a `@deprecated` symbol |
| `type-declaration-conflict` | warning | Conflicting declarations/fields |
| `malformed-annotation` | warning | Malformed recognized LuaCATS annotation |
| lint codes | preset (`warning`/`hint`) | See [linting.md](specs/linting.md) for the 35 lint codes; `strict` adds `deprecated` warning default |

Syntax, cart structural, include, and unsupported-format diagnostic severities
are fixed defaults (`syntax-error`/include errors are errors; cart structural
warnings are warnings; `unsupported-cart-format` is a warning). Suppress type,
annotation, and lint diagnostics locally with `---@diagnostic` directives, for
example:

```lua
---@diagnostic disable-next-line: undefined-global
custom_global = 1
```

Directives only affect type/annotation/lint diagnostics, not syntax, budget,
cart, or include diagnostics.

### `inlayHints.*`

Both options default to `true`:

- `inlayHints.types` — type hints after unannotated local/global/loop
  declarations with concrete inferred types (not shown when explicitly
  annotated)
- `inlayHints.parameterNames` — parameter-name hints at resolved call
  arguments (hidden when ambiguous or already named)

Inlay hints are display-only; disabling them does not affect diagnostics,
formatting, or budget code lenses.

### `lint.*`

The linter is enabled by default with the `recommended` preset. `off`
disables all lint rules; `strict` adds stricter scope/style/complexity rules
and enables the existing `deprecated` type diagnostic at warning severity
unless overridden. Per-rule options:

- `lint.options.empty-if.commentsCount` / `empty-loop.commentsCount` (default
  `false`): when `true`, comments make an otherwise empty block non-empty.
- `lint.options.shadowed-local.ignorePattern`,
  `unused-local.ignorePattern`, `unused-parameter.ignorePattern`, and
  `unscoped-global-write.ignorePattern` (RE2 regexps; default `^_`).
- `lint.options.unused-parameter.allowUnusedSelf` (default `true`).
- `lint.options.cyclomatic-complexity.maximumComplexity` (default `40`).
- `lint.options.multiple-statements.oneLineIf`
  (`breakReturnOnly`/`allow`/`deny`; default `breakReturnOnly`).

Explicit `diagnostics.severities` entries override preset defaults (`off`
disables a rule; a non-`off` severity enables a rule outside the preset).
Lint quick fixes appear in editors; `source.fixAll.picolsp` applies safe
auto-fixes. See `docs/specs/linting.md` (or [linting.md](specs/linting.md))
for the full rule catalog and token-saving/formatter interaction.

### `formatter.*`

Formatting style options merge per leaf key across workspace config and LSP
settings. Indentation is not configured here: LSP `FormattingOptions`
(`tabSize`, `insertSpaces`; default 2 spaces) override indentation per
request. `columnWidth: 0` means no width-driven wrapping. `lineEndings:
preserve` keeps original per-line endings; `unix`/`windows` normalize code
regions while keeping `.p8` non-code bytes untouched. `callParentheses`
default `none` omits parentheses for single string/table call sugar to save
tokens; use `input` to preserve authored parentheses or `always` to
parenthesize (subject to existing lint conflict gating). Unary `-`/`~` plus
an immediately following numeric literal remains adjacent so PICO-8 sign
folding is never lost. Unknown keys or invalid values warn and fall back per
key. See [`docs/specs/PHASE_9.md`](specs/PHASE_9.md) and
[`docs/specs/linting.md`](specs/linting.md).

### `experimental.budgetNotifications`

Controls the optional capability-negotiated custom budget protocol
(`picolsp/budget` notifications and `picolsp.getBudget` pull command). It
defaults to `true`. When disabled, the server omits custom capabilities for
affected workspace roots/units and bundled plugin status-bar/budget-snapshot
features are disabled; standard LSP code lens, diagnostics, and hover remain
complete budget feedback. In mixed-root workspaces custom messaging is gated
per unit; runtime changes stop notifications for affected units. See
[`PROTOCOL.md`](PROTOCOL.md) for the protocol.

## Editor settings layer

The editor settings API uses section `picolsp`. Keys mirror the `.picolsp.json`
structure (without the file wrapper), scoped per resource/workspace folder.
Editor settings override file keys and do not modify `.picolsp.json`.

- **VS Code:** install the standalone
  [`asimmons91/picolsp-vscode`](https://github.com/asimmons91/picolsp-vscode)
  extension and use settings such as `picolsp.budget.warningThreshold`,
  `picolsp.files.standaloneLuaGlobs`, `picolsp.workspace.exclude`,
  `picolsp.metaFiles`, `picolsp.diagnostics.severities`,
  `picolsp.inlayHints.*`, `picolsp.formatter.*`, `picolsp.lint.*`, and
  `picolsp.experimental.budgetNotifications`.
  Extension-only settings: `picolsp.binaryPath`, `picolsp.files.attachToLua`,
  `picolsp.trace.server`. The extension sends only explicitly configured
  server keys to the server, preserving `.picolsp.json` for unset keys. It
  also contributes language-scoped defaults enabling
  `editor.codeActionsOnSave` `source.fixAll.picolsp` (`"explicit"`) for
  `[pico8]`/`[pico8-lua]`, which users can override or set to `"never"` in a
  language-scoped block. See the
  [extension README](https://github.com/asimmons91/picolsp-vscode#readme).
- **Neovim:** install the standalone
  [`asimmons91/picolsp.nvim`](https://github.com/asimmons91/picolsp.nvim)
  plugin and pass the same server keys under `settings = { ... }` in
  `require('picolsp').setup({...})`; plugin options include `cmd`,
  `auto_download` (default `true`), `server_version`, `lua_attachment`,
  `server_log_level`, `log_file`, `fix_on_save`, and `statusline`. With the
  default `lua_attachment = 'auto'`, `.lua` files inside a `.p8` workspace are
  detected as `pico8-lua` while non-PICO-8 `.lua` files stay `lua` for
  `lua_ls`; see the
  [plugin README](https://github.com/asimmons91/picolsp.nvim#readme)
  (including the
  [LazyVim section](https://github.com/asimmons91/picolsp.nvim#lazyvim-and-lazynvim)).

Example VS Code `settings.json` fragment:

```json
{
  "picolsp.budget.warningThreshold": 85,
  "picolsp.files.standaloneLuaGlobs": ["src/**/*.lua"],
  "picolsp.metaFiles": ["*.meta.lua"],
  "picolsp.inlayHints.parameterNames": false
}
```

Example Neovim setup fragment:

```lua
require('picolsp').setup({
  settings = {
    budget = { warningThreshold = 85 },
    files = { standaloneLuaGlobs = { 'src/**/*.lua' } },
    metaFiles = { '*.meta.lua' },
    inlayHints = { parameterNames = false },
  },
})
```

## Schema and diagnostics reference

- JSON schema: [`docs/schemas/picolsp.schema.json`](schemas/picolsp.schema.json)
- Config semantics and validation rules:
  [`docs/specs/config.md`](specs/config.md)
- LuaCATS subset, type diagnostics, and meta-file precedence:
  [`docs/specs/types.md`](specs/types.md)
- Workspace discovery, excludes, and include graph:
  [`docs/specs/workspace.md`](specs/workspace.md)
