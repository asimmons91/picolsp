# Editor plugins

PicoLSP's server is editor-agnostic. Thin editor plugins:

- [`neovim/`](neovim/) — redirect note; the Neovim plugin has moved to the
  standalone [`asimmons91/picolsp.nvim`](https://github.com/asimmons91/picolsp.nvim)
  repository (Neovim 0.11+ built-in LSP)
- [`vscode/`](vscode/) — redirect note; the VS Code extension has moved to the
  standalone [`asimmons91/picolsp-vscode`](https://github.com/asimmons91/picolsp-vscode)
  repository (platform-specific VSIX packages with a bundled server binary)

Both editor plugins remain thin adapters: no language logic and no duplicated
configuration model. `.picolsp.json` is still read by the server; plugin
settings map onto the server's `picolsp` section. Language IDs are `pico8`
for `.p8` carts and `pico8-lua` for opt-in standalone PICO-8 `.lua` files.
The optional custom budget protocol is described in
[`docs/PROTOCOL.md`](../docs/PROTOCOL.md); standard LSP code lens,
diagnostics, and hover remain complete budget feedback without it.

See [`docs/ROADMAP.md`](../docs/ROADMAP.md) Phase 7 and
[`docs/specs/PHASE_7.md`](../docs/specs/PHASE_7.md) for behavior details.
