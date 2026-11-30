# Phase 4, run 1, unit K — caller side and the API pass

- **Unit:** K (caller side: phase-1 units S + D with the delta; the API
  pass, carried HQ-P3-api-10), Opus, read-only on the repository.
- **HEAD:** `31ff841` (`review/p4` = origin/main after #67). Base of the
  API pass: tag `v0.41.0` (`bf80db5`).
- **Pins:** core 2026.11.3 at `SCRATCH/core/homeassistant`; go-ha-catalog
  v0.5.0 and go-mqtt v1.9.0 from the module cache; the nine consumers'
  `git archive origin/main` exports in `SCRATCH/consumers/` (all pin
  v0.41.0).
- **Read:** the common brief; `README.md` (plan), `decisions.md` (1–81),
  the phase-0..3 registers and their break ledgers; `CHANGELOG.md`
  `[Unreleased]` (557 lines, whole); the phase-3 production delta on this
  side (`git diff 34b5ee9..31ff841`: `publisher/publisher.go`, `state.go`,
  `discovery/bundle.go`, `core_values.go`, `document.go`, `inspect.go`,
  `inspect_core.go`, `context.go`, `expand.go`, `validate.go`);
  `publisher/publisher.go:300-1800` (whole runtime), `state.go:440-1216`,
  `status.go`, `nonfinite.go`, `qos.go`, `slots.go`, `peer.go`,
  `instance.go:388-420` (lift evidence only), `discovery/contain.go`,
  `inspect_core.go:1-120`, `document.go:60-110`, `:480-510`,
  `gen_fields.go:500-510`; core `components/mqtt/schemas.py:75-87`,
  `:280-310`, `helpers/device_registry.py:500-540`, `:1543-1570`.
  Not re-read line by line: `discovery/inspect.go`, `render.go`,
  `bundle.go` beyond the delta (three phases read them; their tests and
  guards were run instead, below).
- **Measured, and how** (probe copies `SCRATCH/p4/K-probe/head` and `/src`
  = `git archive HEAD`; `GOMAXPROCS=1 go test -p 1`):
  - `gorelease -base=v0.41.0` (golang.org/x/exp `d6646c5`, built from the
    module cache) → `K-probe/gorelease.txt`;
  - exported surface at HEAD by a `go/ast` walker (`K-probe/lister`) →
    `K-probe/api-head.tsv` (523 identifiers, 643 fields and interface
    methods); names compared with `SCRATCH/p4/api10-usage.tsv`;
  - the nine consumers compiled, vetted and tested against HEAD with
    `go mod edit -replace` + `go mod tidy` (`K-probe/lift.sh`, logs
    `K-probe/cons/<repo>.{vet,test}`); one control run of daikin's failing
    `cmd` test at its own pins and with go-mqtt v1.9.0 alone;
  - `make generate-check` on the HEAD copy: clean;
  - `go test ./discovery/ ./publisher/ ./payload/ ./model/ ./topic/`:
    all ok (incl. `TestValidateIsUnchanged`, `TestCoreCitationsArePinned`,
    every phase-1..3 guard on this side);
  - probes K-1 (replay re-retract), K-2 (cyclic value), K-3 (named kinds
    in `RenderRawValue`) in `K-probe/src/publisher/zz_probe_k*_test.go`.

## Part 1 — the caller side at HEAD

### The phase-3 delta on this side

- `discovery/inspect_core.go:45-50` / `core_values.go:184-203`: the four
  value rules moved into `coreValueRules`. The `qos` case now reads
  `len(entry.Allowed) > 0` with an empty body and falls through to the
  table otherwise — equivalent to the old `== 0` branch (measured: the
  golden verdicts and `value_rules_test.go` pass; `case` order before
  `entry.Type == "str"` unchanged).
- `discovery/document.go:501-507`: the document level applies `qos`,
  `encoding`, `message_expiry_interval` and not `expire_after`, as core's
  `DEVICE_DISCOVERY_SCHEMA` (`schemas.py:297-310` at 2026.11.3) and
  `SHARED_OPTIONS` (`schemas.py:75-87`) do. Holds.
- `publisher/publisher.go:637-646`, `:784-785` (decision 80): doc only;
  consistent with `Republish` bypassing the gate (`:1639-1681`).
- `retractFailed` (`publisher.go:425-428`) is a `noise` limiter
  (`peer.go`), as the CHANGELOG says.
- Pin notes on every citing file: present.

### The earlier fix waves (`f65d57d..31ff841`)

Every fixed row of S and D I could tie to code still holds: dedup gate
with stamps and epochs (`publisher.go:657-746`, conc-50/-51/-200),
retraction ordering against the sweep (`awaitRetractionLocked`,
P2-conc-100), claims with reference counts (P2-conc-101), decision 75's
identity (`formatMAC` `publisher.go:939-954` matches core's `format_mac`,
`device_registry.py:505-523`, for ASCII input), decision 72's
`BirthTopic`/`BirthPayload` defaults (`publisher.go:520-528`), decision
70's non-finite rule on all three encodings, `StatePublisher` following
`Generational` (`state.go:1002-1017`), the catalog loaded once with no
cached table handed out, `PublishBundle`'s node-id refusal (disc-51), the
frozen `Validate` (green), `generate-check` (clean). Two defects are new
on paths those waves wrote (140, 141).

### Findings

| ID | Sev | Where | Claim |
| --- | --- | --- | --- |
| HQ-P4-conc-140 | low | `publisher/publisher.go:1673-1677`, `state.go:903-910` | the replay's re-retract / re-evict is sent unstamped and can clear a newer publish of the same topic while its gate stays closed |
| HQ-P4-data-141 | low | `publisher/nonfinite.go:26-37`, `:43-50`, `:134-165`; `status.go` `marshalObservation` | a cyclic value makes the non-finite walk exponential (a hang) where `json.Marshal` returned an error; the status path names a cycle `ErrNonFiniteValue` |
| HQ-P4-data-142 | low | `publisher/state.go:1185-1215` | `RenderRawValue` publishes a named string kind JSON-quoted on a raw topic |
| HQ-P4-disc-143 | low | `publisher/publisher.go:1258-1287` | `PublishComponent` publishes node/object ids core ignores, and a `/` in the node id makes its supersede step retract another document's topic |
| HQ-P4-api-144 | low | `CHANGELOG.md` `[Unreleased]`; phase-1/2 break ledgers | behaviour breaks without a migration note, four of them hit consumer tests; the ledgers miss rows |
| HQ-P4-api-145 | low | `publisher/birth.go:41-53` | `BirthTopic(prefix)` stays the decision-72 trap; four consumers build their own birth subscription from it and there is no accessor for the topic the runtime watches |
| HQ-P4-api-146 | note | `discovery/render.go:192-200` | `discovery.Dynamic` is an exported marker nothing reads and nobody implements |
| HQ-P4-api-147 | note | lift (go-mqtt) | go-mqtt v1.9.0, forced by this module's `go.mod`, breaks the circuit-breaker tests of three bridges |
| HQ-P4-doc-148 | note | see row | doc-less exported fields outside the generated structs |
| HQ-P4-err-149 | note | `publisher/status.go` `marshalObservation` | a non-finite float in `Observation.Ext` is encoding/json's error, not `ErrNonFiniteValue` |

#### HQ-P4-conc-140 — low — replay re-retract unstamped

- **Claim.** `Runtime.Republish` reads a declared entry, stamps, sends it;
  when `settleReplay` finds the entry gone (a retraction ran beside the
  replay) it sends an empty retained message (`publisher.go:1673-1677`)
  without stamping and without checking afterwards. A `Publish` of the same
  topic that lands between `settleReplay` and that send is overwritten on
  the broker, while `declared` records it gated. The next identical
  `Publish` returns `false` and sends nothing; for a config topic the
  entity is deleted from Home Assistant until the next birth replay or a
  changed document. `StatePublisher.Republish` (`state.go:903-910`) has
  the same shape (re-evict).
- **Evidence (measured).** Probe K-1 (`zz_probe_k_test.go`): one caller
  does `Retract(t)` while the replay sends `t`, then `Publish(t, P)` just
  before the replay's re-retract. Result: `broker="" , identical publish
  sent=false` — red. Within the documented contract: one caller per topic,
  the replay is the runtime's own writer (`publisher.go:370-380`).
- **Fix.** Stamp the re-retract under `mu` before the send; after it, if
  the stamp is no longer the latest, open the gate of the entry that
  exists (`d.gated = false`), as `settleRetractionLocked` does
  (`:1088-1097`). Same in `StatePublisher`.
- **Guard.** K-1 as a standing test for both planes in
  `republish_race_test.go` ("publish beside the re-retract keeps its gate
  open").

#### HQ-P4-data-141 — low — cyclic value hangs the non-finite walk

- **Claim.** `marshalNoValue` walks the value after `json.Marshal` failed
  with an `UnsupportedValueError`, which encoding/json also returns for a
  cycle ("encountered a cycle via …"). `hasNonFinite`/`nullNonFinite`
  have a depth cap (64) but no visited set, so a map holding itself under
  two keys costs 2^64 steps. `noValueInside` (the envelope's `value`)
  calls `hasNonFinite` before any marshal. Before HQ-P2-data-59 the same
  input returned encoding/json's error. The value is the caller's (trusted,
  a programming error), so low; the consequence is a goroutine at 100 % CPU
  inside a publish instead of an error. `marshalObservation` maps every
  `UnsupportedValueError`, a cycle included, to `ErrNonFiniteValue`.
- **Evidence (measured).** Probe K-2: `m["a"], m["b"] = m, m`;
  `marshalNoValue(m)` still running after 5 s.
- **Fix.** A path set of map/slice/pointer identities in both walks (as
  encoding/json's `ptrSeen`), returning the cycle as an error; map only a
  non-finite `UnsupportedValueError` to `ErrNonFiniteValue`.
- **Guard.** K-2 as a test with a deadline on `marshalNoValue`,
  `Envelope.JSON` and `PublishStatus`.

#### HQ-P4-data-142 — low — named string kinds quoted on a raw topic

- **Claim.** `RenderRawValue` switches on concrete types; a named string
  (`type Mode string`) falls through to JSON and is published as
  `"heat"` with its quotes. Its doc says "Strings pass through unquoted …
  Anything not a Go scalar falls through to JSON"; a named string is a Go
  scalar. Home Assistant then compares `"heat"` with an option list or
  shows it quoted. Unchanged since v0.41.0; openccu-loom calls
  `RenderRawValue` (`internal/north/mqtt/bridge.go:2367`), whether with a
  named string was not measured.
- **Evidence (measured).** Probe K-3: `mode("heat")` → `"heat"`;
  `small(3)` → `3`, `flag(true)` → `true` (named ints and bools are fine
  by accident of JSON).
- **Fix.** Switch on `reflect.Kind` for string, bool, int, uint and float
  kinds. A behaviour change for named strings: `CHANGELOG.md` line.
- **Guard.** A table test over named kinds.

#### HQ-P4-disc-143 — low — `PublishComponent` without the id check

- **Claim.** `PublishBundle` refuses a node id outside core's
  `TOPIC_MATCHER` (`publisher.go:801-808`, HQ-P1-disc-51);
  `PublishComponent` checks only for empty ids and builds
  `EntityConfigTopic(prefix, platform, nodeID, objectID)`. An id with a
  space is published, declared and never read by core (the class disc-51
  closed for bundles). An id with `/` is worse: the supersede step
  retracts `BundleConfigTopic(prefix, "a/b")` = `<prefix>/device/a/b/config`,
  which `ParseConfigTopic` and core read as device `a`'s document.
  Caller-supplied ids (trusted), and no consumer calls `PublishComponent`
  (measured), so low.
- **Fix.** The same `coreID` check on both ids, wrapping
  `discovery.ErrUnpublishable`; `CHANGELOG.md` line.
- **Guard.** A test with `"a b"` and `"a/b"` node ids: refused, nothing
  published or retracted.

#### HQ-P4-api-144 — low — breaks without a migration note

See the API pass, (a). Proposed fix: a `Migration:` sentence for each row
marked "missing" there, and the missing ledger rows added to the phase-1
and phase-2 registers (or one closed ledger v0.41.0 → v0.42.0 in the
phase-4 register). Guard: the release checklist in `release-on-tag.yml`
names "every behaviour row has a migration sentence" (a reader's check;
no mechanical guard is proportionate).

#### HQ-P4-api-145 — low — `BirthTopic(prefix)` keeps the decision-72 trap

- **Claim.** Decision 72 moved `WatchBirth` to `Config.BirthTopic`
  (default `homeassistant/status` whatever the prefix) because
  `<prefix>/status` is wrong under a non-default prefix. The function
  `BirthTopic(prefix)` stays (by choice, documented), and the runtime has
  no accessor for the topic it actually watches. Four bridges build their
  own birth subscription from the function with their configured HASS base
  topic: go-keba2mqtt `coordinator.go:207`, go-mtec2mqtt
  `coordinator.go:360`, go-homeconnect2mqtt `internal/hass/discovery.go:124`,
  go-zendure2mqtt `coordinator.go:388` (measured, `origin/main`). Under a
  non-default prefix each listens where Home Assistant does not publish —
  the defect decision 72 fixed in the runtime — and the lift compiles
  without a hint.
- **Fix.** Add `Runtime.BirthTopic() string` (the resolved
  `Config.BirthTopic`); mark `BirthTopic(prefix)` `Deprecated:` pointing
  to it, so the owner rule (no deprecated identifier after a lift) moves
  the four call sites in the lift wave; or remove it now. Owner call.
- **Guard.** A test that `New(tr, Config{Prefix: "x"}).BirthTopic()` is
  `homeassistant/status`.

#### HQ-P4-api-146 — note — `discovery.Dynamic`

Nothing in the module reads `DiscoveryTriggers` (`git grep`), no consumer
implements it (openccu-loom has its own interface of the same method name
with `[]hmenum.Parameter`, `internal/payload/topology.go:135-139`). An
exported marker the library does not act on promises behaviour it lacks.
Remove before v0.42.0 (break-ledger row, no consumer affected).

#### HQ-P4-api-147 — note — go-mqtt v1.9.0 breaks three bridges' tests

Lifting go-hamqtt raises go-mqtt to v1.9.0 by MVS. `TestMQTTSessionPublishIsCircuitGated`
fails in go-daikin2mqtt, go-homeconnect2mqtt and go-zendure2mqtt ("got mqtt:
not connected, want ErrCircuitOpen"), homeconnect also
`TestHATransportKeepsTheAvailabilityMarkersOffTheBreaker`. Control
(measured): daikin's test passes at its own pins and fails with only
`go get sukramj.dev/go-mqtt@v1.9.0`. go-mqtt's phase-4 register says
v1.9.0 "forces no code change"; for these tests it does. Lift-wave item
(decision 58), reported to go-mqtt's register as a correction.

#### HQ-P4-doc-148 — note — doc-less exported fields

Outside the generated `*Fields` structs: `discovery.Origin.Name`/`URL`,
`AvailabilityEntry` (4), `Bundle.Device`/`Origin`/`Components`/`ChildOf`,
`ValidationError.NodeID`; `model.Device` (10), `Connection` (2),
`Identity` (2), `ChildDevice` (2), `Enum` (2), `Basic` (4),
`Description.StateClass`/`Unit`/`JSONAttributesTemplate`;
`publisher.StatusObject.Ext`; nine single-method interfaces whose type
carries the doc (`K-probe/api-head.tsv`, column 4). No exported type,
function, const or var is doc-less (523 measured). Optional before the tag.

#### HQ-P4-err-149 — note — `Ext` non-finite

`marshalObservation` returns `publisher: marshal status extension: json:
unsupported value: NaN` for a NaN in `Observation.Ext`, while the same in
`Value` is `ErrNonFiniteValue` (decision 70). Wrap it, or document that
the extension is the caller's JSON.

## Part 2 — API pass (carried HQ-P3-api-10; decisions 4, 57, 58, 71)

### (a) Break ledger v0.41.0 → HEAD

`gorelease -base=v0.41.0` (measured): incompatible changes are exactly
the two removals of decision 71 — package `catalog`, and
`publisher.AvailabilityConfig`, `AvailabilityPublisher`,
`ErrNoAvailabilityLayout`, `ErrStatusItemAvailability`, `NewAvailability`;
no signature changed; 36 additions (all in the phase ledgers' "Additive"
lines plus `IsCoreID`, `KindComponentID`, `KindDefaultEntityID`,
`KindViaDevice`, `DefaultBirthTopic`, `ErrNonFiniteValue`,
`ErrDeviceCollision`, `topic.SlugID`, which are additive) and package
`script/citecheck` (a `main`, installable like `script/genfields`).
Suggested version: v0.42.0. The exported names at HEAD equal the
phase-3 inventory (`api10-usage.tsv`, 0 added, 0 removed).

Behaviour breaks, each against `CHANGELOG.md` `[Unreleased]` and the
ledgers ("migration" = a sentence telling the consumer what to do):

| Change | Ledger | CHANGELOG migration | Hit in a consumer at HEAD (measured) |
| --- | --- | --- | --- |
| `catalog` removed | P1 | yes | — (no importer) |
| `AvailabilityPublisher` group removed | P1 | yes | — (no user) |
| `ParseSet` trims `{"val":…}`; blank is `ErrEmptySet` | P0 | **missing** | — |
| `Sweep` only retained deliveries | P0 | yes (test transports pass `retained`) | — |
| `ParseConfigTopic` 4-level device form | P0 | yes (`ConfigTopic.Topic`) | — |
| `topic.Safe`/`Join` | P0 | yes | — |
| tools: non-object config is a finding, exit 1 | P0 | **missing** (tools) | — |
| `MaxQueued`/`MaxQueuedBytes`, `BirthCooldown` defaults | P0 | yes (negative = none) | — |
| `RestartLatch` 30 s after start | P0 | yes (negative = none) | daikin `TestInstanceInfoAndMaintenance`, mtec `TestMaintenanceIsRoutedByTheCommandRouter` |
| `Close` cancels a birth replay | P0 | yes (wait for `OnResync`) | zendure `TestBirthMessageReplaysTheDeclaredConfigs` (relies on "Close drains it") |
| snapshot windows subscribe `<prefix>/+/+/config` + `<prefix>/+/+/+/config` (HQ-P1-peer-04) | **not in any ledger** | **missing** | daikin 1, homeconnect 5, mtec 1, unifi 7 tests: fakes match only `#` or count filters |
| `Identity.Valid`, `Slot.Key`, `topic.Default`, `NewSmartHome` names, `WatchBirth` on `BirthTopic`, `payload.For` | P1 | yes | — |
| `Close` final, `WatchBirth` after it `ErrRuntimeClosed` | P1 | **missing** | — |
| `PublishBundle` refuses a bad node id (`ErrUnpublishable`) | P1 | **missing** | — |
| non-finite: `null`/`None`/`ErrNonFiniteValue`; typed nil `ErrNilStatusValue` | P1 | **missing** | — |
| `SetValue.Number` decimals only | P1 | **missing** | — |
| `Inspect` judges more (phase-1 entry, `CHANGELOG.md` `[Unreleased]` "judges a few keys"; state class no longer strippable) | P1 | **missing** in that entry (the phase-2 entry has one) | — |
| `ParamFloat64` finite/decimal, `ParamString` plain decimal, `ParamInt32` NaN | **not in any ledger** | **missing** | — |
| `Render` drops an identifier without a value | **not in any ledger** | **missing** | — |
| `Bundle` without components encodes `{}` | **not in any ledger** | n/a (a fix: core refused `null`) | — |
| `Start` drops commands delivered during a failed `Start` (`Dropped`) | **not in P2 ledger** | **missing** | — |
| `ErrDeviceCollision` identity, `Inspect` new refusals, `StopDrain`, `ExpandBody` sharing, `StatePublisher` `Generational` | P2 | yes | — |
| handler panic recovered | P0 (as row 62) | yes | — |

Eleven rows lack a migration sentence; five changes are in no ledger.
→ HQ-P4-api-144.

### (b) Per consumer: the lift to HEAD (evidence for the lift wave)

Compile: **no break in any of the nine** (`go vet ./...` = 0, test files
included) — the two removals have no user. Tests (`go test ./...`,
`-replace` to HEAD, go-mqtt v1.9.0 and go-ha-catalog v0.5.0 by MVS):

| Consumer | Vet | Tests | What breaks, and why |
| --- | --- | --- | --- |
| go-daikin2mqtt | ok | 3 fail | circuit test (go-mqtt v1.9.0, api-147); restart within `RestartLatch` (set `RestartLatch: -1` in the test); sweep filter sequence asserted (peer-04) |
| go-ha2fabric | ok | ok | — (model only) |
| go-hamapping | ok | ok | — (model only) |
| go-homeconnect2mqtt | ok | 7 fail | 2 circuit (api-147); 5 from peer-04: the fake broker delivers retained only for `#` filters (`internal/haplane/bundle_test.go:80-90`), so `SupersedeObserved` sees nothing and retracts nothing, and two tests count subscriptions under the prefix |
| go-keba2mqtt | ok | ok | — |
| go-mtec2mqtt | ok | 2 fail | `RestartLatch`; subscription count (peer-04) |
| go-unifi2mqtt | ok | 7 fail | peer-04: tests wait for a `homeassistant/#` subscription |
| go-zendure2mqtt | ok | 2 fail | circuit (api-147); birth replay cancelled by `Close` (P0-conc-21) |
| openccu-loom | ok | (unfinished when this agent stopped; measured by the verifier, HQ-P4-api-180: 7 fail) | see `phase-4-run1-verify.md`, api-180 |

Behaviour a consumer will see in production without a test telling it:
the birth topic under a non-default prefix (api-145, four bridges); a
handler panic no longer ends the process (decision 62); the command queue
drops past 1 024 jobs / 4 MiB per worker and `Stop` stops after 5 s
(decisions 61, 74); `PublishStatus` refuses a NaN (loom's status-object
plane); `Slot.Key` spelling (anyone persisting it); the sweep's two
SUBSCRIBEs (a broker ACL granting `<prefix>/#` covers them).

### (c) Unused surface (cons = 0, 182 names in the inventory)

Decision 71 already chose "keep the remaining unused surface, each
documented with its purpose"; the pass weighs only whether a group should
not survive into v0.42.0, since a later removal is one more break.

| Group | Names | Recommendation |
| --- | --- | --- |
| Finding vocabulary | 35 `Kind*`, `Severity*`, `Scope*`, `Finding`, `Findings.DocumentErrors`, `StrippedKey` | keep: the result types of `Inspect`/`Contain`, which consumers call |
| Generated field structs | 15 `*Fields` with no user, `FieldsIndex` | keep: one generated set; a subset would be a generator rule |
| Additive review API | `InspectBody`, `InspectDocument`, `DocumentComponent(s)`, `ExpandBody`, `IsCoreID`, `IsSupportedComponent`, `SlugID`, `MaxTopicLen`, `ConfigTopic.CoreReads`, `Dropped`, the `Default*` constants, `ErrDeviceCollision`, `ErrRuntimeClosed`, `ErrNonFiniteValue` | keep: new in this cycle, used by the tools or needed to act on a new error |
| Sentinels | `ErrReadOnly`, `ErrUnknownRole`, `ErrSweepUnscoped`, `ErrNoStatusTopic`, `ErrRouterStarted`, `ErrInvalidFilter`, `ErrQoSOutOfRange`, `ErrMalformedSet`, `ErrSetConversion`, `ErrNoComponentStateTopic`, `ErrNotSmartHome`, `ErrConnectedLevel`, `ErrInvalidName` | keep: returned by exported calls; `errors.Is` needs them |
| Runtime diagnostics | `Kept`, `Latency`/`StateLatency`, `DefaultLatencyWindow`, `LegacyForms` | keep (decision 71) |
| Helpers with a documented purpose | `CommandTopics`, `BundleCommandTopics`, `BundleStateTopics`, `ValidateFilter`, `StateTopicFor`, `PublishComponentValue`, `EvictPrefix`, `SelfAvailabilityPayload`, `ParentSlot`, `WithheldTopics`, `Bundle.KeepSet`, `RenderFrame`, `Substitute`, `BindingSlot`, `StdContext.EntityStateTopic`/`AvailabilityFrom`, `PresetModeTemplates`, `ValidateIgnoring`, `Resubscribe`, `SetHandler`, `Envelope`, `TransportV311`/`SplitV311`, `model.Enrich*`/`EntitySource*` (the `catalog` migration target), `Suppressed`, `Enum.Languages`, `Ptr` | keep |
| Pulse layout | `topic.PulseKind` + 4 consts, `PulseLayout`, `PulseTopic` | keep: `Default` implements it; the smart-home convention's pulse topics |
| `model.OriginPolicy`, `OriginPolicyFunc`, `Precedence` | 3 | keep or remove: nothing in the module applies a policy; a utility only. Weak keep |
| `discovery.Dynamic` | 1 | **remove** (api-146) |

### (d) Before tagging v0.42.0

1. HQ-P4-api-144: the eleven migration sentences and the closed ledger.
2. HQ-P4-api-145: `Runtime.BirthTopic()` and `Deprecated:` on
   `BirthTopic(prefix)` (or its removal) — owner call.
3. HQ-P4-api-146: remove `discovery.Dynamic`.
4. Optional: HQ-P4-doc-148 field docs.

No `Deprecated:` marker exists in the module (measured); no inconsistent
name found beyond `BirthTopic` (a function and a `Config` field of one
name with different answers); no exported type leaks internal state (the
cached catalog tables are never returned; `FieldsIndex` is a mutable
exported map, but `discovery` itself does not read it — tests only).

## Summary

| Severity | Count |
| --- | --- |
| high | 0 |
| medium | 0 |
| low | 6 (conc-140, data-141, data-142, disc-143, api-144, api-145) |
| note | 4 (api-146, api-147, doc-148, err-149) |
| held | 0 |

Carried items:

- **HQ-P3-api-10:** done — the API pass above; inventory re-measured at
  HEAD (names unchanged); recommendation: tag v0.42.0 after api-144,
  api-145 and api-146 (and the lows 140–143) land; no further removal.
