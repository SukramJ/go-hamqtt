# Phase 2 — verification

Verifier (Opus), read-only on the worktree except this file, 2026-11-30.
Held (git-excluded, `held/`): it discusses held rows (X1 bound-01, -02,
peer-03, bound-04, -05; X2 bound-55). Code HEAD `e5826a8` (`review/p2`;
`e2e52d2` on top adds only the three unit reports). Go 1.27.4.

Home Assistant core: the 2026.11.3 snapshot at `$SP/core/homeassistant` was
read; in addition, **core's own validation code was run** this time, from
the Home Assistant 2026.11.2 install in
`~/Dokumente/GitHub/homematicip_local/venv` (Python 3.14, probatio 0.13.0 —
the version `package_constraints.txt:55` pins). Its
`components/mqtt/{schemas,discovery,util,abbreviations}.py` and
`helpers/config_validation.py` are byte-identical to 2026.11.3 (`cmp`, no
output), so a result there is a result for the pinned version. probatio
0.13.0's source was read in the uv cache
(`~/.cache/uv/archive-v0/tbMEA9VmfLRMAX75/probatio`).

`$SP` = `/tmp/claude-1000/-home-markus-Dokumente-GitHub/9475c9be-176c-4bf2-a62b-2d8ee1caa35d/scratchpad`.

## Probe table

Go probes pinned `GOMAXPROCS=1 go test -p 1 -count=1 -v -run '<…>'`.

| Dir | Test / command | Result (measured) |
| --- | --- | --- |
| `$SP/p2/x3-probe` | `TestX3Probe` (`./publisher/`) | reproduced as reported: SweepRetracts… `retracted=[…/dev_a/config] broker holds doc=false declared=[]`, `colliding dev_b err=<nil>`; SweepForgets… `broker holds doc=true declared=[]`; RetractBeside… and AFailedPublish… `colliding err=<nil>`; StateFirstWrite… `sent=false`; StateFor… `sent=false`; ClosingTheOld… `no resync`; CancelledSlot… `base=2 while slot held=202 after release=2`; LifeCycles… `back to baseline 2` |
| `$SP/p2/X1-probe` | `TestX1Probe` (`./publisher/`) | reproduced: `retained_drop=10000 empty_set=2049 total bytes=3209607` (X1: 4 097 / 3.4 MB — the empty-set share depends on the byte bound, same verdict); `Stop with a 1 s context took 51.2s (virtual)`; `12 births … 6 replays, 24000 config publishes, publish path busy 2m0s of 2m0s`; `memo holds 2000 topics, dropping it frees 62 MiB`; ParseSet `61 ms and 14 MiB` per 1 MiB object, `json.Valid alone: 3.3 ms`; combined storm `goroutines 2 -> 2` |
| `$SP/p2/x2-probe` | `TestX2Probe` (`./cmd/hacheck/`, `./cmd/hadoctor/`, `TestX2Probe(SharedConnection\|NonFiniteComposite)` in `./publisher/`) | reproduced: the ten document cases exit 0 (`0 blocking`); the four/five tool-51 bodies exit 0; data-58 `errA=<nil> errB=<nil>`, `errC=<nil> errD=<nil>`; data-59 `json: unsupported value: NaN` for slice, map, struct, harvested; hadoctor retraction/migration/updated exit 1, migrate counted |
| `$SP/p2/verify-bin` (tools built from `$SP/p2/verify-probe`, a fresh `git archive HEAD`) | `/usr/bin/time -f "%e s %M KB" <tool> < $SP/p2/x2-cap/H1.ndjson` | bound-55: `hacheck 2.56 s 821836 KB`, `hadoctor 2.53 s 669308 KB` (X2: 819 240 / 669 548 KB) |
| `$SP/p2/verify-py/doc_schema.py` | `homematicip_local/venv/bin/python -I doc_schema.py` — `_replace_all_abbreviations`, then `validate_device_discovery_components(DEVICE_DISCOVERY_SCHEMA(p))`, core's exact call (`discovery.py:363-364`) | all ten tool-50 cases **REFUSED** (quoted below); control **ACCEPTED**; also refused: document `cmd_t` `a/+` and an unknown key in a child device |
| `$SP/p2/verify-py/entity_schema.py` | the platform `DISCOVERY_SCHEMA` of `sensor`/`number` after `_replace_all_abbreviations(component_only=True)` | all five tool-51 bodies **REFUSED**; control **ACCEPTED** |
| `$SP/p2/verify-probe` (new) | `publisher/verify_probe_test.go` `TestVerifyProbeIdentifierOrder` | same device with identifiers reordered → `ErrDeviceCollision … already the document of device "dev_a", not "alt"`; connections-only device with the MAC's case changed → `… "mac:AA:BB:CC:DD:EE:FF", not "mac:aa:bb:cc:dd:ee:ff"` (new row data-150) |

