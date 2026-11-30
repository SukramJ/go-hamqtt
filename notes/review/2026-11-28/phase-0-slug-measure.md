# Phase 0 — what feeds `topic.Slug` and `topic.Safe` in the consumers

Input for the phase-1 decision on `Slug` (decision 65: `Safe` tightened in
phase 0, `Slug` changed only after measuring). Read-only grep of the nine
consumers' working trees under `~/Dokumente/GitHub` on 2026-11-30 (decision
58: call sites as evidence); `.claude/worktrees` copies and `_test.go`
files left out. Line numbers are those trees on that date and age with them;
nothing here describes a consumer's defect, only which inputs reach the two
functions.

## How `Slug` is reached

Directly, or through the defaults of `discovery.StdContext`:
`NodeID` = `Slug(dev.UID())` (`discovery/naming.go:18-20`), `ObjectID` =
`Slug(UID)_Slug(key)` (`:31-33`), `UniqueID` =
`[Slug(ns)_]Slug(UID)_Slug(key)` (`:47-54`). A consumer that overrides all
three on its context never reaches `Slug` through `discovery`.

| Consumer | Overrides on its context | `Slug` reached through |
| --- | --- | --- |
| go-daikin2mqtt | `UniqueID`, `ObjectID`, `NodeID` (`internal/hass/hamqtt.go:292`, `:301`, `:324`, own `sanitize`) | nothing; `hatopic.Safe(id) != id` as a check in `internal/coordinator/legacy_sweep.go:161` |
| go-homeconnect2mqtt | all three (`internal/hass/hamqtt.go:180`, `:184`, `:194`, own `slugify`) | nothing |
| go-zendure2mqtt | all three (`internal/harender/harender.go:553`, `:574`, `:635`) | nothing |
| go-unifi2mqtt | all three (`internal/hass/hamqtt.go:264`, `:279`, `:304`) | nothing in production; a test compares with it (`internal/coordinator/surface_invariants_test.go:896`) |
| go-keba2mqtt | `UniqueID`, `ObjectID` (`internal/hass/hass.go:181`, `:187`) | default `NodeID` = `Slug(info.Serial)` (identity `hass.go:222-224`); `discovery.NodeID` again for the bundle topic (`:266`) |
| go-mtec2mqtt | `UniqueID`, `ObjectID` (`internal/hass/hamqtt.go:130`, `:148`) | default `NodeID` = `Slug(d.serialNo)` (identity `hamqtt.go:190-192`); `BundleNodeID` (`:748`) |
| go-ha2fabric | — | nothing (no `topic` import, no `Render`) |
| go-hamapping | — | nothing |
| openccu-loom | every discovery context overrides `UniqueID`/`ObjectID`; all but `alarmContext` override `NodeID` | `naming.DiscoverySlug` = `topic.Slug` (`internal/model/naming/discovery_slug.go:68`) and its alias `safeLower` (`internal/north/mqtt/hub_discovery.go:179-181`); default `NodeID` of `alarmContext` = `Slug("openccu-loom_alarm")` (`alarm_discovery.go:38`, `:89-93`) |

### openccu-loom's `Slug` inputs

| Input | Call sites | What it becomes |
| --- | --- | --- |
| central (CCU) name, operator-configured | `naming/pathdata.go:405` (per-device node id `<slug>_<addr>`), `north/mqtt/hub_discovery.go:171` (hub node ids), `discovery.go:1298` (device `identifiers` for scoped addresses), `:1315` (central hub card identifier and every `via_device`), `retain_cleanup.go:690` (hub plane key), `:818` (orphan-sweep prefix) | node ids, device identifiers, sweep prefixes |
| topic base, operator-configured | `naming/discovery_scope.go:73`; `slug == "x"` is read as "no scope" (`:74`) | the node-id scope prefix |
| hub system-variable name, user-entered on the CCU | `hub_discovery.go:464` (`objectID` = entity key and `default_entity_id` seed); the unique id uses the numeric id once resolved (`:1360-1365`) | object id seed |
| program id, role key | `hub_discovery.go:676`, `:685`, `:764` | object id seed |
| interface name (`HmIP-RF`, …) | `hub_discovery.go:916`, `:1042`, `:1048`, `:1072` | entity key, unique id, object id |

## Can the inputs be non-Latin or collide?

