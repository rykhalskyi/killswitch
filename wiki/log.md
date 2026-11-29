## [2026-11-08] init | Wiki created
## [2026-11-08] ticket | T1 — Phase 1 Level 2 Flux freeze plan
## [2026-11-15] update | t1-phase1-flux-toggle.md — status changed to in-progress
## [2026-11-15] update | t1-phase1-flux-toggle.md — Phase 1 Level 2 Flux freeze implemented
## [2026-11-15] update | manual.md — User manual and operational guide added
## [2026-11-17] ticket | T2 — Phase 2: Execution safety and recovery
## [2026-11-17] update | project-overview.md — Phase 1 implemented, Phase 2 tracked in T2
## [2026-11-17] update | t2-phase2-safety-recovery.md — status changed to implemented
## [2026-11-17] update | manual.md — Phase 2 TUI history, recovery, and conflict behavior documented
## [2026-11-17] update | manual.md — TUI breadcrumb documented
## [2026-11-17] spec | extension-architecture
## [2026-11-17] ticket | T3 — Phase 3: Kubernetes workload controls
## [2026-11-17] update | project-overview.md — tech stack, structure, status, and extension concepts refreshed
## [2026-11-17] update | manual.md — confirm overlay documented
## [2026-11-17] update | specs/extension-architecture.md — gap decisions D-12…D-16 recorded
## [2026-11-17] update | tickets/t3-phase3-workload-controls.md — scope aligned with gap decisions
## [2026-11-17] update | specs/extension-architecture.md — two-way dependency interlock documented (D-17)
## [2026-11-17] update | tickets/t3-phase3-workload-controls.md — forward and reverse cascade added to scope
## [2026-11-20] update | t3-phase3-workload-controls.md — status changed to implemented
## [2026-11-20] update | README.md, manual.md, config.example.yaml — Phase 3 layered config and on/off commands documented
## [2026-11-21] update | interlock now suspends Flux on dependent OFF; plan dialog opens immediately with planning state
## [2026-11-21] fix | flux restore no longer cascades into dependent switches
## [2026-11-21] feat | TUI properties view: y opens a scrollable effective YAML view
## [2026-11-21] feat | switches.yaml icon field renders configurable TUI markers in a fixed-width slot
## [2026-11-21] feat | cloudflared switch added; release version 0.3.0
## [2026-11-22] feature | add one-way switches and the talos.shutdown node power-off handler
## [2026-11-22] feature | revamp operation history with switch names, step counts, per-step details, and TUI history drill-down
## [2026-11-22] fix | show direction and one-way markers in operation history
## [2026-11-22] feature | add a scrollable raw journal view to TUI history
## [2026-11-22] fix | talos.shutdown no longer treats canceled/expired probes as a powered-off node; CLI timeout auto-extends for one-way workflows
## [2026-11-22] fix | status renders a per-switch UNKNOWN/error instead of failing the whole query; release version 0.3.5
## [2026-11-29] ticket | T4 — default/modified switch positions
