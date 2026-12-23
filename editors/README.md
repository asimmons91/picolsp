# Editor plugins

PicoLSP's server is editor-agnostic. Thin plugins live here:

- [`neovim/`](neovim/) — Neovim plugin (Neovim 0.11+ built-in LSP; verified on
  Neovim 0.13 headless)
- [`vscode/`](vscode/) — VS Code extension (platform-specific VSIX packages
  with a bundled server binary)

Both plugins remain thin adapters: no language logic and no duplicated
configuration model. `.picolsp.json` is still read by the server; plugin
settings map onto the server's `picolsp` section. Language IDs are `pico8`
for `.p8` carts and `pico8-lua` for opt-in standalone PICO-8 `.lua` files.
The optional custom budget protocol is described in
[`docs/PROTOCOL.md`](../docs/PROTOCOL.md); standard LSP code lens,
diagnostics, and hover remain complete budget feedback without it.

See [`docs/ROADMAP.md`](../docs/ROADMAP.md) Phase 7 and
[`docs/specs/PHASE_7.md`](../docs/specs/PHASE_7.md) for behavior details.
