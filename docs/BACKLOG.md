# PicoLSP Deferred Backlog

This is a demand-driven ranked list of ideas that are intentionally outside
the Phase 0–8 core scope. It is not a commitment or schedule; revisit items in
order of user demand and keep new features in earlier-phase specs or separate
optional plugins where appropriate. See
[ROADMAP.md](ROADMAP.md) for the completed phase plan and non-goals.

| Rank | Title | Motivation / demand notes | Rough scope | Status | Dependencies | Links |
|---:|---|---|---|---|---|---|
| 1 | Compressed-code size feedback | PICO-8 `INFO` reports compressed size; useful when preparing `.p8.png`/`.rom` exports while keeping text `.p8` authoring only. | Optional budget metric/readout sourced from real PICO-8 behavior; document limits/probe; no binary cart parse/write. | candidate | PICO-8 0.2.7 oracle fixtures; config naming decision | — |
| 2 | Opt-in stricter type checking / lint preset | Some users want `deprecated` on plus unused-variable/style checks without changing default diagnostics. | Opt-in preset/config section; stable codes/defaults; false-positive corpus; docs. | candidate | Phase 4 type checker/reporting; user demand | — |
| 3 | Token optimization analytics | Authors near the 8192-token limit want per-function hotspots and token-saving hints. | Analysis of token contributions by function/build construct; read-only reports/diagnostics; no auto-rewrite. | candidate | Symbol/type analysis; budget breakdown data | — |
| 4 | Read-only `.p8.png`/`.p8.rom` import/view | Inspect code from binary carts without editing or exporting them. | Decode code region read-only; lossless diagnostics/features; explicit non-support for writing binary cart formats. | candidate | Binary cart format research/oracle; architecture boundary review | — |
| 5 | Historical PICO-8 version profiles | Users maintaining older carts may want dialect/limit profiles. | Profile selection/config; separate catalogs/limits; conflicts with latest-stable-only policy. | candidate | Explicit revisit of latest-stable-only decision | — |
| 6 | Richer plugin features | Run/export integration, asset viewing, and workflow conveniences are useful to some users but are editor-specific. | Separate optional/community plugins/extensions; keep core server and owned plugins thin. | candidate | Editor plugin extension API decision; maintainer sponsorship | — |
| 7 | Formatter token-count follow-up candidates | PICO-8 unary sign folding can add a token if wrapping separates `-`/`~` from a numeric literal; default `callParentheses = always` deliberately adds `(` tokens on string/table call sugar. Relevant to 8192-token limits and `INFO` parity. | Add explicit unary+literal unbreakable rule and/or token-delta verification/warnings; reconsider default/visibility for token-sensitive carts. Current Phase 9 defaults unchanged. | candidate | Phase 9 opinionated formatter | [PHASE_9.md](specs/PHASE_9.md) §12 |

## Status legend

- `candidate`: recorded and waiting for demand.
- `exploring`: research/prototype in progress.
- `scheduled`: implementation planned with an owner/phase or PR.
- `parked`: intentionally deferred; no current work.
- `rejected`: decided against (with rationale retained here).

## Staying non-goals unless re-decided

- Writing binary cart formats (`.p8.png`/`.p8.rom`).
- Semantic validation or editing of non-code cart sections.
- Cart emulation, running, or debugging.
- General-purpose Lua support or competing with full Lua LSPs.
- Custom updater/TUF/reproducible-build infrastructure, telemetry, or hosted
  benchmark dashboards.
