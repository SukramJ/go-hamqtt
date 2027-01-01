# Changelog

<!-- core citations: 2026.12.4 (Home Assistant; TestCoreCitationsArePinned) -->

All notable changes to this project are documented in this file. The
format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

## How this file talks about consumers

A released entry is history and is not silently rewritten. Where one has
since become false, a dated **Correction** is added in place, under the
claim it corrects.

The first two were needed for one reason, which is a defect in the *shape*
of the claim and not only in its content. Both were **diagnoses** —
"repository X currently has defect Y at file F line L" — and a diagnosis of
somebody else's code starts ageing the moment they fix it, which is exactly
what the consumer reading its own name in these notes is about to do. This
module cannot observe a consumer's tree, so it cannot keep such a claim
true, and nothing here fails when it goes stale.

So from v0.34.1 a consumer-facing note states a **capability**: here is
the guard, here is the trap it closes, here is how to tell whether it
applies to you — a condition a reader can evaluate against their own tree,
with no assertion about what that tree currently contains. Evidence from
the openccu-loom ADR 0070 measurements stays, because it is what justifies
the guard, but it is written in the past tense, dated, and attributed to the
measurement rather than to the repository's present state ("go-mtec2mqtt's
PR #54 measured …", not "go-mtec2mqtt still …"). File-and-line references
into another repository are out; references into *this* module's code are
fine, because a change here moves them.

## [Unreleased]

## [0.47.0] - 2027-01-01

### Changed

- go-mqtt v1.10.1: a subscription the broker refuses or does not answer after a
  reconnect is asked for again on the same connection.
- go-ha-catalog v0.6.3 (Home Assistant 2026.12.4, the vocabulary is the same).
- `publisher.Runtime.Sweep` spares a config topic whose publish failed or was
  refused, and the per-entity configs such a document would have replaced,
  until it is published or retracted. It used to clear them, and with them the
  last good document of a device that exists.
- `publisher.CommandRouter.Start` can be called again after a failure in every
  case. When the connection was lost between two SUBACKs, the router used to be
  closed for good.
- `publisher.CommandRouter.Resubscribe` starts a router whose `Start` failed,
  and `publisher.Runtime.AnnounceOnline` repeats a `WatchBirth` that failed.
  Before, nothing subscribed them after the broker was back.
- `publisher.StatePublisher` remembers the value offered last, also when its
  publish failed: `Republish` sends that one and not the value from before the
  outage, and `Published` lists the topic.
- A removal that failed (`Runtime.Retract`, `StatePublisher.Evict` and
  `EvictPrefix`) is made up by the next `Republish` instead of the removed
  device being sent again. Publishing the topic cancels it, and the sweep no
  longer spares such a config.
- The context of a command handler no longer ends with
  `CommandConfig.Lifecycle` but `StopDrain` after it, so commands accepted
  before a shutdown can still do their work. **A handler that waits for
  something must pass its context on.**
- `CommandRouter.Stop` no longer waits for ever for a handler that does not
  return: its context is cancelled when the drain is over, and one second later
  Stop returns the new `ErrHandlerRunning` with the topic. A live context's
  earlier deadline shortens the drain, and the unsubscribes run beside it. A
  negative `StopDrain` waits as before.
- A handler that runs for a minute is logged once
  (`publisher.command.handler_slow`).
- The limits on repeated log lines start anew an hour after the last line.
  Ten events in the first weeks used to silence the next 989. Empty `set`
  payloads have a limit of their own.

### Fixed

- A topic `Republish` could not write (of states and of configs) is no longer
  deduplicated: the next publish of the same value goes out.
- `publisher.Runtime.SetConnected` sends a level again that the broker did not
  accept, and the last write carries the current level when `AnnounceOnline`
  runs beside it.
- The README's connect hook and the example reset the circuit breaker first
  and publish every device document again after `Reset`, which finishes a
  migration that the lost connection had cut off. The example builds one client
  and connects it before the first publish, and the documented removal of a
  device also clears the states of one whose slots carry a scope.
- The README says what a way back to an older release needs.
- The texts on withheld components name what Home Assistant 2027.1 does with a
  component a device document omits: it removes the entity until a document
  carries it again.

## [0.46.0] - 2026-12-30

### Added

- `publisher.Command.Received`: when the router accepted the command. A
  command can wait behind a slow handler; a handler that must not act on an
  old one compares it.
- `publisher.Runtime.PublishBundle` warns with
  `publisher.bundle.command_topic_shared` when a device document declares a
  command topic that another device's document already declares. Two names can
  have distinct ids and still render one topic (`topic.Safe` folds characters
  `topic.SlugID` tells apart), and a command then reaches both devices. The
  document is published as before.
- `publisher.SweepResult.Truncated`: one pass keeps at most 65536 owned
  configs of its window; beyond that it says so here and in the warning
  `publisher.sweep.too_large`, and leaves the rest to a later pass.

### Changed

- go-mqtt v1.10.0: on MQTT 5.0 `TCPConfig.MaxInflight` bounds the QoS 1 and 2
  messages in flight too, and a retained or live message with Subscription
  Identifier 0 is dropped instead of ending the connection.
- `discovery.Contain`, and `PublishBundle` with `Config.Contain`, drop a
  `device.configuration_url` or an `origin.support_url` Home Assistant refuses
  and publish the device without it. Until now such a URL withheld the whole
  device. The key is listed in `Containment.Stripped` with an empty
  `Component`, the finding stays in `Containment.Findings`, and the runtime
  warns with `publisher.bundle.document_key_dropped`.
- `discovery.Inspect`, `InspectBody` and `InspectDocument`, and with them
  `Contain`, `hacheck` and `hadoctor`, report a URL without a host
  (`http://`), as Home Assistant refuses it: the two above, and a component's
  `entity_picture`. `Validate` is unchanged.
- `hacheck` and `hadoctor` do not check a config whose components would
  repeat more than 16 MiB of it (the document's device, origin and shared
  options, a long topic base, a long component id), and report it as not
  checked, a blocking finding, like a config over the other two limits.
- `publisher.DetectSupervised` no longer counts systemd as a supervisor by
  itself. A unit with `Restart=on-failure` does not start a process again
  after a clean exit, so `maintenance/set/restart` stopped it. If your
  program runs as a systemd unit and shall accept the restart, give the unit
  `Restart=always` and set the variable you pass to `DetectSupervised` to
  `1`; otherwise the restart is refused with a warning. Kubernetes and
  containers are detected as before.

### Fixed

- A state, a status object or a discovery config whose write, eviction or
  retraction ended with an error is sent again the next time it is true, even
  when it equals the last value the broker acknowledged: an error can mean that
  only the acknowledgement was lost. A config topic whose write ended with
  an error is also cleared again before the other discovery form is published.
- `discovery.EnumTemplates` maps a label that two codes share back to the first
  of them, as `model.Enum.Code` does. The command template used to answer the
  last. Labels within one language are meant to be distinct.
- `discovery.StdContext.MethodTopic` returns no topic when the layout has none,
  or when the method makes it longer than MQTT can carry, instead of a topic at
  the root of the broker.
- `maintenance/set/loglevel` with `error` leaves its line in the log: it is
  written before the level applies.

## [0.45.1] - 2026-12-24

### Changed

- The heads of the files name "The go-hamqtt Authors" (`AUTHORS`), and
  the work a file has portions of; `THIRD-PARTY-NOTICES.md` lists the works;
  `docs/provenance.md` has the rules and `script/headercheck` checks them.
- Doc comments state Home Assistant's behaviour as its lines at 2026.12.3 show
  it (the default of the availability mode, which keys refuse a
  document). No API and no check changed.
- `hadoctor` and `hacheck` no longer say of a leftover or misplaced availability
  topic that the entity stays available or unavailable forever.
- go-ha-catalog v0.6.2 (Home Assistant 2026.12.3, the vocabulary is the same)
  and go-mqtt v1.9.2 (no change of behaviour). The citations of Home
  Assistant are read at 2026.12.3.

## [0.45.0] - 2026-12-19

### Added

- `InstanceConfig.Commands`: a project's own maintenance commands beside
  `loglevel` and `restart`. `<name>/maintenance/set/<key>` runs the
  `MaintenanceHandler` with the payload normalised like any `set`; an
  empty or retained one never arrives. A key that is not one safe topic
  level, has no handler, or names `loglevel` or `restart` is dropped with
  `publisher.instance.invalid_command` at warn. The go-*2mqtt bridges use
  it for `maintenance/set/report`, which cuts a diagnostic device report.
- `Instance.PublishMaintenance`: a project's own retained document under
  `<name>/maintenance/<item...>`, such as the head of the last diagnostic
  report at `maintenance/report`. `set` and `stats` stay the instance's;
  with maintenance disabled it returns `ErrMaintenanceDisabled`.

## [0.44.0] - 2026-12-13

### Added

- `Inspect` judges the new cover tilt keys as Home Assistant 2026.12.2
  does (components/mqtt/cover.py:107-113, :134-154, :199-228, :260-280),
  each a component error: `tilt_start_angle` and `tilt_end_angle` outside
  -90..90, `open_tilt_position` outside 0..100, or any of them not an
  integer (`45.5`, `"45"`, null); `closed_tilt_positions` that is not a
  non-empty list of distinct 0 and 100; one angle without the other, two
  equal angles, the legacy `tilt_opened_value` / `tilt_closed_value`
  beside any of the four new keys, and an open tilt position that is one
  of the closed ones once core has derived both. `tilt_opened_value`,
  `tilt_closed_value`, `tilt_min` and `tilt_max` must be integers as well.
- `Inspect` refuses a climate's `modes` entry that is not one of Home
  Assistant's HVAC modes, written exactly (`"OFF"` and `"sparkle"` are
  refused; climate.py:274-284 at 2026.12.2). The modes come from
  go-ha-catalog's `hvac_mode` enum.

### Changed

- Go 1.27.5 (`go.mod`).
- go-ha-catalog v0.5.0 → v0.6.1, Home Assistant core 2026.12.2. Every core
  citation was compared with 2026.11.3 and 2026.12.0 and re-pinned; a range
  whose lines moved points at their new place, and the ones whose code
  changed (`cv.icon`, `discovery.py:749-757`, `util.py:489-519`) were read
  again.
- go-mqtt v1.9.0 → v1.9.1.
- `Inspect` judges `icon` as `cv.icon` at 2026.12.2
  (helpers/config_validation.py:479-486): the value is stripped first, so
  `" mdi:work "` passes, and whitespace left inside it (`"mdi: work"`) is
  refused.
- `discovery.CoverFields` gains `ClosedTiltPositions` (`[]int`),
  `OpenTiltPosition`, `TiltStartAngle` and `TiltEndAngle` from the catalog.

## [0.43.0] - 2026-12-02

### Added

- `discovery.Bundle.SharedDevice`: an explicit, per-document opt-in that
  lets several device documents of one runtime describe the same device on
  purpose — a hub card split over several node ids, each document with its
  own entities. Without it `Runtime.PublishBundle` refuses the second such
  document with `ErrDeviceCollision`, as before; with it set, Home
  Assistant's device registry merges the documents into one device, which
  is the intent. Not part of the payload.
  - **The same device** is the identical set of identifiers and connections
    (a MAC compared after `format_mac`, order irrelevant). Home Assistant
    looks a device up by any one of them and merges what a later document
    adds (helpers/device_registry.py:1543-1570, :2645-2649, :2831-2835,
    :3606-3617 at 2026.11.3), so a document that shares one identifier but
    not the set may describe another device, which the registry would merge
    into the first, or refuse (helpers/device_registry.py:4184-4194 at
    2026.11.3); it stays refused.
  - **The set can change while shared.** A document that already shares the
    device may be republished with a set that is a superset or a subset of
    the set of every other document holding any identifier or connection
    it had or now has, so a new MAC or identifier can reach every document
    one publish at a time; the registry merges the superset and finds the
    same device by the subset. The keys a move drops count as well as the
    ones it keeps, so the documents' sets stay nested and the device's
    documents cannot split into two groups: with `{X,Y}` on two documents,
    one may move to `{X}`, but the other may not then move to `{Y}`. To
    replace an identifier, every document first takes the union, then
    every document drops the old one. A key the document does not hold yet
    still needs the identical set, so an identifier or connection another
    device's document holds is refused as before. A new document joins only
    with the identical set of every holder, so not while the documents
    disagree.
  - **Both sides must opt in.** A document without the flag keeps v0.42.0's
    answer whichever was published first, so setting it on some documents
    cannot pull another document's device into the merge.
  - **Unchanged with the flag on:** a (platform, unique_id) pair in two
    documents, a node id whose document holds a different device, and a
    child device's identifiers held by another document are still refused.
  - **Retract:** retracting one of the documents releases its own claims
    only; the device stays claimed until the last of them is gone. Home
    Assistant keeps the device while any entity is left on it
    (components/mqtt/util.py:502-533 at 2026.11.3).
  - Per document rather than per runtime (`Config`) so a runtime can share
    its hub device and still refuse an accidental collision everywhere else,
    and as a field rather than an option argument because consumers declare
    `PublishBundle(ctx, *discovery.Bundle) (bool, error)` in interfaces of
    their own, which a variadic parameter would no longer satisfy.
    `discovery.Contain` carries the flag into the contained copy.

## [0.42.0] - 2026-11-30

### Added

- `discovery.InspectDocument`: `Inspect` for a device document as read off
  the wire, which never passes through a `Bundle`. It recognises a
  migration request first (no finding), then applies the document-level
  rules Home Assistant 2026.11.3 applies before it builds a component —
  the key sets of the document, `device`, `origin` and each
  `child_devices` entry, the required `device`, `origin` and
  `origin.name`, components or child devices present, each component an
  object with a platform admitted there and a `unique_id` on an entity,
  unique component ids and child identifiers, the shared options' values —
  each a document-scope error, then judges each component as core builds
  it.
- `discovery.DocumentComponents` and `DocumentComponent`: a device
  document's components as Home Assistant builds them — the document's
  shared options merged where the component sets none
  (`DocumentComponent.Inherited` names them), then the component's `~`
  applied, with the document's `device` (and the child's `child_device`)
  and `origin`.
- `discovery.KindTopic`: a topic value core's topic validators refuse
  (not a string, empty, over 65 535 bytes, a NUL, a control character or a
  non-character, a misplaced wildcard on a subscribed topic, any wildcard
  on a published one).
- `CommandConfig.StopDrain` (default `DefaultCommandStopDrain`, 5 s;
  negative means no bound): how long `CommandRouter.Stop` keeps running the
  commands it accepted before it discards the rest, counted into `Dropped`
  and logged once as `publisher.command.stop_discarded`. The budget is the
  router's, not the caller's context, so an ordinary shutdown still runs
  what was accepted.

- `CommandConfig.MaxQueued` and `CommandConfig.MaxQueuedBytes` bound the
  commands waiting on one router worker (defaults
  `DefaultCommandMaxQueued` = 1 024 jobs and
  `DefaultCommandMaxQueuedBytes` = 4 MiB of topic and payload per worker; a
  negative value means no bound). A command that finds its worker's queue
  full is refused and counted; `CommandRouter.Dropped` reports the count.
  The first refusal of an overflow logs `publisher.command.overflow`; the
  overflow ends, logging `publisher.command.overflow_ended` with the number
  refused, with the first command accepted while the queue is at or below
  half its bounds. `Stop` drains accepted commands on the budget
  `CommandConfig.StopDrain` (below).
- `Config.BirthCooldown` (default `DefaultBirthCooldown`, 10 s; negative
  means none): the least time between the end of one birth-triggered
  replay and the start of the next, so a replay longer than the cooldown
  still rests for a full cooldown. Births
  inside it, or while a replay runs, fold into one trailing replay at its
  end, so the last birth is never lost.
- `InstanceConfig.RestartLatch` (default `DefaultRestartLatch`, 30 s, the
  latch openccu-loom put on its own restart when measured on 2026-11-29;
  negative means none): a
  `maintenance/set/restart` within the latch after `Started` is refused at
  warn.
- `ConfigTopic.Topic(prefix)` renders a parsed config topic back exactly,
  every form included; rebuild a retraction topic with it rather than from
  the fields.
- `ConfigTopic.CoreReads()` reports whether Home Assistant reads a config
  on that topic at all: a component it supports, and node and object ids
  its `TOPIC_MATCHER` accepts (`[a-zA-Z0-9_-]+`). `discovery.IsSupportedComponent`
  is the component half.

- `payload.Check(obj)` reports the tag mistakes the harvest skips without
  a word — a kind other than `info`, `config` and `state`, and a `payload`
  tag on an unexported field — for a consumer's own test over the structs
  it harvests.

- `discovery.KindKeyGroup` and `discovery.KindKeyValue`: `Inspect` (and so
  `Contain`) now applies the constraints go-ha-catalog records per key —
  `Exclusive` groups (`availability` with `availability_topic`,
  `image_topic` with `url_topic`), `Inclusive` groups (`preset_modes` with
  `preset_mode_command_topic`, a humidifier's `modes` with
  `mode_command_topic`) and `Allowed` lists (`availability_mode`,
  `precision`, a JSON light's `qos` and `supported_color_modes`, …) — and
  the `icon` (`prefix:name`) and `entity_picture` (URL) validators. Each
  is a component error: Home Assistant refuses the entity.

- `discovery.KindComponentID`, `KindViaDevice` and `KindDefaultEntityID`
  (warnings): a component key outside `[a-zA-Z0-9_-]` (Home Assistant's
  device cleanup splits on spaces and misses the entity), a `via_device`
  naming the device itself (dropped by Home Assistant), and a
  `default_entity_id` of another domain or without a dot.

- `discovery.InspectBody(platform, body, opts)`: `Inspect` for one body of
  the per-entity form. `unique_id` is optional there, so its absence is a
  warning (an error beside a `device.child_device`); every other rule is
  `Inspect`'s. Run `ExpandBody` first on a body read off a broker.
  `ValidateBody` is unchanged and documents that it applies the device
  form's `unique_id` rule.

- `Config.BirthTopic` and `Config.BirthPayload` (defaults
  `publisher.DefaultBirthTopic`, `homeassistant/status`, and `online`):
  where and on what `WatchBirth` hears Home Assistant's birth. Set them to
  what the operator configured in the MQTT integration's options.
- `publisher.ErrRuntimeClosed`: `WatchBirth` after `Close`.

- `publisher.ErrNonFiniteValue`: a NaN or infinity published as a status
  object.

- `publisher.ErrDeviceCollision`: `Runtime.PublishBundle` refuses a
  document whose node id is already another device's document (another
  first identifier), or that carries a (platform, `unique_id`) pair
  another device's published document carries. Home Assistant would
  overwrite the first device or ignore the second entity, silently. The
  usual cause is two device ids that slug to one string, or `UniqueID`
  joining its parts with `_` (`a_b`+`c` = `a`+`b_c`); `topic.SlugID` or a
  naming override cures it. The claims are reserved before the publish, so
  two concurrent colliding documents cannot both pass; a document retracted
  in any way (`Retract`, an empty `Publish`, the sweep, or the supersede
  step of `PublishComponent`) releases them. An entity moving between
  devices is refused while the first device's document still carries it:
  republish or retract that document first.

- `discovery.ExpandBody(body, document)` expands abbreviated keys and the
  `~` topic base as Home Assistant does before it reads a key (in a device
  document's components and its child devices' too), and
  `discovery.IsCoreID` is core's `TOPIC_MATCHER` id class; the tools use
  both.
- `discovery.KindDocumentValue`: `Inspect` refuses the document values
  Home Assistant drops a whole document over — a `configuration_url` or
  `support_url` that is not a URL it accepts, a `qos` other than 0–2.
- `topic.SlugID`: `Slug` for an identity — identical to `Slug` except for a
  non-empty input `Slug` keeps nothing of (no Latin letter, digit or
  hyphen), where it returns `x_` plus 8 hex digits of the input's SHA-256
  instead of the shared `x`. `Slug` itself is unchanged and pinned byte
  for byte. The hash is over raw bytes: NFC and NFD spellings differ.
- `topic.MaxTopicLen` (65 535): `topic.Join` and `SmartHome` return `""`
  for a longer topic, which MQTT cannot carry.

- `publisher.Runtime.BirthTopic()`: the topic `WatchBirth` listens on,
  the resolved `Config.BirthTopic` (`homeassistant/status` unless set,
  whatever the discovery prefix). A consumer that subscribes to Home
  Assistant's birth message on its own takes the topic from here, so the
  two cannot disagree.

### Changed

