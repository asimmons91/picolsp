# CLI Reference

`picolsp` is the server binary and CLI. Running it with no arguments (or
`--stdio`) starts the LSP server; subcommands provide version, counting,
diagnostic, and formatting tools.

```text
usage: picolsp [command]

Commands:
  version    print the server and supported PICO-8 versions (--json)
  tokens     count PICO-8 tokens and characters
  check      report diagnostics
  format     format PICO-8 carts and Lua files

Server options:
  --stdio
  --log-level error|warn|info|debug
  --log-file <path>
  --tcp <host:port>
```

Run `picolsp help` for the same summary.

## `picolsp version`

```sh
picolsp version
picolsp version --json
picolsp --version
picolsp --version --json
```

Human output:

```text
picolsp 0.4.0 (PICO-8 0.2.7)
```

`dev` appears instead of a release version for unstamped development builds.

`version --json` (schema v1):

```json
{
  "schemaVersion": 1,
  "serverVersion": "0.4.0",
  "pico8Version": "0.2.7",
  "budgetProtocolVersions": [1]
}
```

- `serverVersion`: server SemVer without a leading `v` (`dev` for source
  builds without `-ldflags` stamping)
- `pico8Version`: supported PICO-8 release (currently `0.2.7`)
- `budgetProtocolVersions`: supported optional custom budget protocol versions
  (currently `[1]`)

Unexpected extra arguments exit with status `1`.

## `picolsp tokens`

```sh
picolsp tokens [--json] [--] <path...>
```

Counts PICO-8 tokens and characters using the PICO-8 0.2.7 lexer/counter:

- **Text `.p8` carts** are assembled (all `__lua__` tabs and expanded top-level
  `#include`s) before counting, with a per-tab/per-file breakdown.
- **Flat `.lua` or other text files** are lexed and counted directly.
- **`-`** reads from stdin (at most once).
- **`.p8.png` and `.p8.rom`** are rejected as unsupported (text `.p8` only).

Multiple paths print a final `total:` line. For carts, structural/include
diagnostics relevant to counting are reported on stderr (human mode) or in
`diagnostics` (JSON mode); `tokens` does not report syntax/type diagnostics
— use `picolsp check` for those.

Example (from the repository root):

```sh
picolsp tokens examples/quickstart/main.p8
```

```text
examples/quickstart/main.p8: 55 tokens, 351 chars
  Tab 1: 43 tokens, 241 chars
  lib.lua: 12 tokens, 110 chars
```

### Exit status

- `0` — all inputs counted and no error-severity structural/include diagnostic
- `1` — usage error, read/I/O error, duplicate stdin `-`, unsupported binary
  cart, or an error-severity cart/include diagnostic

Warnings (for example cart header warnings) do not make `tokens` fail.

### JSON output

```sh
printf 'a=1' | picolsp tokens --json -
```

```json
{"schemaVersion":1,"files":[{"path":"-","tokens":3,"chars":3}],"total":{"tokens":3,"chars":3}}
```

Top-level fields:

| Field | Description |
|---|---|
| `schemaVersion` | Always `1` |
| `files` | Array of per-input results in argument order |
| `total` | Sum of `tokens` and `chars` across successful inputs |

Per-file entry fields:

| Field | Description |
|---|---|
| `path` | Input path (`-` for stdin) |
| `tokens` | Token count (omitted on read errors) |
| `chars` | Character count (omitted on read errors) |
| `error` | Read/usage error message (omitted on success) |
| `breakdown` | Cart contributors: `label`, `uri`, `kind` (`cart-tab`/`file`), `tab` (0-based, cart tabs only), `tokens`, `chars`, `path` (files only) |
| `diagnostics` | Reported structural/include diagnostics: `code`, `severity`, `message`, `uri`, `start`, `end` (origin byte offsets) |

In JSON mode per-file errors are recorded in `files[].error`; human-mode
errors go to stderr and processing continues with the remaining paths. JSON is
written to stdout; configuration warnings may still appear on stderr.

## `picolsp check`

```sh
picolsp check [--json] [--] <path...>
```

Reports diagnostics for:

- text `.p8` carts (cart structural, include, syntax, budget, type, and
  enabled lint diagnostics)
- standalone/flat `.lua` or text files (syntax, budget, type, and enabled
  lint diagnostics; stdin `-` is treated as standalone)
- configured meta files (meta annotation/type diagnostics)
- existing `.p8.png`/`.p8.rom` files — reported as an `unsupported-cart-format`
  warning; binary carts are never decoded or edited

Human output lines use:

```text
<path>:<line>:<column>: <severity> <code>: <message>
```

`<line>` is 1-based and `<column>` is 1-based in the origin document. Paths
inside the checked cart's directory are shown relative to that directory when
applicable. Human-mode diagnostics go to stdout; file/read errors go to
stderr.

`check` resolves configuration by walking upward from each file's directory to
the nearest `.git` boundary (or filesystem root), then uses the outermost
`.picolsp.json` found in that range (defaults + file config; editor settings do
not apply to CLI runs). Configuration warnings are printed to stderr once per
unique warning. See [CONFIGURATION.md](CONFIGURATION.md).

Example of diagnostics via stdin:

```sh
printf 'if\n' | picolsp check --json -
```

```json
{
  "schemaVersion": 1,
  "files": [
    {
      "path": "-",
      "tokens": 1,
      "chars": 2,
      "diagnostics": [
        {
          "code": "syntax-error",
          "severity": "error",
          "message": "expected expression near <eof>",
          "start": 2,
          "end": 2
        }
      ],
      "breakdown": [
        {
          "label": "stdin",
          "uri": "stdin",
          "kind": "file",
          "tokens": 1,
          "chars": 2
        }
      ]
    }
  ],
  "total": {
    "tokens": 1,
    "chars": 2
  }
}
```

For a clean cart/file, human mode prints nothing and exits `0`.

### Exit status

- `0` — no error-severity diagnostics and no I/O/usage error (warnings,
  information, hints, and `off` diagnostics do not fail)
- `1` — at least one `error`-severity diagnostic, a read/I/O error, a usage
  error, or duplicate stdin `-`

Note that a missing/unreadable file is an I/O error (`files[].error`, exit
`1`), while an existing `.p8.png`/`.p8.rom` file is an ordinary warning
(`unsupported-cart-format`, exit `0`).

### JSON output

Top-level fields mirror `tokens --json`:

| Field | Description |
|---|---|
| `schemaVersion` | Always `1` |
| `files` | Per-input results in argument order |
| `total` | Sum of tokens/chars across successful inputs |

Per-file entry fields:

| Field | Description |
|---|---|
| `path` | Input path (`-` for stdin) |
| `tokens`, `chars` | Counts (omitted on read errors) |
| `error` | Read/usage error message (omitted on success) |
| `diagnostics` | Always present array; each has `code`, `severity`, `message`, `uri` (omitted when same as the checked root), `start`, `end` (origin byte offsets), and optional `relatedInformation[]` with `uri`, `message`, `start`, `end` |
| `breakdown` | Optional cart contributor breakdown (same fields as `tokens --json`) |

Diagnostics include enabled lint rules (default preset `recommended`; disable
with `lint.preset = "off"` in `.picolsp.json`); lint warnings/hints do not
fail `check` unless configured as errors. `check` does not apply quick fixes;
lint quick fixes and `source.fixAll.picolsp` are LSP/editor actions. See
[CONFIGURATION.md](CONFIGURATION.md) and [specs/linting.md](specs/linting.md).
Diagnostics use stable lowercase kebab-case codes and the default severities
documented in [CONFIGURATION.md](CONFIGURATION.md); each diagnostic's
`severity` is the effective post-config severity (`error`, `warning`,
`information`, or `hint`; suppressed/off diagnostics are omitted).

## `picolsp format`

```sh
picolsp format [OPTIONS] [PATH]...
```

Formats explicit files/directories or `-` for stdin. Supported inputs are
text `.p8` cartridges and `.lua` files; binary `.p8.png`/`.p8.rom` carts are
rejected (exit 2). With no paths, exits 2 with `no files provided`.

