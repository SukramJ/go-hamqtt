# Phase 2, unit X2 — hostile data in and out

Reviewer X2 (Opus), read-only, 2026-11-30.

- **Unit:** hostile data in and out — a capture into `hacheck`/`hadoctor`
  through `internal/dump`; arbitrary JSON into `ValidateBody`, `Inspect`,
  `InspectBody`, `ExpandBody`; device-sourced strings into topics and
  discovery JSON; non-finite values; phase-1 rows disc-113, -114, -119.
- **HEAD:** `e5826a8` (origin/main after phase 1, #65), branch `review/p2`.
- **Read whole (lines):** `internal/dump/dump.go` 287, `cmd/hacheck/main.go`
  350, `cmd/hadoctor/main.go` 611, `cmd/hadoctor/runtime.go` 301,
  `discovery/expand.go` 262, `discovery/naming.go` 54, `topic/topic.go` 348
  (2 213).
- **Read for context:** `discovery/inspect.go` (`Inspect` :425-512,
  `InspectBody` :530-557, `component` :748-771, `number` :1232-1291, the
  hand tables :564-605); `publisher/publisher.go` (`owners`/`uniques`
  :427-437, `ErrDeviceCollision` :792-804, `ownerOf` :812-825,
  `reserveOwner` :831-850, `PublishComponent` :1000-1030);
  `publisher/state.go` (`Envelope.JSON` :70-79, `nonFinite` :86-99,
  `RenderRawValue` :1122-1140); `publisher/status.go:190-215`;
  `payload/params.go:126-212`; `model/device.go:75-135`;
  `topic/smarthome.go:120-220`; `discovery/render.go:520-545`; the hacheck
  and hadoctor test lists; README, `decisions.md` 56–73, `threat-model.md`
  Surface 7, the phase-0 and phase-1 registers.
- **References:** Home Assistant core 2026.11.3 at `$SP/core/homeassistant/`
  — `components/mqtt/discovery.py`, `schemas.py`, `util.py`, `sensor.py`,
  `text.py`, `entity.py`, `client.py`; `helpers/device_registry.py`;
  `helpers/config_validation.py`; `core.py`; `util/json.py`;
  `package_constraints.txt` (orjson 3.13.0, probatio 0.13.0). orjson 3.13.0
  installed in a scratch venv (`$SP/venv`) for parser parity — the version
  core pins. probatio itself is not in the snapshot; its default `extra`
  (refuse) is inferred from its voluptuous lineage and from core's own
  `.extend({}, extra=True)` where it wants extra keys.
- **Probes:** a copy `$SP/p2/x2-probe` (`git archive HEAD`); files
  `cmd/hacheck/x2_probe_test.go`, `cmd/hadoctor/x2_probe_test.go`,
  `discovery/x2_probe_test.go`, `publisher/x2_probe_test.go`, run as
  `GOMAXPROCS=1 go test -p 1 -count=1 -run 'TestX2Probe' -v ./cmd/hacheck/ ./cmd/hadoctor/ ./discovery/ ./publisher/`.
  Resource probes: tools built from the copy into `$SP/p2/x2-bin/`,
  captures written by `python3 -I $SP/p2/x2-gen.py $SP/p2/x2-cap` and
  `python3 -I $SP/p2/x2-gen2.py $SP/p2/x2-cap`, each run under
  `/usr/bin/time -f "%e s %M KB" ./x2-bin/<tool> < x2-cap/<f>.ndjson`.
  Parser parity: `$SP/venv/bin/python -I $SP/p2/x2-py/orj.py`,
  `python3 -I $SP/p2/x2-py/tb.py`.
  `SP=/tmp/claude-1000/-home-markus-Dokumente-GitHub/9475c9be-176c-4bf2-a62b-2d8ee1caa35d/scratchpad`.

Phase-1 rows re-checked and holding: **disc-113** (a duplicate unique id
between an own component `b_own` and a child's `a_child` is blamed on
`a_child`, the one core processes second — `TestX2ProbeDuplicateOrder`,
measured; the encoded document lists own components first);
**disc-114** (`"min":"-inf"` and `"step":"1e-400"` are `number_bounds`
errors; `"min":"0x10"` is refused as Python's `float()` refuses it —
`TestX2ProbePhase1Rows`, measured); **disc-119** (`KindViaDevice`,
`KindDefaultEntityID` fire on a bundle; the per-entity half is note
disc-62). `TestInspectJudgesChildDevicesAsEncoded` and
`TestInspectAppliesCoreConstraints` green on the copy. `dump.Printable`
holds: seven hostile lines (ESC/OSC in topic, payload, key, trailing
bytes) produce no raw ESC on stdout or stderr of either tool (measured).
Decision 69 holds for what it covers (node id, (platform, unique_id)
across documents); see data-58 for what it does not.

## Summary

| ID | Severity | Status | One line |
| --- | --- | --- | --- |
| HQ-P2-tool-50 | medium | open | `hacheck` never judges a device document's own level: no origin, no device, unknown top-level key, `~` at document level, duplicate component ids, child id = device id, `qos` 3, bad `configuration_url` all exit 0 — core refuses each whole document |
| HQ-P2-tool-51 | medium | open | `hacheck` judges with the frozen `ValidateBody` only, so every refusal `Inspect` learned in phase 1 (unit vs device class, exclusive availability, `availability_mode`, number min > max, invalid state class) exits 0 |
| HQ-P2-tool-52 | low | open | Shared document options (`state_topic`, `command_topic`, …) are not inherited: `hacheck` reports false blocking findings, `hadoctor` misses the dead state topic and the command echo they carry |
| HQ-P2-tool-53 | low | open | `hadoctor` reads a capture as a set, not as the broker's last state: a later retraction or update of a config leaves the old entity declared (false dead-state, false form-conflict with "retract one" advice, double counts); a retained `migrate_discovery` is an entity |
| HQ-P2-tool-54 | low | open | The tools parse with `encoding/json`, core with orjson: a lone surrogate escape, invalid UTF-8 or nesting over 1 024 make core drop the config with a warning, the tools call it clean |
| HQ-P2-bound-55 | low | open (held) | — |
| HQ-P2-bound-56 | low | open | Report size grows with the input, not with the caps: 7.3 MB capture → 85 MB `hacheck` report; finding texts echo body values unclipped (one 4 MB line); `hadoctor`'s form-conflict text joins every topic |
| HQ-P2-disc-57 | low | open | `Inspect`/`InspectBody` miss refusals core makes per entity: topic validators (wildcards, empty, NUL), component `qos`, `encoding`, negative `expire_after`, list-valued `name`/`unit`, text `max` > 255 or min > max, the per-entity `device` and `origin` blocks |
| HQ-P2-data-58 | low | open | Two devices sharing a connection or an alternate identifier both pass `PublishBundle`; Home Assistant's device registry matches on any identifier or connection and merges them into one device |
| HQ-P2-data-59 | low | open | Decision 70 covers scalar floats only: a NaN inside a slice, map, struct or `payload.For` harvest fails the whole envelope or raw payload, so the previous value stays retained and the other fields are lost |
| HQ-P2-data-60 | note | open | A device-sourced string state over 255 characters is published as is; Home Assistant falls back to `unknown` with a warning |
| HQ-P2-disc-61 | note | open | `ExpandBody` formats a non-string `~` with Go's rules, core with Python's `str()` (`1.0` → `1` vs `1.0`, `1e20`, maps) |
| HQ-P2-disc-62 | note | open | `InspectBody` does not report a self-referencing `device.via_device` in the per-entity form, which core strips with a warning as in a document |

Counts: high 0, medium 2, low 8 (one held), note 3.

---

### HQ-P2-tool-50 — medium — `hacheck` is blind at the document level

- **Where:** `cmd/hacheck/main.go:162-200` (`checkBundle`: only
  `components` being an object, the frame's availability tree, then
  `ValidateBody` per component).
- **Claim:** core validates the whole device document with
  `DEVICE_DISCOVERY_SCHEMA` and `validate_device_discovery_components`
  before it creates any component, and on failure logs one warning and
  drops the document — every entity of the device. `hacheck` checks none
  of the document-level rules, so it exits 0 for a document core refuses
  entirely. Its package doc promises exit 1 for "something Home Assistant
  would reject".
- **Reference:** `discovery.py:363-372` (`DEVICE_DISCOVERY_SCHEMA` +
  `validate_device_discovery_components`, warning, `return
  MQTTDiscoveryPayload({})`); `schemas.py:297-311` (`device` and `origin`
  Required, `qos`, `encoding`, the shared topics validated, no extra keys);
  `schemas.py:171-191` (device keys, `configuration_url`), `:213-221`
  (`origin.name` Required); `schemas.py:319-349` (duplicate component ids
  across `components` and `child_devices`, duplicate child identifiers,
  child identifier equal to a device identifier).
- **Evidence (measured):** `TestX2ProbeDocumentRefusals` — exit 0 and
  `1 payload(s) checked, 0 blocking, 0 advisory` for: no origin; no device;
  device with an unknown key; an unknown top-level key; `~` at document
  level; origin without name; a component id repeated in a child device;
  a child identifier equal to the device's; document `qos` 3;
  `configuration_url` `ftp://x`. (No components, a list for `components`,
  an unknown platform and a missing unique id are caught.) The extra-key
  cases rest on probatio refusing extra keys by default (inferred, see
  References); the others are explicit core checks.
- **Proposed fix:** decode the document into a `discovery.Bundle` (the
  tools already expand it) and run `discovery.Inspect`, reporting its
  `ScopeDocument` errors as blocking findings for the whole document; the
  raw-JSON-only rules (unknown top-level key, document `~`, `device` and
  `origin` keys) as a small document checker next to `checkBundle`,
  reading the catalog's `BundleDeviceInfoSchema`. Or expose an
  `InspectDocument(body map[string]any)` in `discovery` that does both, so
  `Inspect` users reading broker bodies get it too.
- **Guard:** a table test in `cmd/hacheck` with one line per core
  document check above, each asserting exit 1 and a document-scoped
  finding; red today for all ten.

### HQ-P2-tool-51 — medium — `hacheck` misses every refusal `Inspect` gained

- **Where:** `cmd/hacheck/main.go:154-160` and `:195-196` (`ValidateBody`
  per entity and per component); phase-1 disposition of HQ-P1-disc-109
  ("`hacheck` stays on `ValidateBody`").
- **Claim:** `ValidateBody` is frozen at v0.36.0 (`CLAUDE.md`, "Things that
  will bite"). Phase 1 put core's per-entity refusals into `Inspect`
  instead (disc-102 to -105, -112, -114, -119). `hacheck` kept the frozen
  validator, so a capture whose entity core refuses passes with exit 0.
  The frozen-validator rationale protects the six consumers' publish
  decision, not a diagnostic tool's exit code.
- **Reference:** `sensor.py:96-140` (unit vs device class and state class,
  options), `schemas.py:89-128` (`availability`/`availability_topic`
  Exclusive, `availability_mode` In), core's number `min`/`max` check
  (cited at `discovery/inspect.go:1232` ff.).
- **Evidence (measured):** `TestX2ProbeInspectRefusalsPassHacheck` — exit
  0 for `temperature` with unit `W`, `availability_mode: most`, a number
  with `min` 10 > `max` 1, `state_class: bogus`; `TestX2ProbeEntityParity`
  — exit 0 for `availability_topic` together with `availability`. The same
  bodies through `InspectBody` give errors (`TestX2ProbeInspectBodyParity`:
  `uom temp W`, `avty_mode bad`, `min>max number`, `avty both` each one
  error) while `ValidateBody` returns nil.
- **Proposed fix:** run `InspectBody` (per-entity form) and the bundle
  `Inspect` (tool-50) next to `ValidateBody`; an `Inspect` error is
  blocking, a strippable or warning finding advisory; keep `ValidateBody`
  for the unknown-key and `object_id` findings it is kept for, de-duplicate
  by key.
- **Guard:** the four bodies above as a `cmd/hacheck` table test asserting
  exit 1.

### HQ-P2-tool-52 — low — shared document options are not inherited

- **Where:** `cmd/hacheck/main.go:180-198` (component checked alone);
  `cmd/hadoctor/main.go:197-216`, `:324-339` (`declare` reads the
  component's own `state_topic` and command topics; only the frame's
  availability list is inherited); `discovery/expand.go:72-85` (`~` applied
  to the component's own keys only).
- **Claim:** core copies `availability*`, `command_topic`, `encoding`,
  `message_expiry_interval`, `payload_(not_)available`, `state_topic` and
  `qos` from the document into every component that lacks them, and only
  then applies the component's `~`. `hacheck` reports a sensor that
  inherits its `state_topic` as missing one (false blocking, exit 1);
  `hadoctor` does not see the inherited topics, so a dead shared state
  topic and a shared command topic read back by a sibling go unreported.
  This module's own bundles carry no shared state or command topic, so
  only third-party captures reach it.
- **Reference:** `schemas.py:75-87` (`SHARED_OPTIONS`),
  `discovery.py:395-418` (`_merge_common_device_options`), `:683` (called
  per component), `:735` (`_replace_topic_base` after it).
- **Evidence (measured):** document `{"stat_t":"dev/s","cmd_t":"dev/s",
  "avty_t":"dev/a","cmps":{"t":{"p":"sensor",…},"w":{"p":"switch",…}}}` with
  only `dev/a` published: `hacheck` exit 1 (`"state_topic" is required`,
  `"command_topic" is required`), `hadoctor` exit 0 with no finding (core
  would leave `dev/s` dead and the switch echoing). With `"stat_t":"~/s"`
  and component `"~":"dev"`: `hacheck` exit 1, `hadoctor` exit 0.
- **Proposed fix:** one `discovery` helper that returns a document's
  components as core sees them (shared options merged, then `~` applied,
  child components with their child block) and is used by both tools.
- **Guard:** the two documents above in both tools' tests.

### HQ-P2-tool-53 — low — `hadoctor` does not replay the capture

- **Where:** `cmd/hadoctor/main.go:163-170` (a retraction removes the topic
  from `published` only), `:183-189` (`body == nil` returns without undoing
  the topic's earlier declaration), `:208-213` and `:324-339` (every config
  record appends an entity), `:590-611` (`noteUniqueID` keys by unique id
  alone, appends per record).
- **Claim:** a `mosquitto_sub -t '#' -W 5` capture, which the tool's own
  doc names, carries live traffic. A config later retracted or replaced in
  the same capture stays declared: dead-state/dead-availability for an
  entity that no longer exists, double no-availability counts, and a
  `form-conflict` exactly when a migration was done right (per-entity
  retracted, then the document published) — with the advice "retract one
  before publishing the other". A retained `{"migrate_discovery": true}`
  (core's migration request, cleared payload, not an entity) is counted as
  an entity without availability; `hacheck` reports it blocking (`unique_id
  is required`). Inferred on top: the form-conflict key ignores the
  platform, while core's registry keys on (domain, unique id).
- **Reference:** `discovery.py:125-140` (`migrate_discovery`, `migr_discvry`),
  `entity.py:1892-1895` (registry lookup by platform and unique id).
- **Evidence (measured):** `TestX2ProbeRetractionAfterConfig`: config then
  `""` → exit 1, dead-availability + dead-state; per-entity config, its
  retraction, the document → exit 1, `form-conflict`; the same topic
  re-published with a new state topic → dead-state on the old one, two
  no-availability; migrate payload → one no-availability entity.
  `TestX2ProbeEntityParity` (hacheck): `migrate` and `migr_discvry` exit 1.
- **Proposed fix:** keep the last config per topic (a map from config topic
  to its declaration, replaced on update, deleted on retraction) and derive
  `declared`, the lists and `byUniqueID` from it after the read; skip a
  migrate request in both tools (report it as an advisory "migration
  request retained"); key form conflicts by (platform, unique id).
- **Guard:** the four captures above.

### HQ-P2-tool-54 — low — JSON parser parity

- **Where:** `internal/dump/dump.go:53`, `:146-166` (`encoding/json`).
- **Claim:** core decodes the payload as UTF-8 and parses it with orjson.
  An invalid UTF-8 byte (dropped at decode, `client.py:1376-1388`), a lone
  surrogate escape `\ud800`, a value nested deeper than 1 024, or a number
  that overflows to infinity make core drop the config with a warning.
  `encoding/json` replaces the first two with U+FFFD and accepts up to
  10 000 levels, so the tools report such a config clean. The publish
  path is not affected (`encoding/json` writes valid UTF-8, the module
  nests nothing deep).
- **Reference:** `discovery.py:351-359`, `:709-718` (`json_loads_object`,
  warning, return); `util/json.py:52-58`; orjson 3.13.0
  (`package_constraints.txt:51`).
- **Evidence (measured):** orjson 3.13.0: `lonesurrogate ERR no low
  surrogate`, `badutf8 ERR str is not valid UTF-8`, `deep1100 ERR depth
  limit exceeded`, `1e400 ERR number is infinity`, `deep500 OK`,
  `dup OK {'a': 2}` (last wins, as Go). `hacheck` exit 0 for the lone
  surrogate (object and string payload), invalid UTF-8 and depth 1 100
  (`TestX2ProbeEntityParity`).
- **Proposed fix:** in `dump.Object`, refuse a payload with invalid UTF-8
  or a `\uD800`–`\uDFFF` escape not forming a pair, and one nested deeper
  than 1 024, as a `malformed-config` / blocking "Home Assistant cannot
  parse this payload" finding.
- **Guard:** the four payloads in `internal/dump` tests.

### HQ-P2-bound-55 — low (held)

—

### HQ-P2-bound-56 — low — report size follows the input

- **Where:** `cmd/hacheck/main.go:283-330` (`maxPerEntity` caps findings
  per entity, not entities per record; `f.text` printed unclipped);
  `cmd/hadoctor/runtime.go:148-187` (form-conflict text joins every topic).
- **Claim:** the caps bound lines per entity and `hadoctor`'s diagnoses
  (10 000), but `hacheck`'s report has no total, and a finding text quotes
  body values (HQ-P1-data-108) at full length. Linear in the capture, so
  bounded, but a hostile capture turns a CI log or a terminal into tens of
  megabytes.
- **Evidence (measured):** capture `D` (7.3 MB, one document of 20 000
  components × 40 unknown keys): `hacheck` 5.84 s, 352 MB, **85 MB**
  report; `F` (a 4 MB `device_class`): one report line of 4 000 065 bytes;
  `C40000`: `hadoctor` form-conflict line of 1 509 160 bytes; `H4`: `hacheck`
  report 11.9 MB for 8.4 MB of input.
- **Proposed fix:** `dump.Clip` the finding text (e.g. 512 bytes) as the
  label is; a per-record (or total) line cap in `hacheck` like
  `hadoctor`'s `maxReported`; name at most a few topics in a form-conflict
  text with a count.
- **Guard:** extend `TestFindingsPerEntityAreCapped` with a many-entity
  record and a long value.

### HQ-P2-disc-57 — low — per-entity refusals `Inspect` does not model

- **Where:** `discovery/inspect.go:773-856` (`body`: keys, variant,
  constraints, availability entries, entity category, sensor, number);
  `InspectBody` `:530-557`.
- **Claim:** `Inspect` and `InspectBody` say nothing for bodies core refuses
  per entity: topic values that fail `valid_subscribe_topic` /
  `valid_publish_topic` (`s/#/x`, `s/a+/x`, `c/+`, `""`, a NUL, a number for
  a topic is coerced and fine), component `qos` 7, an unknown `encoding`,
  `expire_after` −1, `name` or `unit_of_measurement` as a list
  (`cv.string` refuses list and dict), text `max` > 255 or `min` > `max`,
  and in the per-entity form a `device` block with a nested identifier, an
  unknown key or no identifier, and an `origin` without `name` (core drops
  the config). On the publish path most topics come from `topic.Join`
  (valid by construction), so the gap bites mainly on `InspectBody` over
  broker bodies and on values a consumer sets through `Extra`/`Builder` or
  from device data (a text entity's `max` from a register length).
- **Reference:** `util.py:251-336` (topic validators, 65 535 bytes, NUL,
  controls, non-characters, wildcard placement), `util.py:368-371` (qos),
  `schemas.py:171-201` (device block, at least one identifier),
  `schemas.py:213-221` and `discovery.py:378-392` (origin, config
  dropped), `text.py:61-69`, `helpers/config_validation.py:663-678`.
- **Evidence (measured):** `TestX2ProbeInspectBodyParity` — zero errors
  for `stat_t wildcard`, `stat_t plus mid`, `cmd_t wildcard`, `stat_t
  empty`, `stat_t NUL`, `json_attr_t wild`, `avty entry wild`, `qos 7`,
  `enc bogus`, `exp_aft neg`, `name list`, `unit list`, `origin no name`,
  `dev ids nested`, `dev unknown key`, `dev no ids`;
  `TestX2ProbePhase1Rows` — zero for `text max 300`, `text min>max`.
- **Proposed fix:** a `KindTopic` (error) applying core's three topic
  validators to every `*_topic` key and availability entry by the
  catalog's validator name; the scalar validators (`qos`, `encoding`,
  `positive_int`, `cv.string` on list/dict) through `KindKeyValue`; the
  text size rule beside `number`; for `InspectBody` the `device` and
  `origin` blocks against the catalog's entity device schema. Each with
  its core line, per the repository rule.
- **Guard:** the probe table as `TestInspectAppliesCoreConstraints` cases.

### HQ-P2-data-58 — low — devices merged by a shared connection or alternate identifier

- **Where:** `publisher/publisher.go:812-850` (`ownerOf` takes
  `Identifiers[0]`; `reserveOwner` compares it only for the same topic);
  `discovery/render.go:520-545` (every identifier and connection rendered).
- **Claim:** Home Assistant's device registry returns the existing device
  for ANY identifier or (normalised) connection it already knows. Two
  documents of distinct devices that share a MAC (a placeholder
  `00:00:00:00:00:00` from firmware, a reassigned address) or an alternate
  identifier (the shared-outdoor-unit case `Identity.Equal` describes)
  become one device in Home Assistant: one name, model and area flip with
  each document, both entity sets under it. `model.Identity.Equal`'s doc
  says a MAC must not merge two devices; render then publishes it where
  Home Assistant merges on it. Decision 69's check catches neither.
- **Reference:** `helpers/device_registry.py:1544-1570` (`get_entry`:
  identifiers, then `_normalize_connections`), `:526-535`.
- **Evidence (measured):** `TestX2ProbeSharedConnectionMergesDevices` —
  `shared connection: errA=<nil> errB=<nil>`; `shared alternate
  identifier: errC=<nil> errD=<nil> ids c=[dev_c shared-alt] d=[dev_d
  shared-alt]`.
- **Proposed fix:** index every identifier and every normalised connection
  of a published document (and of its child devices) next to `uniques`, and
  refuse a document whose identifier or connection another device's
  document holds with `ErrDeviceCollision`; or, less strict, a warning
  `Kind` in `Inspect` is not possible (one bundle), so the runtime check is
  the place. Note in `Identity.Equal`'s doc that rendering a connection
  does merge in Home Assistant.
- **Guard:** the probe as a test asserting `ErrDeviceCollision` for both.

### HQ-P2-data-59 — low — non-finite inside a composite value

- **Where:** `publisher/state.go:70-79` (`Envelope.JSON`), `:86-99`
  (`nonFinite` looks at the value itself, through pointers only),
  `:1122-1140` (`RenderRawValue` falls through to JSON);
  `publisher/status.go:205-213`.
- **Claim:** decision 70 says non-finite is "no value" everywhere. A
  composite value (a slice of readings, an attribute map, a struct, a
  `payload.For` state harvest) with one NaN makes `json.Marshal` fail, so
  the publish errors, the previous value stays retained — the failure mode
  decision 70 removed for scalars — and every finite field of the same
  value is lost. The status object returns a marshal error instead of
  `ErrNonFiniteValue`.
- **Evidence (measured):** `TestX2ProbeNonFiniteComposite` — `scalar`:
  `{"value":null,…}` / `None`; `slice`, `map`, `struct`, `harvested`
  (`payload.For` of a struct with a NaN field): `json: unsupported value:
  NaN` from both `Envelope.JSON` and `RenderRawValue`.
- **Proposed fix:** a reflect walk that replaces non-finite floats with
  `nil` in maps and slices of `any` and refuses (named error) in typed
  containers; or document that the rule is scalar-only and have
  `payload.For` drop or null non-finite fields at harvest.
- **Guard:** the probe's four composite cases.

### HQ-P2-data-60 — note — long string states

- **Where:** `publisher/state.go:1122-1140` (strings pass through).
- **Claim (inferred):** a device-sourced string over 255 characters on a
  state topic is published; core sets the entity to `unknown` and logs a
  warning on every such message. A bridge relaying device text (an error
  message, a log line) loses the state silently.
- **Reference:** `components/mqtt/util.py:422-441`, `core.py:203-210`.
- **Proposed fix:** document it at `RenderRawValue`/`Envelope`; optionally
  an `Inspect`-free runtime counter or a debug log when a string value
  exceeds 255 runes.
- **Guard:** — (doc).

### HQ-P2-disc-61 — note — `~` that is not a string

- **Where:** `discovery/expand.go:153-158`, `:228-243` (`scalarText`).
- **Claim:** core builds the topic with an f-string, Python's `str()`;
  `ExpandBody` uses Go formatting. They differ for floats and containers.
- **Evidence (measured):** `TestX2ProbeTopicBaseNumber` vs `tb.py`:
  `1.0` → `1/s` (Go) vs `1.0/s` (Python); `1e20` → `100000000000000000000/s`
  vs `1e+20/s`; `{"a":1}` → `map[a:1]/s` vs `{'a': 1}/s`; `null` and `[1]`
  agree.
- **Proposed fix:** `repr`-compatible float formatting (`'g'`-like with a
  trailing `.0` for integral floats); or document that a non-string base is
  approximated. No real publisher sends one.
- **Guard:** the five values as an `ExpandBody` table.

### HQ-P2-disc-62 — note — per-entity self `via_device`

- **Where:** `discovery/inspect.go:469-472` (bundle only).
- **Claim:** core strips a `via_device` that names one of the device's own
  identifiers in the per-entity device schema too; `InspectBody` says
  nothing.
- **Reference:** `schemas.py:143-160`, `:193-201`.
- **Evidence (measured):** `TestX2ProbePhase1Rows` — `via self per-entity`
  and `via self string ids` without finding.
- **Proposed fix:** the same `KindViaDevice` warning in `InspectBody`
  (identifiers through `EnsureList`).
- **Guard:** the two probe bodies.
