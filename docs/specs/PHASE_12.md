# Phase 12 — P8SCII Glyph Snippets and Built-in Constants

**Status:** Stable (Phase 12 implemented)
**Phase:** 12
**Target PICO-8 version:** 0.2.7
**Related docs:** [IDEA.md](../IDEA.md), [ROADMAP.md](../ROADMAP.md),
[PHASE_3.md](PHASE_3.md), [PHASE_4.md](PHASE_4.md), [types.md](types.md),
[counting.md](counting.md), [dialect.md](dialect.md),
[catalog-workflow.md](catalog-workflow.md), [quirks.md](quirks.md),
[formatting.md](formatting.md), [linting.md](linting.md)

## 1. Purpose and resolved direction

Phase 12 adds P8SCII glyph support to the language server:

- **Glyph completion aliases:** typing a `p8-*` alias such as `p8-up`,
  `p8-o`, or `p8-heart` offers a completion item that inserts the canonical
  P8SCII glyph (`⬆️`, `🅾️`, `♥`) into the document.
- **Built-in glyph constants:** P8SCII button glyphs used in PICO-8 code
  resolve as built-in numeric constants instead of producing
  `undefined-global`.

The feature is **server-side and standard-LSP-only**. Both owned editor
plugins receive the new completion items and diagnostics through their
existing language clients; VS Code adds language-scoped completion
presentation polish and Neovim adds a default-off native completion fallback
with targeted triggering (§7), without custom plugin protocols or duplicated
server metadata.

Resolved decisions:

- **Standard LSP only:** glyph aliases are returned through the existing
  `textDocument/completion` provider as additional completion items. No new
  `picolsp/*` request, capability negotiation, LSP protocol version, or
  server version bump is added. No new `.picolsp.json` key or VS Code
  `picolsp.*` setting is added; Neovim's optional `native_completion` setup
  option is the only new client option (§7.4).
- **One cross-editor implementation:** the authoritative alias metadata and
  completion items live in the server. VS Code and Neovim do not need local
  snippet files, snippet-engine integration, or plugin mappings.
- **pico8-ls-compatible alias names:** aliases use lowercase `p8-<name>`
  names and cover the 45 named glyphs used by pico8-ls's snippet set in the
  initial release (for example `p8-up`, `p8-o`, `p8-x-key`, `p8-heart`).
  pico8-ls is a compatibility reference only; PICO-8 0.2.7 and
  `internal/counting/glyphs.go` remain the oracle for glyph text, encoding,
  and P8SCII codes. Full coverage of the 157 multibyte P8SCII glyphs (kana,
  remaining symbols, control codes) is deferred.
- **Literal single-glyph insertion:** each alias inserts exactly one glyph with
  no placeholders or tab stops. Items use completion kind `Snippet` with
  plain-text insertion (`InsertTextFormatPlaintext`) so clients without
  snippet expansion still insert the glyph literally.
- **Canonical UTF-8 only:** inserted text uses PICO-8 0.2.7's canonical UTF-8
  sequences, including VS16 variation selectors where required
  (`⬆️`, `⬅️`, `➡️`, `⬇️`, `🅾️`). Each inserted glyph counts as one character
  per `CHAR-007` in [counting.md](counting.md).
- **Dedicated trigger path:** `p8-*` is recognized as a hyphenated completion
  trigger token at a token boundary, separate from identifier completion and
  separate from the existing control-flow `curatedSnippets()` set. Accepting
  an item replaces the entire alias with the glyph. Normal identifier/member
  completion, ranking, and existing snippets remain unchanged.
- **Context policy:** glyph snippets are available in Lua code and inside Lua
  string/comment tokens. They are not offered in numbers, member context,
  `.p8` headers, non-code cart sections, section-delimiter lines, `-->8`
  marker lines, `#include` lines, or suppressed syntax spans. Symbol/API/
  keyword/control-flow completion remains suppressed in strings/comments/
  numbers exactly as before.
- **Built-in button constants are normative:** the PICO-8 0.2.7 manual
  documents button glyphs as valid `btn`/`btnp` button arguments
  (`Shift-L R U D O X`; button ids 0–5: left, right, up, down, O, X). The six
  button glyphs are built-in numeric constants 0–5 in this phase.
- **Glyph constants are probe-backed:** PICO-8 0.2.7 probes `ID-005`/`ID-006`
  (§6.2) confirmed all 26 Shift+A..Z glyphs (six buttons plus 20 other Shift
  glyphs) as predefined numeric constants with fixed-point values and
  assignment override behavior; these are implemented in `internal/p8scii` and
  the type environment. pico8-ls's `BuiltinConstants` list is a cross-check,
  not an oracle. A glyph alias still inserts its glyph as text regardless of
  whether the glyph is a runtime constant; non-Shift glyphs remain
  insertion-only until separately probed.
- **Single glyph metadata source:** a new server-owned metadata table drives
  both completion aliases and built-in glyph constants. Validation ties every
  entry to the canonical PICO-8 0.2.7 P8SCII table; the counting behavior and
  existing generated glyph table are not changed.
- **No unrelated behavior changes:** lexer/parser/counter/formatter/smart
  Enter/budget/lint rules/config/schema are unchanged except that recognized
  button glyph constants no longer trigger `undefined-global` and type-check
  as numbers. Unknown glyph identifiers and non-canonical glyph sequences
  continue to follow existing identifier/undefined-global rules.
- **VS Code language-scoped polish (manifest/config/tests only):** VS Code
  receives language-scoped `configurationDefaults` enabling
  `editor.quickSuggestions` for code, strings, and comments in `[pico8]`/
  `[pico8-lua]`, plus a `language-configuration.json` `wordPattern` update
  that treats `p8-*` aliases as single word tokens (§7.2). No runtime
  TypeScript extension code, commands, keybindings, settings UI, custom
  completion provider, or `contributes.snippets` is added.
- **Neovim opt-in native completion polish (§7.4):** `asimmons91/picolsp.nvim`
  adds a default-off `native_completion` setup option that enables Neovim's
  built-in `vim.lsp.completion` on PicoLSP buffers and installs a targeted
  `p8-*` autotrigger, gated on a server release that supports Phase 12.
  LazyVim/blink.cmp/nvim-cmp users keep the default off and use their existing
  completion engine; no new dependencies, default keymaps, global editor
  options, custom protocol, or plugin version/server-pin bumps are added.
  Both plugins receive the §7 docs updates.

**Boundaries:** no plugin-local snippet files, no LuaSnip/VS Code
`contributes.snippets` contribution, no user-defined aliases or configurable
prefixes, no full 157-glyph alias catalog, no P8SCII control-code/escape
insertion, no automatic conversion between literal glyphs and `\*`-style
escapes, no editing outside Lua code regions, and no new lint rules or
diagnostics for glyph usage.

## 2. Packages, pipeline, and LSP surfaces

| Package / repo | Phase 12 responsibility |
|---|---|
| `internal/p8scii` (new) | Canonical glyph metadata and alias catalog: glyph text, P8SCII code, name, alias, optional button id; validation and lookup/filter helpers; no LSP dependencies |
| `internal/analysis` | Origin-level `p8-*` trigger detection, context gating (code/strings/comments/suppression/member exclusion), glyph completion item construction, replacement spans |
| `internal/lsp` | Existing standard completion mapping; verify plaintext/snippet kind, filterText, text edit range, `isIncomplete` signaling (false for `p8-*` glyph responses; true for ordinary `p`/`p8` alias prefixes), and no capability/trigger-character changes |
| `internal/types` | Built-in glyph constants seeded into the type environment from `internal/p8scii`; exact numeric literal types, hover/type info, no `undefined-global` |
| `internal/lint` | No rule changes; inherits corrected type diagnostics and remains unchanged for glyph usage |
| `internal/counting` | No behavior change; canonical glyph-sequence oracle/cross-check for metadata validation and one-character counting |
| `internal/catalog` | No API/manifest entries or catalog kinds added; existing `pico8.button` alias type is used by typed constants |
| `internal/config` | No change: no new keys or schema entries |
| `internal/lexer` / `internal/parser` | No dialect change; existing identifier rules already accept bytes `>= 0x80` (`ID-003`). Add lexical/type coverage for canonical glyph tokens if missing |
| `internal/version` | No change: no new protocol version |
| `picolsp.nvim` | Opt-in native completion polish (§7.4): default-off `native_completion` config, built-in `vim.lsp.completion` attach/autotrigger module gated on supporting server version, headless tests, plus `README.md`/`CHANGELOG.md`/`AGENTS.md`; no new dependencies or default keymaps |
| `picolsp-vscode` | Language-scoped polish (§7.2): `package.json` quick-suggestion defaults, `language-configuration.json` `p8-*` word pattern, manifest/unit/extension-host tests, plus `README.md`/`CHANGELOG.md`/`AGENTS.md`; no runtime TypeScript changes |
| `docs` | This phase spec, domain-spec updates, quirks probe rows, architecture/roadmap/AGENTS/changelog closeout (§8) |

The server keeps `CompletionProvider.resolveProvider: false` and its trigger
characters (`[".", ":", "@"]`; `@` is owned by annotation completion in
[annotation-completion.md](annotation-completion.md), not glyph completion).
Clients request completion normally; the server returns glyph items only when
the request position is in a `p8-*` trigger token. No custom protocol
negotiation is involved.

## 3. P8SCII glyph model and alias catalog

### 3.1 Metadata model and invariants

`internal/p8scii` defines one immutable entry per named glyph with:

