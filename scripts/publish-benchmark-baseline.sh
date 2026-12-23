#!/usr/bin/env bash
set -euo pipefail

# Update the root-level latest.txt baseline on the `benchmarks` branch from a
# raw `go test -bench` output file. Creates the orphan branch if missing.
if [ "$#" -lt 1 ]; then
  echo "usage: scripts/publish-benchmark-baseline.sh <benchmark-output-file>" >&2
  exit 2
fi
input="$1"
if [ ! -f "$input" ]; then
  echo "benchmark input not found: $input" >&2
  exit 1
fi

remote="${GIT_REMOTE:-origin}"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
git init -q "$tmp"
remote_url="$(git remote get-url "$remote")"
git -C "$tmp" remote add origin "$remote_url"

if git ls-remote --exit-code --heads "$remote" benchmarks >/dev/null 2>&1; then
  git -C "$tmp" fetch -q --depth=1 "$remote" benchmarks
  git -C "$tmp" checkout -q -B benchmarks FETCH_HEAD
else
  echo "creating new benchmarks branch" >&2
  git -C "$tmp" checkout -q --orphan benchmarks
fi

cp "$input" "$tmp/latest.txt"
cat > "$tmp/README.md" <<'MD'
# PicoLSP benchmark baseline

`latest.txt` stores the latest raw `go test -bench` output from `main` on the
CI Linux runner. `.github/workflows/ci.yml` compares pull requests against
it with `benchstat` and `scripts/benchmark-gate.mjs`.

Updated automatically by CI on pushes to `main`; do not hand-edit unless
deliberately refreshing the baseline.
MD
git -C "$tmp" add latest.txt README.md
if git -C "$tmp" diff --cached --quiet; then
  echo "benchmark baseline unchanged" >&2
  exit 0
fi
git -C "$tmp" -c user.name="github-actions[bot]" \
  -c user.email="41898282+github-actions[bot]@users.noreply.github.com" \
  commit -q -m "chore(benchmarks): update baseline"
git -C "$tmp" push -q origin HEAD:refs/heads/benchmarks
echo "updated benchmarks branch latest.txt" >&2