## Mediums

### HQ-P2-tool-50 (X2) — confirmed, medium; all ten cases measured against core's code

**probatio's extra-key rule, decided from the source, not by lineage.**
`probatio/_engine.py:31` `PREVENT_EXTRA = 0  # reject them (the default)`;
`schema.py:229` `Schema.__init__(…, extra: int = PREVENT_EXTRA)`;
`schema.py:591-632` `extend(…, extra=None)` inherits the receiver's `extra`
when none is passed. Core's MQTT schemas: `_MQTT_AVAILABILITY_SINGLE_SCHEMA`
(`schemas.py:88`) has no `extra=`, so it refuses extras;
`_MQTT_AVAILABILITY_SCHEMA = …SINGLE.extend(LIST.schema)` (`:126-128`) and
`DEVICE_DISCOVERY_SCHEMA = _MQTT_AVAILABILITY_SCHEMA.extend({…})`
(`:297-311`) inherit it; `_MQTT_DEVICE_INFO_SCHEMA_BASE` (`:171-191`),
`MQTT_ORIGIN_INFO_SCHEMA` (`:213-221`) and
`MQTT_ENTITY_CHILD_DEVICE_INFO_SCHEMA` (`:162-170`, extended for child
devices at `:288-294`) likewise. In `components/mqtt` the only `extra=`
settings are `extra=True` on the component wrappers (`schemas.py:263`,
`:277`, `:285` — so unknown component keys pass the document schema and
reach the platform schema), `ALLOW_EXTRA` on the config-entry schema
(`__init__.py:230`) and `vacuum.py:193`, and `REMOVE_EXTRA` on every
platform `DISCOVERY_SCHEMA` (`sensor.py:169`, `switch.py:65`, … — the
per-entity bodies strip unknown keys silently). The explicit REMOVE_EXTRA on
every platform is itself the evidence that the default is not removal.

**Measured with core's own code** (`doc_schema.py`):

```
no origin              REFUSED required key not provided at 'origin'
no device              REFUSED required key not provided at 'device'
device unknown key     REFUSED not a valid option at 'device.foo'
doc unknown key        REFUSED not a valid option at 'foo'
doc tilde              REFUSED not a valid option at '['~']'
origin no name         REFUSED required key not provided at 'origin.name'
dup comp id in child   REFUSED Duplicate component IDs: t
child id = dev id      REFUSED Child device identifiers must differ from the device identifiers: d1
qos 3                  REFUSED value must be one of [0, 1, 2] at 'qos'
cfg url ftp            REFUSED invalid url at 'device.configuration_url'
doc cmd_t wildcard     REFUSED Wildcards cannot be used in topic names at 'command_topic'
control (valid)        ACCEPTED
child unknown key      REFUSED not a valid option at 'child_devices[0].foo'
```

None of the ten stays inferred; the only residual inference is the
2026.11.2 install standing in for 2026.11.3, closed by the byte-identical
files. `doc tilde` is refused because `_replace_topic_base` runs per
component after the merge (`discovery.py:735-736`), never on the document
before the schema. On refusal core logs one warning and returns an empty
payload (`discovery.py:363-372`): every entity of the device is dropped.
`hacheck` exits 0 for all ten (re-measured).

