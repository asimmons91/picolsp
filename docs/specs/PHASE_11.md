# Phase 11 — Smart Enter and PICO-8 Indentation

**Status:** Stable (Phase 11 implemented)
**Phase:** 11
**Target PICO-8 version:** 0.2.7
**Related docs:** [IDEA.md](../IDEA.md), [ROADMAP.md](../ROADMAP.md),
[PHASE_6.md](PHASE_6.md), [PHASE_9.md](PHASE_9.md),
[formatting.md](formatting.md), [dialect.md](dialect.md),
[quirks.md](quirks.md), [PROTOCOL.md](../PROTOCOL.md),
[ARCHITECTURE.md](../ARCHITECTURE.md)

## 1. Purpose and resolved direction

Phase 11 adds editor-centric Enter behavior for PICO-8 code in
`picolsp.nvim` and `picolsp-vscode`, backed by an optional parser-aware
server helper:

- **Smart Enter (endwise-style):** pressing Enter after a standard block
  opener inserts an indented body line and its matching closer (`end` or
  `until`), leaving the cursor on the body line.
- **PICO-8-aware indentation:** pressing Enter after a PICO-8 shorthand
  `if`/`while` line keeps the cursor at the same block indentation instead of
  indenting as if it opened a block.
- **Clause handling:** `else`, `elseif ... then/do`, `end`, and `until` lines
  indent/dedent correctly without inserting duplicate closers.
- **Hybrid architecture:** both plugins ship a synchronous local classifier
  as the baseline and fallback; the server optionally advertises a
  capability-negotiated `picolsp/enter` helper built on the existing
  parser/CST. Plugins prefer a valid helper response when available and fall
  back locally otherwise.

Resolved decisions:

- **Hybrid, local-first architecture:** the plugin-local classifier is
  mandatory in both plugins. It is required for Neovim `indentexpr`, for
  availability when the server is absent/old/busy, and as the fallback for
  every helper failure. The server helper is optional protocol surface but
  is in scope for Phase 11 (not deferred).
- **PICO-8 shorthand is line-bounded:** `if (cond) stmt` and
  `while (cond) stmt` are complete single-line constructs. They open no
  block, get no `end`, and must not increase indentation for the following
  line (`SYN-001`, `SYN-004` in [dialect.md](dialect.md)).
- **Standard PICO-8 forms open blocks:** `if ... then`, `if ... do`,
  `while ... do`, `for ... do`, `function ...`, `do`, and `repeat` follow
  standard block rules (`SYN-002`). `repeat` pairs with `until`; all other
  block openers pair with `end`.
- **Bare `if (cond)` plus newline is invalid:** PICO-8 rejects a newline
  after the condition without `then`/`do` or a same-line shorthand body.
  Editors must not silently convert it to a standard block or indent it as
  one; the existing syntax diagnostic explains the problem.
- **No standard LSP Enter hook:** LSP has no request for "Enter was pressed"
  or "indent the next line". `onTypeFormatting` only handles single typed
  trigger characters and cannot control cursor placement; completion
  snippets remain a complementary standard-LSP feature.
- **Fallback matrix:** missing plugin/server capability, server errors,
  timeouts, stale document versions (`ContentModified`), unsupported
  protocol versions, malformed edits/cursor, or changed document/cursor use
  the local classifier. A valid server `status: "pass"` response is
  authoritative and does not invoke the local classifier.
- **No new `.picolsp.json` keys:** editor behavior is controlled by plugin
  settings (`smart_enter` in Neovim, `picolsp.smartEnter.enabled` in VS
  Code). These settings toggle the smart-Enter mapping/command; the
  PICO-8-aware indentation rules (§5) remain active for PICO-8 filetypes.
  Server helper availability is negotiated through initialize capabilities,
  independent of `experimental.budgetNotifications`.
- **Interactive edits do not hard-fail on budget limits:** smart Enter may
  push a unit over the token/character budget. The edit is still applied;
  normal diagnostics/budget feedback reports the overage. This differs from
  formatting, whose batch edits can be refused before they are applied.
- **Editor integration is in scope:** both standalone plugin repositories
  must implement local behavior, helper negotiation/fallback, config/UI
  surfaces, guards, tests, and documentation as specified in §9 and §12.

