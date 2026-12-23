# Quickstart example

This small project demonstrates a text `.p8` cart with an included `.lua`
file, LuaCATS annotations, a user meta stub, and workspace-root config.

Files:

- `main.p8` — text cartridge with `#include lib.lua`
- `lib.lua` — included helper using a `Player` annotation
- `game.meta.lua` — user LuaCATS meta stub defining `Player` and
  `draw_message`
- `.picolsp.json` — loads `game.meta.lua` and lowers the budget warning
  threshold to 80%

Try it from the repository root:

```sh
go run ./cmd/picolsp tokens examples/quickstart/main.p8
go run ./cmd/picolsp check examples/quickstart/main.p8
```

Or open `examples/quickstart/main.p8` in Neovim or VS Code with PicoLSP
installed. The cart has no errors; `lib.lua` and `game.meta.lua` supply the
user symbol and API definitions used by the cart.