| Field | Meaning |
|---|---|
| `Alias` | Unique lowercase completion trigger alias matching `p8-[a-z0-9-]+` (for example `p8-up`) |
| `Name` | Short original human-readable name (for example `Up button`) |
| `Text` | Canonical PICO-8 0.2.7 UTF-8 glyph sequence, including VS16 where canonical |
| `Code` | P8SCII character code (`0..255`, matching `chr(Code)` in PICO-8 0.2.7) |
| `Button` | Optional button id `0..5` for the six button glyphs; absent otherwise |
| `Constant` | Probe-confirmed PICO-8 numeric runtime value for the 26 Shift+A..Z glyph constants (`ID-005`/`ID-006`); empty for insertion-only glyphs |

Validation and unit tests must enforce:

- the initial alias catalog contains exactly the 45 entries in §3.2, with
  unique aliases, unique canonical glyph texts, unique P8SCII codes, and
  lowercase kebab-case aliases;
- every `Text`/`Code` pair matches PICO-8 0.2.7's canonical multibyte glyph
  table in `internal/counting/glyphs.go` (from `printh(chr(0..255))`), and
  every alias glyph counts as exactly one character under `CHAR-007`;
- VS16-containing glyphs are stored in their canonical full sequence; no
  entry may strip a required variation selector;
- aliases are sorted deterministically for completion output and prefix
  filtering is ASCII case-sensitive (`p8-` matches all, `p8-u` matches only
  `p8-up`, exact aliases match once, unknown aliases match nothing);
- the six button entries encode the normative mapping in §6.1; no other entry
  claims a button id;
- all glyph entries are single glyphs without ASCII control characters or
  snippet metacharacters requiring escaping; no runtime code depends on a
  second hand-written copy of the table.

The existing 157-entry canonical sequence list in `internal/counting` remains
the counting oracle. Metadata validation cross-checks against it (via an
exported read-only test/validation helper or a cross-package test) without
changing counting output or runtime counting behavior. Unnamed glyphs in the
canonical table are not snippets or built-in constants in this phase.

### 3.2 Initial alias catalog (45 named glyphs)

All entries are available as completion aliases in §4. Button entries also
map to the built-in constants in §6.1.

| Alias | Glyph | P8SCII | Name | Button |
|---|---|---:|---|---:|
| `p8-left` | `⬅️` | 139 | Left button | 0 |
| `p8-right` | `➡️` | 145 | Right button | 1 |
| `p8-up` | `⬆️` | 148 | Up button | 2 |
| `p8-down` | `⬇️` | 131 | Down button | 3 |
| `p8-o` | `🅾️` | 142 | O button | 4 |
| `p8-x-key` | `❎` | 151 | X button | 5 |
| `p8-rect` | `█` | 128 | Full block | |
| `p8-rect-vertical` | `▮` | 16 | Vertical rectangle | |
| `p8-square-filled` | `■` | 17 | Filled square | |
| `p8-square-hollow` | `□` | 18 | Hollow square | |
| `p8-dot5` | `⁙` | 19 | Five-dot symbol | |
| `p8-dot4` | `⁘` | 20 | Four-dot symbol | |
| `p8-pause` | `‖` | 21 | Pause bars | |
| `p8-back` | `◀` | 22 | Left triangle | |
| `p8-forward` | `▶` | 23 | Right triangle | |
| `p8-jp-start-quote` | `「` | 24 | Japanese opening quote | |
| `p8-jp-end-quote` | `」` | 25 | Japanese closing quote | |
| `p8-yen` | `¥` | 26 | Yen sign | |
| `p8-interpunct` | `•` | 27 | Interpunct | |
| `p8-jp-comma` | `、` | 28 | Japanese comma | |
| `p8-jp-fullstop` | `。` | 29 | Japanese full stop | |
| `p8-jp-dakuten` | `゛` | 30 | Japanese dakuten | |
| `p8-jp-handakuten` | `゜` | 31 | Japanese handakuten | |
| `p8-circ-hollow` | `○` | 127 | Hollow circle | |
| `p8-checkerboard` | `▒` | 129 | Checkerboard | |
| `p8-jelpi` | `🐱` | 130 | Jelpi cat | |
| `p8-dot-pattern` | `░` | 132 | Dot pattern | |
| `p8-star-throwing` | `✽` | 133 | Throwing star | |
| `p8-star-5p` | `★` | 146 | Five-pointed star | |
| `p8-ball` | `●` | 134 | Ball | |
| `p8-heart` | `♥` | 135 | Heart | |
| `p8-eye` | `☉` | 136 | Eye | |
| `p8-man` | `웃` | 137 | Man | |
| `p8-house` | `⌂` | 138 | House | |
| `p8-face` | `😐` | 140 | Neutral face | |
| `p8-note` | `♪` | 141 | Musical note | |
| `p8-diamond` | `◆` | 143 | Diamond | |
| `p8-ellipsis` | `…` | 144 | Ellipsis | |
| `p8-hourglass` | `⧗` | 147 | Hourglass | |
| `p8-birds` | `ˇ` | 149 | Birds | |
| `p8-sawtooth` | `∧` | 150 | Sawtooth | |
| `p8-horiz-lines` | `▤` | 152 | Horizontal lines | |
| `p8-vert-lines` | `▥` | 153 | Vertical lines | |
| `p8-left-arc` | `◜` | 254 | Left arc | |
| `p8-right-arc` | `◝` | 255 | Right arc | |

Metadata names are original PicoLSP descriptions; alias compatibility with
pico8-ls is intentional and limited to the `p8-*` trigger names above. The six
button entries and the 20 other Shift+A..Z entries (`p8-rect`,
`p8-checkerboard`, `p8-jelpi`, `p8-dot-pattern`, `p8-star-throwing`,
`p8-star-5p`, `p8-ball`, `p8-heart`, `p8-eye`, `p8-man`, `p8-house`,
`p8-face`, `p8-note`, `p8-diamond`, `p8-ellipsis`, `p8-hourglass`,
`p8-birds`, `p8-sawtooth`, `p8-horiz-lines`, `p8-vert-lines`) carry
probe-confirmed `Constant` numeric values; the remaining 19 entries are
insertion aliases only until separately probed.

### 3.3 Sources and provenance

- **P8SCII codes/UTF-8:** PICO-8 0.2.7 canonical encoding table already pinned
  by `CHAR-007` and `testdata/counting/unicode-glyphs/`; each entry records
  its `Code` so validation can match `chr(Code)`.
- **Alias names:** pico8-ls `syntaxes/snippets.json` is a compatibility
  cross-check for the 45 `p8-*` names; it is not used at runtime and renamed
  or additional aliases require updating §3.2, metadata tests, and this spec.
- **Manual behavior:** the PICO-8 0.2.7 manual documents button glyphs for
  `btn`/`btnp` and is the normative source for the six button ids (§6.1).
- **Runtime behavior beyond buttons:** resolved by PICO-8 0.2.7 probes
  recorded in [quirks.md](quirks.md) under `ID-005`/`ID-006` (§6.2).

## 4. Completion trigger and context policy

### 4.1 Trigger token recognition

Normative recognition at a `textDocument/completion` request position:

1. **Origin bytes first:** the server inspects the requesting origin document's
   bytes immediately before the cursor offset before/alongside normal
   identifier-prefix scanning. Trigger detection applies in `.p8` code regions
   and included/standalone `.lua` documents.
2. **Token grammar:** scan left over ASCII lowercase `[a-z0-9-]` bytes. The
   candidate is a glyph trigger token only if:
   - it ends exactly at the cursor (the next byte, if any, is not
     `[a-z0-9-]`; a cursor in the middle of a token is not a glyph trigger);
   - it starts with the exact lowercase prefix `p8-`;
   - it is at a token boundary: the byte before the token start, if any, is
     not an ASCII identifier byte (`A-Z`, `a-z`, `0-9`, `_`), not `-`, and
     not a byte `>= 0x80` (so `xp8-up`, `_p8-up`, `♥p8-up`, and continuous
     `foo-p8-up` do not trigger);
   - it is not in member context: a trigger token immediately following `.`
     or `:` (member/colon receiver) does not offer glyph snippets.
   Short tokens such as `p8`, `p8foo`, `P8-up`, and ordinary identifiers are
   not trigger tokens. The `p8-` prefix itself is a valid trigger returning
   all aliases.
3. **Replacement span:** when a trigger is active, the replacement span is the
   entire trigger token `[triggerStart, cursorOffset)`. This span replaces the
   hyphenated alias as one unit; it is not split at `-` into an ordinary
   identifier prefix.
4. **Dedicated result path:** an active trigger returns **only** matching
   glyph completion items. It never mixes locals, globals, API functions,
   keywords, or existing curated snippets, and it does not fall back to normal
   name completion when no alias matches (unknown trigger → empty
   `CompletionList`). Existing completion items and ranking for non-trigger
   prefixes are unchanged (apart from the `isIncomplete` signaling in item 7).
5. **No new trigger characters for glyphs:** `CompletionProvider.triggerCharacters`
   adds no glyph-specific character (`-` is not advertised; `@` belongs to
   annotation completion). Clients surface glyph items through normal
   completion requests (for example while typing the following alias letters
   or via manual completion).
6. **Matching and ordering:** match aliases whose alias string has the typed
   trigger as a case-sensitive prefix; sort matches deterministically by alias
   (within the curated snippet ranking group; see §5). Accepting any item
   inserts exactly the glyph and leaves no residual alias characters.