**Boundaries:** no full auto-pairing, refactoring, reformatting, or converting
between PICO-8 shorthand and standard block forms; no automatic `then`
insertion after `if (cond)`; no `.p8.png`/`.p8.rom` editing; no edits to cart
headers, non-code sections, `-->8` marker text, or `#include` directives; no
multi-cursor smart edits in Phase 11 (single cursor/selection only; other
cases fall back to normal Enter); plain `lua`-mode buffers keep their normal
Lua editing behavior unless future work extends scope.

## 2. Packages, pipeline, and LSP surfaces

| Package / repo | Phase 11 responsibility |
|---|---|
| `internal/editing` (new) | Pure PICO-8 edit-plan model and CST-backed Enter/indent classifier, line/region checks, indent/EOL planning; shared reusable logic for the server helper |
| `internal/lsp` | Optional `picolsp/enter` custom request handler, capability negotiation/validation, origin-document mapping, stale-version error handling, no budget refusal |
| `internal/version` | Editing protocol version constant/list (`1`) |
| `internal/analysis` | Existing standard-LSP completion snippets (may add PICO-8-valid block/loop templates); no Enter logic |
| `internal/parser` / `internal/format` | Consumed by `internal/editing` for CST node kinds, token/line/region facts, PICO-8 shorthand classification, and block/long-token context; no behavior change required unless a helper is exposed |
| `picolsp.nvim` | Local classifier, PICO-8 `indentexpr`/`indentkeys`, buffer-local `<CR>` mapping, optional helper client with fallback, `smart_enter` setting, tests/docs |
| `picolsp-vscode` | Local classifier, `picolsp.smartEnter` command/keybinding/setting, optional helper client with fallback, improved language-config fallback, tests/docs |
| `docs` | This phase spec, protocol documentation for `picolsp/enter` when implemented, editor README updates, config/architecture references as needed |

The server helper is additive: all existing standard LSP capabilities,
diagnostics, formatting, snippets, budget protocol behavior, and standalone
CLI behavior remain unchanged. Standard LSP-only clients receive no custom
capability and lose no existing functionality.

## 3. PICO-8 line classification rules

The following cases are normative. Classification is based on code tokens,
ignoring whitespace and comments; strings, long comments, and long strings
must not contribute keyword tokens.

| Line form (at end of line, no matching closer on the same line) | Smart Enter result | Ordinary indent result |
|---|---|---|
| `function f(...)`, `local function f(...)`, `function t:m(...)`, `function(...)`, `local f = function(...)` | body line + one level; insert `end` at base indent | next line + one level |
| `if cond then`, `if (cond) then`, `if cond do`, `if (cond) do` | body line + one level; insert `end` | next line + one level |
| `elseif cond then`, `elseif cond do` | body line + one level; **no closer** | next line + one level |
| `else` (clause line) | body line + one level; **no closer** | next line + one level |
| `for ... do`, `while cond do`, `while (cond) do` | body line + one level; insert `end` | next line + one level |
| standalone `do` | body line + one level; insert `end` | next line + one level |
| `repeat` | body line + one level; insert `until` | next line + one level |
| standard opener with an inline body and no same-line closer, e.g. `if x then y = 1` | next line at body indent; **no closer inserted** (body already started) | next line + one level |
| standard line already closed on the same line (`... end`, `... until ...`) | no special edit; normal newline | same indent |
| PICO-8 shorthand `if (cond) stmt`, `while (cond) stmt` (including same-line `elseif ... then`/`else` chains and bodies containing strings/comments with `then`/`do`) | newline at **same indent**; no closer, no indent increase | next line at same indent |
| bare invalid `if (cond)` / `while (cond)` (no `then`/`do`, no body, no newline continuation) | normal newline; no closer/indent increase | same indent |
| `end` / `until` line | normal newline | editor's normal dedent/same indent |
| line inside a multi-line long string or long comment | normal newline; do not alter indentation of token contents | unchanged |
| non-code cart line, `__lua__` boundary, section delimiter, `#include`, `-->8` marker | normal newline | unchanged |
| any line with a selection, middle-of-line cursor, completion popup/snippet active, rename input, or multi-cursor | normal Enter (plugin bypass) | normal Enter |

Notes:

- `if (x) do` is standard PICO-8 `if` (equivalent separator to `then`) and
  gets a block/`end`; `if (x) stmt` is shorthand and does not.
- PICO-8 permits `do` as the separator for standard `if`/`while`; the
  classifier must treat `do` as an opener separator only in that grammatical
  position, not as an arbitrary identifier or string token.
- Shorthand can contain nested same-line statements
  (`if (true) for i=1,2 do a=1 end`); these are still shorthand lines and do
  not open an outer block.
