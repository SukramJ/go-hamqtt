# Phase 1, unit C — held rows

Held (git-excluded) until the pull request that fixes them; the public
report `notes/review/2026-11-28/phase-1-C.md` lists them by ID only.
HEAD `ed20579`, probes as in the public report's header.

| ID | Severity | Status | One line |
| --- | --- | --- | --- |
| HQ-P1-bound-03 | low | open | HQ-P0-bound-22's fix is incomplete: four maintenance warnings are one log line per peer message, unlimited, and three peer topics still reach a log attribute uncut |

### HQ-P1-bound-03 — low — maintenance diagnostics are not limited; peer topics uncut

- **Where:**
  - unlimited, warn, one per message on `<name>/maintenance/set/…`:
    `publisher/instance.go:344-345` (`loglevel_rejected`), `:349`
    (`loglevel_unsupported`, `SetLogLevel` nil), `:353` (`loglevel`, every
    accepted level), `:357-361` (`restart_refused` when not supervised —
    only the latch branch `:363-371` got a `noise` limiter);
  - uncut peer topic: `publisher/instance.go:313` (`retained_drop`, debug,
    the topic under `maintenance/set/#` is the publisher's, up to 65 535
    bytes), `publisher/sweep.go:360-362` (`retract_failed`, an owned topic
    whose object-id level the publisher of the retained config chose);
  - unlimited debug lines a peer drives per message, which the same peer can
    make visible by setting `loglevel` to `debug` on an instance with
    `SetLogLevel` wired: `publisher/command.go:1189`, `:1191-1193`, `:1207`,
    `publisher/set.go:218`, `publisher/instance.go:313`, `:380`.
- **Claim:** HQ-P0-bound-22 (decided low, held) bounded and limited the
  peer-driven diagnostics of the router (`unroutable`, `rejected`) and
  `maintenance.unknown`, and the pre-merge read reported "`restart_refused`
  unlimited (fixed: noise-limited)". The fix covered one of the two
  `restart_refused` sites and none of the `loglevel` lines. Whoever can
  publish on `<name>/maintenance/set/loglevel` or `…/restart` (the default,
  maintenance on; ACL guidance in the README since phase 0) produces one warn
  line per message at line rate: an invalid level, a valid level (each a
  `loglevel` warn and a level change), or any restart on an unsupervised
  process. Payloads are cut (`peerAttr`), the rate is not.
- **Measured:** 10 000 messages each → 10 000 `loglevel_rejected`, 10 000
  `loglevel_unsupported`, 10 000 `restart_refused` (unsupervised), and with
  a `LevelVar` setter 10 000 `loglevel` records; `maintenance.unknown`
  limited as designed (0 of these were unknown). With `DeliverRetained`,
  100 retained messages on `zendure/maintenance/set/` + 60 000 bytes → 100
  `retained_drop` records with a 60 024-byte attribute.
- **Reference:** `publisher/peer.go:244-286` (`peerText`, `noise`), as used at
  `command.go:1202-1205` and `instance.go:324-328`.
- **Fix:** route every maintenance warning through one `noise` per kind
  (`loglevel_rejected`, `loglevel_unsupported`, `restart_refused` both
  branches); log the accepted `loglevel` only on a change of level; `peerAttr`
  at `instance.go:313` and `sweep.go:360`. Red test: the probe's flood with
  counts ≤ `noiseBurst` + n/`noiseEvery`, and an attribute ≤ 256 bytes plus
  the length suffix. Standing guard: a test that walks every `log.*` call in
  the inbound files (`go/ast` over `command.go`, `set.go`, `instance.go`,
  `sweep.go`, `birth.go`) and fails on a `slog.String` whose value is a
  `Command.Topic`/`Payload` or a delivery parameter not wrapped in
  `peerAttr`, plus the flood test per maintenance kind.
