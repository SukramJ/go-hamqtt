# Phase 3 — unit C (citations)

- **Unit:** C — every Home Assistant core citation and every go-ha-catalog /
  go-mqtt version claim (decision 59). IDs `HQ-P3-cite-100..` /
  `HQ-P3-disc-1xx`.
- **HEAD:** `34b5ee9` (`review/p3`, origin/main after #66). Read-only; this
  file is the only repository write.
- **Core:** the pinned export `SCRATCH/core/homeassistant` (tag 2026.11.3,
  `homeassistant/const.py:24-26` = 2026 / 11 / "3"; sha256 `94b1beb1…`).
  Other core tags were read only through `git -C ../core show <tag>:<path>`
  for version-boundary claims (2026.8.0, 2026.9.0, 2026.10.0b2, 2026.10.4,
  2026.11.0b0, 2026.11.0).
- **Siblings:** go-ha-catalog v0.5.0 and go-mqtt v1.9.0 in the module cache;
  the nine consumer exports under `SCRATCH/consumers`.

## What was read and measured

- **Input:** the coordinator's `SCRATCH/p3/cites.tsv` (278 citations, 265
  resolved, 13 BEYOND).
- **Method:** a probe (`SCRATCH/p3/C-probe/dump.py`) printed each of the
  278 rows: the citing sentence (four lines of source) next to the cited
  core lines. I read **all 278**, not a sample: 2 468 lines of dump. On top
  of that I read by hand the secondary references the script does not
  extract (`:683`, `:735`, `:735-736`, `:361-362`, `:604-611`, `:845-858`,
  `:854` in `discovery.py`; `:205-211`, `:209`, `:299`, `:297-311`,
  `:325-328`, `:218`, `:262` in `schemas.py`; `sensor/const.py:600-602`;
  `binary_sensor/const.py:102-104`, which is wrapped across two lines;
  `config_validation.py:826-852` / `:826-847`; `mqtt/const.py:365-370`;
  `device_registry.py:1543-1570`). All of those hold.
- **Repository files read:** `discovery/inspect.go` (1 356 lines, header and
  every comment with a citation), `discovery/inspect_test.go` (536),
  `discovery/document.go` (627), `README.md` §"Validation and containment",
  `docs/open-items.md` (52), `discovery/validate_verdicts_test.go`,
  `discovery/validate_unchanged_test.go:20-60`, `:155-230`,
  `publisher/publisher.go:610-700`, `publisher/birth.go:195-235`, and
  `discovery/bundle.go`, `model/device.go`, `CHANGELOG.md` around each
  citation.
- **Measured:** 78 of the 278 citations do not hold at 2026.11.3 (the full
  table is at the end). By kind of file:

  | File | non-holding | kind |
  | --- | --- | --- |
  | `discovery/inspect_test.go` (`inspectCases` names) | 29 | test labels |
  | `discovery/testdata/validate_verdicts.golden` | 26 | the same labels, copied |
  | `CHANGELOG.md` (released 0.38.0, 0.37.0, 0.2.0) | 7 | history |
  | `README.md` | 6 | user doc |
  | `discovery/child_devices_test.go`, `contain_test.go`, `validate_unchanged_test.go`, `phase3_additions_test.go`, `document_value_test.go`, `publisher/contain_test.go` | 8 | test comments |
  | `model/device.go:210`, `discovery/inspect.go:467` | 2 | production doc comments |

  **No production check, refusal, coercion or discovery key relies on a
  citation that does not hold.** The 87 citations in `discovery/inspect.go`,
  the 20 in `document.go`, the 7 in `core_values.go` and 7 in
  `inspect_core.go`, and everything under `publisher/`, `internal/dump`,
  `cmd/` hold at 2026.11.3, except the off-by-one at `inspect.go:467`.
- **Measured:** 191 of 278 citations have no `2026.11.3` within ±4 lines.
  `inspect.go:21-27` and `core_values.go` carry a file-level pin note. The
  stale ones are almost all in files without such a note
  (`inspect_test.go` 37/37, the golden 33/33, `constraints_test.go` 15/15).
  For the stale citations in `inspectCases`, I measured that they are the lines
  at **2026.10.0b2** (`git show 2026.10.0b2:…/schemas.py` lines 123-130 =
  `validate_device_has_at_least_one_identifier`, 199-204 = `check_unique_id`,
  207-211 = `_COMPONENT_CONFIG_SCHEMA`; `entity.py:324-330` = the discovery
  schema call; `helpers/entity.py:212` = `ENTITY_CATEGORIES_SCHEMA`;
  `sensor/__init__.py:305/612/620` = the three add-time and state-time
  checks; `binary_sensor/__init__.py:76`). The table's header says so
  (`inspect_test.go:73-74`, "(2026.10.0b2)"), and that header is itself
  out of date under decision 59.

## Findings