- A valid shorthand line contains no top-level `then`/`do` separator
  immediately after its condition; whitespace/comment placement does not
  matter.
- For standard openers/clauses, the indentation base is the current line's
  leading whitespace. One level is the editor's configured indentation unit
  (`insertSpaces`/`tabSize` or tabs per editor settings). The inserted closer
  uses the line's base indentation.
- Newline sequences preserve the document: CRLF stays CRLF, LF stays LF,
  bare CR stays CR.

## 4. Smart Enter behavior

### 4.1 Trigger and guards

Smart Enter runs only when all of the following hold:

- The editor is in insert mode (Neovim) / a writable text editor is active
  (VS Code) and the document is eligible (`pico8` or `pico8-lua`, including
  workspace `.lua` files whose editor language/filetype is `pico8-lua`).
  Buffers in plain `lua` mode remain excluded in Phase 11.
- Exactly one cursor/selection exists.
- The selection is empty and the cursor is at the end of the line (only
  trailing whitespace after it; a trailing line comment is part of the line
  before the cursor).
- No completion popup, snippet placeholder, rename input, or IME composition
  is active.
- The line is not in a non-code cart region, `#include` line, `-->8` marker,
  or multi-line long string/comment token.

If a guard fails, the plugin performs the editor's normal Enter unchanged.
Mid-line Enter never triggers smart closing insertion.

### 4.2 Edit shape and cursor placement

For a standard opener requiring a closer:

```lua
if x then
  |
end
```

The edit inserts, in one undoable operation, the newline plus body indentation
plus newline plus closer indentation plus closer, then places the cursor at
the end of the body line's indentation. Trailing comments on the opener line
stay on the opener line. Example with spaces (`tabSize=2`, `insertSpaces=true`):

```lua
if x then -- check
  |
end
```

For `elseif`/`else` clauses, insert only the body newline and indentation (no
closer). For shorthand lines, insert a newline with the same indentation as
the shorthand line and no closer. For ordinary lines and ineligible lines,
perform the editor's normal Enter.

The edit must be a single undo step; cursor movement after applying must not
create a second edit/undo boundary.

### 4.3 Budget interaction

Smart Enter is an interactive edit and is never rejected with a budget error;
the applied result is analyzed normally and budget diagnostics/budget
notifications update. This is intentionally different from document
formatting's hard budget refusal.

## 5. Ordinary Enter indentation

Ordinary Enter (including fallback Enter when smart Enter is disabled or
bypasses) must honor the PICO-8 line classification in §3:

- Standard block openers and clause lines indent the following line by one
  configured level.
- PICO-8 shorthand `if`/`while` lines do not indent the following line; the
  next line stays at the shorthand line's indentation.
- `end`/`until` lines follow normal editor dedent behavior.
- Inside a multi-line long string/comment, do not rewrite indentation of token
  contents; use normal editor behavior.
- `-->8` lines start at column 0; code after a marker has fresh top-level
  context.
- Unclosed grouping delimiters (`(`, `[`, `{`) may continue to use the
  editor's normal continuation indentation; they must not be mistaken for
  block openers or shorthand conditions.

In Neovim, `picolsp.nvim` must install a PICO-8-aware buffer-local
`indentexpr` and `indentkeys` for `pico8`/`pico8-lua` rather than inheriting
the runtime Lua indent file (which matches bare `if`/`while`/`for` and
over-indents shorthand). Plain attached `lua` buffers keep the user's Lua
indent behavior in Phase 11.

In VS Code, `language-configuration.json` indentation rules are a best-effort
fallback for cases where the extension command is bypassed. They should be
tightened to anchor `then`/`do` at line end (before an optional trailing
comment), support PICO-8 `if ... do`, and avoid matching strings/comments
where practical. The extension's smart-enter/indent command is authoritative
when active.

## 6. Standard LSP complement: snippets

The server's existing standard-LSP completion snippets remain supported and
are not replaced by Enter handling. They may be extended with additional
PICO-8-valid templates (for example generic `for`, `do`, method-function).
Snippets must not convert shorthand to standard forms or insert
PICO-8-invalid whitespace. Enter behavior is independent of accepting a
snippet.

## 7. Hybrid architecture decision

### 7.1 Option A: plugin-local classifier

Each plugin implements the §3 decision table locally (Lua in
`picolsp.nvim`, TypeScript in `picolsp-vscode`) using a small PICO-8-aware
line tokenizer.

**Pros**