7. **Incremental completion (`isIncomplete`):** ordinary non-trigger
   completion responses return `isIncomplete: true` while the identifier
   prefix at the cursor is a non-empty proper prefix of `p8-` (`p`, `p8`),
   including when the item list is empty, so clients re-request completion as
   the token grows through `-`. Active `p8-*` glyph trigger responses return
   `isIncomplete: false` because they carry the complete matching alias set;
   other non-trigger responses stay `isIncomplete: false`. This prevents
   clients from caching an ordinary `p*` response across the hyphen.

### 4.2 Context matrix

Glyph snippet availability is independent of whether the glyph is a runtime
constant. The matrix below is normative:

| Context at cursor | Glyph snippets | Non-glyph completion |
|---|---|---|
| Lua code position (not suppressed, not member context) | Yes | Unchanged (locals/globals/API/keywords/curated snippets) |
| Lua short-string or long-string token (`"..."`, `'...'`, `[[...]]`, `[=[...]=]`) | Yes, glyph items only | Suppressed as today |
| Lua line/long comment token (`--`, `//`, `--[[...]]`, `--[=[...]=]`) | Yes, glyph items only | Suppressed as today |
| Unterminated/incomplete string or comment token at EOF where the existing lexer token covers the cursor | Yes, glyph items only when unambiguously inside the token | Suppressed as today |
| Numeric literal token | No | Suppressed as today |
| Member context after `.` or `:` (including `obj.p8-...`) | No | Existing member completion behavior unchanged |
| `.p8` header lines (`pico-8 cartridge...`, version line) and section delimiter lines (`__lua__`, `__gfx__`, etc.) | No | No |
| Non-code `.p8` sections (`__gfx__`, `__label__`, `__gff__`, `__map__`, `__sfx__`, `__music__`, etc.) | No | No |
| `-->8` marker line | No | No |
| `#include` line (directive in normal lexical context) | No | No |
| Suppressed syntax spans (`SuppressedSyntaxSpans`, including nested/selected-tab include directive text) | No | No |
| `.p8.png` / `.p8.rom` unsupported inputs | No | No |
| Attached/standalone `.lua` (including included files analyzed in a cart unit) | Same policy as code/strings/comments above | Same as today |

Notes:

- The exception for strings/comments is limited to glyph snippet items. Do not
  lift `codeSuppressedAt`/suppression for symbol, API, keyword, or control-flow
  snippet completion; those remain suppressed in strings, comments, and
  numbers.
- `#include` text that is inside a long string/comment is not a directive
  (`INC-002`), so it follows the string/comment rule; real directive lines
  remain suppressed and must never be edited.
- `-->8` marker lines are explicitly excluded even though they are comment
  trivia in root code. Ordinary tab-name/comment lines inside Lua code follow
  the comment rule.
- Incomplete/malformed tokens marked as suppressed syntax spans remain
  suppressed; the policy never bypasses `isFlatSuppressed`. Where the lexer
  recognizes an unterminated string/comment token covering the cursor,
  glyph-only completion is allowed.
- Plain `lua` buffers are not analyzed by the server; supported PICO-8/attached
  Lua units follow the same matrix.

### 4.3 Source mapping, ranges, budget, and edits

- **Origin coordinates:** trigger recognition uses origin bytes and returns
  `ReplaceURI`/`ReplaceSpan` in the requesting origin document. For `.p8`
  tabs, `#include`d `.lua` files, repeated includes, and shared `.lua` files
  analyzed by multiple parents, the replacement range maps to the requesting
  document only; no edits target synthetic/flat or other files.
- **Position encoding:** LSP PositionCodec converts the replacement range in
  the negotiated encoding (UTF-8 preferred, UTF-16 fallback). Tests include
  lines with preceding multibyte glyphs/VS16 so byte ranges cannot leak into
  LSP positions.
- **Text edit:** the returned `TextEdit` replaces exactly the trigger token with
  the glyph; accepting it produces one glyph and nothing else. Completion
  editing follows normal client undo/budget behavior; completion is never
  rejected by budget checks. After acceptance, normal counting/budget
  analysis reports the glyph as one character (`CHAR-007`).
- **Deduplication:** multiple flat/unit mappings of the same origin position
  dedupe glyph items by the existing completion merge logic, preserving one
  item with the requesting document's replacement range.
- **No extra edits:** completion items use no `additionalTextEdits`,
  `command`, `commitCharacters`, import edits, or document-wide formatting.

## 5. Completion item shape and ranking

Glyph completion items use the existing `analysis.CompletionItem` and
`internal/lsp` mapping with these normative values:

| Field | Value |
|---|---|
| `label` | `<glyph> <Name>` (for example `⬆️ Up button`) |
| `kind` | `snippet` → LSP `CompletionItemKind.Snippet` |
| `detail` | `P8SCII <Code>`; append ` · button <Button>` for button entries (for example `P8SCII 148 · button 2`) |
| `documentation` | Markdown paragraph with glyph, name, alias, and `P8SCII chr(<Code>)`; button entries add `button <id>` and link to the PICO-8 manual `#BTN` anchor |
| `filterText` | `<alias>` (for example `p8-up`) |
| `sortText` | `6:<alias>` (curated snippet group after keywords; deterministic alias order) |
| `insertText` | canonical glyph text |
| `insertTextFormat` | `plaintext` |
| `replaceURI` / `replaceSpan` | requesting origin document and full trigger token range |
| `deprecated` | false |

- LSP response uses `TextEdit{Range: codec.RangeForSpan(replaceSpan), NewText:
  glyph}` and sets `InsertTextFormatPlainText` (even though kind is Snippet),
  `FilterText`, `SortText`, `Detail`, `Documentation`, and `InsertText`.
  `CompletionList.isIncomplete` is `false` for glyph trigger responses (see
  §4.1 for the ordinary `p`/`p8` prefix signaling); no resolve request is
  required.
- Existing completion groups 1–5 (locals, members, cart globals, built-in API,
  keywords) and group 6 control-flow snippets are unchanged. Glyph items never
  appear in ordinary identifier completion, member completion, or alongside
  non-glyph results in a trigger response.
- No `commitCharacters`, no `Deprecated` tag, no tags, no custom `data`.
- `CompletionItem` kinds/mapping in `internal/lsp/symbols.go` already maps
  `"snippet"` to LSP Snippet; verify no protocol/JSON field is dropped and
  add exact LSP-level assertions for all fields above.

## 6. Built-in glyph constants and diagnostics

### 6.1 Normative glyph constants

The PICO-8 0.2.7 manual's `BTN([B], [PL])` section documents button ids 0–5
as left, right, up, down, `button_o`, `button_x`, and states that a button
glyph may be used instead of a number for `B` (typed with `Shift-L R U D O X`
in the PICO-8 editor). The manual also documents button glyphs for `btnp`.
Probe `ID-006` additionally confirms that all 20 other Shift+A..Z glyphs are
predefined PICO-8 0.2.7 numeric constants with fixed-point values (for
example `♥`=20927.5, `█`=0.5, `🐱`=20767.5; exact values live in
`internal/p8scii` and the probe fixture).

The server registers all 26 probe-confirmed Shift+A..Z glyph constants (six
buttons plus 20 other Shift glyphs) for every type environment
(workspace/catalog layer, lowest precedence, not user/meta definitions):

| Glyph token | Numeric literal type | `pico8.button` | P8SCII code |
|---|---:|---:|---:|
| `⬅️` | 0 | yes | 139 |
| `➡️` | 1 | yes | 145 |
| `⬆️` | 2 | yes | 148 |
| `⬇️` | 3 | yes | 131 |
| `🅾️` | 4 | yes | 142 |
| `❎` | 5 | yes | 151 |

Normative behavior:

- Resolve by exact canonical token text (including VS16). The existing lexer
  identifier rules already accept bytes `>= 0x80` (`ID-003`), so no dialect
  change is needed; add lexer/type coverage for canonical glyph tokens.
- `btn(⬆️)`, `btnp(🅾️)`, and all six glyphs type-check as button ids/numbers;
  they are assignable to `pico8.button` and `number`, participate in normal
  numeric operations/type checking, and emit no `undefined-global`
  diagnostic (CLI and LSP).
- Recognized constants are available in `btn`/`btnp` arguments and ordinary
  expression positions as numeric constants according to the manual/probe
  values. Assigning to a glyph name in user code behaves like
  assigning/overriding an existing global (`LayerCatalog`/built-in
  precedence); user/meta/inline declarations shadow built-ins as with existing
  catalog globals, and no new diagnostic is added by this phase. Probe
  `ID-005` verifies PICO-8 reassignment (`⬆️ = 9` overrides the value 2).
- Non-canonical glyph tokens (for example `⬆` without VS16) are not recognized
  as built-in constants; they follow ordinary identifier/undefined-global
  rules. Canonical named glyphs that are not probe-confirmed built-ins (for
  example `○`, `▮`, or Japanese punctuation aliases) also remain ordinary
  identifiers and still warn when used unassigned.
- **Completion:** built-in glyph constants do not add raw glyph labels to
  ordinary identifier completion. Discoverable insertion is through the
  `p8-*` aliases (§4/§5); ASCII prefix completion output is unchanged.
- **Hover:** hovering a recognized glyph constant returns Markdown showing its
  type/kind (for example `(constant) ⬆️: 2` with a built-in/constant label),
  its name/P8SCII code, and its value/button id: button glyphs include the
  button id and a link to the PICO-8 manual `#BTN` section; other verified
  Shift glyphs show their `Constant value` (for example `♥`: 20927.5).
  Definition returns no target (built-in, like catalog built-ins). Add kind
  handling for `"constant"` in analysis hover as needed.
