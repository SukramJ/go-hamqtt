# Phase 2, fix wave round 2 — implementer report (publisher internals)

Implementer (Opus), worktree `go-hamqtt-p2-impl`, branch `p2-impl2` from
`review/p2` `54364a7`, 2026-11-30. Local commits only. No exported
identifier added, removed or re-signatured.

| Row | Commit | Guard test(s) | Red observed on the old code | Fix |
| --- | --- | --- | --- | --- |
| HQ-P2-bound-105 | `1f391ca` | `sweep_slot_test.go` `TestACancelledSlotWaiterLeavesNoGoroutine` | `sweep_slot_test.go:30: goroutines 202 while the slot is held, 2 before: cancelled waiters are parked` | `Runtime.sweepMu` → `sweepSlot`, a one-place channel; `acquireSweepSlot` selects on it and `ctx.Done()`, no goroutine; lock order now `sweepSlot → mu` |
| HQ-P2-conc-100 | `ed7992c` | `retraction_race_test.go` `TestADocumentPublishedBesideTheSweepsRetractionSurvives`, `TestADocumentPublishedAfterTheSweepsRetractionStaysDeclared`, `TestTheSweepLeavesADocumentBeingPublishedAlone`, `TestARetractSettlingAfterANewerPublishKeepsItDeclared` | `:126: the document published beside the sweep was retracted on the broker`, `:129: Declared = []: the runtime forgot the live document`, `:132: a colliding device passed: <nil>`; `:170: Declared = []: the broker holds the document, the runtime forgot it`; `:212: the sweep retracted the document being published: [homeassistant/device/ccu_dev1/config …]`; bite (stamp check off): `:344: Declared = []: the retraction's settle forgot the newer document` | the sweep's `claims` re-check, `stampLocked` and an in-flight mark (`Runtime.retracting`) are one step under `mu`; `Publish` (non-empty) and `PublishBundle` wait for that mark (ctx-aware), so the document reaches the broker after the empty retained message; `PublishBundle` holds the in-flight claim (`announced`, now a count) for its whole call, so the sweep spares the document and its kept per-entity configs during the supersede step; one `settleRetractionLocked(t, stamp)` for all four retraction paths (sweep, `Retract`, empty `Publish`, supersede) drops `declared`/kept/owner only while its stamp is the topic's latest write; retraction paths no longer delete another write's `announced` mark |
| HQ-P2-conc-101 | `ed7992c` | `TestARetractBesidePublishBundleKeepsTheNewDocumentsClaims`, `TestAFailedPublishBesideASuccessfulOneKeepsTheClaims`; invariant `checkClaimIndex` (index == ⋃ owners, one holder per key at rest) also added to `TestConcurrentCollidingDocumentsCannotBothPass` | `:255: the document on the broker lost its unique ids: a colliding device passed: <nil>`; `:304: the live document lost its unique ids: a colliding device passed: <nil>` | `uniqueRefs` counts the holders of each indexed key (owner + open reservations); reserve increments, a failed settle / a released owner / a replaced owner decrement, a key leaves the index at zero |
| HQ-P2-bound-01, held | `4d97490` | `debug_bound_test.go` `TestPeerDrivenDebugLinesAreLimited` (3 subtests), standing go/ast guard `TestPeerDrivenDiagnosticsSitUnderALimiter` | held — in the agent's reply | held — in the agent's reply |
| HQ-P2-bound-05, held | `efbaef5` | `observed_memo_test.go` `TestTheSupersedeSnapshotMemoDoesNotKeepTheTopics`, `TestTheSupersedeSnapshotMemoIsBoundedInCount` | held — in the agent's reply | held — in the agent's reply |

Bite proofs for `ed7992c` (temporary edits, reverted): stamp check off →
`TestARetractSettlingAfterANewerPublishKeepsItDeclared` red; the wait off →
`…BesideTheSweepsRetractionSurvives:131` red; holder count off →
both conc-101 tests red; `PublishBundle`'s in-flight count off →
`TestTheSweepLeavesADocumentBeingPublishedAlone:217` red.

## Notes for the coordinator

- Interleavings are deterministic: hooks on the transport plus the
  unexported seam `Runtime.retractWait` (nil in production), called just
  before a publish parks on a sweep retraction; the test then proceeds
  when the parallel publish has either finished or parked.
- New behaviour to state: a `Publish`/`PublishBundle` of a topic the sweep
  is retracting at that moment waits one retraction round trip (documented
  on `Publish`). `Retract` beside a publish is still outside the
  one-writer contract; its settle no longer forgets a newer write.
- bound-01 residual: `set.go` `publisher.command.empty_set` (out of this
  brief's files) is still unlimited; the guard lists it in
  `debugUnlimited` and logs it — delete that entry when it is fixed.
- Not run: `make check`, `make cover-check`, golangci-lint.

## Proposed CHANGELOG.md Unreleased lines

- `Runtime.Sweep` no longer clears or forgets a document published beside
  its retraction: a publish of a topic the sweep is retracting waits for
  that retraction, and the document keeps its declared state, its unique-id
  claims and the per-entity configs it keeps.
- A retraction (`Retract`, an empty `Publish`, the supersede step, the
  sweep) forgets a config only while no newer write of the same topic has
  started.
- The unique-id claims of a published device document survive a failed
  publish or a retraction of the same topic that finishes beside it.
- A `Sweep` or a supersede snapshot that gives up waiting for the snapshot
  slot leaves no goroutine behind.
- (held rows, after release) Peer-driven debug diagnostics are limited per
  kind like the warnings; the supersede snapshot memo keeps a fixed-size
  hash per retained config and at most 65 536 of them, else the blind
  round.

## Acceptance

`GOMAXPROCS=2 go test -p 2 -race -count=1 ./publisher/...` ok; the new race
and guard tests `-race -count=20` ok; `go vet ./publisher/...` clean;
gofumpt v0.11.0 `-l` on every changed `.go` file prints nothing.