- Synchronous, immediate, and non-blocking; no RPC round trip on Enter.
- Works when the server is absent, restarting, old, slow, or not negotiated.
- No custom protocol, no cross-repository protocol version matrix, no
  server-schema/documentation changes.
- Required anyway for Neovim `indentexpr`, which must be local and fast.
- Straightforward undo/cursor behavior inside each editor's edit model.

**Cons**

- Logic is duplicated in two languages and must stay in sync with parser
  quirks (`if ... do`, nested same-line shorthand, long comments/strings,
  cart sections, `#include`, `-->8`).
- A line-level scanner can misclassify unusual valid constructs (for example
  an opener with inline body or nested same-line compound statements); exact
  parity with the parser is harder.
- Shared test vectors need coordination across three repositories.

### 7.2 Option B: server-backed helper

Add an optional capability-negotiated request to the server that computes the
Enter plan from the existing parser/CST and source model; plugins submit
requests and apply returned edits.

**Pros**

- Single source of truth using the lossless CST and existing PICO-8 rules
  (`NodeShorthandIfStmt`/`NodeShorthandWhileStmt` vs standard node kinds,
  long-token state, cart code regions, source maps).
- Keeps plugins thin and makes Neovim/VS Code behavior identical, including
  edge cases.
- Server tests and parser fixtures cover the classification once.

**Cons**

- Adds a custom protocol surface, negotiation/versioning, docs, and release
  coupling across the server and both plugin repositories.
- Enter is latency-sensitive; an async request introduces cursor/version
  races and a timeout/fallback path. Neovim `indentexpr` still needs a local
  synchronous classifier, so the server helper cannot replace local logic.
- Requires careful validation of returned edits/cursor and a conservative
  policy for stale documents or over-budget edits.
- Server-only designs break when the server is unavailable or an older
  plugin/server pair is used unless a local fallback exists.

### 7.3 Chosen design: hybrid, local-first

Phase 11 adopts Option A as the mandatory baseline and Option B as the
optional accuracy layer:

1. Both plugins ship the local classifier and Enter/indent integration first;
   the feature works immediately without protocol changes.
2. The server adds the optional `picolsp/enter` request (§8), advertised
   through initialize capabilities and implemented with the parser/CST.
   Plugins send it only when negotiated, prefer a valid response, and fall
   back to the local classifier otherwise.
3. Fallback is required and normal: missing helper capability, server errors,
   timeouts, stale versions, malformed responses, or unsupported protocol
   versions invoke the local classifier. The local classifier must never throw
   or show errors; failure falls back to normal Enter.
4. Authoritative `status: "pass"` is not fallback: if the server successfully
   returns `status: "pass"`, the plugin performs normal Enter and does **not**
   run the local classifier, avoiding conflicting decisions.
5. Shared parity fixtures (§11) failure-gate divergence: local fallbacks must
   pass the common subset; the server helper must pass the full corpus,
   including parser-edge cases.

This gives exact PICO-8 grammar behavior when the server is healthy while
preserving responsive, offline-safe behavior and standard-LSP compatibility
when it is not.

## 8. Optional server helper protocol (`picolsp/enter`)

### 8.1 Capability negotiation

- Namespace: `picolsp`; protocol version integer `1`.
- Request method: `picolsp/enter`.
- Client capability in `initialize`:

```json
{
  "capabilities": {
    "experimental": {
      "picolsp": {
        "editing": { "versions": [1] }
      }
    }
  }
}
```

- Server capability returned in `InitializeResult.capabilities.experimental`
  when capable:

```json
{
  "experimental": {
    "picolsp": {
      "editing": { "versions": [1] }
    }
  }
}
```

- Negotiation uses the highest common version, independent of the budget
  protocol and `experimental.budgetNotifications`. Clients must not send
  `picolsp/enter` unless negotiated. Unknown JSON keys are ignored; additive
  optional fields stay within version 1.
- Duplicate/non-integer/empty version lists are invalid and negotiate no
  common version; absent/invalid capability means no helper request.

### 8.2 Request

```json
{
  "textDocument": {
    "uri": "file:///work/game.p8",
    "version": 7
  },
  "position": { "line": 3, "character": 12 },
  "options": {
    "tabSize": 2,
    "insertSpaces": true
  }
}
```

- `textDocument.version` must match the server's open-document overlay
  version; mismatch returns `ContentModified` (-32801) and the plugin falls
  back locally.
- `position` uses the negotiated LSP position encoding. It must be a cursor
  position at end of line for smart-enter behavior; otherwise the server
  returns `status: "pass"` with no edits.
