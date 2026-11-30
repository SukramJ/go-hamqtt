# Phase 2, unit X3 — life cycle and flows

Reviewer X3 (Opus), read-only, 2026-11-30.

- **Unit:** life cycle end to end — render → contain → publish → retract;
  the boot sweep and its claims; birth replay; state and availability over
  a reconnect; `Generational`/`Reset`; the sweep slot under cancellation;
  the unique-id claim index (decision 69, pre-merge M1/M2); birth
  dispatcher and `Close`; router `Start`/`Stop`/`Resubscribe`; pool close
  and `WaitIdle`; goroutine and timer leaks; the timing-dependent tests.
- **HEAD:** `e5826a8` (origin/main after phase 1, #65), branch `review/p2`.
- **Read whole (code, lines):** `publisher/publisher.go` 1520 (from 360
  on, plus the `Generational` and `Runtime` contract docs),
  `sweep.go` 557, `birth.go` 424, `command_pool.go` 335, `instance.go` 460,
  `supervised.go`, `gomqtt/gomqtt.go`; `command.go` 557–1375 (router
  struct, `Start`, `Resubscribe`, `Stop`, `WaitIdle`, `subscribe`,
  `deliver`); `state.go` 246–540, 690–970 (`StatePublisher` write path,
  `Evict`, `Republish`, `Reset`).
- **Read for context:** `fake_test.go`, `connection_memo_test.go`
  (`generationalFake`), `memo_epoch_test.go`, `republish_race_test.go`
  (helper name only), every timing line listed under HQ-P2-test-107;
  `decisions.md` 60–73, `phase-0-register.md`, `phase-1-register.md`.
- **References:** go-mqtt v1.9.0 `publish.go:451-493` (Unsubscribe removes
  the filter's one registration, also when disconnected),
  `adapter_tcp.go:1128-1186` (subscription replay on reconnect),
  `lifecycle.go:141-160` (OnConnect contract); Home Assistant core
  2026.11.3 `components/mqtt/client.py:1184-1202, 1265-1271` (resubscribe
  and birth on every HA reconnect), `entity.py:779` (availability from the
  retained topic); consumers (call sites only): go-mtec2mqtt, go-keba2mqtt,
  go-daikin2mqtt, go-homeconnect2mqtt rebuild the `Runtime` per connection
  (`newHARuntime` factories), openccu-loom and go-zendure2mqtt call
  `WatchBirth`.
- **Probes:** copy `$SP/p2/x3-probe` (`git archive HEAD`), files
  `publisher/x3_probe_test.go`, `publisher/x3_leak_probe_test.go`; run as
  `GOMAXPROCS=1 go test -p 1 -count=1 -v -run 'TestX3Probe' ./publisher/`
  (leak probes also with `-race`). Timing measurement:
  `GOMAXPROCS=1 go test -p 1 -count=50 -cpu 1,2 -run '^(…10 named tests…)$' ./publisher/`.

Phase-0/1 rows re-checked and holding (measured green or read): conc-21
(Close cancels the replay), conc-02 (held commands during Start, workers
exit on discard), conc-50/-51/-52 on `Runtime`, api-09 (WatchBirth after
Close), M1 for two *different* topics, M2, bound-23 (cooldown, one trailing
replay), cmd-50 (`Shutdown` once). Full life cycles return to the goroutine
baseline (HQ-P2 none; see "Life-cycle leak probe" below).

## Summary

| ID | Severity | Status | One line |
| --- | --- | --- | --- |
| HQ-P2-conc-100 | medium | open | The sweep's claim check and its retraction are not atomic: a document published in between is retracted on the broker, or kept on the broker but forgotten with its claims |
| HQ-P2-conc-101 | low | open | The unique-id index loses a live document's claims when a same-topic write (failed publish, `Retract`) settles beside a successful `PublishBundle` |
| HQ-P2-conc-102 | low | open | `StatePublisher` has no epoch: a first write in flight across `Reset` is recorded gated |
| HQ-P2-api-103 | low | open | `StateFor` shares a `Generational` transport but never follows it; the runtime resets on a reconnect, its state plane does not |
| HQ-P2-conc-104 | low | open | Under the recommended rebuild-per-connection shape, `Close` on the old runtime unsubscribes the birth filter the new runtime's `WatchBirth` holds |
| HQ-P2-bound-105 | low | open | A `Sweep` cancelled while waiting for the slot parks two goroutines until the slot frees |
| HQ-P2-test-106 | note | open | Three negative assertions rest on a short wall-clock wait and lose their bite on a slow runner (false green, never false red) |
| HQ-P2-test-107 | note | open | Inventory and classification of every timing-dependent test; measured 0 failures in 50×2 runs |
| HQ-P2-doc-108 | note | open | The rebuild-per-connection shape gives each runtime its own sweep slot; two windows on one filter can overlap across a reconnect |

Counts: high 0, medium 1, low 5, note 3. Held: 0.

## Findings

### HQ-P2-conc-100 — medium — the sweep retracts or forgets a document published beside it

**Where:** `publisher/sweep.go:357-383` (the retraction loop), against
`publisher.go:591-715` (`Publish` with its `announced` claim) and
`publisher.go:717-797` (`PublishBundle`).

**Claim.** The sweep re-checks `r.claims(t)` under `mu`, releases `mu`,
sends the empty retained publish, and then — unconditionally, under `mu`
again — deletes `declared[t]`, the keep set and the owner claims. A
`PublishBundle`/`Publish` of `t` that starts after the check is not seen:

- (a) its document reaches the broker *before* the retraction: the
  retraction deletes it, Home Assistant removes the device's entities, and
  the runtime then drops `declared[t]` — so the birth replay will not
  restore it and only a changed payload republishes it;
- (b) its document reaches the broker *after* the retraction: the broker
  holds the live document, but the sweep's memo deletion runs last, so the
  runtime no longer declares it (no birth replay, no dedup) and has
  released its unique-id claims — a colliding device then passes
  `ErrDeviceCollision` (decision 69).

The `announced` claim exists precisely to "keep the sweep off a config
being written right now" (`publisher.go:394-400`); it covers the window
phase but not the retraction phase, and the sweep's write takes no stamp,
so the conc-50 machinery cannot see it either. Reachable in normal
operation: the boot sweep runs while devices come back (a device whose
previous document is retained and that reappears during the retraction
phase), and with the default `SupersedeObserved: false` nothing serialises
a `PublishBundle` against the sweep. The window per candidate is one
retraction round trip (QoS 1: until PUBACK).

**Reference:** core deletes the device's entities on an empty retained
config (the measured basis of `Retract`'s doc).

**Evidence — measured.**
`TestX3ProbeSweepRetractsADocumentPublishedBesideIt` (hook before the
sweep's retraction runs `PublishBundle(dev_a)`):

```
retracted=[homeassistant/device/dev_a/config] broker holds doc=false declared=[]
colliding dev_b err=<nil>
the document published beside the sweep was retracted on the broker (Home Assistant deletes the device)
the runtime forgot the live document: the birth replay will not restore it
the claim index lost dev_a's unique ids: a colliding device passed
--- FAIL
```

`TestX3ProbeSweepForgetsADocumentPublishedAfterItsRetraction` (hook after
the retraction):

```
broker holds doc=true declared=[]
broker holds the live document but the runtime no longer declares it (no birth replay, no claims)
--- FAIL
```

**Proposed fix.** Treat the sweep's retraction as a write: under `mu`,
re-check `claims(t)` and take a stamp (`stampLocked(t)`), and mark the topic
as being swept so `Publish` can see it; after the transport call, under
`mu`, drop the memos only if `writes[t]` is still the sweep's stamp. If a
write started since (stamp moved) and `declared[t]` now exists, re-send the
declared payload (the mirror of `settleReplay`'s re-retract), or have
`Publish` wait for an in-flight sweep retraction of the same topic. The
smaller variant — memo drop only while the stamp holds — closes (b); (a)
needs the resend.

**Guard.** The two probes as standing tests in `sweep_test.go`, both
orders, asserting broker content, `Declared()` and an `ErrDeviceCollision`
for a colliding second device.

### HQ-P2-conc-101 — low — the claim index loses a live document's claims

**Where:** `publisher.go:854-867` (`settleOwnerLocked`), `:869-876`
(`releaseOwnerLocked`), `:1193-1225` (`Retract`).

**Claim.** `settleOwnerLocked(ok=true)` sets `owners[topic] = o` but never
re-inserts `o.uniques` into `r.uniques`; it relies on the reservation still
being there. Two same-topic paths remove it in between:
(1) a failed `PublishBundle` of the same topic settling (`ok=false`) while a
second one is in flight drops every id only the failed one "reserved" —
which are the same ids the second reserved under the same topic;
(2) a `Retract` (or the sweep, conc-100, or `PublishComponent`'s supersede)
of the topic while its `PublishBundle` is in flight releases the previous
owner's ids, i.e. the reservation. The document ends up published and
declared, with its unique ids missing from the index, and decision 69's
check no longer refuses a colliding device. Both need two writers on one
topic, which the `Runtime` contract (conc-53) excludes for consumers, hence
low; the runtime's own writers (sweep) make it reachable via conc-100.

**Evidence — measured.**
`TestX3ProbeAFailedPublishBesideASuccessfulOneLosesTheClaimIndex`:

```
declared=[homeassistant/device/dev_a/config homeassistant/device/dev_b/config] colliding err=<nil>
dev_a's live document lost its unique-id claims: colliding dev_b passed
```

`TestX3ProbeRetractBesidePublishBundleLosesTheClaimIndex`:

```
declared=[homeassistant/device/dev_a/config homeassistant/device/dev_b/config] holds dev_a=true colliding err=<nil>
dev_a's document is declared and on the broker, yet dev_b with the same unique id passed
```

**Proposed fix.** On success, `settleOwnerLocked` writes
`r.uniques[key] = topic` for every key of `o` (idempotent), so the index
always equals the union of `owners`; on failure, drop a key only if no
current owner of `topic` holds it (already so) *and* no other in-flight
reservation of the topic does (a per-topic reservation count, or simply
skip the drop when another reservation of the same topic is open).

**Guard.** The two probes; plus an invariant check in the existing
`TestConcurrentCollidingDocumentsCannotBothPass` loop: after every round,
`uniques` equals the union of `owners[*].uniques`.

### HQ-P2-conc-102 — low — StatePublisher has no epoch

**Where:** `state.go:477-520` (`Publish`), `:954-962` (`Reset`).

**Claim.** `Reset` (the documented reconnect call) opens and stamps only
topics already in `published`. A *first* write of a topic in flight across
the reset keeps its stamp and records `gated: true`, though it may have
gone to the dying socket. The `Runtime` closes exactly this with an epoch
(conc-51: `gated: r.writes[topic] == stamp && r.epoch == epoch`,
`publisher.go:649-652`); the state plane did not get the same treatment.
Real loss needs a write that "succeeds" on a dying link — QoS 0, which is
the status-object default (`state.go:371`).

**Evidence — measured.** `TestX3ProbeStateFirstWriteAcrossResetIsGated`:

```
second identical publish after the reset sent=false err=<nil>
a value written across the reset was gated; the new connection never gets it until it changes
```

**Proposed fix.** An `epoch` on `StatePublisher`, bumped by `Reset`, read
with the stamp and checked in the settle, as on `Runtime`.

**Guard.** The probe as a test in `state_test.go`.

### HQ-P2-api-103 — low — StateFor ignores the generation

**Where:** `state.go:409-437` (`StateFor`), `publisher.go:93-128`
(`Generational` doc).

**Claim.** `StateFor(r, …)` shares `r`'s transport; when that transport is
`Generational`, the runtime resets on the first call after a reconnect, the
state publisher never does. Its doc says it inherits "transport, QoS and
logger", and `Generational`'s doc speaks only of the `Runtime`, so a
consumer that implemented `Generational` to stop calling `Reset` by hand
reasonably expects both planes covered. The damage is conc-102's (a value
lost on a dying QoS 0 link stays deduped) and, with a broker that lost its
retained store, every unchanged state.

**Evidence — measured.** `TestX3ProbeStateForIgnoresTheGeneration`: after
`f.reconnect()`, an identical state publish `sent=false`.

**Proposed fix.** Either `StatePublisher` checks `Generational` at the
head of `Publish`/`Republish` as `Runtime.checkGeneration` does (and
resets), or the `StateFor` and `Generational` docs say that the state plane
needs `Reset` from the connect hook. The first is consistent with the
`Runtime`; it is additive.

**Guard.** The probe flipped into an assertion.

### HQ-P2-conc-104 — low — the old runtime's Close deafens the new one

**Where:** `birth.go:157-173` (`Close` unsubscribes `BirthTopic`),
`publisher.go:327-336` (rebuild-per-connection is "the recommended
shape").

**Claim.** Transports key subscriptions by filter (go-mqtt
`publish.go:451-493`: one registration per filter; `Unsubscribe` removes
it). A consumer that follows the recommended shape builds a fresh
`Runtime` on reconnect and calls `WatchBirth` on it; retiring the old one
with the new `Close` (HQ-P1-api-09 made it unsubscribe) then removes the
fresh runtime's birth subscription. No error, no log above debug; the
birth replay silently stops. No consumer combines the two today (the four
rebuilding consumers do not call `WatchBirth`; `Close` is unreleased), so
low and prospective.

**Evidence — measured (fake keys by filter as go-mqtt does).**
`TestX3ProbeClosingTheOldRuntimeDeafensTheNewOne`:

```
no resync: the old runtime's Close unsubscribed homeassistant/status under the fresh runtime
--- FAIL
```

**Proposed fix.** Document on `Close` and on the rebuild recommendation:
close the old runtime *before* the new one watches. Or make `Close`'s
unsubscribe conditional — not possible through `Transport` alone; the doc
is the realistic fix.

**Guard.** An example/test that rebuilds in the documented order.

### HQ-P2-bound-105 — low — cancelled slot waiters park two goroutines each

**Where:** `sweep.go:522-540` (`acquireSweepSlot`).

**Claim.** Each call whose context ends while the slot is held leaves the
locking goroutine plus an unlocking goroutine parked until the slot frees,
and each then takes and drops the slot in turn. Bounded by the callers and
the window (default `DefaultSweepWindow` plus the retraction phase), and
`retainedConfigs` uses the same path, so a burst of `PublishBundle` calls
with short deadlines during a sweep grows it per call.

**Evidence — measured.** `TestX3ProbeCancelledSlotWaitersPark`:
`base=2 while slot held=202 after release=2` (100 cancelled sweeps).

**Proposed fix.** A one-slot channel semaphore
(`select { case r.slot <- struct{}{}: case <-ctx.Done(): }`) — no
goroutine at all; the lock order note `sweepMu → mu` keeps its meaning.

**Guard.** The probe asserting `during == base`.

### HQ-P2-test-106 — note — negative assertions on short wall-clock waits

**Where:** `birth_test.go:293-296` (50 ms "no second resync"),
`p0_guards_test.go:363` (20 ms "a second Shutdown would have run"),
`p0_guards_test.go:372-406` `TestSweepIgnoresLivePublishes` (the 50 live
publishes must land inside a 300 ms window; on a descheduled runner they
land after it closes and are ignored for the wrong reason).

**Claim.** None can fail falsely; each can pass without having tested
anything on a slow runner. Inferred (the bite loss cannot be shown green).

**Proposed fix.** Run the three in a `synctest` bubble: the fake delivers
synchronously, so `synctest.Wait()` after the publishes is the exact
"everything that would run has run" point, and the 300 ms window becomes
virtual (as `TestSweepTrimsTheWindowToTheBudget` already does).

**Guard.** The converted tests; the bite proof is removing the
`retained` check in `collect` (red) and a second `Shutdown` (red).

### HQ-P2-test-107 — note — the timing-dependent tests, classified

Every `time.Sleep`, `time.After`, `WithTimeout`, deadline poll and window in
the test tree (grep over `*_test.go`):

| Test(s) | Mechanism | Class |
| --- | --- | --- |
| `TestSweepKeepsWhatTheWindowSawWhenTheContextEnds`, `TestSweepTrimsTheWindowToTheBudget` (`sweep_test.go:158-220`), `snapshot_test.go:59-83`, `command_start_test.go:186`, `command_test.go:733-780` | `synctest` | deterministic |
| `TestDispatcherCooldownFoldsBirths` (`birth_test.go:347-411`) | injected `now`/`after`; 5 s poll and `time.After` only as failure timeouts | deterministic |
| every sweep with `Window: testWindow` (20 ms): `sweep_test.go:51,104,127,245,285,325,364,428,458`, `claim_scope_test.go:53,77,80,110`, `memo_epoch_test.go:138,169`, `contain_test.go:138` | the fake replays retained messages synchronously inside `Subscribe`; the window only adds time | deterministic (wall time only) |
| `birth_test.go:156,208,289`, `385,408,429,447`, `command_test.go:763,769,789,864,1154`, `conformance_invariants_test.go:471`, `instance_test.go:243,447`, `p0_guards_test.go:186`, `payload/shapes_test.go:133`, `cmd/hacheck/bound_test.go:45` | `time.After(2–10 s)` as a failure timeout on a channel the code closes | safe (red only if starved for seconds) |
| `birth_test.go:332,375,395,424`, `instance_test.go:368`, `p0_guards_test.go:361,391` | `for deadline := now+5s; !cond; Sleep(1–10 ms)` poll | safe; convertible to `synctest.Wait` |
| `state_test.go:46` (`slowTransport`, 1–2 ms sleeps) | latency > 0 and Max ≥ Median only | safe (Windows sleeps longer, never shorter) |
| `birth_test.go:295`, `p0_guards_test.go:363`, `TestSweepIgnoresLivePublishes` | short negative wait | false-green-prone (HQ-P2-test-106) |

**Evidence — measured.** `GOMAXPROCS=1 go test -p 1 -count=50 -cpu 1,2`
over `TestSweepIgnoresLivePublishes`, `TestBirthTopicIsHomeAssistantsNotThePrefix`,
`TestRestartLatchAndOnce`, `TestDispatcherCooldownFoldsBirths`,
`TestDispatcherCollapsesABurst`, `TestSweepSerialisesWindows`,
`TestRunStatsPublishes`, `TestDispatcherContainsAPanic`,
`TestSweepKeepsWhatTheWindowSawWhenTheContextEnds`,
`TestSweepTrimsTheWindowToTheBudget`: `ok … 48.454s`, 0 failures in 1 000
runs. No flaky-red test found; only the three of test-106 to convert.

### HQ-P2-doc-108 — note — the sweep slot is per runtime

**Where:** `publisher.go:348-351` (the slot's reason), `:327-336`
(rebuild-per-connection).

**Claim (inferred).** The slot exists because two windows on one filter
unsubscribe each other. With a runtime per connection, a sweep still
running on the old runtime when the new runtime sweeps (or snapshots for
`SupersedeObserved`) is not serialised. With retained replay at subscribe
the verdicts survive, so the effect is limited to a lost window and an
extra unsubscribe; worth one sentence: cancel the old runtime's sweep
(a per-connection context) before rebuilding.

## Reconnect, order and what is lost (no finding)

- **Republished after a reconnect:** nothing by the library itself. Over a
  `Generational` transport the first call after the reconnect resets the
  `Runtime` (gates open, supersede memo and snapshot dropped, epoch +1);
  the consumer's connect hook re-publishes configs (deduped no longer),
  state (only if it calls `StatePublisher.Reset`, see api-103) and
  `AnnounceOnline` (never deduped). go-mqtt replays every subscription
  (`adapter_tcp.go:1128-1186`); `Resubscribe` is only for transports that
  do not.
- **Order:** all three planes are retained; Home Assistant resubscribes and
  sends its birth on each of its reconnects (`client.py:1184-1202`) and an
  entity takes availability from the retained topic (`entity.py:779`), so
  config → state → availability order is not required. The one order that
  matters (retract the other form before the document) is kept per
  connection by the reset of the supersede memo.
- **Mid-publish:** covered by stamps and the epoch (conc-50/-51) on
  `Runtime`; not on `StatePublisher` (conc-102). **Mid-sweep:** the
  verdict is kept (test-02), retractions are best-effort and logged.
  **Mid-replay:** each failed topic is an error, its gate untouched; the
  replay stamped it, so a concurrent publish keeps its gate open.

## Life-cycle leak probe (no finding)

`TestX3ProbeLifeCyclesLeaveNoGoroutines` (50 rounds, `-race`): publish,
`WatchBirth`, five births with a 5 ms cooldown, router `Start` → deliver →
`WaitIdle` → `Stop`, a sweep, a sweep cancelled on the slot, `Close` —
`goroutines back to baseline 2`. Timers: the snapshot timer is stopped by
`defer`; the dispatcher's `time.After` is unreferenced after `Close`
(collected since Go 1.23; the module is on 1.27.4).
