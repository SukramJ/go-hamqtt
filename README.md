# go-hamqtt

<!-- core citations: 2026.12.4 (Home Assistant; TestCoreCitationsArePinned) -->

The shared data model, Home Assistant MQTT discovery layer and publisher
runtime for the `go-*2mqtt` family: what a device is, what its datapoints
mean, how that becomes a discovery bundle Home Assistant accepts — and how it
gets onto a broker and off it again.

Zero third-party dependencies. Sits on
[go-mqtt](https://github.com/SukramJ/go-mqtt) for transport and
[go-ha-catalog](https://github.com/SukramJ/go-ha-catalog) for Home Assistant's
vocabulary.

Recorded as [openccu-loom ADR 0070](https://github.com/SukramJ/openccu-loom/blob/main/docs/adr/0070-shared-ha-discovery-model-module.md).

> **Status: v0.x.** v1.0.0 is a separate decision after the consumers have
> moved onto the current API. Until then a minor release may break the API,
> each break with a migration note in `CHANGELOG.md`. Pin an exact version.

## What is here

| Package | |
| --- | --- |
| `model` | `Device`, `Identity`, `Entity`, `Slot`, `Binding`, `State`, `Description` — and the capability interfaces |
| `discovery` | the device-based bundle, the render pipeline, the validator, inspection and containment |
| `topic` | the only place that turns a coordinate into a topic string |
| `payload` | `payload:"info\|config\|state"` struct-tag partitioning |
| `publisher` | the runtime: discovery publishing, state, command routing, availability, orphan sweep, birth/LWT |
| `publisher/gomqtt` | the adapter from a go-mqtt client to the runtime's transport: four constructors, with and without the MQTT 5.0 capabilities |

## The shape of it

A bridge describes its devices in `model` types. `discovery` turns that into
Home Assistant's wire format. Neither step knows the other's concerns:

```go
dev := &model.Device{
    Identity: model.Identity{IDs: []model.Identifier{{Namespace: "serial", Value: "AC-1"}}},
    Name:     model.L("Living room AC"),
    Model:    "FTXM35",
}

power := &model.Basic{
    EntityKey:      "power",
    EntityPlatform: hacatalog.PlatformSensor,
    Description: model.Description{
        Name:        model.L("Power"),
        DeviceClass: model.DeviceClass(hacatalog.SensorDeviceClassPower),
        StateClass:  hacatalog.StateClassMeasurement,
        Unit:        "W",
    },
    Binds: []model.Binding{{
        Role: model.RoleState,
        Slot: model.S(dev.UID(), "", model.BucketValues, "power"),
        Mode: model.Read,
    }},
}

ctx := discovery.StdContext{
    Layout:    topic.Default{Root: "daikin"},
    Namespace: "daikin",
}
bundle, err := discovery.Render(ctx, dev, []model.Entity{power},
    discovery.Origin{Name: "go-daikin2mqtt", SW: version})
if err != nil {
    return err
}
contained := discovery.Contain(bundle, discovery.ContainOptions{})
if err := contained.Err(); err != nil {
    return err // a document-level error: Home Assistant would refuse it whole
}
bundle = contained.Bundle // withheld components are in contained.Withheld
// Say which availability topics this bridge actually publishes. The zero
// model.Availability resolves to {LevelBridge, LevelDevice}, and a source
// nobody publishes is not neutral under availability_mode: all — it is every
// entity unavailable forever, with nothing on the wire and nothing in a log.
if err := discovery.CheckBundleAvailability(bundle, func(t string) bool {
    return t == ctx.Layout.Bridge() // bridge-only: state model.BridgeOnly()
}); err != nil {
    return err
}
// publish bundle at bundle.Topic(prefix), retained
```

That check is the one thing this module cannot decide for a consumer. The
default is exactly right for a bridge that publishes a per-device availability
topic and catastrophic for one that does not — 100 and 264 permanently
unavailable entities in two bridges that would have taken it (measured on
2026-09-13) — so the library asks rather than guesses.

## Publishing

`publisher` is the other half: the loop each consumer would otherwise write
again, with the ordering Home Assistant enforces baked in.

```go
run := publisher.New(gomqtt.Split(breaker, client), publisher.Config{
    StatusTopic: layout.Bridge(), // the will's topic, and one entities reference
})
defer run.Close()

will, err := run.Will()          // hand this to the client's CONNECT
…
_ = run.AnnounceOnline(ctx)
_ = run.WatchBirth(ctx)          // replay every config when HA comes back

_, err = run.PublishBundle(ctx, bundle) // retract-then-publish, deduped

// after the boot snapshot, never before it
res, err := run.Sweep(ctx, publisher.SweepRequest{
    Owns: func(t publisher.ConfigTopic) bool {
        return strings.HasPrefix(t.NodeID, myNamespace)
    },
})
```

Four rules it encodes:

- **Retract first, publish second.** While a per-entity config is retained,
  Home Assistant refuses the bundle's component with the same platform and
  discovery id (the topic's node id and object id; the node id and the
  component key in a bundle). That costs this component, not the bundle, and
  the refusal is a `WARNING` in its log and nothing else. It is symmetric, so
  the rollback needs the same care.
- **The dedup store holds the bytes, not a digest** — the birth resync
  replays them. The gate over them is per connection, not per process: see
  `Runtime.Reset` and `publisher.Generational` below.
- **The sweep recognises the device form as well.** Matching only
  `<prefix>/<platform>/<node>/<object>/config` makes every
  `<prefix>/device/<node>/config` invisible, and a broker keeps those forever.
- **A will nobody reads is no will at all.** `Will()` returns the same topic
  and payloads `AnnounceOnline`/`AnnounceOffline` use, so the two halves
  cannot drift apart.

### Way back to an older release

The documents are on the broker, so a backup of the bridge alone does not take
them back:

- To a release with one config per entity: Home Assistant refuses these while
  the device document is retained, and the entities keep the newer document.
  Clear it by hand first (an empty retained message on
  `<prefix>/device/<node>/config`). Names, areas and history are kept, because
  Home Assistant keeps the registry entries by `unique_id`.
- To an older release that also publishes device documents on the same topic:
  it overwrites the newer one. Components only the newer release had stay as
  dead entities up to Home Assistant 2026.12 and are removed from 2027.1 on.

## The runtime layer

`Runtime` publishes discovery. The types below publish and read what is not
discovery, and they are separate because they own different trees and must be able
to fail apart: `Runtime` writes under the discovery prefix, which is Home
Assistant's; the rest write in the consumer's own.

| | |
| --- | --- |
| `StatePublisher` | retained entity state, deduped against the last value, with an eviction index and an acknowledgement-latency summary |
| `CommandRouter` | the command topics the configs advertise — subscribe, route, dispatch off the read loop, resubscribe |

Device and self availability are retained state like any other: a second
`StatePublisher` writes `online`/`offline` on
`layout.Availability(publisher.DeviceSlot(dev, e))` (`ParentSlot` for the
parent level, `SelfAvailabilityPayload` for the self level), so the topic is
the one the config names and the gate flips only on transitions.

The composition root wires them all onto one client. `topic.Layout` is named
**once**: everything that has to agree about a topic derives it from that one
value, because the alternative is an entity permanently `unknown` with a valid
config and a valid value on the broker and nothing on the wire naming the
mismatch. `publisher/example_runtime_test.go` is this snippet compiled.

```go
layout := topic.Default{Root: "daikin"}
dctx := discovery.StdContext{Layout: layout, Namespace: "daikin", Lang: "en"}

client := mqtt.NewTCPClient(mqtt.TCPConfig{BrokerURL: url, ClientID: "go-daikin2mqtt"})
breaker := mqtt.NewBreaker(client, mqtt.BreakerConfig{}) // publish through it, subscribe around it

run := publisher.New(gomqtt.Split(breaker, client), publisher.Config{
    StatusTopic: layout.Bridge(), // the will's topic, and one entities reference
})
defer run.Close()

state := publisher.StateFor(run, publisher.StateConfig{Encoding: dctx.Encoding()})
avail := publisher.NewStatePublisher(gomqtt.Transport(client), publisher.StateConfig{})
router := publisher.NewCommandRouter(gomqtt.Transport(client), publisher.CommandConfig{
    Lifecycle: ctx, // process-lifetime, NOT Start's ctx — see the field
})
_ = router.Handle("daikin/+/+/+/set", func(ctx context.Context, cmd publisher.Command) {
    // cmd.Wildcards carries the coordinate; a worker goroutine, not the read loop
})
```

Command filters must not overlap unless the transport can say which
subscription a delivery arrived for. A broker sends one copy per matching
subscription, so a client that re-matches each copy against its whole filter
list runs a handler twice per published message — measured against Mosquitto
2.1.2 on both dialects, with nothing in any log. `gomqtt.Transport`
implements `publisher.AttributingSubscriber`, which subscribes with an MQTT
5.0 Subscription Identifier and lets the router accept a general shape
alongside a stricter special case:

```go
_ = router.Handle("daikin/+/+/+/set", generic)            // the shape
_ = router.Handle("daikin/+/+/fan_mode/set", fanModeOnly) // wins its topics
```

Exactly one handler still runs per message, and the routes go out most
specific first so a command delivered while the subscriptions are still
being registered reaches the route that owns it rather than being dropped.

On MQTT 3.1.1 there is no property block to carry an identifier, and where
that is reported depends on which constructor the client was wrapped in.
`gomqtt.Transport` implements `AttributingSubscriber` whatever the wrapped
client is talking — a Go type cannot carry a value's protocol version — so
the overlapping pair is accepted at `Handle` on both dialects and a v3.1.1
link is caught at `router.Start`, which fails with
`ErrAttributionUnavailable` rather than falling back to a delivery it cannot
attribute. A consumer that pins `mqtt.ProtocolV311` should wrap its client
with `gomqtt.TransportV311` (or `gomqtt.SplitV311`) instead: that adapter
claims neither MQTT 5.0 capability, so the overlap is refused where a
composition root can act on it, with `ErrAmbiguousRoutes` wrapping
`ErrAttributionUnavailable`.

Boot, in this order — availability first so nothing is briefly claimed
available on stale data, discovery before state, the sweep last:

```go
_ = run.AnnounceOnline(ctx)
_, _ = avail.Publish(ctx, layout.Availability(publisher.DeviceSlot(dev, power)), []byte("online"))
_, _ = run.PublishBundle(ctx, bundle)
_, _ = state.PublishValue(ctx, layout.State(stateSlot), 420, true)
_ = router.Start(ctx)
_ = run.WatchBirth(ctx)

// Run every topic this process publishes past the router once, and fail the
// boot. A broker fans a client's own publishes back to it, so a state topic a
// command filter matches is the process commanding itself on every report.
readable, _ := publisher.BundleStateTopics(bundle)
if err := router.CheckDisjoint(append(readable, layout.Bridge())...); err != nil {
    return err
}

// AFTER the boot snapshot, never before it. SelfClaimed scopes the pass to
// what this process published, which no sibling instance can forge.
_, _ = run.Sweep(ctx, publisher.SweepRequest{SelfClaimed: true})
```

Reconnect restores all four, and they are not interchangeable:

```go
lc.OnConnect(func(ctx context.Context) {
    breaker.Reset()             // the drop may have opened it: "online" would be refused
    _ = run.AnnounceOnline(ctx) // log the errors of this hook; none of its steps is repeated before the next connect
    run.Reset()                 // its memos describe the connection that just died
    _, _ = run.PublishBundle(ctx, bundle) // every device; finishes a migration the drop cut off, which Republish does not
    _, _ = run.Republish(ctx)   // makes up removals that failed during the outage
    avail.Reset()               // the gate still believes every device is online
    _, _ = avail.Publish(ctx, layout.Availability(publisher.DeviceSlot(dev, power)), []byte("online"))
    _, _ = state.Republish(ctx) // a broker back without a persistent retained store
    _ = router.Resubscribe(ctx)
})
```

Removing a device clears all three trees, config first:

```go
_ = run.Retract(ctx, bundle.Topic(run.Prefix()))
_ = avail.Evict(ctx, layout.Availability(publisher.DeviceSlot(dev, power)))
slot := publisher.DeviceSlot(dev, power) // carries the scope, where there is one
_, _ = state.EvictPrefix(ctx, layout.State(model.Slot{Address: slot.Address, Scope: slot.Scope}))
```

A removal the broker did not accept is made up by the next `Republish` of the
same `Runtime` and `StatePublisher`. A consumer that builds a new `Runtime` per
connection keeps the topics `Retract` failed for and retracts them again.

Seven more facts it encodes, each measured:

- **A `Runtime` is a statement about one connection.** Everything it remembers
  is about what a broker holds, and at QoS 0 a successful publish only means
  the bytes reached a socket. The consequence, as measured on a connection
  cut during a migration: a round of retractions was flushed to the dying
  connection and memoised as done, so the retry after the reconnect re-sent
  `retractions re-sent = 0, document published = true, configs still
  retained = 1` — and Home Assistant answers that with one WARNING from
  `mqtt.entity` about a conflicting discovery message, and no entities.
  Rebuild the runtime per connection (a `func() *publisher.Runtime` factory
  called from the connect hook), or call `run.Reset()` there, or implement
  `publisher.Generational` on the transport and it happens by itself.
- **A sweep's ownership rule can be safe by construction.**
  `SweepRequest.SelfClaimed` scopes a pass to the topics this process has
  itself published. A rule keyed on a payload field such as `state_topic`
  does not reach a `button` or `climate` payload, which carries none (24 of
  264 configs of one bridge, measured on 2026-09-13); falling back to a
  shared prefix for those takes in a sibling instance's entities. The cost
  is stated rather than hidden: a claim list cannot clear what an *earlier*
  process left behind.
- **`Reset` before the availability republish, or the fleet is lost.** The
  gate suppresses a flip it thinks the broker already has. A broker back
  without a persistent retained store holds nothing, and every entity then
  sits unavailable until the daemon restarts.
- **The config retraction goes first.** Clearing availability first only makes
  the entity unavailable for the moment in between, which an operator watching
  a restart reads as a fault.
- **A retained `online` outliving its device is a ghost.** Home Assistant
  subscribes to the availability topics its configs name
  (`mqtt/entity.py:725-742`), so a later config that names this one again is
  available at once, whether or not the device is there. Retracting the
  discovery config does not clear it — the two live in different trees.
- **Command handlers do not run on the read loop.** `go-mqtt` delivers inline
  on the goroutine that also decodes PUBACK, so a handler that publishes waits
  for an acknowledgement only that goroutine could deliver. The router owns
  workers for exactly this.
- **State is retained, commands are not, and a retained command re-fires.**
  Home Assistant publishes a command retained only where the config sets
  `retain`; somebody's `mosquitto_pub -r` does it too, and the broker replays it on every resubscribe.
  `CommandConfig.DeliverRetained` is off by default.

## Checking a live deployment

Two tools read a capture rather than a broker — subscribing needs credentials,
a network path and a transport dependency this module does not have.

Build them first — they are not committed, and neither is any other binary:

```sh
make tools                   # -> bin/hacheck, bin/hadoctor
# or: go install sukramj.dev/go-hamqtt/cmd/hacheck@latest
```

```sh
mosquitto_sub -h broker -t '#' -v -W 5 | <to-ndjson> > capture.ndjson
bin/hacheck  < capture.ndjson    # one payload at a time, against the platform schemas
bin/hadoctor < capture.ndjson    # the whole capture at once
```

`hacheck` answers "is this payload legal", plus two wiring questions a
single config can answer: an availability topic inside Home Assistant's own
discovery tree (a legal key and a legal topic, in a tree that is not the
consumer's) and a command topic the same config also tells Home Assistant to
read.

`hadoctor` answers the questions that only exist between payloads:

| | |
| --- | --- |
| `form-conflict` | one `unique_id` retained in **both** discovery forms — Home Assistant refuses the later one, with a line in its log and nothing else |
| `malformed-config` | a config payload that is not a JSON object |
| `ignored-config` | a config on a topic Home Assistant never reads |
| `command-echo` | a command topic something in the capture also publishes |
| `dead-availability` | an availability topic that carries nothing |
| `dead-state` | a state topic that carries nothing |
| `no-availability` | an entity that declares none at all |
| `orphan-availability` | a retained availability marker no config names — the ghost |
| `migration-request` | a retained discovery migration request |

`no-availability`, `orphan-availability` and `migration-request` are
advisory; everything else sets exit 1. A missing declaration breaks nothing
yet; a capture cannot decide ownership of an orphan, since a shared broker
legitimately carries other integrations' unreferenced markers; and a
migration request is not a defect.

## Design rules worth knowing

**The model never builds a topic.** It addresses datapoints by coordinate and
asks a `discovery.Context` for the string. That one indirection is what lets
the consumers, each with its own topic schema, share one model — and it is enforced
structurally: `topic` is a package below `discovery`, and nothing in `model`
imports it.

**One precedence rule.** `Description → enricher chain → default projection →
Builder → Extra`, later winning. There is no "frame wins" versus "projection
wins"; there is only "later wins".

**Capability interfaces are the extension mechanism.** Not implementing one is
the opt-out, so adding a capability is additive by construction — which matters
when the consumers (nine on 2026-11-30) pin the module. `Commander`, `Suppressor`, `Deriver`,
`OriginPolicy`, `EntitySource`, `Enricher`, `discovery.Builder`.

**Validation is not optional.** Home Assistant reports a refused document or
entity only in its own log — nothing on the wire — so an invalid payload is
indistinguishable, from the bridge, from a bridge that never spoke. What to do
with a finding is the next section.

## Validation and containment

Home Assistant does not refuse a device document because one of its
components is wrong. Read at core 2026.12.4 (whose schemas are built with
`probatio`; the classes were last exercised against real schemas at
2026.10.0b2, see the header of `discovery/inspect.go`):

| Home Assistant refuses… | for | where (`homeassistant/components/…`) |
| --- | --- | --- |
| the **whole document** | a `device` block without identifier or connection; a missing or malformed `origin` block; a malformed document-level shared option (availability, `state_topic`, `command_topic`, `qos`, `encoding`, `message_expiry_interval`); a component without `platform`, or with one that is not MQTT-capable; a component on an entity platform without `unique_id`; duplicate component or child-device ids, malformed `child_devices`, an unknown key at the document's top level or in its `device`, `origin` or child-device blocks, and neither `components` nor `child_devices` | `mqtt/schemas.py:133-140`, `:193-221`, `:261-279`, `:297-350`, applied in `mqtt/discovery.py:364-373` |
| **one entity** | everything its platform schema rejects: a missing required key, an undeclared device class, a sensor unit its device class does not allow, `options` without `device_class: enum`, a number step below 0.001 or min > max, `entity_category: config` on a sensor or binary sensor, … | `mqtt/entity.py:395-440`; `entity_category`: `mqtt/util.py:355-367` (used at `mqtt/sensor.py:90`, `mqtt/binary_sensor.py:63`) |
| **nothing** — it strips the key | an unknown key of a component, also inside its `availability` entries | the platform schemas are `extra=REMOVE_EXTRA` (e.g. `mqtt/sensor.py:168-171`); vacuum's keeps the key and nothing reads it |
| **nothing** — it logs | a state class impossible for the sensor's device class | `sensor/entity.py:547-572` |

Three entry points follow from that:

- **`discovery.Validate`** — unchanged, and guaranteed unchanged: against one
  go-ha-catalog version it returns what the v0.36.0 code returns, which a
  test checks against the frozen implementation; a catalog bump can move it.
  Its verdict is all or nothing and stricter than Home Assistant: it treats
  every finding as a reason to refuse the document, and it counts stripped
  keys and the state-class warning as issues. A consumer that withholds the
  document on any `Validate` error withholds every entity of the device for
  a finding that costs Home Assistant one entity, or none.
- **`discovery.Inspect(b, opts) Findings`** — every finding with its `Scope`
  (`document` or `component`), the component key it is attributed to, a
  stable `FindingKind`, a `Severity` (`error`: Home Assistant refuses the thing
  in scope; `warning`: it accepts it and strips, rewrites or logs), the
  offending keys, and whether the warning is strippable. It also checks rules
  `Validate` never did, among them entity category per platform, number bounds, a sensor
  unit against its device class and state class, a non-numeric sensor with a
  unit, `last_reset_value_template`, and availability entry keys. Each
  `FindingKind` constant documents its classification and core reference.
- **`discovery.Contain(b, opts) *Containment`** — the document Home Assistant
  would accept: components with an error are withheld and reported, the rest
  published; an unusable `configuration_url` or `support_url` is dropped and
  reported; `StripWarnings` removes strippable keys; the document is
  unpublishable (`Err()` matches `ErrUnpublishable`) only for an error on its
  own keys, or when nothing is left. `publisher.Config.Contain` applies it
  inside `Runtime.PublishBundle`, opt-in.

**A withheld component is not a removed one.** Up to Home Assistant 2026.12
omitting a key from a device document leaves the entity as it was; a tombstone —
the platform-only entry `RemoveComponents` writes — deletes it with its registry
entry. Home Assistant 2027.1 (read at 2027.1.0b0, core #189762) removes an
omitted component as well. The contained bundle records what it withheld in `Bundle.Withheld`,
`Remove`/`RemoveComponents` skip those keys, and `Bundle.KeepSet()` counts them
as declared. The order:

```go
contained := discovery.Contain(rendered, opts)       // 1. contain
b := contained.Bundle
b.RemoveComponents(prev, gone(prev, b)...)           // 2. tombstone what left; withheld keys are skipped
_, err := run.PublishBundle(ctx, b)                  // 3. publish; the sweep spares withheld per-entity configs
prev = b.KeepSet()                                   // 4. NOT b.Components
```

Steps 1 and 2 may be swapped. What withholding costs: an entity Home Assistant
already had keeps its last good config until Home Assistant restarts, and is
then not rediscovered until a document carrying it again is published. On Home
Assistant 2027.1 it is gone at once; its entity id, name and area come back with
a later document that carries the same unique id.

## Composite entities

The hard case, and the one the design is measured against: a `climate` entity
consumes seven datapoints and must hide the sensors and selects a catalog also
produced for them. It needs no special case in the pipeline — three capability
interfaces cover it:

```go
func (c *Climate) Suppresses() []string { return []string{"mode", "fan_mode", "power", …} }

func (c *Climate) BuildDiscovery(ctx discovery.Context, comp *discovery.Component) error {
    comp.Fields = discovery.ClimateFields{
        ModeStateTopic:   ctx.StateTopic(c.mode),   // asks; never formats
        ModeCommandTopic: ctx.CommandTopic(c.mode),
        …
    }
    return nil
}

func (c *Climate) Derive(states map[string]model.State) (model.State, bool) { … }
```

Suppression hides the **entity**, not the **datapoint**: the suppressed slots
keep publishing, because the composite's own discovery points at those topics.

## State encoding

State topics carry a JSON envelope by default —
`{"value": …, "available": …}` — and components reference it
with a value template. Of the three encodings it is the one that carries per-datapoint
availability, which is what `model.LevelSelf` resolves against; the alternative
needs a second topic per datapoint.

`RawEncoding` publishes the bare value instead, for a broker other tools read
directly.

`StatusObjectEncoding` publishes the mqtt-smarthome status object, see below.

## The mqtt-smarthome 2.0 convention

The module supports the convention of openccu-loom ADR 0083, the
[mqtt-smarthome 2.0](https://github.com/mqtt-smarthome/mqtt-smarthome/blob/master/SPEC.md)
topic convention. Everything for it is additive and opt-in: a consumer that
changes nothing publishes the same bytes as before.

| Piece | What it does |
| --- | --- |
| `topic.SmartHome` | `<name>/status/<item…>`, `<name>/set/<item…>` (same item path), `<name>/meta/<item…>`, `<name>/status/<scope…>/<uid>/online`, `<name>/connected`, `<name>/info`, `<name>/maintenance/…`; pulses as non-retained status items. `NewSmartHome` validates the name (spec §3); `NewSmartHomeMultiLevel` keeps a deliberate `home/loom` and reports it non-conformant |
| `topic.SmartHomeLayout` | the capability the rest of the module reads to switch vocabulary. A wrapping layout forwards `Connected`, `Info` and `Maintenance`, or embeds `SmartHome` |
| `discovery.StatusObjectEncoding` | `value_template` reads `value_json.val`; `binary_sensor`/`switch` read `{{ value_json.val \| lower }}` (declare `payload_on: "true"`); labelled enums get the `EnumTemplates` pair on the `val` field. Availability becomes `<name>/connected` (available at ≥ 2, `ConnectedAvailability` for ≥ 1) plus the device's `online` item, four keys per entry, never `availability_template` |
| `StatePublisher.PublishStatus` / `PulseStatus` | `{"val","ts","lc"}` in integer ms with one `StateConfig.ExtensionKey`; dedup on `val` and the extension, never `ts`; `lc` moves only with `val`; `Republish` re-sends the cached object unchanged; QoS 0 by default under this encoding; `StateConfig.Clock` for tests |
| `Runtime.SetConnected` | `<name>/connected`: the will and `AnnounceOffline` write `0`, `AnnounceOnline` republishes the current level, which starts at `1` until the consumer says its upstream is usable |
| `CommandRouter.HandleSet`, `CommandConfig.NormalizeSet` | `set` per spec §5.3: `{"val": x}` as `x`, other JSON as parameters, empty payloads dropped, malformed JSON logged at warn; `SetValue.Bool`/`Number`/`Enum` for the conversions |
| `topic.FunctionHA`, `SmartHome.HA`, `topic.IsReservedFunction` | the adapter function `<name>/ha/<item…>` for Home-Assistant-native documents that cannot be templated onto `status`/`set`. `IsFunction` deliberately does not report it — a consumer refusing an operator identifier that `IsFunction` accepts would otherwise stop starting for a site literally named `ha`; new guards call `IsReservedFunction` |
| `discovery.StatusAttributesTemplate` | `{{ value_json.val \| tojson }}`: a status object's value as an entity's attributes |
| `StdContext.AvailabilityFrom`, `discovery.BindingSlot` | `Availability` with the device level resolved from the entity's binding (or any slot) instead of the device UID, for a tree that keys `online` on the bare serial or MAC |
| `Instance` | retained `<name>/info` (`name`, `version`, `spec`, `go`, `host`, `pid`, `started`, `maintenance`, project fields — static `Extra` and per-render `ExtraFunc`), `maintenance/set/loglevel`, `maintenance/set/restart` (any non-retained payload, empty included, as a management tool such as hobbyquaker/she may send it; only when `Supervised` answers true), the project's own `maintenance/set/<key>` commands (`Commands`, such as a bridge's `report`), the project's own retained `maintenance/<item>` documents (`PublishMaintenance`, such as `maintenance/report`), retained `maintenance/stats` every 60 s with `rss` always present (`/proc` on Linux, the Go runtime's mapped memory elsewhere) |

The device's `online` item is a status item like any other, so it is written
with `PublishStatus`; an `online`/`offline` marker would not match what
the config reads. `publisher/example_smarthome_test.go` is this snippet compiled.

`publisher.DetectSupervised("MTEC_SUPERVISED")` is a ready-made `Supervised`
answer: the named variable decides when set (`1`/`true` or `0`/`false`),
otherwise Kubernetes or a container counts as supervised. A container
without a restart policy is a false positive; setting the variable to `0` is
the operator's way out. A systemd unit does not count by itself, because
`Restart=on-failure` does not start a process again that ended cleanly: use
`Restart=always` together with `Environment=MTEC_SUPERVISED=1`.

```go
layout, err := topic.NewSmartHome("daikin") // refuses / + # and empty names
dctx := discovery.StdContext{Layout: layout, Namespace: "daikin", Enc: discovery.StatusObjectEncoding}

run := publisher.New(tr, publisher.Config{Layout: layout}) // will: daikin/connected = 0
state := publisher.StateFor(run, publisher.StateConfig{Encoding: dctx.Encoding()})
router := publisher.NewCommandRouter(tr, publisher.CommandConfig{Lifecycle: ctx})
inst := publisher.NewInstance(tr, publisher.InstanceConfig{
    Layout: layout, Name: "go-daikin2mqtt", Version: version,
    SetLogLevel: publisher.LevelVarSetter(&logLevel),
    Supervised:  publisher.DetectSupervised("DAIKIN_SUPERVISED"), // false: restart is refused at warn
    Shutdown:    stop,       // publishes connected 0, exits 0
})
_ = router.HandleSet(layout.Name()+"/set/+/+/power", func(ctx context.Context, cmd publisher.Command, v publisher.SetValue) {
    on, err := v.Bool() // true/false, 1/0, on/off, yes/no
})
_ = inst.Register(router) // <name>/maintenance/set/#
go inst.RunStats(ctx)

// on every (re)connect, with the breaker, documents and commands as above
_ = run.AnnounceOnline(ctx)
_ = inst.AnnounceInfo(ctx)
run.Reset()
_, _ = run.PublishBundle(ctx, bundle) // every device
_, _ = state.Republish(ctx)

_, _ = run.SetConnected(ctx, discovery.ConnectedOperational) // upstream usable
_, _ = state.PublishStatus(ctx, layout.State(slot), publisher.Observation{Value: 21.5})
_, _ = state.PublishStatus(ctx, layout.Availability(slot), publisher.Observation{Value: true})
```

A consumer whose item tree is not the slot's scope/address/channel/bucket/path
order embeds `topic.SmartHome` and overrides `State` and `Command` with its own
item path through `Status(item…)` and `Set(item…)`. Those helpers make every
segment topic-safe, wildcards included, so a subscription filter is spelled
from `Name()`.

## Security and trust

**Trust model.** The consuming bridge and its configuration are trusted,
including the device data it hands to `model` and `discovery`. The broker
and every client that can publish to a topic the runtime subscribes to are
not, and neither is a capture fed to `hacheck` or `hadoctor`. What arrives
from them is peer data:

- a command payload and its topic, as a `CommandRouter` handler receives
  them in `publisher.Command` — validate before acting on it;
- a config under the discovery prefix, and with it the body a
  `SweepRequest.Inspect` callback receives — written by whoever could
  publish there, not necessarily by this bridge;
- the birth message on Home Assistant's status topic;
- a maintenance request (`loglevel`, `restart`, and a project command
  from `InstanceConfig.Commands`, whose payload its handler receives).

**Broker ACL.** Who may publish where is what keeps that peer data honest,
so a deployment restricts publishing on these topics:

| Topic | May publish |
| --- | --- |
| the bridge's command topics: `<root>/…/set` with `topic.Default`, `<name>/set/…` with `topic.SmartHome` | Home Assistant and the clients meant to control the devices |
| `<name>/maintenance/set/#` | operator tooling only |
| the birth topic, `Config.BirthTopic` (`homeassistant/status` by default, whatever the prefix) | Home Assistant only |
| the discovery prefix, `<prefix>/#` | the bridge and Home Assistant |
| the bridge's own state, availability and `info` topics | the bridge only |

Report a vulnerability privately, see [SECURITY.md](./SECURITY.md).

## Testing

```sh
make check        # vet + fmt-check + lint + race tests
make cover-check  # per-package coverage gate (COVER_MIN=80)
```

`publisher/conformance*_test.go` is the layer's own contract: one in-memory
broker with discovery, state, commands and availability driven together,
asserting the invariants no single plane can check alone — that the
`state_topic` a config advertises is the topic the state plane writes, that
the `command_topic` is the one the router subscribes, that state and command
topics stay disjoint fleet-wide, that a reconnect restores every tree, and
that a removal leaves no retained ghost. A mismatch in any of them is invisible
to both planes' own tests and produces an entity that never works, with
nothing on the wire naming the cause.

## License

MIT. Files with portions of another project name it in their head; see
[`THIRD-PARTY-NOTICES.md`](THIRD-PARTY-NOTICES.md).
