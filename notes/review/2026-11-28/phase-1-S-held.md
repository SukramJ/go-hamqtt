# Phase 1 S — held rows

Untracked (`held/`, excluded at `.git/info/exclude:7` of the main
checkout). Reviewer S, Opus, 2026-11-30, HEAD `ed20579`. Published with the
pull request that fixes it (decision 66's rule for held rows).

| ID | Severity | Status | One line |
| --- | --- | --- | --- |
| HQ-P1-peer-50 | low | open | The `SupersedeObserved` snapshot counts live (non-retained) publishes as retained configs and keeps them for the whole connection: the phase-0 fix of HQ-P0-peer-20 (a **hold** row) reached `Sweep`'s collector only |

### HQ-P1-peer-50 — low — the supersede snapshot repeats HQ-P0-peer-20

- **Where:** `publisher/publisher.go:883-895` (`collect` takes the retain
  flag as `_ bool` and records every non-empty config topic in `seen`),
  `:907-916` (the set is stored as `r.observed` for the rest of the
  connection). Contrast `publisher/sweep.go:276-282`, where phase 0 added
  `if !retained { return }` (`c84f676`).
- **Claim:** Anyone who may publish under the discovery prefix can, during
  the first supersede window of a connection (`Config.SweepWindow`, 2 s by
  default), publish non-retained messages on config-shaped topics at line
  rate. Each is counted as "the broker retains this": `seen` grows without
  a bound for the window, and the map is then kept as the connection's
  `observed` set until the next reset, not only for the window. A live
  publish on a per-entity topic the bundle supersedes makes the runtime
  retract it although the broker retains nothing there — which is only the
  pre-`SupersedeObserved` blind round, so no wrong retraction results
  (fail-safe); the cost is memory held for the connection and, on a
  migrated fleet, the conflicting-discovery WARNING lines the option exists
  to avoid.
- **Reference:** `SupersedeObserved` promises "remembers which config
  topics hold a retained payload" (`publisher.go:212-215`).
- **Measured** (`$SP/p1/S-probe/publisher/s_probe_test.go`,
  `TestSProbeObservedCountsLive`: a transport that publishes 20 001
  non-retained configs right after the snapshot's SUBSCRIBE): `observed map
  size=20001`, and the never-retained per-entity topic of the bundle was
  retracted.
- **Exposure:** the consumers with `SupersedeObserved` —
  go-homeconnect2mqtt `internal/haplane/plane.go:205`, go-keba2mqtt
  `internal/coordinator/coordinator.go:120`, go-mtec2mqtt
  `internal/coordinator/coordinator.go:204`. Low: bounded by the window and
  by what a publisher on the prefix could already do (HQ-P0-peer-20's
  reasoning), fail-safe in what it retracts.
- **Fix:** `if !retained { return }` in this collector, as in `Sweep`'s;
  optionally store only the topics of the call's own `topics` list rather
  than the whole tree (the set is consulted only for topics a bundle
  supersedes), which bounds the stored map by the caller's fleet.
- **Red test:** the probe's shape, asserting no retraction of the
  non-retained topic and `len(r.observed) == 0`.
- **Standing guard for the class** ("every snapshot collector drops
  `retained == false`"): one table test running both collectors
  (`Sweep` and the supersede snapshot) against live publishes inside the
  window; plus a `grep` guard in the test that no `Handler` literal in
  `publisher/` passed to `snapshot` ignores its third parameter.
- **Commit wording (held):** describe the fix by behaviour — "the supersede
  snapshot counts only retained configs, as the sweep does".