- **Serials (keba, mtec):** ASCII alphanumerics from the device (keba's UDP
  report, M-TEC's equipment data). Never empty while the device has
  answered; `Slug("")` = `x` if a bundle is rendered before it has.
  Case is folded (`Z1122…` → `z1122…`), which is injective on one vendor's
  serials.
- **alarm identifier, program ids, role keys, interface names (loom):**
  constants or numeric; never empty, no collision.
- **Central name and topic base (loom):** free text from the operator's
  configuration. A name without a Latin letter, digit or hyphen
  (`Центр`, `中央`) slugs to `x` today; two such centrals in one
  multi-CCU daemon share every hub node id (`x_<kind>`), the central
  identifier and the hub plane key, and their per-device node ids differ
  only by address. Names that differ only in punctuation, case or a
  character outside the transliteration table also collide (`Haus-CCU` vs
  `haus-ccu`; `Haus.CCU` vs `Haus CCU`). loom documents one such collision
  between scope and central name (`discovery_scope.go:55-70`).
- **System-variable names (loom):** user-entered, the most varied input.
  Accented Latin outside the table becomes `_` (`Złoty` → `z_oty`,
  `Teplota ř` → `teplota`), non-Latin and emoji-only names become `x`, and
  names differing only in punctuation or case share a seed
  (`Temp. Wohnzimmer` = `Temp Wohnzimmer`). Only the `default_entity_id`
  seed and the entity key are affected; the unique id is the numeric
  variable id once resolved.

## What a hashed fallback would move

The candidate (threat model, HQ-P0-data-21): `x_<short hash of the input>`
when the slug would otherwise be empty. It changes only outputs that are
`x` today.

| Consumer | Moves |
| --- | --- |
| daikin, homeconnect, zendure, unifi, ha2fabric, hamapping | nothing (`Slug` not on their path) |
| keba, mtec | the bundle node id of a device rendered with an empty serial (`x` → `x_<hash of "">`, still one constant); no device with a serial |
| openccu-loom, central name without a Latin letter or digit | every per-device node id, every hub node id, the central hub card's identifier and every `via_device` pointing at it, the scoped device identifiers, the hub plane key and the orphan-sweep prefix of that central — a device-registry identity change, so a migration under loom's ADR 0068 process; the retained configs under the old `x_…` node ids need the sweep to know the old spelling (`retain_cleanup.go:810-830` already lists alternative spellings) |
| openccu-loom, topic base without a Latin letter or digit | today read as "no scope" through the `slug == "x"` sentinel (`discovery_scope.go:74`); with the fallback the sentinel no longer fires and the base becomes a scope, moving every node id of that installation unless loom changes the sentinel in the same lift |
| openccu-loom, system variables without a Latin letter or digit | their entity key and `default_entity_id` seed (`x` → `x_<hash>`); the unique id does not move once the variable id is resolved |

No consumer's fleet was measured here (no broker capture read); whether any
installation has a central name, base or variable name that slugs to `x` is
a question for loom's operators or a capture. Collisions that do not slug
to `x` (punctuation, case, characters outside the table) are not touched by
the fallback at all.

## `Safe` (HQ-P0-data-20, for the record)

Callers of `topic.Safe` / `topic.Join` and of the `SmartHome` item path
(which runs every item segment through `Safe`):

- daikin: `legacy_sweep.go:161` compares `Safe(id)` with `id` to accept a
  device id; an id carrying a control or non-character is now refused
  there as one with `/` was before. Item segments: ONECTA device ids and
  catalogue keys.
- homeconnect: `internal/layout/layout.go:174`, `:181` (`Safe(haID)`),
  `:210` `FeaturePath` = `Join` of the dotted feature name's parts — a
  relative path below `<name>/status/<haId>/`, so Join's new leading-`$`
  rule would apply to its first part while the `SmartHome` item path
  (`:135`, `:155`) does not; Home Connect feature keys
  (`BSH.Common.…`) do not start with `$`.
- zendure, keba, mtec, unifi: item segments are serials, MACs, catalogue
  keys and their own sanitised site/client keys
  (`go-unifi2mqtt/internal/coordinator/topics.go:114`, `:195-268`).
- openccu-loom: `naming.TopicSafe` = `topic.Safe`
  (`internal/model/naming/pathdata.go:536-538`) on central name,
  interface, device address, sysvar names (`:658`, `:667`), program ids,
  zone and class names (`north/mqtt/alarm_discovery.go:57-69`,
  `security_discovery.go:41-45`), and in the comparisons that map a topic
  segment back to a name (`model/hub/hub.go:607`,
  `north/mqtt/command_subscriber.go:473`, `retain_cleanup.go:74`,
  `migration_sweep.go:54`). The user-entered sysvar names and the
  operator's central name are the only free-text inputs; both sides of
  each comparison go through the same function, so they stay consistent.

None of these inputs is expected to carry a C0/C1 control, a non-character
or U+2028/U+2029; on mosquitto a topic with one could not be published
before. On a broker that accepted such a topic, its retained configs would
now sit under the old spelling.
