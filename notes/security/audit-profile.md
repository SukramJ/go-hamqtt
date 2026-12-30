# Security audit profile

What a security audit of this library starts from. It is the input of the
owner's `security-audit` method, which several repositories share and which is
kept outside this one. The page describes structure, assumptions and decisions.
It never names an open finding.
Report a vulnerability as [SECURITY.md](../../SECURITY.md) says; the trust model
and the broker ACL are in the README's "Security and trust" section and are not
repeated here.

go-hamqtt is a library with two command line tools. "Entry points" are the
functions that take data from the broker, and an "attacker" is whoever can send
it through a consumer (openccu-loom, the `go-*2mqtt` bridges, go-ha2fabric).

## What is worth protecting

1. **Command routing.** A message must reach the handler of its topic, once, and
   a retained or replayed command must not act unasked.
2. **The discovery tree of Home Assistant.** The library deletes retained
   configurations; it must delete only what the consumer owns.
3. **Topic structure.** A name of a device or a user must not leave its level.
4. **Availability of the consumer process**, restart on request included.
5. **The terminal and the machine** of whoever runs the tools on a capture.

## Attackers

| Attacker | Has | In scope |
| --- | --- | --- |
| Client on the broker | may publish to a topic the library subscribes to | yes, the reference attacker, within the ACL table of the README |
| Compromised broker | every message, any order, any flag | yes for crashes and resource use |
| Text from outside | names of devices, rooms and users that become topics, identifiers and templates | yes, although the consumer hands them over |
| Author of a capture file | the file read by `hacheck` or `hadoctor` | yes |
| The consuming program | configuration, handlers | no, but a trap in the interface is a result |

## Entry points

| Entry point | Default | Protection | Code |
| --- | --- | --- | --- |
| Command messages | when a consumer registers filters | filter match, retained commands dropped, bounded queues, contained panics | `CommandRouter` in `publisher/command.go`, `publisher/command_pool.go` |
| Maintenance commands: log level, restart, project commands | on unless `MaintenanceDisabled` | retained ones dropped; restart only under a supervisor | `publisher/instance.go`, `publisher/supervised.go` |
| Birth message of Home Assistant | on | cooldown | `WatchBirth` in `publisher/birth.go` |
| Retained configurations read by the sweep | when a consumer sweeps | ownership check, time limit | `Sweep` in `publisher/sweep.go`, `ParseConfigTopic` in `publisher/topic.go` |
| Names that become topic levels and identifiers | on | `Safe`, `Slug`, `Join` | `topic/` |
| Names that become discovery documents and templates | on | JSON encoding, `Validate`, `Contain` | `discovery/`, `payload/` |
| Capture files | tools only | line and nesting limits, escaping before output | `internal/dump/`, `cmd/hacheck/`, `cmd/hadoctor/` |

## Outbound connections

None of its own; the transport is go-mqtt through `publisher/gomqtt`, or the
consumer's.

## Expected from libraries

| Module | Expectation |
| --- | --- |
| go-mqtt | packets and queues are limited; the retain flag of a message is true; a message reaches only handlers whose filter matches |
| go-ha-catalog | embedded tables, no input at run time |

## Expected by consumers

- Topic segments made from names cannot leave their place in the topic.
- A retained command does not reach a handler unless the consumer asks for it.
- The sweep never removes a configuration of another program.

## Checks that already run

| Check | Covers | Does not cover |
| --- | --- | --- |
| Fuzzing in CI | the targets `make fuzz-smoke` finds | the command router against a live transport |
| Import guard `TestPackageImportsStayInsideTheCut` | layering | |
| gosec through golangci-lint, CodeQL, govulncheck | data flow, advisories | protocol logic |
| Coverage gate, race detector | all packages | |

## Accepted by decision

| Decision | Where it is recorded |
| --- | --- |
| Who may publish to a command topic may command; the broker's ACL decides | README, "Security and trust" |
| `maintenance/set/restart` restarts a supervised bridge for anyone who may publish there | README, "Security and trust" |
| The device data a bridge hands over is trusted; encoding it for topic and JSON is still this library's task | README, "Security and trust" |
| Commands on one topic share one worker's queue with the other topics of that worker and can fill it; what no longer fits is refused and logged. A share per topic would need a limit nobody can name for every bridge | `CommandConfig.MaxQueued` in `publisher/command.go` |
| A queued command has no maximum age; the handler reads `Command.Received` where age matters | `Command.Received` in `publisher/command.go` |
| The library redacts nothing in its log; a bridge that logs peer data hands in a logger that does | here |

## Slices

The topic letters are those of the method's catalogue: E parsers, F injection, J
concurrency, K supply chain, L MQTT.

| # | Slice | Files | Topics | Last audit |
| --- | --- | --- | --- | --- |
| 1 | Messages from the broker | `publisher/` | E, J, L | 2026-12-30, `07d34f7` |
| 2 | Names in topics, identifiers and documents; the tools | `topic/`, `discovery/`, `payload/`, `model/`, `internal/dump/`, `cmd/` | E, F | 2026-12-30, `07d34f7` |
| 3 | Delivery | `.github/`, `Makefile`, `script/` | K | 2026-12-30, `07d34f7` |
