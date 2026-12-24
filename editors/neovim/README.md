# PicoLSP for Neovim

The Neovim plugin has moved to its own repository:

- **Repository:** <https://github.com/asimmons91/picolsp.nvim>
- **Documentation:** <https://github.com/asimmons91/picolsp.nvim#readme>
- **Releases:** <https://github.com/asimmons91/picolsp.nvim/releases>

Install the standalone plugin with lazy.nvim (or your plugin manager):

```lua
{
  'asimmons91/picolsp.nvim',
  main = 'picolsp',
  ft = { 'pico8', 'pico8-lua' },
  opts = {},
}
```

The plugin implementation and tests formerly under `editors/neovim/` were
removed from this monorepo. The PicoLSP language server remains here; the
standalone plugin downloads a matching server release automatically or uses
`picolsp` on `PATH`/`opts.cmd`. See [docs/INSTALL.md](../../docs/INSTALL.md)
for server installation and verification.
