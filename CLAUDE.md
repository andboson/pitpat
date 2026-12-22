# pitpat

Read [PLAN.md](PLAN.md) before starting an issue: it holds the agreed design decisions, the treadmill protocol, and the work breakdown that the GitHub issues follow.

## Done

A change is done when `make all` is clean (tidy, fmt, lint, test, build) and `make audit` reports no vulnerabilities. Go code follows the `go-conventions` skill; `.golangci.yaml` is the lint source of truth, and every `//nolint` names the rule and the reason.

## Layout

`cmd/pitpat` only wires things together; each feature from PLAN.md gets its own package under `internal` (for example `treadmill`, `mapillary`, `walk`, `gpx`), and the browser UI lives in `web/static`, embedded by `web`. `tools/` holds the Python prototype treadmill logger and the script that makes the Trail's pictures; the Go app doesn't use them. See [ARCHITECTURE.md](ARCHITECTURE.md) for components; `docs/adr/` holds the architecture decision records.

## Gotchas

- **Treadmill is read-only.** The app only subscribes to notifications; it never writes to a treadmill characteristic, because writes drive the motor.
- **Protocol fields are inferred**, not documented. `testdata/frames.csv` (real captures, `raw` column) is the ground truth for decoder tests; when a field's meaning changes, update PLAN.md's protocol table in the same change.
- **Walk progress uses distance deltas**, never the treadmill's absolute counter, which resets when the treadmill restarts.
- **macOS Bluetooth needs cgo**, Linux and Windows are pure Go. Keep Linux and Windows buildable with `CGO_ENABLED=0`; the release workflow cross-compiles them and builds macOS on a Mac.
- **Go toolchain is pinned** in `go.mod` (`toolchain` line) to a patched release. When govulncheck flags the standard library, bump that line.
- **Config holds the Mapillary token**: write it only through `config.Config.Save` (0600 file, atomic rename).
- **Third-party rules**: Mapillary photos need on-screen CC BY-SA attribution; Nominatim allows at most 1 request/second; OSM maps need attribution.

## Workflow

- Work comes from the issues on the [project board](https://github.com/users/andboson/projects/5); one issue per branch and PR, with `Closes #N` in the PR body.
- Every change starts on a new branch from up-to-date `main` and lands through a merged PR; `main` takes no direct commits.
- Branches are `<type>/<short-description>` and commits are Conventional Commits.