Grade: medium holds — a diagnostic whose package doc promises exit 1 for
"something Home Assistant would reject" passes a document Home Assistant
drops whole; consistent with HQ-P1-tool-151 (medium, the same tool over
third-party captures). The module's own bundles are covered by `Inspect`'s
document checks (`inspect.go:440-470`, `:692-737`), so the gap is the raw
path only.

**Fix (amended).** As X2 proposes, one exported `discovery` entry point
for a raw document (name open, e.g. `InspectDocument(body map[string]any)`)
that (1) **first** recognises a migration request
(`migrate_discovery`/`migr_discvry`) and returns no finding — core handles
it before the schema (`discovery.py:361-362`); measured: run through the
schema directly, `{"migrate_discovery":true}` is refused, so a checker that
skips this step would turn tool-53's false positive into a new one; (2)
checks the raw-only rules from the catalog's document, device, origin and
child schemas (unknown keys at document, `device`, `origin` and each
`child_devices` entry, `~` at document level, `origin`/`device` required);
(3) decodes into a `Bundle` and runs `Inspect`'s document scope; (4) the
document-level shared topics through the topic validators (disc-57).
`hacheck` and `hadoctor` call it; `ValidateBody` stays frozen.
Coordinator-only (new public `discovery` API, core semantics). Guard: the
twelve refusals plus control and migrate as a `cmd/hacheck` table test.

### HQ-P2-tool-51 (X2) — confirmed, re-graded medium → low; merged into tool-50's fix

Measured with core (`entity_schema.py`):

```
avty both          REFUSED two or more values in the same group of exclusion 'availability' at '<availability>'
uom temp W         REFUSED The unit of measurement `W` is not valid together with device class `temperature`
avty_mode bad      REFUSED value must be one of ['all', 'any', 'latest'] at 'availability_mode'
num min>max        REFUSED max must be >= min
state_class bogus  REFUSED expected SensorStateClass or one of 'measurement', 'measurement_angle', 'total', 'total_increasing'
```

`hacheck` exits 0 for each (re-measured). Re-graded low: the scope is one
entity, not the device — the same reason HQ-P1-disc-102 (these very rules
missing from `Inspect`) was re-graded low in phase 1, and `Inspect` already
has them, so the fix is wiring. One fix with tool-50: `hacheck` runs
`InspectBody` per entity and the document entry point per document,
`Inspect` errors blocking, warnings advisory. Not coordinator-only by itself
(tool code over existing API).

### HQ-P2-conc-100 (X3) — confirmed, medium

Re-read `sweep.go:357-383`: `claims(t)` under `mu`, release, `r.tr.Publish`
without a stamp, then an unconditional `delete(declared)`,
`keepLocked(t, nil)`, `releaseOwnerLocked(t)`. Both probes re-run, both
orders reproduced (table). The `announced` claim
(`publisher.go:394-400`) closes the window phase only.

Reach, measured over the nine consumer exports: only openccu-loom runs a
**retracting** sweep (`internal/north/mqtt/retain_cleanup.go:997`, no
`ReportOnly`); daikin (`runtime.go:152`, `bundle.go:401`), zendure
(`coordinator.go:815`), homeconnect (`reconcile.go:185`) run `ReportOnly`,
unifi's call at `reconcile.go:325` says "look, never touch" and retracts by
itself. The window is one retraction round trip per candidate, on a topic
that was unclaimed at the re-check — i.e. a device coming back exactly
then. Narrow, but in normal operation and with lasting damage: (a) Home
Assistant deletes the device's entities and nothing republishes them until
the payload changes; (b) the runtime forgets a live document and its
claims. One consequence X3 did not name (inferred, by reading): the sweep
also drops the document's **kept** set (`keepLocked(t, nil)`), so the
per-entity configs its `Contain` withheld become candidates of the **next**
retracting sweep — which then deletes the withheld components' entities
the document deliberately left to their per-entity configs. Medium holds,
in line with HQ-P1-conc-50.