- **No catalog API entry/manifest change:** glyph constants are runtime
  language glyph metadata from `internal/p8scii`, not documented PICO-8 API
  function/callback/alias/class/enum entries. `pico8.button` remains the
  existing catalog alias `0|1|2|3|4|5`.
- **No lint/rule change:** lint diagnostics continue to inherit
  `undefined-global`/type behavior. `picolsp check`, LSP diagnostics, and
  typo/fix candidate behavior remain consistent; glyph built-ins must not
  appear as typo suggestions for ASCII identifiers. Existing suppression
  directives (`---@diagnostic ...`) continue to work.

### 6.2 Probe results (`ID-005` / `ID-006`)

Real PICO-8 0.2.7 oracle probe `testdata/probes/p8scii-glyph-constants/`
(`main.lua` + `meta.json` with captured `expected.rawOutput`; build 0.2.7 /
linux-amd64) records:

- **`ID-005` — button glyphs:** `⬅️`=0, `➡️`=1, `⬆️`=2, `⬇️`=3, `🅾️`=4,
  `❎`=5 are predefined number constants in expressions; `btn`/`btnp` accept
  glyph arguments (`btn("⬆️",0)` is `false`); assigning `⬆️ = 9` overrides
  the glyph global (before 2, after 9).
- **`ID-006` — other Shift+A..Z glyphs:** all 20 other Shift+A..Z glyphs
  evaluate as numbers with fixed-point values (`█`=0.5, `▒`=23130.5,
  `🐱`=20767.5, `♥`=20927.5, `✽`=-18402.5, …, exact outputs in the fixture);
  assigning `♥ = 7` returns 7. Non-Shift glyph aliases were not probed and
  remain insertion aliases only, not built-in constants.

The probe rows and fixture are verified; implementation keeps the observed
values in `internal/p8scii` metadata/tests and the `ID-005`/`ID-006` rows in
`docs/specs/quirks.md` in sync with this spec.

## 7. Editor plugin requirements (VS Code language-scoped polish; Neovim opt-in native completion)

Both editors already consume standard LSP completion items and diagnostics
from the language client; the new server items work automatically once the
server supports Phase 12. No custom plugin protocol, completion plumbing, or
plugin-side glyph metadata is required. VS Code receives two small
language-scoped editor configuration improvements plus tests (§7.2) to make
glyph completions appear automatically in strings/comments and to make
hyphenated `p8-*` aliases feel like single editor tokens; no runtime
TypeScript extension code is required. Neovim receives a default-off opt-in
built-in completion integration with a targeted `p8-*` autotrigger (§7.4) for
bare/minimal configs, while LazyVim/blink.cmp/nvim-cmp users leave it off and
use their existing completion stack. Do **not** add `contributes.snippets`,
snippet JSON, LuaSnip/VS Code snippet files, default keymaps, commands,
server/VS Code settings, custom completion providers, client middleware, or
capability flags in either plugin.

### 7.1 Shared plugin docs requirements

- Document that the feature is **server-provided** and requires a PicoLSP
  server release that includes Phase 12; older servers simply return no glyph
  items and cause no plugin errors or warnings.
- Document common aliases (`p8-left`, `p8-right`, `p8-up`, `p8-down`, `p8-o`,
  `p8-x-key`, plus a few non-button examples such as `p8-heart`, `p8-jelpi`,
  `p8-note`), the `p8-*` trigger form, and that accepting an item inserts the
  canonical glyph. Do not duplicate the full 45-row alias table in plugin
  docs; point to the server spec/repository as the authoritative table.
- Document context behavior briefly: works in Lua code and inside strings/
  comments; not offered in headers/non-code sections/`#include` lines/member
  context; no snippet engine or required plugin setting is needed (Neovim's
  optional `native_completion` is documented in §7.5).
- Keep docs concise and consistent with the existing README style (wrapped
  near 80 columns, plain bullets/tables). Do not add effort/timeline notes.
- Do not bump `PLUGIN_VERSION`/`EXTENSION_VERSION`, `MIN_SERVER_VERSION`, or
  `PINNED_SERVER_VERSION` as part of the feature implementation; version
  pinning/bundling remains a normal release-maintenance step once a server
  release containing Phase 12 is published.
- Run the existing plugin test suites to confirm no regressions. VS Code must
  add the manifest/unit/extension-host coverage specified in §7.2.4; Neovim
  must add the config/module/plugin/integration coverage specified in §7.4.4.

### 7.2 VS Code extension (`asimmons91/picolsp-vscode`) language-scoped polish (normative)

These changes are specific to VS Code's editor behavior. They are limited to
`package.json`, `language-configuration.json`, tests, and docs; they do not
add extension runtime code or custom completion logic.

#### 7.2.1 Language-scoped quick suggestions in code, strings, and comments

- Update `contributes.configurationDefaults` in `picolsp-vscode/package.json`
  for both `[pico8]` and `[pico8-lua]` while preserving the existing
  `editor.codeActionsOnSave` entry. Add the full `editor.quickSuggestions`
  object with all three contexts enabled (VS Code's schema also accepts
  equivalent boolean `true`; use one canonical form in the manifest and test
  schema-valid `on`/`true` enablement):

```json
"configurationDefaults": {
  "[pico8]": {
    "editor.codeActionsOnSave": {
      "source.fixAll.picolsp": "explicit"
    },
    "editor.quickSuggestions": {
      "other": "on",
      "comments": "on",
      "strings": "on"
    }
  },
  "[pico8-lua]": {
    "editor.codeActionsOnSave": {
      "source.fixAll.picolsp": "explicit"
    },
    "editor.quickSuggestions": {
      "other": "on",
      "comments": "on",
      "strings": "on"
    }
  }
}
```

- **Behavior:** in `pico8` and `pico8-lua` editors, VS Code automatically
  requests quick suggestions while typing in ordinary code, string literals,
  and comments. Typing a `p8-*` alias in any of those contexts can therefore
  show the server's glyph completion without requiring **Ctrl+Space**
  (manual invocation remains available). Plain `lua` and other languages keep
  their normal quick-suggestion behavior.
- **Server authority:** the language client remains the sole completion source;
  no extension completion provider, middleware, or client-side filtering is
  added. Inside strings/comments the server still returns glyph-only items, so
  enabling quick suggestions there does not surface PicoLSP API/global/keyword
  completion. On older servers, quick suggestions are simply empty/no-op in
  strings/comments and no error or warning is shown.
- **Precedence/override:** language-scoped contributed defaults follow existing
  VS Code precedence (same pattern as the existing `editor.codeActionsOnSave`
  default). Users can override/disable the behavior with a language-scoped
  `[pico8]`/`[pico8-lua]` block; document an explicit override example in the
  README. Do not add an extension setting for this.
- **Other suggest settings:** do not change `editor.wordBasedSuggestions`,
  `editor.suggest.showSnippets`, or other suggest settings as part of this
  phase; extension-host smoke tests must verify insertion and non-regression.
  If word-based suggestions make the popup unusable in practice, stop and
  update this spec before adding another default.

#### 7.2.2 `p8-*` word pattern in `language-configuration.json`

- Update `wordPattern` in `picolsp-vscode/language-configuration.json` to
  recognize completion alias tokens as single editor words while preserving
  ordinary Lua identifiers and hyphenated subtraction tokens:

```json
"wordPattern": "(?:p8-[a-z0-9-]*)|(?:[A-Za-z_][A-Za-z0-9_]*)"
```

- **Required behavior:**
  - `p8-up`, `p8-left`, `p8-o`, `p8-star-5p`, and the partial `p8-` are matched
    as single words;
  - ordinary identifiers still match unchanged (`print`, `local`, `p8foo`,
    etc.);
  - hyphenated non-alias text such as `a-b` is not matched as one word (`a`
    and `b` remain separate); `a-b` word operations must not regress;
  - uppercase/other spellings such as `P8-up` do not extend the lowercase
    `p8-` trigger alias; the server remains authoritative for trigger
    recognition and the full replacement range (wordPattern must not change
    what text gets inserted or replace text outside the server's TextEdit
    range);
  - selection/double-click/word motion treats a complete `p8-*` alias as one
    token, improving filtering/preview consistency around hyphenated aliases.
- Do not broaden `wordPattern` to P8SCII glyphs or other non-ASCII identifier
  forms in this phase; keep this change narrowly scoped to `p8-*` aliases. If
  extension-host/manifest verification shows the alternation causes any
  suggestion replacement, filtering, or `a-b` regression, do not ship it;
  keep the existing pattern and record the decision/update this spec.

#### 7.2.3 Explicit VS Code non-changes

- No runtime TypeScript changes in `src/` (`client.ts`, `extension.ts`,
  `settings.ts`, `smartEnter.ts`, `status.ts`, `breakdown.ts`, `binary.ts`);
  no new extension activation logic, client capabilities, or middleware.
- No new commands, keybindings, menus, settings (`contributes.configuration`),
  language IDs, grammars, or syntax changes; existing commands/keybindings/
  menus/settings remain intact.
- `contributes.snippets` remains absent; no snippet JSON or glyph picker
  command is added; no `editor.suggest.showSnippets` override.
- No server trigger-character change (`-` is not added globally), no custom
  `picolsp/*` protocol, no `MIN_SERVER_VERSION`/`PINNED_SERVER_VERSION` or
  extension version bump during feature work.
- No changes to packaging scripts, CI workflows, or language client/server
  compatibility behavior.

#### 7.2.4 VS Code verification requirements

