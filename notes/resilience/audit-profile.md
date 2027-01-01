# Resilience profile

What a resilience audit of this module starts from. It is the input of the
owner's `resilience-audit` method, which several repositories share and which
is kept outside this one. The page describes structure, promises and
decisions. It never names an open finding.

go-hamqtt is a library without a process. "State" is what it keeps in memory or
on the broker; "events" are what it promises the host to survive. "Not stated"
means that neither the documentation nor the code answers the question. Read at
v0.46.0, which builds on go-mqtt v1.10.0; connection and session are described
in that module's profile.

## What a user would lose

Home Assistant knows a device only through what this module leaves on the
broker. If a discovery document is wrong or missing, the entities disappear or
stay unavailable. If a `unique_id` changes, Home Assistant creates new entities
and the old names, areas, history and automations no longer fit. If a command is
handled twice or late, a device switches when nobody asked for it.

## State

| State | Where it is kept | Written when | Can it be recreated | Version mark | Code |
| --- | --- | --- | --- | --- | --- |
| Discovery documents: one per device (`<prefix>/device/<node>/config`) or one per entity, with or without node id | broker, retained | at boot, on a change, at a Home Assistant birth, on reconnect | yes, by the host | none | `PublishBundle`, `PublishComponent` in `publisher/publisher.go` |
| States and status objects | broker, retained | when the value changes, on reconnect | yes, by the host from its devices; the time of the last change (`lc`) starts again with the process | none | `StatePublisher` in `publisher/state.go`, `publisher/status.go` |
| Bridge and device availability | broker, retained; the bridge topic is also the last will | on connect, on a change, on a clean stop | yes | none | `AnnounceOnline`, `AnnounceOffline`, `SetConnected`, `Runtime.Will` |
| Info and statistics documents | broker, retained | on connect; statistics every 60 s | yes | none | `Instance` in `publisher/instance.go` |
| What was published, seen and claimed | memory of `Runtime` and `StatePublisher` | on every write | yes, by publishing again | none | `publisher/publisher.go`, `publisher/state.go` |
| Waiting commands | memory of `CommandRouter` | on arrival | no | none | `publisher/command_pool.go` |
| Entities and devices, keyed by `unique_id` and device identifiers | Home Assistant | by Home Assistant, from the discovery document | with new ids only as new entities | belongs to Home Assistant | `UniqueID`, `NodeID`, `ObjectID` in `discovery/naming.go` |

The ids come from `topic.Slug` over namespace, device id and entity key. The
namespace must be a constant of the bridge. The module writes no file.

## Supported upgrades

| From | To | Way back | Where it is promised |
| --- | --- | --- | --- |
| any v0.x | later v0.x: a minor release may break the API, with a migration note; pin an exact version | not stated | `README.md`, `CHANGELOG.md` |
| `topic.Slug` up to v0.2.0 (hyphen became `_`) | since v0.3.0 the hyphen stays; the result is now frozen | not stated | `CHANGELOG.md` 0.3.0; `Slug` doc; `TestSlugIsUnchanged` |
| One document per entity on the broker | one document per device: the old forms are cleared first, then the new one is published | `PublishComponent` clears the device document and publishes per entity | `Runtime` docs |
| Per-entity topics without node id | since v0.27.0 the host names the old form in `Config.LegacyEntityTopics`; this replaces the default form | as above | `CHANGELOG.md` 0.27.0; `LegacyTopicFunc` doc |
| Topics with control characters, before v0.42.0 | `topic.Safe` replaces them; a topic under the old spelling needs a sweep | not stated | `CHANGELOG.md` |
| Sweep rule written for a version before v0.29.0 | the rule is now also asked about topics without a node id; read it again before the upgrade | not stated | `ParseConfigTopic` doc |

The oldest version whose retained documents are supported: not stated. A promise
that a release keeps every `unique_id` and topic, beyond the freeze of `Slug`:
not stated.

## Decided by the owner

Decided on 2027-01-01. Where a table on this page says "not stated" on one of these
points, the documentation does not state it yet and this decision counts.

- **Upgrade:** from every release. Versions may be skipped. A step by hand is allowed
  where the documentation names it, for example a renamed option.
- **Way back:** only with a copy made before the update. An older release must not
  silently damage newer data. Ways back that are already documented stay valid.
- **Power cut, full disk, missing peer:** what was confirmed stays, files stay
  readable, and the service goes on without a person or a restart. A library
  must make this possible for its host.

## Dependencies

| Needs | If it is gone at start | If it goes while running | Code |
| --- | --- | --- | --- |
| Broker, through the host's `Transport` | publishes return an error; a failed `CommandRouter.Start` can be tried again, and `Resubscribe` and `AnnounceOnline` make up a failed `Start` and `WatchBirth` | a failed write is sent again by the next publish or `Republish`, a failed removal by the next `Republish`; the host restores everything in its connect hook | `publisher/`, `publisher/gomqtt/` |
| Home Assistant | documents and states wait on the broker | its birth message starts a replay of the discovery documents, not of the states; births within `BirthCooldown` (10 s) become one more replay | `WatchBirth` in `publisher/birth.go` |
| The device side of the bridge | the host reports it with `SetConnected` and device availability | as at start | `publisher/birth.go` |
| A supervisor that starts the process again | a restart command is refused unless `Supervised` is set | as at start | `DetectSupervised` in `publisher/supervised.go` |

## Promises

