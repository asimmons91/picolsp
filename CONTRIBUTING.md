# Contributing to PicoLSP

PicoLSP is a hobby side project maintained on a best-effort basis. There are
no SLAs or timelines, and reviews/merges happen when time allows. Contributions
should be small, focused, and respectful of the project's locked constraints
in [`AGENTS.md`](AGENTS.md) and [`docs/IDEA.md`](docs/IDEA.md).

## Development setup

The repository pins all tools in `mise.toml`: Go (`1.27.5`), Node
(`24.24.0`), Neovim (`0.13.0`), GoReleaser, golangci-lint, cosign, syft,
govulncheck, and benchstat.

```sh
mise install
mise run check      # fmt-check, vet, race tests, build, spike tests, CLI smoke
mise run test       # go test ./...
mise run test-scripts
mise run lint       # golangci-lint
mise run vuln       # govulncheck
mise run cross      # six target compile check
mise run fuzz-smoke # timed fuzz targets (FUZZTIME=30s default)
mise run release-dry-run
```

Editor plugins live in standalone repositories:

- Neovim: [`asimmons91/picolsp.nvim`](https://github.com/asimmons91/picolsp.nvim).
  Run its headless tests with `nvim --headless -u tests/minimal_init.lua` from
  that checkout (see its README for real-server test binaries).
- VS Code: [`asimmons91/picolsp-vscode`](https://github.com/asimmons91/picolsp-vscode).
  Run `npm ci`, `npm test`, `npm run test:integration`,
  `npm run package:targets`, and `npm run package:verify` from that checkout
  (see its README for packaging details and test server binaries).

## Specs, fixtures, and quirks workflow

- Read the owning phase/domain spec under `docs/specs/` before changing
  behavior. Locked decisions in `docs/IDEA.md` and `AGENTS.md` are not
  reversed without explicit maintainer direction.
- Behavior backed by PICO-8 0.2.7 must be verified through the existing
  probe/fixture workflow. Add or update synthetic fixtures under `testdata/`
  with golden outputs/provenance; never commit unlicensed carts or PICO-8
  bundled demos. Real PICO-8 `INFO` capture remains manual/GUI-only and is an
  optional local accelerator, never a CI dependency.
- Rules marked `[PROBE: PREFIX-nnn]` stay data/fixture-driven until verified.
  When a probe resolves, update `docs/specs/quirks.md`, the relevant domain
  spec, schema (if config-visible), fixtures, and tests together.
- Update `docs/specs/PHASE_N.md` implementation notes and `CHANGELOG.md`
  (under `Unreleased` with the `Server` heading) for user-visible changes
  here. The standalone editor plugins maintain their own changelogs in
  `asimmons91/picolsp.nvim` and `asimmons91/picolsp-vscode`. Keep the schema
  and docs in sync.

## Pull requests

- Keep changes small and focused; include tests/fixtures for behavior changes
  and update specs/docs when contracts change.
- No CLA or DCO sign-off is required.
- Required CI checks (once branch protection is enabled): `fmt-vet`, `lint`,
  `test`, `cross-build`, and the benchmark gate. Tests run on Linux and
  cross-build verifies all six release targets compile. Pull requests may be
  waived by a maintainer with justification.
- CI never auto-commits fixes; fix findings in the branch.
- After opening a PR, the maintainer reviews it with the repository's
  `code-review` workflow (up to five rounds) before merge readiness.
- Do not add timelines, effort estimates, or team-size assumptions to docs or
  plans (hobby side project convention).

## Issues and reporting

Use the GitHub issue forms:

- **Bug report:** include PICO-8 version/build, PicoLSP server version,
  plugin/editor versions, OS, minimal repro cart/`#include` files, and logs.
- **Feature request:** describe the problem/use case and alternatives; check
  [`docs/BACKLOG.md`](docs/BACKLOG.md) first.
- **New stable PICO-8 release:** report the version/build/platform and
  release notes so the update checklist can run.
- **Security issues:** do **not** open a public issue; use GitHub private
  vulnerability reporting as described in [`SECURITY.md`](SECURITY.md).

Label taxonomy: `bug`, `enhancement`, `spec`, `fixtures`, `pico8-update`,
`plugins`, `ci`, `docs`, `good first issue`.

## Code of conduct

Participation is governed by [`CODE_OF_CONDUCT.md`](CODE_OF_CONDUCT.md).