- **Behaviour:** `Inspect` and `InspectBody` report per-entity refusals core
  makes by value that they did not model, each an error on the entity, so
  `Contain` withholds such a component: topic values (`KindTopic`), `qos`
  outside 0–2, `expire_after` below 0, a list or object where core expects
  a string, a text entity's `max` above 255 or `min` above `max`; in the
  per-entity form also a `device` block with an unknown key, a nested
  identifier or no identity, a malformed `child_device`, and an `origin`
  without `name`. A per-entity `via_device` naming the device's own
  identifier is a warning (`KindViaDevice`), as in a bundle.
  Migration: nothing to change unless a component is now withheld, which
  the warning `publisher.bundle.component_withheld` names.
- **Behaviour:** `origin.support_url` accepts the `homeassistant` scheme:
  core validates it with `cv.configuration_url`, as the device's
  `configuration_url`. It was refused before.
- **Behaviour:** `ErrDeviceCollision` follows Home Assistant's device
  registry: two device blocks are one device when an identifier or a
  connection (a MAC compared in its normalised form) is shared. A document
  whose identifier or connection another document's device or child
  device holds is refused — Home Assistant would merge the two devices —
  and the same device republished with its identifiers reordered, an
  identifier added, or its MAC written in another case or format passes.
  Migration: a bridge that reports two physical devices under one
  placeholder MAC (`00:00:00:00:00:00`) or one shared alternate identifier
  now sees the second refused; drop the shared value from one of them.
- **Behaviour:** a NaN or infinity inside a composite state value is "no
  value" where the slot can say so: an element of a map or slice of
  interfaces (an attribute map, a `payload.For` harvest) is published as
  `null` with the rest of the value. One in a typed slot (a `[]float64`, a
  struct field) refuses the publish with `ErrNonFiniteValue` instead of
  encoding/json's error; the status object refuses any composite carrying
  one.
- **Behaviour:** `CommandRouter.Stop` no longer runs every accepted
  command whatever it takes: it stops after `CommandConfig.StopDrain`
  (5 s by default) and discards what has not started. Migration: a
  consumer that needs every accepted command run sets a larger or a
  negative `StopDrain`.
- **Behaviour:** `Config.BirthPayload` is trimmed as the received payload
  is; a blank one means the default `online`. Migration: none — the field
  is new since v0.41.0, which compared the received payload, trimmed, with
  `online` alone.
- **Behaviour:** `StatePublisher` carries a reset epoch: a write in flight
  across `Reset` settles ungated, so the same value goes out once more on
  the new connection (envelope and status object). Over a `Generational`
  transport a `StatePublisher` (from `StateFor` or `NewStatePublisher`)
  resets itself on the first call after a reconnect, as `Runtime` does.
  Migration: none; a consumer that calls `Reset` in its connect hook over
  a `Generational` transport may drop the call.
- **Behaviour:** `ExpandBody` copies only the maps it rewrites (the body,
  `availability` entries, `origin`, `device`, `child_device`, each
  `child_devices` entry, each component); every other value — an unknown
  key's subtree, a list of options — is shared with the input. A caller
  that modifies a nested value of the result in place copies it first.
- `ExpandBody` renders a numeric `~` as Python does in core's f-string
  where the decoded value allows it (`1e+20`, `1.5e-05`); a whole number
  stays an integer.
- `ParseSet` finds `val` in one pass over the top level of the object
  instead of decoding every key into a map; the result is unchanged, the
  work per payload is bounded by its size.
- `Runtime.Close` and the rebuild-per-connection recommendation state the
  retire order: close the old runtime (and cancel its sweep) before the new
  one calls `WatchBirth`, since the birth subscription is taken down by
  its filter.
- `RenderRawValue` states Home Assistant's 255-character limit on a state.
- `hacheck` judges a device document as Home Assistant does: a document
  core drops whole (no `origin`, an unknown key at the document, device,
  origin or child-device level, `~` at the document level, a wildcard
  shared `command_topic`, …) is blocking; each
  component is judged as core builds it, with the document's shared
  options inherited (a platform that does not know one strips it
  silently, so it is not reported); and `Inspect`'s later rules (unit
  against device class, number bounds, topic values, …) are reported
  beside `ValidateBody`'s. `hadoctor` reads inherited state and command
  topics, and reports a document core refuses whole as `malformed-config`
  without counting its components as entities.
