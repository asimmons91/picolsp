# PicoLSP benchmark baseline

`latest.txt` stores the latest raw `go test -bench` output from `main` on the
CI Linux runner. `.github/workflows/ci.yml` compares pull requests against
it with `benchstat` and `scripts/benchmark-gate.mjs`.

Updated automatically by CI on pushes to `main`; do not hand-edit unless
deliberately refreshing the baseline.
