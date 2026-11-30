# Phase 4, run 1 — verifier (units P and K)

- **Unit:** run-1 verifier, Opus, read-only on the repository (this file
  only). IDs of my own rows: `HQ-P4-<theme>-180…199`.
- **HEAD:** `31ff841` (`review/p4`). API base: tag `v0.41.0`.
- **Input:** `notes/review/2026-11-28/phase-4-run1-P.md` (101 lines),
  `phase-4-run1-K.md` (360 lines; K's agent was stopped after writing, so
  every claim was treated as unverified).
- **Read:** `publisher/publisher.go` (Publish 657-746, settleRetraction
  1088-1120, PublishComponent 1244-1287, Republish/settleReplay 1626-1700,
  `retracting` 419-424), `state.go` (Envelope.JSON 60-90, Evict 719-745,
  Republish/settleReplay 863-940, send 1100-1110, render/RenderRawValue
  1145-1216), `status.go` (marshalObservation 125-230), `nonfinite.go`
  (whole), `set.go` (95-175), `peer.go` (15-45), `birth.go` (36-56,
  200-436), `command.go` (Stop 1041-1110), `command_pool.go` (295-326),
  `discovery/inspect_core.go` (20-60, and the same at `34b5ee9`),
  `discovery/validate.go:550-561`, `script/citecheck/main.go` (50-140);
  the production `.go` delta `git diff 34b5ee9..31ff841` (20 files, every
  non-comment line); `CHANGELOG.md` `[Unreleased]` (556 lines, all 46
  `Behaviour:` entries listed and matched); the break ledgers of the
  phase-0…3 registers. Core 2026.11.3: `components/mqtt/discovery.py:75-78`
  (TOPIC_MATCHER), `:598-640`, `:725-760`.
