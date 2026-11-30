# Phase 3 verify — held appendix

Published with the phase-3 pull request that fixes the held row (`68ed84c`;
decision 77), as phase 2 published its held files.

HEAD `cca3900`. One held item. Reason: same class as HQ-P2-bound-01
(low, held until fixed): a peer-driven diagnostic outside the per-kind
limiter that the standing guard is meant to enforce.

## HQ-P3-test-04 (production half) — low — `publisher.sweep.retract_failed` unlimited

- **Where:** `publisher/sweep.go:380-384` (`r.log.Warn("publisher.sweep.retract_failed", peerAttr("topic", t), …)`, no `noise.tick()`), inside the loop `:357-386` over every unclaimed topic the window saw.
- **Peer-driven? Yes (verified).** The topic list is every distinct retained config under the prefix the window delivered and `ownsForSweep` accepted (`sweep.go:279-316`, `:399-407`; with neither `SelfClaimed` nor `Owns`, every topic). The failure is the broker's to choose: go-mqtt v1.9.0 returns a `*ReasonError` for a failure PUBACK reason code (`publish.go:21`) and fails fast with `ErrNotConnected` once the connection is gone (`publish.go:20`, `adapter_tcp.go:1319`). The loop breaks only on `ctx.Err()` (`sweep.go:358`), not on `ErrNotConnected`, so a connection lost mid-sweep yields one Warn per remaining topic in a tight loop; a broker (R2, hostile in `threat-model.md:47`) or an ACL that refuses the empty retained PUBLISH yields one per topic.
- **Bound:** count ≤ distinct retained configs in one window (accepted ceiling of HQ-P0-peer-20: "the window is bounded by the retained tree"), 1 line per delivery received, each line cut by `peerText` (256 bytes). Amplification ≤ 1 and the sweep already spends one PUBLISH per line, so not medium. It does break the phase-2 rule "every peer-driven diagnostic sits under a limiter" (`TestPeerDrivenDiagnosticsSitUnderALimiter`, file list `debug_bound_test.go:77`), which is why it is held like HQ-P2-bound-01.
- **Measured:** A's bite B4b (guard widened → red at `sweep.go:382:4`); not re-run here (read of `sweep.go:356-391` at HEAD confirms the line has no tick).
- **Fix (coordinator, fix wave):** a `noise` limiter for `retract_failed` (or one summary record per sweep: count + first topic); `break` the loop on `errors.Is(err, ErrNotConnected)`-equivalent transport error is optional (the transport interface would need a sentinel, so not proposed now). Guard: widen `debug_bound_test.go:77` to every non-test `.go` of `publisher` and every slog level incl. `…Context` (public half of test-04); flood test with `failPublish` set, ≤ noiseBurst lines for N=1 000 topics.
- **Redaction:** `notes/review/2026-11-28/phase-3-A.md` at `cca3900` (local, not pushed: no remote branch contains it) states this in the clear at `:53`, `:146-177` and the B4b row `:406`. Before the PR is pushed, replace the production half with the placeholder "one peer-driven line outside the limiter: held (HQ-P3-test-04, held appendix of the verify)" and keep the guard-coverage half public.