| ID | Sev | `file:line` | Claim | Evidence | Proposed fix | Guard |
| --- | --- | --- | --- | --- | --- | --- |
| HQ-P3-cite-100 | low | `README.md:360-369` | The consumer-facing "Validation and containment" table is "read off core 2026.10.0b2". All six citations in it fail at 2026.11.3. Three point at the wrong construct: `schemas.py:123-156` starts in the availability schema's tail. `discovery.py:304-313` is `_generate_device_config`, the device-cleanup generator, not where the schema is applied. `entity.py:324-347` is `_async_add_discovered_entity`, the discovery ack, not the per-entity schema refusal. Three are BEYOND (`sensor/__init__.py`, `binary_sensor/__init__.py`). The substance also drifted: `entity_category: config` on sensor / binary_sensor is a **schema refusal** at 2026.11.3 (`mqtt/util.py:353-365`, used at `mqtt/sensor.py:90`, `mqtt/binary_sensor.py:63`), not "what the entity itself rejects when added". The "whole document" row lists only the device identifier, platform and unique_id. It leaves out what `DEVICE_DISCOVERY_SCHEMA` + `validate_device_discovery_components` also refuse the whole document for (`schemas.py:297-311`, `:319-350`): a missing or bad `origin` (`:213-221`, `:304`), a bad document-level shared option (`:305-309`), `child_devices` problems, duplicate component ids. | measured: the core lines (table rows 8-13); `inspect.go:21-60` states the 2026.11.3 truth correctly. | Rewrite the table against 2026.11.3, citing the same lines `inspect.go:28-60` cites: whole document `schemas.py:133-140, 193-221, 266-279, 297-350`, applied at `discovery.py:364-373`; one entity `mqtt/entity.py:394-439` (`:434-436`); `entity_category: config` → `mqtt/util.py:353-365` (`sensor.py:90`, `binary_sensor.py:63`); "it logs" → `sensor/entity.py:547-572`. Header: "read at core 2026.11.3". | the cite-check guard (§ Guard) |
| HQ-P3-cite-101 | low | `discovery/inspect_test.go:73-74`, `:82-336`, `:417`, `:474`, `:503`; mirrored in `discovery/testdata/validate_verdicts.golden` (26 label lines) | `inspectCases` names carry 2026.10.0b2 lines (header "(2026.10.0b2)") and three "at 2026.11.1" lines. At 2026.11.3, 29 of its 37 citations fail: 20 are shifted or point at another construct (e.g. "missing unique_id … (mqtt/schemas.py:199-204)" now lands on device-schema validators; "device without identifier (mqtt/schemas.py:123-130)" on `_MQTT_AVAILABILITY_SCHEMA`; "empty components … (mqtt/schemas.py:217-219)" on the origin schema; "entity_category outside the enum (helpers/entity.py:212)" on `get_device_class_or_undefined`), 5 are BEYOND, and 1 is the wrong file: "undeclared device class fails the platform's Coerce (mqtt/sensor.py:79)" edits a **binary_sensor** (`door`), so it should be `mqtt/binary_sensor.py:55`. The two `entity_category config` case names also state a superseded mechanism ("… when added"). | measured: rows 177-213 of the table; the old lines checked at tag 2026.10.0b2. The verdicts are unaffected: each case's expected scope and severity still matches 2026.11.3 (re-read per case). | Rename the 29 cases with the corrected citations "at 2026.11.3". Change "when added" to "refused by the platform schema". Change the header to 2026.11.3. Then `go test ./discovery -run TestValidateVerdictsAreGolden -update-verdicts`. See item 2 below for what that touches. | cite-check guard |
| HQ-P3-cite-102 | low | `discovery/child_devices_test.go:44`, `:136`; `discovery/phase3_additions_test.go:348-349`; `model/device.go:207-211`; `discovery/contain_test.go:80`, `:110`; `discovery/validate_unchanged_test.go:216`; `publisher/contain_test.go:20` | Test and doc comments cite 2026.11.1 / "2026.10" lines that moved. One is in exported documentation: `model/device.go:210` (`ChildDevice`) cites `schemas.py:141-148 at core 2026.11.1`, which at 2026.11.3 is `remove_self_referencing_via_device`. `publisher/contain_test.go:20` explains the fixture by the add-time check (`sensor/__init__.py:305-313 in core 2026.10`). At 2026.11.3 the schema refuses it first. The outcome (the entity is refused) is unchanged. | measured, table rows 24, 25, 42, 43, 214, 258, 262, 265 | `child_devices_test.go:44` → `schemas.py:289-311`. `:136` → `:282-287`. `phase3_additions_test.go:348` and `model/device.go:210` → `:163-170 at core 2026.11.3`. `contain_test.go:80` → `sensor/entity.py:538-545`. `:110` → `schemas.py:266-271`. `validate_unchanged_test.go:216` → `:266-271`. `publisher/contain_test.go:20` → `mqtt/util.py:353-365, mqtt/sensor.py:90 at core 2026.11.3`. | cite-check guard |
| HQ-P3-cite-103 | note | `discovery/inspect.go:467`; `discovery/document_value_test.go:46` | `cv.configuration_url … (schemas.py:219)`: line 219 is the closing `}`; the `support_url` validator is `:218` (`inspect.go:156` already cites `:218` correctly). | measured | `:219` → `:218`. | cite-check guard |
| HQ-P3-cite-104 | low | `docs/open-items.md:31`, `:33`; `README.md:361` | `open-items.md:31` says the hand tables stay "because go-ha-catalog v0.3.0 has no table for them". The pin is v0.5.0, and `nonEntityPlatforms` is listed although it has been derived from the catalog since `009bd06` (`inspect.go:607-611`, "Derived from the catalog's two lists"). `:33` says the add-time rules were "classified by reading core 2026.10.0b2". At 2026.11.3 the `entity_category` rule is a schema rule (`util.py:353-365`), and the reading is now 2026.11.3 (`inspect.go:21-27`). | measured: `go.mod:6`, `inspect.go:564` ("go-ha-catalog v0.5.0 (snapshot 2026.11.3) carries no table …") | `:31`: v0.5.0, drop `nonEntityPlatforms`, keep `configCategoryRefused`, `availabilityEntryKeys`, `numberMinStep` (and name `discriminatorLower`, `deviceClassExact`, which are hand tables too). `:33`: "read at 2026.11.3, run only at 2026.10.0b2"; move `entity_category` to the schema rules. | version-pin test (§ Guard, part a) |
| HQ-P3-disc-105 | low | `publisher/publisher.go:621-640` (`Publish`), `:777` (`PublishBundle`); core `components/mqtt/discovery.py:728-757` | Core handles a device document by looping over its components. As soon as one component's discovery hash is still **pending** (its entity is being added, `entity.py:326-339`), it queues *that* component's payload and **`return`s** (`discovery.py:749-757`). Every later component of the same message is dropped, with a debug log only. So a document that changes while Home Assistant is still adding the previous version's entities is applied only in part. This module's dedup gate (`publisher.go:654-657`) then records the changed bytes as published, and an identical retry publishes nothing. The lost component change appears only on the next byte-changed publish or on a birth replay (`Republish`, which bypasses the gate, `publisher.go:1609`). Nothing in `publisher/` or the README tells a consumer this. A birth replay of identical bytes during Home Assistant's own startup is harmless: the queued identical payload is a no-op. | core read at 2026.11.3 (measured). Effect on a consumer: **inferred**, not run. The window is the entity add time, normally short and long during Home Assistant's startup. | Document it on `PublishBundle`/`Publish`: a document changed within Home Assistant's add window of its previous version may be applied in part (`discovery.py:749-757` at 2026.11.3); the birth replay cures it. Optionally `hadoctor` could flag two different payloads on one device topic within N ms. A code fix (a settle delay) is not proposed: the pending state is not observable from the broker. | the doc comment with its citation, kept current by the cite-check |
| HQ-P3-cite-106 | note | `SCRATCH/p3/citecheck.py` (coordinator tool) | The script extracts only the first `file.py:a-b` of each match. It misses the secondary `:NNN` references (≈ 30 in the tree) and a range wrapped across a comment line (`inspect.go:586-587` `binary_sensor/const.py:` / `102-104`). It also cannot see a range that exists but names the wrong construct, which is 52 of the 78. | measured: secondary references read by hand, all hold | Take both into the committed guard (§ Guard): resolve `:NNN` against the last named file, join wrapped lines, and fingerprint the cited lines. | — |
| HQ-P3-cite-107 | note | `CHANGELOG.md:617`, `:648`, `:650`, `:654`, `:2988`, `:2990` | Released entries (0.38.0, 0.37.0, 0.2.0) cite core lines that moved (e.g. `:617` `entity.py:1153-1187` is now `:1355-1390`; `:648`/`:650` as README). These are history. The CHANGELOG's own rule is that a released entry is history and is not silently rewritten (`CHANGELOG.md:8`). | measured | none; the guard must skip released sections | guard excludes `## [x.y.z]` sections |

No held finding.

## Item 2 — the 13 BEYOND citations

`sensor/__init__.py` (158 lines) and `binary_sensor/__init__.py` (68) at
2026.11.3 now re-export; the entity code moved to `sensor/entity.py` and
`binary_sensor/entity.py`. Where each construct lives at 2026.11.3:

| Old citation (2026.10.0b2 lines) | Construct | At 2026.11.3 | Rows |
| --- | --- | --- | --- |
| `sensor/__init__.py:620-645` | invalid state class for the device class: log once, keep | `sensor/entity.py:547-572` | 5, 13, 210 |
| `sensor/__init__.py:612-618` | non-numeric device class with a unit raises | `sensor/entity.py:538-545` | 42, 199, 233 |
| `sensor/__init__.py:305-313` | `entity_category: config` raises at add | `sensor/entity.py:234-238`, **but no longer reached**: the MQTT schema refuses it first (`mqtt/util.py:353-365` at `mqtt/sensor.py:90`) | 11, 200, 241, 265 |
| `binary_sensor/__init__.py:76-83` | the same for binary sensors | `binary_sensor/entity.py:38-42`, not reached; schema `mqtt/util.py:353-365` at `mqtt/binary_sensor.py:63` | 12, 201, 216 |

**Frozen text?** None of this citation text is part of a verdict string:

- In `validate_verdicts.golden`, every citation sits on a *label* line.
  The label is `"inspect: " + tc.name` (`validate_unchanged_test.go:35-38`),
  the name of an `inspectCases` entry. The verdict lines (`\tissue …`,
  `\twarning …`) come from `Validate` and carry no citation: measured,
  `grep -P '^\t.*\.py'` on the golden finds 0 lines. No `Errorf`, `Sprintf` or
  `New` in production code contains a `.py:` either.
- `TestValidateIsUnchanged` uses the same names only as `t.Run` subtest names.
  It compares results against the frozen v0.36.0 implementation, not names
  (`validate_unchanged_test.go:166-201`).
- Renaming the cases therefore changes 26 label lines of the golden, which
  `-update-verdicts` regenerates (`validate_verdicts_test.go:31`, `:61-65`).
  The verdict lines stay identical, so the golden diff shows only label
  renames. Neither the frozen `Validate` nor its messages are touched.
- **Consumers:** none matches on this text. I grepped `SCRATCH/consumers`
  for `mqtt/schemas.py`, `sensor/__init__.py`, `validate_verdicts` and
  `strings.Contains` on `Issues`/`Warnings`/`err.Error()`. No consumer test or
  code matches a go-hamqtt verdict or label. Two consumers carry the *same*
  stale core citations in their own comments:
  `go-homeconnect2mqtt/internal/hass/payload.go:350-351`, `:660-662` and
  `openccu-loom/internal/north/mqtt/entity_descriptions.go:29`. That is a
  lift-wave note, not a fix here (decision 58).

## Item 3 — foreign version strings (`.go`/`.md`, notes and released CHANGELOG excluded)

| Where | Says | Verdict |
| --- | --- | --- |
| `discovery/bundle.go:78`, `:401`; `model/device.go:207` | "core before 2026.11.0" / "from core 2026.11.0" (child devices) | **Legit boundary, verified.** At 2026.10.4 there is no `CONF_CHILD_DEVICE(S)` in `mqtt/const.py` or `schemas.py`, and `DEVICE_DISCOVERY_SCHEMA` is strict (no `extra=`; it uses `MQTT_ENTITY_DEVICE_INFO_SCHEMA`), so the key refuses the whole document. 2026.11.0b0 and 2026.11.0 carry both keys (`schemas.py:136`, `:170`, `const.py:272-273`). Keep. |
| `discovery/inspect.go:25` | "exercised against real schemas only at 2026.10.0b2 (`a2ebb12561f`)" | **Legit history.** `git describe --contains a2ebb12561f` = 2026.10.0b2. The paragraph states that 2026.11.3 is read, not run. Keep. |
| `discovery/inspect_test.go:74`, `:474` | "(2026.10.0b2)" | Re-cite to 2026.11.3 (HQ-P3-cite-101). `:474` held at 2026.10.0b2 (`sensor/const.py:556-561` there); at 2026.11.3 it is `:561-566`. |
| `discovery/inspect_test.go:102`, `:116`, `:124`; golden `:6`, `:7`, `:9`; `child_devices_test.go:44`, `:136`; `phase3_additions_test.go:349`; `model/device.go:211` | "at 2026.11.1" | Re-cite to 2026.11.3 (HQ-P3-cite-101, -102). |
| `publisher/contain_test.go:20` | "in core 2026.10" | Re-cite (HQ-P3-cite-102). |
| `README.md:361`; `docs/open-items.md:33` | "core 2026.10.0b2" | Re-cite (HQ-P3-cite-100, -104). |
| `discovery/bundle.go:171` | "`object_id` is not a legal discovery key … as of Home Assistant 2026.9" | True at 2026.11.3 (no `OBJECT_ID` in `components/mqtt/*.py`; already absent at 2026.8.0, which has `CONF_DEFAULT_ENTITY_ID` at `schemas.py:185`). Suggest "as of core 2026.11.3". note only. |
| `cmd/hadoctor/runtime.go:136`, `runtime_test.go:14`, `publisher/legacy_topic_test.go:225`, `publisher/publisher.go:735` | "a live Home Assistant 2026.9 instance" | **Legit**: dated measurements of a live instance, not citations. Keep. |

The 2026.9.4 / 2026.10.4 / 2026.11.0-as-a-citation strings that the plan
counted at the baseline are gone from `.go` files (fixed in phases 1-2); 80
mentions of 2026.11.3 remain.

## Item 4 — sibling version claims

| Where | Claim | Verdict |
| --- | --- | --- |
| `go.mod:6-7` | go-ha-catalog v0.5.0, go-mqtt v1.9.0 | pin |
| `discovery/gen_fields.go:6` | "go-ha-catalog snapshot 2026.11.3 (2026.11.3)" | holds: `hacatalog.go:36`, `:42` at v0.5.0 |
| `discovery/inspect.go:564`, `catalog_once_test.go:16` | go-ha-catalog v0.5.0 | holds |
| `CHANGELOG.md:300-313` (Unreleased) | v1.9.0 (was v1.8.0), v0.5.0 (was v0.4.0) | holds |
| `publisher/sweep.go:561`, `fake_test.go:117` | go-mqtt v1.9.0 `pump.go:906-923` | holds: the identifier-less branch matches only unstamped subscriptions |
| `publisher/command_start_test.go:17` | go-mqtt v1.9.0 `publish.go:453-472` (re-subscribed on reconnect) | holds: the `Unsubscribe` doc, `:461-464` |
| `publisher/command.go:337`, `:536`; `gomqtt/gomqtt.go:176`; `command_test.go:1655`, `:1777`, `:2319` | go-mqtt v1.5.0 / v1.5.1 boundaries | holds: go-mqtt `CHANGELOG.md` at v1.9.0, `[1.5.0]` adds subscription identifiers, `[1.5.1]` fixes the identifier-less match against stamped subscriptions |
| `docs/open-items.md:31` | go-ha-catalog v0.3.0 | **stale** (HQ-P3-cite-104) |
| `ci.yml:40`, `Makefile:40` | `GOVULNCHECK_VERSION v1.8.0` | not go-mqtt (the govulncheck tool) |

No v0.4.0 / v1.8.0 remnant outside history and `go.sum`.

## Carried items: outcome

- **HQ-P0-cite-20** — `discovery.py:75-78` (`TOPIC_MATCHER`) and `:604-615`
  (the illegal-topic warning) hold at 2026.11.3. The old `inspect.go:418` is
  now `inspect.go:112-114`, also holding. The test name
  `inspect_test.go:82` holds. **Closed.**