- `options` follows LSP formatting options semantics (`tabSize` default `2`
  when `0`/missing, bounded as in existing formatter options; `insertSpaces`
  false means one `\t` per level). Line endings are derived from the
  documented line/context and preserved by the server.

### 8.3 Response

```json
{
  "protocolVersion": 1,
  "status": "apply",
  "edits": [
    {
      "range": {
        "start": { "line": 3, "character": 12 },
        "end": { "line": 3, "character": 12 }
      },
      "newText": "\n  \nend"
    }
  ],
  "cursor": { "line": 4, "character": 2 }
}
```

- `status: "apply"`: `edits` is a non-empty, sorted, non-overlapping
  `TextEdit[]` whose ranges are within the requested document and whose
  bytes are restricted to Lua code regions. `cursor` is the post-edit LSP
  position where the insertion cursor must end up.
- `status: "pass"`: no special handling; `edits` is omitted/empty and the
  plugin performs normal Enter. Used for ineligible documents/sections,
  non-code text, long strings/comments, non-EOL positions, and ordinary lines
  that need no custom action.
- Protocol/request errors (invalid params, stale version, unavailable
  document, internal failure) are JSON-RPC errors; plugins treat all of them
  as fallback triggers.

### 8.4 Server implementation requirements

- Compute the plan from the current parsed unit/CST and origin bytes, using
  parser node kinds (`NodeShorthandIfStmt`, `NodeShorthandWhileStmt`
  explicitly non-blocking; standard statement nodes and
  `NodeFunctionExpr`/block openers for closers).
- Handle `.p8` code regions (`__lua__` only), `-->8` tab boundaries,
  `#include` lines, non-code sections, long strings/comments, CRLF/LF/bare CR,
  BOM/final-newline bytes, and included/standalone `.lua` documents.
- Never edit non-code cart bytes, `#include` filenames, `-->8` marker text,
  or lines inside long tokens.
- Never hard-fail on budget limits for smart Enter; return the plan and let
  normal analysis report the resulting counts.
- Return `ContentModified` on stale document versions and `InvalidParams` for
  malformed params; malformed/incomplete code must not panic and may use
  best-effort classification or `pass`.
- Register the custom method in the LSP connection handler and advertise it
  only when negotiated; no custom capability/advertisement when no client
  capability or no common version.

## 9. Editor plugin requirements (normative)

Both standalone plugin repositories must implement these requirements and
pass their own test suites plus the shared fixture cases.

### 9.1 Shared plugin requirements

- **Scope:** only `pico8` and `pico8-lua` buffers by default; attached plain
  `.lua` buffers keep their normal Lua editing behavior in Phase 11.
- **Guard order:** check single cursor/selection, empty selection, end-of-line
  cursor, no completion popup/snippet/rename/IME, then try helper (if
  negotiated), then local fallback, then normal Enter.
- **Request handling:** include `textDocument.uri`, `textDocument.version`,
  `position`, and `options` (`tabSize`, `insertSpaces`) in `picolsp/enter`.
  Use a bounded timeout (default 100 ms). Never send the request without
  negotiation. Validate `protocolVersion`, status, edits, ranges, and cursor;
  reject malformed or out-of-bounds edits and fall back.
- **Stale/in-flight safety:** capture document version/selection (Neovim:
  `changedtick`/cursor; VS Code: document version/selection/active editor)
  before the request. If changed or `ContentModified` arrives, discard the
  response and evaluate the local classifier at the current cursor.
- **Authoritative pass:** valid `status: "pass"` means normal Enter; do not
  run the local classifier afterward. Fallback triggers are §7.3/§9.1 only.
- **Fallback safety:** local classifier failure must result in normal Enter;
  fallback events are logged at debug level only (no user-facing error
  notifications per Enter).
- **Edit application:** apply all edits in one undoable operation; place
  cursor at the returned/local body position; preserve document EOL
  (CRLF/LF/bare CR), indent unit from editor settings, and untouched bytes.
- **Settings:** Neovim `smart_enter` boolean default `true`; VS Code
  `picolsp.smartEnter.enabled` boolean default `true`. The setting toggles
  the smart-Enter mapping/command; PICO-8-aware indentation remains active
  for PICO-8 filetypes. No `.picolsp.json` keys. No compatibility warning
  when the server lacks `picolsp.editing`; local behavior simply applies.
- **Docs/tests:** update each plugin README/CHANGELOG and add unit/editor
  tests covering smart Enter, shorthand indentation, helper fallback, guards,
  undo/cursor/EOL, and plain-Lua non-interference.