**Shared root cause with conc-101 (one fix location).** Three retraction
paths settle unconditionally: the sweep (no stamp at all), `Retract`
(`publisher.go:1205-1218`: stamps, but deletes `declared`, `announced`, the
kept set and the owner claims regardless of whether its stamp is still the
latest), and `Publish` with an empty payload (`publisher.go:632-638`, the
same). Fix once: a retraction settles its memos only while its stamp is the
topic's latest write, and the sweep goes through that path (stamp taken
under `mu` together with the `claims(t)` re-check); if a write started
since, the declared payload is re-sent (closes order (a)), as X3 proposes.
Not coordinator-only (internal synchronisation, no API change).

## Held rows

All six re-run (table). Each is open and reachable by a broker publisher
or a capture author; the hold stays warranted for all six until the fix
pull request merges (decision 66's practice). None is a high: each is
bounded (per message, per worker, per connection or per line) and none
makes Home Assistant lose or mis-own entities.

- **HQ-P2-bound-01 — low, confirmed, hold.** `instance.go:410`
  (`restart_pending`) and the debug sites X1 lists are unlimited; the
  phase-1 register line for HQ-P1-bound-03 says "the remaining warning
  branches bounded" — the third bullet of the held phase-1 row (debug
  lines, made visible by `loglevel`) was not in that fix. A reopened half
  of a released row; the guard must walk `log.Debug` too.
- **HQ-P2-bound-02 — low, confirmed, hold; owner question.** Re-read
  `command.go:1020-1081`: Stop's doc states the full drain on purpose ("a
  command already accepted does run to completion … Stop therefore blocks
  on whatever a handler is currently doing"), and notes that "a shutdown
  context has usually ended by the time Stop runs" — which is why its
  unsubscribes run on a detached, bounded teardown context. **Decision 61
  said exactly:** "A per-worker cap that drops and counts: job and byte
  bounds as additive `CommandConfig` fields, a warning on crossings only,
  `Stop` keeps draining what was accepted; the 'never drops' wording
  changes with a `CHANGELOG.md` line." It fixed the accept side and kept
  the drain; it did not state a bound on the drain, which is `MaxQueued`
  (default 1 024) × handler latency per worker. X1's proposed fix (drain
  until `ctx` ends) would, by Stop's own note, discard the whole queue on
  an ordinary shutdown. Owner question 1 below.