- **HQ-P1-cite-50** — `publisher.go:208-213` cites `entity.py:1355-1390`
  (the discovery-topic check; it aborts with a warning and
  `send_discovery_done` at `:1389-1390`) and the empty-payload branch at
  `:1393`. Both hold. The released `CHANGELOG.md:617` (0.38.0) still says
  `:1153-1187`; that is history (HQ-P3-cite-107). **Closed.**
- **HQ-P1-cite-118 substance notes:**
  - `entity_category: config` as a schema refusal is stated correctly in
    `inspect.go:248-254` and `:568-573` (`util.py:353-365`; `sensor.py:90`;
    `binary_sensor.py:63`; only these two platforms use it, grep measured).
    It is **not** carried into `README.md:367`, the `inspectCases` names,
    or `publisher/contain_test.go:20` (HQ-P3-cite-100, -101, -102).
  - `validate_device_discovery_components` is documented and cited
    correctly (`inspect.go:34`, `:139`; `document.go:363`;
    `bundle.go:394`: `schemas.py:319-350`). Holds.
  - Core's early return on a pending discovery hash (`discovery.py:749-757`):
    not accounted for by this module → **HQ-P3-disc-105** (low). The publisher
    dedup gate makes a lost partial update stick until a birth replay. A
    birth replay of identical bytes is harmless.
