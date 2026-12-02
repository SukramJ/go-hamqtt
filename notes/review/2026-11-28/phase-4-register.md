# Phase 4 — the dispositions

Branch `review/p4` from `31ff841` (the phase-3 merge); the pull request is
squashed, its single commits stay retrievable through the pull request's
reference. Phase 4 is convergence: full-cut runs over the HEAD of the day
until one yields no new high or medium, the API pass carried from phase 3
(HQ-P3-api-10) and the version of decision 57.

Sources: run 1 `phase-4-run1-P.md` (peer side, units C + M, IDs 101–139),
`phase-4-run1-K.md` (caller side, units S + D, and the API pass, 140–179;
its agent was stopped after writing, so every claim was verified as
unverified), `phase-4-run1-verify.md` (180–199), the pre-merge read
`phase-4-premerge.md` (PM-01…07), `decisions.md` rows 82–85. All reads by
Opus (owner rule of 2026-11-24). Nothing was held.

Baseline gates at `31ff841` all green (check, generate-check, tidy-check,
cover-check, vuln, fuzz-smoke, `GOARCH=386`, cite-check at core 2026.11.3).

**Convergence:** run 1 yielded no high and no medium (verifier: conc-140
weighed and kept low), so phase 4 converged in run 1 (README row 4,
decision 82). The fix pull request got the pre-merge read over its own
delta instead of a run 2: no high or medium there either.

Every behaviour test named here carries its row ID in its comment and was
shown red without its fix (the named production lines reverted or
mutated, the test red, restored, green).

| ID | Disposition | Commit | Test or guard |
| --- | --- | --- | --- |
| HQ-P4-doc-101 (low) | fixed: `CommandRouter.Stop`'s doc states the bounded drain of decision 74 (no delivery accepted after Stop; queued commands run for `StopDrain`, the rest discarded, counted, logged once) | `f7883b4` | — (doc) |
| HQ-P4-data-102 (low) | fixed: `SetValue.Bool`/`Number`/`Enum` errors cut the peer's value with `peerText` | `f7883b4` | `TestP4SetValueErrorsCutPeerText` (red: 4 194 361-byte error); standing guard `TestInboundErrorsCutPeerStrings` (bite: one `peerText` removed → red), the `fmt.Errorf` sibling of `TestInboundDiagnosticsCutPeerStrings` |
| HQ-P4-conc-103 (low, re-graded from note) | fixed: `Config.OnResync` documents that `Close` from inside it never returns | `f7883b4` | — (doc; a code guard is not proportionate, verifier) |
| HQ-P4-tool-104 (note) | fixed: `script/citecheck` has a table test; its doc states the `.py`-only scope | `ea0e706` | `TestResolve`, `TestCollect` |
| HQ-P4-conc-140 (low) | fixed: a replay's re-retraction is stamped and marked (`Runtime.retracting`; new `StatePublisher.reEvicting`) under the lock that decides it; `Publish`/`PublishBundle`/`PublishStatus` wait for the mark; a write already in flight keeps its entry with the gate open (pre-merge PM-01/PM-04: `Runtime.replayRetract`); the sweep waits for a replay's mark (PM-03) | `d2355b0`, `a5e09af` | `TestP4ReplayReRetractKeepsALaterPublish`: in-flight order (red without the stamp, both planes; red with the sweep's settle on the config plane, PM-01) and the wait beside the re-retraction through the `retractWait`/`reEvictWait` seams (red without the mark, both planes, PM-02) |
| HQ-P4-data-141 (low) | fixed: the non-finite walk keeps the maps, slices and pointers of its current path and treats a revisit as "left to the marshal", which returns encoding/json's cycle error; `ErrNonFiniteValue` only when a NaN or infinity is present (regression of HQ-P2-data-59's walk) | `d4e2aff`, `a5e09af` (PM-07: unreachable cycle error dropped) | `TestP4CyclicValueIsRefusedNotWalked` (red: still walking after 2 s); premerge: 200k-element value 587 ms → 616 ms |
| HQ-P4-err-149 (note) | fixed: a non-finite float in `Observation.Ext` reports `ErrNonFiniteValue` | `d4e2aff` | `TestP4NonFiniteExtensionIsNamed` (red) |
| HQ-P4-data-142 (low) | fixed: `renderNamedScalar` renders a named string, bool, integer or float (a value, not a pointer) as its kind; `json.Marshaler`, `encoding.TextMarshaler` and `json.Number` (PM-05) keep their encoding | `528a0b5`, `a5e09af` | `TestP4RawNamedScalarsRenderAsTheirKind` (red: `"\"heat\""`, `1e+21`) |
| HQ-P4-disc-143 (low) | fixed: `PublishComponent` refuses ids outside `discovery.IsCoreID` and a platform outside `IsSupportedComponent` with `ErrUnpublishable` before anything is sent | `2036cfc`, `8652d16`, `f7e7ad4` (citations) | `TestP4PublishComponentRefusesIllegalSegments` (red: `a/b` retracted a foreign document); with `PublishBundle`'s node-id check the class of exported entry points that take an id |
| HQ-P4-api-144 (low), HQ-P4-api-180 (note) | fixed: a `Migration:` sentence on every behaviour change since v0.41.0 (16 added); the closed ledger below; K's consumer table completed by the verifier | `99eb35a`, `8d8cb23` | — (docs; checked line by line in the pre-merge read) |
| HQ-P4-api-145 (low) | fixed (decision 83): `(*Runtime).BirthTopic()`; `BirthTopic(prefix)` `Deprecated:` | `e432065` | `TestP4RuntimeBirthTopicIsTheWatchedOne` |
| HQ-P4-api-146 (note) | fixed (decision 84): `discovery.Dynamic` removed | `e432065` | — |
| HQ-P4-api-147 (note) | lift wave: go-mqtt v1.9.0 breaks five consumer tests (below) | — | — |
| HQ-P4-doc-148 (note) | fixed: doc comments on the really doc-less exported fields (the jointly documented ones left) | `9a12076` | — |
| PM-06 (note) | accepted, documented: a pointer to a named scalar and a named `[]byte` render as before; the `CHANGELOG.md` line says "the value, not a pointer to it" | `a5e09af` | — |

