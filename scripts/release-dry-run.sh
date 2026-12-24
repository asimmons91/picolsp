#!/usr/bin/env bash
set -euo pipefail

# Local release dry run: validate GoReleaser config, build snapshot
# artifacts, verify archives/checksums/SBOM/host binary, exercise cosign with
# an ephemeral local key, and verify clean-environment unpack + go install.
# Tag creation and publishing are intentionally not performed.
repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$repo_root"

echo "== GoReleaser configuration check" >&2
goreleaser check

echo "== Building snapshot release artifacts" >&2
rm -rf dist
# Plugin tags use namespaced names (vscode/vX.Y.Z, nvim/vX.Y.Z) that share
# commits with server tags. git describe may pick one of those, which
# GoReleaser rejects as a version, so pass the latest valid server tag
# explicitly for snapshot builds (falling back to a synthetic tag before the
# first server release).
dry_run_tag="$(git describe --tags --match 'v[0-9]*' --abbrev=0 2>/dev/null || true)"
if [ -z "$dry_run_tag" ]; then
  dry_run_tag="v0.0.0-dry-run"
fi
GORELEASER_CURRENT_TAG="$dry_run_tag" goreleaser release --snapshot --clean --skip=publish,sign

version="$(node -e 'console.log(JSON.parse(require("fs").readFileSync("dist/metadata.json","utf8")).version)')"
echo "== Verifying release assets for ${version}" >&2
node scripts/verify-release-assets.mjs --dist dist --version "$version"

echo "== Cosign signature smoke (ephemeral local key; CI uses keyless OIDC)" >&2
cleanup() {
  if [ -n "${tmp:-}" ]; then
    chmod -R u+w "$tmp" 2>/dev/null || true
    rm -rf "$tmp"
  fi
  if [ -n "${clean:-}" ]; then
    chmod -R u+w "$clean" 2>/dev/null || true
    rm -rf "$clean"
  fi
}
tmp="$(mktemp -d)"
clean=""
trap cleanup EXIT
COSIGN_PASSWORD='' cosign generate-key-pair --output-key-prefix "$tmp/cosign" >/dev/null 2>&1
COSIGN_PASSWORD='' cosign sign-blob --yes --key "$tmp/cosign.key" \
  --bundle "$tmp/checksums.txt.sigstore.json" \
  "$repo_root/dist/checksums.txt" >/dev/null 2>&1
COSIGN_PASSWORD='' cosign verify-blob --key "$tmp/cosign.pub" \
  --bundle "$tmp/checksums.txt.sigstore.json" \
  "$repo_root/dist/checksums.txt" >/dev/null
echo "cosign sign-blob/verify-blob ok with local key bundle" >&2

echo "== Clean-environment manual unpack check" >&2
clean="$(mktemp -d)"
(
  cd "$repo_root/dist"
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum -c checksums.txt >/dev/null
  else
    shasum -a 256 -c checksums.txt >/dev/null
  fi
)
host_os="$(go env GOOS)"
host_arch="$(go env GOARCH)"
ext=".tar.gz"
if [ "$host_os" = "windows" ]; then ext=".zip"; fi
archive="$repo_root/dist/picolsp_${version}_${host_os}_${host_arch}${ext}"
if [ -f "$archive" ]; then
  if [ "$host_os" = "windows" ]; then
    unzip -q "$archive" -d "$clean"
  else
    tar -xzf "$archive" -C "$clean"
  fi
  bin="$clean/picolsp"
  if [ "$host_os" = "windows" ]; then bin="$clean/picolsp.exe"; fi
  chmod +x "$bin" 2>/dev/null || true
  echo "unpacked host archive: $("$bin" version)" >&2
  "$bin" version --json >/dev/null
  echo "clean unpack + version --json ok" >&2
else
  echo "host archive not present for ${host_os}/${host_arch}; skipped unpack check" >&2
fi

echo "== Clean-environment local go install check" >&2
(
  export GOBIN="$clean/gobin"
  export GOPATH="$clean/gopath"
  export GOCACHE="$clean/gocache"
  mkdir -p "$GOBIN" "$GOPATH"
  go install ./cmd/picolsp
  "$GOBIN/picolsp" version --json >/dev/null
  echo "local go install ok: $("$GOBIN/picolsp" version)" >&2
)

echo "Release dry run passed for snapshot version ${version}." >&2
echo "Note: tag creation, GitHub Releases, cosign keyless signing, and plugin publishing were not performed." >&2
