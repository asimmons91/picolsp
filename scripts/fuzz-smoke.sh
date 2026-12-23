#!/usr/bin/env bash
set -euo pipefail

# Run every tracked Go fuzz target for a short fixed budget.
# Usage: scripts/fuzz-smoke.sh [duration] (default: 30s or $FUZZTIME)
DURATION="${1:-${FUZZTIME:-30s}}"
repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$repo_root"

targets=(
  "FuzzLexer:./internal/lexer"
  "FuzzParser:./internal/parser"
  "FuzzCountTokens:./internal/counting"
  "FuzzCountChars:./internal/counting"
  "FuzzCartParse:./internal/cart"
  "FuzzAssembly:./internal/assembly"
  "FuzzLuaCATS:./internal/luacats"
)

for entry in "${targets[@]}"; do
  name="${entry%%:*}"
  pkg="${entry#*:}"
  echo "== fuzz ${name} (${pkg}) for ${DURATION}" >&2
  go test "${pkg}" -run '^$' -fuzz "^${name}$" -fuzztime "${DURATION}"
done

echo "All fuzz smoke targets passed for ${DURATION} each." >&2
