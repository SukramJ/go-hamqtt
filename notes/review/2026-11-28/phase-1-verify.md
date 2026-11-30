# Phase 1 — verification

Verifier (Opus), read-only on the worktree except this file, 2026-11-30.
Held (git-excluded, `held/`): it discusses held rows (tool-150, bound-107,
bound-03, peer-50). Code HEAD `ed20579` (`review/p1`; `39c430a` on top adds
only the reports). Go 1.27.4. Home Assistant core 2026.11.3 at
`$SP/core/homeassistant` — **read, not run** (no Python env with `probatio`);
every statement about what core does is "inferred (read)". go-mqtt v1.9.0 and
go-ha-catalog v0.5.0 read in the module cache. Consumers as exports in
`$SP/consumers/<repo>` (call sites as evidence, decision 58).

`$SP` = `/tmp/claude-1000/-home-markus-Dokumente-GitHub/e6ee4aa4-9f29-423c-8c06-6be009386c41/scratchpad`.

## Probe table

All runs pinned `GOMAXPROCS=2 go test -p 2 -count=1 -run '<…>' -v`.

| Dir | Test | Result (measured) |
| --- | --- | --- |
| `$SP/p1/S-probe` | `TestSProbeRepublishRace` | reproduced: state `broker=21.5`, availability `broker=online`, runtime `broker={"v":1}`; each `publish(new) again sent=false` |
| `$SP/p1/S-probe` | `TestSProbeObservedCountsLive` | reproduced: `observed map size=20001`, the never-retained per-entity topic retracted |
| `$SP/p1/S-probe` | `TestSProbeFlipFlop`, `TestSProbeEmptyNodeID`, `TestSProbeNaN` | reproduced as reported (conc-52, disc-51, data-50) |
| `$SP/p1/M-probe` | `TestMProbeQuadratic` | reproduced: N=K 250/500/1000/2000 → 0.23 s/29 MB, 0.72 s/118 MB, 2.26 s/460 MB, 9.6 s/1 852 MB (×4 per doubling); ESPHome capture `no-availability`, Tasmota `~` capture `dead-availability`+`dead-state`, exit 1 |
| `$SP/p1/D-probe` | `TestDProbe{Abbreviations,ConfigurationURL,ComponentValidators,StripStateClass,ChildNoID,NilComponents,ValidateBodyAmplification}` | reproduced as reported; amplification `input=8388583 issues=845848 error-string=85360729 alloc=183 MiB 2.05 s` |
| `$SP/p1/D-probe` | `catalog` `TestDProbeOverlayAliasing`, `TestDProbeSuppressLeak` | reproduced (data-116 `shared=true`; doc-117 `"hamqtt:suppress"` blocks `Validate`) |
| `$SP/p1/V-probe` (new) | `publisher/v_probe_test.go` `TestVProbeReplayResurrectsRetracted` | runtime: `Retract` during `Republish` → `broker={"v":1} declared=false`; state: `Evict` during `Republish` → `broker="21.5" indexed=false` (new row conc-200) |
| `$SP/p1/V-probe` (new) | `internal/dump/v_probe_test.go` `TestVProbeNullString` | `Object("null")`, `Object(" null ")`, `Object("  ")` → `nil, nil` with `IsEmpty=false` (new row tool-201) |

Stand-ins checked against go-mqtt v1.9.0's real code (C's "measured (model)"):
`publish.go:450-491` — `Unsubscribe` returns `ctx.Err()` and changes nothing
for a ctx already done (`:470-472`), removes the local registration on any
non-`ReasonError` failure after the request (`:487-490`); `pump.go:906-923` —
an identifier-less PUBLISH goes to every unstamped subscription whose filter
matches; `publish.go:444-446` — `restoreSubscription` on any SUBSCRIBE error;
`protocol/subscribe.go:99-102` — No Local on a `$share/` filter refused by the
encoder. The C stand-ins model exactly these lines. The adapter subscribes
unstamped (`publisher/gomqtt/gomqtt.go:126-131`).

