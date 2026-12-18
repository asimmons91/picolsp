# lsp-hello — Phase 0 LSP stack spike

Throwaway spike verifying `go.lsp.dev/protocol` + `go.lsp.dev/jsonrpc2` for
PicoLSP (Phase 0 §7.1). This is a **separate Go module** (not built by root
`go test ./...` or shipped as `picolsp`).

## Pinned dependencies

- `go.lsp.dev/protocol v1.0.1` (LSP 3.18 types, generated from the official
  meta-model, BSD-3-Clause)
- `go.lsp.dev/jsonrpc2 v1.0.1`
- `go.lsp.dev/uri v1.0.1`
- `github.com/go-json-experiment/json v0.0.0-20260623181947-01eb4420fa68`
  (indirect; pulled by protocol)

## What it does

Minimal stdio language server implementing:

- `initialize` → `initialized` / `initialized` notification
- `textDocument/didOpen` → server pushes one `textDocument/publishDiagnostics`
  notification
- `textDocument/codeLens` → returns one titled code lens
- custom request `picolsp/sleep` → exercises `$/cancelRequest` cancellation
- `shutdown` → `exit` (exit code 0 after shutdown; 1 otherwise), exiting
  promptly after `exit` even with in-flight requests or stdin still open
- unknown custom notifications (including malformed `$/cancelRequest`) are
  ignored; unknown custom requests return JSON-RPC method-not-found
- peer EOF with in-flight requests exits promptly with code 1
- stderr-only logging with timestamps, no stdout logging

Library quirk recorded for Phase 2: `protocol.ServerHandler` routes
non-standard methods to `Server.Request` without exposing whether the message
was a call or a notification, and `jsonrpc2` fails the whole connection when a
notification handler returns an error. The spike wraps the handler to drop
notification errors (using a small codec mirroring protocol's unexported
`lspCodec`) so unknown notifications are ignored while unknown calls still get
method-not-found.

## Run tests / Neovim check

```sh
cd spikes/lsp-hello
go test -race ./...
go vet ./...

# Neovim 0.11+ built-in LSP client check (headless):
go build -o /tmp/lsp-hello .
cd ../..
nvim --headless -u NONE -l spikes/lsp-hello/nvim_check.lua /tmp/lsp-hello
```

## Acceptance results (Phase 0)

- Builds with Go 1.27.5; no blocking dependency friction (experimental JSON
  dependency works).
- Go test client (`main_test.go`, over `net.Pipe` plus a real-stdio subprocess
  test) passes initialize → initialized → didOpen → publishDiagnostics →
  codeLens → cancelled `picolsp/sleep` → shutdown → exit; also covers
  exit-without-shutdown (1), connection-close (1), context cancel (1), unknown
  notification/request handling, and prompt exit with an in-flight request.
- Neovim 0.13.0 built-in client (`vim.lsp.start`) passes initialize, codeLens,
  publishDiagnostics, cancellation (`picolsp/sleep` + `$/cancelRequest`), and
  shutdown/exit headlessly with the wrapper-verified server exit code `0`.
- LSP 3.18 types needed across the roadmap are present in the generated
  protocol surface (diagnostics, code lens, completion, hover, signature help,
  semantic tokens, inlay hints, rename, workspace symbols, code actions,
  formatting, refresh paths).
- **Result: primary stack accepted; fallback (`sourcegraph/jsonrpc2` + minimal
  typed structs) not needed.**