- **Measured** (copy `SCRATCH/p4/verify-probe/head` = `git archive HEAD`,
  base `SCRATCH/p4/verify-probe/base` = `git archive v0.41.0`;
  `GOMAXPROCS=1 go test -p 1`):
  - one scratch test file `head/publisher/zz_verify_test.go` (my own probes,
    written independently of K's K-1…K-3), log `verify-probe/verify-run.log`;
  - `apidiff -m` (golang.org/x/exp, the binary K built, run by me on
    export data I wrote from both trees) → `verify-probe/apidiff.txt`;
  - `go list ./...` diff of both trees;
  - an independent lift of go-mtec2mqtt to HEAD (`verify-probe/mtec`,
    `-replace` + tidy, `go test ./...`); K's logs of the other eight lifts
    (`K-probe/cons/*.test`) read, not rerun.

## Rows of P

| ID | Verdict | Sev | Evidence | Fix shape / red test | Rec. |
| --- | --- | --- | --- | --- | --- |
| HQ-P4-doc-101 | confirmed | low | Read: the `Stop` doc (`command.go:1041-1057`) says "No handler starts after Stop is entered" and "a command already accepted does run to completion"; the code calls `pool.closeWithin(r.cfg.StopDrain)` (`:1105`), which lets queued jobs start during the budget and then discards the rest (`command_pool.go:300-326`). HQ-P2-bound-02's fix is incomplete on the method doc. | P's paragraph rewrite (no new delivery after Stop; queued jobs run for at most `StopDrain`, rest discarded, counted, `stop_discarded` logged; Stop still waits for the running handler). Doc only; no test. | fix in phase 4 |
| HQ-P4-data-102 | confirmed | low | Measured: `SetValue{Text: 1 MiB of 0x01}.Bool()` → error of 4 194 361 bytes (`%q` escapes each control byte to 4); `Number` on 1 MiB `a` → 1 048 632 bytes. Unbounded peer text in an error the consumer logs; not medium (consumer already logs the raw payload — lift wave). | `peerText(v.Text)` in the three errors (`set.go:111, :126, :172`). Red test: 1 MiB text (control bytes) → `len(err.Error()) <= maxPeerLogBytes+64`, `errors.Is(err, ErrSetConversion)`. Standing guard: an AST walk flagging `fmt.Errorf` over `SetValue.Text` / `Command.Payload` without `peerText`. | fix in phase 4 |
| HQ-P4-conc-103 | confirmed, **re-graded note → low** | low | Measured (`TestVerify103CloseFromOnResync`): `Close()` called from `Config.OnResync` never returns (2 s deadline; `dispatcher.close` → `d.idle.Wait()` on its own goroutine). A consumer that shuts down on a failed resync hangs its shutdown; the sibling hook (`CommandHandler`) documents the same trap, `OnResync` does not. No consumer does it today (loom only logs). | One sentence on `Config.OnResync` (never call `Close`; start a goroutine). Optional code guard is not proportionate (no goroutine identity). The probe becomes a doc-example test only if the owner wants a code guard. | fix in phase 4 (doc) |
| HQ-P4-tool-104 | confirmed (sampled) | note | Read: regex and `indexCore` stop at `.py` (`citecheck/main.go:56, :137`); `topic/topic.go:21` cites `package_constraints.txt:64`, invisible to it; `script/citecheck` has no test file. | P's fix (scope sentence in the command doc, or `.txt` support) plus a small table test of `collect`/`resolve`. | lift wave / accept (owner) — tooling only |

## Rows of K

| ID | Verdict | Sev | Evidence | Fix shape / red test | Rec. |
| --- | --- | --- | --- | --- | --- |
| HQ-P4-conc-140 | confirmed, both planes | low (not medium) | Measured, own probe: `Retract(t)` while the replay sends `t`, then `Publish(t,P)` just before the replay's re-retract → `broker=""`, identical `Publish` returns `sent=false` (config plane); same with `Evict` on `StatePublisher` (`TestVerify140Config/State`, RED). Within the contract (one caller per topic; the replay is the runtime's own writer). It is an incomplete fix of HQ-P1-conc-200: the re-retract (`publisher.go:1673-1677`, `state.go:903-910`) is unstamped. Consequence for a config: the entity is gone from HA until the next birth replay or a changed document. Not medium: the window is from `settleReplay`'s unlock to the re-retract reaching the wire, and it needs a retract-then-republish of the same topic during a birth replay. | **K's fix is incomplete.** Stamping the re-retract and opening the gate afterwards misses the order "re-retract stamped s1 → Publish stamped s2 and sent → re-retract lands after it → re-retract settles while `declared[t]` is still absent → Publish settles `gated=true` (writes==s2)". Sound shape on the config plane: in `settleReplay`, under the same lock that decides the re-retract, mark `r.retracting[t]` (the HQ-P2-conc-100 mechanism) and close it after the send, so a `Publish` waits and lands after the empty message; stamp the re-retract too. `StatePublisher` has no `retracting`; add the same map + wait in `Publish`/`PublishStatus`. Red test: K-1 for both planes, plus a variant that starts the `Publish` in a goroutine from the re-retract's `before` hook (it must not deadlock and must converge to `P` with the gate consistent). | fix in phase 4 |
| HQ-P4-data-141 | confirmed | low | Measured: `m["a"], m["b"] = m, m` — `json.Marshal` returns "encountered a cycle"; `marshalNoValue`, `RenderRawValue` and `Envelope.JSON` still running after 3 s (RED); `PublishStatus` returns `ErrNonFiniteValue` for the cycle (wrong name). A one-key cycle returns json's error (linear walk). Regression of the HQ-P2-data-59 fix (`hasNonFinite` arrived in `34b5ee9`; v0.41.0 had no walk). Caller's own value, a programming error → low. | Visited set of map/slice/pointer identities on the current path in `hasNonFinite`/`nullNonFinite` (as encoding/json's `ptrSeen`), returning a cycle error; in `marshalObservation` map only a non-finite `UnsupportedValueError` (check `hasNonFinite`) to `ErrNonFiniteValue`. Red test: the two-key cycle through all four entry points under a 1 s deadline, `!errors.Is(err, ErrNonFiniteValue)`. | fix in phase 4 |
| HQ-P4-data-142 | confirmed | low | Measured: `type Mode string` → `"heat"` (quoted) on the raw path; named float `1e21` → `1e+21` where a plain `float64` gives `1000000000000000000000`; a named string with `MarshalJSON` → its custom JSON. Raw-encoding users: only openccu-loom, which renders scalars itself (`bridge.go:2350-2367`, no named strings) → low. | Switch on `reflect.Kind` for string/bool/int*/uint*/float* **only when the type implements neither `json.Marshaler` nor `encoding.TextMarshaler`** (K's shape would silently bypass a custom encoding); named floats by bit size. CHANGELOG `Behaviour:` line. Red test: table over named kinds, a `MarshalJSON` string type (kept), `json.Number`. | fix in phase 4 |
| HQ-P4-disc-143 | confirmed | low | Measured: `PublishComponent(ctx, "a/b", "o", sensor)` publishes `homeassistant/sensor/a/b/o/config` (5 levels, core never subscribes it) and retracts `homeassistant/device/a/b/config`, a seeded foreign document (RED); `"a b"` is published and returns success. Core reads `device/a/b/config` as device discovery with node_id `a`, object_id `b` (`discovery.py:75-78, :610-617`), so K's "device a's document" is loose but the consequence holds. No consumer calls `PublishComponent` (measured grep). | `discovery.IsCoreID` on nodeID and objectID, and `IsSupportedComponent` on the platform, before anything is sent; wrap `discovery.ErrUnpublishable`; CHANGELOG line. Red test: `"a/b"`, `"a b"`, `"+"` node/object ids → refused, nothing published or retracted. Guard of the class: one table test over every exported publish entry point that takes an id. | fix in phase 4 |
| HQ-P4-api-144 | confirmed with corrections (see api-180) | low | Spot-checked against `CHANGELOG.md` and the ledgers: `ParseSet` (P0 ledger "none in CHANGELOG" — no Migration sentence: holds), `Close` final (P1 "none": holds), `PublishBundle` node id (P1 "none": holds), `SetValue.Number` (holds), `ParamFloat64`/`ParamString` (CHANGELOG `Behaviour:` exists, no Migration, no ledger row: holds), snapshot two filters / HQ-P1-peer-04 (no ledger row, no Migration: holds), failed `Start` drops (no P2 ledger row: holds), `RestartLatch` (P0, Migration: holds). Wrong: "`Bundle` without components → not in any ledger" (it is in the P1 `Inspect` row); "handler panic recovered → P0 as row 62" (no ledger row exists). | K's: Migration sentences + one closed ledger v0.41.0 → v0.42.0 in the phase-4 register, including api-180's additions. | fix in phase 4 (docs) |
| HQ-P4-api-145 | confirmed | low | Measured grep: go-keba2mqtt `coordinator.go:207`, go-mtec2mqtt `coordinator.go:360`, go-zendure2mqtt `coordinator.go:388`, go-homeconnect2mqtt `hass/discovery.go:124` build their birth subscription from `BirthTopic(prefix)`; `BirthTopic` doc (`birth.go:41-53`) states it is right only under the default prefix; no accessor for the resolved `Config.BirthTopic`. Pre-existing in the consumers; the trap is the library's name. | Add `(*Runtime).BirthTopic() string` (additive); mark `BirthTopic(prefix)` `Deprecated:` (so the lift wave moves the four call sites under SA1019) — or remove it in v0.42.0. Owner call; I recommend deprecate. Red test: `New(tr, Config{Prefix: "x"}).BirthTopic() == "homeassistant/status"`. | fix in phase 4 (accessor) + owner call (deprecate/remove) |
| HQ-P4-api-146 | confirmed | note | `git grep`: `discovery.Dynamic` (`render.go:198`) is declared, read nowhere; no consumer implements it. | Remove before v0.42.0 (ledger row, no user). | fix in phase 4 |
| HQ-P4-api-147 | confirmed, **extended** | note | K's logs: `TestMQTTSessionPublishIsCircuitGated` fails in daikin, homeconnect, zendure; homeconnect `TestHATransportKeepsTheAvailabilityMarkersOffTheBreaker`. K missed a fifth go-mqtt v1.9.0 effect: homeconnect `TestPublishOverheadCoversARealPublishOnTheWire/an_empty_topic…` — go-mqtt's encoder now refuses an empty topic ("protocol violation: empty topic name"). | Lift-wave item; correction to go-mqtt's phase-4 register ("forces no code change" is false for these tests). | lift wave |
| HQ-P4-doc-148 | confirmed in part (sampled) | note | `Origin.Name` is doc-less (holds); `Origin.URL` and `StatusObject.Ext` are documented jointly with `SW` / `ExtKey` (overstated). | Optional field docs. | accept / optional |
| HQ-P4-err-149 | confirmed (read) | note | `marshalObservation` wraps the `Ext` marshal error as `marshal status extension: json: unsupported value: NaN` (`status.go:223-226`), while `Value` gets `ErrNonFiniteValue`. | Document `Ext` as the caller's JSON, or wrap; fold into data-141's change of the same function. | fix in phase 4 (with 141) |

## API pass (K Part 2)

- **(a) Signature ledger — confirmed, complete.** My `apidiff -m` of
  v0.41.0 vs HEAD gives exactly K's set: incompatible = package `catalog`
  removed + `AvailabilityConfig`, `AvailabilityPublisher`,
  `ErrNoAvailabilityLayout`, `ErrStatusItemAvailability`,
  `NewAvailability` removed; 36 compatible additions (list in
  `verify-probe/apidiff.txt`); package `script/citecheck` added (also in
  the `go list` diff). No exported signature, type or constant changed. No
  exported break was missed.
- **(a) Behaviour ledger — incomplete** → HQ-P4-api-180.
- **(b) Consumer lift table — incomplete** → HQ-P4-api-180. Reproduced
  independently for go-mtec2mqtt: exactly K's two failures
  (`TestMaintenanceIsRoutedByTheCommandRouter` = `RestartLatch`,
  `TestSubscribeQoS` = peer-04 filters); vet clean.
- **(c) Unused surface:** agree. Keep everything decision 71 kept; remove
  `discovery.Dynamic`; `OriginPolicy`/`OriginPolicyFunc`/`Precedence` weak
  keep is fine (a later removal costs a break; no reason to pay now).
- **(d) Before the tag:** agree with api-144, -145, -146; add the phase-4
  fix rows below. v0.42.0 is right (pre-v1: removals → minor bump; apidiff
  and gorelease agree).

## New rows

| ID | Sev | Where | Claim / evidence | Fix | Rec. |
| --- | --- | --- | --- | --- | --- |
| HQ-P4-api-180 | note | `phase-4-run1-K.md` Part 2 (a)/(b) | K's report is unfinished where its agent stopped. (1) The openccu-loom row still reads `LOOM_RESULT \| LOOM_DETAIL`; K's own log `K-probe/cons/openccu-loom.test` shows **7 failing tests in 5 packages**: 2 × `ErrDeviceCollision` from a test fixture that gives every node the identifier `openccu-loom_ccu_0001abc` (`discovery_bundle_store_test.go:20-31`, test-only), 3 × `Close` now cancels the birth replay (P0-conc-21; tests deliver and `Close` at once), 2 × the sweep's two filters (peer-04). (2) go-unifi2mqtt fails 11 tests, not 7 (10 peer-04, 1 `RestartLatch`: `TestMaintenanceReachesTheDaemon`); go-homeconnect2mqtt 8, not 7 (+ the go-mqtt empty-topic test, api-147). (3) Behaviour changes in neither the ledgers nor K's table: `Config.BirthPayload` trimmed, blank = `online`; `InstanceConfig.Shutdown` at most once per `Instance`; a `Publish` of a topic the sweep is retracting waits for it (one round trip); a failed SUBSCRIBE is followed by an UNSUBSCRIBE (fakes that count unsubscribes); handler/birth panic recovered (K placed it in P0's ledger; it is not there). No production defect behind any of these; every failure maps to a ledgered or now-listed change. | Close the ledger in the phase-4 register with these rows and the lift table as measured (counts above). | fix in phase 4 (docs) |

Phase-3 delta, read in full on the production side: `coreValueRules`
refactor is equivalent (the `qos` case with an `In` list had no message
before either, and the `str` case cannot apply to `qos`); hadoctor
`blockingKinds` = the six kinds of the replaced condition; the
`retract_failed` limiter, pin notes, `Slug` doc and the new
`Publish` doc note (core `discovery.py:749-757`: a pending component is
queued and the callback returns, dropping the document's later components
— the citation holds) are sound. No further finding.

## Summary

| Severity | Count | Rows |
| --- | --- | --- |
| high | 0 | — |
| medium | 0 | — (conc-140 weighed and kept low) |
| low | 9 | doc-101, data-102, conc-103 (re-graded from note), conc-140, data-141, data-142, disc-143, api-144, api-145 |
| note | 6 | tool-104, api-146, api-147, doc-148, err-149, api-180 (new) |
| refuted | 0 | (two ledger cells of api-144 corrected) |
| held | 0 | |

**Fix in phase 4:** doc-101, data-102, conc-103 (doc), conc-140 (with the
`retracting` shape, not K's), data-141 + err-149, data-142, disc-143,
api-144 + api-180 (CHANGELOG Migration sentences, closed ledger),
api-145 accessor, api-146. **Lift wave:** api-147, the consumer test
failures of api-180, api-145's four call sites. **Accept/optional:**
tool-104, doc-148.

**Run 2 needed: no.** Run 1 yields no new high or medium (README
row 4, line 273). Both readers' rows and mine are low or note; the one
candidate for medium (conc-140) needs a retract-and-republish of one topic
inside a narrow window of a birth replay and heals at the next birth. The
phase-4 fix PR (it touches the replay/gate code for conc-140) gets the
usual pre-merge verify, not a run 2.

**Recommended v0.42.0 API set** (against v0.41.0):
- removed: package `catalog`; `publisher.AvailabilityConfig`,
  `AvailabilityPublisher`, `ErrNoAvailabilityLayout`,
  `ErrStatusItemAvailability`, `NewAvailability`; `discovery.Dynamic`
  (api-146);
- added: the 36 identifiers of `apidiff.txt` plus `(*Runtime).BirthTopic()`
  (api-145);
- deprecated: `publisher.BirthTopic(prefix)` (owner call; alternative:
  remove);
- no signature change; behaviour changes as in the closed ledger, plus
  the phase-4 fixes (named raw scalars, `PublishComponent` id refusal,
  cycle error).
