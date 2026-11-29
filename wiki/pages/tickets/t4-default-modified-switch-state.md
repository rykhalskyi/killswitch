---
created: 2026-11-29
type: ticket
status: implemented
summary: Rework two-way switches around DEFAULT/MODIFIED positions with per-switch TUI aliases and position-based colors.
---

# T4 — Default/modified switch positions

Follow-up to [T3](t3-phase3-workload-controls.md). Decisions: [D-21, D-22](../../decisions.md).

## Spec

A two-way switch always operates against a baseline owned by git and applied by Flux. Replace the old ON/OFF vocabulary with two positions:

- **DEFAULT** — the git/Flux baseline; it may itself be active or inactive.
- **MODIFIED** — the override Kill Switch applies.

Entering MODIFIED captures the current value of every step once. Returning to DEFAULT restores that capture, or uses the configured `states.default` fallback when nothing was captured. This supports switches whose default is OFF and whose modified state is ON.

Add optional, TUI-only position aliases to each switch. Configuring `aliases: {default: on, modified: off}` (or the reverse) replaces the canonical labels in the TUI. Unset aliases fall back to DEFAULT/MODIFIED. DEFAULT is always green; MODIFIED is always orange. Errors remain red.

Keep compatibility:

- Legacy `states.on`/`states.off` config keys translate to `states.default`/`states.modified` with a warning.
- Legacy CLI commands `on`/`off` and Flux aliases `suspend`/`restore` remain.
- Old journal directions `on`/`off` still replay and map to DEFAULT/MODIFIED.

Ordering is unchanged: DEFAULT forward, MODIFIED reverse, one-way forward. `requires.flux` stays `suspended|active|any`, enforced on a dependent's MODIFIED transition.

## Plan

- `internal/config`: rename step states, translate legacy keys with warnings, add per-switch aliases and validation.
- `internal/engine`, `internal/actions`, `internal/state`: capture on MODIFIED, restore on DEFAULT, legacy direction normalization, status/history labels.
- `internal/cli`: `default`/`modified` commands, legacy aliases, config warnings.
- `internal/tui`: aliases, fallback labels, green/orange position styles, direction-based toggling.
- `switches.yaml`, `workflows/*.yaml`, README, and the manual updated.
- Tests cover default-is-OFF, legacy config/journal translation, aliases, colors, interlock, one-way, and TUI toggling.

## Outcome

Implemented on `feature/default-modified-switch-model`; version bumped to `0.4.0`.

- Existing switches now carry display aliases (`active`/`suspended` for Flux, `on`/`off` for workloads).
- Workflows use `states.default` / `states.modified`; legacy keys load with warnings.
- CLI and JSON use DEFAULT/MODIFIED; the TUI renders aliases when configured and keeps fixed position colors.
- One-way switches still run only on MODIFIED and reject aliases.
- One-way switches are actions, not positions: CLI and JSON status report `READY`/`DOWN`/`PARTIAL`, never DEFAULT/MODIFIED.
- `go test ./...`, `go vet ./...`, `gofmt -l .`, and `node scripts/wiki.mjs lint` pass.
