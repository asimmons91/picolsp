# Editor plugins

This directory is a Phase 7 placeholder. PicoLSP's server is editor-agnostic;
thin plugins live here later:

- `editors/neovim/` — Neovim plugin (first owned plugin; Neovim 0.11+)
- `editors/vscode/` — VS Code extension (platform-specific VSIX packages with
  bundled server binary)

Until then, any LSP-capable editor can launch `picolsp` over stdio manually
once the server lands in Phase 2. Language IDs are `pico8` for `.p8` carts and
`pico8-lua` for opt-in standalone PICO-8 `.lua` files. See
[`docs/ROADMAP.md`](../docs/ROADMAP.md) Phase 7 and
[`docs/specs/PHASE_7.md`](../docs/specs/PHASE_7.md) for the planned behavior.