- **HQ-P1-gen-111** — the hand tables re-read at 2026.11.3:
  - `configCategoryRefused` = {sensor, binary_sensor}: holds. Only
    `mqtt/sensor.py:90` and `mqtt/binary_sensor.py:63` use
    `entity_category_without_config`.
  - `availabilityEntryKeys` = topic, payload_available,
    payload_not_available, value_template: holds (`schemas.py:112-122`).
  - `numberMinStep` = 1e-3: holds (`number.py:98-100`).
  - Also re-read, the other two hand tables:
    - `discriminatorLower` = {light}: holds (`light/schema.py:7-13`;
      infrared's `schema` is matched exactly, `infrared.py:67`, `:77`).
    - `deviceClassExact` = {humidifier}: holds (`humidifier.py:132-136`).
      Every other MQTT device-class schema lowercases: `sensor/const.py:568-570`,
      `binary_sensor/const.py:102-104`, `number.py:88-90`,
      `cover/const.py:99`, `switch/const.py:26`, `button/const.py:29`,
      `update/const.py:67`, `valve/const.py:54`, `mqtt/event.py:54`.
  - `nonEntityPlatforms` is derived from the catalog now (`inspect.go:607-611`).
  - **Closed.** Only `docs/open-items.md:31` still describes the old set
    (HQ-P3-cite-104).

## Guard — one standing guard against citation rot

CI cannot fetch core, so the guard has two halves:

- **(a) In CI, no core needed: `TestCoreCitationsArePinned`** (in
  `discovery`, or `internal/citecheck`):
  - It walks the tracked `.go`, `.md` and `.golden` files outside `notes/`
    and the released sections of `CHANGELOG.md`.
  - It extracts every `<path>.py:<a>[-b]`, including `:NNN` follow-ons and
    a range wrapped across comment lines.
  - It requires each citation either to carry `2026.11.3` within its sentence
    or to sit in a file whose header carries a pin note
    (`// core citations in this file: 2026.11.3`).
  - It requires every such pin to equal `hacatalog.SnapshotVersion`.
  - A catalog bump to a new snapshot then turns every pin red until someone
    re-reads, which is the decision-59 rule made mechanical. It also forbids
    the "2026.11.1"/"2026.10.0b2" drift found here, which comes from
    unversioned citations in files without a pin (191 of 278 today).
  - Cost: one mechanical pass adding pin headers to ~20 files.
- **(b) Manually, against a pinned core export: `make cite-check
  CORE=<path to a git archive of the tag>`.**
  - It runs a committed `script/citecheck` (Go, like the generator).
  - It refuses if `homeassistant/const.py` MAJOR/MINOR/PATCH ≠ the pin.
  - It resolves every citation as (a) extracts it, and compares a
    **fingerprint** of the cited lines (first non-blank line, or a sha of
    the range) with a committed `testdata/core_citations.tsv`.
  - File and line existence alone would have caught 13 of the 78; a
    fingerprint catches the 52 "right lines, wrong construct" ones on the
    next bump.
  - Run it in each core / catalog bump PR. The PR template or `CLAUDE.md`
    "Things that will bite" names it.

Weighing: (a) alone is cheap and CI-enforced but cannot tell a wrong line.
(b) alone needs discipline. Together they make a bump fail loudly in CI (a)
and give the re-reader a precise list (b). I recommend both, with (a) as the
standing guard per decision 59. Also pin "core 2026.11.3" in `CLAUDE.md`
next to `:130-134`, which today names core without a version.

## Summary

| Severity | Count | IDs |
| --- | --- | --- |
| high | 0 | — |
| medium | 0 | — |
| low | 5 | cite-100, cite-101, cite-102, cite-104, disc-105 |
| note | 3 | cite-103, cite-106, cite-107 |
| held | 0 | — |

Carried: HQ-P0-cite-20 closed; HQ-P1-cite-50 closed; HQ-P1-cite-118 →
substance partly carried (README, test names, contain fixture: cite-100/101/102)
and the pending-hash note became disc-105; HQ-P1-gen-111 closed (tables hold,
`open-items.md` stale: cite-104).

## Appendix — every citation, verdict and correction (2026.11.3)

Row numbers are the 0-based rows of `SCRATCH/p3/cites.tsv`. "holds" means
the construct the sentence names is at those lines.

| # | citation | where | verdict | corrected at 2026.11.3 |
| --- | --- | --- | --- | --- |
| 0,264 | `components/mqtt/const.py:315` | `CHANGELOG.md:328`, `publisher/birth.go:210` | holds | — |
| 1 | `components/mqtt/entity.py:1153-1187` | `CHANGELOG.md:617` | shifted (history, 0.38.0) | `mqtt/entity.py:1355-1390` |
| 2 | `components/mqtt/schemas.py:194-227` | `CHANGELOG.md:648` | wrong construct, partly (history, 0.37.0) | `schemas.py:193-221 (device, origin), :266-279 (platform, unique_id)` |
| 3 | `discovery.py:304-313` | `CHANGELOG.md:648` | wrong construct: `_generate_device_config` (history) | `discovery.py:364-373` |
| 4 | `components/mqtt/entity.py:324-347` | `CHANGELOG.md:650` | wrong construct: `_async_add_discovered_entity` (history) | `mqtt/entity.py:394-439 (:434-436)` |
| 5 | `sensor/__init__.py:620-645` | `CHANGELOG.md:654` | file moved (history) | `sensor/entity.py:547-572` |
| 6 | `components/mqtt/schemas.py:194-227` | `CHANGELOG.md:2988` | wrong construct, partly (history, 0.2.0) | `schemas.py:193-221, :266-279` |
| 7 | `components/mqtt/entity.py:324-347` | `CHANGELOG.md:2990` | wrong construct (history, 0.2.0) | `mqtt/entity.py:394-439` |
| 8 | `components/mqtt/schemas.py:123-156` | `README.md:366` | wrong construct (123-132 is the availability schema tail) | `schemas.py:133-140 (identifier); with ", 199-227": :193-221, :266-279` |
| 9 | `discovery.py:304-313` | `README.md:366` | wrong construct: `_generate_device_config` | `discovery.py:364-373` |
| 10 | `components/mqtt/entity.py:324-347` | `README.md:367` | wrong construct: `_async_add_discovered_entity` | `mqtt/entity.py:394-439 (:434-436)` |
| 11 | `sensor/__init__.py:305-313` | `README.md:367` | file moved, mechanism changed | `mqtt/util.py:353-365 used at mqtt/sensor.py:90 (sensor/entity.py:234-238 not reached)` |
| 12 | `binary_sensor/__init__.py:76-83` | `README.md:367` | file moved, mechanism changed | `mqtt/util.py:353-365 used at mqtt/binary_sensor.py:63 (binary_sensor/entity.py:38-42 not reached)` |
| 13,210 | `sensor/__init__.py:620-645` | `README.md:369`, `discovery/inspect_test.go:417` | file moved | `sensor/entity.py:547-572` |
| 14,16 | `components/mqtt/discovery.py:125-140` | `cmd/hacheck/parity_test.go:41`, `cmd/hadoctor/replay_test.go:96` | holds | — |
| 15,17 | `components/mqtt/entity.py:1892-1895` | `cmd/hadoctor/main.go:152`, `cmd/hadoctor/replay_test.go:120` | holds | — |
| 18,74 | `components/mqtt/discovery.py:395-418` | `cmd/hadoctor/shared_options_test.go:12`, `discovery/document_test.go:109` | holds | — |
| 19 | `components/mqtt/schemas.py:193-211` | `discovery/bundle.go:76` | holds | — |
| 20 | `components/mqtt/schemas.py:319-350` | `discovery/bundle.go:394` | holds | — |
| 21 | `components/mqtt/schemas.py:289-295` | `discovery/bundle.go:453` | holds | — |
| 22 | `components/mqtt/discovery.py:635-651` | `discovery/bundle.go:467` | holds | — |
| 23 | `components/mqtt/schemas.py:300-302` | `discovery/bundle.go:479` | holds | — |
| 24 | `components/mqtt/schemas.py:265-289` | `discovery/child_devices_test.go:44` | shifted (named 2026.11.1) | `schemas.py:289-311` |
| 25 | `components/mqtt/schemas.py:257-263` | `discovery/child_devices_test.go:136` | shifted (named 2026.11.1) | `schemas.py:282-287` |
| 26,139 | `schemas.py:91-111` | `discovery/constraints_test.go:28`, `discovery/inspect.go:274` | holds | — |
| 27 | `schemas.py:108` | `discovery/constraints_test.go:48` | holds | — |
| 28 | `light/schema_json.py:116-118` | `discovery/constraints_test.go:55` | holds | — |
| 29 | `config_validation.py:451-458` | `discovery/constraints_test.go:75` | holds | — |
| 30 | `config_validation.py:826-847` | `discovery/constraints_test.go:82` | holds | — |
| 31,155,167 | `sensor/const.py:568-570` | `discovery/constraints_test.go:89`, `discovery/inspect.go:586`, `discovery/inspect.go:1168` | holds | — |
| 32,163 | `schemas.py:243` | `discovery/constraints_test.go:104`, `discovery/inspect.go:798` | holds | — |
| 33,117 | `sensor/const.py:600-602` | `discovery/constraints_test.go:113`, `discovery/inspect.go:210` | holds | — |
| 34 | `light/schema.py:7-13` | `discovery/constraints_test.go:120` | holds | — |
| 35,153 | `infrared.py:67-93` | `discovery/constraints_test.go:156`, `discovery/inspect.go:580` | holds | — |
| 36 | `discovery.py:317-320` | `discovery/constraints_test.go:165` | holds (in `_generate_device_config`) | — |
| 37,175 | `schemas.py:143-160` | `discovery/constraints_test.go:173`, `discovery/inspect_core.go:105` | holds | — |
| 38 | `entity.py:1870-1885` | `discovery/constraints_test.go:178` | holds | — |
| 39 | `number.py:98-100` | `discovery/constraints_test.go:192` | holds | — |
| 40 | `components/mqtt/schemas.py:103-118` | `discovery/constraints_test.go:250` | holds | — |
| 41,118,192,242,254 | `sensor/entity.py:547-572` | `discovery/contain_test.go:44`, `discovery/inspect.go:213`, `discovery/inspect_test.go:190`, `discovery/testdata/validate_verdicts.golden:45`, `discovery/validate.go:434` | holds | — |
| 42,199 | `sensor/__init__.py:612-618` | `discovery/contain_test.go:80`, `discovery/inspect_test.go:263` | file moved | `sensor/entity.py:538-545` |
| 43 | `mqtt/schemas.py:199-204` | `discovery/contain_test.go:110` | wrong construct (device-schema validators) | `schemas.py:266-271` |
| 44 | `components/mqtt/schemas.py:109-124` | `discovery/context.go:408` | holds | — |
| 45 | `components/mqtt/util.py:251-290` | `discovery/core_values.go:19` | holds | — |
| 46 | `util.py:293-318` | `discovery/core_values.go:50` | holds | — |
| 47 | `util.py:330-336` | `discovery/core_values.go:77` | holds | — |
| 48,79 | `components/mqtt/vacuum.py:182` | `discovery/core_values.go:99`, `discovery/document_test.go:255` | holds | — |
| 49 | `util.py:368-371` | `discovery/core_values.go:113` | holds | — |
| 50 | `util.py:340-350` | `discovery/core_values.go:146` | holds | — |
| 51 | `schemas.py:224-228` | `discovery/core_values.go:157` | holds | — |
| 52 | `components/mqtt/schemas.py:75-87` | `discovery/document.go:15` | holds | — |
| 53 | `discovery.py:395-418` | `discovery/document.go:17` | holds | — |
| 54 | `components/mqtt/const.py:275` | `discovery/document.go:24` | holds | — |
| 55 | `schemas.py:193-211` | `discovery/document.go:26` | holds | — |
| 56 | `components/mqtt/discovery.py:631-700` | `discovery/document.go:32` | holds | — |
| 57 | `components/mqtt/discovery.py:329-375` | `discovery/document.go:148` | holds | — |
| 58 | `schemas.py:88-345` | `discovery/document.go:149` | holds | — |
| 59 | `discovery.py:125-139` | `discovery/document.go:151` | holds | — |
| 60 | `schemas.py:203-211` | `discovery/document.go:234` | holds | — |
| 61,69,87 | `schemas.py:213-221` | `discovery/document.go:260`, `discovery/document.go:428`, `discovery/inspect.go:38` | holds | — |
| 62,70 | `schemas.py:88-128` | `discovery/document.go:280`, `discovery/document.go:449` | holds | — |
| 63 | `schemas.py:259-345` | `discovery/document.go:283` | holds (loose: ends :350) | — |
| 64 | `schemas.py:269-275` | `discovery/document.go:315` | holds (loose: function is :266-271) | — |
| 65 | `schemas.py:320-345` | `discovery/document.go:363` | holds (loose: function ends :350) | — |
| 66 | `schemas.py:171-191` | `discovery/document.go:391` | holds | — |
| 67 | `schemas.py:177-179` | `discovery/document.go:399` | holds | — |
| 68 | `entity.py:1503` | `discovery/document.go:400` | holds | — |
| 71,73 | `components/mqtt/discovery.py:125-139` | `discovery/document.go:519`, `discovery/document_test.go:88` | holds | — |
| 72 | `components/mqtt/schemas.py:88-345` | `discovery/document_test.go:43` | holds | — |
| 75,144 | `components/mqtt/util.py:251-336` | `discovery/document_test.go:143`, `discovery/inspect.go:305` | holds | — |
| 76 | `text.py:61-69` | `discovery/document_test.go:144` | holds | — |
| 77 | `schemas.py:171-221` | `discovery/document_test.go:145` | holds | — |
| 78,174 | `discovery.py:378-392` | `discovery/document_test.go:146`, `discovery/inspect_core.go:104` | holds | — |
| 80,145 | `schemas.py:219` | `discovery/document_value_test.go:46`, `discovery/inspect.go:467` | shifted by one (219 is `}`) | `schemas.py:218` |
| 81 | `components/mqtt/discovery.py:195-264` | `discovery/expand.go:28` | holds | — |
| 82 | `discovery.py:636-652` | `discovery/expand.go:64` | holds | — |
| 83 | `homeassistant/components/mqtt/discovery.py:329-374` | `discovery/inspect.go:32` | holds | — |
| 84 | `components/mqtt/schemas.py:297-311` | `discovery/inspect.go:33` | holds | — |
| 85,100 | `schemas.py:319-350` | `discovery/inspect.go:34`, `discovery/inspect.go:139` | holds | — |
| 86 | `schemas.py:133-140` | `discovery/inspect.go:37` | holds | — |
| 88 | `schemas.py:261-279` | `discovery/inspect.go:40` | holds | — |
| 89,94,250 | `components/mqtt/entity.py:394-439` | `discovery/inspect.go:47`, `discovery/inspect.go:80`, `discovery/validate.go:97` | holds | — |
| 90,114 | `components/mqtt/sensor.py:168-171` | `discovery/inspect.go:49`, `discovery/inspect.go:194` | holds | — |
| 91 | `sensor/entity.py:538-572` | `discovery/inspect.go:53` | holds | — |
| 92,128 | `helpers/entity.py:1483-1488` | `discovery/inspect.go:54`, `discovery/inspect.go:244` | holds | — |
| 93,249 | `components/mqtt/discovery.py:364-373` | `discovery/inspect.go:76`, `discovery/validate.go:95` | holds | — |
| 95,148,257,260,261,269,276,277 | `components/mqtt/discovery.py:75-78` | `discovery/inspect.go:112`, `discovery/inspect.go:559`, `discovery/validate.go:547`, `internal/dump/dump.go:463`, `internal/dump/parse_device_test.go:9`, `publisher/publisher.go:783`, `publisher/topic.go:44`, `publisher/topic.go:71` | holds | — |
| 96 | `discovery.py:604-615` | `discovery/inspect.go:114` | holds | — |
| 97 | `components/mqtt/schemas.py:133-140` | `discovery/inspect.go:125` | holds | — |
| 98 | `components/mqtt/schemas.py:172-211` | `discovery/inspect.go:133` | holds | — |
| 99 | `schemas.py:163-170` | `discovery/inspect.go:135` | holds | — |
| 101 | `schemas.py:282-287` | `discovery/inspect.go:145` | holds | — |
| 102 | `schemas.py:300-302` | `discovery/inspect.go:148` | holds | — |
| 103 | `components/mqtt/schemas.py:189` | `discovery/inspect.go:156` | holds | — |
| 104 | `helpers/config_validation.py:177-179` | `discovery/inspect.go:157` | holds | — |
| 105 | `schemas.py:308` | `discovery/inspect.go:158` | holds | — |
| 106 | `discovery.py:363-373` | `discovery/inspect.go:159` | holds | — |
| 107 | `components/mqtt/number.py:91-92` | `discovery/inspect.go:168` | holds | — |
| 108 | `components/mqtt/schemas.py:274-279` | `discovery/inspect.go:173` | holds | — |
| 109 | `schemas.py:276` | `discovery/inspect.go:176` | holds | — |
| 110 | `components/mqtt/const.py:430-463` | `discovery/inspect.go:177` | holds | — |
| 111,253 | `components/mqtt/schemas.py:266-271` | `discovery/inspect.go:180`, `discovery/validate.go:328` | holds | — |
| 112 | `components/mqtt/const.py:395-426` | `discovery/inspect.go:183` | holds | — |
| 113 | `helpers/entity_platform.py:1055-1081` | `discovery/inspect.go:189` | holds | — |
| 115 | `components/mqtt/entity.py:434-436` | `discovery/inspect.go:201` | holds | — |
| 116 | `components/mqtt/sensor.py:80` | `discovery/inspect.go:205` | holds | — |
| 119 | `sensor/recorder.py:135-157` | `discovery/inspect.go:214` | holds | — |
| 120 | `components/mqtt/sensor.py:112-128` | `discovery/inspect.go:221` | holds | — |
| 121 | `components/mqtt/sensor.py:141-146` | `discovery/inspect.go:225` | holds | — |
| 122 | `components/mqtt/number.py:73-77` | `discovery/inspect.go:225` | holds | — |
| 123 | `components/mqtt/sensor.py:148-158` | `discovery/inspect.go:229` | holds | — |
| 124 | `components/mqtt/sensor.py:130-139` | `discovery/inspect.go:234` | holds | — |
| 125 | `components/mqtt/sensor.py:97-104` | `discovery/inspect.go:238` | holds | — |
| 126,160 | `sensor/const.py:561-566` | `discovery/inspect.go:242`, `discovery/inspect.go:614` | holds | — |
| 127 | `sensor/entity.py:538-545` | `discovery/inspect.go:244` | holds | — |
| 129 | `helpers/entity.py:247` | `discovery/inspect.go:248` | holds | — |
| 130,149 | `components/mqtt/util.py:353-365` | `discovery/inspect.go:250`, `discovery/inspect.go:570` | holds | — |
| 131,150 | `components/mqtt/sensor.py:90` | `discovery/inspect.go:251`, `discovery/inspect.go:570` | holds | — |
| 132,151 | `binary_sensor.py:63` | `discovery/inspect.go:251`, `discovery/inspect.go:571` | holds | — |
| 133 | `sensor/entity.py:234-238` | `discovery/inspect.go:253` | holds | — |
| 134 | `binary_sensor/entity.py:38-42` | `discovery/inspect.go:253` | holds | — |
| 135,158 | `components/mqtt/number.py:98-100` | `discovery/inspect.go:257`, `discovery/inspect.go:598` | holds | — |
| 136 | `number.py:79-80` | `discovery/inspect.go:258` | holds | — |
| 137,205,237 | `number/const.py:93-94` | `discovery/inspect.go:259`, `discovery/inspect_test.go:306`, `discovery/testdata/validate_verdicts.golden:38` | holds | — |
| 138 | `components/mqtt/schemas.py:113` | `discovery/inspect.go:263` | holds | — |
| 140 | `helpers/config_validation.py:451-458` | `discovery/inspect.go:284` | holds | — |
| 141 | `components/mqtt/discovery.py:317-320` | `discovery/inspect.go:292` | holds | — |
| 142 | `components/mqtt/schemas.py:143-160` | `discovery/inspect.go:297` | holds | — |
| 143 | `components/mqtt/entity.py:1870-1885` | `discovery/inspect.go:301` | holds | — |
| 146 | `components/mqtt/discovery.py:635-652` | `discovery/inspect.go:498` | holds | — |
| 147,252 | `components/mqtt/schemas.py:243` | `discovery/inspect.go:529`, `discovery/validate.go:188` | holds | — |
| 152 | `components/mqtt/light/schema.py:7-13` | `discovery/inspect.go:579` | holds | — |
| 154 | `components/mqtt/humidifier.py:132-136` | `discovery/inspect.go:584` | holds | — |
| 156 | `components/mqtt/number.py:88-90` | `discovery/inspect.go:587` | holds | — |
| 157 | `components/mqtt/schemas.py:112-122` | `discovery/inspect.go:591` | holds | — |
| 159 | `components/mqtt/schemas.py:266-270` | `discovery/inspect.go:609` | holds | — |
| 161 | `discovery.py:665-669` | `discovery/inspect.go:792` | holds | — |
| 162 | `components/mqtt/entity.py:1393-1401` | `discovery/inspect.go:793` | holds | — |
| 164 | `components/mqtt/schemas.py:249-258` | `discovery/inspect.go:806` | holds | — |
| 165 | `components/mqtt/schemas.py:109-110` | `discovery/inspect.go:1103` | holds | — |
| 166 | `schemas.py:111-112` | `discovery/inspect.go:1128` | holds | — |
| 168 | `sensor.py:106-110` | `discovery/inspect.go:1172` | holds | — |
| 169 | `helpers/config_validation.py:826-852` | `discovery/inspect.go:1322` | holds | — |
| 170,172 | `components/mqtt/text.py:61-69` | `discovery/inspect_core.go:17`, `discovery/inspect_core.go:76` | holds | — |
| 171 | `helpers/config_validation.py:663-678` | `discovery/inspect_core.go:24` | holds | — |
| 173 | `components/mqtt/schemas.py:193-201` | `discovery/inspect_core.go:101` | holds | — |
| 176 | `helpers/config_validation.py:184` | `discovery/inspect_core.go:166` | holds | — |
| 177,232 | `mqtt/discovery.py:75-78` | `discovery/inspect_test.go:82`, `discovery/testdata/validate_verdicts.golden:33` | holds | — |
| 178 | `mqtt/schemas.py:162` | `discovery/inspect_test.go:92` | wrong construct (blank line) | `schemas.py:216` |
| 179 | `mqtt/schemas.py:123-130` | `discovery/inspect_test.go:97` | wrong construct | `schemas.py:133-140` |
| 180 | `mqtt/schemas.py:150-187` | `discovery/inspect_test.go:102` | shifted (named 2026.11.1) | `schemas.py:172-211` |
| 181,182 | `mqtt/schemas.py:295-329` | `discovery/inspect_test.go:116`, `discovery/inspect_test.go:124` | wrong construct (named 2026.11.1) | `schemas.py:319-350` |
| 183 | `mqtt/schemas.py:217-219` | `discovery/inspect_test.go:136` | wrong construct (origin schema) | `schemas.py:300-302, :325-328` |
| 184 | `mqtt/schemas.py:207-211` | `discovery/inspect_test.go:141` | wrong construct (device schema) | `schemas.py:274-279` |
| 185 | `mqtt/schemas.py:209` | `discovery/inspect_test.go:146` | wrong construct | `schemas.py:276` |
| 186 | `mqtt/schemas.py:199-204` | `discovery/inspect_test.go:151` | wrong construct | `schemas.py:266-271` |
| 187 | `mqtt/const.py:388-419` | `discovery/inspect_test.go:156` | shifted | `mqtt/const.py:395-426` |
| 188 | `helpers/entity_platform.py:995-1015` | `discovery/inspect_test.go:166` | shifted | `helpers/entity_platform.py:1055-1081` |
| 189 | `mqtt/sensor.py:165-168` | `discovery/inspect_test.go:173` | shifted | `mqtt/sensor.py:168-171` |
| 190 | `mqtt/entity.py:324-347` | `discovery/inspect_test.go:180` | wrong construct | `mqtt/entity.py:434-436` |
| 191 | `mqtt/sensor.py:79` | `discovery/inspect_test.go:185` | wrong file and line: the case is a binary_sensor | `mqtt/binary_sensor.py:55` |
| 193 | `mqtt/sensor.py:120-125` | `discovery/inspect_test.go:201` | shifted | `mqtt/sensor.py:123-127` |
| 194 | `mqtt/sensor.py:112-113` | `discovery/inspect_test.go:211` | shifted (comment lines) | `mqtt/sensor.py:114-116` |
| 195 | `mqtt/sensor.py:141-143` | `discovery/inspect_test.go:222` | shifted | `mqtt/sensor.py:144-146` |
| 196 | `mqtt/sensor.py:148-155` | `discovery/inspect_test.go:233` | shifted | `mqtt/sensor.py:151-158` |
| 197 | `mqtt/sensor.py:127-136` | `discovery/inspect_test.go:243` | shifted | `mqtt/sensor.py:130-139` |
| 198 | `mqtt/sensor.py:94-101` | `discovery/inspect_test.go:254` | shifted | `mqtt/sensor.py:97-104` |
| 200 | `sensor/__init__.py:305-313` | `discovery/inspect_test.go:273` | file moved, mechanism changed | `mqtt/util.py:353-365, mqtt/sensor.py:90` |
| 201 | `binary_sensor/__init__.py:76-83` | `discovery/inspect_test.go:280` | file moved, mechanism changed | `mqtt/util.py:353-365, mqtt/binary_sensor.py:63` |
| 202 | `helpers/entity.py:212` | `discovery/inspect_test.go:294` | wrong construct (`get_device_class_or_undefined`) | `helpers/entity.py:247` |
| 203,238 | `mqtt/number.py:98-100` | `discovery/inspect_test.go:301`, `discovery/testdata/validate_verdicts.golden:39` | holds | — |
| 204,206,235,236 | `mqtt/number.py:79-80` | `discovery/inspect_test.go:306`, `discovery/inspect_test.go:313`, `discovery/testdata/validate_verdicts.golden:37`, `discovery/testdata/validate_verdicts.golden:38` | holds | — |
| 207,213,234 | `mqtt/number.py:91-92` | `discovery/inspect_test.go:320`, `discovery/inspect_test.go:504`, `discovery/testdata/validate_verdicts.golden:36` | holds | — |
| 208 | `mqtt/schemas.py:103` | `discovery/inspect_test.go:327` | wrong construct (blank line) | `schemas.py:113` |
| 209 | `mqtt/schemas.py:94-116` | `discovery/inspect_test.go:336` | shifted | `schemas.py:104-126 (entry :112-122)` |
| 211 | `sensor/const.py:556-561` | `discovery/inspect_test.go:474` | shifted (named 2026.10.0b2, held there) | `sensor/const.py:561-566` |
| 212 | `mqtt/schemas.py:99-100` | `discovery/inspect_test.go:503` | wrong construct | `schemas.py:109-110` |
| 214,262 | `components/mqtt/schemas.py:141-148` | `discovery/phase3_additions_test.go:348`, `model/device.go:210` | wrong construct (named 2026.11.1) | `schemas.py:163-170` |
| 215 | `mqtt/schemas.py:103` | `discovery/testdata/validate_verdicts.golden:3` | golden label of inspect_test.go case (#208) | `schemas.py:113` |
| 216 | `binary_sensor/__init__.py:76-83` | `discovery/testdata/validate_verdicts.golden:5` | golden label of inspect_test.go case (#201) | `mqtt/util.py:353-365, mqtt/binary_sensor.py:63` |
| 217 | `mqtt/schemas.py:295-329` | `discovery/testdata/validate_verdicts.golden:6` | golden label of inspect_test.go case (#181) | `schemas.py:319-350` |
| 218 | `mqtt/schemas.py:295-329` | `discovery/testdata/validate_verdicts.golden:7` | golden label of inspect_test.go case (#182) | `schemas.py:319-350` |
| 219 | `mqtt/schemas.py:150-187` | `discovery/testdata/validate_verdicts.golden:9` | golden label of inspect_test.go case (#180) | `schemas.py:172-211` |
| 220 | `mqtt/schemas.py:123-130` | `discovery/testdata/validate_verdicts.golden:11` | golden label of inspect_test.go case (#179) | `schemas.py:133-140` |
| 221 | `helpers/entity_platform.py:995-1015` | `discovery/testdata/validate_verdicts.golden:13` | golden label of inspect_test.go case (#188) | `helpers/entity_platform.py:1055-1081` |
| 222 | `mqtt/schemas.py:217-219` | `discovery/testdata/validate_verdicts.golden:15` | golden label of inspect_test.go case (#183) | `schemas.py:300-302, :325-328` |
| 223 | `mqtt/sensor.py:112-113` | `discovery/testdata/validate_verdicts.golden:19` | golden label of inspect_test.go case (#194) | `mqtt/sensor.py:114-116` |
| 224 | `mqtt/schemas.py:162` | `discovery/testdata/validate_verdicts.golden:20` | golden label of inspect_test.go case (#178) | `schemas.py:216` |
| 225 | `helpers/entity.py:212` | `discovery/testdata/validate_verdicts.golden:22` | golden label of inspect_test.go case (#202) | `helpers/entity.py:247` |
| 226 | `mqtt/schemas.py:94-116` | `discovery/testdata/validate_verdicts.golden:23` | golden label of inspect_test.go case (#209) | `schemas.py:104-126 (entry :112-122)` |
| 227 | `mqtt/sensor.py:94-101` | `discovery/testdata/validate_verdicts.golden:24` | golden label of inspect_test.go case (#198) | `mqtt/sensor.py:97-104` |
| 228 | `mqtt/sensor.py:141-143` | `discovery/testdata/validate_verdicts.golden:25` | golden label of inspect_test.go case (#195) | `mqtt/sensor.py:144-146` |
| 229 | `mqtt/entity.py:324-347` | `discovery/testdata/validate_verdicts.golden:27` | golden label of inspect_test.go case (#190) | `mqtt/entity.py:434-436` |
| 230 | `mqtt/schemas.py:207-211` | `discovery/testdata/validate_verdicts.golden:29` | golden label of inspect_test.go case (#184) | `schemas.py:274-279` |
| 231 | `mqtt/schemas.py:199-204` | `discovery/testdata/validate_verdicts.golden:31` | golden label of inspect_test.go case (#186) | `schemas.py:266-271` |
| 233 | `sensor/__init__.py:612-618` | `discovery/testdata/validate_verdicts.golden:34` | golden label of inspect_test.go case (#199) | `sensor/entity.py:538-545` |
| 239 | `mqtt/sensor.py:120-125` | `discovery/testdata/validate_verdicts.golden:40` | golden label of inspect_test.go case (#193) | `mqtt/sensor.py:123-127` |
| 240 | `mqtt/schemas.py:209` | `discovery/testdata/validate_verdicts.golden:42` | golden label of inspect_test.go case (#185) | `schemas.py:276` |
| 241 | `sensor/__init__.py:305-313` | `discovery/testdata/validate_verdicts.golden:44` | golden label of inspect_test.go case (#200) | `mqtt/util.py:353-365, mqtt/sensor.py:90` |
| 243 | `mqtt/const.py:388-419` | `discovery/testdata/validate_verdicts.golden:47` | golden label of inspect_test.go case (#187) | `mqtt/const.py:395-426` |
| 244 | `mqtt/sensor.py:79` | `discovery/testdata/validate_verdicts.golden:49` | golden label of inspect_test.go case (#191) | `mqtt/binary_sensor.py:55` |
| 245 | `mqtt/sensor.py:148-155` | `discovery/testdata/validate_verdicts.golden:51` | golden label of inspect_test.go case (#196) | `mqtt/sensor.py:151-158` |
| 246 | `mqtt/sensor.py:127-136` | `discovery/testdata/validate_verdicts.golden:52` | golden label of inspect_test.go case (#197) | `mqtt/sensor.py:130-139` |
| 247 | `mqtt/sensor.py:165-168` | `discovery/testdata/validate_verdicts.golden:53` | golden label of inspect_test.go case (#189) | `mqtt/sensor.py:168-171` |
| 248 | `components/mqtt/schemas.py:261-350` | `discovery/validate.go:94` | holds | — |
| 251 | `components/mqtt/schemas.py:216` | `discovery/validate.go:149` | holds | — |
| 255 | `sensor/entity.py:436-448` | `discovery/validate.go:468` | holds | — |
| 256 | `components/mqtt/const.py:430` | `discovery/validate.go:538` | holds | — |
| 258 | `mqtt/schemas.py:202` | `discovery/validate_unchanged_test.go:216` | wrong construct (blank line) | `schemas.py:266-271 (:269)` |
| 259 | `components/mqtt/discovery.py:94-96` | `internal/dump/dump.go:352` | holds | — |
| 263,268 | `components/mqtt/const.py:284-285` | `publisher/birth.go:31`, `publisher/publisher.go:253` | holds | — |
| 265 | `sensor/__init__.py:305-313` | `publisher/contain_test.go:20` | file moved, mechanism changed (named "2026.10") | `mqtt/util.py:353-365, mqtt/sensor.py:90` |
| 266,270 | `helpers/device_registry.py:506-535` | `publisher/device_identity_test.go:17`, `publisher/publisher.go:877` | holds | — |
| 267 | `components/mqtt/entity.py:1355-1390` | `publisher/publisher.go:210` | holds | — |
| 271 | `helpers/device_registry.py:506-523` | `publisher/publisher.go:911` | holds | — |
| 272 | `components/mqtt/util.py:422-441` | `publisher/state.go:1170` | holds | — |
| 273 | `core.py:203-210` | `publisher/state.go:1170` | holds | — |
| 274 | `components/mqtt/sensor.py:320-322` | `publisher/state.go:1174` | holds | — |
| 275 | `const.py:387` | `publisher/state.go:1175` | holds | — |

<!-- non-holding rows: 78 of 278 -->