| Event | What the documentation promises | Where |
| --- | --- | --- |
| Reconnect | discovery, availability, states and commands come back if the host runs the documented steps; a `Runtime` is valid for one connection: build it again, call `Reset`, or use a transport that implements `Generational` (the shipped `gomqtt` adapters do not) | `README.md`, "Reconnect restores all four"; `Runtime` doc |
| Broker came back without retained data | the replay writes it again | `README.md` |
| Process dies | the will marks the bridge offline, on the topic that the discovery documents name | `Runtime.Will` doc |
| Clean stop | the host calls `AnnounceOffline`, because no will is sent | `AnnounceOffline` doc |
| Old form cannot be cleared | the new document is not published, and the error is returned | `PublishBundle` doc |
| Entity or device removed | the host retracts it; nothing stays retained | `README.md` |
| Leftovers of an earlier process | `Sweep` after the boot snapshot, with the host's ownership rule; `SelfClaimed` covers only topics of this process | `SweepRequest` doc |
| Retained command | not delivered, unless `DeliverRetained` is set | `CommandConfig` doc |
| Too many commands | refused, counted in `Dropped` and logged; order is kept per topic | `CommandConfig` doc |
| Stop with commands waiting | they run with a live context for up to `StopDrain` (5 s), then the rest is dropped and counted; a handler that hangs is left behind a second later with `ErrHandlerRunning` | `CommandRouter.Stop` doc |
| Months of running | log limits start anew after an hour | `noiseBurst` in `publisher/peer.go` |

## Growth

| What grows with time or use | Limit | Code |
| --- | --- | --- |
| Commands waiting, per worker (8 by default) | 1024 commands and 4 MiB | `MaxQueued`, `MaxQueuedBytes` |
| Remembered documents and states | one per topic, until `Retract`, `Evict` or `Forget` | `Runtime`, `StatePublisher` |
| Claims of discovery topics | one per distinct topic ever published; a new `Runtime` starts empty | `Claimed` in `publisher/publisher.go` |
| Write stamps of state topics | one per topic ever written; `Evict` keeps it, `Forget` removes it | `StatePublisher.writes` in `publisher/state.go` |
| Documents seen in one sweep or snapshot | 65536 | `Sweep` in `publisher/sweep.go` |
| Retained topics on the broker | the host's; cleared by `Retract`, `Evict` and `Sweep` | `publisher/` |

## Checks that already run

All tests use a broker written for the tests, in memory. None was found that
uses a real broker or Home Assistant, or that runs for hours.

| Check | Covers | Does not cover |
| --- | --- | --- |
| `test` job: `TestConformanceReconnectRestoresEveryPlane` | the broker loses everything; the documented steps, without `Runtime.Reset`, bring the same set of topics back | the payloads; a publish that fails during the replay |
| `test` job: `TestTheRetractionsAreReSentAfterAReconnect` | a migration cut by a lost connection, with a transport that implements `Generational` | the `gomqtt` adapters |
| `test` job: `TestPublishBundleRetractsTheStatedLegacyForm`, `TestPublishBundleAbortsOnFailedRetraction` | the order and the abort of the move to the device document | documents that an older release really wrote |
| `test` job: `TestSlugIsUnchanged`, `TestValidateIsUnchanged` | fixed results of `Slug`; `Validate` against a frozen copy of its older code | whole ids, topics and documents over a release |
| `test` job: `TestConformanceBirthReplaysDiscoveryAndNotState`, `TestBirthReplayRestsForTheCooldown` | the replay after a birth, and its pause | how Home Assistant reacts |
| `test` job: `TestCommandQueueIsBoundedAndCounts`, `TestStopDrainsOnABudget`, `TestCommandRouterFailedStartReclaimsItsWorkers` | limits, stop and failed start of the command queue | |
| `test` job: `publisher/resilience_recovery_test.go`, `publisher/resilience_shutdown_test.go` | failed publishes, subscribes and removals during an outage; drain with an ended lifecycle; a handler that never returns | a real broker |
| `lint`, `cover-check`, `vuln`, `fuzz-smoke` jobs | static checks, coverage gate, known vulnerabilities, short fuzz runs | behaviour in an outage or an upgrade |

## Accepted by decision

| Limit | Where it is recorded |
| --- | --- |
| `Slug` can give two inputs the same id; it is not changed, because Home Assistant has no migration for ids | `Slug` doc |
| Waiting commands have no maximum age; the handler can read `Command.Received` | `Command` doc |
| `lc` starts again with the process | `PublishStatus` doc |
| A short sweep window only leaves leftovers for the next start | `SweepRequest` doc |
| A component a document omits is removed by Home Assistant from 2027.1 on; no last good version is kept | `discovery.Contain` doc |
| The old configs are cleared before it is known that a document fits the broker's packet limit | `PublishBundle` doc |
| `Republish` does not finish a migration; the host calls `PublishBundle` after `Reset` | `README.md`, `Runtime` doc |
| A failed removal is forgotten with its `Runtime` | `Retract` doc |

## Slices

| # | Slice (event, process) | Files | Catalogue topics | Last audit |
| --- | --- | --- | --- | --- |
| 1 | Upgrade of a bridge, and the way back, with retained documents of the older version on the broker | `publisher/publisher.go`, `publisher/topic.go`, `publisher/sweep.go`, `topic/`, `discovery/naming.go`, `discovery/render.go` | A, L | |
| 2 | The broker or Home Assistant restarts, bridge process | `publisher/publisher.go`, `publisher/birth.go`, `publisher/state.go`, `publisher/status.go`, `publisher/gomqtt/` | E, I, J, L | |
| 3 | Start, stop and commands under load, bridge process | `publisher/command.go`, `publisher/command_pool.go`, `publisher/instance.go`, `publisher/supervised.go` | D, G, H | |
| 4 | Months of running while devices come and go, bridge process | `publisher/publisher.go`, `publisher/state.go`, `publisher/sweep.go` | F, L | |