## Highs and mediums

### HQ-P1-conc-50 (S) — confirmed, medium

Re-read `state.go:772-801`, `availability.go:607-639`, `publisher.go:1080-1109`:
each snapshot is taken under the lock, released, and replayed blind; the gates
record on success only (`state.go:428-458`). Re-measured (table). Reach: six
consumers call `StatePublisher.Republish` on (re)connect (re-read daikin
`coordinator.go:340-345`, zendure `coordinator.go:480-492`) while device loops
run (inferred); `Runtime.Republish` on birth in zendure and loom; the
availability plane has no consumer. Medium holds: a stale value retained with
the gate closed lasts until the value changes.

**The proposed fix is incomplete** (inferred, by reading the gate). The
post-send compare catches a live write that *completed* before the replay's
send, not one *in flight*: a live `Publish` that read the gate, started its
transport call, and records after the replay's post-send check — with its
PUBLISH on the wire before the replay's — leaves broker=old, cache=new,
gate closed, the same end state. Complete fix: a per-entry write counter
bumped under the lock when a live write *starts* (before its send); the
replay reads it with the snapshot (or just before each send) and, after its
send, if the counter moved, leaves the entry **ungated** (so the next publish
of the current value goes out) or re-sends the current payload once; equal →
re-gate (closes err-53). It must also handle an entry that **disappeared**
during the replay (new row conc-200): re-send the retraction. Guard as S
proposes, plus the in-flight and the retract case in the table.

### HQ-P1-tool-150 (M, held) — confirmed, re-graded high → medium

Re-read `cmd/hadoctor/main.go:166-182`, `:197-230` (`read` recomputes
`availabilityTopics(frame)` per component), `:238-260` (one diagnosis per
entity per dead topic). Re-measured O(N·K) (table). Re-graded to medium: the
blast radius is a diagnostic CLI on the operator's machine run over a capture
(threat-model surface 7), not the runtime, Home Assistant or a consumer; the
operator can interrupt it, nothing persists. For scale, the runtime's
unbounded command queue was medium in phase 0 (HQ-P0-bound-20). It stays held
(crafted input). Fix as proposed (one shared frame list, one diagnosis per
distinct topic with a bounded label list, a hard cap); the guard should be
the tool-output class guard shared with bound-156 (below).

### HQ-P1-tool-151 (M) and HQ-P1-disc-100 (D) — merged; tool-151 medium, disc-100 re-graded low

Core read: `discovery.py:195-253` (`_replace_abbreviations`,
`_replace_all_abbreviations`: top level, `availability` entries, then — not
for a component — `origin`, `device`, `child_devices`, and the components with
`component_only`), `:256-264`, `:267-288` (`_replace_topic_base`), `:363`
(document, before the schema), `:721` (per-entity), `:735-736` (`~` per
component config after the merge). Confirmed (inferred read for core;
measured for the module, both probes).

Reach: the module's own render never emits abbreviated keys or `~`, and no
consumer writes them into `Extra` (measured: `grep` over the nine exports for
the abbreviated keys and `"~"`, none). `Inspect`/`Contain` read a `*Bundle`
(`inspect.go:370`, `:600-607` encodes the component first), so the library
half is reached only through a caller's own `Extra` — trusted, unused →
**disc-100 low**. The untrusted reach is the tools over third-party captures
(ESPHome, Tasmota): **tool-151 medium**, every such config blocking/dead,
exit 1.