- **Manifest/unit tests (`src/test/settings.test.ts` or equivalent vitest):**
  - both `[pico8]` and `[pico8-lua]` `configurationDefaults` preserve
    `editor.codeActionsOnSave` and define a schema-valid
    `editor.quickSuggestions` object enabling `other`, `comments`, and
    `strings` (canonical `"on"` or accepted `true`);
  - `contributes.snippets` is absent; no new `picolsp.*` configuration
    properties, commands, keybindings, or menus are introduced relative to the
    existing manifest;
  - `wordPattern` is parseable as a JavaScript regex and matches the §7.2.2
    cases: full aliases and `p8-` match as one word; identifiers unchanged;
    `a-b` does not match as one word; uppercase `P8-up` does not match as one
    alias word;
  - existing language-configuration indentation tests continue to pass.
- **Extension-host smoke tests (`tests/integration/suite.js`):**
  - verify the effective language-scoped `editor.quickSuggestions` setting for
    a `pico8`/`pico8-lua` document has strings/comments/other enabled, while a
    plain `lua` document keeps normal defaults; verify the user/language-scoped
    override path documented in the README works;
  - with a supporting server binary (for example `PICOLSP_TEST_SERVER` once
    the pinned test-server release includes Phase 12), request/trigger
    completion in a `pico8` document and a `pico8-lua` document in code,
    inside a short string, and inside a comment; assert a `p8-*` glyph item is
    returned and its text edit replaces the full alias with the canonical
    glyph, and assert non-glyph completion remains absent in strings/comments;
  - verify word-selection/motion behavior for `p8-up` and non-regression for
    `a-b` where the extension-host API permits, in addition to the regex unit
    tests;
  - verify older server compatibility (no glyph items and no errors/warnings)
    and existing extension-host scenarios remain green. If CI's pinned
    test-server binary predates Phase 12, configuration tests must still run
    and glyph-completion assertions must be explicitly gated/skipped with a
    clear message until the normal server release/pin update supplies a
    supporting binary.
- **Commands:** `npm test` (typecheck + esbuild + vitest) and
  `npm run test:integration` (under `xvfb-run -a` in CI) must pass; existing
  packaging/verification scripts remain unchanged and valid.

### 7.3 VS Code extension docs changes

- **`README.md`:** add a short `## P8SCII glyph completion` section (for
  example after `## Smart Enter and PICO-8 indentation`, before commands/
  status docs) covering:
  - alias trigger examples and inserted glyphs;
  - standard LSP completion through the language client; no
    `contributes.snippets`, setting, command, keybinding, or snippet engine is
    added;
  - that language-scoped VS Code defaults enable quick suggestions in code,
    strings, and comments for `pico8`/`pico8-lua`, so `p8-*` aliases appear
    automatically where the completion UI supports quick suggestions; manual
    Ctrl+Space remains available; include how to override/disable
    `editor.quickSuggestions` with a `[pico8]`/`[pico8-lua]` language block;
  - that `p8-*` aliases are treated as single words by VS Code's word
    pattern for selection/filtering while ordinary subtraction/identifiers are
    unaffected;
  - code/string/comment availability and exclusion from member/non-code
    contexts; older-server behavior and no extension setting;
  - brief mention of built-in button glyph constants and diagnostics behavior
    when using a supporting server.
- **`CHANGELOG.md`:** add an `[Unreleased]` bullet documenting:
  - server-provided P8SCII glyph `p8-*` completion aliases and built-in button
    glyph constants when using a supporting server;
  - VS Code language-scoped quick suggestions enabled in strings/comments and
    `p8-*` single-word pattern for alias selection/filtering;
  - no runtime extension code changes, new settings, keybindings, commands, or
    `contributes.snippets`.
- **`AGENTS.md`:** update PicoLSP server references/sources of truth to point
  at `docs/specs/PHASE_12.md`, and note that Phase 12 VS Code changes are
  language-scoped manifest/language-config/test/docs updates (§7.2), with no
  runtime TypeScript source changes; Neovim requirements are the opt-in native
  completion changes in §7.4.

### 7.4 Neovim plugin (`asimmons91/picolsp.nvim`) opt-in native completion polish (normative)

This is an opt-in polish for bare/minimal Neovim configurations that do not
enable a completion UI. **Default is off** so LazyVim/blink.cmp/nvim-cmp users
keep their existing completion stack unchanged. Changes are limited to
`lua/picolsp/config.lua`, `lua/picolsp/init.lua`, a new pure/completion helper
module (for example `lua/picolsp/completion.lua`), tests, and docs. No new
dependencies, default keymaps, commands, editor options, or server protocol
changes.

#### 7.4.1 Configuration and server-version gate

- Add `native_completion = false` to `config.lua` defaults and validate it as
  a boolean in `config.resolve()` (error for non-boolean, consistent with
  `smart_enter`/`format_on_save`, e.g. `picolsp.setup: native_completion must
  be a boolean`). Document it as an opt-in in the README setup options.
- Add a server-version gate constant
  `MIN_GLYPH_COMPLETION_SERVER_VERSION = "0.6.0"` in `config.lua` for the
  first PicoLSP server release containing Phase 12 (expected `0.6.0`; if the
  actual release version differs, update the constant, spec, and tests
  together during implementation). Do **not** change `MIN_SERVER_VERSION`,
  `PINNED_SERVER_VERSION`, `PLUGIN_VERSION`, or protocol version constants as
  part of the feature; those follow normal release maintenance.
- Add a pure support predicate (for example
  `config.glyph_completion_supported(server_version)` or a helper in
  `completion.lua`) using existing `parse_semver`/`version_at_least`: true
  only when the server version is parseable and `>=`
  `MIN_GLYPH_COMPLETION_SERVER_VERSION`. Old versions (`0.4.0`, `0.5.0`),
  `dev`, and unparseable/nil versions return false.
- **When `native_completion = false` (default):** the plugin must not call
  `vim.lsp.completion.enable`, install any completion autocmd/mapping, or
  alter completion/editor options. LazyVim, blink.cmp, nvim-cmp, and any
  user completion setup remain completely unaffected.
- **When `native_completion = true`:**
  - if `vim.lsp.completion` or its `enable`/`get` functions are unavailable
    (older Neovim), do nothing and show no error/warning notification; existing
    plugin behavior continues;
  - if the attached server version is not supported by the §7.4.1 predicate,
    do not enable native completion or install the trigger; quietly skip (at
    most debug logging, no user error/warning), leaving standard LSP and any
    user completion setup untouched;
  - if the attached server is supported, on `on_attach` for that PicoLSP
    client/buffer enable Neovim built-in completion for the client/buffer
    (for example, call
    `vim.lsp.completion.enable(true, client.id, bufnr, { autotrigger = true, convert = ... })`)
    and install the buffer-local targeted trigger in §7.4.2. The `convert`
    callback is the accept-time insertion shim described below. Standard
    `vim.lsp.completion` handling for server trigger characters (`.`, `:`) plus
    the targeted `p8-*` trigger are both active.
  - cleanup on client exit/detach and repeated `setup()` must clear
    plugin-owned trigger autocmds/state, avoid duplicate autocmds or duplicate
    completion registration, and must not delete user mappings/options or
    disable completion for unrelated LSP clients. Built-in completion's own
    `LspDetach` cleanup handles client registration; the plugin remains
    idempotent across setup/restart.

#### 7.4.2 Targeted `p8-*` autotrigger behavior

- The client-side trigger predicate must mirror the server trigger grammar
  (§4.1) so client and server agree:
  - cursor is in insert mode, at the end of a token matching
    `p8-[a-z0-9-]*` (next byte after cursor, if any, is not `[a-z0-9-]`);
  - token starts with exact lowercase `p8-`;
  - left boundary: byte before token start is absent or is not ASCII
    identifier byte (`A-Z`, `a-z`, `0-9`, `_`), not `-`, and not a byte
    `>= 0x80`; so `xp8-up`, `_p8-up`, `♥p8-up`, `a-p8-up`, and continuous
    hyphenated words do not trigger;
  - not in member context: not immediately preceded by `.` or `:`;
  - ordinary identifiers, uppercase `P8-up`, `p8`/`p8foo`, mid-token cursors,
    and `a-b` subtraction do not trigger.
- Trigger purely from raw line text; the plugin does not parse Lua contexts.
  This allows triggers inside strings and comments as well as code; the
  server returns glyph-only items or nothing according to §4.2, and returns
  nothing in headers/non-code sections/`#include`/suppressed spans.
- On an insert-mode text change that produces a qualifying token, if the
  completion menu is not already visible (`pumvisible()` false / no active
  completion menu), the buffer is valid/modifiable, the insert is in a
  supported attached PicoLSP buffer, and no snippet is active
  (`vim.snippet.active()` where available), schedule and call
  `vim.lsp.completion.get()` to open the native completion menu. Use a
  safe event such as `TextChangedI` or a scheduled check after `InsertCharPre`
  so the newly typed character is present in the buffer before checking.
- Deduplicate/guard re-entrancy: one typed character/token state must not
  cause repeated completion requests or an `InsertCharPre`/`TextChangedI` loop;
  when the menu is already visible, do not re-trigger/reopen it (the client
  filters existing items via `filterText` as the user types). If the menu is
  closed and the token remains/qualifies after a later edit, it may trigger
  again for the new token state. Handler errors are caught and never surface
  user error/warning notifications.
- Does not insert/edit text automatically; only opens completion. Accepting a
  server glyph item replaces the full `p8-*` alias with the canonical glyph.
