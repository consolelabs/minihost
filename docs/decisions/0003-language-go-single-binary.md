# ADR 0003: Single stdlib-only Go binary

- **Status:** Proposed
- **Date:** 2026-12-21
- **Scope:** Implementation language and packaging for `minihost` CLI

## Context

`minihost` runs both interactively as a tool in Terminal and automatically under launchd and `Mini Host.app` (polling every 60 seconds). On recent macOS releases, TCC Removable Volumes grants and Little Snitch rules bind to the executable's code signature identity. Scripts executed via Homebrew interpreters (`/opt/homebrew/bin/python3`) lose or drift identity across upgrades.

A Mac that is new or broken has no interpreter that one can count on. One static file always starts.

## Decision

Implement `minihost` as a single static `arm64` Go binary with zero external Go dependencies (stdlib only), signed with the Developer ID (`TeamIdentifier=ABCDE12345`) and bundle/signing identifier `so.console.minihost.cli`.

- Parse `minihost.toml` with a compact, strict internal stdlib TOML subset parser.
- Parse macOS `plutil`/`diskutil` XML plist and JSON output, `launchctl`, `system_profiler`, and `codesign` via stdlib `encoding/json`, `encoding/xml`, and `os/exec`.
- Run read-only probes concurrently with bounded per-probe timeouts so `minihost status --json` completes in a fraction of a second for `Mini Host.app`.
- Keep the Python simulator in `sim/` as design-time verification only. Its `doc_check.py` verifies `STATE-MACHINES.md` and `SYSTEM-DESIGN.md` match `sim/machines.py` on every run, and future Go table tests load or verify directly against `docs/design/STATE-MACHINES.md` so no fourth hand-maintained copy exists.

## Consequences

- One signed Mach-O binary gives stable TCC and Little Snitch identity across upgrades and removes runtime dependency on Homebrew Python versions.
- Zero third-party Go modules eliminates supply-chain churn and keeps builds fast and reproducible offline.
- Small internal TOML parser requires strict unit tests for unsupported syntax (tables, arrays of tables, strings, ints, bools, comments only).

## Alternatives rejected

| Alternative | Why rejected |
|---|---|
| Python | Depends on Homebrew Python version stability (`3.11+` for `tomllib`), shifts executable identity on interpreter upgrades, and adds cold-start latency for 60s menu bar polling |
| Swift CLI | Strong on macOS AppKit (`Mini Host.app` stays SwiftUI), weaker fit for table-driven state machine tests, and zero-dependency static binary distribution |
| Bash 3.2 | Lacks associative arrays, typed structs, structured JSON serialization, and safe concurrency; current bash scripts are the maintenance pain `minihost` replaces |