- **HQ-P2-peer-03 — low, confirmed, hold.** `birth.go:383-384`, `:407`:
  the wait runs from `lastStart`. Note the interplay with doc-06: an
  operator with a non-default prefix who follows the README's ACL table
  locks `<prefix>/status` and leaves `homeassistant/status`, the topic
  this row needs, open. Fix (cooldown from the replay's end) changes the
  meaning of a public `Config` field's doc → coordinator.
- **HQ-P2-bound-04 — low, confirmed, hold.** `set.go:71` map unmarshal;
  re-measured 61 ms / 14 MiB per 1 MiB object on this machine (X1 91–165
  ms). CPU per message on a shared worker, memory bounded by the queue.
  The token walk is internal; a new `ErrSetTooLarge` would be public API.
- **HQ-P2-bound-05 — low, confirmed, hold.** `publisher.go:1131-1146`,
  `:1168-1174`. Amplification about 1:1 with what the planter keeps on the
  broker, for one connection, only with `SupersedeObserved`. Internal fix.
- **HQ-P2-bound-55 — low, confirmed, hold.** Re-measured H1: 0.82 GB
  `hacheck`, 0.67 GB `hadoctor` for one 8 MiB line. Bounded per line (the
  8 MiB cap), so not tool-150's unbounded class; low holds. Overlap: its
  value budget and tool-54's depth-1 024 and surrogate checks belong in one
  pre-scan in `dump.Object`; part (3) (shallow `ExpandBody` copy) touches a
  public `discovery` function → that part is coordinator.

## Sampled lows and notes (13 of 23 non-medium, non-held rows)

- **HQ-P2-doc-06 (X1) — confirmed.** `README.md:543` still names
  `<prefix>/status`; `New` defaults `BirthTopic` to `homeassistant/status`
  (`publisher.go:474-476`). Low holds — it is the security table, see
  peer-03.
- **HQ-P2-peer-07 (X1) — confirmed (read).** `birth.go:241` untrimmed
  `want`, `:246` trimmed payload; `New` does not trim (`publisher.go:477-479`).
- **HQ-P2-tool-53 (X2) — confirmed (re-run).** Exit 1 for the retraction,
  migration and update captures; the migrate request counted as an entity.
- **HQ-P2-data-58 (X2) — confirmed (re-run, core read).**
  `device_registry.py:1543-1570` `get_entry` returns the first device
  matching any identifier, then any normalised connection; `ownerOf`
  (`publisher.go:812-825`) keeps `Identifiers[0]` only. Pairs with the new
  data-150 (the same check is too strict for the same device).
- **HQ-P2-data-59 (X2) — confirmed (re-run).** Also `json.Number("NaN")`
  fails with a different error. Decision 70 says "everywhere"; extending it
  to composites is within the decision, the nulling-vs-refusing choice for
  typed containers is the coordinator's.
- **HQ-P2-conc-101 (X3) — confirmed (re-run, read); not the M1/M2 fix
  failing.** M1's guard (`TestConcurrentCollidingDocumentsCannotBothPass`)
  covers two topics, M2's (`TestASupersededDocumentReleasesItsClaims`) the
  supersede release; both still hold (X3, and the reservation logic at
  `publisher.go:831-850` is intact). conc-101 is a residual of M1's design
  for **one** topic: `settleOwnerLocked(ok=true)` (`:854-867`) never
  re-inserts `o.uniques`, so a same-topic failure settle or retraction in
  between removes them. Low holds (two writers on one topic are outside the
  `Runtime` contract except through the sweep, i.e. conc-100). Fix with
  conc-100 (root cause above) plus X3's idempotent re-insert and the
  invariant `uniques == ⋃ owners[*].uniques` in the M1 loop.
- **HQ-P2-conc-102 (X3) — confirmed (re-run, read); not the epoch fix
  failing.** HQ-P1-conc-51's epoch is on `Runtime` only
  (`publisher.go:649-652`); `StatePublisher.Publish` records
  `gated: p.writes[topic] == stamp` (`state.go:512`) and `Reset`
  (`state.go:954-962`) stamps only topics already in `published`. A gap
  the phase-1 fix never covered, not a regression. Low holds.
- **HQ-P2-api-103 (X3) — confirmed (re-run).** Fix together with
  conc-102 (the same epoch, bumped by the generation check).
- **HQ-P2-conc-104 (X3) — confirmed (re-run).** The command routers of the
  consumers are built once and stopped at shutdown (`NewCommandRouter` call
  sites in mtec, keba, zendure, homeconnect, unifi, loom), so the same
  filter-keyed unsubscribe does not bite `CommandRouter.Stop` today; the doc
  fix should still name every unsubscribing closer.
- **HQ-P2-bound-105 (X3) — confirmed (re-run).** `202` parked during the
  slot, `2` after.
- **HQ-P2-cmd-08 (X1) — confirmed as accepted** (decision 61, the
  `MaxQueued` doc).
- **HQ-P2-bound-56, HQ-P2-test-107** — read, consistent with the code
  cited; not re-run.

Not sampled: tool-52, tool-54, disc-57, data-60, disc-61, disc-62, test-106,
doc-108.

## Overlaps across units

- **conc-100 ⟷ conc-101:** one root cause (retraction settles without a
  stamp check), one fix location; conc-101's path (2) is `Retract`'s
  instance of it.
- **tool-50 ⟷ tool-51 ⟷ tool-52 ⟷ disc-57:** one `discovery` entry point
  for a raw document as core sees it (migration check, shared options
  merged, `~` per component, document schemas, `Inspect`), used by both
  tools; disc-57's validators then reach `hacheck` through it.
- **bound-55 ⟷ tool-54 ⟷ bound-56:** one capture pre-scan in
  `internal/dump` (value budget, depth 1 024, UTF-8 and surrogates) and one
  output clip; the tool-output guard from HQ-P1-bound-156.
- **doc-06 ⟷ peer-03:** the README ACL row is the mitigation for peer-03.
- **data-58 ⟷ data-150 (new):** one identity model for
  `ErrDeviceCollision`, Home Assistant's: identifier or normalised
  connection sets intersect.
- **conc-102 ⟷ api-103:** one epoch on `StatePublisher`.
- **bound-02 ⟷ cmd-08:** both decision 61; cmd-08 stays accepted.
- No duplicate IDs; no phase-0/1 row re-reported as new.

## New rows

### HQ-P2-data-150 — low — the node-id check refuses the same device with its identifiers reordered

- **Where:** `publisher/publisher.go:812-825` (`ownerOf`: `Identifiers[0]`,
  else `Connections[0]` verbatim), `:835-838` (`reserveOwner` refuses a
  different first identifier on the same topic).
- **Claim:** a republish of the **same** device on the same node id is
  refused with `ErrDeviceCollision` when its identifier list comes in
  another order or an identifier is prepended, or — for a
  connections-only device — when the MAC's case or format changes. Home
  Assistant matches the existing device on any identifier and on the
  normalised connection (`device_registry.py:1543-1570`), so it would
  update the device; the runtime keeps the old document until the
  consumer retracts it. The error doc (`:799-808`) says "another first
  identifier", so the behaviour is documented, but the identity it uses
  is neither Home Assistant's nor `model.Identity.Equal`'s.
- **Reach (inferred):** openccu-loom takes `identifiers` and
  `connections` from a device info partition (`discovery.go:1206-1209`);
  unifi renders `Connections` from a MAC (`hass/discovery.go:618`). No
  consumer shown to reorder today.
- **Evidence (measured):** `TestVerifyProbeIdentifierOrder` (table).
- **Proposed fix:** with data-58: index every identifier and every
  normalised connection (lower-case MAC, as core's
  `_normalize_connections`); same device iff the sets intersect; refuse
  only when another topic's document holds one of them (data-58) or the
  same topic's previous owner shares none (this row).
- **Guard:** the probe and data-58's as one table test.
- **Coordinator-only:** yes (`ErrDeviceCollision` semantics).

Folded into existing rows, not new: conc-100's loss of the kept set (above);
the migration-request step in tool-50's fix (measured above).

## Register

| ID | Severity (verified) | Verdict | Fix phase (2 / 3 / lift wave / owner) | Coordinator-only |
| --- | --- | --- | --- | --- |
| HQ-P2-bound-01 (held) | low | confirmed (re-run); reopens HQ-P1-bound-03's debug half; hold stays | 2 | no |
| HQ-P2-bound-02 (held) | low | confirmed (re-run); hold stays | owner (Q1), then 2 | yes (`Stop` semantics, maybe a `CommandConfig` field) |
| HQ-P2-peer-03 (held) | low | confirmed (re-run); hold stays | 2 | yes (`BirthCooldown` meaning) |
| HQ-P2-bound-04 (held) | low | confirmed (re-run); hold stays | 2 | yes only if a new sentinel; the token walk no |
| HQ-P2-bound-05 (held) | low | confirmed (re-run); hold stays | 2 | no |
| HQ-P2-doc-06 | low | confirmed (sample) | 2 | no |
| HQ-P2-peer-07 | note | confirmed (sample, read) | 2 | yes (`Config.BirthPayload` handling) |
| HQ-P2-cmd-08 | note | confirmed, accepted (decision 61) | — | no |
| HQ-P2-tool-50 | medium | confirmed; all ten cases measured against core's code | 2 | yes (new `discovery` entry point) |
| HQ-P2-tool-51 | low | confirmed (measured vs core); re-graded medium → low; fix merged with tool-50 | 2 | no (yes if done through tool-50's entry point) |
| HQ-P2-tool-52 | low | not sampled; same helper as tool-50 | 2 | yes |
| HQ-P2-tool-53 | low | confirmed (sample, re-run) | 2 | no |
| HQ-P2-tool-54 | low | not sampled; with bound-55's pre-scan | 2 | no |
| HQ-P2-bound-55 (held) | low | confirmed (re-measured); hold stays | 2 | part (3) yes (`ExpandBody`), rest no |
| HQ-P2-bound-56 | low | read, not re-run | 2 | no |
| HQ-P2-disc-57 | low | not sampled | 2 | yes (`Inspect` semantics) |
| HQ-P2-data-58 | low | confirmed (sample, re-run) | owner (Q2), then 2 | yes |
| HQ-P2-data-59 | low | confirmed (sample, re-run) | 2 | yes (decision 70 rule, `payload.For`) |
| HQ-P2-data-60 | note | not sampled | 3 (doc) | no |
| HQ-P2-disc-61 | note | not sampled | 3 | yes (`ExpandBody`) |
| HQ-P2-disc-62 | note | not sampled | 2 | yes (`InspectBody`) |
| HQ-P2-conc-100 | medium | confirmed (re-run); damage extends to the kept set | 2 | no |
| HQ-P2-conc-101 | low | confirmed (re-run); M1/M2 hold, residual of M1 for one topic | 2 (with conc-100) | no |
| HQ-P2-conc-102 | low | confirmed (re-run); not the epoch fix failing | 2 | no |
| HQ-P2-api-103 | low | confirmed (re-run) | 2 (with conc-102) | yes (`StatePublisher` follows `Generational`) |
| HQ-P2-conc-104 | low | confirmed (re-run) | 2 (doc) | yes (public doc of `Close`) |
| HQ-P2-bound-105 | low | confirmed (re-run) | 2 | no |
| HQ-P2-test-106 | note | not sampled | 2 | no |
| HQ-P2-test-107 | note | read, not re-run | — (inventory) | no |
| HQ-P2-doc-108 | note | not sampled | 3 (doc) | no |
| HQ-P2-data-150 (new) | low | new, measured | owner (Q2), then 2 | yes |

Totals: 31 rows (30 + 1 new). Severities: high 0; medium 2 (tool-50,
conc-100); low 21; note 8. Verdicts on the three mediums: 2 confirmed as
graded (tool-50, conc-100), 1 confirmed and re-graded to low (tool-51).
Refuted: none. Held: six, all to stay held until the fix pull request
(none releasable now).

## Owner questions (wizard; recommendation first)

1. **`CommandRouter.Stop` under a flooded queue (bound-02, revisits
   decision 61's "`Stop` keeps draining what was accepted").**
   (a) **Recommended:** drain on a bounded budget detached from `ctx`'s
   cancellation — as Stop's unsubscribes already do — via an additive
   `CommandConfig` field (name open, default a few seconds, e.g. 10 s);
   what is left is discarded, counted in `Dropped`, with one warning;
   `CHANGELOG.md` line. Keeps the last commands of an ordinary shutdown
   (whose context has usually ended already) and bounds the hostile case.
   (b) Drain until `ctx` ends (X1's proposal): simplest, but an ordinary
   shutdown with an ended context then discards everything queued.
   (c) Keep decision 61 as is; document the bound (`MaxQueued` × handler
   latency per worker) and advise cancelling the handlers' context before
   `Stop`.
2. **Device identity for `ErrDeviceCollision` (data-58, data-150;
   extends decision 69).** (a) **Recommended:** Home Assistant's rule —
   index every identifier and normalised connection of each published
   document (child devices included); refuse a document whose identifier
   or connection another topic's document holds; accept the same topic's
   republish whenever the sets intersect. Refuses only what Home Assistant
   would merge into one device; fixes the reordering false refusal.
   (b) Keep the first-identifier rule and add a warning (log, no refusal)
   for shared identifiers/connections. (c) Document both behaviours only.
3. **Scope of the phase-2 fix wave.** (a) **Recommended:** everything
   confirmed now, in one pull request, as decisions 60 and 68 (the two
   owner rows after the owner answers; notes data-60, disc-61, doc-108 as
   doc lines). (b) Mediums and held rows now, the rest in phase 3.

**For the coordinator, not the owner:** the new `discovery` raw-document
entry point (tool-50/-51/-52, disc-57) and its name; the shallow
`ExpandBody` copy (bound-55 (3)); nulling vs refusing non-finite floats in
typed containers under decision 70 (data-59); whether `ParseSet` gets a size
sentinel (bound-04); `BirthCooldown` measured from the replay's end
(peer-03, doc and `CHANGELOG.md` line).
