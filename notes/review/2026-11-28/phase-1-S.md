# Phase 1 S — the outbound runtime

Reviewer S, Opus, 2026-11-30, read-only on the worktree.

| Item | Value |
| --- | --- |
| Unit | `publisher/` outbound: hash-dedup, retract-then-publish, `Generational`, `Contain` on the publish path, locks across the publisher types, the consumers' call sites as the API's measure |
| HEAD | `ed20579` (`review/p1`, origin/main after phase 0, #64) |
| Read whole | `publisher/publisher.go` (1 200), `publisher/state.go` (1 033), `publisher/availability.go` (753), `publisher/status.go` (214), `publisher/qos.go` (178) — 3 378 lines |
| Read for context | `publisher/sweep.go:246-513` (`Sweep`, `claims`, `snapshot`, slot), `publisher/birth.go:60-260` (`Will`, `SetConnected`, `announce`, `WatchBirth`), `publisher/fake_test.go` whole; the test names of the unit's tests and the helpers of `publisher_test.go`, `connection_memo_test.go`, `contain_test.go`, `supersede_observed_test.go`; `discovery/context.go:275-375` (availability resolution), `discovery/validate.go:138-140`, `discovery/render.go:138`, `:172-177` |
| References | Home Assistant core 2026.11.3 at the scratchpad pin: `components/mqtt/entity.py:786-789`, `:1356-1390`, `:1403-1414`; `components/mqtt/discovery.py:75-78`, `:604-611`; `components/mqtt/sensor.py:290-345`; `components/sensor/entity.py:652-680`. go-mqtt v1.9.0 `publish.go:88`. Nine consumer exports (`git archive origin/main`) |
| Probes | `$SP/p1/S-probe` (archive of HEAD), `publisher/s_probe_test.go` (13 tests, the fake transport and three wrappers); run `GOMAXPROCS=1 go test -p 1 -count=1 -run TestSProbe -v ./publisher/` — all pass, the measurements are their log lines |

Every claim is **measured** (probe at HEAD) or **inferred** (reading).
Status is `open` unless the row says otherwise; one row is held
(`held/phase-1-S-held.md`).

## Summary

| ID | Severity | Status | One line |
| --- | --- | --- | --- |
| HQ-P1-conc-50 | medium | open | Every `Republish` (state, availability, runtime) overwrites a newer concurrent write with its stale snapshot, and the dedup cache then suppresses the newer value: Home Assistant shows the old value until the next change |
| HQ-P1-conc-51 | low | open | A call in flight across a `Generational` reset records its memo after the reset, so the new connection inherits a "retracted" that the dying one never applied |
| HQ-P1-conc-52 | low | open | `superseded` is never cleared when the topic is published again: bundle → component → bundle on one connection skips the retraction and Home Assistant refuses the document |
| HQ-P1-err-50 | low | open | `PublishBundle` replaces the kept (withheld) topics before the publish succeeds; a failed publish lets the sweep delete a component the retained document still withholds |
| HQ-P1-disc-50 | low | open | The kept topics of a document survive its retraction: a removed device's withheld per-entity configs are spared by every sweep for the life of the process |
| HQ-P1-disc-51 | low | open | Without `Config.Contain`, `PublishBundle` publishes a document under a node id Home Assistant cannot read (`<prefix>/device//config`) and reports success |
| HQ-P1-data-50 | low | open | A non-finite float fails the envelope and status encodings (the old value stays retained) and goes out as `NaN`/`+Inf` raw, which Home Assistant's numeric sensor rejects per message |
| HQ-P1-peer-50 (held) | low | open | (held) |
| HQ-P1-conc-53 | note | open | `Runtime` and `AvailabilityPublisher` do not state the one-writer-per-topic contract `StatePublisher` states; measured: an ack-order inversion leaves the cache disagreeing with the broker |
| HQ-P1-err-51 | note | open | An empty topic: `Runtime.Retract` and `AvailabilityPublisher.Retract` hand it to the transport, `StatePublisher.Evict` skips it silently |
| HQ-P1-err-52 | note | open | A `SupersedeObserved` snapshot that fails (not cancelled) is retried, with a warning, on every following `PublishBundle` of the connection |
| HQ-P1-err-53 | note | open | `Republish` does not close the gate it replayed through: after `Reset` + `Republish` the next identical publish goes out once more, on all three planes |
| HQ-P1-data-51 | note | open | A typed nil `Observation.Value` passes the nil check and publishes `{"val":null}` |
| HQ-P1-bound-50 | note | open | `claimed` is grow-only by design and `announced` keeps an entry per published topic after success; both scale with every config topic ever written |
| HQ-P1-api-50 | note | open (owner) | Large exported surface no consumer uses: `AvailabilityPublisher` (whole type), `Generational`, `EvictPrefix`, `PublishComponentValue`, `StateTopicFor`, `Runtime.PublishComponent`, `WithheldTopics`, `Kept`, `Claimed`, `Latency`, `Pulse`, … |
| HQ-P1-api-51 | note | consumer | go-homeconnect2mqtt and openccu-loom hand-write `QoSFromWire` |
| HQ-P1-doc-50 | note | open | `StateFor` inherits the runtime's QoS and then warns "StateConfig.QoS is stated" although the caller stated nothing |
| HQ-P1-doc-51 | note | open | `AvailabilityPublisher.Online` answers `false, true` for every `Self` topic (payload `true` or an envelope) |
| HQ-P1-cite-50 | note | open (phase 3 cite) | `publisher.go:204-205` cites `entity.py:1153-1187`; at 2026.11.3 the topic check is `entity.py:1356-1390` |

Counts: high 0, medium 1, low 7 (one held), note 11.

What was checked and found sound: the lock order `sweepMu → mu`
(`publisher.go:326-336`) holds on every path read; `mu` (Runtime),
`mu`/`latMu` (StatePublisher) and `mu` (AvailabilityPublisher) are never
held across a transport call, a consumer callback (`OnContained`
`publisher.go:672-674`, `live` in `availability.go:727-729`, `OnResync`
`birth.go:244-246`) or a log call; no lock of one type is taken under a lock
of another. The three dedup gates record only what the transport accepted
and never delete on failure (`publisher.go:565-582`, `state.go:439-458`,
`availability.go:470-497`). Retract-then-publish order holds
(`publisher.go:663-666`, `:792-795`). `QoS` resolution panics at
construction for any non-level (`qos.go:119-127`). Home Assistant reads
the availability tokens and `true`/`false` after `| lower` as the
declaring side writes them (`discovery/context.go:340-375`,
`discovery/render.go:172-177`; core `entity.py:786-789`), and ignores an
unchanged config on a replay (`entity.py:1403-1414`), so `Republish` on
birth costs no entity churn.

## Findings

### HQ-P1-conc-50 — medium — Republish replays stale bytes over a concurrent write

- **Where:** `state.go:772-801`, `availability.go:607-639`,
  `publisher.go:1080-1109`.
- **Claim:** Each `Republish` takes a snapshot of its cache under the lock,
  releases it, and then sends every topic from that snapshot. A write of the
  same topic that completes between the snapshot and the replay's send of
  that topic updates the cache to the new bytes; the replay then writes the
  old bytes to the broker. The broker holds the old value, the cache the new
  one, and the next publish of the new value is suppressed by the gate. Home
  Assistant shows the old state (or the old availability, or the old config)
  until the value changes again — for a contact or an availability marker,
  until the next transition. The state doc puts the one-writer rule on the
  caller (`state.go:258-264`), but here the library's own replay is the
  second writer, and every consumer calls it on reconnect while its device
  loops keep publishing.
- **Reference:** the replay order is the transport's apply order; the fake
  applies in call order (`fake_test.go:58-87`), as a broker does per
  connection.
- **Measured** (`TestSProbeRepublishRace`, a transport hook that lets the
  newer write complete when the replay reaches the topic):
  `state: broker=21.5; publish(new) again sent=false`,
  `availability: broker=online; publish(new) again sent=false` (the device
  went offline during the replay), `runtime: broker={"v":1}; publish(new)
  again sent=false`. That consumers replay concurrently with live publishes
  is **inferred** from their reconnect paths (below).
- **Consumers exposed:** `StatePublisher.Republish` on (re)connect —
  go-daikin2mqtt `internal/coordinator/coordinator.go:342`, go-keba2mqtt
  `internal/coordinator/coordinator.go:607`, go-mtec2mqtt
  `internal/coordinator/coordinator.go:1309`, go-zendure2mqtt
  `internal/coordinator/coordinator.go:489`, go-unifi2mqtt
  `internal/coordinator/publish.go:360`, go-homeconnect2mqtt
  `internal/haplane/plane.go:437`; `Runtime.Republish` on birth through
  `WatchBirth` — go-zendure2mqtt `coordinator.go:444`, openccu-loom
  `internal/north/mqtt/birth_sync.go:84` and `bridge.go:829`.
  `AvailabilityPublisher` has no consumer (HQ-P1-api-50). No consumer
  changes with the fix.
- **Fix:** in each `Republish`, after a successful send, take the lock and
  compare the entry's current payload with the bytes sent: if they differ, a
  concurrent write landed and the replay may have overtaken it — clear
  `gated` on the entry (the next publish of the current value goes out), or
  re-send the current payload once. Read the entry under the lock just
  before each send as well, which shrinks the window to one transport call.
  The same step re-closes the gate when they are equal (HQ-P1-err-53).
- **Red test:** the probe's shape per plane, asserting that after the race
  either the broker holds the new value or the next `Publish(new)` returns
  `true`.
- **Standing guard for the class** ("a replay must never leave a cache that
  claims bytes the broker does not hold"): one table test over the three
  `Republish` implementations with the hook transport, in `make check`.

### HQ-P1-conc-51 — low — a reset overtaken by a call of the old connection

- **Where:** `publisher.go:1032-1066` (reset), `:808-840` (supersede
  records `superseded[t]` after the transport call), `:570-582` (Publish
  records `gated: true`).
- **Claim:** `checkGeneration` runs once at the head of a call. When another
  goroutine's call sees the new generation and resets while this call's
  retraction is in flight on the dying connection, this call records
  `superseded[t] = true` (and a gated `declared`) after the reset; the
  generation then matches, so no later call resets again. The new
  connection skips a retraction the broker never applied — the go-mtec2mqtt
  F1 defect `Generational` exists to close (`publisher.go:299-306`),
  reintroduced by concurrency. `retainedConfigs` already guards its own
  write with `epoch` (`publisher.go:910-916`); the other memo writes do not.
- **Measured** (`TestSProbeGenerationRace`, a transport whose first legacy
  retraction bumps the generation, lets a second call reset, and is not
  applied): `gen=2 superseded[legacy]=true legacy held=true`; the next
  bundle on generation 2 sends `[valve retraction, document]` and leaves
  `legacy held=true` — Home Assistant refuses the document.
- **Exposure:** no consumer implements `Generational` (0 of 9; they rebuild
  the runtime per connection or call `Reset`, HQ-P1-api-50), hence low.
- **Fix:** read `epoch` with the generation check (return it from
  `checkGeneration`) and record `superseded`, `declared`/`gated` and
  `claimed` only while `r.epoch` still equals it; a stale call's result is
  then dropped, and the new connection redoes the step.
- **Red test:** the probe, asserting the second bundle retracts the legacy
  topic. **Guard:** that test, plus the class rule in the `Runtime` locking
  note ("a memo write carries the epoch it was decided in").

### HQ-P1-conc-52 — low — the supersede memo outlives a republish of its topic

- **Where:** `publisher.go:808-840`, `:526-584`.
- **Claim:** `superseded[t]` is set when `t` is retracted for the other form
  and only cleared by a reset. Publishing `t` later (a per-entity config
  through `PublishComponent`, or the document after a `PublishComponent`
  retracted it) does not clear it, so the next opposite-form publish skips
  the retraction of a topic that is retained again.
- **Measured** (`TestSProbeFlipFlop`): after bundle → component, the second
  bundle publishes `[homeassistant/device/ccu_abc/config]` only, with
  `doc held=true ent held=true`; a following `PublishComponent` of another
  entity sends only the per-entity config with the document still held.
  Home Assistant refuses both (`entity.py:1356-1390`).
- **Exposure:** `Runtime.PublishComponent` has no consumer (openccu-loom
  explains why, `internal/north/mqtt/discovery_bundle_route.go:174-183`),
  and the mode is decided at boot in every consumer read, hence low.
- **Fix:** a successful non-retraction `Publish` of `t` deletes
  `superseded[t]`. **Red test:** the probe asserting the retraction precedes
  the second document. **Guard:** that test.

### HQ-P1-err-50 — low — kept topics replaced before the publish succeeds

- **Where:** `publisher.go:650-651` (`r.keep` before the dedup check, the
  supersede step and the publish), `:694-711`.
- **Claim:** A failed supersede or document publish leaves the broker on the
  previous document while `kept` already describes the new one. If the new
  document includes a component the old one withheld, that component's
  per-entity config — the only thing describing the entity on the broker —
  loses its exclusion, and a `Sweep` before the next successful publish
  retracts it, deleting the entity with its registry entry (the case
  `WithheldTopics` exists for, `publisher.go:726-736`).
- **Measured** (`TestSProbeKeptBeforePublish`): `kept after b1:
  [homeassistant/number/ccu_abc/valve/config]`; the next bundle fails at the
  document (`broker down`) and `kept after failed b2: []` while the broker
  still holds the document without `valve`.
- **Consumers with `Contain`:** go-daikin2mqtt
  `internal/coordinator/plane.go:111`, go-keba2mqtt
  `internal/coordinator/coordinator.go:122`, go-mtec2mqtt
  `internal/coordinator/coordinator.go:209`, openccu-loom
  `internal/north/mqtt/discovery_runtime.go:87`. Trigger: a publish failure
  followed by a sweep before the retry — narrow, hence low.
- **Fix:** apply `keep` after the document publish succeeds (and on the
  dedup hit); on failure keep the union of the old and new sets. **Red
  test:** the probe plus a `Sweep` asserting the old per-entity config
  survives. **Guard:** that test.

### HQ-P1-disc-50 — low — kept topics survive the retraction of their document

- **Where:** `publisher.go:933-951` (`Retract` drops `declared`/`announced`
  only), `:526-584` (an empty `Publish`), `sweep.go:347-371`; `kept` is
  only rewritten by `keep` from `PublishBundle`.
- **Claim:** A consumer removing a device retracts its document; the
  per-entity configs of the components containment had withheld stay in
  `keptCount`, so `claims` keeps every sweep off them
  (`sweep.go:410-415`) for the life of the process. Home Assistant keeps
  the per-entity entities as phantoms of a removed device.
- **Measured** (`TestSProbeKeptAfterRetract`): after `Retract` of the
  document, `kept` still lists the valve topic, and a sweep owning
  everything retracts nothing (`valve still held=true`).
- **Fix:** every retraction of a bundle topic (`Retract`, an empty
  `Publish`, the sweep's retraction) calls `keep(topic, nil)`. **Red
  test:** the probe asserting the sweep clears the valve config. **Guard:**
  that test.

### HQ-P1-disc-51 — low — an unreadable node id published without Contain

- **Where:** `publisher.go:632-667`; contrast `:772-777`
  (`PublishComponent` refuses an empty node id) and
  `discovery/validate.go:138-140` (the rule `Contain` applies).
- **Claim:** Without `Config.Contain`, `PublishBundle` publishes any node id.
  An empty one yields `homeassistant/device//config`; one outside
  `[a-zA-Z0-9_-]` likewise misses core's `TOPIC_MATCHER`
  (`discovery.py:75-78`), and Home Assistant logs "illegal discovery topic"
  and ignores it (`discovery.py:604-611`). The runtime records it as
  declared and returns `sent=true`, and no supersede retraction is sent.
- **Measured** (`TestSProbeEmptyNodeID`): plain `sent=true err=<nil>
  publishes=["homeassistant/device//config"]`; with `Contain` it is refused
  (`node id is empty`).
- **Consumers that call `PublishBundle` without `Contain`:**
  go-homeconnect2mqtt (`internal/haplane/plane.go:194-215`) and
  go-zendure2mqtt (`cmd/zendure2mqtt/main.go:120`); their node ids are
  slugs, so no change is expected (inferred).
- **Fix:** refuse a node id that is not a legal topic segment in
  `PublishBundle` always, matching `discovery.ErrUnpublishable`. It changes
  only documents Home Assistant ignores today; one `CHANGELOG.md` line.
  **Red test:** the probe asserting an error and no publish. **Guard:** that
  test.

### HQ-P1-data-50 — low — non-finite floats

- **Where:** `state.go:976-984`, `:1001-1033`; `status.go:195-207`.
- **Claim:** Device data is trusted but not always finite (a Modbus float
  register reads `0x7FC00000` as NaN). The envelope and status encodings
  return a marshal error, so the entity keeps its previous retained value
  with nothing in Home Assistant saying so; the raw encoding publishes
  `NaN`/`+Inf`, which Home Assistant's numeric sensor parses with `float()`
  and rejects with a `ValueError` per message (`sensor/entity.py:652-680`).
  Three encodings, three behaviours.
- **Measured** (`TestSProbeNaN`): envelope `json: unsupported value: NaN`,
  broker empty; raw `err=<nil> broker="NaN"` and `"+Inf"`; status object
  `marshal status value: json: unsupported value: NaN`.
- **Fix (owner decision, behaviour change):** render a non-finite float as
  "no value" in every encoding — `null` in the envelope (the value template
  renders the empty state), `None` raw (core's `PAYLOAD_NONE`,
  `mqtt/sensor.py:320-322`, sets the state unknown), refused as
  `ErrNilStatusValue`-like in the status object — or a sentinel
  `ErrNonFiniteValue` from all three. **Red test:** NaN and ±Inf per
  encoding. **Guard:** that table.

### HQ-P1-conc-53 — note — the one-writer contract is stated on one plane only

- **Where:** `state.go:258-264` states it; `publisher.go:286-337` and
  `availability.go:101-136` do not.
- **Claim / measured** (`TestSProbeRuntimeConcurrentPublish`, a transport
  that applies `P1` and delays its acknowledgement while `P2` completes):
  `broker=P2 declared=P1; publish(P1) sent=false broker after=P2`. The
  gates of `Runtime` and `AvailabilityPublisher` have the same property
  without saying so.
- **Fix:** the sentence of `state.go:258-264` on both types (and the
  library's own replay fixed by HQ-P1-conc-50). Doc only.

### HQ-P1-err-51 — note — an empty topic on the retract paths

- **Where:** `publisher.go:933-951`, `availability.go:663-684` (no check);
  `state.go:637-639` (skipped).
- **Measured** (`TestSProbeEmptyRetract`): two transport publishes to `""`
  from `Runtime.Retract` and `AvailabilityPublisher.Retract`, none from
  `Evict`. go-mqtt refuses the empty topic name (`publish.go:88`), so the
  first two return an error, the third nothing.
- **Fix:** one rule for the three (skip as `Evict` does, or an error from
  all three).

### HQ-P1-err-52 — note — a failed supersede snapshot is retried per bundle

- **Where:** `publisher.go:896-905`.
- **Claim (inferred):** A snapshot that fails without cancellation (a broker
  ACL refusing `<prefix>/#`, a SUBACK failure) falls back to the blind round
  and stores nothing, so every following `PublishBundle` with pending topics
  on the same connection subscribes again and logs
  `publisher.supersede.snapshot_failed` again.
- **Consumers with `SupersedeObserved`:** go-homeconnect2mqtt
  `internal/haplane/plane.go:205`, go-keba2mqtt
  `internal/coordinator/coordinator.go:120`, go-mtec2mqtt
  `internal/coordinator/coordinator.go:204`.
- **Fix:** remember the failure for the connection (the blind round until
  the next reset) and warn once.

### HQ-P1-err-53 — note — Republish leaves the gate open

- **Where:** `publisher.go:1095-1108`, `state.go:783-800`,
  `availability.go:621-638`.
- **Measured** (`TestSProbeRepublishLeavesGateOpen`): after `Reset` and
  `Republish`, an identical `Publish` returns `sent=true` (3 broker writes)
  on the runtime and the state plane.
- **Fix:** with HQ-P1-conc-50's post-send step, set `gated` when the entry
  still holds the bytes sent.

### HQ-P1-data-51 — note — a typed nil status value

- **Where:** `status.go:120-122`.
- **Measured** (`TestSProbeTypedNilStatus`): `Observation{Value: (*int)(nil)}`
  gives `err=<nil>` and `{"val":null,…}`, the payload `ErrNilStatusValue`
  exists to refuse (`status.go:16-20`).
- **Fix:** refuse when the marshalled value is `null`.

### HQ-P1-bound-50 — note — memos that only grow

- **Where:** `publisher.go:373-377` (`claimed`, grow-only by design),
  `:546-550` with `:570-582` (`announced` set before a publish and only
  deleted on failure or retraction; after success `declared` already covers
  it in `claims`, `sweep.go:410-415`), `:362-364` (`superseded`, per
  connection).
- **Claim (inferred):** memory scales with every config topic ever written;
  a consumer whose entities churn (per-client trackers) grows it over its
  uptime. Every consumer read has a stable fleet today.
- **Fix:** delete `announced[t]` after a successful publish; document the
  bound of `claimed` beside `Claimed`.

### HQ-P1-api-50 — note — exported surface without a consumer

Measured by `grep` over the nine exports (production and tests; method
calls by `.Name(` and qualified identifiers):

| Identifier | Consumer use |
| --- | --- |
| `AvailabilityPublisher`, `NewAvailability`, `AvailabilityConfig` and every method (`Device`, `Parent`, `ParentTopic`, `Self`, `Publish`, `Online`, `Topics`, `Forget`, `Reset`, `Republish`, `Retract`, `RetractDevice`, `Sweep`, `Bridge`, `DeviceTopic`); `DeviceSlot`, `ParentSlot`, `SelfAvailabilityPayload`, `ErrNoAvailabilityLayout` | none; go-unifi2mqtt names the type and `ErrStatusItemAvailability` in a comment only (`internal/coordinator/plane.go:46-50`); openccu-loom writes availability through a `StatePublisher` (`internal/north/mqtt/availability_runtime.go:44`, `:70`) |
| `Generational` | none implement `ConnectionGeneration` |
| `StatePublisher.EvictPrefix`, `PublishComponentValue`, `Pulse`, `Latency`, `StateLatency`, `StateTopicFor`, `ErrNoComponentStateTopic`, `Envelope` | none (`ComponentStateTopic` in two consumer tests only: go-mtec2mqtt `internal/hass/hamqtt_test.go`, go-zendure2mqtt `internal/coordinator/state_plane_test.go`) |
| `Runtime.PublishComponent`, `WithheldTopics`, `Kept`, `Claimed`, `Config.BirthCooldown`, `DefaultSweepWindow`, `DefaultBirthCooldown`, `DefaultLatencyWindow`, `ErrNoStatusTopic`, `ErrQoSOutOfRange` | none |

A removal breaks no consumer (cost: zero consumers change). It is an owner
decision (decision 4 allows breaks; decision 57 makes the end v0.42.0):
keep the surface with its doc naming "no consumer yet", or remove the
unused types before the tag. Recommendation: keep `Generational`,
`Kept`/`Claimed`/`WithheldTopics` (diagnostics of behaviour the runtime
performs anyway) and the sentinels; decide on `AvailabilityPublisher`
(753 lines, zero consumers, two findings above touch it) and the
`StatePublisher` conveniences as one question.

### HQ-P1-api-51 — note — consumer: hand-written QoSFromWire (lift wave)

go-homeconnect2mqtt `internal/haplane/qos.go:35-46` and openccu-loom
`internal/north/mqtt/state_runtime.go:44-55` map 0/1/2 by hand to the
`QoS` constants; both are correct today. Lift-wave item: replace with
`publisher.QoSFromWire` (decision 58). go-homeconnect2mqtt also re-derives
`resolveQoS` (`internal/haplane/plane.go:171-178`).

### HQ-P1-doc-50 — note — StateFor warns about a QoS nobody stated

- **Where:** `state.go:368-379` copies the runtime's QoS into `cfg.QoS`,
  then `state.go:325-344` warns `publisher.state.pulse_qos_unstated`
  ("StateConfig.QoS is stated").
- **Measured** (`TestSProbeStateForWarns`): `Config{QoS: QoSAtLeastOnce}`
  plus `StateFor(r, StateConfig{})` logs the warning.
- **Fix:** decide the warning on the caller's `cfg` in `StateFor` (pass a
  flag), or name the inheritance in the message.

### HQ-P1-doc-51 — note — Online on a Self topic

- **Where:** `availability.go:507-515`, `:421-438`.
- **Claim (inferred):** `Online` compares with `online`; a `Self` topic
  carries `true`/`false` or an envelope, so it reports `false, true`
  whatever was published. **Fix:** document that `Online` answers for
  device-token topics only, or compare against the payload's own token.

### HQ-P1-cite-50 — note — a moved core line

`publisher.go:204-205` cites `components/mqtt/entity.py:1153-1187` for
"Home Assistant checks the discovery topic before it looks at the
payload". At 2026.11.3 that check is `entity.py:1356-1390` (the entity
update path; the device-update path has its own at `:1067-1102`). For
phase 3 cite (decision 59).

## Consumer call sites

Seven of the nine import `publisher` in production (go-ha2fabric and
go-hamapping do not): go-daikin2mqtt 9 files, go-homeconnect2mqtt 10,
go-keba2mqtt 5, go-mtec2mqtt 5, go-unifi2mqtt 7, go-zendure2mqtt 5,
openccu-loom 12.

- **Runtime life cycle.** Four rebuild the runtime per connection, the
  shape the doc recommends (`publisher.go:310-314`): go-daikin2mqtt
  (`cmd/daikin2mqtt/main.go:134`, `internal/coordinator/coordinator.go:235`),
  go-keba2mqtt (`cmd/keba2mqtt/main.go:145`), go-mtec2mqtt
  (`cmd/mtec2mqtt/main.go:201`), go-homeconnect2mqtt
  (`internal/haplane/plane.go:194`). go-zendure2mqtt calls `Reset` on
  connect because it needs `Declared` across connections
  (`internal/coordinator/coordinator.go:473-482`); openccu-loom resets all
  its gates together (`internal/north/mqtt/state_runtime.go:151-161`).
  None implements `Generational`.
- **Publishing.** `PublishBundle` in six (daikin, homeconnect, keba, mtec,
  zendure, loom); per-entity `Runtime.Publish` in loom
  (`internal/north/mqtt/bridge.go:2270`) and homeconnect
  (`internal/haplane/plane.go:313`); `PublishComponent` in none.
  `Contain` in daikin, keba, mtec, loom (loom with `OnContained`);
  `SupersedeObserved` in homeconnect, keba, mtec; `LegacyEntityTopics`
  in daikin, homeconnect, unifi, zendure; `SupersededTopics` called
  directly by daikin (`internal/coordinator/bundle.go`) and unifi.
- **Birth.** `WatchBirth` in zendure (`coordinator.go:444`) and loom
  (`internal/north/mqtt/birth_sync.go:84`); loom's `OnResync`.
- **State plane.** `NewStatePublisher` in daikin, homeconnect, unifi,
  zendure, loom; `StateFor` in keba, mtec and loom. Most publish status
  objects (`PublishStatus` in all seven; `PulseStatus` in unifi);
  `PublishValue`, `Envelope`, `Pulse`, `EvictPrefix` unused; loom uses
  `RenderRawValue` (`internal/north/mqtt/bridge.go`) and `StatusObject`.
  `Republish` on reconnect in six (HQ-P1-conc-50); `Evict` in daikin,
  homeconnect, unifi, zendure, loom; `Forget` in unifi and zendure.
  `CommandFilters` set in all seven; `PulseQoS` stated in all seven.
- **QoS.** Discovery at `QoSAtMostOnce` in daikin, keba, mtec, zendure
  (`DiscoveryQoS` constants), which is the QoS 0 case the `Runtime`
  contract is written for (`publisher.go:290-306`) and why rebuilding or
  resetting per connection is load-bearing in each; `QoSFromWire` in none
  (HQ-P1-api-51).
- **Availability.** No consumer constructs an `AvailabilityPublisher`
  (HQ-P1-api-50); the SmartHome-layout consumers cannot by design
  (`ErrStatusItemAvailability`), loom writes its availability items
  through a second `StatePublisher`.

Breaks proposed here and their cost: HQ-P1-disc-51 (refuse an illegal node
id) changes no consumer; HQ-P1-data-50 changes published bytes only for
non-finite values; HQ-P1-api-50 removals, if taken, change no consumer.