Formatting options (CLI flags override `.picolsp.json`/EditorConfig):

```text
--column-width <n>                 --indent-type <spaces|tabs>
--indent-width <n>                 --line-endings <preserve|unix|windows>
--quote-style <autoPreferDouble|autoPreferSingle|forceDouble|forceSingle>
--call-parentheses <always|noSingleString|noSingleTable|none|input>
--space-after-function-names <never|definitions|calls|always>
--block-newline-gaps <never|preserve>
--collapse-simple-statement <never|input|functionOnly|conditionalOnly|always>
--sort-requires                    --range-start <byte> --range-end <byte>
```

Other options:

| Option | Behavior |
|---|---|
| `--check`, `-c` | Do not write; exit 1 if any file differs |
| `--output-format standard\|unified\|json\|summary` | Non-standard formats require `--check`; JSON is JSON Lines |
| `--config-path`, `-f <file>` | Explicit `.picolsp.json` (parse errors exit 2) |
| `--search-parent-directories` | Also search above the VCS/cwd root and user config directories |
| `--no-editorconfig` | Disable `.editorconfig` fallback when no `.picolsp.json` exists |
| `--respect-ignores` | Apply ignore/glob rules to explicit file paths |
| `--allow-hidden` | Traverse hidden files/directories |
| `--no-ignore-vcs` | Disable `.gitignore`/`.git/info/exclude` filtering |
| `--glob <pattern>` | Repeatable; replaces default `**/*.p8` and `**/*.lua`; `!` excludes |
| `--range-start`/`--range-end <byte>` | Inclusive origin byte range; only complete statements format |
| `--num-threads <n>` | Parallel worker count (default logical CPUs) |
| `--stdin-filepath <path>` | Config/ignore/extension context for stdin |
| `--verify` | Accepted parity flag (verification is always enabled) |
| `--verbose`, `-v` | Log per-file formatting diagnostics to stderr |
| `--color <always\|auto\|never>` | Colored standard diffs |

Directory traversal skips hidden paths and `.git`, respects `.picolspignore`
and VCS ignore files, and emits results sorted by path. Config resolution uses
the existing outermost `.picolsp.json` discovery convention; EditorConfig is
applied to built-in defaults only when no `.picolsp.json` is found. Stdin `-`
writes formatted bytes to stdout in normal mode; `--check` writes the selected
diff format and exits 1 when input differs.

Budget refusal uses the same token/character limits and exact messages as LSP
formatting; a refused or failed file is never written. Exit status: `0`
success (or all files already formatted under `--check`), `1` differences in
`--check` mode, `2` usage/config/I/O/verification/budget/unsupported-file
errors.

## Server mode

```sh
picolsp [--stdio] [--log-level error|warn|info|debug] [--log-file <path>] [--tcp <host:port>]
```

| Flag | Behavior |
|---|---|
| `--stdio` | Run the LSP server over stdin/stdout (default when no subcommand/flag starts the server) |
| `--log-level <level>` | Minimum log level: `error`, `warn` (default), `info`, or `debug` |
| `--log-file <path>` | Append logs to `<path>` instead of stderr |
| `--tcp <host:port>` | Debug-only TCP listener: one session per connection, handled sequentially, no authentication/TLS; prefer loopback (for example `127.0.0.1:0` only in local debugging) |

stdout carries only LSP protocol frames when running as a language server;
diagnostics/logs from flag errors and logging go to stderr or the log file.
Arguments may also use `--flag=value` form for server options. Invalid
options/values exit with status `1`.

Typical use by an editor plugin or manual client:

```sh
picolsp --stdio --log-level debug --log-file /tmp/picolsp.log
```

## Scripting notes

- `tokens --json` and `check --json` both emit schema version `1`; parse
  fields by name and ignore unknown additions.
- JSON output uses stdout only; file/usage errors are represented in
  `files[].error` (and are not printed to stderr in JSON mode).
- Both commands accept `--` to stop option parsing for paths beginning with
  `-`.
- Byte offsets in JSON diagnostics are offsets into the origin file/input;
  human output converts them to 1-based line/column positions.