### 9.2 Neovim plugin (`asimmons91/picolsp.nvim`) requirements

Implement in the standalone plugin repository:

- **Config:** add `smart_enter` (boolean, default `true`) to `config.lua`
  defaults/validation; document it. No new `.picolsp.json` keys.
- **Local modules:** add a pure local classifier/editor module (for example
  `lua/picolsp/indent.lua` or `lua/picolsp/enter.lua`) implementing §3/§5:
  lexical state, PICO-8 shorthand/standard classification, cart regions,
  `indentexpr` decision function, smart-enter plan, and fallback behavior.
- **Buffer setup:** in `init.lua` FileType/attach handling for `pico8` and
  `pico8-lua`, install:
  - buffer-local `indentexpr` using the local classifier and `indentkeys`
    entries for `end`, `until`, `else`, `elseif`; do not inherit
    `runtime/indent/lua.vim` behavior for PICO-8 buffers;
  - buffer-local insert-mode `<CR>` mapping only when `smart_enter` is
    enabled; do not install it on plain `lua` buffers or overwrite an
    existing user buffer-local `<CR>` mapping. `smart_enter = false` leaves
    the PICO-8 `indentexpr`/`indentkeys` active but uses normal Enter
    without smart closing insertion.
- **Mapping behavior:** the `<CR>` callback must:
  - guard `pumvisible()`, active snippets, rename input, IME, multiple
    cursors, non-empty selection, and non-EOL cursor; fall through to normal
    Enter without recursion;
  - if the attached `picolsp` client advertised `picolsp.editing`, call
    `request_sync("picolsp/enter", params, timeout_ms, bufnr)` (default
    100 ms) with the current buffer text/version/cursor/options; validate the
    response and check `changedtick`/cursor before applying;
  - otherwise/on any fallback trigger use the local classifier;
  - apply all edits atomically as one undo step (single `nvim_buf_set_text`
    for single-range plans; coalesce multi-edit plans or undo-group them),
    set cursor to the body position, and mark the mapping handled so no extra
    newline is inserted; on fallback/not handled, perform normal Enter;
  - use `expandtab`/`shiftwidth`/`tabstop`-appropriate indentation and
    preserve the buffer's line endings.
- **Compatibility:** negotiate capability from `InitializeResult` separately
  from budget compatibility/version warnings; older servers without
  `picolsp.editing` continue working with local fallback silently.
- **Tests:** headless Neovim tests for standard openers/closers, shorthand
  `if`/`while` indentation (including strings/comments containing
  `then`/`do`, `if ... do`, nested same-line statements), `repeat`/`until`,
  clauses, `.p8`/`#include`/`-->8`/long-token boundaries, tabs vs spaces,
  CRLF/LF, undo/cursor placement, completion-popup/selection guards, local
  fallback when server absent/error/timeout/stale/malformed, authoritative
  `pass`, `smart_enter = false`, and plain `lua` non-interference.
- **Docs:** update plugin README (setup option, behavior, fallback/older
  server behavior, no auto-conversion) and CHANGELOG.

### 9.3 VS Code extension (`asimmons91/picolsp-vscode`) requirements

Implement in the standalone extension repository:

- **Config/commands/keybindings (`package.json`):** add setting
  `picolsp.smartEnter.enabled` (boolean, default `true`, resource/window
  scope as appropriate), command `picolsp.smartEnter`, and an `enter`
  keybinding for `pico8`/`pico8-lua` with guards (`editorTextFocus`,
  `!editorReadonly`, `!suggestWidgetVisible`, `!inSnippetMode`,
  `!renameInputVisible`, etc.; include config guard if supported). Add
  setting normalization/mapping in `src/settings.ts` and tests.
- **Local modules:** add pure local classifier/edit module (for example
  `src/smartEnter.ts` or `src/indent.ts`) implementing §3/§5 decisions,
  token/lexical handling, cart region checks, and fallback behavior.
- **Command handler (`src/extension.ts` + `src/client.ts`):**
  - validate active writable editor, language id (`pico8`/`pico8-lua`; plain
    attached `lua` excluded), single empty selection, cursor at EOL, and no
    widget/snippet/rename/IME conflict; otherwise execute the built-in normal
    newline command;
  - when the language client advertised `picolsp.editing`, send
    `picolsp/enter` with URI, document version, position, and options
    (`editor.tabSize`/`editor.insertSpaces`); use a bounded timeout
    (default 100 ms); capture document version/selection/active editor;
  - validate response/protocol version/edits/cursor and document/editor state
    before applying; on any fallback trigger run the local classifier;
  - apply edits in one `TextEditor.edit`/`WorkspaceEdit` undo step, set
    selection to the returned/local cursor, preserve EOL/tab settings; never
    show per-Enter error notifications; if not handled, dispatch the built-in
    newline command without recursion;
  - do not run local classifier after authoritative `status: "pass"`.
