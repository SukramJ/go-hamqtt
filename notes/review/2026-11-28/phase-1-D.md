# Phase 1, unit D — discovery and the catalog

Reviewer D (Opus), read-only, 2026-11-30.

- **Unit:** the hand-written `discovery/` package, the generator and its
  output, `catalog/`.
- **HEAD:** `ed20579` (origin/main after phase 0, #64), branch `review/p1`.
- **Read whole (lines):** `discovery/availability_check.go` 186,
  `bundle.go` 656, `contain.go` 334, `context.go` 441, `enum_templates.go`
  110, `inspect.go` 908, `naming.go` 54, `render_frame.go` 104, `render.go`
  683, `validate.go` 575 (4 051 hand-written); `script/genfields/main.go`
  246; `discovery/gen_fields.go` 543 (header, `FieldsIndex`, the list-typed
  fields; the rest by the generator's own logic and `generate-check`);
  `catalog/catalog.go` 484 (the brief's "≈4 780" is the `discovery/`
  total; `catalog.go` is 484, as the plan's tree table says); `Makefile`
  138 (targets `generate`, `generate-check`); `ci.yml:55-80`.
- **Read for context:** `validate_unchanged_test.go` and the head and table
  loader of `validate_v036_test.go`; `fuzz_test.go` (targets and properties);
  `inspectBundle`/`validBundle`; the test lists of every `discovery/` and
  `catalog/` test file (what each pins); `cmd/hacheck/main.go:90-192` (how a
  capture reaches `ValidateBody`); `model/description.go:372-402`
  (`Description.Clone`); the plan, `decisions.md` rows 6 and 56-67,
  `threat-model.md`, `phase-0-register.md`, `phase-0-verify.md`.
- **References:** Home Assistant core **2026.11.3** at `$SP/core/homeassistant`
  (decision 59): `components/mqtt/{schemas,discovery,const,entity,sensor,number,util,abbreviations}.py`,
  `components/mqtt/light/{__init__,schema}.py`, `components/mqtt/infrared.py`,
  `components/sensor/{entity,const,recorder}.py`,
  `components/binary_sensor/const.py`, `helpers/config_validation.py`,
  `helpers/entity.py`, `package_constraints.txt`. go-ha-catalog **v0.5.0**
  (`hacatalog.go`, its embedded tables read through `LoadMQTT`/`LoadSensor`),
  v0.4.0 for one comparison. Consumers as `git archive` exports (call sites
  as evidence only, decision 58).
- **Probes:** in a copy (`$SP/p1/D-probe`, `git archive HEAD`), files
  `discovery/d_probe_test.go`, `discovery/d_probe_verdict_test.go`,
  `catalog/d_probe_test.go`; run as
  `GOMAXPROCS=1 go test -p 1 -count=1 -run TestDProbe -v ./discovery/` (and
  `./catalog/`). The verdict comparison ran the same corpus once against
  go-ha-catalog v0.5.0 and once with `go.mod` pointed at v0.4.0 from the
  module cache (`GOFLAGS=-mod=mod GOPROXY=off GOSUMDB=off`). Catalog tables
  were listed with a throwaway `go run` against v0.5.0. `make
  generate-check` ran once, `GOMAXPROCS=1`, in the copy turned into a
  scratch git repository (local `gofumpt` is v0.12.0, the pin is v0.11.0).
  No Python venv with `probatio` exists, so **every statement about what
  core does is read, not executed** (labelled "inferred (read)").

Phase-0 rows in this unit re-checked and holding: disc-20
(`IsSupportedComponent` cites `const.py:430`, holds at 2026.11.3),
cite-20 (`discovery.py:75-78`, `:604-615` hold), the catalog-once lift
(decision 56; `TestCatalogCopyStaysPristine`), data-22 (`Inspect` doc).

`make generate-check`: green (measured). The generator is deterministic:
three runs, one SHA-256 (`6a1bdb97…`).

## Summary

| ID | Severity | Status | One line |
| --- | --- | --- | --- |
| HQ-P1-disc-100 | medium | open | `Validate`, `ValidateBody`, `Inspect` and `Contain` never expand Home Assistant's abbreviations or `~`: an abbreviated key is "unknown", its long form "missing", and `Contain` withholds or strips what Home Assistant uses |
| HQ-P1-disc-101 | medium | open | `Inspect` does not apply the document-level value validators: a `configuration_url`/`support_url` without an accepted scheme, a bundle `qos` outside 0-2 or a nil `Components` make Home Assistant refuse the whole document while `Contain` calls it publishable |
| HQ-P1-disc-102 | medium | open | `Inspect` ignores the constraints go-ha-catalog v0.5.0 carries (`Exclusive`, `Inclusive`, `Allowed`) and the per-key validators `cv.icon`/`cv.url`: components Home Assistant refuses pass `Contain` |
| HQ-P1-disc-103 | medium | open | `KindStateClass` is strippable, but Home Assistant keeps an impossible state class and compiles statistics for it; `StripWarnings` silently ends an entity's long-term statistics |
| HQ-P1-disc-104 | low | open | Case and coercion: core lowercases `device_class`/`state_class` and coerces `unique_id` to a string, `Inspect` does not — it withholds components Home Assistant accepts and calls an invalid state class a warning Home Assistant refuses |
| HQ-P1-disc-105 | low | open | A light without `schema` is core's `basic` variant and an infrared entity without `schema` is refused; `Inspect` checks the union of the variants and no required key in both cases |
| HQ-P1-disc-106 | low | open | Child devices are judged as declared, not as encoded: a declared child with no components is never published, yet its missing or duplicate identifier makes the document unpublishable |
| HQ-P1-bound-107 (held) | medium | open | (held) |
| HQ-P1-data-108 | note | open | `Inspect` messages print raw values with `%v` (control bytes reach `Finding.String`); `ValidateBody` quotes with `%q` |
| HQ-P1-disc-109 | low | open | `ValidateBody` (frozen) requires `unique_id` on a per-entity body, where core declares it optional; the per-entity form has no `Inspect`/`Contain` |
| HQ-P1-test-110 | low | open | `TestValidateIsUnchanged` runs both implementations over the same live catalog and the current encoder, so it cannot see the verdict move with a catalog bump; the "unchanged since v0.36.0" doc overclaims |
| HQ-P1-gen-111 | low | open | `generate-check` cannot catch the hand-kept core tables in `inspect.go`, the Go types of `Component`'s own keys, a gofumpt other than the pin, or an untracked output file |
| HQ-P1-disc-112 | note | open | Component ids are not checked: a key with a space breaks core's cleanup of an empty device payload (`discovery.py:317`) |
| HQ-P1-disc-113 | note | open | A duplicate `unique_id` across the device and a child device is blamed on the later key in sorted order, but core processes `child_devices` after `components` |
| HQ-P1-disc-114 | note | open | `number` bounds: `asFloat` accepts `"nan"`, which passes the step check core's `Range(min=1e-3)` refuses (inferred) |
| HQ-P1-api-115 | low | open | `catalog` is imported by none of the nine consumers |
| HQ-P1-data-116 | low | open | `Overlay.applyTo` hands the rule's own pointers (`Min`, `Max`, `Step`, `Enabled`, `Precision`, `Multiplier`, `Options`) to every matched description |
| HQ-P1-doc-117 | low | open | Rule suppression is a second mechanism, not "the same mechanism a composite uses": `Render` ignores the marker, and `Suppress: false` publishes `"hamqtt:suppress": false`, which `Validate` blocks on |
| HQ-P1-cite-118 | low | open | The core references of this unit are read at 2026.10.0b2/2026.11.1 and drifted at 2026.11.3; `inspect.go`'s "exercised against the real schemas" predates core's move to `probatio` |
| HQ-P1-disc-119 | note | open | Warnings core logs that `Inspect` does not report: a self-referencing `via_device`, a `default_entity_id` of another domain or without a dot |

Counts: high 0, medium 5 (one held), low 10, note 5.

**Coordinator-only** (discovery semantics decided against core, or the
public API of `discovery/`): disc-100, -101, -102, -103, -104, -105, -106,
-109, -112, -113, -114, -119, bound-107 (the frozen `ValidateBody` is
involved), and the `catalog` API rows api-115, data-116, doc-117. gen-111
is the generator (coordinator, or `impl` under a brief naming the reference
read). test-110, cite-118 are delegable.

---

### HQ-P1-disc-100 — medium — abbreviations and `~` are never expanded

- **Where:** `discovery/validate.go:297-358` (`validateBody`), `:362-415`
  (`validateKeys`); `discovery/inspect.go:609-662` (`body`), `:664-704`
  (`keys`), `:710-746` (`availability`); `discovery/contain.go:178-197`
  (strip); `cmd/hacheck/main.go:132`, `:176` (`ValidateBody` on a capture).
- **Claim:** Home Assistant replaces the abbreviations of every key — at
  the top of a per-entity payload, inside each `availability` entry, in
  `device` and `origin`, and per component of a device document — before
  any schema runs, and expands `~` in every `…topic` value. This package
  reads the payload literally. So an abbreviated key is reported as an
  unknown key (warning, strippable), its long form as missing (a required
  key: error), and an abbreviated availability entry (`{"t": …}`) as an
  entry with no topic (error). Three consequences: `hacheck` reports every
  abbreviated per-entity config — the form many third-party publishers use —
  as blocking; `Contain` withholds a component Home Assistant accepts;
  `Contain` with `StripWarnings` deletes `~` and abbreviated keys Home
  Assistant would have used. go-ha-catalog v0.5.0 carries the three tables
  (`hacatalog.go:126-132`: `Abbreviations`, 276 entries,
  `DeviceAbbreviations`, `OriginAbbreviations`); nothing here reads them.
- **Reference:** core `components/mqtt/discovery.py:195-204`
  (`_replace_abbreviations`), `:208-253` (`_replace_all_abbreviations`,
  incl. availability entries and child devices), `:256-264` (components),
  `:267-288` (`_replace_topic_base`), `:363` (device document, before the
  schema at `:365`), `:721` (per-entity), `:735-736` (`~`);
  `components/mqtt/abbreviations.py:3`, `:34` (`cmd_t`), `:215` (`stat_t`),
  `:262` (`t`), `:265` (`uniq_id`).
- **Measured:** `ValidateBody(switch, {"uniq_id","cmd_t","stat_t","name"})`
  → `switch: unique_id is required`, blocking. A sensor with `stat_t` in
  `Extra`: `unknown_key` (strippable) + `required_key` `state_topic`
  (error) → `Contain` withholds it. `availability: [{"t": "bridge/state"}]`
  → `availability_key` + `availability_topic` error → withheld.
  **Inferred (read):** Home Assistant accepts all three.
- **Fix:** one `expand(body, tables)` step before every check, mirroring
  core's order (top level, availability entries, component-only for a
  document's components; `~` substitution into `…topic` keys and
  availability topics), applied in `Inspect` and in `hacheck` before it
  calls `ValidateBody`. `Validate`/`ValidateBody` stay frozen (`CLAUDE.md`):
  their doc gains one sentence that they read keys literally. Red test: the
  three measured cases (`Inspect` finds nothing, `Contain` withholds
  nothing, `StripWarnings` strips nothing). **Standing guard for the class**
  ("a core preprocessing step this package does not replay"): a table test
  that feeds every `Abbreviations` entry, abbreviated, through `Inspect` on
  a platform that declares the long key and requires no unknown-key finding
  — it walks the catalog, so a new abbreviation is covered on the bump.
  Changes discovery semantics: coordinator-only.

### HQ-P1-disc-101 — medium — document-level value validators are not applied

- **Where:** `discovery/inspect.go:26-38` (the rule as documented), `:384-408`
  (document checks); `discovery/bundle.go:342-344`, `:408`, `:444-450`
  (`components` and `qos` on the wire).
- **Claim:** `Inspect`'s model of a document-level refusal is "device has
  an identifier or connection; origin has a name". Core's device block is
  validated value by value: `configuration_url` must parse with scheme
  `http`, `https` or `homeassistant`; `origin.support_url` likewise; the
  document's `qos` must be 0-2; `components`, when present, must be an
  object. A device `ConfigURL` such as `192.168.1.5` (bridges take it from
  operator configuration — go-daikin2mqtt's `ConfigurationURL` override,
  `internal/hass/discovery.go:72-74`) makes Home Assistant refuse the whole
  document, while `Inspect` reports no document error and `Contain` calls it
  publishable. A `Bundle` without `Components` encodes
  `"components": null`; `Inspect` calls that the warning "Home Assistant
  accepts it and creates nothing".
- **Reference:** core `components/mqtt/schemas.py:189`
  (`configuration_url: cv.configuration_url`), `:205-211`
  (`MQTT_DEVICE_INFO_SCHEMA`), `:213-221` (origin, `:218` `support_url`),
  `:297-311` (`DEVICE_DISCOVERY_SCHEMA`: `:300-302` `components` an object,
  `:308` `qos`), `discovery.py:363-373` (one `Invalid` drops the document);
  `helpers/config_validation.py:177-179`
  (`CONFIGURATION_URL_PROTOCOL_SCHEMA_LIST`), `:826-847` (`url`), `:850-852`.
  For the per-entity form the same block fails each entity
  (`schemas.py:193-201`, `:231-235`; `discovery.py:378-392` for origin).
- **Measured:** `ConfigurationURL "192.168.1.5"`, `Origin.URL
  "github.com/x/y"`: `DocumentErrors() = 0`, `Contain` publishable,
  `Validate` nil; adding `Bundle.QoS = 3`: still publishable. Nil
  `Components` encodes `{"device":…,"origin":…,"components":null}`,
  publishable. **Inferred (read):** Home Assistant refuses each.
- **Fix:** document-scope error kinds for the device block's and origin's
  URL keys (scheme set from core; a URL parse mirroring `cv.url`'s control
  and whitespace checks), `qos` range, and a nil `Components` (or encode a
  nil map as `{}` in `Bundle.MarshalJSON` — a wire change, decide which).
  The top-of-file rule in `inspect.go:26-38` names "the device block's
  values", not "at least one identifier". Red test: the three measured
  bundles must be unpublishable (or, for nil, encode `{}`). **Standing
  guard:** a test that walks `MQTTDeviceInfo`/`BundleDeviceInfoSchema`,
  `OriginInfoSchema` and `DeviceDiscoverySchema` of the catalog and fails
  on a key whose validator `Inspect` has no rule for (an explicit allow
  list of "plain `cv.string`" keys) — a key core starts validating turns
  the test red on the bump. Coordinator-only.

### HQ-P1-disc-102 — medium — the catalog's constraints and the per-key validators are not applied

- **Where:** `discovery/inspect.go:609-662` (`body`), `:664-704` (`keys`
  reads `Keys` and `Required` only).
- **Claim:** go-ha-catalog v0.5.0 records per key `Exclusive` and
  `Inclusive` groups and `Allowed` values (`hacatalog.go:76-103`); the plan
  noted they "reach the tables `Validate` reads" (`README.md`, catalog-load
  fact), but no code reads them. Measured in the v0.5.0 tables: an
  `availability`/`availability_topic` exclusive group on 30 platforms,
  `image_topic`/`url_topic` on `image`, inclusive `preset_modes` +
  `preset_mode_command_topic` on `climate` and `fan`, `modes` +
  `mode_command_topic` on `humidifier`, `Allowed` on 41 platform/key pairs
  (`availability_mode` everywhere, `climate`/`water_heater` `precision`,
  `light` `qos` and `supported_color_modes`, `text` `mode`,
  `alarm_control_panel`/`vacuum` `supported_features`, …). Beyond the
  catalog, `icon` is `cv.icon` (needs `prefix:name`) and `entity_picture`
  is `cv.url`. Each violation makes Home Assistant refuse that entity;
  `Inspect` is silent, `Contain` publishes it. The likeliest trigger is
  the struct itself: `Component` has both `Availability` and
  `AvailabilityTopic`, and `availability_check.go:20-22` documents
  consumers collapsing the list into the singular key.
- **Reference:** core `components/mqtt/schemas.py:89-102`, `:104-126`
  (`Exclusive(…, "availability")`, `:108` `In(AVAILABILITY_MODES)`),
  `:234` (`entity_picture: cv.url`), `:238` (`icon: cv.icon`);
  `helpers/config_validation.py:451-458` (`icon`); per-entity refusal
  `components/mqtt/entity.py:394-440` (`except probatio.Invalid` →
  `_handle_discovery_failure`).
- **Measured:** each of `Availability`+`AvailabilityTopic`, `Icon
  "thermometer"`, `EntityPicture "/local/x.png"`, `AvailabilityMode "ALL"`,
  `QoS 5`, and a climate with `PresetModes` but no
  `preset_mode_command_topic`: 0 errors, 0 warnings, not withheld.
  **Inferred (read):** Home Assistant refuses each entity.
- **Fix:** in `keys`, one pass over the platform's (or variant's) keys for
  `Exclusive` (two members present → error), `Inclusive` (some but not all
  present → error), `Allowed` (value not in the list, after core's `Lower`
  where the schema has it → error); plus `KindIcon` and a URL rule for
  `entity_picture`. Red test: the measured cases. **Standing guard:** a
  test that asserts every `SchemaKey` field go-ha-catalog defines is read
  by `Inspect` (reflect over `hacatalog.SchemaKey`, compare to a list kept
  beside `keys`) — a constraint added to the catalog fails the build here
  before it is silently ignored. Coordinator-only.

### HQ-P1-disc-103 — medium — stripping an impossible state class ends the entity's statistics

- **Where:** `discovery/inspect.go:191-196` (`KindStateClass`: "warning,
  strippable"), `:823-830`; `discovery/contain.go:27-33`
  (`StripWarnings`: "Home Assistant discards or ignores each of them
  anyway, so the document it ends up with is the same").
- **Claim:** Home Assistant does not discard a state class that is
  impossible for the device class: the sensor logs one warning and keeps
  it, and the recorder compiles long-term statistics for every sensor with
  a parseable state class, regardless of the device class. Stripping it is
  therefore not neutral: the entity loses its state class, its statistics
  stop and Home Assistant raises its "state class removed" repair. No
  consumer sets `StripWarnings` today (measured: openccu-loom sets it false
  explicitly, `internal/north/mqtt/discovery_runtime.go:77-89`; the others
  leave it unset), so this is a trap for the next one.
- **Reference:** core `components/sensor/entity.py:549-577` (warning, no
  refusal, the state class stays), `components/sensor/recorder.py:135-157`
  (`_get_sensor_states`: any parseable state class).
- **Measured:** temperature sensor, `°C`, `total_increasing`, `Contain`
  with `StripWarnings` → `Stripped=[{power state_class state_class}]`,
  published without `state_class`. **Inferred (read):** Home Assistant
  would have kept it and its statistics.
- **Fix:** `KindStateClass` stays a warning but is not strippable; the
  `ContainOptions.StripWarnings` doc lists what it strips (unknown keys,
  unknown availability-entry keys) and says why the state class is not
  among them. Red test: the measured case, `Stripped` empty. **Standing
  guard for the class** ("strippable means core drops it"): a table in the
  test pinning, per strippable kind, the core line that drops the key —
  `TestInspectClassifiesEveryKind` extended so a kind marked strippable
  without a row fails. Changes `Contain` semantics: coordinator-only;
  `CHANGELOG.md` line.

### HQ-P1-disc-104 — low — case and coercion differ from core

- **Where:** `discovery/inspect.go:626-639` (`unique_id` read with `str`),
  `:648-653` (device class, exact match), `:769-830` (sensor rules on the
  raw strings); `validate.go:347-355` (same, frozen).
- **Claim:** core lowercases `device_class` on sensor, binary_sensor and
  number and `state_class` on sensor before coercing them into their enums,
  and `cv.string` coerces a non-string `unique_id`. `Inspect` compares the
  raw strings: `device_class "Power"` is an error and `Contain` withholds an
  entity Home Assistant accepts; `state_class "MEASUREMENT"` is reported as
  impossible for its device class; a numeric `unique_id` (via `Extra`) is
  "missing" and withholds the component. Conversely an invalid state class
  (`"totalincreasing"`) is reported only as a strippable warning with the
  text "Home Assistant logs a warning and keeps the entity", while core
  refuses the entity (`STATE_CLASSES_SCHEMA` coercion); the catalog's
  `Sensor.StateClasses` would decide it but is not read.
- **Reference:** core `components/sensor/const.py:568-570`, `:600-602`;
  `components/binary_sensor/const.py:102-104`; `components/mqtt/number.py:88-90`;
  `components/mqtt/sensor.py:80`, `:87` (schema keys); `schemas.py:262`
  (`unique_id: cv.string`).
- **Measured:** the four cases above (withheld / warning / withheld /
  warning only). **Inferred (read):** core's verdicts.
- **Fix:** normalise `device_class`/`state_class` with `strings.ToLower`
  where core's schema has `Lower`; check `state_class` against
  `Sensor.StateClasses` as a component error (`KindStateClass` split into
  "invalid" and "impossible for the device class"); read `unique_id` as
  core coerces it. Red tests: the four cases. **Guard:** the catalog-field
  walk of disc-102 extended by a per-platform note which keys core
  lowercases (read once from core, kept beside the rule). Coordinator-only.

### HQ-P1-disc-105 — low — light and infrared variants

- **Where:** `discovery/inspect.go:664-679` (`keys`: no variant named →
  union, `checkRequired = false`); same in `validate.go:366-383` (frozen,
  documented there as a deliberate choice).
- **Claim:** a light without `schema` is not "no variant": core defaults
  it to `basic` (and lowercases the value), so basic's key set and its
  required `command_topic` apply, and json-only keys are stripped. An
  infrared entity without `schema` is refused (the tag is Required in both
  variants). `Inspect` checks neither. The catalog records the default
  (`schema` default `basic` in every light variant) and infrared's Required
  `schema` (measured in the v0.5.0 table).
- **Reference:** core `components/mqtt/light/schema.py:7-13`,
  `components/mqtt/light/__init__.py:31-41`; `components/mqtt/infrared.py:67`,
  `:77`, `:93`.
- **Measured:** light without `schema` or `command_topic`; light without
  `schema` carrying `brightness: true`; light with `schema: "JSON"`;
  infrared without `schema` — all 0 findings.
- **Fix:** in `Inspect`, take the discriminator's catalog `Default` when
  the key is absent and lowercase it as core does; a missing Required
  discriminator is a `required_key` error. `Validate` stays as it is.
  Red test: the four probes. **Guard:** the light/infrared rows of the
  disc-102 constraint walk (a dispatching platform's discriminator `Default`
  and `Required` must be read). Coordinator-only.

### HQ-P1-disc-106 — low — child devices judged as declared, not as encoded

- **Where:** `discovery/inspect.go:537-582` (`childDevices` walks
  `b.ChildDevices`); `discovery/bundle.go:505-509` (`MarshalJSON` drops a
  child with no component).
- **Claim:** `Bundle.MarshalJSON` leaves a child without components out of
  `child_devices`, so core never sees it; `Inspect` still judges it and
  reports a document error for its missing or duplicate identifier, which
  makes `Contain` refuse the whole device.
- **Reference:** core `components/mqtt/schemas.py:289-295`, `:319-350`
  (checks only the children present in the payload).
- **Measured:** a declared child `{Name: "orphan"}`: encoded document has
  no `child_devices`; `Contain` → unpublishable, "child device 0 has no
  identifier". A used child `c1` and an unused `{c2, c1}`: the encoded
  document carries `c1` once; `Contain` → unpublishable, "declared more
  than once".
- **Fix:** `childDevices` judges the children `MarshalJSON` would emit
  (one shared helper computes "children with components" for both), and
  reports an unused declared child at most as a warning. Red test: the two
  probes publishable. **Guard:** `FuzzContain` gains the property
  "`Publishable()` implies the encoded document passes the
  document checks re-run on the decoded JSON" — inspection of the wire, not
  the struct. Coordinator-only.

### HQ-P1-bound-107 (held)

In `held/phase-1-D-held.md`.

### HQ-P1-data-108 — note — raw values in `Inspect` messages

- **Where:** `discovery/inspect.go:756` (`entity_category %v`), `:863`
  (`%s %v is not a number`), `:872`, `:876`.
- **Claim:** these four messages format a value from the body with `%v`;
  every other message, and all of `ValidateBody`'s, quote with `%q`. A
  control byte in the value reaches `Finding.Message` and `String()`
  unescaped. `Inspect` reads a caller-built bundle (trusted), so this
  matters only for a consumer that copies peer data into `Extra`; the tools
  escape on output since HQ-P0-tool-20.
- **Measured:** `entity_category "conf\x1b[31mig\nX"` and `step
  "\x1b]0;x\a"` appear verbatim in the message.
- **Fix:** `%q` for string values (or `strconv.Quote` on `fmt.Sprint`).
  Red test: the probe's two messages contain no byte below 0x20. Guard: a
  test that runs `Inspect` over the fuzz seed corpus with a control byte in
  every string value and fails on a raw control byte in any message.

### HQ-P1-disc-109 — low — `ValidateBody` judges a per-entity body by the device-document rule

- **Where:** `discovery/validate.go:172-197`, `:317-328`; `ValidateBody`'s
  doc names the per-entity form as its purpose.
- **Claim:** `unique_id` is required in a device document's component
  (`check_unique_id`) but optional in the per-entity form, which is what
  `ValidateBody` exists for and what `hacheck` runs it on. A per-entity
  config without one is accepted by Home Assistant (the entity is not
  editable in the UI) but blocking here, and the check returns before the
  key checks, so nothing else about the body is reported. `ValidateBody` is
  frozen (`TestValidateIsUnchanged`), and the per-entity form — five of six
  consumers' form, `bundle.go:262-264` — has no scoped successor: `Inspect`
  and `Contain` take a `*Bundle` only.
- **Reference:** core `components/mqtt/schemas.py:243` (`Optional(unique_id)`
  in `MQTT_ENTITY_COMMON_SCHEMA`) against `:261-271` (`check_unique_id`,
  device documents only, `:274-279`).
- **Measured:** `ValidateBody(switch, body without unique_id)` → blocking
  "unique_id is required" and no other issue (disc-100 probe).
- **Fix:** the `ValidateBody` doc states that it applies the device form's
  `unique_id` rule (frozen); a new `InspectBody(platform, body,
  InspectOptions)` with per-entity scope (no document level; `unique_id` a
  warning) for the per-entity consumers and `hacheck`. API addition,
  coordinator-only; `CHANGELOG.md` line.

### HQ-P1-test-110 — low — the "unchanged" guard cannot see a verdict change

- **Where:** `discovery/validate_unchanged_test.go:164-201`;
  `discovery/validate_v036_test.go:266-280` (the frozen copy loads the live
  catalog), `:75` (`v036componentBody` encodes with the current
  `Component.MarshalJSON`); doc `discovery/validate.go:85-87`
  ("unchanged since v0.36.0").
- **Claim:** both sides read the same go-ha-catalog tables and the same
  encoder, so the test proves the code is equivalent, not that the verdict
  is. A catalog bump that drops or adds a platform key, or an encoding
  change in `Component`, moves `Validate`'s answer — the thing six
  consumers gate on — with this test green. The plan expected the v0.5.0
  lift might do so (`README.md`, catalog fact); nothing would have shown it.
- **Measured:** the 1 144-bundle `equivalenceCorpus` under v0.4.0 and under
  v0.5.0: identical verdicts (so the lift did not move it, for this
  corpus).
- **Fix:** a golden file of `Validate`'s rendered verdict per corpus entry,
  regenerated by a flag and diffed in the test, so a catalog bump shows its
  verdict changes in the pull request that makes it; the doc says
  "unchanged against the catalog it is built with". Guard: the golden test
  itself, plus a `TestValidateIsUnchanged` sentence naming what it does not
  cover.

### HQ-P1-gen-111 — low — what `generate-check` cannot catch

- **Where:** `Makefile:55-64`; `ci.yml:70-80`; `script/genfields/main.go:49-152`,
  `:200-237`; `discovery/inspect.go:421-451` (hand tables).
- **Claim:** the check proves `gen_fields.go` equals the generator's output
  for the pinned catalog and the current `Component` tags. It cannot see:
  (a) the hand-maintained core tables in `inspect.go` —
  `nonEntityPlatforms` duplicates the catalog's `EntityPlatforms` (v0.5.0
  carries it, `hacatalog.go:138-143`), `configCategoryRefused`,
  `availabilityEntryKeys`, `numberMinStep` — which drift silently on a core
  bump; (b) the Go types of the keys `Component` declares itself (they are
  excluded, `main.go:99`), so `Component.Min *float64` on `text`, whose
  catalog type differs, is never compared; (c) a gofumpt other than the pin
  (the recipe calls a bare `gofumpt`, `Makefile:58`, `:63`; the plan lists
  it as a fact; locally v0.12.0 against the v0.11.0 pin, which happened to
  format identically); (d) an untracked output file — `git diff` compares
  with the index, so a `gen_fields.go` removed from the index passes.
- **Measured:** `make generate-check` green; three generator runs, one
  SHA-256; (d) reproduced in the scratch repository (`git rm --cached`,
  regenerate, `git diff --exit-code` → 0).
- **Fix:** derive `nonEntityPlatforms` from `EntityPlatforms`; move the
  remaining three tables to go-ha-catalog (`inspect.go:421-424` already
  says they belong there) or pin each with a test against the catalog; a
  test comparing each `Component` field's Go type with the catalog type of
  its key on every platform that declares it; `$(GOFUMPT)` in both recipes
  and `git ls-files --error-unmatch discovery/gen_fields.go` before the
  diff. Guard: those tests and the recipe line.

### HQ-P1-disc-112 — note — component ids are not checked

- **Where:** `discovery/inspect.go:410-413` (iterates keys, judges none);
  `discovery/render.go:269-272` (key = `e.Key()`).
- **Claim:** core forms each component's discovery id as
  `"<device object id> <component id>"` and, on an empty device payload,
  splits that id on spaces to find the components to clean up. A component
  id with a space is misparsed and its entity is not removed with the
  device. Inferred (read); no consumer key with a space was looked for.
- **Reference:** core `components/mqtt/discovery.py:662-665`, `:739`,
  `:290-326` (`:317` the split).
- **Fix:** a warning kind for a component id outside `[a-zA-Z0-9_-]`
  (the class core uses for topic ids). Coordinator-only.

### HQ-P1-disc-113 — note — which duplicate is blamed

- **Where:** `discovery/inspect.go:169-175`, `:631-639`.
- **Claim:** `KindUniqueIDDuplicate` is reported on the later key in sorted
  order, "the order the document's JSON carries them in". With child
  devices, core processes every `components` entry before any
  `child_devices` entry, so for a pair split across the device and a child
  `Contain` may withhold the one Home Assistant would keep. Inferred (read).
- **Reference:** core `components/mqtt/discovery.py:635-651`.
- **Fix:** order the duplicate check as `MarshalJSON` emits (device
  components, then each child's), shared helper with disc-106.

### HQ-P1-disc-114 — note — `asFloat` and core's coercion

- **Where:** `discovery/inspect.go:852-897`.
- **Claim:** `strconv.ParseFloat` accepts `"nan"`/`"inf"`; a step of NaN
  passes `step < numberMinStep`, and NaN bounds pass `low > high`. Core's
  `Range(min=1e-3)` on a NaN is, in voluptuous, a refusal; whether
  `probatio` 0.13.0 (`package_constraints.txt:55`) matches is not
  verifiable here. Narrow (a string bound via `Extra`). Inferred.
- **Fix:** treat a non-finite coerced bound as `KindNumberBounds`, as the
  typed path already does (`KindNonFinite`).

### HQ-P1-api-115 — low — `catalog` has no consumer

- **Where:** `catalog/catalog.go` (whole package).
- **Claim:** none of the nine consumers imports `sukramj.dev/go-hamqtt/catalog`
  (measured: `grep` for the import path over the nine exports). Its doc
  argues for it as the place catalogue defaults and operator overrides
  meet; openccu-loom, its stated source, keeps its own rule table
  (`internal/north/mqtt/entity_descriptions_table.go`). Rows data-116 and
  doc-117 show it is also not exercised against a real pipeline.
- **Fix:** an owner decision (wizard): keep and fix (data-116, doc-117),
  or move it out of the module before v0.42.0 (decision 57; an API break
  with a `CHANGELOG.md` line).

### HQ-P1-data-116 — low — overlay pointers are shared

- **Where:** `catalog/catalog.go:355-372` (`d.Enabled = o.Enabled`,
  `Precision`, `Min`, `Max`, `Step`, `Options`, `Multiplier`), `:382-387`
  (`Extra` values).
- **Claim:** every description a rule matches receives the rule's own
  pointer, so one entity's in-place change reaches every other entity the
  rule matched, on every device, and the rule itself. The `Multiplier`
  doc invites exactly that write ("the consumer's value layer reads
  Multiplier when it renders the value and the bounds"). `Static` clones
  templates per call, but `Description.Clone` copies these pointers too
  (`model/description.go:372-402`, unit M).
- **Measured:** one rule with `Max: &10`, two entities enriched,
  `*a.Desc().Max *= 100` → `b.Max = 1000`, the rule's `Max = 1000`.
- **Fix:** `applyTo` copies: `new(*o.Max)` and an `Enum` deep copy as
  `Description.Clone` does for `Options`. Red test: the probe. Guard: a
  reflection test over `Overlay` that fails for a pointer or reference
  field `applyTo` does not copy.

### HQ-P1-doc-117 — low — rule suppression is a second mechanism and leaks into the payload

- **Where:** `catalog/catalog.go:142-145` ("the same mechanism a composite
  entity uses … one suppression concept, not two"), `:208-264`
  (`SuppressKey`, `Suppressed`, `Filter`), `:376-381`.
- **Claim:** a composite hides entities through `model.Suppressor`, which
  `Render` applies (`discovery/render.go:264`); a rule writes an `Extra`
  marker that only `catalog.Filter` acts on. Without `Filter`, a suppressed
  entity is rendered, and the marker itself is published — also for
  `Suppress: new(false)`, which writes the key with `false`.
  `Validate` then reports `"hamqtt:suppress"` as a blocking unknown key, so
  a consumer that gates on `Validate` withholds the device.
- **Measured:** `Rules{{Set: Overlay{Suppress: new(false)}}}`, `Enrich`,
  `Render` → component carries `"hamqtt:suppress":false`; `Validate` →
  `x: "hamqtt:suppress" is not a valid key for platform "sensor"`.
- **Fix:** the doc says what it is (a marker that `Filter` must run
  before `Render`), `Suppress: false` deletes the marker instead of writing
  it, and `Render` refuses or drops `SuppressKey`. Red test: the probe.
  API/doc change, coordinator-only.

### HQ-P1-cite-118 — low — core references drifted at 2026.11.3

- **Where (examples):** `discovery/inspect.go:21-24` ("core 2026.10.0b2 …
  exercised against the real schemas of that checkout"), `:28-29`
  (`discovery.py:296-314`, `schemas.py:214-227`), `:35` (`schemas.py:199-211`),
  `:41-42` (`entity.py:314-347`), `:48-49`, `:193`, `:221-223`
  (`sensor/__init__.py:…`), `:200` (`sensor.py:109-125`), `:229`
  (`sensor/__init__.py:305-313`); `validate.go:88-94`, `:426`;
  `bundle.go:76`, `:394`, `:453`, `:467` (core 2026.11.1).
- **Claim:** at 2026.11.3 the sensor entity code lives in
  `components/sensor/entity.py` (the check at `:549-577`, the config
  refusal at `:234-238`), `DEVICE_DISCOVERY_SCHEMA` is `schemas.py:297-311`,
  `check_unique_id` `:266-271`, `_parse_device_payload` `discovery.py:329-378`,
  the per-entity setup `entity.py:394-440`; `entity_category: config` on
  sensor and binary_sensor is now a schema refusal
  (`components/mqtt/util.py:353-363`, `sensor.py:90`), not an add-time one
  — same scope, different reason. Core also replaced voluptuous with
  `probatio` (every schema module imports it), so the header's claim that
  each classification was exercised against core's schemas is a claim about
  a different validator library; disc-100's and disc-114's inferences rest
  on it.
- **Measured:** each line read in the pinned tree.
- **Fix:** phase 3 cite re-reads every reference (decision 59); this row
  adds one item: re-exercise the classifications against 2026.11.3 with
  `probatio` before the header repeats the claim, or drop the claim.

### HQ-P1-disc-119 — note — core warnings `Inspect` does not report

- **Claim:** core drops a `via_device` that names one of the device's own
  identifiers (warning, `schemas.py:143-160`), and rewrites a
  `default_entity_id` of another domain to the entity's own domain
  (warning, `components/mqtt/entity.py:1870-1885`); a seed without a dot
  yields `unnamed_device` (`partition(".")` with an empty object id,
  `helpers/entity.py:152-174`). `Render` always writes `<platform>.<seed>`
  (`render.go:449-451`), so only `Extra` and a hand-built component reach
  either. Inferred (read).
- **Fix:** two warning kinds, documented with these lines.