- `hacheck` and `hadoctor` report a config Home Assistant cannot parse —
  invalid UTF-8, a lone surrogate escape, nesting deeper than 1 024 levels
  (core's JSON parser, orjson 3.13.0, refuses each) — instead of calling it
  clean, and bound the decode work per config payload (at most 1 MiB and
  100 000 values), reporting a larger one as not checked.
- `hadoctor` judges a capture by what is retained at its end: a later
  config on a topic replaces the earlier one and a retraction removes it,
  so a live capture no longer reports retracted entities and a correctly
  done migration is no form conflict; a form conflict needs the same
  platform and unique id. A capture whose configs were all retracted exits
  0. A retained discovery migration request is not an entity: `hadoctor`
  reports it as the advisory kind `migration-request`, `hacheck` as an
  advisory finding.
- `hacheck` prints at most 200 findings per record and clips a finding's
  text to 512 bytes; `hadoctor` clips a diagnosis's text and names at most
  three topics per form in a form conflict, with a count of the rest.
- README: the broker ACL table names `Config.BirthTopic`
  (`homeassistant/status` by default) as the birth topic.
- **Behaviour:** `Runtime.Sweep` no longer clears or forgets a document
  published beside its retraction: a `Publish` or `PublishBundle` of a
  topic the sweep is retracting waits for that retraction (one round
  trip), and the document keeps its declared state, its claims and the
  per-entity configs it keeps. A retraction (`Retract`, an empty
  `Publish`, the supersede step, the sweep) forgets a config only while no
  newer write of the same topic has started, and the claims of a published
  device document survive a failed publish or a retraction of the same
  topic that finishes beside it. When a newer write overtakes a retraction
  or a write fails, the dedup gate of the topic opens, so the next
  identical publish goes out. Migration: none for a caller, except that
  such a `Publish` or `PublishBundle` can now return its context's error
  while it waits; a test transport must not hold a sweep retraction until
  a `Publish` of the same topic returns.
- A `Sweep` or a supersede snapshot that gives up waiting for the snapshot
  slot leaves no goroutine behind.
- The router's and the maintenance handler's per-message diagnostics are
  limited per kind at debug level as at warn level.
- The supersede snapshot keeps a fixed-size hash per retained config, at
  most 65 536 of them per connection; past that the connection takes the
  blind supersede round and warns once.

- **Behaviour:** `CommandConfig.QueueDepth` no longer warns once per job
  past the soft depth: `publisher.command.backlog` is logged when the depth
  crosses it and `publisher.command.backlog_cleared` (info) when the
  backlog is down to half of it. The router's delivery diagnostics run
  after its route lock is released, so a logger may call back into the
  router.
- **Behaviour:** a panic in a command handler or in a birth replay (which
  includes `Config.OnResync`) is recovered and logged
  (`publisher.command.handler_panic`, `publisher.birth.panic`) with its
  type and, for the first ten, its stack — never its value — and the worker
  goes on with the next job. go-mqtt v1.9.0 does the same for the handlers
  it runs on its read loop. Migration: a consumer that wants a handler
  panic to end the process recovers and exits in its own handler; a test
  that expected a panic to escape asserts the log line instead.
- **Behaviour:** `InstanceConfig.Shutdown` runs at most once per
  `Instance`; a further `restart` is logged at debug and ignored.
  Migration: a `Shutdown` that returns without ending the process needs
  a new `Instance` before a later `restart` can call it again; a test that
  sends `restart` twice expects one call.
- **Behaviour:** `Runtime.Close` cancels a birth replay in flight and drops
  one still waiting out the cooldown, instead of waiting for them. A test
  that published a birth and called `Close` straight after must now wait
  for its `OnResync` first.
- **Behaviour:** `ParseSet` trims the unwrapped string of `{"val": "…"}` as
  it trims a plain payload, and reports `ErrEmptySet` for an empty or blank
  one: `{"val":" on "}` and ` on ` now arrive as the same `Text`, and
  `{"val":""}` is dropped as an empty `set` is. Migration: a handler that
  needs leading or trailing spaces of a text value, or treated
  `{"val":""}` as a command, reads the raw payload instead of `ParseSet`.
- **Behaviour:** `Runtime.Sweep` collects only retained deliveries. A
  config published live inside the window is no longer counted, inspected
  or retracted; the subscribe-time replay, the pass's subject, is
  unchanged. The in-memory test transports that replay retained configs
  must pass `retained = true`, as a broker does.
- **Behaviour:** `ParseConfigTopic` reads
  `<prefix>/device/<node_id>/<object_id>/config` as a device document
  (`Bundle: true`, both ids set), as Home Assistant does, instead of as an
  entity of platform `device`; the tools' capture reader does the same. A
  consumer that rebuilds a topic from a `ConfigTopic` should use
  `ConfigTopic.Topic`. A topic of more than four levels under the prefix
  (`config` included) is refused before it is split.
- **Behaviour:** the command router splits an inbound topic once per
  delivery, bounded by its longest route, instead of once per route.
- **Behaviour:** peer text in the router's and the instance's log lines —
  inbound topics and payloads — is cut to 256 bytes with its length, and
  `publisher.command.unroutable`, `publisher.command.rejected` and
  `publisher.maintenance.unknown` log their first ten occurrences, then one
  in a thousand, each with a running count.
- **Behaviour:** `topic.Safe` (and so `topic.Join` and every layout)
  also replaces control characters (C0, DEL, C1), the Unicode
  non-characters (U+FDD0–U+FDEF, U+xxFFFE/U+xxFFFF) and U+2028/U+2029 with
  `_`, and `topic.Join` replaces a `$` that would open the topic. mosquitto
  refuses such topics, or they fall into the broker's `$` namespace, so
  only topics that could not be used before change. A topic retained under
  the old spelling on a broker that accepted it needs the usual sweep. The
  `SmartHome` item path keeps a leading `$`, since it is not the first
  level. `Slug` and `Safe` now document that they are not injective.
- **Behaviour:** `hacheck` and `hadoctor` report a config payload that is
  not a JSON object as a blocking finding for its topic (`hadoctor` kind
  `malformed-config`, exit 1) instead of ending the run with exit 2; a line
  that is not a record is still an error. Non-printable characters from a
  capture — topics, labels, finding texts and the reader's error — are
  printed escaped (`\x1b`) instead of raw. Migration: a script that read
  exit 2 as "a config is malformed" reads exit 1 and the finding; exit 2
  stays for a capture the tool could not read (a line that is not a
  record).
- `Runtime.Sweep`'s window keeps back a quarter of the caller's remaining
  budget for the teardown and the retractions, now at most 2 s (was 1 s).
- Docs: `SweepRequest.Inspect`, `Command` and `CommandConfig.OnUnroutable`
  name their peer-controlled fields and that `Inspect`'s body and
  `OnUnroutable`'s payload are valid only during the call;
  `InstanceConfig.MaintenanceDisabled` says the maintenance topic needs a
  broker ACL; `WatchBirth` states Home Assistant's default birth is not
  retained (core `components/mqtt/const.py:315`, `:365-370` at 2026.11.3).

- Dependencies: `sukramj.dev/go-mqtt` v1.9.0 (was v1.8.0) and
  `sukramj.dev/go-ha-catalog` v0.5.0 (was v0.4.0). go-mqtt v1.9.0 is
  additive; none of the identifiers it deprecates is used here.
  go-ha-catalog v0.5.0 returns a deep copy from every `Load…` call.
- `discovery` decodes the catalog once per process instead of on every
  `Validate`, `ValidateBody`, `Inspect` and `Render` call; under
  go-ha-catalog v0.5.0 each decode allocated about 290 KB. The answers are
  unchanged: the 7 890 results of `Validate`, `ValidateBody` and `Inspect`
  over the equivalence corpus of `TestValidateIsUnchanged` are identical
  under the v0.4.0 and the v0.5.0 tables (measured 2026-11-30), and the
  table rows that differ between the two (`radio_frequency` device classes,
  a blank unit for three `number` device classes) are rows `discovery` does
  not read.
- `discovery/gen_fields.go` regenerated from the go-ha-catalog v0.5.0
  snapshot (HA 2026.11.3); only the header line changes, the field set is
  unchanged.

- **Behaviour:** `payload.For`/`ForWith` resolve field names as Go's
  promotion does: the shallowest field of a name wins, tagged or not, and
  two fields of one name at the same depth are both dropped. Before, the
  field declared later won, and an omitted zero outer field let an embedded
  one through. A nil embedded pointer contributes nothing instead of
  panicking, a type that embeds itself is walked once instead of never
  returning, and a kind other than `Info`, `Config` and `State` matches no
  field (it matched a field tagged `unknown`). Migration: a struct that
  relied on the later of two same-named fields winning, or on one of two
  same-named fields at one depth, renames or tags one of them.
- **Behaviour:** `payload.ParamFloat64` returns only finite values and
  reads strings in decimal only: `NaN`, `Inf`, `-infinity`, hexadecimal
  floats (`0x1p4`) and digit underscores are `ErrInvalidParam`, as is a
  non-finite float in the map; `ParamInt32` refuses a NaN. Migration: a
  consumer whose parameters can arrive in one of those spellings parses
  them itself; one that passed a NaN or an infinity through handles the
  error.
- **Behaviour:** `payload.ParamString` writes a float in plain decimal
  (`1000000`, not `1e+06`) and refuses a NaN or an infinity. Migration: a
  test that expected the exponent form expects the decimal one; a caller
  that can hold a non-finite float handles the error.

- **Behaviour:** `Inspect` judges a few keys as Home Assistant core
  2026.11.3 does: `device_class` (every platform but `humidifier`) and a
  sensor's `state_class` are lowercased first, a numeric `unique_id` counts
  as one, a light without `schema` is the `basic` light (its required
  `command_topic` and key set apply; `schema` is lowercased), an `infrared`
  entity without `schema` and a `schema` naming no variant are errors, a
  state class that is not a sensor state class is an error (it was a
  warning), and a non-finite number bound is `KindNumberBounds`. Messages
  quote the body values they print. Migration: nothing to change unless a
  component is now withheld, which the warning
  `publisher.bundle.component_withheld` names; a test that matched a
  message text matches the quoted value.
- **Behaviour:** `Inspect` judges child devices as `Bundle.MarshalJSON`
  encodes them: a declared child that carries no component is not in the
  document, so its missing or repeated identifier is a warning instead of
  a document error; and a `unique_id` duplicated between the device and a
  child device is blamed on the component Home Assistant processes later
  (the device's own components come first, then each child's).
- **Behaviour:** a state class impossible for its device class is no
  longer strippable: `Contain` with `StripWarnings` keeps it, because Home
  Assistant keeps it and compiles long-term statistics for it. Migration:
  a consumer that relied on `StripWarnings` to drop such a state class
  leaves it out of the description itself.

- Build: `make generate-check` (and CI's generated-file step) fails when
  `discovery/gen_fields.go` is not tracked, and the Makefile runs the
  pinned gofumpt (`GOFUMPT_VERSION`) by default. A test compares the Go
  type of every key `Component` declares itself with the catalog's, and a
  golden file pins `Validate`'s verdict over its test corpus, so a catalog
  bump shows what it moves. `Inspect` derives the non-entity platforms
  from the catalog instead of a hand table.

- **Behaviour:** `WatchBirth` listens on `Config.BirthTopic`, by default
  `homeassistant/status` whatever `Config.Prefix` is — Home Assistant
  derives its default birth topic from the constant default prefix, not
  from the configured discovery prefix. A runtime with a non-default
  prefix watched `<prefix>/status` and never heard the default birth.
  Migration: a consumer whose operator configured a birth topic passes it
  as `Config.BirthTopic`; `BirthTopic(prefix)` stays and documents that it
  is the birth topic only under the default prefix.
- **Behaviour:** `Runtime.Close` is final: it takes the birth subscription
  down (best effort, on a bounded context of its own), and `WatchBirth`
  afterwards returns `ErrRuntimeClosed` instead of subscribing a watch
  that drops every birth. Migration: a consumer that called `WatchBirth`
  again on a closed runtime (on a reconnect) builds a new `Runtime` per
  connection, the shape `Runtime`'s documentation recommends.
- **Behaviour:** `SetValue.Number` reads decimal numbers only, as spec
  §5.3 says: Go's hex floats (`0x1p4`) and digit underscores (`1_000`) are
  `ErrSetConversion`. Migration: a handler that must accept those
  spellings parses `SetValue.Text` itself.

- **Behaviour:** a shared-subscription command route (`$share/<group>/…`)
  is subscribed without No Local — by the router and by `gomqtt`'s
  `SubscribeNoLocal` and `SubscribeAttributed` — because MQTT 5.0 forbids
  No Local there and go-mqtt refuses to encode it, so such a router never
  started. `CheckDisjoint` is that route's only echo guard.

- **Behaviour:** `Runtime.PublishBundle` refuses a node id Home Assistant
  ignores (empty, or outside `[a-zA-Z0-9_-]`) with an error wrapping
  `discovery.ErrUnpublishable`, also without `Config.Contain`; it used to
  publish `<prefix>/device//config` and report success. Migration: none
  for a bundle from `Render` under the default `NodeID` (`topic.Slug` of
  the device id); a consumer whose `Context.NodeID` or own code sets
  `Bundle.NodeID` keeps it within `[a-zA-Z0-9_-]` and non-empty
  (`discovery.IsCoreID`).
- **Behaviour:** the runtime's memos follow the broker more closely: a
  supersede retraction or a config publish in flight while the connection
  is reset is not recorded as done for the new connection (it is sent
  again); publishing a config topic again clears its supersede memo, so the
  next document of the other form retracts it again; the per-entity topics
  a document's withheld components keep from the sweep are replaced only
  once the new document is published (the old and new sets are both spared
  until then), and are released when the document is retracted (`Retract`,
  an empty `Publish`, the sweep or `PublishComponent`'s supersede step).
  `Runtime.Retract` skips an empty topic,
  as `StatePublisher.Evict` does.

- **Behaviour:** a non-finite float (NaN, ±Inf) is "no value" in every
  state encoding: `null` in the JSON envelope (it used to fail the marshal
  and leave the previous value retained), `None` on a raw topic (it was
  `NaN`/`+Inf`, which Home Assistant's numeric sensor rejects per message),
  and `ErrNonFiniteValue` from `PublishStatus`/`PulseStatus`.
  `RenderRawValue` and `Envelope.JSON` apply the same rule, to any float
  kind (a named `float64` type, a pointer to one) as well. Migration: a
  caller of `PublishStatus` or `PulseStatus` that can hold a non-finite
  value handles `ErrNonFiniteValue` (the item is not published); a test
  that expected `NaN` or `+Inf` on a raw topic expects `None`, and one
  that expected an envelope marshal error expects `null`.
- **Behaviour:** a typed nil status value (a nil pointer in the interface)
  is `ErrNilStatusValue`, as a nil one is; it published `{"val":null}`.
  Migration: a caller that published a typed nil to clear an item handles
  `ErrNilStatusValue`, as for a nil value.

- **Behaviour:** `discovery.Render` leaves an identifier without a value
  out of the device block (and a child device's); it was listed as
  `<namespace>:`. Migration: give every identifier that should be
  published a value; a test that expected `<namespace>:` expects it
  absent.

- **Behaviour:** a replay (`Republish` of `Runtime` and `StatePublisher`)
  no longer leaves the dedup gate closed over bytes the broker may not
  hold: every write carries a stamp, and only the latest write of a topic
  closes its gate. A publish that lands while a replay is in flight wins;
  a retraction beside a replay stays retracted; `Republish` closes the
  gate it replayed through, so after `Reset` + `Republish` an identical
  publish is not sent once more.
- **Behaviour:** a `Bundle` without components encodes `"components":{}`
  instead of `null`, which Home Assistant refuses the whole document over.
- **Behaviour:** `CommandRouter.Stop` and the rollback of a failed `Start`
  unsubscribe on their own context (the caller's values, its cancellation
  dropped, at most 5 s), so a shutdown context that has already ended no
  longer leaves the filters registered on the client, and a `Start` that
  failed because its context ended can be retried instead of closing the
  router. A SUBSCRIBE of the router or of a snapshot window that fails (a
  timeout may have left it applied at the broker) is followed by an
  UNSUBSCRIBE of that filter. Migration: a test transport that counts
  UNSUBSCRIBEs, or refuses one for a filter it never subscribed, expects
  one after each failed SUBSCRIBE.
- **Behaviour:** a command delivered while `CommandRouter.Start` is still
  subscribing runs only once `Start` has succeeded; a `Start` that fails
  drops such commands, counts them in `Dropped` and logs
  `publisher.command.start_discarded`, instead of running them before it
  returns its error. Docs: a handler must not call `Stop` or `WaitIdle`.
  Migration: none; a caller that retries a failed `Start` gets no replay
  of the dropped commands, which `Dropped` counts.
- **Behaviour:** `Runtime.Sweep` and the `SupersedeObserved` snapshot
  subscribe `<prefix>/+/+/config` and `<prefix>/+/+/+/config` instead of
  `<prefix>/#` (two SUBSCRIBE/UNSUBSCRIBE pairs per window). They cover
  every config topic form, and a retained birth on `<prefix>/status` no
  longer reaches `WatchBirth` on every sweep and starts a replay. A config
  delivered twice in one window is counted, inspected and retracted once,
  and the snapshot counts only retained configs. Migration: a test
  transport that delivers retained configs only to a `#` filter, or that
  counts the subscriptions under the prefix, matches the two filters and
  expects two SUBSCRIBE/UNSUBSCRIBE pairs per window.
- **Behaviour:** a `SupersedeObserved` snapshot that fails falls back to
  the blind retraction round for the rest of the connection and warns
  once, instead of being retried and warned about on every
  `PublishBundle`.
- The maintenance topic's warnings are each rate-limited, an accepted log
  level is logged only when it changes, and the birth handler compares a
  payload without copying it. `StateFor`'s
  `publisher.state.pulse_qos_unstated` warning says when `StateConfig.QoS`
  was inherited from the runtime. `Runtime` documents the
  one-writer-per-topic contract `StatePublisher` states.
- **Behaviour:** `model.Identity.Valid` holds only when the primary
  identifier has a value (`UID` non-empty); a connection-only identity or
  one whose primary is empty is no longer valid, so `Render` refuses it
  instead of rendering it under the shared node id `x`. Migration: give
  every device a non-empty first identifier. A zero identifier no longer
  makes two identities `Equal`.
- **Behaviour:** `model.Slot.Key` (and `String`) quote every segment, so
  two different coordinates never share a key; `Equal` compares the
  fields. The spelling changed (`["s"]|"d"|""|1|["x"]`); a consumer that
  persisted or parsed keys must not — they are map keys, not a format.
- `model.Description.Clone` copies the pointer fields and each option
  label's translations; only `Extra`'s values remain shared.
  `Localized.In` matches a key spelled in another case or with spaces and
  falls back from a regional tag (`de-AT`) to its language;
  `Availability.Resolved` returns a copy.
- **Behaviour:** `topic.Default` renders `""` ("no topic") for a slot
  without an address from `State`, `Command` and `Availability`, as
  `Pulse` already did. Migration: give the slot an address.
- **Behaviour:** `NewSmartHome` and `NewSmartHomeMultiLevel` refuse a name
  with invalid UTF-8, a control, a space, U+2028/U+2029 or a non-character
  (`ErrInvalidName`) — every topic of such an instance was refused at
  publish. Migration: an instance name with a space must be changed.
  `Layout`, `Default` and `SmartHome` document that distinct slots can
  render one topic, and which leaves are reserved.
- **Behaviour (tools):** `hacheck` and `hadoctor` expand abbreviated keys
  and the `~` topic base before reading a config, read the components of a
  document's `child_devices` (labelled `<node>/<child>/<key>`), and report
  a config on a topic Home Assistant never reads — an unsupported platform,
  or a node or object id outside `[a-zA-Z0-9_-]` — as one blocking finding
  (`hadoctor` kind `ignored-config`) instead of validating its body. A
  blank or `null` config payload is not a JSON object; only an empty
  payload is a retraction. A positional argument is exit 2 with a usage
  line; `-h` exits 0.
- **Behaviour (tools):** `hacheck` prints findings as each record is
  checked and keeps only the counts, at most 50 per entity per record
  (then "… and N more"). `hadoctor` reports each dead availability or
  state topic once, with the number of entities it gates and the first
  three, caps the report at 10 000 diagnoses, treats a topic retracted
  after its last value as unpublished and reports an over-long capture
  line with its number. Work and output are linear in the capture.
- **Behaviour:** the sweep's warning for a retraction that fails,
  `publisher.sweep.retract_failed`, is rate-limited as the router's
  peer-driven lines are (the first ten, then one in a thousand, each with
  its running `count`).
- The working notes are no longer part of the module, so the module zip a
  `go get` downloads does not carry them (983 kB to 741 kB, measured
  before the release).
- `Runtime.Publish` and `PublishBundle` document that the dedup gate
  records what was sent, not what Home Assistant applied: core 2026.11.3
  drops the rest of a device document while one of its components is still
  being added, and a birth replay (`Republish`) cures it.
- Every Home Assistant core citation is read at core 2026.11.3, the
  snapshot go-ha-catalog v0.5.0 carries; each citing file carries a pin
  note, and `TestCoreCitationsArePinned` turns red when the catalog's
  snapshot moves. `make cite-check CORE=<core export>` resolves every
  citation in a core export and lists each cited range whose lines changed
  against the committed fingerprints (`script/citecheck/citations.tsv`).
- `make cover-check` keeps the test output in `cover-test.log` and prints
  it when a test fails; the floor is statement-weighted per package (the
  figure `go test -cover` prints) instead of the average of the functions'
  percentages.
- CI calls the make targets, so the Makefile is the one place tool versions
  are pinned; `make lint` and `make vuln` run the pinned golangci-lint and
  govulncheck through `go run`. New `make tidy-check` in the lint job. A
  failing fuzz smoke run keeps its crashers as a workflow artifact.
- `hadoctor`: `no-availability`, `orphan-availability` and
  `migration-request` are advisory (exit 0), as the code always had them;
  the README and the package doc said otherwise.
- `topic.Slug`'s `ae`/`oe`/`ue`/`ss` expansion is this module's convention:
  Home Assistant's own slugify (python-slugify 9.1.3) writes `Größe` as
  `grosse`. `Slug` is unchanged.
- README's table of what Home Assistant refuses is re-read at core
  2026.11.3: the whole-document refusals now include the `origin` block,
  the document-level shared options, child devices and duplicate component
  ids, and `entity_category: config` on a sensor or binary sensor is a
  schema refusal.

- **Behaviour:** the errors of `SetValue.Bool`, `Number` and `Enum` cut
  the peer's value as the router's log lines do (the first bytes and the
  length), so a payload of packet size no longer becomes an error string of
  up to four times that size.
- **Behaviour:** a value that contains itself (a map holding itself, for
  example) is refused at once with encoding/json's cycle error by
  `Envelope.JSON`, `RenderRawValue`, `PublishValue` and `PublishStatus`;
  since the non-finite rule above it could be walked to the depth bound
  instead, which did not return. `ErrNonFiniteValue` is reported only for
  a NaN or an infinity, never for a cycle, and now also for one in
  `Observation.Ext`, where it was encoding/json's error.
- **Behaviour:** on a raw-encoded topic a value of a named scalar type
  (`type Mode string`, `type Celsius float64`; the value, not a pointer to
  it) renders as its kind does:
  a named string unquoted, a named float in decimal (`1000000000000000000000`,
  not `1e+21`). A type that implements `json.Marshaler` or
  `encoding.TextMarshaler` keeps its own encoding, and so does
  `json.Number`. Migration: a template
  that removed the quotes of such a value no longer needs to.
- **Behaviour:** `Runtime.PublishComponent` refuses a node or object id
  outside `[a-zA-Z0-9_-]` and a platform Home Assistant does not subscribe
  discovery for, with an error matching `discovery.ErrUnpublishable`,
  before anything is published or retracted — as `PublishBundle` refuses
  its node id. Such a config was never read, and a `/` in the node id made
  the retraction of the superseded document clear another document's
  topic. Migration: keep both ids within `discovery.IsCoreID`.
- **Behaviour:** when a birth replay finds a config or state topic
  retracted beside it and retracts it once more, a `Publish` (or
  `PublishStatus`) of that topic started meanwhile waits for that
  retraction and lands after it, and one already on the wire keeps its
  gate open, so the next identical publish goes out. Before, the entity
  could stay deleted until the next birth. Migration: none for a caller; a
  test that publishes from inside a transport hook during the replay's
  re-retraction does so in a goroutine.

### Deprecated

- `publisher.BirthTopic(prefix)`: under a non-default discovery prefix it
  is not where Home Assistant announces itself, which is why `WatchBirth`
  listens on `Config.BirthTopic`. Migration: subscribe to
  `Runtime.BirthTopic()`.

### Removed

- **Breaking:** `publisher.AvailabilityPublisher`, `NewAvailability`,
  `AvailabilityConfig`, `ErrNoAvailabilityLayout` and
  `ErrStatusItemAvailability`. No consumer constructed the type (measured
  on the nine consumers' `origin/main`, 2026-11-29), and it
  carried confirmed defects of its own. Migration: publish device
  availability with a second `StatePublisher` (retained, QoS 1 by default,
  gated on transitions) — `Publish(ctx, layout.Availability(DeviceSlot(dev,
  e)), []byte("online"))`, `Reset` on reconnect, `Evict` to retract; the
  parent level uses `ParentSlot`, the self level `SelfAvailabilityPayload`
  on the state topic of the availability binding, and under
  `discovery.StatusObjectEncoding` the device's `online` item is written
  with `PublishStatus`. `DeviceSlot`, `ParentSlot` and
  `SelfAvailabilityPayload` stay.
- **Breaking:** the `catalog` package (`sukramj.dev/go-hamqtt/catalog`:
  priority rules as a `model.Enricher`, a static table as a
  `model.EntitySource`). No consumer imported it (measured on the nine
  consumers' `origin/main`, 2026-11-29). Migration: implement the
  two `model` interfaces in the consumer; they are unchanged.
- **Breaking:** `discovery.Dynamic`. Nothing in the module read it and
  no consumer implemented it (measured on the nine consumers'
  `origin/main`, 2026-11-30); a marker the library does not act on
  promised a re-render it never did. Migration: delete the
  `DiscoveryTriggers` method, or keep it as a method of your own type;
  re-render by publishing the changed bundle.

## [0.41.0] - 2026-11-26

### Changed

- **Breaking:** the module path is now `sukramj.dev/go-hamqtt` (was
  `github.com/SukramJ/go-hamqtt`). Update imports and `go.mod`; the vanity
  path resolves to the same repository.
- Dependencies moved to their vanity paths: `sukramj.dev/go-mqtt` v1.8.0 and
  `sukramj.dev/go-ha-catalog` v0.4.0.
- `discovery/gen_fields.go` regenerated from the go-ha-catalog v0.4.0
  snapshot (HA 2026.10.4); only the header line changes, the field set is
  unchanged.

## [0.40.0] - 2026-11-14

### Added

- **Child devices** (`child_device`, `child_devices`): an entity can sit on a
  child device of its device — a logical part of the same product, one outlet
  of a power strip — where `Via` / `via_device` links two products. Home
  Assistant reads both keys from core 2026.11.0. A child carries identifiers
  and a name only; the device block keeps describing the parent. Purely
  additive: a device without a child renders byte-identically in both forms.
  - **Per-entity form:** `model.Device.Child` and
    `discovery.DeviceInfo.ChildDevice` render `device.child_device`;
    `DeviceFromInfo` and `NewDeviceInfo` carry it in both directions.
  - **Device bundle:** `Bundle.AssignChild` (`Bundle.ChildDevices`,
    `Bundle.ChildOf`) puts components on a child, and the bundle encodes them
    as `child_devices`. `Bundle.Components` stays the one flat map of
    everything the document declares, so `Remove`, `RemoveComponents`,
    `KeepSet`, `Contain` and the publisher's sweeps need no change.
    `Render` refuses a `model.Device` with a `Child`, which cannot say which
    entity sits where.
  - **`Inspect`** reports as document errors (`KindChildDevice`) a
    `child_device` in a bundle's device block, a child without an identifier,
    an identifier shared between children or with the device, and a
    component assigned to an undeclared child; a device trigger or tag on a
    child is `KindPlatformUnsupported`.

  How to tell whether it applies: a core before 2026.11.0 refuses a
  per-entity config whose device block has the key, and a whole device
  document that has `child_devices`. Setting either is a decision about the
  Home Assistant version of the fleet, which this module cannot see.

## [0.39.0] - 2026-10-27

### Added

- **`discovery.LawnMowerFields.StopCommandTopic` / `StopCommandTemplate`**
  (`stop_command_topic`, `stop_command_template`): the generated discovery
  fields follow go-ha-catalog 0.3.1 (snapshot 2026.10.0), which records the
  lawn mower's stop command. Purely additive; an unset field is omitted.

### Changed

- go-mqtt `v1.6.0` → `v1.7.0` (purely additive upstream: a TLS helper for
  private-CA brokers). Nothing in this module's API or behaviour changes.
- go-ha-catalog `0.3.0` → `0.3.1`.

## [0.38.0] - 2026-10-12

### Security

- Built with Go 1.27.2, which fixes Go standard-library vulnerabilities
  (net/http and HTTP/2, crypto/tls, net/textproto, html/template).
- golangci-lint v2.14.0 (reads Go 1.27.2's export data).

### Added

- **`publisher.Config.SupersedeObserved`**: `Runtime.PublishBundle` retracts
  a superseded per-entity config only where the broker still retains one.
  The first supersede step on a connection opens one snapshot window over
  the discovery prefix (`Config.SweepWindow`); topics it did not see are
  memoised as done without a message. Topics outside the prefix, and every
  topic when the snapshot cannot be taken, are retracted as before. Opt-in,
  so a consumer that sets nothing behaves exactly as before. The trap it
  closes: Home Assistant checks the discovery topic before the payload
  (core `components/mqtt/entity.py:1153-1187`), so each blind retraction
  that reaches an entity already owned by a device document is logged as
  a conflicting discovery message, on every connection, long after the migration finished. A reader tells whether it applies to
  them by that WARNING in Home Assistant's log naming a
  `homeassistant/<platform>/…/config` topic for an entity on
  `homeassistant/device/…/config`. Measured on 2026-10-12: 79 such lines
  per restart from a three-appliance go-homeconnect2mqtt 0.16.0. The cost is
  the window on the first bundle of a connection, and a retained config the
  window misses stays until the next connection.
- **`docs/open-items.md`**: what is known to be unfinished across this module
  and its six consumers as of v0.37.0, mostly left over from the
  mqtt-smarthome 2.0 wave (openccu-loom ADR 0083). Each entry points at the
  ADR section, changelog entry, file or PR that holds the detail. Documentation
  only.

## [0.37.0] - 2026-10-06

### Added

Validation that says what Home Assistant does, and the containment that
follows from it. All of it is new API; nothing existing changed its answer.
How to tell whether this applies to you: it does if your publish path
withholds a device document when `discovery.Validate` returns an error.

The premise this module's doc comments stated — that Home Assistant drops a
device document whole over a malformed component — is wrong for current
Home Assistant, and the comments are corrected. Read off core 2026.10.0b2
and exercised against its real schemas: a document is refused as a whole
only over its `device` and `origin` blocks, its shared availability
options, and each component's `platform` and `unique_id`
(`components/mqtt/schemas.py:194-227`, `discovery.py:304-313`); everything
else is validated per component and costs that entity
(`components/mqtt/entity.py:324-347`); unknown keys are stripped, not
refused (`extra=REMOVE_EXTRA`). Measured on 2026-10-06: go-homeconnect2mqtt
0.15.0, following the old comment, withheld every appliance's document over
one timestamp sensor's `state_class: measurement` — which Home Assistant
only logs a warning about (`sensor/__init__.py:620-645`).

- **`discovery.Inspect(b, InspectOptions) Findings`**: every finding with
  its `Scope` (`ScopeDocument` / `ScopeComponent`), the component key it is
  attributed to (empty for the document's own keys), a stable
  `FindingKind`, a `Severity` (`SeverityError`: Home Assistant refuses the
  thing in scope; `SeverityWarning`: it accepts it and strips, rewrites or
  logs), the offending `Keys`, whether the warning is `Strippable`, and the
  message. `Findings.Errors`, `Warnings`, `ForComponent`,
  `DocumentErrors` and `FailingComponents` decide with it. Classified
  differently from `Validate`, each against core: an unknown key and a
  state class impossible for its device class are warnings; an empty
  `origin.name` is a warning (`Origin` always encodes the key and cv.string
  accepts `""`); no components is a warning; a missing `platform`, an
  unsupported platform and a missing `unique_id` are document errors
  attributed to their component — curable by withholding it; `unique_id` is
  not required on `device_automation` and `tag`.
- **New checks, in `Inspect` only**: `entity_category` outside
  config/diagnostic, and `config` on `sensor`/`binary_sensor`; a `number`
  step below 0.001, min > max after the 0/100 defaults, a bound that is not
  a number, and NaN/±Inf (which encoding/json cannot encode, so the whole
  document fails to marshal); a sensor unit outside its device class's or
  state class's unit set; a non-numeric sensor (`date`, `enum`,
  `timestamp`, `uptime`) with a unit; an empty `options` list;
  `last_reset_value_template` without `state_class: total`; and keys other
  than the four in a component's `availability` entry (stripped by Home
  Assistant, so a strippable warning).
- **`discovery.Contain(b, ContainOptions) *Containment`**: the document
  Home Assistant would accept. Components with an error are withheld and
  reported in `Withheld`; with `StripWarnings`, strippable keys are removed
  and listed in `Stripped`; `Publishable`/`Err` (matching
  `ErrUnpublishable`) refuse only for an error on the document's own keys or
  when nothing is left. The input is never modified.
- **A withheld component is never a tombstone.** `Bundle.Withheld` records
  what containment took out; `Bundle.Remove` and `Bundle.RemoveComponents`
  skip those keys, so the natural removal diff cannot delete the entity and
  its registry entry; `Bundle.KeepSet()` is the prior set to remember for the
  next diff. `publisher.WithheldTopics` names a withheld component's old
  per-entity config topics, `Runtime.PublishBundle` keeps them away from
  `Runtime.Sweep` (`Runtime.Kept` lists them), and supersedes them once the
  component is published again.
- **`publisher.Config.Contain` and `Config.OnContained`**: opt-in
  containment inside `Runtime.PublishBundle`, the publish path all six
  consumers share. Nil publishes exactly the bytes it is given, as before.
- **`topic.FunctionHA`, `topic.IsReservedFunction`, `SmartHome.HA`**: the
  adapter function `<name>/ha/<item…>` openccu-loom uses for
  Home-Assistant-native documents. `IsFunction("ha")` stays false: a
  consumer refuses to start when an operator's site identifier is one
  `IsFunction` reports, so widening it would stop an installation whose
  site segment is literally `ha` on a dependency bump. A guard that should
  include the adapter function calls `IsReservedFunction`.
- **`publisher.InstanceConfig.ExtraFunc`**: `info` fields resolved at every
  render, applied after the static `Extra`; reserved keys are dropped with a
  warning as for `Extra`.
- **`discovery.StatusAttributesTemplate`** (`{{ value_json.val | tojson }}`).
- **`StdContext.AvailabilityFrom` and `discovery.BindingSlot`**: the
  availability list with the device level resolved from a slot of the
  caller's choosing — the entity's first binding, for a tree that keys the
  `online` item on a bare serial or MAC rather than the device UID.
  `StdContext.Availability` renders exactly as before.

### Unchanged, and checked

- **`Validate`, `ValidateIgnoring`, `ValidateBody` and
  `ValidateBodyIgnoring` return exactly what they returned in v0.36.0** for
  every input — same error identity, message and issue/warning lists.
  `TestValidateIsUnchanged` runs a corpus of over a thousand bundles (every
  fixture of this package plus a combinatorial sweep), and every component
  of them as a per-entity body, through the current functions and through a
  frozen copy of the v0.36.0 implementation. Their doc comments now say what
  the verdict is and is not; a consumer gains, by moving to `Contain`, every
  entity `Validate`'s all-or-nothing verdict would have withheld for another
  entity's fault, or for a key Home Assistant only strips.

### Notes

- Tables this release keeps by hand because go-ha-catalog v0.3.0 has none,
  each cited to core and each belonging in go-ha-catalog: the
  non-entity platforms (`device_automation`, `tag`), the platforms that
  refuse `entity_category: config`, the four availability-entry keys, and
  the number step minimum. The non-numeric sensor classes are derived from
  the catalog and pinned against core's constant by a test.
- go-ha-catalog's `device_automation` schema carries only `automation_type`,
  so `Validate` and `Inspect` both report `topic`, `type` and `subtype` as
  unknown keys there; a catalog fix, not one this release makes.

## [0.36.0] - 2026-10-06

### Added

The `go-hamqtt` half of openccu-loom ADR 0083: the
[mqtt-smarthome 2.0](https://github.com/mqtt-smarthome/mqtt-smarthome/blob/master/SPEC.md)
topic convention, built once for the six consumers that adopt it. All of it
is opt-in. A consumer that upgrades and changes nothing publishes the same
topics and the same bytes; no existing default, signature or test changed.
How to tell whether a piece applies to you: it does once you construct a
`topic.SmartHome` layout or select `discovery.StatusObjectEncoding`, and not
before.

- **`topic.SmartHome`**, the layout for `<name>/<function>/<item...>`: state
  under `status`, commands under `set` on the same item path, `meta` for the
  descriptor companion, `<name>/status/<scope…>/<uid>/online` as device
  availability, `<name>/connected` as the bridge topic, `info` and
  `maintenance` helpers, and pulses as non-retained status items (the
  per-type datapoint event renders nothing; its type travels in `val`).
  `NewSmartHome` refuses a name spec §3 forbids; `NewSmartHomeMultiLevel`
  accepts a deliberate multi-level base and reports it non-conformant.
  `topic.IsFunction` backs a consumer's reserved-name guard.
- **`topic.SmartHomeLayout`**, the capability the discovery context and the
  publisher read to switch vocabulary. A consumer wrapping the layout keeps
  the switch by forwarding `Connected`, `Info` and `Maintenance`; the
  runtime refuses a layout whose `Connected` and `Bridge` disagree.
- **`discovery.StatusObjectEncoding`**, the third encoding:
  `{{ value_json.val }}`, `{{ value_json.val | lower }}` on `binary_sensor`
  and `switch`, and for options that carry labels the `EnumTemplates` pair
  on the `val` field (`StatusValueField`) — tokens on the wire, labels in
  `options`. Under a `SmartHomeLayout`, availability renders
  `<name>/connected` through `ConnectedTemplate` (available at
  `ConnectedOperational`; `ConnectedAvailability` takes 1 for an entity that
  works without its device) and the device's `online` item through
  `OnlineAvailability`, each entry with the four list keys and never
  `availability_template`.
- **`StatePublisher.PublishStatus` and `PulseStatus`**, with `Observation`,
  `StatusObject`, `StateConfig.ExtensionKey` and `StateConfig.Clock`. The
  gate compares `val` and the extension, never `ts`; `lc` is kept per topic
  and moves only with `val`; `Republish` re-sends the cached object with its
  original `ts`. QoS 0 is the default under this encoding only, and
  `StateFor` does not hand the runtime's QoS to such a plane.
  `PublishValue` routes through `PublishStatus` under it.
- **`Runtime.SetConnected`** and `Runtime.Connected`: under a
  `SmartHomeLayout` the will and `AnnounceOffline` write `0`,
  `AnnounceOnline` republishes the current level, and the level starts at 1
  until the consumer reports its upstream usable. `ErrNotSmartHome` and
  `ErrConnectedLevel` refuse the rest.
- **`set` normalisation** (spec §5.3): `CommandRouter.HandleSet` per route
  and `CommandConfig.NormalizeSet` per router unwrap `{"val": …}`, pass
  other JSON as parameters, drop empty payloads, and log malformed JSON at
  warn with topic and payload. `ParseSet` and `SetValue.Bool`, `Number` and
  `Enum` are the conversions. Retained commands stay dropped as before.
- **`Instance`**: the retained `<name>/info` (`name`, `version`,
  `spec: "2.0"`, `go`, `host`, `pid`, `started`, `maintenance`, plus project
  fields that cannot override those), and spec §7's maintenance —
  `maintenance/set/loglevel` onto a consumer setter (`LevelVarSetter` for a
  `slog.LevelVar`), `maintenance/set/restart` only when the consumer's
  `Supervised` answers true and refused at warn otherwise — on any
  non-retained payload, the empty one included, because spec §7 says "any"
  and a management tool such as hobbyquaker/she may send none — and the
  retained `maintenance/stats` every `DefaultStatsInterval` (`heapUsed`,
  `heapTotal`, `cpu` where the platform reports process CPU time, `uptime`,
  `ts`, and always `rss`: from `/proc` on Linux, elsewhere the Go runtime's
  mapped-and-not-released memory, so the field is there on every platform).
  `StatsInterval` maps an operator's `0` to `StatsOff` rather than to the
  default.
- **`DetectSupervised(envVar) func() bool`**, a shared answer for
  `InstanceConfig.Supervised` with openccu-loom's detection semantics: the
  consumer's own variable (`1`/`true`, `0`/`false`; an explicit false wins),
  else systemd (parent PID 1 with `JOURNAL_STREAM` or `/run/systemd/system`),
  Kubernetes, or `/.dockerenv`. A container without a restart policy is a
  known false positive; the variable set to `0` is the way out.
- **`ErrStatusItemAvailability`**: `AvailabilityPublisher.Device` under a
  `SmartHomeLayout`, and `Self` under the status-object encoding, refuse
  rather than write an online/offline marker the config cannot read; under
  the convention those are status items for `PublishStatus`.

## [0.35.0] - 2026-10-02

### Changed

- **Requires Go 1.27 or newer.** The `go` directive moved from 1.26 to
  1.27, so a consumer building this module needs a Go 1.27 toolchain.
  No exported API changed.
- Requires go-mqtt v1.6.0 and go-ha-catalog v0.3.0 (both on Go 1.27). The
  discovery field table is regenerated from catalog snapshot 2026.9.4; only
  its provenance line changes, no field.

## [0.34.1] - 2026-09-13

### Removed

- **The compiled `hacheck` binary is no longer tracked.** A 3.6 MB
  statically linked, unstripped x86-64 ELF sat at the repository root
  and was therefore part of every `go get` of a module whose charter is
  zero dependencies and a small data artefact — on every platform,
  including the ones that cannot run it. It was committed once, in
  `4b683ac` ("feat(cmd): hadoctor reads a whole capture…"), and nothing
  referenced the committed file: the Makefile has no build target for
  it, CI builds from source, and README's `hacheck < capture.ndjson`
  assumes a binary on `PATH`. `bin/` and the two tool names are now
  ignored, and `make tools` builds both into `bin/`.

  **Untracking it does not shrink the repository's history.** The blob
  stays in every existing clone and in every fetch of the commits that
  contain it; only new checkouts of `main` stop materialising the file.
  Removing it from history would require a rewrite of every commit since
  `4b683ac` and is deliberately not done.

### Documentation

- **How this file talks about consumers**, at the top: a consumer-facing
  note states a capability and a condition the reader can evaluate
  against their own tree, never a present-tense diagnosis of another
  repository's code at a file and line. Two released claims had already
  gone stale under that defect and now carry dated corrections in place
  (v0.34.0's go-zendure2mqtt `Runtime` bullet, v0.33.0's go-unifi2mqtt
  `omitempty` bullet). Released entries are not rewritten.
- **README says how to get the tools** rather than assuming them.

## [0.34.0] - 2026-09-13

### Added

Four guards, one per trap the ADR 0070 fan-out measured across five
consumers. Every one is additive, every one is off unless a consumer
reaches for it, and **no consumer's pinned bytes move**: nothing here
changes what is rendered or what is published.

- **`discovery.CheckAvailability` / `CheckBundleAvailability` /
  `AvailabilityTopics` — say which availability topics you publish, and
  the library refuses the ones you do not.** The zero
  `model.Availability` resolves to `{LevelBridge, LevelDevice}` under
  mode `all`, and `LevelDevice` names a per-device availability topic.
  Two consumers publish no such topic: adopting the default would have
  left **100 entities (go-mtec2mqtt) and 264 (go-daikin2mqtt)
  permanently unavailable**, because under `all` Home Assistant requires
  every listed source to say `online` and a source nobody publishes is
  not neutral. There is nothing on the wire and nothing in any log; both
  caught it only because their migration had a measurement step. A third
  consumer (go-homeconnect2mqtt) is the exact inverse — it publishes
  both topics and the default is the fix there — and a fourth
  (go-unifi2mqtt) needs a per-entity split whose device level is a state
  topic plus a template. So the default cannot be narrowed and a
  required field would break five consumers at once.

  What can be done is make the consumer state it once, in the one form
  that is checkable: the topics it publishes. This generalises
  go-daikin2mqtt's own entity builder, which "refuses anything that is
  not one plain bridge-level source ... so dropping `model.BridgeOnly`
  produces two entries and **fails the render** instead of silently
  publishing a second, never-written topic that would grey out all 264
  entities."

- **`Validate` now refuses an availability entry with an empty topic.**
  The half of the same trap this module can see unaided: a level the
  consumer's `topic.Layout` could not render at all. Home Assistant
  declares `topic` required inside the object, so such an entity waits
  forever on a string that is not one. No correctly rendered fleet
  trips it.

  > **Correction (2026-12-24).** The entity does not wait: the topic has to
  > be a valid subscribe topic, an empty one is not, and Home Assistant
  > refuses the entity's config (core 2026.9.0).

- **`publisher.Generational` and `Runtime.Reset` — a `Runtime`'s memos
  no longer have to outlive the connection they describe.** Everything a
  `Runtime` remembers (`superseded`, `declared`, `announced`) is a
  statement about what a BROKER holds, while the memo is per PROCESS. At
  QoS 0 those differ: `Transport.Publish` returns when the bytes are
  written and flushed to a socket that may then die. go-mtec2mqtt
  shipped the consequence (its PR #54): a round of retractions
  flushed to a dying connection was memoised as done, and the retry
  after the reconnect measured **`retractions re-sent = 0, document
  published = true, configs still retained = 1`** — Home Assistant
  answers that with one WARNING from `mqtt.entity` about a conflicting
  discovery message, no entities, no error.

  Three consumers independently arrived at the same fix, a factory
  rebuilt per `OnConnect` rather than an instance, and that remains the
  recommended shape — it covers a field this type may grow later. What
  is added here is the contract, written on `Runtime` where the
  composition root meets it, and two ways to honour it without a
  factory: a transport that implements `Generational` (one atomic
  counter bumped in the connect hook) has its runtime drop the
  per-connection half of its memory by itself, and `Runtime.Reset` is
  the same thing by hand. Neither forgets a payload: `Republish` and
  `Declared` are unaffected, and the retraction set is re-sent on the
  new connection instead of being skipped.

- **`SweepRequest.SelfClaimed` — the ownership rule that is safe by
  construction**, with `Runtime.Claimed` behind it (every config topic
  this process has published, grow-only, a retraction does not undo it).
  Consumers keyed "is this retained config mine?" on a payload field,
  usually `state_topic` under their own root — but **`button` and
  `climate` payloads carry no `state_topic`**: 24 of 264 configs for
  go-daikin2mqtt (14 climate, 10 button), 20 of 687 for
  go-homeconnect2mqtt, 39 of 9996 for openccu-loom. Where the missing
  field let the rule collapse to a shared namespace prefix, a sibling
  instance's entities were **deleted from a live Home Assistant**,
  proven by driving the sweep and invisible to every test that asked the
  predicate instead. The rule that follows is that when the keyed
  field is absent, what remains must still be instance-specific; having
  published a topic is the one such fact no sibling can forge and no
  payload can be made to carry. Modelled on go-unifi2mqtt's
  `Claims{Published, Announced}`, which replaced its predicate outright
  because two UniFi consoles under one root publish byte-identical
  topics, unique ids, availability topics AND state topics.

  The cost is stated rather than hidden, on the field: a claim list
  cannot clear a config left behind by an EARLIER run of the daemon,
  which from the wire is indistinguishable from a sibling's live entity.
  A consumer that can prove ownership from the topic still states
  `Owns`; one that cannot reports `SweepResult.Unclaimed` and leaves the
  retraction to an operator. Stating both means both must agree, which
  only narrows a pass.

- **`publisher.QoSFromWire` — an operator's `MQTT_QOS: 0` stops becoming
  QoS 1.** `QoS(cfg.MQTT.QoS)` compiles, reads correctly and is wrong
  for exactly one input: 0 is `QoSUnset`, which every constructor
  resolves to QoS 1. go-homeconnect2mqtt recorded it as
  "`MQTT_QOS: 0` becomes QoS 1 on migration", and go-mtec2mqtt noted omitting the field "would have tripled this
  bridge's broker traffic and changed the delivery guarantee of an
  installed base". Both wrote this three-line conversion by hand; it is
  now one call that cannot produce `QoSUnset` at all. The sentinel
  design is unchanged and still correct — `QoSUnset` must be
  distinguishable — and `AvailabilityConfig.QoS` does have a
  construction site here (`resolveQoS` in `NewAvailability`); what
  go-daikin2mqtt found is that its own wiring has none, because it
  builds no `AvailabilityPublisher`.

- **`NewStatePublisher` warns when one state QoS is stated and the other
  is not** (`publisher.state.pulse_qos_unstated`). `StateConfig.PulseQoS`
  is the only field in the package whose default is QoS 0, so a plane
  that states `StateConfig.QoS` and forgets it publishes pulses at a
  level nobody chose — and only when the operator did not choose 0,
  which is why a single-configuration test never sees it.
  go-homeconnect2mqtt noticed it; it is now said at construction. A
  warning and not a refusal: a consumer that publishes no pulses is
  entitled to leave the field alone.

  > **Correction (2026-12-24).** The only such field at this release. Since
  > v0.36.0 `InstanceConfig.QoS`, and `StateConfig.QoS` under
  > `StatusObjectEncoding`, default to QoS 0 as well.

### Consumers

Nothing to do to keep compiling; each item is opt-in.

- go-mtec2mqtt, go-homeconnect2mqtt, go-daikin2mqtt: pin the
  availability statement with `CheckAvailability` (bridge-only for the
  first and third, both levels for the second) — it replaces the
  hand-rolled builder guard.
- go-zendure2mqtt still holds a process-lifetime `publisher.Runtime`
  while publishing bundles, the shape go-mtec2mqtt had: rebuild it
  per connect, call `Reset` in `PublishOnline`, or implement
  `Generational`.

  > **Correction (2026-09-13).** False as published, and it names the
  > function that already does it: go-zendure2mqtt calls
  > `HARuntime.Reset()` in `PublishOnline`, with the choice of `Reset`
  > over a rebuilt runtime reasoned on the spot — `Declared()` is
  > load-bearing for its orphan sweep and a rebuilt runtime starts with
  > that set empty — and the trap measured at 22 of 29 entities not
  > appearing (`TestRetractionsAreReSentAfterAReconnect`). The bullet
  > was written from a snapshot of that repository, which is a claim
  > this module cannot keep true; see *How this file talks about
  > consumers* at the top. Read as capability: a `Runtime` that outlives
  > the connection it describes memoises a QoS 0 retraction as done when
  > only `Write`+`Flush` succeeded — if yours does, `Reset` in the
  > connect hook, a `Generational` transport, or a per-connect rebuild
  > each close it.
- Consumers whose sweep predicate reads a payload field (all but
  openccu-loom, whose predicate takes a `ConfigTopic` and cannot see a
  payload) should weigh `SelfClaimed` against what they need cleared
  from earlier runs.
- Anywhere an operator-configured QoS is converted, use `QoSFromWire`.

## [0.33.0] - 2026-09-13

### Documentation

- **A measured `button` refusal was a consumer defect, not this
  module's — and the class it belongs to is now guarded here.** A
  measurement of `go-unifi2mqtt` reported `discovery.Validate`
  refusing 18 of 315 configs: every `button`, for `state_topic` and
  `optimistic`. Reproduced before deciding. The refusal is real and the
  cause is that bridge's own hand-rolled payload structs —
  `StateTopic string \`json:"state_topic"\`` at
  `internal/hass/discovery.go:160` and
  `Optimistic bool \`json:"optimistic"\`` at `internal/hass/control.go:46`,
  neither with `omitempty`, plus an explicit `StateTopic: ""` at
  `control.go:151`. That bridge does not depend on this module; it ran
  `ValidateBody` over payloads this module never built.

  > **Correction (2026-09-13).** The three file-and-line references
  > describe a tree that no longer exists: go-unifi2mqtt fixed all of it
  > in its PR #23, and reached the conclusion before this entry was
  > written — `state_topic` and `optimistic` now both carry `omitempty`,
  > `optimistic` is a `*bool` so a deliberate `false` survives, and the
  > explicit empty `StateTopic` is gone. The diagnosis was accurate when
  > measured and is kept as the evidence for the guard below; it should
  > never have been phrased in the present tense against another
  > repository's line numbers. See *How this file talks about consumers*
  > at the top. What does not age is the rule the guard pins: a key that
  > serialises a zero value onto a platform that does not declare it
  > makes `Validate` refuse the config (Home Assistant strips the key;
  > corrected 2026-12-24), so every key is `omitempty`
  > or `json:"-"`, and no bare `bool`/`int`/`float64` sits behind an
  > `omitempty`.

  Rendered through this package's own path, the same entity — a `button`
  whose description asks for `optimistic: false` *and* whose entity binds
  a readable datapoint, the worst case for both keys — comes out clean:

      {"availability":[…],"availability_mode":"all",
       "command_topic":"daikin/serial:AC-1/values/RESTART/set",
       "default_entity_id":"button.serial_ac-1_restart",
       "device":{…},"name":"Restart","origin":{"name":"x"},
       "unique_id":"daikin_serial_ac-1_restart"}

  No `state_topic`, no `optimistic`, and `ValidateBody` passes. Both keys
  are gated twice over — `RenderComponent` projects them only where the
  catalog says the platform declares them, and `Component` carries both
  with `omitempty` behind that — which is why removing either gate alone
  still leaves the payload clean and why the new pin asserts on the
  encoded bytes rather than on a struct field.

  **No production behaviour changed and no published byte moves.** What
  is added is the guard for the whole class rather than the two fields:
  a survey of every JSON tag this module can put on the wire turned up
  no field that serialises a zero value onto a platform that does not
  declare the key. The five tags without `omitempty` are all
  `vol.Required` on their enclosing object — `availability[].topic`,
  `origin.name`, and the bundle's `device`/`origin`/`components` — where
  an absent key is the defect and the empty value is the diagnostic.
  Every generated `*Fields` struct already satisfies the rule by
  construction: `script/genfields` writes `omitempty` on every key and a
  pointer for every scalar.

  `TestNoComponentKeySerialisesAZeroValue` now enforces both halves of
  that across `Component`, `DeviceInfo`, `AvailabilityEntry`, `Origin`,
  `Bundle` and all 31 `FieldsIndex` structs: every key `omitempty` or
  `json:"-"`, and no bare `bool`/`int`/`float64` behind an `omitempty`
  — because that second shape is the opposite defect, a deliberate
  `false` or `0` that can never be published. The `Component` doc
  comment states the two rules and why "add `omitempty` everywhere" is
  not one of them, pointing at `UnitOfMeasure` (an empty unit is a no-op
  Home Assistant pops during schema validation) and `NameNull` (an
  explicit null reads differently from an absent key) as the two places
  this model already distinguishes "unset" from "deliberately zero".

- **What availability can express, pinned.** The same measurement
  reported a two-level, list-form, `availability_mode: all` availability
  whose split is *per entity* — 128 configs gated on the bridge alone,
  187 on the bridge and the object — and whose second level is the
  object's own state topic read through a `value_template` rather than a
  dedicated availability topic. Both halves are expressible today and
  now have tests saying so, so a design step has measured ground:

  - Availability is per-component vocabulary, not per-device. It lives
    on `model.Description`, which every entity carries, and
    `Context.Availability` resolves it entity by entity, so
    `model.BridgeOnly()` beside the zero `model.Availability` renders a
    one-entry list and a two-entry list in the same bundle. No second
    bundle and no escape hatch.
  - `value_template` is on `AvailabilityEntry` and reaches the wire.
    `StdContext` already emits one for `model.LevelSelf`.
  - `StdContext`'s own spelling of that second level is a dedicated
    availability topic with `online`/`offline` payloads, and for
    `LevelSelf` a template reading the envelope. A consumer whose
    entries must be spelled some other way — its object's state topic,
    its own words for online — overrides `Context.Availability`, which
    is an interface method for exactly that reason. Nothing needs to be
    added to the model.

## [0.32.0] - 2026-09-13

### Fixed

- **A `unique_id` shared by two platforms is no longer refused.**
  `Validate` keyed its duplicate check on the `unique_id` alone. Home
  Assistant does not: its entity registry indexes on a three-part key,
  `(domain, platform, unique_id)` — the entity component, the
  integration, and the id. The index in `entity_registry.py`, its lookup
  and create functions, its index of deleted entities, the guard on
  changing a unique id and the duplicate check in `entity_platform.py`
  all use that triple, and the developer documentation of the entity
  registry describes the same key.

  Every component in a bundle comes from the one `mqtt` integration, so
  a bundle can only vary the other two. A `sensor` and a `number`
  carrying the same `unique_id` are two distinct registry keys and both
  register. Refusing the pair made this validator stricter than the
  platform it models.

  Nothing in the MQTT integration narrows it further for the
  device-bundle form, which is the newer path and the one that could
  have: `components/mqtt/discovery.py` never mentions `unique_id`;
  `DEVICE_DISCOVERY_SCHEMA`'s validation over `cmps` is `check_unique_id`,
  a presence requirement and nothing more; and the conflict between two
  discovery messages is keyed on
  `(component, discovery_id)` and the discovery topic. The bundled path
  fans `cmps` out into per-component configs that then travel the
  identical per-entity machinery.

  The measured cost of the old rule: one consumer publishes nine
  `unique_id`s under two platforms each — five `number`+`sensor`, three
  `binary_sensor`+`switch`, one `select`+`sensor` — and has done so in
  the per-entity form, in production, for years. Its bundle came back
  with nine blocking issues, `ErrInvalidBundle`, and a runtime that
  validates before publishing would have withheld the whole device: all
  100 entities, not the nine.

  **Two components sharing a platform *and* a `unique_id` are still
  refused blockingly**, because that pair really does collide on the
  registry's own terms. The issue text now names the platform.

### Documentation

- **`Render` and `Validate` disagree on purpose, and now say so.**
  `Render` refuses one thing — two entities with the same
  `model.Entity.Key`, which the components map would otherwise swallow —
  and that is a losslessness guard on the document, not a judgement
  about what Home Assistant accepts. It will build a bundle `Validate`
  then refuses. Folding the check into `Render` was considered and
  rejected: validation is fail-closed, so an invalid bundle publishes
  nothing at all, and making that automatic would cost a device every
  entity over one bad component without the consumer ever asking. The
  choice of what to do with a finding stays with the caller.

- **`Component.UnitOfMeasure` cannot express `"unit_of_measurement": ""`,
  and should not.** A measured consumer publishes the empty string on
  five sensors, reachable today only through `Description.Extra`, which
  raised the question of a `*string` or a sentinel. The answer is no:
  unlike `NameNull`, a blank unit is not a distinction MQTT discovery
  can carry. The validator in `components/mqtt/sensor.py` that wraps
  both the YAML and the discovery schema removes a unit of nothing but
  whitespace before the entity is constructed, so publishing it is exactly equivalent to omitting the key. `Extra`
  remains the right route where byte-equality with an already-published
  payload is the goal; the model stays clean. Recorded on the field.

## [0.31.0] - 2026-09-13

### Changed

- **`go.mod` requires `go-mqtt` v1.5.1.** v0.30.0 had to leave this
  open: the fix was on an unmerged pull request, so the release could
  only document the boundary rather than close it. Until now a consumer
  whose own client carried a broad subscription matching a command topic
  could still see a handler run twice per published message — through
  go-mqtt v1.5.0 an identifier-less delivery was matched by topic
  against stamped subscriptions as well, so that subscription's copies
  reached every stamped route.

  v1.5.1 fails closed instead, per MQTT 5.0 §3.3.4: a copy carrying no
  identifier was forwarded for no stamped subscription, so it reaches
  none. The guidance on `CommandRouter` stands unchanged — a consumer
  should still keep a broad subscription off its own command tree, which
  is the subscription-side twin of `CheckDisjoint` — but it is no longer
  the only thing between that mistake and a doubled physical action.

## [0.30.0] - 2026-09-13

Corrections to v0.27.0–v0.29.0. Every item below was measured against the shipped code, and the two that reach a consumer's broker are
the first two.

### Fixed

- **A removed entity kept its old per-entity config forever** when the
  consumer's fleet is on the node-id-less legacy form — which is
  go-zendure2mqtt's wiring, the fleet that form was added for in
  v0.27.0.

  Home Assistant deletes a component from a device document when the
  component's entry carries a platform and nothing else, so
  `discovery.Bundle.Remove` writes exactly that — and a tombstone
  therefore has no `unique_id`. `publisher.LegacyTopicByUniqueID` has
  nothing to key on without one and returned no topic at all, so the
  retained config of the entity being deleted was never retracted. The
  deleted entity goes on being discovered from it: a permanently
  unavailable phantom that returns on every MQTT-integration restart.
  `Runtime.Sweep` cannot reach it either, because the node-id-less form
  parses with an empty `NodeID` and a node-id-scoped `Owns` declines it
  by design. The doc comment on `SupersededTopics` claimed tombstones
  were covered; they were covered for two of the three forms.

  The identity cannot go back into the payload — that would un-remove
  the entity — so it is remembered beside it.
  **`discovery.Bundle.Tombstones`** holds what a removed component was,
  and **`discovery.Bundle.RemoveComponents`** is the call to use when
  the component has left the catalogue and the document being published
  never held it, which is the ordinary case. `Bundle.Remove` fills it
  too, from the entry it overwrites.

  **A consumer that wires `LegacyTopicByUniqueID` and calls `Remove`
  should switch to `RemoveComponents`.** For go-zendure2mqtt the defect
  is latent today — it wires the form and removes nothing yet — and goes
  live the first time an entry leaves its catalogue.

- **A command delivered while the routes were still being subscribed was
  dropped.** The router drops a copy that arrived for a route a more
  specific one outranks, judged against the registered route set — which
  is not the set the broker holds until the last SUBSCRIBE is
  acknowledged. With the general shape registered first, the only
  subscription that existed inside that window was the one whose copies
  get dropped: measured as `generic ran 0, specific ran 0`, one command
  lost, one `Debug` line. That window is the ordinary state of the wire
  during `Start` and during a sequential resubscribe replay, so a button
  pressed in the second after a reconnect did nothing.

  Routes are now subscribed most specific first. That closes the window
  without per-connection liveness bookkeeping, and closes it in the
  direction that cannot double: a copy can only arrive for an outranked
  route once the route that outranks it is already subscribed on the
  same connection. It rests on a transport that replays subscriptions of
  its own replaying them in registration order, which go-mqtt does.

- **A sweep whose context ended discarded everything the window saw.**
  The snapshot reports the caller's context ending as an error even
  after a full window, and the pass mapped any error to a zero
  `SweepResult` — so for a `ReportOnly` pass, whose only output is the
  result, a boot context expiring on the window boundary lost the lot.
  The result now comes back alongside the error.

- **The subscription-identifier counter no longer runs past its
  ceiling.** It reported the range error correctly and kept counting,
  which is harmless until 2³² allocations wrap it back to values that
  pass the range check again. Unreachable in practice; impossible to
  notice if it ever were reached.

### Added

- **`publisher.SweepResult.Unclaimed`** — the owned topics this process
  does not claim, which is what a retracting pass would clear.

  `ReportOnly` could not report: the pass computed exactly this list,
  logged its length at `Debug` and threw it away. The only list it
  handed back was `Owned`, which includes the configs the consumer is
  publishing right now — and `Retract(res.Owned...)` is the composition
  that cleared 29 live configs in a sibling repo. `Owned`'s doc now says
  what it is and what it is not, and drops the claim that a retracting
  pass's `Owned` minus `Retracted` is the claim set: a failed retraction
  warns and the pass continues, so the difference also holds whatever
  the broker refused.

- **`gomqtt.TransportV311` and `gomqtt.SplitV311`** — an adapter for a
  client pinned to `mqtt.ProtocolV311` that claims neither MQTT 5.0
  capability.

  `gomqtt.Transport` implements `AttributingSubscriber` whatever the
  wrapped client is talking, because a Go type cannot carry a value's
  protocol version — so an overlapping route pair was accepted at
  `Handle` on both dialects and a v3.1.1 link was caught only at
  `Start`, as `ErrAttributionUnavailable`. That is correct and it is
  visible, but it is a boot failure where a composition-root error was
  available: a v3.1.1 link has no property block to carry a Subscription
  Identifier, and that is known before the first SUBSCRIBE. A router
  over the new adapter refuses the pair at registration with
  `ErrAmbiguousRoutes`. The README described the refusal that did not
  happen; it now says which constructor reports where.

- **`publisher.Runtime.LegacyForms`**, and a `publisher.legacy_forms`
  line logged once per runtime built. `Config.LegacyEntityTopics`
  replaces the default rather than extending it, so stating one form
  silently stops retracting the other — and nothing anywhere said which
  forms were active. For a fleet spanning releases that line is the
  cheapest evidence there is.

### Changed

- Doc comments corrected where they described behaviour the code does
  not have: `SupersededTopics` on tombstones, `SweepResult.Owned` on
  what the list is for, `ValidateFilter` on a SUBACK failure being
  "deliberately dropped by the transport interface" (the shipped adapter
  surfaces it — go-mqtt returns a `*ReasonError`, and only the granted
  QoS is dropped), and `payload.ParamInt32` on truncation: an
  out-of-**range** integer is an error, while a **fractional** `float64`
  — Home Assistant sends `2.7` for a stepped field — is truncated toward
  zero. Both are now stated, and the fraction is pinned by a test.

### Upgrading

- **Re-read a `SweepRequest.Owns` that does not look at `NodeID`.**
  v0.29.0 widened `ParseConfigTopic` to the three-segment node-id-less
  form, and a widened parser widens what a predicate is asked about: one
  deciding on the platform or the object id alone now judges a class of
  topics it was never shown, and it is a populated class — Tasmota
  publishes exactly that shape into a shared discovery tree. A predicate
  that scopes on the node id is unaffected, because that form parses
  with an empty one and such a predicate declines it. The hazard arrived
  in v0.29.0, whose entry documented the widening without saying what to
  re-check.

- A consumer whose own client carries a broad subscription that also
  matches a command topic wants **go-mqtt v1.5.1 or later**. Through
  v1.5.0 an identifier-less delivery was matched by topic against
  stamped subscriptions too, so that subscription's copies reached every
  stamped route and ran its handler twice per published message. v1.5.1
  fails closed, per MQTT 5.0 §3.3.4. **Closed in v0.31.0**, whose
  `go.mod` requires v1.5.1. Nothing here relied on the permissive
  matching, which is pinned by a test.

## [0.29.0] - 2026-09-12

The inbound half of the payload package: the coercions every consumer
needs to read a service call Home Assistant sent.

### Added

- **`payload.ParamBool`, `ParamFloat64`, `ParamInt32`, `ParamString`**,
  with `ErrMissingParam` and `ErrInvalidParam` — decoders for the body
  of an inbound service call, as JSON already unmarshalled into a
  `map[string]any`.

  They belong here because every consumer needs the same coercions for
  the same reason: Home Assistant's templating decides what type
  reaches the wire and the caller cannot control it. A plain
  `{{ value }}` template sends the string `"42"` where the author meant
  a number, `payload_on` sends whatever the platform's default spelling
  is, and a hand-written automation sends a JSON bool. A consumer that
  accepted only the declared Go type would reject a command Home
  Assistant considers well formed, and the operator would see a control
  that does nothing.

  Three decisions are carried over from the reference implementation
  with their reasons, because each is a boundary where the generous
  answer is the wrong one:
  - A numeric string goes through `strconv.ParseFloat`/`ParseInt`
    rather than a scanning helper, so `"42xyz"` is an error. Reading it
    as 42 would turn a typo in an automation into a command nobody
    wrote.
  - An out-of-range integer is an error, not a truncation. Truncation
    would surprise a caller supplying a 64-bit index, and the surprise
    would arrive as a write to the wrong thing rather than as a
    rejected command.
  - `ParamBool`'s spelling list is exact rather than case-insensitive
    and excludes `"yes"`/`"no"`. The set of spellings Home Assistant
    emits is knowable; a consumer's own coercion of *device* values
    against a parameter descriptor is a different boundary with a
    different set, and the two are deliberately not converged.

  Nothing here touches a published string — these are the read side,
  which is why the reference consumer's golden payload pins correctly
  say nothing about them. ADR 0070's move-up measurement names this as
  the first non-trivial piece of the consumer's `payload` package that
  is genuinely daemon-agnostic: 137 lines the consumer deletes and
  imports back.

## [0.28.0] - 2026-09-12

Overlapping command routes are registerable again — on a transport that
can prove a delivery belongs to one subscription, and only there. v0.27.0
refused every overlap, which was the right fix and a real cost: a
consumer wanting a special case for one parameter name could not state
it, and the measured consumer's own workaround for that collision is a
hand-maintained list of reserved segments inside its general handler.
MQTT 5.0 Subscription Identifiers are the missing information, and
go-mqtt v1.5.0 — cut for this — is the first release that lets a caller
set one.

The MQTT 3.1.1 refusal stands, unchanged and deliberately. That dialect
has no property block, so there is nothing to carry an identifier; a
router that accepted overlaps and then quietly double-ran handlers there
would be strictly worse than the refusal, because the refusal is visible
at the composition root and the doubled write is visible nowhere.

### Added

- **`publisher.AttributingSubscriber`** — the optional `Transport`
  capability that subscribes with a Subscription Identifier
  (§3.8.2.1.2), so the broker stamps every message it forwards for that
  subscription and the client delivers it to that subscription's handler
  alone. `SubscribeAttributed(ctx, filter, qos, id, handler) error`, the
  same optional-interface shape as `NoLocalSubscriber`.

  What it buys: `ccu/+/+/set` together with `ccu/+/PRESS_SHORT/set` is
  accepted, and the more specific route wins the topics it claims. That
  exact pair ran one message's handler twice against Mosquitto 2.1.2 on
  both dialects — a toggle toggling twice, a relay pulse firing twice,
  with nothing in any log — because two fan-outs compose: the broker
  sends one copy per matching subscription (§3.3.4) and a client that
  re-matches each copy against its whole filter list then runs every
  matching handler per copy. Each copy is now attributable, so the
  router drops the copies that arrived for a route a more specific one
  outranks. **Exactly one handler still runs per published message**,
  which is the invariant the type has always promised.

  **A claimed capability is not a demonstrated one**, and the router
  treats the two differently. Implementing the interface is permission
  to *accept* an overlap; `Start` is where it is *proved*. Every route
  goes out through `SubscribeAttributed`, and a transport that cannot
  honour the identifier must return an error — which fails `Start` with
  `ErrAttributionUnavailable` rather than retrying without it. That is
  the case to think hardest about: a v5-capable adapter that turns out
  to be talking MQTT 3.1.1. The shipped adapter behaves that way
  because go-mqtt does, refusing `WithSubscriptionID` on a v3.1.1 link
  instead of dropping it, and surfacing a broker's "Subscription
  Identifiers not supported" as a SUBACK failure. One residual hazard
  cannot be closed from here and is documented on the interface: a
  transport that implements it, returns `nil`, and does not actually
  stamp reproduces the multiplication.

- **`publisher.ErrAttributionUnavailable`** — the sentinel for both
  halves of that story. `Handle` wraps it alongside `ErrAmbiguousRoutes`
  when the transport offers no attribution at all (a composition
  mistake, and the v0.27.0 answer with a reason attached), and `Start`
  returns it when a transport that offered attribution could not
  deliver it.

- **`publisher.MaxSubscriptionID`** (268435455),
  **`CommandRouter.Attributed()`** and
  **`CommandRouter.SubscriptionID(filter)`**.

  Identifiers are **the router's to assign**, never the consumer's, and
  the allocation rule is process-wide rather than per router: a counter
  starting at 1, shared by every router in the binary. Per-router
  numbering is the obvious choice and it is wrong — the identifier space
  belongs to the MQTT session, so two routers over one client (two
  consumers of this library in one process, or a config reload building
  a second router) would both number from 1 and each would then receive
  the other's commands. Exhaustion is an error, not a wrap. The
  accessors exist for the one caveat that rule cannot cover: a consumer
  stamping subscriptions of its own on the same client must stay out of
  the way, which means allocating downward from `MaxSubscriptionID` and
  being able to check its work. `Attributed()` is the boot-log and
  conformance answer to "is this router relying on attribution", which
  is the difference between a `Start` that can fail on dialect grounds
  and one that cannot.

- **`gomqtt.Transport` implements `publisher.AttributingSubscriber`**,
  compile-asserted, passing `mqtt.WithSubscriptionID` together with
  `mqtt.WithNoLocal` — both, because an identifier is v5-only, so a call
  that reaches there is on a link where No Local is available too, and
  the router calls the attributed form *instead of* `SubscribeNoLocal`
  rather than as well as it. Dropping it would silently reopen the echo
  class that option exists to close.

### Changed

- **`Handle` accepts an overlap only when one filter is strictly more
  specific than the other.** `ccu/+/+/set` against
  `ccu/+/PRESS_SHORT/set` qualifies; `a/+/c` against `a/b/+` does not —
  one literal each, in different levels, and no principled winner for
  `a/b/c` — and stays refused with `ErrAmbiguousRoutes` on every
  transport. Attribution says which subscription a copy arrived for; it
  does not say which of two equally-strong claims a consumer meant.

  The ordering is a **dominance test over per-level ranks** (`#` and
  everything after it loosest, then `+`, then a literal, then past the
  last level of a filter that does not end in `#`), not a score: a score
  has to price a literal in one level against a literal in another and
  there is no defensible exchange rate. Dominance is transitive, so the
  routes matching one topic form a chain with one maximum.

  It is deliberately **not** the specificity machinery v0.27.0 deleted.
  That one picked a winner per delivered *copy* and then ran the
  winner's handler for each copy, which is how one command ran its
  handler N times; this one answers "which route owns this topic", once
  per topic, while the *copy* is decided by comparing that winner
  against the subscription the copy actually arrived for. It also fixes
  an inversion the deleted version shipped, now a regression test: `a/b` lost to `a/b/#`, so an
  exactly-registered route never fired.

- **Accepting one overlap makes every route carry an identifier**,
  including routes that overlap nothing. An unstamped copy carries no
  identifier, so the client falls back to re-matching it against every
  filter it holds — which hands it to the stamped overlapping routes as
  well and restores the multiplication the identifiers were taken out
  for. All-or-nothing per router, and a router that accepted no overlap
  stamps nothing at all: a consumer with disjoint routes is on exactly
  v0.27.0's wire, which also keeps a broker that answers an identifier
  with a SUBACK failure from turning a working `Start` into a failing
  one.

- **`Route` and `Claims` report the route that would actually run** —
  the most specific match, which with disjoint routes is the only match
  and therefore unchanged. Identifiers are replayed with their filters
  on `Resubscribe`, because a broker holds one as part of the
  subscription and forgets it with the session.

- **`go-mqtt` moves to v1.5.0**, which is where `WithSubscriptionID`
  lives.

## [0.27.0] - 2026-09-12

Three gaps a measurement of the first bridge (ADR 0070) found, all of the
same kind: the library silently imposed openccu-loom's shape on a
consumer that is not openccu-loom. None of the three is a design
conflict with loom — loom remains the tiebreaker where there is one —
and none was visible from the code that contained it. Two were
measured on `go-zendure2mqtt` before any of its code moved
(`docs/adr0070-pilot-measurement.md`, 2026-09-12) and both were
blockers for the pilot; the third was measured by openccu-loom PR #797
trying to use v0.26.0's newest feature and giving up.

### Added

- **`publisher.QoS`** — a configured quality-of-service level, as
  distinct from the byte on the wire, so that **QoS 0 can be stated**.
  All four runtime types read a zero `QoS byte` as *unset* and coerced
  it to 1, which made "unset" and "deliberately QoS 0" one statement.
  The measured consumer publishes and subscribes at **QoS 0
  everywhere** (`discovery.go:78`, `coordinator.go:88,128,138,171,269`)
  and the measurement recorded "cannot be preserved" against the
  column: adopting the runtime would have changed the delivery
  guarantees of a whole installed base on the wire, inside a migration
  step whose purpose was de-duplication, with a broker capture as the
  only evidence.

  `QoSUnset` is the zero value and every existing default is
  unchanged. `QoSAtLeastOnce` and `QoSExactlyOnce` **are** the wire's
  1 and 2, so a v0.26.0 struct literal keeps its meaning;
  `QoSAtMostOnce` sits outside the wire range because 0 was already
  taken by "unset", and resolves to wire 0. An unrecognised value is a
  panic at construction — the third state the old `byte` had no answer
  for — because it is a composition-root mistake and this package no
  longer quietly decides what a consumer meant.

  **Availability keeps QoS 1 as a default and not a floor**, and the
  reasoning is in `AvailabilityConfig.QoS` rather than only here. It
  has the strongest case for a floor in the package: openccu-loom's own
  PR evidence is two availability topics in one daemon with different
  guarantees, and an availability marker lost at QoS 0 leaves an entity
  wrongly available until the next flip, which for a crash is never.
  Three things still point the other way — a floor would be this
  package deciding what a consumer meant, which is the silent
  imposition the type exists to remove; it would make one of the four
  types disagree with the rest, and three answers to one question is a
  defect this package has already fixed once; and the defect the
  evidence records is two topics *differing by accident*, which one
  stated level per publisher makes unreachable. `NewAvailability`
  therefore logs a warning naming the consequence when a consumer
  states QoS 0 there: honoured, and said out loud.

- **`publisher.LegacyTopicFunc`**, `LegacyEntity`,
  `LegacyTopicWithNodeID`, `LegacyTopicByUniqueID`,
  `LegacyTopicByObjectID` and **`Config.LegacyEntityTopics`** — a
  consumer can state which per-entity discovery topic form its
  installed fleet is on.

  `SupersededTopics` rendered exactly one shape,
  `<prefix>/<platform>/<node_id>/<object_id>/config`, so
  `PublishBundle` retracted **nothing at all** for a fleet on the
  four-segment form Home Assistant equally permits. The measured
  consumer's 29 configs are at
  `<prefix>/<platform>/<unique_id>/config`, with no node-id level. The
  consequence is the one measured live on Home Assistant 2026.9 on
  2026-09-10/11: a bundle published while a per-entity config for the
  same `unique_id` is still retained is **refused**, symmetrically,
  with one WARNING from `mqtt.entity` about a conflicting discovery
  message and nothing else. The entities would simply
  not appear. The measurement called it "the single highest-risk step
  in the whole migration and the one most likely to be missed, because
  everything *looks* right: the bundle publishes, the log is clean,
  and the entities keep their old configs."

  The library cannot guess the form — too narrow misses the
  retractions, too wide retracts a topic belonging to another writer in
  a shared discovery tree — so the consumer states it and a consumer
  that states nothing gets v0.26.0 exactly. Several forms are unioned
  and de-duplicated, for a fleet that spans releases; a component with
  nothing to key on contributes no topic rather than one with a blank
  segment.

- **`SweepRequest.ReportOnly`** and **`SweepResult.Owned`** — the
  sweep can report without acting.

  v0.26.0's `SweepRequest.Inspect` let a consumer judge an orphan on
  its retained payload, but `Inspect` fires only for topics `Owns`
  accepted and every owned-and-unclaimed topic in that same pass was
  retracted: there was no way to look without clearing. openccu-loom
  PR #797 tried and gave up. Its one-off scrub must run *before* the
  first snapshot — the retraction is what makes Home Assistant forget a
  stale `unique_id`, and the snapshot that follows re-announces under
  the corrected one — and at that moment the claim set is empty, so an
  `Owns` wide enough for `Inspect` to see anything makes the pass
  delete the entire retained discovery fleet, which is the hazard
  `Runtime.Sweep`'s own doc comment warns about. Running it afterwards
  finds nothing, because the retained payload is by then already the
  corrected one. So that consumer kept a second hand-rolled broker
  snapshot beside the library's, purely because the library could not
  be asked to report without acting.

  `ReportOnly` returns before the retraction loop rather than
  branching inside it, so "not one message goes out" is a property of
  the control flow and not of five conditions staying in agreement. It
  is the pass that is **safe before the first publish**, which the
  retracting one explicitly is not, and the one mode in which a
  deliberately wide `Owns` costs nothing. `SweepResult.Owned` carries
  the topics the pass judged, in arrival order, on **both** kinds of
  pass: a caller doing its own judging needs the list and not only its
  size, and on a retracting pass Owned minus Retracted is what this
  process still claims.

### Changed

- **BREAKING (types, not values): five config fields change from
  `byte` to `publisher.QoS`** — `Config.QoS`, `StateConfig.QoS`,
  `StateConfig.PulseQoS`, `AvailabilityConfig.QoS` and
  `CommandConfig.QoS`.

  Migration: a struct literal with an untyped constant —
  `Config{QoS: 1}`, `StateConfig{PulseQoS: 0}` — compiles and means
  exactly what it meant before, because `QoSAtLeastOnce` and
  `QoSExactlyOnce` are the wire values. Only code that assigns a
  `byte`-typed *variable* or expression into one of these fields
  breaks, and the fix is one conversion or the named constant:
  `QoS: publisher.QoS(cfgFromFile.QoS)` or, better,
  `QoS: publisher.QoSAtMostOnce`. `Will.QoS` stays a `byte` — it is
  the one place a QoS crosses back out to the consumer's own MQTT
  client, and a client takes a byte.

  A consumer that wants QoS 0 must now say `QoSAtMostOnce`; the
  literal `0` still means "unset", which is still QoS 1 (and still
  QoS 0 for `PulseQoS`, whose default it already was).

- **`SupersededTopics` takes a variadic `...LegacyTopicFunc`.**
  Source-compatible: every existing call site keeps compiling and
  keeps returning the five-segment form.

### Fixed

- **`ParseConfigTopic` rejected the node-id-less per-entity form its
  own doc comment described as handled.** `<prefix>/<platform>/
  <object_id>/config` — three segments, which Home Assistant permits —
  returned `ok=false`, so such a config was invisible to the sweep and
  retained forever: the same defect the device-document form had
  before v0.26.0, and the same class as the four-segment case the
  pilot measurement hit. It now parses, with an empty
  `ConfigTopic.NodeID`, because the topic carries no node id and
  inventing one would be a guess an ownership predicate would then
  trust — so a node-id-scoped `Owns` still declines it, and a consumer
  that knows its own fleet can claim it. `Platform != "" && NodeID ==
  ""` is exactly that form. The doc comment is true again.

## [0.26.0] - 2026-09-12

The rest of the runtime layer ADR 0070 scoped — state publishing,
command routing and entity availability — plus the escape hatches the
twelve migrated discovery planes still had to work *around* the model
instead of *through* it.

The three runtime planes were written against the first full consumer's
measured behaviour. A double-dispatch defect was reproduced against a
real Mosquitto before the release, and five doc-comment claims and five
tests were proved wrong; `### Fixed` below lists them.

### Added

- **`publisher.StatePublisher`** — the entity *state* plane, as
  distinct from the retained discovery configs v0.25.0 carries. A
  dedup gate keyed on the topic with the full payload bytes, an
  eviction index (a removed device takes its channel list with it, so
  the index is the only way its retained topics can still be found),
  non-retained QoS-0 pulses (a retained pulse re-fires on every
  reconnect), and the reference implementation's latency probe with
  both of its negative controls — QoS 0 untimed because it measures
  this process's own buffer, failures untimed because they measure the
  failure.

  Two measured defects of the reference are fixed by construction: a
  nil value has no raw rendering rather than becoming an empty
  retained payload, which is MQTT's retraction; and floats render
  through the shortest round-tripping form rather than `%f`-and-trim,
  which capped at six decimals and sent `0.0000001` as `0`.

  `ComponentStateTopic` and `StateTopicFor` exist because
  `topic.Layout.State` is **not** the config's `state_topic` on 10 of
  32 platforms — `climate`, `water_heater`, `camera`, `button` and six
  more render no `state_topic` at all, while the layout happily returns
  one. A consumer deriving the publish topic from the layout writes
  into a topic no config references, and the entity stays "unknown"
  forever with nothing logged.

- **`publisher.CommandRouter`** — the command plane: registration,
  subscription, dispatch, resubscribe, lifecycle, and the
  state-versus-command disjointness guard the reference implementation
  learned the hard way (it mirrored a program's state onto that
  program's own trigger topic, and the echo ran the program on every
  boot, every republish and once per freshly discovered program, with
  nothing in the logs saying so).

  Handlers run on router workers, never on the transport's read loop.
  A command is by definition a write outside the process, and a handler
  that answers by publishing would wait for an ack only the goroutine
  it occupies could deliver — a self-deadlock on the first command, not
  a slow path. The three costs are documented on `CommandHandler`.

- **`publisher.AvailabilityPublisher`** — the publishing side of the
  three availability levels whose declaring side already shipped.
  `LevelBridge` was already covered by the birth/LWT policy; this adds
  the device reachability topic, without which an entity never greys
  out in Home Assistant when its device goes off-bus, and the
  `LevelSelf` payload — which agrees with the declaring side's
  `value` key, its bare boolean under `RawEncoding` and its
  `true`/`false` tokens, rather than with the reference
  implementation's own spelling.

- **`discovery.DeviceSlot`**, **`publisher.ParentSlot`** and
  `AvailabilityPublisher.Parent`/`ParentTopic`/`Bridge` — one
  derivation per availability coordinate, shared by the side that
  declares the topic and the side that writes to it. Two copies of a
  coordinate derivation is exactly how the two sides drift apart, and
  an entity whose availability topic nobody publishes to is one Home
  Assistant greys out forever.

- **`Config.Layout`** — makes `Config.StatusTopic` checkable instead
  of free-form. It is the one string every entity's availability list
  references, and under the default `availability_mode: "all"` a
  single typo greys out the whole fleet with nothing on the wire
  naming the cause. With a layout set, an empty status topic is
  derived from it and a disagreement is refused at the composition
  root.

- **`SweepRequest.Inspect`** — the sweep is the *last* moment an
  orphan's other topics can be found. A config removed while the
  consumer was down is remembered by nobody, and the config body is
  the only place that still names its availability and state topics.
  Discarding it left a retained `online` standing forever, so Home
  Assistant kept a device that no longer exists permanently available,
  showing its last value.

  > **Correction (2026-12-24).** Home Assistant reads only the availability
  > topics its configs name, so an orphaned marker has no effect until a
  > config names its topic again; that entity then starts out available,
  > whether or not the device is there.

- **`model.Description.NameNull`** — `name: null` as a statement
  distinct from "no name". An empty `Localized` means *no opinion* and
  the pipeline drops the key, which makes Home Assistant derive a name
  from the platform; `name: null` tells it to use the device name
  alone. Three planes set it after rendering.

- **`model.Description.CommandTemplate`** — projected onto the 16 of
  32 platforms whose schema declares it, read out of `go-ha-catalog`
  rather than assumed.

- **`topic.PulseLayout`**, `PulseKind`, `PulseTopic` and
  `Default.Pulse` — the four event/impulse topic kinds a consumer
  publishing pulses needs. Deliberately an **optional capability
  interface rather than a fifth `Layout` method**: this module states
  capability interfaces as its extension mechanism, a method would
  break all six layouts including the ones with nothing to return,
  and an embedded default would be worse than a compile error — a
  pulse topic derived from the state topic is plausible, deterministic,
  and subscribed to by nobody. `PulseTopic` returns `""` for a
  declining layout and invents nothing.

- **`discovery.PresetModeTemplates`** / `EnumTemplates` — the
  `preset_mode` Jinja round-trip pair from a `model.Enum`, whose
  reverse lookup a command template used to re-implement by hand. The
  emitted bytes were verified against the first consumer's pinned
  `climate/thermostat` payload, not by eye.

- **`discovery.RenderFrame`** — a merge-*under* render for a consumer
  that receives a finished component from outside the model. The given
  component always wins; only a key at its Go zero value is taken from
  the frame, the mirror image of `Description.Extra`. It replaces six
  hand-written `if comp.X == ""` lines and the standing risk of
  forgetting one.

- **A conformance suite** over all four planes against one in-memory
  broker, pinning the cross-cutting invariants no single plane can
  check alone: that a config's advertised `state_topic` is the topic
  the state plane writes to, that its `command_topic` is the one the
  command plane subscribes to, that a reconnect restores all four
  planes consistently, and that a removal leaves no retained ghost in
  any tree. **Both gaps it found are fixed in this release**, and both
  were invisible to the planes individually.

- **`hacheck` and `hadoctor` reach the runtime layer**: a `unique_id`
  retained in both discovery forms (which Home Assistant refuses with
  only a `WARNING`, while both payloads validate and both publishes
  report success), a command topic something in the same capture also
  publishes to, an availability topic inside the discovery tree, and
  an advisory pass for retained availability payloads no config
  references.

### Fixed

- **One command ran the handler twice.** Reproduced against Mosquitto
  2.1.2 on both MQTT 3.1.1 and 5.0. The router resolved overlapping
  filters per *delivered copy* rather than per message, and two
  multiplications composed: a broker sends one copy per matching
  subscription, and the client then re-matches each copy against its
  whole local filter list. A `toggle` toggled twice and a relay pulse
  fired twice, with nothing logged.

  Overlapping filters are now **refused at registration**
  (`ErrAmbiguousRoutes`). Specificity cannot fix this in principle: a
  winner is chosen per copy, and no information in the router
  distinguishes N copies of one message from N genuine publishes.
  MQTT 5 Subscription Identifiers would correlate them but are v5-only
  and cannot be set through the client's current API, so a design
  resting on them is silently wrong on a v3.1.1 link. The cost is that
  command shapes must be pairwise disjoint and the discrimination
  moves into the handler — a cost the old scheme only appeared to
  spare, since it double-ran. The specificity machinery is removed
  rather than left unreachable.

- **The availability gate deleted its own index on a failed publish.**
  `last` is simultaneously the dedup gate, the topic list, the
  republish worklist and the sweep's ownership set — so a refused
  `offline` during a broker outage left a retained `online` that
  nothing could find or retract. All three gates now keep the last
  payload the broker accepted and merely decline to record a refused
  one, which is what lets the retry through.

- **A failed `Start` left a live, ungated subscription.** The rollback
  was best-effort and its failure path left the dispatch gate open, so
  commands executed against half-initialised dependencies while the
  consumer saw `Start` fail. A rollback that leaves anything behind now
  closes the router permanently and names every still-live filter.

- **A command could be dropped between the stop check and the
  enqueue.** Confirmed at 1–12 losses per 20,000 deliveries once both
  goroutines were released from one barrier.

- **An abandoned router leaked its worker goroutines** (ten discarded
  routers took a process from 2 to 82). The pool starts in `Start` now.

- **`$share/` filters registered cleanly and never fired.** A
  differential enumeration against `go-mqtt`'s fuzzed matcher found
  1,070 disagreements, all of this class. `ValidateFilter` also
  enforces §4.8.2's structure and §1.5.4 now.

- **`BundleStateTopics` omitted the availability list**, so
  `CheckDisjoint` was blind to the collision class it advertises:
  availability is rendered as a list of objects, and the extraction
  walked only the top level.

- **A specificity inversion** made an exactly-registered topic lose to
  `<that topic>/#`; moot now that the machinery is gone, and the
  reproducer is a refused-registration test row.

- **`EvictPrefix` was case-sensitive and reported a typo as success**
  — `(0, nil)` is indistinguishable from "nothing to clear", so a
  mis-cased address left a removed device's whole retained state
  standing.

- **`Reset` then `Republish` published nothing**, because the first
  cleared the index the second walks. `Reset` now opens the gate and
  keeps the index, and both planes share one shape, so one reconnect
  handler needs one idiom.

- **Guard coverage was inconsistent across the three planes** — three
  answers to one question. Every write goes through the guard now.

- **Seven doc comments asserted things the code did not do.** In a codebase whose comments carry
  measurements, a false one is worse than none: the next author trusts
  it.

- **Five tests could not fail**, proven by mutating the production code
  and watching them pass — including the one standing exactly where the
  availability-gate defect lived, whose sole assertion was
  arithmetically unfalsifiable. All five are replaced and
  mutation-verified, and the fixtures can now inject transport failures,
  which several error paths previously made untestable by construction.

### Changed

- **`gomqtt.Transport` implements `publisher.NoLocalSubscriber`**, so
  the broker does not deliver a consumer's own publishes back to it.
  That removes the self-echo class for the process itself.
  `CheckDisjoint` remains load-bearing: No Local is MQTT 5 only, a
  v3.1.1 link ignores the option silently, and it says nothing about a
  second process publishing into the same tree.

  > **Correction (2026-12-24).** On a v3.1.1 link go-mqtt does not send the
  > option, and since go-mqtt v1.9.0 the first such subscribe logs
  > `mqtt.tcp.subscribe_options_ignored`.


### Added

- **`model.Description.NameNull`** — `name: null` as a statement a
  description can make.

  Home Assistant's MQTT entity tells an explicit null, which becomes the
  entity's name, from an absent key, for which it derives a name from the
  platform. An empty
  `model.Localized` is the absence of an opinion, so the pipeline
  dropped the key and only the second was reachable — three planes
  (notify, channel aggregate, per-datapoint) set
  `discovery.Component.NameNull` after rendering to get the first,
  two of them by re-deriving it from the component they had just been
  handed.

  It wins over `Name` and `NameKey`, the same precedence
  `Component.NameNull` already has over `Fields` and `Extra`, so an
  enricher can state it after a catalogue default filled in a name.
  The zero value goes on meaning "no opinion", and the null is
  projected only onto the 30 platforms whose schema declares `name` —
  not device_automation, not tag.

- **`model.Description.CommandTemplate`** — projected onto the 16
  platforms that declare the key.

  It existed on `discovery.Component` only, so the per-datapoint plane
  and the notify plane each opened a `discovery.Builder` for this one
  key, on entities that need nothing else platform-specific. climate,
  cover, light and water_heater declare no such key — they spell a
  template per role — and get none. The projection is deliberately not
  gated on a command topic beside it: a `Builder` runs afterwards and
  is often what names that topic, so gating would drop the template
  for exactly the entities that set both.

- **`topic.PulseKind`, `topic.PulseLayout`, `topic.PulseTopic`,
  `topic.Default.Pulse`** — the topics an occurrence is published on:
  a per-datapoint event, a channel event aggregate, an impulse and a
  channel device error.

  `topic.Layout` named state, command, availability and bridge. A
  consumer reaching `publisher.StatePublisher.Pulse` — which takes a
  plain topic string — formatted the other four itself, outside the
  one package that knows its topic tree.

  **A capability interface, not a fifth `Layout` method.** Both forms
  work and the breaking one was on the table; this is the module's own
  extension mechanism, and the only form under which the five
  consumers that publish no pulses need no change at all. A fifth
  method breaks all six layouts at once, including those with nothing
  to return, and an embedded default answers for them with a
  deterministic topic nobody subscribes to — worse than a compile
  error, because it looks like an answer. `PulseTopic` gives the
  declining case one spelling and invents nothing: an empty string
  means this layout names no such topic and must not be published to.
  `topic.Default` implements it, so a consumer with no opinion
  inherits the shapes.

- **`discovery.PresetModeTemplates`, `discovery.EnumTemplates`,
  `discovery.JinjaQuote`** — the `preset_mode` Jinja pair, emitted
  from a `model.Enum`.

  `Enum` already pairs a code the device speaks with the label a
  person reads, `Enum.Options` already emits the `preset_modes` list
  and `Enum.Code` is already the reverse lookup — but the climate
  plane hand-rolls both round-trip dictionaries as string formatting
  beside them. Both are now built from one enum in one pass, so they
  cannot disagree about which label belongs to which code; the
  reference implementation's index-aligned slices could, and a reorder
  of one renamed a preset in one direction only.

  The emitted bytes match that plane's pinned payload exactly — key
  order, quoting, the `is not none` guard, both `m.get` fallbacks —
  verified against the `climate/thermostat` fixture of its byte-pinned
  aggregate golden. That payload is already retained on brokers, so a
  divergence would move a published payload.

- **`discovery.RenderFrame`** — `RenderComponent` merged *under* a
  component whose own keys are authoritative.

  The combined-projection plane receives a finished `Component` built
  outside the model, where every display key is the projection's, and
  needs only the frame: device, origin, state topic, availability,
  unique id. It rendered that frame and gap-filled by hand — six
  `if comp.X == ""` lines, with nothing to catch the seventh when a
  key is added here.

  The precedence is stated once on the function: the given component
  always wins, and only a key it leaves at its zero value is taken
  from the frame. That is the mirror image of `Description.Extra`,
  which is applied last and overrides everything. A nil slice is "no
  opinion", an empty one is a statement and is kept. `Extra` merges
  key by key into a new map, so one key set by the projection loses
  neither the frame's other keys nor the caller's own map. The fill is
  reflective, so a key added to `Component` is carried on the day it
  is added.

### Notes

- Nothing under `publisher/` changed.
- No exported signature moved, and no default changed: every addition
  is reachable only by setting a field or calling a new function.

## [0.25.0] - 2026-09-12

The publisher runtime ADR 0070 scoped from the start and the first
releases left out: "a types-only library would leave the publish loop,
availability policy and orphan sweep duplicated six times." Four
pieces, each taken from what the first full consumer already ships
and each carrying the measurement that decided it.

### Added

- **`publisher.Runtime`** — the retained-discovery state of one
  consumer process, over a `publisher.Transport` (publish retained,
  subscribe, unsubscribe) declared here rather than
  `github.com/SukramJ/go-mqtt` itself.

  The interface is narrow and speaks plain bytes because the
  consumers wrap their client differently — one publishes through a
  circuit breaker and subscribes around it — so a concrete client
  type would fit none of them, and because the whole runtime has to
  be exercisable without a broker. `publisher/gomqtt` adapts a
  go-mqtt client in one call; it is the only package in the module
  that imports the transport.

  Two locks, ordered `sweepMu → mu`, stated on the type the way
  go-mqtt's `TCPClient` states its own. `mu` is never held across a
  transport call: a publish blocks on a broker acknowledgement, and
  holding the claim lock across it would stall every other publisher
  and the sweep behind one slow PUBACK.

- **Hash-dedup retained publish** — `Runtime.Publish`,
  `Runtime.PublishBundle`, `Runtime.PublishComponent`, all reporting
  whether anything reached the broker.

  A steady-state restart re-renders every entity a consumer drives
  and every payload is byte-identical to the one the broker already
  holds — on the measured fleet, nine thousand writes that change
  nothing, each re-read and re-validated by Home Assistant.
  Comparing the bytes turns that into zero.

  > **Correction (2026-12-24).** Not for a restarted process: the store is in
  > memory, starts empty and is not filled from the broker, so a restart
  > writes each config once. What the comparison saves is a repeat publish
  > by the same `Runtime`, and since v0.34.0 on the same connection.

  The store keeps the bytes rather than a digest of them, because
  the birth resync replays them and a digest would force a consumer
  to re-render its whole fleet to answer a question the runtime
  already knows. It survives reconnects: it is process state, not
  connection state. Only what the broker accepted is recorded —
  caching an attempt that failed would make the next identical
  payload hit the dedup gate, leaving the entity absent until the
  operator restarts the daemon.

- **Retract-then-publish, in both directions** —
  `Runtime.Retract`, `publisher.SupersededTopics`, and the ordering
  built into the two publish paths.

  Measured against a live Home Assistant 2026.9 instance on
  2026-09-10: publishing a device bundle while a per-entity config
  for the same `unique_id` is still retained is refused, and the
  entire signal is a WARNING from `mqtt.entity` about a conflicting
  discovery message. The bundle sits retained on the broker,
  the entity keeps its old config, and nothing reports that the
  migration did not happen. The refusal is symmetric — measured
  again on 2026-09-11 with the topics named the other way round — so
  `PublishComponent` retracts the device document first for exactly
  the same reason. `migrate_discovery: true` was tried and did not
  lift the conflict.

  A failed retraction aborts before the publish rather than pressing
  on. Between the two the entity does not exist — absent, not merely
  unavailable — and having lost the old config and then failed to
  write the new one is the one outcome worse than not having
  started.

- **`Runtime.Sweep`** — the orphan pass over the retained discovery
  tree, with `publisher.ParseConfigTopic`, `ConfigTopic`,
  `SweepRequest`, `SweepResult` and `ErrSweepUnscoped`.

  A retained config outlives the build that wrote it: drop an entity
  and the broker keeps handing Home Assistant the old payload
  forever, which re-creates it as a permanently unavailable phantom
  on every integration restart. Operators ran a shell script by
  hand.

  It recognises **both** topic forms — four segments for
  `<prefix>/<platform>/<node>/<object>/config`, three beginning with
  the literal `device` for `<prefix>/device/<node>/config`. `device`
  is not a platform name and the closest ones, `device_automation`
  and `device_tracker`, produce four segments anyway. Matching only
  the per-entity form made every device document invisible: never
  inspected, never cleared, retained by a broker no consumer would
  ever claim it from again.

  `SweepRequest.Owns` is required, and its absence is
  `ErrSweepUnscoped` rather than a default. A discovery prefix is
  shared — a parallel zigbee2mqtt publishes documents into the same
  tree — and a sweep that guessed would clear every other
  integration's entities. `SweepResult.Inspected` is reported beside
  the retractions because zero inspected ("the window saw nothing of
  ours") and zero retracted ("it saw everything and nothing was
  orphaned") are different faults that look identical in a log line
  carrying only the second number.

- **Birth, will and the resync** — `Runtime.Will`,
  `AnnounceOnline`, `AnnounceOffline`, `WatchBirth`, `Republish`,
  `Close`, `BirthTopic`, `BirthPayload`/`DeathPayload` and
  `ErrNoStatusTopic`.

  The will is returned as data, not applied: it belongs to CONNECT
  and therefore to the client the consumer builds. Handing it over
  is what makes the two halves agree by construction — the same
  topic and the same two payloads the announcements use. Two
  reference bridges configure a will no published entity references,
  so a hard crash writes "offline" where nothing reads it and every
  entity stays available forever, showing the last value it ever
  saw. An empty `Config.StatusTopic` is `ErrNoStatusTopic` and
  publishes nothing, rather than quietly reproducing that.

  `WatchBirth` replays every declared config on
  `<prefix>/status: online`, including the retained delivery at
  subscribe time — Home Assistant publishes its status retained, and
  a consumer that connects afterwards gets no other signal. The
  replay runs on a worker, not on the read loop: it is one blocking
  retained publish per declared topic, each waiting on an
  acknowledgement only that same read loop could deliver, so inline
  it is a self-deadlock on the first birth message. A burst
  collapses onto one pending job, since every replay is idempotent.

  > **Correction (2026-12-24).** Home Assistant publishes its birth
  > message retained only where its configuration says so; the default is
  > not retained.

### Notes

- Additive throughout. Nothing in `discovery`, `model`, `topic` or
  `catalog` changed, and no exported signature moved.
- `github.com/SukramJ/go-mqtt v1.4.0` joins `go-ha-catalog` in
  `go.mod`, imported by `publisher/gomqtt` only.
- One deliberate deviation from the reference implementation: a
  superseded topic is retracted once per process rather than on
  every change of the document. After the first retraction the
  broker holds nothing there, so a device rewritten forty times
  during a boot would otherwise send forty rounds of retractions for
  nothing.
- Not included: batching (`BeginBundleBatch`/`FlushBundles`), which
  is a scheduling policy the consumer owns; the validity counter the
  reference implementation raises per component, which belongs with
  its metrics; and any offline queue — a publish on a disconnected
  client fails, exactly as it does in `go-mqtt`.

## [0.24.0] - 2026-09-12

The four measured model gaps left after migrating openccu-loom's hub
and message planes: every place a plane had to work *around* the model
instead of *through* it, counted as an escape hatch and traced back to
the field that was missing. Twelve hatches, four causes.

### Added

- **`model.LevelNone` and `model.NoAvailability()`** — the explicit
  absence of availability: no `availability` list and no
  `availability_mode`, which is not the same as saying nothing.

  One measured entity needs it. A bridge's daemon-status sensor
  publishes on the bridge LWT itself, so gating it on that topic makes
  it unavailable in exactly the situation it exists to report. Before
  this, `Availability.Resolved` answered every entity with a mode, so
  even an empty level list projected `availability_mode: "all"` beside
  an absent list — and the consumer cleared both fields again in a
  post-render `Builder`, the only hatch of its plane that was not
  platform vocabulary.

  It is a level rather than an explicitly-empty `Levels` slice because
  nil and empty are the same thing at every call site that builds a
  list conditionally, and a rule table that filtered its levels down
  to none would then silently mean "none" where it means "the
  default". `LevelNone` wins over anything listed beside it, so the
  payload does not depend on the order two rules happened to run in.
  The zero `Availability` is unchanged: bridge and device, mode `all`.

- **`model.Description.NameArgs`** — the arguments that fill the
  `{name}` placeholders of the string `NameKey` resolves to, and of a
  literal `Name` that carries any.

  Two measured entity families (install-mode and per-interface
  connectivity) name themselves after an interface id. With no
  parameterised translation the name had to be resolved eagerly and
  handed over as a literal `Description.Name`, which bypasses the
  whole `NameKey` path: the catalogue key never reached the model, so
  nothing downstream could render it in another language.

  A named map rather than positional arguments, because the
  placeholder is written in the catalogue, by a translator, in a
  sentence whose word order is not the source language's — a
  positional `%s` cannot be moved by the person who has to move it.

- **`discovery.Substitute`** — the placeholder substitution
  `StdContext.Translate` applies, exported for a consumer that
  overrides `Translate` and would otherwise write it again. A
  placeholder with no matching argument is left standing rather than
  blanked: "Connectivity {iface}" says where the gap is.

- **`model.Description.Optimistic`** — `optimistic` as a typed
  description field, projected onto the 17 platforms whose schema
  declares it (switch, select, text and number among them; not sensor
  or binary_sensor). It is not platform-specific vocabulary, but it
  was reachable only through a `Builder` or `Extra`, which is why
  eight measured hub entities set it after rendering.

- **`model.Description.JSONAttributesTopic`** and
  **`.JSONAttributesTemplate`** — the attributes pair 30 of the 32
  platforms accept (all but `device_automation` and `tag`), the same
  bar the description's other `Component`-level keys meet. Three
  measured message aggregates published their detail rows through a
  post-render `Builder` for want of it. The template is projected only
  beside the topic: alone it selects a field of a document Home
  Assistant was never told to read.

### Changed

- **`discovery.Context.Translate` takes arguments** (breaking
  interface change):

  ```go
  Translate(key string) string                          // 0.23.0
  Translate(key string, args map[string]string) string  // 0.24.0
  ```

  A custom `Context` adds the parameter and passes it to whatever it
  resolves with; a caller passes `nil` for the unparameterised case,
  which behaves exactly as the one-argument form did.
  `StdContext.Translator` is **unchanged** — it stays a plain
  key -> string lookup, because the catalogue answers with the
  template as authored and the substitution is `StdContext`'s job. A
  consumer whose translator already exists therefore keeps it and
  gains the parameters for free, which is what the measured consumer's
  own pairing of a lookup plus a placeholder helper collapses to.

- **`Description.Clone` copies `NameArgs`**, like every other map an
  enricher may write.

## [0.23.0] - 2026-09-12

The three measured causes of avoidable escape hatches in the
per-entity form. Measured by migrating five openccu-loom planes onto
`discovery` and counting the hatches each needed: 40 in total, 11 of
them avoidable, clustering on exactly these three.

### Added

- **`Component.EntityJSON`** — the per-entity encoding of a component:
  the same object `MarshalJSON` produces, without `platform`.

- **`DeviceFromInfo`** — the inverse of `NewDeviceInfo`. A consumer
  migrating one plane at a time still harvests its device blocks the
  old way and needs a `model.Device` to render the new way. Two
  measured planes wrote this converter themselves, under different
  names, before it existed.

### Changed

- **`RenderComponent` no longer clears `Platform`** (behavioural
  break). It is the per-entity form's topic segment, so three measured
  consumers set the field again immediately after the call — a hatch
  whose only job was to undo the pipeline. The key still leaves the
  payload, now in `Component.EntityJSON`, where Home Assistant's
  `extra=REMOVE_EXTRA` schemas would otherwise drop it silently.
  A consumer relying on the old behaviour publishes
  `comp.EntityJSON()` instead of marshalling `comp`.

- **A device-level availability slot now carries the channel.** A
  consumer whose availability is per channel rather than per device —
  one measured plane publishes it per alarm zone — could not reach its
  own topic from `LevelDevice` however the slot was filled, short of
  smuggling the segment into `Scope`, which inverts what `Scope`
  means. A `topic.Layout` that does not want it ignores it, as it
  already ignores `Bucket` and `Path`.

## [0.22.0] - 2026-09-12

Everything a measured 147-rule reference table needs that `catalog`
could not state. Measured by resolving 1,860 witness inputs through
both machines and diffing every wire-relevant field.

### Added

- **`Match.Categories`** and the **`Categorised`** interface — a rule
  keyed on the consumer's own classification of a datapoint rather
  than on the platform it renders as. 20 of the 147 rules are keyed
  on `hub_sensor`, `hub_button`, `hub_binary_sensor` or
  `schedule_switch`; `Match.Platforms` is typed to a
  `hacatalog.Platform` and cannot say any of them. Collapsing them to
  the platform first is not a simplification — a rule meant for a
  button-shaped action would then reach every entity that happens to
  render as a button.

- **`Match.Postfix`** — the trailing underscore segment of the leaf.
  A vendor that numbers repeated parameters gives a rule no other way
  to say "the second one": `Leaves` cannot enumerate them and
  `KeyContains("_2")` also matches `_20`.

- **`Match.NameContains`** — a substring test on the display name,
  distinct from `KeyContains`. The two are different strings and the
  table uses both; 20 rules key on the name.

- **`Overlay.Multiplier`** and **`Description.Multiplier`** — the
  scale applied to a datapoint's value before publishing. It belongs
  to the entity rather than to the datapoint (the same raw level is a
  fraction to one entity and a percentage to another) and the rule
  table is where that is written. The model carries it and never
  applies it: only the consumer's value layer knows whether a given
  publish is a value at all.

### Documented

- **How to port a first-match-wins table**, on `Rules`. This is the
  most important part of the release and it is prose rather than
  code, because the hazard is silent: `Rules` applies every matching
  rule and a table that stops at the first is a different machine.
  933 of 1,860 measured inputs match more than one rule, and a
  literal transcription diverges on 18 to 21 per cent of them.

  A faithful port reaches zero divergence under three conditions:
  every ported `Overlay` states every field it has an opinion about
  (including the empty ones, which is what turns stacking into
  whole-record replacement); per-category defaults become
  fully-specified rules below every other priority rather than a
  fallback; and equal-priority rules are reversed, because the last
  one applied wins here and the first one found wins there.

  One difference has no mechanical fix and is called out: `Match.Unit`
  tests the description's unit as it stands when the rule runs, which
  a lower-priority rule may already have set. A table whose unit
  criterion tests the *wire* unit is asking a different question.

## [0.21.0] - 2026-09-11

### Added

- **`ValidateIgnoring` and `ValidateBodyIgnoring`** — validation with a
  set of keys the consumer publishes on purpose and Home Assistant is
  known to drop.

  Measured, not anticipated: the validator was run over one consumer's
  9,996 real retained configs for the first time. It produced 164
  blocking findings and **zero false positives** — and every one of the
  164 was the same key, `translation_key`, which that consumer
  publishes so its cross-stack parity tooling can compare against the
  Python integration it mirrors. Home Assistant declares the key on no
  platform and discards it, so the validator is right.

  The consequence was structural rather than semantic: regrouped into
  device bundles, that one key turned **64 of 398 bundles**
  `Blocking()`. An invalid bundle publishes nothing at all, so a
  consumer gating its publish on the validator would have withheld a
  sixth of its devices.

  The set is a parameter rather than a field on `Bundle`: it is a
  property of the consumer's judgement, not of the document, and the
  same document validated by a tool that did not make that judgement
  should still report the key. `Validate` therefore ignores nothing —
  a caller has to say so deliberately.

  An ignored key is excused from the unknown-key check and nothing
  else. A missing required key is still missing, because an entity
  without it does not work.

## [0.20.0] - 2026-09-11

openccu-loom's ADR 0070 asks one question: can that daemon's
discovery layer be expressed on this model? All eleven of its discovery
planes were measured, every claimed gap was checked against the code,
and the answer is yes — with these four additions. None is a
redesign; the ADR stands.

### Added

- **`Context.NodeID` and `Context.ObjectID`.** All three identity
  strings are now Context methods, for the reason `UniqueID` always
  was: Home Assistant has no migration path for any of them, so a
  consumer with a published fleet owns its spellings — and they need
  not agree with each other. One measured consumer's node id and
  device identifier are deliberately different strings, which made
  deriving both from `Identity.UID` wrong whichever way the identity
  was filled in.

  **An empty `ObjectID` suppresses `default_entity_id` entirely.** A
  consumer whose fleet never carried the key cannot accept one now:
  it seeds the entity id where Home Assistant currently derives its
  own, and Home Assistant does not rename an entity back. Before
  this the only escape was a `Builder` on every entity whose whole
  job was to undo the field the pipeline had just set.

  `StdContext` answers all three from this package's own functions,
  so a consumer with no opinion is unaffected.

- **`RenderComponent` and `NewDeviceInfo`** — the per-entity form as
  a supported output. It renders one entity with the `device` and
  `origin` blocks attached and omits `platform`, which the bundle
  needs as a discriminator and a per-entity topic already states.

  Without it a consumer on that form had to call `Render`, discard
  the bundle, pull the components back out of the map and re-stamp
  the frame — post-processing the pipeline, which is the pattern the
  extraction exists to remove.

- **`Description.ValueTemplate`, with the `model.NoValueTemplate`
  sentinel.** `Context.Encoding` is one answer for a whole consumer,
  and a consumer is rarely uniform: bare datapoint topics,
  composites assembled by a hand-written template, and event
  entities that must carry none. Five of the eleven measured planes
  reported a template added where none is published, or the wrong
  constant. The sentinel exists because an empty string already
  means "no opinion", and "publish none" is a different statement.

### Changed

- **`topic.Layout.Availability` takes a `model.Slot`, not a
  `model.Identity`.** Breaking for anyone implementing `Layout`;
  `Default` is updated.

  An identity carries no scope, and a consumer whose devices sit
  inside containers — a controller and a wire interface, a site —
  publishes availability inside them too. The measurement found one
  such topic **unrenderable by any Layout**: the only item in the
  whole exercise that no escape hatch could reach, because
  `Identity` has no scope field and `model` may not import `topic`
  to acquire one.

- **`Component.Platform` gained `omitempty`**, so the per-entity form
  can drop it. Inside a bundle it is never empty — see below.

- **`Bundle.Remove` skips a key whose platform it does not know**
  instead of writing a component without one. Such an entry marshals
  to `{}`, which Home Assistant ignores, so it was noise in every
  future publish while the entity it was meant to delete stayed on
  screen.

  > **Correction (2026-12-24).** Home Assistant does not ignore it:
  > `platform` is required for every component, and one entry without it
  > makes it refuse the whole document (core 2026.9.0).

## [0.19.0] - 2026-09-11

### Added

- **`cmd/hadoctor`** — the second tool, and the one that sees what a
  single payload cannot.

  `hacheck` reads one discovery config at a time and asks whether it
  satisfies its platform's schema. It is blind by construction to
  every defect that exists *between* payloads: a topic an entity
  points at that nobody publishes, an availability list no producer
  feeds, an entity that therefore sits unavailable forever with
  nothing anywhere to say why. Those are the defects operators
  actually report.

  Three findings, ordered by how much they hurt:

  - `dead-availability` — the entity names an availability topic the
    capture never saw a payload on. It is unavailable right now and
    nothing says why. Exits 1.
  - `dead-state` — the entity reads from a topic nothing publishes.
    Exits 1.
  - `no-availability` — the entity declares none at all, so it never
    goes unavailable: everything works until the bridge dies, and
    then Home Assistant keeps showing the last value as current.
    Advisory, exits 0, because nothing is broken yet.

  Run against retained configs from a live broker it reports the
  third on a shipped bridge, which is the defect ADR 0070 predicted
  this tool would find.

  A capture holding only `<prefix>/#` is **refused**, not reported:
  every state topic would look unpublished and every entity broken,
  and an operator would act on that. Subscribe to `#`.

  A component inside a device bundle inherits the document's
  availability list, so it is not counted as an entity without one; a
  platform-only tombstone is not counted as an entity at all.

### Changed

- `cmd/hacheck` reads its input through the new `internal/dump`,
  shared with `hadoctor`. No behaviour change.

## [0.18.0] - 2026-09-11

### Added

- **`cmd/hacheck`** — the first of the four tools ADR 0070 calls for:
  validate retained discovery payloads against the platform schemas
  extracted from Home Assistant itself.

  It exists for the one property that makes discovery defects
  expensive. Home Assistant's MQTT schemas are `extra=REMOVE_EXTRA`:
  a key a platform does not declare is dropped on arrival, with no
  error on the wire and no line in any log. The entity works except
  for the one thing that key was for, and nobody notices until
  someone reads the payload and the schema side by side.

  Run against the retained configs of two shipped bridges, it found
  that both publish `object_id` — replaced by `default_entity_id`,
  declared by none of the 32 platforms, and dropped in silence. They
  publish `default_entity_id` too, which is why it went unnoticed:
  the entity id is right, so nothing looks wrong.

  Input is NDJSON (`{"topic": …, "payload": …}`) on stdin, with the
  payload as an object or a string, because a broker dump produces
  one and Home Assistant's own diagnostics the other. Both discovery
  forms are read. A component carrying a platform and nothing else is
  a deletion, not a broken entity, and is not reported.

  Reading a dump rather than a broker is deliberate: subscribing
  needs credentials, a network path and a transport dependency this
  module does not have and should not grow. That is `hadoctor`'s job,
  and it can pipe into this.

  > **Correction (2026-12-24).** `hadoctor` does not subscribe either: it
  > reads the same NDJSON on stdin, of every topic.

  Exit 0 when the only findings are advisories — values Home
  Assistant accepts and rewrites — 1 when a payload carries something
  it would reject or strip, and 2 when the dump itself could not be
  read, because "your input is broken" and "your payloads are" send
  an operator looking in different places.

## [0.17.0] - 2026-09-10

### Added

- **`model.Invoker`** — an entity declares the named actions it
  accepts. 0.13.0 added `Context.MethodTopic` without any way to say a
  method existed, so the topic could be rendered but never advertised,
  and an inbound command on it had nowhere to be routed.

  An entity with exactly one method and no writable binding is the
  common case — a button that runs a program — and the render path
  wires it to `command_topic` on its own. Before this, such an entity
  rendered with no `command_topic` at all, which `Validate` rejects:
  `"command_topic" is required by platform "button"`.

  An entity with several methods is left alone deliberately. Home
  Assistant names a key per action on the platforms that have them
  (`pause_command_topic`, `start_mowing_command_topic`), so choosing
  one here would silently make the rest unreachable. Those entities
  fill their own `Fields` through a `Builder`.

  A writable `RoleCommand` binding still wins. A method is the
  fallback for an entity with no datapoint to write, never an
  override of one that has.

- **`Command.Method`** — the named action an inbound command invoked,
  empty for a command that arrived on a binding's topic. A
  `Commander` tells the two apart by asking rather than by inspecting
  a zero `Slot`.

## [0.16.0] - 2026-09-10

### Fixed

- **`Identifier.String()` forced one spelling on every consumer.** It
  hard-coded `namespace + ":" + value`, so a consumer whose devices
  are already published under its own identifier format could not
  express them without changing them.

  That is the same break the shared `unique_id` turned out to be, one
  layer down and less visible. Home Assistant keys its *device*
  registry on these strings and has no migration path for them: change
  one and the old device stays behind with its area, its name override
  and its place in the hierarchy, while the entities move to a new
  device. The guarantee a consumer needs is not only about entities.

  An empty namespace now renders the value alone, verbatim. A
  namespaced identifier is unchanged, and remains the recommendation
  for a new consumer — it is what stops two bridges' devices from
  colliding in the registry.

- **An empty identifier no longer names a device.** `Identity.Valid()`
  counted `Identifier{}` as an identifier and `UID()` rendered it as
  `":"`, so an identity built from a field that happened to be blank
  registered a device under a string every other such device shares.
  Both now look at the value.

## [0.15.0] - 2026-09-10

### Fixed

- **`LevelSelf` read the wrong field of the right topic.** An entity
  naming a [`RoleAvailability`] binding got
  `{{ value_json.available | lower }}` — the envelope's *reachability*
  flag for that datapoint, not the value the datapoint publishes.
  Those are different questions, and reading the first made the
  explicit binding indistinguishable from the fallback except for
  which topic it pointed at.

  `RoleAvailability` is documented as "a binding whose value says
  whether the entity is available", so the template now reads
  `.value`, as any other state binding does. The new
  `SelfAvailabilityTemplate` is that shape; `AvailabilityTemplate`
  keeps its meaning and stays correct for the fallback, where the
  state datapoint's own `available` flag is the right field and the
  only one there is.

- **`LevelSelf` templated a raw payload.** Under `RawEncoding` an
  explicit availability binding still got a Jinja template applied to
  a bare value. `value_json` renders undefined, which equals neither
  `payload_available` nor `payload_not_available`, and Home Assistant
  silently ignores an availability payload it does not recognise — so
  the entity stayed unavailable forever with nothing on the wire, and
  nothing in any log, to show why. The template is now omitted where
  there is no envelope to reach into.

  The implicit fallback is unchanged: with no binding and no envelope
  there is no flag at all, so the level still resolves to nothing
  rather than to a broken entry.

Neither branch had a single test before this change.

## [0.14.0] - 2026-09-10

### Added

- **`Description.NameKey` and `Overlay.NameKey`** — a catalogue key
  instead of a literal name. 0.13.0 added `Context.Translate` without
  the field it resolves, so nothing on the render path ever called it;
  this is the other half. A rule table names entities by key because
  the table outlives any one language, and the catalogues live with
  the consumer.

  `Name` wins when both are set: a literal is a deliberate override of
  whatever the catalogue says, and the other precedence would make the
  override unreachable. A key with no translator behind it resolves to
  itself, so a consumer with no catalogue still renders something
  readable.

### Changed

- **`Match.Leaves` and `Match.KeyContains` now fold case.** `Models`
  already did, so one rule table matched case-insensitively on the
  device and case-sensitively on the parameter — a split nothing
  justified. A vendor vocabulary has a house style, and a rule author
  writes a parameter the way the vendor prints it.

  `Match.Keys` deliberately stays case-sensitive. An entity key is the
  consumer's own identifier and doubles as the component key inside a
  bundle, where two keys differing only in case are two components. A
  substring probe makes no such claim about identity.

## [0.13.0] - 2026-09-10

### Added

- **`Context.EntityStateTopic`, `Context.MethodTopic` and
  `Context.Translate`** — the three things a composite entity needs
  that the contract could not express.

  `EntityStateTopic` is the entity's *own* aggregate topic, carrying
  the curated document its derived roles are read out of. A climate
  reads its current temperature from a sensor's topic and its
  `hvac_action` from an aggregate no datapoint publishes; only the
  first of those was expressible.

  `MethodTopic` is where an entity listens for a named action. Not
  every command is a write to a datapoint — a cover's stop, a siren's
  turn_on, a port reset — and pointing Home Assistant at one of the
  parameters involved makes the other payloads write nonsense to it.
  The method sits one segment below the aggregate's command topic, so
  one wildcard subscription covers every method an entity declares.

  `Translate` resolves a catalogue key. `Language` alone was not
  enough: the catalogues live with the consumer, so the model could
  ask for a label but not look one up. `StdContext` returns the key
  unchanged without a translator, which keeps a consumer with no
  catalogue rendering something readable and lets a caller tell a
  missing translation from an empty one.

### Changed

- **`Context` gained three methods**, so an implementation that is not
  `StdContext` must add them. `StdContext` implements all three, and
  a consumer embedding it inherits them.

## [0.12.0] - 2026-09-09

### Fixed

- **`Origin` emitted Home Assistant's abbreviations rather than its
  canonical keys** — `sw` and `url` instead of `sw_version` and
  `support_url`. Home Assistant's abbreviation table maps one onto the
  other and it accepts either, so nothing was broken, but every other
  key this package emits is the long form: a payload mixing the two
  reads as though one of them were a different key, and a consumer
  diffing its output against a reference sees a change that is not one.

  This is a wire change for anyone already publishing an `origin`
  block through this type.

## [0.11.0] - 2026-09-09

### Added

- **`Component.Device` and `Component.Origin`**, the per-entity
  discovery form's frame.

  A device bundle carries them once at the top, and `Bundle` is where
  they belong there. But the per-entity form Home Assistant still
  accepts repeats them in every retained config, and that is what five
  of the six consuming projects publish today — Home Assistant
  declares `device` on 31 of the 32 platforms and `origin` on 30, so
  they are ordinary keys there.

  Without them such a consumer cannot express its payload as a
  `Component` at all, which is exactly what kept its discovery frame
  untyped while its entity bodies moved over.

  Both are pointers so a bundle component omits them instead of
  emitting an empty object, which Home Assistant would read as a
  device with no identifiers.

- **`Component.NameNull`** publishes `name: null`: the entity has no
  name of its own, and Home Assistant shows the device's name.

  It is not the same as leaving `Name` empty, and the difference is
  visible on every label: for an absent key Home Assistant derives a
  default from the platform or the device class, an explicit null it
  takes as the name. `Name string` with `omitempty` can
  only express the absent form, so a consumer that nulls its names had
  no way to say what it meant.

## [0.10.0] - 2026-09-09

### Added

- **`discovery.Ptr`**, the helper every consumer filling a `Fields`
  struct needs. The numeric and boolean discovery keys are pointers so
  a legitimate zero survives `omitempty` — a cover's `position_closed`
  is 0, a siren's `support_duration` is false — and Go cannot take the
  address of a literal, so without this every call site needs a named
  variable, which is how a builder ends up reusing one by accident.

  It lives here rather than in each consumer because the pointers are
  this module's design: a consumer that defines its own copy adds an
  export its dead-code analysis cannot see through, which is exactly
  what happened in the first project to convert its builders.

## [0.9.1] - 2026-09-09

### Dependencies

- **go-ha-catalog v0.2.1**, which v0.9.0's notes already claimed as a
  dependency without the module actually requiring it. The bump is what
  makes that true; the catalog change is a documentation correction and
  carries no data or API change.

## [0.9.0] - 2026-09-09

### Added

- **`discovery.ValidateBody(platform, body)`** checks one
  already-built discovery body — a plain `map[string]any` — against
  the platform's Home Assistant schema.

  It exists for the consumers that still publish the per-entity
  discovery form, one retained config per entity, rather than a device
  bundle. Those bodies are assembled as maps, never pass through
  `Component`, and so never reached `Validate` at all. Five of the six
  consuming projects are in exactly that position.

  The rules are not a second implementation: `Validate` now calls this
  function per component, so a bundle and a raw body get the same
  verdict — pinned by a test.

- **`ValidationError.Warnings` and `ValidationError.Blocking()`**,
  plus **`ErrAdvisory`**, separating what Home Assistant refuses from
  what it accepts and rewrites. `errors.Is(err, ErrInvalidBundle)`
  matches only the former, so existing `if invalid { do not publish }`
  code keeps publishing the payloads Home Assistant is happy with.

### Fixed

- **A dispatching platform's required keys are read from the variant
  the body names**, not from the union of all variants. `light` has
  three sub-schemas selected by its own `schema` key, and the union
  demands the template schema's `command_on_template` of a
  json-schema light — a false alarm on 62 real entities in one
  consumer's corpus. Key *legality* still falls back to the union when
  a body names no variant; required keys are then not checked at all,
  because nothing can say which set applies.

- **The legacy micro sign is a warning, not an error.** Home
  Assistant's sensor maps ambiguous unit spellings to the canonical
  one — it accepts U+00B5 and rewrites it to U+03BC rather than discarding the config, which is what this
  module previously claimed in a doc comment and enforced as a
  failure. Publishing the canonical spelling is still right; it is
  advice, not a gate.

### Dependencies

- **go-ha-catalog v0.2.1**, for the corrected `AmbiguousUnits`
  documentation.

## [0.8.0] - 2026-09-09

### Added

- **A typed `Fields` struct for every MQTT platform**, generated from
  the catalog into `discovery/gen_fields.go` — 334 fields across 30
  structs, covering every discovery key Home Assistant accepts.

  Home Assistant's discovery schema is `extra=REMOVE_EXTRA`: a key a
  platform does not declare is dropped without an error on the wire or
  a line in any log, so a typo costs a feature and leaves nothing to
  debug. Until now only `climate` had a struct, hand-written and
  covering 20 of its 59 keys; everything else went through `Extra`,
  which is untyped and unvalidated.

  The structs are generated rather than typed out because the catalog
  already knows the exact key set per platform. `make generate`
  rebuilds them and CI fails when they are stale, so a Home Assistant
  release that adds a key produces a field on the next catalog bump
  rather than a bug report.

  `ClimateFields` is now the generated one. It is a superset of the
  hand-written struct it replaces and keeps every field name, so no
  call site changes.

- **`discovery.FieldsIndex`** maps a platform — `"<platform>"`, or
  `"<platform>/<variant>"` for the two that dispatch on a payload key
  (`light`, `infrared`) — to a zero value of its `Fields` struct, so
  nothing has to hand-maintain a switch from a platform to its type.

- **Thirteen near-universal keys on `Component`**: `command_template`,
  `optimistic`, `entity_picture`, `visible_by_default`, `encoding`,
  `qos`, `retain`, `message_expiry_interval`, `availability_topic`,
  `availability_template`, `payload_available`,
  `payload_not_available`, `group`, and the pair
  `json_attributes_topic` / `json_attributes_template`. Each is
  accepted by at least 16 of the 32 platforms — `group` and `qos` by
  all 32 — which puts them in the same class as `state_topic` (22)
  and `command_topic` (21), already on `Component`.

  `json_attributes_topic` is how a consumer publishes a datapoint's
  descriptor — ranges, value lists, units — alongside its value
  without inventing an entity per field.

### Changed

- **Numeric and boolean discovery fields are pointers.** A minimum of
  `0` and an explicit `false` are exactly the values a consumer sets
  deliberately, and `omitempty` on a bare `int` or `bool` drops both.

- **`make cover-check` exempts `script/`** — build tooling, not
  library code.

### Dependencies

- **go-ha-catalog v0.2.0**, which records each discovery key's value
  type. Without it the generator had to guess whether `min_temp` is an
  integer or a float from a hand-maintained list of key names — and
  the answer is not even constant per key name: `max` is a float on
  `number` and an integer on `cover`, and `group`, which reads like a
  name, is a list.

## [0.7.0] - 2026-09-09

### Added

- **`model.Slot.Scope`** and **`Slot.In(...)`** — the containers a
  device sits in, outermost first. openccu-loom has two (a CCU name
  and a wire interface), go-unifi2mqtt one (a site); the other four
  consumers have none and are unaffected.

  It lives on the slot rather than being looked up from the device so
  that a Slot stays a complete coordinate: `topic.Layout` resolves one
  without further context, and the runtime never has to carry a device
  around to render a topic. That is not a new liberty — `Address` is
  already a device property (it *is* `Identity.UID`), so a Slot
  already embeds enough identity to stand alone.

  `Slot.Key` includes the scope, so two devices with the same address
  under different controllers no longer collide. `Slot.Valid` rejects
  an empty scope segment: it would vanish from the rendered topic and
  move the datapoint one level up, into another device's tree.

## [0.6.0] - 2026-09-09

### Added

- **`model.BucketUnset`** — the zero value is now a declared bucket:
  a datapoint that belongs to no paramset at all. A hub-level value —
  a system variable, a program — is not on a channel and has no
  configuration/runtime distinction to make.

  It renders as the empty string, and `topic.Join` drops empty
  segments, so such a datapoint's topic is one level shallower rather
  than carrying a placeholder nobody can interpret. `Slot.Valid`
  accepts it; refusing it left half of a consumer's tree
  unaddressable.

  `Bucket(99)` still reports `"unknown"` and invalid.

## [0.5.0] - 2026-09-09

### Added

- **`payload.Options.Naming`** — `NamingSnake` (default,
  `sw_version`) or `NamingLower` (`swversion`).

  The field→key mapping was an accidental constant, and two published
  surfaces disagree on it: this module derives `interface_id`, the
  reference implementation publishes `interfaceid` on its own MQTT
  topics today. Neither can adopt the other's spelling without
  renaming a key someone reads. Making the policy explicit lets a
  consumer migrate onto this package without a wire break, and leaves
  new consumers on the better default.

  `alt=` still outranks either policy — it names the key outright.

## [0.4.0] - 2026-09-09

### Changed

- **`payload.Extra` receives the harvest options.**
  `ExtraPayload(Kind)` became `ExtraPayload(Kind, Options)`. Without
  them a contributed property cannot honour `IncludeZero`, so the
  escape hatch emits keys the rest of the payload would have dropped.
  The case is concrete: a field moved behind a mutex to fix a data race
  becomes unreflectable in the same stroke, and contributing it here is
  how it comes back — the reference implementation's device name went
  through exactly that.

## [0.3.0] - 2026-09-09

Two API changes the openccu-loom migration needs (ADR 0070). Both are behaviour changes, not additions.

### Changed

- **`alt=` is now opt-in**, through `payload.Options.UseAltNames`.
  It was applied unconditionally, which cannot serve the requirement
  it exists for: one struct feeds two audiences — a device's own MQTT
  info topic, which wants the model's vocabulary ("address"), and Home
  Assistant's device block, which wants its own ("serial_number"). The
  tag carries both spellings and the caller picks. This matches the
  reference implementation, which had the same two call sites.
- **`topic.Slug` preserves the hyphen.** It folded `-` into `_`, which
  destroys a sub-device id composed as `<parent>-<group>` by collapsing
  it onto a sibling that legitimately contains an underscore. Home
  Assistant's own topic matcher accepts `[a-zA-Z0-9_-]` in a node id,
  so the fold was stricter than necessary and lossy. Entity ids are
  unaffected: Home Assistant slugifies `-` to `_` when it derives one.

## [0.2.0] - 2026-09-09

Four defects found by mapping openccu-loom onto this module before
migrating it. ADR 0070 takes the hardest consumer first precisely so the design is wrong here rather than in
six places. All four would have shipped and then failed on loom's
first day.

### Fixed

- **`Validate` rejected every `select`.** The sensor rule "options
  require `device_class: enum`" ran on every platform, but `select`
  *requires* `options` and declares no `device_class` at all. Since an
  invalid bundle publishes nothing for the whole device, a single enum
  parameter would have silenced every entity of that device. The rule
  is now sensor-only, where Home Assistant's own validator puts it.

  > **Correction (2026-10-06).** "An invalid bundle publishes nothing for
  > the whole device" describes a consumer that withholds a document on
  > any `Validate` error, not Home Assistant. Home Assistant (core
  > 2026.10.0b2) refuses a device document as a whole only over its
  > `device`/`origin` blocks and a component's `platform` or `unique_id`
  > (`components/mqtt/schemas.py:194-227`); a sensor with `options` but
  > no `device_class: enum` costs that one entity
  > (`components/mqtt/entity.py:324-347`). See 0.37.0's `Inspect` and
  > `Contain`.
- **A `Builder`'s `Extra` was discarded.** `renderComponent` assigned
  `comp.Extra = desc.Extra` *after* running the builder, closing the
  only route to the ~90 platform keys that have no typed field yet —
  exactly where a builder is the only stage holding the `Context`
  needed to compute them. The two now merge, with the description
  winning on a shared key, which is the documented precedence.
- **Bounds landed on illegal keys.** `Min`/`Max`/`Step` were projected
  onto `min`/`max`/`step` for every platform. Those exist only on
  `number` (and `min`/`max` on `text`); `climate` spells them
  `min_temp`/`max_temp`/`temp_step`. Projection is now schema-guarded.
- **So did the plain topics.** Ten platforms declare no `state_topic`
  and eleven no `command_topic` — climate, water_heater and lawn_mower
  name a topic per role, and button, scene and notify are write-only —
  yet the default projection emitted them regardless. Also
  schema-guarded. This one surfaced while fixing the third and was not
  in the migration map.

The common shape: Home Assistant drops a key its platform does not
declare **in silence**, so every one of these produced a payload that
looked fine and quietly lost a feature. The catalog's per-platform
schemas are now consulted by the renderer, not only by the validator.

## [0.1.0] - 2026-09-09

First cut of the shared model (openccu-loom ADR 0070): types, the
discovery bundle, validation and naming. The publisher runtime is not
here yet.

The API will move while openccu-loom migrates onto it — that migration
is the design's proof, and finding a wrong signature there is the point.

### Added

- **`model`** — `Identity` with namespaced identifiers and a `Merge`
  that recognises shared hardware; `Slot` with a variadic path and a
  string channel, so a Homematic parameter, a dotted Home Connect
  feature and a named UniFi port all fit; `State` with an origin and an
  `OriginPolicy` for multi-source bridges; one `Description`; and
  `Availability` as a list of levels rather than a topic, so a
  connectivity sensor can outlive the device it reports on.
- **Capability interfaces** — `Commander`, `Suppressor`, `Deriver`,
  `OriginPolicy`, `EntitySource`, `Enricher`. Not implementing one is
  the opt-out.
- **`discovery`** — the device-based `Bundle`, `Render` with a single
  precedence rule, `Context` as the model's only route to a topic
  string, and `Validate`.
- **`topic`** — `Layout`, `Join`, and the two deliberately different
  normalisers `Safe` and `Slug`.
- **`payload`** — struct-tag partitioning into info, config and state.
- **`catalog`** — `Rule` split into `Match` and `Overlay`, a rule set
  that is itself an `Enricher`, and `Static` as an `EntitySource`.

### Notes

- **`object_id` is not published.** It has not been a legal MQTT
  discovery key on any platform since Home Assistant replaced it with
  `default_entity_id`, and Home Assistant drops unknown keys in
  silence — so the six reference implementations that still send it get
  nothing for it. The validator caught this on its first run against
  this module's own renderer.
- State topics carry a JSON envelope by default. It is the only shape
  that carries per-datapoint availability; `RawEncoding` opts out.
- The discovery prefix is configurable and defaults to
  `homeassistant`. Every reference implementation hardcoded it.