- **Accept-time insertion shim:** Neovim's built-in completion inserts a
  plaintext item's filtered word (the alias `filterText`) rather than applying
  a plaintext `textEdit.newText` directly, and glyphs intentionally differ from
  ASCII aliases. The plugin therefore passes a `convert` callback to
  `vim.lsp.completion.enable` that, for `p8-*` items with a `textEdit.newText`
  different from `filterText`, marks the client-side completion item as
  snippet insertion format (`insertTextFormat = 2`). CompleteDone then clears
  the inserted alias and expands the literal glyph `textEdit.newText` (glyphs
  contain no snippet metacharacters/placeholders); the server's LSP payload
  remains plaintext and non-glyph items are unchanged. This uses Neovim's
  built-in completion option only, adds no snippet-engine dependency, and must
  be covered by tests (`_convert_item` unit test plus real-server item
  conversion check).
- **No glyph trigger-character or editor-option changes:** do not add `-` to
  server `triggerCharacters`, do not mutate `client.server_capabilities`, and do not
  change `iskeyword`, `completeopt`, `omnifunc`, `completefunc`, or other
  buffer/global options. No default keymaps/commands; manual invocation
  remains available (for bare setups, README may show an optional
  `vim.keymap.set("i", "<C-Space>", function() vim.lsp.completion.get() end)`
  example, not installed by the plugin).
- **Completion engine coexistence:** the plugin does not detect, enable,
  disable, or configure blink.cmp/nvim-cmp/LazyVim. With
  `native_completion = false` (default), LazyVim users see server glyph items
  through their existing LSP completion source. If a user enables
  `native_completion = true` alongside another completion engine, native
  completion and the targeted trigger can conflict with that engine's UI;
  README must warn against this combination.

#### 7.4.3 Explicit Neovim non-changes

- No new plugin dependencies (no blink.cmp/nvim-cmp/LuaSnip/LazyVim runtime
  dependency), no default insert/normal keymaps, no new commands, menus, or
  health requirements.
- No changes to `smart_enter`, save-time formatting/lint hooks,
  `run_cart()`, statusline/breakdown, downloader/binary resolution,
  filetype/LuaLS coexistence, `client_capabilities`, custom budget/editing
  protocols, or diagnostics behavior.
- No changes to `PLUGIN_VERSION`, `MIN_SERVER_VERSION`,
  `PINNED_SERVER_VERSION`, or supported protocol versions; only the new
  `MIN_GLYPH_COMPLETION_SERVER_VERSION` gate constant is added.
- No changes to `mise.toml`, CI workflows, `ftdetect/`, `plugin/`, or test
  harness beyond adding the new Neovim test files/cases.
- No `contributes.snippets`/LuaSnip snippets, no glyph picker command, no
  automatic LazyVim/blink/cmp configuration or detection, and no
  `iskeyword`/completeopt/omnifunc workarounds.

#### 7.4.4 Neovim verification requirements

- **`tests/config_spec.lua`:**
  - `native_completion` defaults to `false`, accepts `true`/`false`, and
    rejects invalid values (non-boolean) with the setup error;
  - `MIN_GLYPH_COMPLETION_SERVER_VERSION` exists (expected `0.6.0`) and the
    support predicate returns false for `0.4.0`/`0.5.0`/prerelease/`dev`/nil
    and true for `0.6.0` and later versions; existing version constants remain
    unchanged.
- **New headless pure/trigger tests (`tests/completion_spec.lua` or
  equivalent):**
  - positive cases: `p8-`, `p8-u`, `p8-up`, `p8-x-key`, `p8-star-5p` at line
    start and after whitespace/`(`/quote/`+`/other non-identifier boundaries
    (excluding `.`/`:`), in code, inside short/long strings, and inside
    line/long comments; multibyte text before a space boundary still
    triggers;
  - negative cases: `p8`, `p8foo`, `P8-up`, `xp8-up`, `_p8-up`, `♥p8-up`,
    `a-p8-up`, `.p8-u`, `:p8-u`, cursor mid-token (`p8-up` with following
    `[a-z0-9-]`), `a-b`, unrelated words, empty line/EOF;
  - guard/dedupe logic: no trigger with menu visible, snippet active,
    non-insert mode, unattached/unsupported buffer/client, missing API, or
    repeated re-entrant call; failures are non-fatal/no notifications.
- **`tests/plugin_spec.lua`:**
  - default `native_completion=false` (stubbing/observing
    `vim.lsp.completion.enable`) makes no enable calls, creates no completion
    trigger autocmd, and leaves existing user mappings/options and smart Enter
    behavior untouched;
  - `native_completion=true` with a fake supported client version enables
    built-in completion (including the `convert` shim) and installs the buffer
    trigger; unsupported server versions/API-absent paths quietly skip (no
    enable, no autocmd, no notifications); the convert shim marks glyph items
    as snippet format while leaving non-glyph/non-TextEdit items unchanged;
  - repeated `setup()`, client exit/detach, and buffer deletion clean up
    plugin-owned autocmds/state without duplicate triggers or disabling
    unrelated clients; no default keymaps or `iskeyword`/`completeopt`/
    `omnifunc` changes.
- **`tests/integration_spec.lua` (real server):**
  - with a supporting server binary (once the normal pinned test-server
    release includes Phase 12; gate/skip glyph-specific assertions with a
    clear message if CI only has pre-Phase-12/old test binaries): enable
    `native_completion=true`, open `pico8`/`pico8-lua` buffers, type/trigger
    completion at `p8-`/`p8-u`/`p8-up` in code, a string, and a comment, and
    verify the built-in completion offers the glyph item and accepting it
    replaces the full alias with the canonical glyph; verify non-glyph
    completion stays absent in strings/comments;
  - with pre-Phase-12/old servers (`PICOLSP_TEST_OLD_SERVER` and the current
    `0.5.0` test binary until updated): `native_completion=true` activates
    nothing, emits no errors, and does not surface unrelated completion after
    `p8-`; standard plugin behavior and manual completion remain unchanged;
  - existing integration tests remain green across Neovim `0.11.7`,
    `0.12.7`, and `0.13.0`; `mise run test` /
    `nvim --headless -u tests/minimal_init.lua` passes.
- **LazyVim manual smoke checklist (documented in README/testing notes, no
  LazyVim CI dependency):** for current LazyVim default blink.cmp and older
  nvim-cmp setups, keep `native_completion=false`; in a `pico8`/`pico8-lua`
  buffer type `p8-up` in code and in a string, use `<C-Space>` if the popup
  does not open automatically, accept the suggestion, and confirm the full
  `p8-up` alias is replaced by `⬆️` and non-glyph completion remains absent in
  strings/comments. If a tested engine's keyword filtering hides glyph items,
  record the finding and document a user-side LazyVim completion configuration
  recipe; do not change global `iskeyword` or add engine dependencies in the
  plugin.

### 7.5 Neovim plugin (`asimmons91/picolsp.nvim`) docs changes

- **`README.md`:**
  - in the lazy.nvim setup options comment, add
    `-- native_completion = false, -- opt-in built-in completion + p8-* trigger (bare Neovim; keep off with LazyVim/blink/nvim-cmp)`;
  - add a `## P8SCII glyph completion` section (for example after
    `## Smart Enter and PICO-8 indentation`, before statusline/budget docs)
    covering aliases/examples, inserted glyphs, server-provided behavior,
    older-server no-op behavior, code/string/comment availability and
    exclusion from member/non-code contexts, and built-in button glyph
    constants/diagnostics when using a supporting server;
  - document **LazyVim/blink.cmp/nvim-cmp guidance:** keep
    `native_completion = false` (default), rely on the existing completion
    engine's LSP source, use `<C-Space>` if the popup does not open immediately
    after `p8-`, and no plugin configuration/dependency is required;
  - document **bare/minimal Neovim opt-in:** explain
    `native_completion = true`, that it enables Neovim's built-in
    `vim.lsp.completion` plus the targeted `p8-*` autotrigger, requires a
    server release at/above `MIN_GLYPH_COMPLETION_SERVER_VERSION`, works in
    code/strings/comments (subject to server context rules), adds no default
    keymap, warns not to combine with LazyVim/blink.cmp/nvim-cmp, and may
    include an optional user keymap example for manual completion;
  - update the existing `## LazyVim and lazy.nvim` section with a short note
    reinforcing `native_completion = false` and `<C-Space>` behavior.
- **`CHANGELOG.md`:** add `[Unreleased]` bullets for:
  - the default-off `native_completion` option enabling built-in
    `vim.lsp.completion` + targeted `p8-*` autotrigger for supporting servers
    (no dependencies/default keymaps; LazyVim users unaffected);
  - server-provided P8SCII glyph completion aliases/built-in button constants
    and LazyVim guidance docs.
- **`AGENTS.md`:** update layout/config/sources-of-truth notes for
  `lua/picolsp/completion.lua` (or equivalent), `native_completion`, and
  `MIN_GLYPH_COMPLETION_SERVER_VERSION`; point at
  `docs/specs/PHASE_12.md`; note Phase 12 Neovim requirements are the opt-in
  native completion feature (§7.4), not docs-only, with no plugin/server-pin
  version bumps during feature work.

### 7.6 Explicitly unchanged plugin surfaces

- `picolsp.nvim`: allowed changes are limited to `config.lua` (new option +
  gate constant), `init.lua` (attach/cleanup hook), new completion helper
  module, tests, and README/CHANGELOG/AGENTS docs. Unchanged: `enter.lua`,
  `binary.lua`, `download.lua`, `commands.lua`, `filetype.lua`, `health.lua`,
  `sha256.lua`, `statusline.lua`, `uri.lua`, `ftdetect/`, `plugin/`,
  `PLUGIN_VERSION`/`MIN_SERVER_VERSION`/`PINNED_SERVER_VERSION`/protocol
  constants, `mise.toml`, CI workflows, and existing default keymaps/settings.