- **Language configuration:** tighten `language-configuration.json`
  `indentationRules` as best-effort fallback (anchor `then`/`do` before
  optional trailing comment, support PICO-8 `if ... do`, avoid shorthand
  over-indentation). Do not use `onEnterRules` `appendText` as the primary
  smart-end mechanism because it cannot place the cursor before the closer.
- **Compatibility:** negotiate editing capability from initialize result
  independently of budget protocol/version compatibility warnings; older
  servers without capability use local fallback silently; no restart required
  when toggling `picolsp.smartEnter.enabled`.
- **Tests:** vitest unit tests for local classifier/decision table and helper
  response validation/edit planning; extension-host tests for command/keymap
  behavior, guards, custom helper fallback (absent/error/timeout/stale/
  malformed), authoritative `pass`, cursor/undo/EOL preservation, language
  config fallback, and non-interference with plain Lua files.
- **Docs:** update extension README (setting, keybinding/command behavior,
  PICO-8 shorthand semantics, fallback/older server behavior) and CHANGELOG.

## 10. Fallback matrix and validation

| Event | Plugin action | Local classifier run? |
|---|---|---|
| Editing capability absent / no common version | Local classifier plan (smart edit or normal Enter) if smart Enter active | Yes |
| Server disconnected/not attached | Local classifier | Yes |
| Request error/timeout | Local classifier at current cursor | Yes |
| `ContentModified` / document version or cursor changed | Discard response; local classifier at current state | Yes |
| Unsupported protocol version, malformed/out-of-bounds edits/cursor | Discard response; local classifier | Yes |
| Valid `status: "apply"` | Apply edits + cursor at returned position | No |
| Valid `status: "pass"` | Perform normal Enter | No |
| Guard fails (selection, mid-line, popup, etc.) | Editor normal Enter | No |
| Local classifier throws/fails | Editor normal Enter | — (safety fallback) |

All client-side validation failures must be non-fatal and produce no user
error notification. Valid helper responses must be applied atomically; a
stale response must never be applied to a changed buffer.

## 11. Verification, fixtures, and test matrix

Create shared decision fixtures (for example `testdata/editing/` in the main
repository; plugin repos copy/vendor or generate equivalent fixture vectors)
with source text, cursor position, indent options, expected
status/edits/cursor, and tags (`common` for local fallback parity,
`server-only` for parser-exact cases). Required coverage:

- standard openers/closers: named/local/method/anonymous functions, standard
  `if ... then`/`if ... do`, numeric/generic `for`, `while`, `do`, `repeat`
  (`until`), nested blocks;
- shorthand: `if (cond) stmt`, multiple same-line statements, same-line
  `elseif ... then`/`else`, `while (cond) stmt`, bodies containing
  `then`/`do` in strings/comments, nested same-line compound statements,
  bare invalid `if (cond)`/`while (cond)`;
- clauses and already-closed lines: `else`, `elseif ... then/do`,
  `end`/`until`, same-line `... end`/`... until ...`;
- lexical/cart boundaries: line comments, `//` comments, long comments/
  strings, P8SCII escapes, long bracket levels, `.p8` header/sections,
  `__lua__`, `-->8`, `#include`, CRLF/LF/bare CR, tabs vs spaces, trailing
  comments;
- ineligible positions: header/non-code/`#include`/`-->8` lines, cursor
  inside long token, mid-line cursor, selection/multi-cursor, unsupported
  `.p8.png`/`.p8.rom`;
- protocol: negotiation with/without editing capability, budget disabled but
  editing enabled, duplicate/invalid versions, stale `ContentModified`,
  malformed/unsupported responses, timeout/error fallback, over-budget edit
  still applied, server helper in included `.lua`/`.p8` origin documents;
- server unit/fuzz tests: `internal/editing` pure planner and LSP
  `picolsp/enter` handler over arbitrary/incomplete code without panic;
- editor integration (normative in §9.2/§9.3): Neovim headless tests and VS
  Code vitest/extension-host tests, including fallback when the server helper
  is absent.