Found by the coordinator in the full gate: `cite-check` did not see a
follow-on range after a word (`(… only, :833-857)`); the citation is now
spelled with its file, so all 200 citations are in the table. A gap of the
guard's grammar, noted for go-hamapping's review (same tool), not fixed
here.

## Break ledger, closed: v0.41.0 → v0.42.0

Signatures (`apidiff -m`, verifier, plus this phase):

| Change | Kind | Migration |
| --- | --- | --- |
| package `catalog` removed (decision 71) | breaking | `CHANGELOG.md` "Removed" |
| `publisher.AvailabilityPublisher`, `NewAvailability`, `AvailabilityConfig`, `ErrNoAvailabilityLayout`, `ErrStatusItemAvailability` removed (decision 71) | breaking | `CHANGELOG.md` "Removed" |
| `discovery.Dynamic` removed (decision 84) | breaking | `CHANGELOG.md` "Removed" |
| `publisher.BirthTopic(prefix)` deprecated (decision 83) | deprecation | subscribe to `Runtime.BirthTopic()` |
| 37 additions (36 of `apidiff.txt`, `Runtime.BirthTopic`) | additive | — |

No exported signature, type or constant changed otherwise. Behaviour: every
`**Behaviour:**` entry of `CHANGELOG.md` `[Unreleased]` carries its
`Migration:` sentence (api-144, api-180; the phase-0…3 registers' ledgers
are superseded by this one for the release). v0.42.0 is right for these
breaks (pre-v1, decision 57; `apidiff` and `gorelease` agree).

## Lift-wave items (decision 58)

Measured by K and the verifier with `-replace` to HEAD (go-mqtt v1.9.0 and
go-ha-catalog v0.5.0 by MVS); vet clean in all nine, no compile break.

- **api-147:** go-mqtt v1.9.0 breaks `TestMQTTSessionPublishIsCircuitGated`
  (go-daikin2mqtt, go-homeconnect2mqtt, go-zendure2mqtt), homeconnect's
  `TestHATransportKeepsTheAvailabilityMarkersOffTheBreaker` and its encoder
  test with an empty topic. go-mqtt's phase-4 register says v1.9.0 "forces
  no code change"; for these tests it does — a correction for that
  register.