- `picolsp-vscode`: runtime `src/` files (including `client.ts`,
  `extension.ts`, `settings.ts`), `package.json` languages/grammars/commands/
  keybindings/menus/configuration properties and `contributes.snippets`
  absence, `syntaxes/`, version/protocol constants, packaging/CI scripts.
  Allowed VS Code changes are limited to `package.json`
  `contributes.configurationDefaults.editor.quickSuggestions`,
  `language-configuration.json` `wordPattern`, tests under `src/test/` and
  `tests/integration/`, and README/CHANGELOG/AGENTS docs.

## 8. Server documentation updates

When implementing Phase 12 (in the same change as code/tests/probes), update
the living server docs:

- **`docs/specs/PHASE_12.md`:** this spec; set status to implemented and add
  implementation record/change-log entries.
- **`docs/specs/types.md`:** ambient globals now include built-in P8SCII
  button glyph constants from `internal/p8scii`; document literal types,
  `pico8.button` compatibility, hover/definition behavior, and the
  no-`undefined-global` rule. Keep "no stock Lua globals" intact.
- **`docs/specs/dialect.md`:** note canonical P8SCII glyph tokens are valid
  identifier tokens (`ID-003`) and the six button glyphs act as built-in
  numeric constants (`ID-005`); link the new quirks rows. No grammar change.
- **`docs/specs/counting.md`:** note the named glyph metadata is cross-checked
  against the canonical 157-sequence table and each glyph still counts as one
  character (`CHAR-007`); no count behavior change.
- **`docs/specs/catalog-workflow.md`:** clarify built-in glyph constants are
  runtime glyph metadata in `internal/p8scii`, not API catalog
  definitions/manifest entries; `pico8.button` remains the catalog alias for
  0–5.
- **`docs/specs/quirks.md`:** add verified `ID-005` and `ID-006` rows with
  probe fixture paths/observed results/build/platform (or documented
  deferred status where applicable).
- **`docs/ARCHITECTURE.md`:** add `internal/p8scii` to the package table and
  mention glyph completion/constants in analysis/types descriptions; note
  standard-LSP-only completion remains unchanged.
- **`docs/ROADMAP.md`:** add a Phase 12 section when implemented (status,
  goal, deliverables/scope, decisions recorded) following Phase 11 style.
- **`AGENTS.md`:** update implemented phase range/spec list and repo state/
  package descriptions for `internal/p8scii` and Phase 12 once implemented.
- **`CHANGELOG.md`:** add `[Unreleased]` `### Server` bullets for glyph
  completion aliases and built-in button glyph constants.
- **Explicitly unchanged:** `docs/PROTOCOL.md` (no custom protocol),
  `docs/CONFIGURATION.md` and `docs/schemas/picolsp.schema.json` (no config),
  `internal/version` (no version change), and API catalog data/manifest.

## 9. Verification, fixtures, and test matrix

Required coverage:

### 9.1 Metadata and oracle tests (`internal/p8scii` / `internal/counting`)

- alias catalog has exactly the 45 §3.2 entries; aliases unique, lowercase,
  match `p8-[a-z0-9-]+`; glyph texts/codes unique; button ids only on the six
  button entries and match 0–5 mapping;
- canonical text/code cross-check against `internal/counting/glyphs.go` and
  PICO-8 0.2.7 `chr(0..255)` oracle; VS16 sequences preserved; each glyph
  counts as 1 character (`CHAR-007`);
- prefix queries: `p8-` returns all 45 in stable alias order, partial prefixes
  narrow correctly (for example `p8-u` → `p8-up`, `p8-star-` → `p8-star-5p`/
  `p8-star-throwing`), exact match returns one, unknown returns none,
  case-sensitive behavior.

### 9.2 Completion behavior tests (`internal/analysis` unit + golden)

- code triggers: `btn(p8-u`, `btn(p8-up`, `x = p8-up`, `?p8-up` where
  applicable; full/partial alias matching; replacement span starts at alias
  start and ends at cursor; accepting replaces entire hyphenated token;
- item shape: label/detail/documentation/filterText/sortText/insertText/
  insertTextFormat (`plaintext`)/kind (`snippet`);
- context matrix: short/long strings and line/long comments return glyph-only
  items and no normal completion; non-trigger identifier prefixes return no
  glyphs; mid-token cursor, `p8`/`p8foo`/uppercase, `xp8-up`/`_p8-up`/
  `♥p8-up`/continuous hyphen boundary, unknown `p8-zz`, member context
  `t.p8-u`/`s:p8-u`, numeric literals, header/section delimiters/non-code
  sections, `-->8` markers, `#include` lines, suppressed syntax spans, and
  unsupported cart formats return expected empty/no-glyph results;
- existing suppression/regression tests (`?` snippet, comment/string/number
  suppression, member completion, ranking) stay green; glyph items never
  appear in normal identifier completion;
- included `.lua`, shared `.lua` (multiple parent contexts), `.p8` tabs,
  standalone `.lua`, CRLF/LF/BOM fixtures; replacement URI/span in requesting
  origin only; dedupe across contexts;
- UTF-8 and UTF-16 position-codec LSP tests with preceding multibyte/VS16
  glyphs; exact LSP completion response fields and `isIncomplete:false` for
  `p8-*` glyph responses. Regression coverage for `isIncomplete:true` on
  ordinary `p`/`p8` alias-prefix responses (including empty `p8` results),
  propagated through the LSP completion handler.

### 9.3 Glyph constants/type tests

- `testdata/types/` fixture (for example `p8scii-constants/` or equivalent)
  covering: all six button glyphs in `btn`/`btnp` and numeric expressions
  produce no diagnostics; each has correct literal type/`pico8.button`
  assignability; type mismatches on invalid operations still report normal
  type diagnostics; user shadowing/assignment behavior matches probes;
  `undefined-global` still fires for unassigned non-builtin glyphs (for
  example `♥` before/without probe confirmation) and non-canonical glyph
  tokens; `---@diagnostic` suppression still works;
- hover snapshot/assertions for button glyph constant (kind/type/code/button/
  manual link); definition returns none; glyph constants absent from normal
  completion and typo suggestion candidates;
- CLI `picolsp check` (text and JSON) on code using `btn(⬆️)` has no
  `undefined-global` warning; regular unknown globals still warn; lint
  preset diagnostics unchanged;
- lexer/parser/type coverage for canonical glyph identifier tokens including
  VS16 sequences; no parser/lexer behavior regression.

### 9.4 Probe fixtures

- Add committed PICO-8 0.2.7 probe fixture(s) under `testdata/probes/` with
  `main.lua`/`main.p8`, `meta.json` (`expected.rawOutput`, build/platform),
  capturing `ID-005`/`ID-006` observations; add `quirks.md` rows and tests
  that validate the fixture schema/existence (probe fixtures are manual oracle
  captures, not executed by CI unless a PICO-8 binary is explicitly used).
- If probes verify additional glyph constants, add matching metadata/type
  tests and docs; if deferred, record status/rationale and keep behavior
  unimplemented.

### 9.5 Plugin repository and regression checks

- **VS Code manifest/config tests:** `picolsp-vscode` vitest tests verify
  both `[pico8]`/`[pico8-lua]` quick-suggestion defaults (all three contexts
  enabled, existing `codeActionsOnSave` preserved), wordPattern alias/
  subtraction cases, unchanged settings/commands/keybindings, and absent
  `contributes.snippets` (§7.2.4).
- **VS Code extension-host smoke tests:** verify effective quick suggestions
  for PICO-8 vs plain `lua`, language-scoped override behavior, glyph
  completion insertion in code/strings/comments for both PICO-8 language IDs
  with a supporting server (gated/skipped with clear message until the pinned
  test-server release includes Phase 12), word selection/motion non-regression
  where supported, older-server no-error behavior, and existing integration
  scenarios; `npm test` and `npm run test:integration` (under `xvfb-run -a` in
  CI) pass.
- **Neovim config/trigger/plugin tests:** `picolsp.nvim` `config_spec.lua`,
  `completion_spec.lua`, and `plugin_spec.lua` cover the default-off
  `native_completion` option/validation, version gate, mirror of the §4.1
  token/boundary/member trigger rules, completion menu/snippet/mode guards,
  dedupe/re-entrancy, attach/enable for supported clients, API/old-server
  no-op paths, cleanup/repeat setup, and no default keymap/editor-option/
  unrelated behavior changes (§7.4.4).
- **Neovim real-server integration:** with a supporting test server binary
  (gated/skipped clearly until the pinned test-server release includes Phase
  12), verify `native_completion=true` offers/inserts glyphs in code, strings,
  and comments for `pico8`/`pico8-lua`; pre-Phase-12/old servers activate
  nothing, emit no errors, and surface no unrelated completion after `p8-`;
  all existing headless tests remain green across Neovim `0.11.7`/`0.12.7`/
  `0.13.0` via `mise run test`.
- **LazyVim smoke documentation:** README/testing notes include the manual
  LazyVim blink.cmp/nvim-cmp checklist per §7.4.4 (no LazyVim dependency in
  plugin CI); if engine filtering issues are found, document a user-side
  LazyVim recipe rather than changing global options.
- **Server gates:** `mise run check`, `go test ./...`, plus any new fixture
  tests; no changes to protocol/config/schema/version/counting/formatter/smart
  Enter behavior; all existing tests pass unchanged.

## 10. Implementation work packages

