# Test fixtures

Each fixture lives in its own directory:

```text
testdata/<category>/<slug>/
  main.p8        # cart fixture entry point (or main.lua for standalone code)
  ...            # optional included files, at relative paths
  meta.json      # fixture manifest (schema v1)
```

- Categories: `counting/`, `carts/`, `parser/`, `includes/`, `quirks/`
  (raw loader/behavior probe carts), `symbols/` (Phase 3 golden completion/
  hover/signature/definition/document-symbol fixtures: `main.p8`/`main.lua`
  plus `symbols.golden.json` with 0-based line/character queries), `types/`
  (Phase 4 standalone Lua fixtures with `diagnostics.golden.json`), `meta/`
  (Phase 4 workspace-folder fixtures with `.picolsp.json`, `main.p8`, meta
  stubs, and `meta.json`), `probes/` (Phase 3/4 headless probes with
  `main.lua`/`main.p8` plus `meta.json` carrying captured
  `expected.rawOutput`; includes API probes `api-*` and META-* metatable
  probes `meta-*`), `formatting/` (Phase 6 `main.lua`/`main.p8` + `meta.json`
  with expected formatted files/options or budget-refusal error messages),
  `semantic-tokens/` (Phase 6 decoded UTF-16 golden token arrays
  `{line,startChar,length,type,modifiers}`), `inlay-hints/` (Phase 6 golden
  hint positions/labels/kinds), `folding/` (Phase 6 golden
  `{startLine,endLine,kind}` ranges), `code-actions/` (Phase 6 golden action
  titles/kinds/preferred flags/diagnostic codes/edits/refusals),
  `byte-invariants/` (Phase 6 cart byte-preservation checks after formatting
  and quick fixes), and later phases add more). Phase 1 flat
  counting/parser fixtures use `main.lua` plus `meta.json`; counting fixtures
  also carry `capture.p8` with the real PICO-8 capture cart, and
  rejection/recovery parser fixtures include `diagnostics.golden.json`.
  Phase 2 `carts/` and `includes/` fixtures use `main.p8`/`main.lua` (plus
  included files or raw `main.p8.png` for binary handling) with
  `diagnostics.golden.json` entries `{file, code, severity, start, end}` in
  origin byte offsets; fixtures with captured oracle counts carry
  `expected.tokens`/`chars`/`compressed`/`rawInfo`. Quirk probe carts under
  `testdata/quirks/` use `main.p8` plus `meta.json` with captured
  `expected.rawInfo`/counts and are also validated through Phase 2 assembly.
- `<slug>` is lowercase kebab-case (`[a-z0-9]+(-[a-z0-9]+)*`) and unique
  within its category; `name` in `meta.json` matches the slug.
- Raw fixture bytes (including CR/CRLF/NUL/trailing newline/high bytes) are
  preserved by `.gitattributes` (`testdata/** -text -whitespace`). Quirk probe
  carts, counting capture carts, and the lexical raw-byte fixture are
  byte-checked by tests.
- Synthetic fixtures are original works under the repository MIT license.
  Third-party fixtures are only committed when their license permits
  redistribution and provenance (`author`, `url`, `license`) is recorded.
- Oracle counts come from official desktop PICO-8 0.2.7 running `INFO` on the
  saved fixture; `expected.rawInfo` stores the captured output verbatim and
  `pico8.build`/`pico8.platform` record the capture environment. See
  [`docs/specs/PHASE_0.md`](../docs/specs/PHASE_0.md) §6 for the full manifest
  schema and capture procedure.
