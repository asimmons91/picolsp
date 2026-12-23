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

repo_root="$(git rev-parse --show-toplevel)"
remote="${GIT_REMOTE:-origin}"
remote_url="$(git -C "$repo_root" remote get-url "$remote")"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
git init -q "$tmp"
git -C "$tmp" remote add "$remote" "$remote_url"

# actions/checkout authenticates the workspace repo with a local extraheader
# that a fresh temp repo does not inherit. Reapply it for GitHub HTTPS remotes
# when a token is available (CI), without printing or persisting it outside the
# temporary repo.
if [ -n "${GITHUB_TOKEN:-}" ]; then
  case "$remote_url" in
    https://github.com/*)
      auth="$(printf 'x-access-token:%s' "$GITHUB_TOKEN" | base64 | tr -d '\r\n')"
      git -C "$tmp" config --local http.https://github.com/.extraheader "AUTHORIZATION: basic ${auth}"
      ;;
  esac
fi

if git -C "$repo_root" ls-remote --exit-code --heads "$remote" benchmarks >/dev/null 2>&1; then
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
git -C "$tmp" push -q "$remote" HEAD:refs/heads/benchmarks
echo "updated benchmarks branch latest.txt" >&2