Benchmarks: max-size cart/workspace helper request latency and local
classifier timing should stay within interactive bounds; no regression to
existing diagnostics/formatting benchmarks when the helper is unused.

## 12. Implementation work packages

1. **Shared model and fixtures:** implement `internal/editing` pure plan/
   classifier over parser/CST/tokens/source facts, add §11 fixture corpus and
   server unit/fuzz tests; expose any needed pure helpers from parser/format
   without changing existing behavior.
2. **Neovim plugin baseline:** implement local classifier, PICO-8
   `indentexpr`/`indentkeys`, buffer-local `<CR>` mapping, `smart_enter`
   config, guard/undo/cursor/EOL behavior, and headless tests/docs in
   `picolsp.nvim` (works without server helper).
3. **VS Code extension baseline:** implement local classifier,
   `picolsp.smartEnter` command/keybinding/setting, guards/undo/cursor/EOL,
   improved `language-configuration.json` fallback, and vitest/extension-host
   tests/docs in `picolsp-vscode` (works without server helper).
4. **Server helper protocol:** add `internal/version` editing protocol
   constants, `picolsp/enter` handler and capability negotiation in
   `internal/lsp`, custom connection method registration, validation/error
   paths, protocol tests, and `docs/PROTOCOL.md` (or dedicated protocol
   section) updates.
5. **Hybrid client integration:** add capability negotiation and
   `picolsp/enter` client request/validation/fallback to both plugins
   (retaining local-first behavior), add fallback-matrix tests in both plugin
   repos, and verify old-server/missing-capability behavior.
6. **Docs/verification closeout:** update `formatting.md`/`ARCHITECTURE.md`/
   relevant docs and plugin README/CHANGELOGs; add snippets improvements if
   included; run all Go/plugin/CI gates and record spec status/change log.

## 13. Exit criteria

- §3 classification and §4/§5 Enter behavior are implemented in both plugins
  and the optional `picolsp/enter` server helper, with shared fixtures passing
  (common subset in local classifiers; full corpus in server helper).
- Hybrid negotiation/fallback works exactly per §7.3/§9/§10: capability
  independent from budget protocol, valid `apply` applied, valid `pass`
  authoritative, all fallback triggers local, stale/malformed responses
  rejected, no user error notifications.
- Neovim requirements in §9.2 are satisfied: `smart_enter` config,
  `indentexpr`/`indentkeys`, `<CR>` guards/atomic edit/cursor/EOL, helper
  request+fallback, older-server compatibility, tests and docs.
- VS Code requirements in §9.3 are satisfied: setting/command/keybinding,
  guard/atomic edit/cursor/EOL, helper request+fallback, language-config
  fallback, older-server compatibility, settings mapping/tests and docs.
- PICO-8 shorthand never inserts `end` or increases indentation; standard
  openers insert the right closer; `elseif`/`else` never add closers;
  `if ... do`/`if ... then` standard distinction, string/comment token
  handling, cart/include/`-->8`/long-token/CRLF/BOM invariants, and
  over-budget interactive edits work as specified.
- All existing standard LSP/CLI/plugin behavior and CI gates pass; no
  non-code bytes edited; docs/spec references updated.

## 14. Deferred and follow-up candidates

- Multi-cursor smart Enter and selection-based block wrapping.
- Smart matching/closing edits beyond Enter (selection expand, auto-pairing,
  matching `end` refresh on rename/refactor).
- Attached plain `.lua` smart-enter/indent opt-in (keep normal Lua behavior
  in Phase 11).
- Parser-exact local fallback parity for pathological ambiguous constructs
  (server helper covers them when available; local fallback stays
  conservative).
- Additional editor clients beyond the two owned plugins; generic LSP
  clients continue to use standard LSP snippets/formatting.

## Change log

- 2026-12-24: Initial draft as `editing.md`: smart Enter, PICO-8 shorthand
  indentation, hybrid architecture analysis, fallback policy, optional
  `picolsp/enter` helper protocol.
- 2026-12-24: Promoted to Phase 11 spec; adopted hybrid server-helper +
  local-fallback design as the implementation direction; expanded normative
  Neovim (`picolsp.nvim`) and VS Code (`picolsp-vscode`) plugin requirements,
  protocol/implementation details, work packages, and exit criteria.
- 2026-12-25: Implemented Phase 11: server `internal/editing`,
  `picolsp/enter` helper protocol, shared fixtures, Neovim and VS Code local
  classifiers/smart Enter/indentexpr/language-config fallback, tests, and
  docs.