- **api-180, consumer tests by cause:** daikin 3 (circuit, `RestartLatch`,
  sweep filters), homeconnect 8 (2 circuit, 1 empty topic, 5 sweep
  filters), mtec 2 (`RestartLatch`, sweep filters), unifi 11 (10 sweep
  filters, 1 `RestartLatch`), zendure 2 (circuit, birth replay cancelled by
  `Close`), openccu-loom 7 (2 `ErrDeviceCollision` from a test fixture, 3
  birth replay cancelled by `Close`, 2 sweep filters); ha2fabric, hamapping,
  keba green. Every failure maps to a ledgered change.
- **api-145:** four bridges build their birth subscription from
  `BirthTopic(prefix)` (keba, mtec, zendure, homeconnect); the deprecation
  moves them to `Runtime.BirthTopic()` under the no-deprecated rule.
- **data-102:** a consumer that logs `err.Error()` of a conversion now
  logs a bounded string; nothing to change.
- Carried from phase 3: PM-10 (catalog skew skips `TestCoreCitationsArePinned`).

## Owner calls

Decisions 82–85 (`decisions.md`). The release (decision 85): after the
merge and green `main`, the coordinator presents the `CHANGELOG.md` section
and the exact tag command; v0.42.0 is tagged only on the owner's word.

## Lift wave (2026-12-01 – 2026-12-02, done)

| Consumer | Version | Took | Pull request, merge commit |
| --- | --- | --- | --- |
| go-hamapping | v0.42.0 | in its own review | — |
| go-ha2fabric | v0.42.0 | pins only, green (L1a) | #89 `7fd99bc` |
| go-daikin2mqtt | v0.42.0 | api-180 sweep windows, cmd-20 `RestartLatch` in a test, tombstone read-back declines the bundle topic form | #119 `5450e73` |
| go-homeconnect2mqtt | v0.42.0 | api-180, api-145 `Runtime.BirthTopic()`, `QoSFromWire` (api-51), `StopDrain` 5 s, api-155 loads once | #85 `1fca2bf` |
| go-keba2mqtt | v0.42.0 | api-145 | #19 `8ba7e4e` |
| go-mtec2mqtt | v0.42.0 | api-180, cmd-20, api-145 ×3 | #99 `5ffc6c8` |
| go-unifi2mqtt | v0.42.0 | api-180 ×10, cmd-20, birth on `Runtime.BirthTopic()` (decision 72), api-162 guard | #64 `7041d0e` |
| go-zendure2mqtt | v0.42.0 | conc-21 (`Close` cancels a replay), api-145, `ConfigTopic.Topic`, `StopDrain` 5 s | #87 `2977529` |
| openccu-loom | v0.43.0 | api-180, `ErrDeviceCollision` (fixture and two real fixes), conc-21, `ParseSet` and `{"val":""}`, `RestartLatch` beside loom's own claim latch, `Bundle.SharedDevice` for hub documents | #1208 `5331aff3` |

Every bridge with birth handling got an optional `HASS_BIRTH_TOPIC` (owner
L2-2), loom `north.mqtt.birth_topic`. v0.43.0 came out of the wave: bundle
mode in openccu-loom hit `ErrDeviceCollision` on every hub document after
the first, so `Bundle.SharedDevice` was added (#70 `b97a29c`, release #71
`332b3bc`).

Follow-ups: go-mtec2mqtt's component keys contain a dot, which `Contain`
warns about; a consumer that drops a publish error with `_ =` hides a
behaviour change of this library (loom's hub publisher now logs it).

Releases of the wave, each on the owner's go: go-ha2fabric 0.8.0 (#91
`6c5788d`), go-daikin2mqtt v0.19.0 (#120 `d2e55f5`), go-homeconnect2mqtt
v0.21.0 (#86 `7fa0d8b`), go-keba2mqtt v0.5.0 (#20 `dd3260c`), go-mtec2mqtt
v4.2.0 (#100 `24cf1c9`), go-unifi2mqtt v3.2.0 (#65 `cf02801`),
go-zendure2mqtt v0.17.0 (#88 `ddcb289`). openccu-loom is merged and not
released (owner, 2026-12-02).