**One fix location:** an exported `discovery` function (name open, e.g.
`ExpandBody(body map[string]any, document bool) map[string]any`) that
returns an expanded copy following core's order, reading
`hacatalog.MQTT.Abbreviations`/`DeviceAbbreviations`/`OriginAbbreviations`
(`hacatalog.go:126-132`) from the tables `discovery` already loads once
(decision 56), and substitutes `~` per component as core does. Not in
`internal/dump` (it would load the catalog a second time and has no business
knowing schemas). `hacheck` and `hadoctor` call it right after `dump.Object`,
before `ValidateBody` (which stays frozen; its doc gains "reads keys
literally"). `Inspect` is not changed to expand; at most a warning kind
"abbreviated key in Extra" (low, phase 1 optional). Guard: D's table test
walking every catalog abbreviation through the helper (it walks the catalog,
so a new abbreviation is covered on the bump). Coordinator-only (new public
API of `discovery`, core semantics). Cross-reference: even expanded, a
per-entity body without `unique_id` stays blocking in `hacheck` (disc-109).

### HQ-P1-disc-101 (D) — confirmed, medium

Core read: `schemas.py:189` (`configuration_url: cv.configuration_url`),
`:213-221` (origin `support_url` the same), `:297-311`
(`DEVICE_DISCOVERY_SCHEMA`: `components` an object, `qos` validated),
`helpers/config_validation.py:177-179`, `:826-852` (scheme in
`homeassistant/http/https`, control chars, host whitespace, port),
`discovery.py:363-373` (one `Invalid` → the whole document dropped with a
warning). Re-measured: `ConfigurationURL "192.168.1.5"` → `DocumentErrors=0`,
publishable; `QoS 3` publishable; nil `Components` encodes
`"components":null`, a warning only.

Reach: `Device.ConfigURL` → `configuration_url` (`render.go:520`). Consumers
fill it from device or operator data: daikin from the Faikin `WebURL()`
(`internal/coordinator/local.go:148-151`; its test expects `http://…`),
zendure `"http://"+dev.Address`, openccu-loom from a `configuration_url`
string of its own config/payload (`internal/north/mqtt/discovery.go:1238-1240`)
and a hub URL. None measured scheme-less today (inferred). Medium holds: a
whole device silently missing in Home Assistant while the runtime reports
success, on a field fed from configuration. Fix as proposed; for nil
`Components` prefer encoding `{}` in `Bundle.MarshalJSON` (a wire change only
for a document Home Assistant refuses today) — coordinator's call, CHANGELOG
line. Coordinator-only.

### HQ-P1-disc-102 (D) — confirmed, re-graded medium → low

Catalog v0.5.0 carries `Exclusive`, `Inclusive`, `Allowed` per key
(`hacatalog.go:70-103`), and nothing in `discovery` reads them (re-measured:
exclusive availability, `icon` without prefix, `availability_mode "ALL"`,
`qos 5`, `entity_picture` not a URL, climate presets without the command
topic → 0 findings). Core refuses the one entity each (inferred read).
Re-graded low: the scope is one entity, and no consumer reaches it (measured:
daikin's builder uses the `availability` list through the library's
constructors, `internal/hass/hamqtt.go:238-252`; the singular
`availability_topic` appears only in daikin's own legacy structs, not on a
`discovery.Component`; no icon outside `mdi:` on a component found). The fix
and the catalog-field walk guard are right and cheap; phase 1, coordinator.

### HQ-P1-disc-103 (D) — confirmed, re-graded medium → low

Core read: `components/sensor/entity.py:547-571` (a warning, once; the state
class stays), `components/sensor/recorder.py:135-157` (statistics for any
parseable state class), `:102`, `:955` (`state_class_removed` issue). So
`StripWarnings` is not neutral for `KindStateClass`, and the
`ContainOptions.StripWarnings` doc ("the document it ends up with is the
same") is wrong for it. Re-graded low: no consumer sets `StripWarnings`
(loom sets it false; the others leave it unset — D's measurement, not
contradicted). Fix as proposed (not strippable; doc lists what is); phase 1,
coordinator, CHANGELOG line.

### HQ-P1-bound-107 (D, held) — confirmed, re-graded medium → low, merged into HQ-P1-bound-156

`cmd/hacheck/main.go:117` confirmed: `findings = append(findings,
check(…)...)` across the whole capture, reported at the end (`run`,
`:82-124`). `validateKeys` formats one issue per unknown key
(`validate.go:388-403`). Re-measured: 8 MiB line → 845 848 issues, 85 MB
string, 183 MiB allocated, 2 s. Both factors are **linear** in the input
(≈10× retained, ≈22× allocated, bounded per line by `dump`'s 8 MiB), the same
class and order as M's bound-156 (≈9×, graded low). `ValidateBody` has no
untrusted caller besides `hacheck` (measured: `grep` — only
`cmd/hacheck/main.go:132`, `:176` outside `discovery`). Low, one fix with
bound-156: `hacheck` streams findings and caps per body ("first 50 … and N
more"). Recommendation to the coordinator: release it from the hold — once
re-graded and merged it says no more than public bound-156 does.

## Held lows

- **HQ-P1-bound-03 (C) — confirmed, low.** `instance.go:344-345`
  (`loglevel_rejected`), `:349` (`loglevel_unsupported`), `:353` (`loglevel`
  on every accepted level), `:357-361` (`restart_refused`, unsupervised
  branch) are warn lines with no limiter; only the latch branch `:363-371`
  ticks `i.refused`. `:313` logs the retained-drop topic with
  `slog.String`, and the topic under `maintenance/set/#` is the peer's
  (uncut); `sweep.go:360-362` logs an owned topic uncut. (The `loglevel` and
  `restart` branches log a fixed topic, so those attributes are bounded; the
  rate is not.) Fix as proposed.
- **HQ-P1-peer-50 (S) — confirmed, low.** `publisher.go:883-895`: `collect`
  ignores its retain parameter (`_ bool`); `sweep.go:276-282` drops
  `!retained`. Re-measured (table). Fix as proposed; its red test needs the
  fake to forward live publishes with `retained=false` (test-05). peer-04's
  narrower window filter (below) also narrows what this collector sees.

## Sample of the lows

| Row | Verdict | How |
| --- | --- | --- |
| C err-01 | confirmed, low | stand-in = `publish.go:470-472`; `command.go:884`, `:911-920` (rollback under the Start ctx), `:1003` (Stop under the caller's ctx); `sweep.go:475-484` already uses a teardown ctx (read) |
| C peer-04 | confirmed, low; **scope wider** | stand-in = `pump.go:906-923`; birth subscribes `<prefix>/status` unstamped (`birth.go:251`), the sweep window `<prefix>/#` (`sweep.go:464`). The **supersede snapshot** (`publisher.go:895`) opens the same `<prefix>/#` window, so a retained birth also replays on the first `PublishBundle` with pending topics under `SupersedeObserved` (homeconnect, keba, mtec). Fix (config-shaped filters) covers both |
| C api-07 | confirmed, low | `protocol/subscribe.go:99-102`; `command.go:1169-1170` |
| C api-08 | confirmed (inferred read), low | core `const.py:284-285` `DEFAULT_BIRTH_WILL_TOPIC = DEFAULT_PREFIX + "/status"`, `:365-370`; owner question |
| C err-11 | confirmed (inferred), note | `publish.go:444-446` restores the local registration on any error; a written SUBSCRIBE may be live |
| S conc-52 | confirmed, low | probe re-run |
| S disc-51 | confirmed, low | probe re-run; shares a predicate with tool-153, disc-112 |
| S data-50 | confirmed, low | probe re-run; owner question |
| S err-52 | confirmed (inferred, read), note | `publisher.go:896-905`: a non-ctx failure returns `nil, nil` without `observedTaken`, so each later call snapshots and warns again |
| D disc-104 | confirmed (inferred read), low | `sensor/const.py:568-570`, `:600-602` (`Lower`), `mqtt/sensor.py:80-87`, `schemas.py:262` (`cv.string`); probe re-run |
| D disc-106 | confirmed, low | probe re-run |
| D disc-109 | confirmed (inferred read), low | `schemas.py:243` `Optional(unique_id)`; `:266-271` `check_unique_id` for document components |
| D data-116 | confirmed, low | probe re-run; same class as M api-168 |
| D doc-117 | confirmed, low | probe re-run |
| M tool-153 | confirmed, low | `dump.go:192-219` accepts any id; `publisher/topic.go:68-95` `CoreReads` — the tools' half of HQ-P0-disc-20 |
| M tool-154 | confirmed, low; **extended** (tool-201) | `dump.go:115-135` |
| M data-161 | confirmed (read), low | `naming.go:31-54`, `_` join of slugs |
| M api-162 | confirmed (read), low | `device.go:92-110` (`UID` from `IDs[0]`, `Valid` from any) |
| M data-166 | confirmed (read), low | `params.go:86-108` `strconv.ParseFloat` on the string branch |
| M data-167 | confirmed (read), low | `params.go:161-173` `%v` |

Per unit: C 5 (of 13), S 4 (of 19), D 5 (of 20), M 6 (of 23), plus the
mediums and held rows.

## Merges and cross-references

1. **tool-151 ← disc-100** (merged): one exported expansion helper in
   `discovery`, called by both tools (above).
2. **bound-156 ← bound-107** (merged): `hacheck` streams and caps. One class
   guard for the tools with **tool-150**: a `FuzzHacheck`/`FuzzHadoctor`
   output-size property (output ≤ c·input + d) in `make fuzz-smoke`.
3. **conc-50 ← err-53, conc-200** (one fix, one table guard over the three
   `Republish`): stale replay, gate left open, resurrected retraction.
4. **tool-154 ← tool-201** (merged): `Object` returns `nil` only where
   `IsEmpty` is true.
5. **tool-153 ↔ HQ-P0-disc-20, S disc-51, D disc-112**: one exported core-id
   predicate in `discovery` (`[a-zA-Z0-9_-]+`, core `discovery.py:75-78`),
   used by `ConfigTopic.CoreReads`, `PublishBundle` (refuse an illegal node id
   with or without `Contain`), `dump`'s callers in the tools, and `Inspect`
   for component ids. tool-153 is a follow-up of the closed phase-0 row, not
   a duplicate.
6. **S api-50 ↔ D api-115**: one owner question (unused surface before
   v0.42.0). If removal is chosen, S doc-51 and the availability plane of
   conc-50/err-51/err-53 fall away with `AvailabilityPublisher`, and D
   data-116/doc-117 with `catalog/`.
7. **M api-162, data-161 ↔ D disc-106/disc-113 ↔ Slug (decision 65)**: the
   identity-collision cluster. api-162's zero primary yields node id `x` and
   a `"serial:"` identifier that D's document check accepts; data-161 and
   `Slug`'s folding collide across devices where `Inspect` (one bundle)
   cannot see. The cross-device check in `publisher` (data-161's fix) is the
   one guard for all; it rides on the Slug answer.
8. **D data-116 ↔ M api-168**: the same "copy shares pointers" class; one
   reflection guard over `Overlay.applyTo` and `Description.Clone`.
9. **C cmd-12 ↔ M data-166 ↔ D disc-114 ↔ S data-50**: Go float syntax and
   non-finite values on peer or device data. cmd-12 and data-166 take one
   strict decimal parser (shared rule, one fuzz property: every accepted value
   is finite and decimal); disc-114 and data-50 are the other two ends.
10. **D disc-109 ↔ M tool-151**: after expansion `hacheck` still blocks a
    per-entity config without `unique_id`; disc-109's `InspectBody` (or a
    per-entity rule in the tool) is the remaining half.
11. **C test-05 → C peer-04, S peer-50**: their red tests need the fake to
    forward live publishes with `retained=false` and dispatch replays to every
    matching subscription; the fake change is a phase-1 prerequisite, the
    fixture self-test a phase-3 item.
12. **S cite-50, D cite-118** → phase 3 cite (decision 59).

## New rows

| ID | Severity | Where | Claim | Measured/inferred | Phase |
| --- | --- | --- | --- | --- | --- |
| HQ-P1-conc-200 | low | `publisher.go:1080-1109`, `state.go:772-801` (and `availability.go:607-639`) | A `Retract`/`Evict` that completes while a `Republish` is between its snapshot and the topic's send is undone: the replay re-retains the old config or state, and the memo no longer lists the topic (`declared=false`, `indexed=false`). A resurrected config is a phantom entity; `claimed` (grow-only) keeps sweeps off it for the process life | measured (`TestVProbeReplayResurrectsRetracted`); the trigger (removal during a reconnect replay) is rare → low | phase 1, with conc-50's fix (entry gone after the send → send the retraction again) |
| HQ-P1-tool-201 | low (merged into tool-154) | `internal/dump/dump.go:115-135` | A config payload that is the JSON text `null` (capture `"payload":"null"`, also `" null "`) decodes to a nil map with no error and is counted as a retraction, while `IsEmpty` says it is not empty; core's `json_loads_object` refuses it ("Unable to parse JSON", `discovery.py:353-360`, `:710-718`) | measured (`TestVProbeNullString`); core inferred (read) | phase 1, with tool-154 (`Object` → `nil` iff `IsEmpty`, else an error) |

## Register

Coordinator-only = public API of `publisher`/`discovery`/`payload`, discovery
semantics decided against core, or the generator (`CLAUDE.md`).

| ID | Final severity | Verdict | Proposed phase | Coordinator-only |
| --- | --- | --- | --- | --- |
| HQ-P1-err-01 | low | confirmed (sample) | 1 | no |
| HQ-P1-conc-02 | low | not sampled | 1 | no |
| HQ-P1-bound-03 (held) | low | confirmed | 1 | no |
| HQ-P1-peer-04 | low | confirmed (sample; scope incl. supersede snapshot) | 1 | no |
| HQ-P1-test-05 | note | not sampled | 1 (fake), 3 (self-test) | no |
| HQ-P1-peer-06 | low | not sampled | 1 | no |
| HQ-P1-api-07 | low | confirmed (sample) | 1 | yes |
| HQ-P1-api-08 | low | confirmed (sample, inferred read) | owner decision | yes |
| HQ-P1-api-09 | note | not sampled | 1 | yes |
| HQ-P1-doc-10 | note | not sampled | 1 | no |
| HQ-P1-err-11 | note | confirmed (sample, inferred) | 1 | no |
| HQ-P1-cmd-12 | note | not sampled (cross-ref data-166) | 1 | yes |
| HQ-P1-bound-13 | note | not sampled | 1 | no |
| HQ-P1-conc-50 | medium | confirmed; fix incomplete (in-flight write, retraction) | 1 | yes |
| HQ-P1-conc-51 | low | not sampled | 1 | yes |
| HQ-P1-conc-52 | low | confirmed (sample) | 1 | yes |
| HQ-P1-err-50 | low | not sampled | 1 | yes |
| HQ-P1-disc-50 | low | not sampled | 1 | yes |
| HQ-P1-disc-51 | low | confirmed (sample) | 1 | yes |
| HQ-P1-data-50 | low | confirmed (sample) | owner decision | yes |
| HQ-P1-peer-50 (held) | low | confirmed | 1 | no |
| HQ-P1-conc-53 | note | not sampled | 1 | no |
| HQ-P1-err-51 | note | not sampled | 1 | yes |
| HQ-P1-err-52 | note | confirmed (sample, read) | 1 | no |
| HQ-P1-err-53 | note | merged into conc-50's fix | 1 | yes |
| HQ-P1-data-51 | note | not sampled | 1 | yes |
| HQ-P1-bound-50 | note | not sampled | 1 | no |
| HQ-P1-api-50 | note | confirmed (owner question) | owner decision | yes |
| HQ-P1-api-51 | note | not sampled | consumer lift item | no |
| HQ-P1-doc-50 | note | not sampled | 1 | no |
| HQ-P1-doc-51 | note | not sampled | 1 (falls away if `AvailabilityPublisher` is removed) | no |
| HQ-P1-cite-50 | note | not sampled | 3 cite | no |
| HQ-P1-disc-100 | low | re-graded (medium → low), merged into tool-151 | 1 | yes |
| HQ-P1-disc-101 | medium | confirmed | 1 | yes |
| HQ-P1-disc-102 | low | re-graded (medium → low) | 1 | yes |
| HQ-P1-disc-103 | low | re-graded (medium → low) | 1 | yes |
| HQ-P1-disc-104 | low | confirmed (sample) | 1 | yes |
| HQ-P1-disc-105 | low | not sampled | 1 | yes |
| HQ-P1-disc-106 | low | confirmed (sample) | 1 | yes |
| HQ-P1-bound-107 (held) | low | re-graded (medium → low), merged into bound-156; hold release recommended | 1 | no |
| HQ-P1-data-108 | note | not sampled | 1 | no |
| HQ-P1-disc-109 | low | confirmed (sample) | 1 | yes |
| HQ-P1-test-110 | low | not sampled | 1 | no |
| HQ-P1-gen-111 | low | not sampled | 1 | yes (generator) |
| HQ-P1-disc-112 | note | not sampled (cross-ref tool-153) | 1 | yes |
| HQ-P1-disc-113 | note | not sampled | 2 (X2) | yes |
| HQ-P1-disc-114 | note | not sampled | 2 (X2) | yes |
| HQ-P1-api-115 | low | confirmed (owner question) | owner decision | no (`catalog`; D marks it coordinator) |
| HQ-P1-data-116 | low | confirmed (sample) | 1 (unless `catalog/` goes) | no |
| HQ-P1-doc-117 | low | confirmed (sample) | 1 (unless `catalog/` goes) | yes (`Render` part) |
| HQ-P1-cite-118 | low | not sampled | 3 cite | no |
| HQ-P1-disc-119 | note | not sampled | 2 (X2) | yes |
| HQ-P1-tool-150 (held) | medium | re-graded (high → medium), confirmed | 1 | no |
| HQ-P1-tool-151 | medium | confirmed; absorbs disc-100 | 1 | yes (helper in `discovery`) |
| HQ-P1-tool-152 | low | not sampled | 1 | no |
| HQ-P1-tool-153 | low | confirmed (sample) | 1 | yes (shared predicate) |
| HQ-P1-tool-154 | low | confirmed (sample); absorbs tool-201 | 1 | no |
| HQ-P1-tool-155 | low | not sampled | 1 | no |
| HQ-P1-bound-156 | low | confirmed; absorbs bound-107 | 1 | no |
| HQ-P1-tool-157 | note | not sampled | 1 | no |
| HQ-P1-data-158 | low | not sampled | 1 (doc), 3 (`Collides`, arch) | no |
| HQ-P1-data-159 | low | not sampled | 1 | no |
| HQ-P1-data-160 | low | not sampled | 1 | no |
| HQ-P1-data-161 | low | confirmed (sample, read) | owner decision (with Slug) | yes |
| HQ-P1-api-162 | low | confirmed (sample, read) | 1 | yes (render admits it) |
| HQ-P1-api-163 | low | not sampled | 1 | yes |
| HQ-P1-api-164 | low | not sampled | 1 | yes |
| HQ-P1-api-165 | note | not sampled | 1 | yes |
| HQ-P1-data-166 | low | confirmed (sample, read) | 1 | yes |
| HQ-P1-data-167 | low | confirmed (sample, read) | 1 | yes |
| HQ-P1-api-168 | low | not sampled (read for the cross-ref) | 1 | no |
| HQ-P1-bound-169 | note | not sampled | 1 | no |
| HQ-P1-data-170 | note | not sampled | 1 | no |
| HQ-P1-test-171 | low | not sampled | 1 | no |
| HQ-P1-doc-172 | note | not sampled | 1 | no |
| HQ-P1-conc-200 (new) | low | new, measured | 1 (with conc-50) | yes |
| HQ-P1-tool-201 (new) | low | new, measured; merged into tool-154 | 1 | no |

Totals: 77 rows (75 + 2 new). Final severities: high 0; medium 4 (conc-50,
disc-101, tool-150, tool-151); low 46 (of which 3 merged into another row:
disc-100, bound-107, tool-201); note 27. Verdicts on the eight
highs/mediums: 3 confirmed as graded (conc-50, tool-151, disc-101), 1
confirmed and re-graded down (tool-150), 4 re-graded to low (disc-100,
-102, -103, bound-107). Refuted: none. Held after this phase's fix: tool-150,
bound-03, peer-50 (bound-107 recommended for release).

## Owner questions (wizard; recommendation first)

1. **Slug (decision 65).** (a) **Recommended:** `Slug` frozen with a golden
   test; an additive identity-preserving variant (`x_<8 hex of SHA-256>` for
   a non-empty input with no `[A-Za-z0-9-]` after transliteration); plus the
   cross-device collision check in `publisher` (data-161), which covers all
   five collision sources and api-162's node id `x`. Moves nothing in any
   consumer; loom adopts per call site under its migration process.
   (b) Fallback inside `Slug` for non-empty placeholder inputs only (moves
   loom's non-Latin names; lift item). (c) Fallback for every placeholder
   input including `""` (no advantage over b). (d) Documentation only.
2. **Non-finite floats on the state plane (data-50).** (a) **Recommended:**
   publish "no value" in every encoding — `null` in the envelope, `None` raw
   (core's `PAYLOAD_NONE`, unknown state), refused with a sentinel in the
   status object — so Home Assistant shows unknown instead of a stale or
   refused value; CHANGELOG line. (b) One sentinel `ErrNonFiniteValue` from
   all three encodings, nothing published (the consumer decides; the old
   value stays retained). (c) Document only.
3. **Exported surface with no consumer (api-50, api-115).** (a)
   **Recommended:** before v0.42.0 remove `catalog/` and
   `AvailabilityPublisher` (zero consumers; SmartHome-layout consumers cannot
   use it by design; loom writes availability through a `StatePublisher`),
   keep the runtime diagnostics (`Generational`, `Kept`, `Claimed`,
   `WithheldTopics`) and sentinels, and document the remaining
   `StatePublisher` conveniences as "no consumer yet". Breaks no consumer;
   drops doc-51, data-116, doc-117 and one plane of conc-50. (b) Keep
   everything, each documented "no consumer yet", and fix the rows.
   (c) Remove only `catalog/`. (d) Remove all of S's list.
4. **Birth topic (api-08).** (a) **Recommended:** additive
   `Config.BirthTopic`/`Config.BirthPayload` defaulting to core's
   `homeassistant/status` and `online`, independent of `Config.Prefix`;
   `BirthTopic(prefix)` doc corrected after the reference read. Fixes the
   silent no-resync for non-default prefixes (mtec, keba, homeconnect derive
   it from a configurable base); an operator who set Home Assistant's birth
   topic to `<prefix>/status` sets the field. CHANGELOG line, lift-wave note.
   (b) Add the fields but keep `<prefix>/status` as the default (no
   behaviour change, the defect stays for the default case). (c) Doc only.
5. **(For the coordinator, not the owner)** — tool-151's helper as new
   `discovery` API, disc-101's nil-`Components` wire choice (`{}`), and
   releasing bound-107 from the hold are coordinator decisions under
   `CLAUDE.md`; listed so they are not lost.