1. **Glyph metadata (`internal/p8scii`):** implement the immutable entry table
   with the 45 §3.2 aliases, validation/lookup/filter helpers, button mapping,
   and cross-check tests against `internal/counting`/PICO-8 0.2.7 canonical
   glyphs and `CHAR-007`.
2. **Glyph completion (`internal/analysis`, `internal/lsp`):** add origin-level
   `p8-*` trigger recognition, replacement spans, context matrix gating for
   code/strings/comments/suppression/member exclusion, item fields/ranking, and
   LSP mapping assertions; add unit and golden fixtures (§9.2) without changing
   existing snippet/candidate behavior.
3. **Built-in glyph constants (`internal/types`, `internal/analysis`):**
   register the six button glyph constants from `internal/p8scii` in the type
   environment with exact numeric literal types, implement hover/constant-kind
   docs, verify no `undefined-global` and normal type checking/CLI/LSP
   diagnostics, add type/hover/lexer fixtures (§9.3).
4. **PICO-8 0.2.7 probes and quirks:** add `testdata/probes/` fixture(s) for
   `ID-005`/`ID-006`, capture/record real 0.2.7 behavior, update `quirks.md` and
   any probe-confirmed extra constants/tests.
5. **Server docs closeout:** update `types.md`, `dialect.md`, `counting.md`,
   `catalog-workflow.md`, `ARCHITECTURE.md`, `ROADMAP.md`, `AGENTS.md`,
   `CHANGELOG.md`, status/change log in this spec, and confirm
   `PROTOCOL.md`/config schema unchanged.
6. **VS Code language-scoped polish:** update `picolsp-vscode/package.json`
   `configurationDefaults.editor.quickSuggestions`, update
   `language-configuration.json` `wordPattern`, add manifest/unit and
   extension-host tests per §7.2.4, and update README/CHANGELOG/AGENTS per
   §7.3; keep runtime TypeScript/settings/commands/keybindings/`contributes.
   snippets` unchanged.
7. **Neovim opt-in native completion polish:** add `native_completion` and
   `MIN_GLYPH_COMPLETION_SERVER_VERSION` to `picolsp.nvim` `config.lua`, add
   the completion helper module and `init.lua` attach/cleanup integration per
   §7.4, add headless config/trigger/plugin/integration tests per §7.4.4, and
   update README/CHANGELOG/AGENTS per §7.5; keep dependencies, default
   keymaps, unrelated modules/options, and plugin/server-pin versions
   unchanged.
8. **Verification:** run full server checks/tests and relevant plugin suites
   (VS Code vitest + extension-host integration, Neovim headless matrix
   `0.11.7`/`0.12.7`/`0.13.0`); verify all §9 cases and exit criteria; record
   review/CI status per repo workflow.

## 11. Exit criteria

- `internal/p8scii` metadata passes all invariants/cross-checks and lists the
  complete initial 45-alias catalog with canonical VS16 sequences and P8SCII
  codes.
- Standard LSP completion returns `p8-*` glyph items with the §5 fields and
  replacement ranges in code and string/comment contexts per §4, across `.p8`,
  included/standalone `.lua`, multi-context/UTF-8/UTF-16 cases; normal
  completion/suppression/ranking and all forbidden-context exclusions are
  verified; existing snippets remain unchanged.
- All six documented button glyph constants resolve as numeric constants 0–5
  with correct `pico8.button`/number typing, no `undefined-global` in CLI/LSP,
  and expected hover/definition/completion behavior; unknown/non-canonical
  glyph identifiers still warn; no new lint or config/schema behavior.
- `ID-005`/`ID-006` probes are recorded in `quirks.md` with fixtures/results
  (or documented deferred status for non-button glyphs); any verified extra
  glyph constants are implemented consistently, and no unverified glyphs are
  whitelisted solely from pico8-ls.
- Server docs/probe fixtures/status/changelog updates are complete per §8.
- VS Code requirements in §7.2/§7.3 are satisfied: language-scoped quick
  suggestion defaults for both PICO-8 language IDs preserve existing defaults
  and enable code/strings/comments; `p8-*` wordPattern behaves per §7.2.2;
  manifest/unit tests and extension-host smoke tests (or clearly gated
  glyph-specific assertions until the server test binary supports Phase 12)
  pass; no runtime TypeScript, setting, command, keybinding, capability, or
  `contributes.snippets` changes; no packaging/version-pin changes.
- Neovim requirements in §7.4/§7.5 are satisfied: `native_completion` is
  default-off and validated; supported clients enable built-in completion and
  the targeted `p8-*` trigger only when the server version gate passes; old
  server/`dev`/unparseable/missing-API paths quietly no-op with no unrelated
  completion or notifications; trigger rules mirror §4.1 and guards/dedupe/
  cleanup work; no new dependencies, default keymaps, editor-option changes
  (`iskeyword`/`completeopt`/`omnifunc`), or plugin/server-pin bumps; headless
  config/trigger/plugin tests and gated real-server integration pass across
  Neovim `0.11.7`/`0.12.7`/`0.13.0`; LazyVim/blink.cmp/nvim-cmp guidance is
  documented (leave `native_completion=false`, use `<C-Space>` if needed) and
  README/CHANGELOG/AGENTS updated.
- All existing server and plugin gates remain green; no protocol, version,
  configuration, catalog manifest, or unrelated behavior changes.

## 12. Deferred and follow-up candidates

- Full 157-glyph alias coverage (kana, uncommon symbols), numeric aliases by
  P8SCII code, or auto-generated names for all P8SCII glyphs.
- User-defined aliases, configurable prefixes, or a setting to disable glyph
  snippets.
- Editor-local snippets/keymaps/`contributes.snippets`/LuaSnip integration for
  contexts outside server completion policy or custom Tab expansion.
- VS Code native snippet mirror, a "Insert P8SCII Glyph" QuickPick/picker
  command, or additional language-scoped suggest defaults/overrides (for
  example `editor.suggest.showSnippets`, `editor.wordBasedSuggestions`, or
  custom suggestion providers) beyond §7.2.
- Template snippets that wrap glyphs in common constructs (`btn(⬆️)`, etc.).
- P8SCII control-code/escape aliases or automatic conversion between literal
  glyphs and `\*`-style button escapes.
- Any additional built-in glyph constants beyond probe/manual-confirmed
  entries, or normalization of non-canonical glyph encodings.
- Automatic completion-engine detection/configuration (LazyVim/blink.cmp/
  nvim-cmp) or default-on native completion; external completion engines
  remain user configuration and the plugin keeps its opt-in native completion
  fallback only.

## Implementation record (2026-12-26)

- **Server:** added `internal/p8scii` with the 45 named aliases and 26
  probe-confirmed Shift+A..Z constant values, origin-level `p8-*` completion
  trigger/context handling with plaintext full-alias replacement items,
  catalog-layer numeric glyph constants with hover support, `p8scii-glyphs`
  golden fixture, `p8scii-glyph-constants` probe fixture, and type/CLI/LSP
  tests. `ID-005`/`ID-006` verified all 26 Shift+A..Z glyphs as numeric
  constants; non-Shift glyphs remain insertion-only.
- **VS Code:** added language-scoped `editor.quickSuggestions` defaults and
  the `p8-*` `wordPattern`, manifest/unit assertions, and extension-host
  coverage for effective configuration/overrides plus gated glyph completion
  (verified locally against a supporting server build); no runtime TypeScript,
  settings, commands, keybindings, or `contributes.snippets` changes.
- **Neovim:** added default-off `native_completion`, the `0.6.0` server-version
  gate, targeted `p8-*` trigger with guards/dedupe/cleanup, pending attach
  handling for buffers attached before `on_init`, and the built-in completion
  `convert` shim so accepted glyph items replace the full alias with the
  glyph. Added config/completion/plugin tests and gated real-server
  integration (`PICOLSP_TEST_GLYPH_SERVER`); LazyVim/blink.cmp/nvim-cmp docs
  keep the option off and use the existing completion engine.
- **Docs:** updated `quirks.md`, `types.md`, `dialect.md`, `counting.md`,
  `catalog-workflow.md`, `ARCHITECTURE.md`, `ROADMAP.md`, `AGENTS.md`,
  `CHANGELOG.md`, and standalone plugin README/CHANGELOG/AGENTS files.

## Change log

- 2026-12-25: Initial Phase 12 spec: server-side standard-LSP P8SCII `p8-*`
  glyph completion aliases, context/trigger/item rules, built-in button glyph
  constants with probe-gated `ID-005`/`ID-006`, verification fixtures, work
  packages, and docs-only plugin repository requirements.
- 2026-12-26: Added VS Code language-scoped polish requirements: quick
  suggestions enabled for `pico8`/`pico8-lua` code/strings/comments via
  contributed defaults, `p8-*` single-word `wordPattern`, manifest/unit and
  extension-host verification, and docs updates; VS Code is no longer
  docs-only (no runtime TypeScript changes), while Neovim remained docs-only
  at that point.
- 2026-12-26: Added Neovim opt-in native completion polish: default-off
  `native_completion`, server-version-gated `vim.lsp.completion` enablement
  and targeted `p8-*` autotrigger, completion guards/dedupe/cleanup, headless
  config/trigger/plugin/integration tests, and LazyVim/blink.cmp/nvim-cmp
  guidance (leave option off and use existing completion stack); removed the
  Neovim docs-only restriction.
- 2026-12-26: Implemented Phase 12 across the server and both plugins; probe
  `ID-005`/`ID-006` confirmed all 26 Shift+A..Z glyphs as numeric constants,
  VS Code quick-suggestion/wordPattern polish landed, and Neovim added the
  opt-in native completion flow plus accept-time `convert` shim.
