# Threat model, phase 0 — go-hamqtt

**Published whole with the phase-0 fix pull request (decision 66).** Every
row marked **hold** below is fixed in that pull request
(`phase-0-register.md`); the marks are kept as written. The original
preamble: held (`held/` is in the main checkout's `.git/info/exclude`,
line 7); rows marked **hold** stay unpublished until the pull request that
fixes them merges; the rest may be committed as
`notes/review/2026-11-28/threat-model.md` with the phase 0 pull request.
Commit subjects, `CHANGELOG.md` and migration notes describe a held fix by
its behaviour, never by the attack (`decisions.md`, "Lessons carried in").

Marks: **M** measured (probe run or `gh api` read on 2026-11-30),
**I** inferred from reading. Every `file:line` is at HEAD `4c6d9de`.
Home Assistant citations are `components/mqtt/<file>.py:<line>` at core
2026.11.3 (decision 59).

## Pins

| Pin | Value |
| --- | --- |
| Code | HEAD `4c6d9de` on `review/p0` (baseline `f65d57d` + plan, decisions, the lift commit of decision 56). During this read another phase-0 agent had `discovery/fuzz_test.go`, `internal/dump/fuzz_test.go`, `publisher/fuzz_test.go` untracked and `Makefile` modified; nothing here cites them, every `Makefile` line cited is unchanged text |
| Go | 1.27.4 linux/amd64; probes pinned `GOMAXPROCS=1`, host load ~1.0 on 5 cores |
| Home Assistant core | 2026.11.3, commit `92da9f154079459b9e547126f9bd9fce726de16a`, `…/scratchpad/ha-core-2026.11.3/homeassistant` |
| go-mqtt / go-ha-catalog | v1.9.0 / v0.5.0 from `go env GOMODCACHE` |
| Repository settings | `gh api` GET reads of `SukramJ/go-hamqtt`, 2026-11-30 |
| Consumers | read-only greps in the sibling checkouts `go-zendure2mqtt`, `go-homeconnect2mqtt`, `go-unifi2mqtt`, `go-daikin2mqtt` (decision 58: evidence, not fix targets) |
| Probes | `…/scratchpad/tm/probe/` (`probe_test.go`, `p2_test.go`; a separate module with `replace sukramj.dev/go-hamqtt => ../go-hamqtt-review`, the worktree not written); tools built to `…/scratchpad/tm/bin/`, captures `…/scratchpad/tm/*.ndjson`. Scratchpad = `/tmp/claude-1000/-home-markus-Dokumente-GitHub/8c1446e6-a1cb-4189-adb9-5670ce457358/scratchpad` |

## Assets

| Asset | Why it matters |
| --- | --- |
| A1 Integrity of device writes | A routed command becomes a write to a CCU, wallbox, heat pump or appliance (`command.go:189-195`); a doubled, reordered or forged one is a physical action |
| A2 The Home Assistant entity set | A retraction (empty retained config) deletes the entity and its registry entry (`CLAUDE.md`, "Things that will bite"); a wrong sweep verdict deletes automations and dashboard cards with it (`sweep.go:217-222`) |
| A3 Liveness of the bridge process | One process per bridge on Raspberry-class hosts (Home Assistant add-ons); a stalled read loop drops the link through go-mqtt's keep-alive watchdog |
| A4 Memory and CPU | Same hosts; the command queue is unbounded by design (`command_pool.go:31-42`) |
| A5 The operator's logs and terminal | Logs are how a bridge is diagnosed; `hacheck`/`hadoctor` print to the operator's terminal |
| A6 Other writers' retained topics | The bridge's broker credentials can usually clear any retained topic; a confused-deputy path clears another system's state |
| A7 Integrity of the released module | Nine consumers pin it (`README.md`, "Pins and baseline") |

## Trust boundaries and actors (decision 6)

| Actor | Trust | Reach |
| --- | --- | --- |
| R1 The consuming bridge: `Config`, `CommandConfig`, `InstanceConfig`, handlers, `Owns`/`Inspect`, the device data it hands to `model`/`discovery` | trusted, may misuse | everything in-process |
| R2 The broker | **hostile** | which messages arrive on which subscription, retain flag, ordering, timing; payload size up to go-mqtt's inbound cap (1 MiB default, `go-mqtt@v1.9.0/adapter_tcp.go:28`) |
| R3 Any client allowed to publish on a topic the bridge subscribes to | **hostile** | command topics (`CommandRouter` routes), `<name>/maintenance/set/#` (`instance.go:271`), Home Assistant's birth topic `<prefix>/status` (`birth.go:37`), everything under `<prefix>/#` while a sweep window is open (`sweep.go:293`); retained or live; topic up to 65 535 bytes |
| R4 A capture fed to `hacheck`/`hadoctor` (taken with `mosquitto_sub` from a broker R3 can write to) | **hostile** | every byte of the NDJSON file |
| R5 Supply chain: Actions, Dependabot, a tag push | partly trusted | `main`, tags, releases |

Boundaries: B1 the `Handler` a `Transport` calls on its read loop
(`publisher.go:60-69`); B2 `CommandRouter.deliver` (`command.go:1126`) and
the worker hand-off; B3 the sweep's `collect` (`sweep.go:266`) and the
consumer's `Owns`/`Inspect`; B4 the birth handler (`birth.go:218`); B5 the
logger and the strings handed to callbacks; B6 `dump.Read`
(`internal/dump/dump.go:34`); B7 the repository.

## Entry points

| Entry | Code | Reached by |
| --- | --- | --- |
| E1 Command delivery and routing | `command.go:1126-1182`, `resolveLocked` `:1203`, `captureFilter` `:1540` | R2, R3 |
| E2 Command queue and workers | `command_pool.go:57-66`, `:110-139` | R3 through E1 |
| E3 `set` normalisation | `ParseSet` `set.go:53`, `parseSet` `:206-219` | R3 |
| E4 Maintenance | `instance.go:265-327` | R3 |
| E5 Birth | `WatchBirth` `birth.go:210-247`, dispatcher `:262-314` | R3, R2 |
| E6 Sweep window | `Sweep` `sweep.go:237-353`, `snapshot` `:415-465`, `ParseConfigTopic` `publisher/topic.go:97` | R3 (retained and live), R2 |
| E7 Unroutable deliveries | `command.go:1153-1165` | R2 (a topic the subscription set cannot yield), R1 (a lingering route) |
| E8 Device strings into topics and JSON | `topic.Safe` `topic/topic.go:130`, `Join` `:114`, `Slug` `:173`, `discovery/naming.go:19-52`, `discovery/context.go:95` | R1 (trusted data, the module's own sanitising in scope) |
| E9 The tools | `dump.Read` `internal/dump/dump.go:34-54`, `Object` `:63`, `ParseTopic` `:138`, `cmd/hacheck/main.go`, `cmd/hadoctor/main.go` | R4 |
| E10 Repository and CI | `.github/workflows/*`, `.github/dependabot.yml`, `Makefile`, settings | R5 |

## Surface 1 — inbound commands (R3, R2)

What holds:

- **Retained commands** are dropped unless `DeliverRetained`
  (`command.go:1166-1170`), and maintenance drops them whatever the router
  says (`instance.go:276-279`). The go-mqtt adapter does not set Retain As
  Published (`publisher/gomqtt/gomqtt.go`, `Subscribe`), so only the
  subscribe-time replay carries the flag; a live `-r` publish runs once and
  is not replayed on reconnect. (I)
- **`$`-topics.** A route whose first level is `+` or `#` never matches a
  topic starting with `$` (`command.go:1542-1547`, §4.7.2). (I)
- **Route attribution.** The route is resolved from the topic, not from the
  subscription a copy arrived on (`command.go:1133`); go-mqtt's
  subscription-identifier routing without a topic check (go-mqtt
  MQ-P0-data-22) therefore cannot cross routes here. Outranked copies are
  dropped only when attributed (`:1134-1152`). (I)
- **Payload ownership.** The payload is cloned before the hand-off
  (`command.go:1172`). (I)
- **Filter validation** at registration (`ValidateFilter` `:1462`) matches
  go-mqtt's rules including `$share` (`:1446-1461`); the fuzz targets of
  phase 0 compare the two. (I)
- **`ParseSet`** rejects ill-formed JSON before decoding (`set.go:62-64`);
  `Number` rejects NaN/Inf and the `1e999` overflow (`:107-110`). (I)

What a publisher on a routed topic controls: the topic (within the filter,
up to 65 535 bytes, any code point but U+0000), the wildcard captures and
remainder handed to the handler (`Command.Wildcards`, `.Remainder`,
`command.go:166-171`), the payload (≤ 1 MiB by go-mqtt's default), the rate,
and the worker it lands on — jobs are keyed by an FNV-1a hash of the topic
(`command_pool.go:128-129`, `:175-182`); a colliding topic for
`dev/kitchen/set` among 8 workers was found in 3 tries (`dev/x2/set`, M), so
a `+` route lets a publisher queue work in front of a chosen device's
commands. Findings: HQ-P0-bound-20, -21, -22, HQ-P0-conc-20, HQ-P0-data-23.

## Surface 2 — maintenance (R3)

`Register` routes `<name>/maintenance/set/#` on the consumer's router
(`instance.go:265-273`), on by default (`MaintenanceDisabled` zero value,
`instance.go:77-80`, `:186`). `loglevel` calls `SetLogLevel` when the
consumer supplied one (`:299-314`); `restart` calls `Shutdown` on a goroutine
when `Supervised()` says true, with any payload, the empty one included
(`:316-326`). There is no authentication in MQTT beyond the broker's ACL, so
whoever can publish there can switch the bridge to `debug` (log volume) or
to `error` (blinding the operator before anything else), and — under a
supervisor — restart it at will, in a loop. Retained triggers are dropped
(`:276-279`), so the loop needs a live publisher. The `#` route is also what
makes HQ-P0-bound-21 reachable on every consumer that keeps maintenance on.
Finding: HQ-P0-cmd-20.

## Surface 3 — birth (R3)

`WatchBirth` replays every declared config on each `online`
(`birth.go:218-246`), through a one-slot dispatcher that keeps the latest
job (`:275-291`) and runs it on `context.WithoutCancel` (`:229`). Measured
(P6, 200 declared configs, transport delay 50 µs per publish): 902 births in
one second kept the replay running back to back, 1 200 retained publishes in
that second, bounded only by the transport. One six-byte message costs one
publish per declared config. Home Assistant skips an entity update whose
payload is unchanged (`components/mqtt/entity.py:1105-1108`), so the cost
lands on the bridge and the broker. Home Assistant's default birth is not
retained (`components/mqtt/const.py:315`, `:365-370`); a retained `online` on
the birth topic was put there by somebody else and fires a replay on every
(re)subscribe — the doc says the opposite (HQ-P0-doc-20). Findings:
HQ-P0-bound-23, HQ-P0-conc-21, HQ-P0-doc-20.

## Surface 4 — the sweep window (R3, R2)

`Sweep` subscribes `<prefix>/#` for the window and judges every delivery
(`sweep.go:266-290`, `:293`). What holds: an unscoped pass is refused
(`:238-240`, `ErrSweepUnscoped`); a claimed topic is never retracted and is
re-checked right before the retraction (`:340-342`, `claims` `:394-399`);
empty payloads are skipped (`:269-271`); the wildcard subscription is torn
down on every exit path on its own 5 s context (`:455-463`) and gated after
the window (`:436-442`). The retraction goes to the topic the message
arrived on, so a planted config can only make the bridge clear the topic
the planter could already write — no privilege gain on the config topics
themselves (I).

Gaps:

- `collect` ignores the retain flag (`sweep.go:266`, `_ bool`), although the
  doc describes "every retained config the broker replays" (`:209-212`).
  Measured (P7): 50 000 **non-retained** configs published inside a 500 ms
  window were all counted, listed in `Owned` and `Unclaimed`, and handed to
  `Inspect`; a retracting pass would then publish 50 000 empty retained
  messages. The slices are unbounded (`:260-290`; +3.8 MiB for 50 000 short
  topics, M). HQ-P0-peer-20.
- `Inspect` receives the body of anything under the prefix the predicate
  accepts (`:281-283`) — peer data — and its doc tells the consumer to
  "collect the topics here and retract them after Sweep returns"
  (`:136-150`). `Runtime.Retract` publishes to any topic with no guard
  (`publisher.go:915-933`); `StatePublisher.Evict` and
  `AvailabilityPublisher.Retract` guard only the consumer's own command
  filters (`state.go:634-660`, `availability.go:663-684`). A consumer that
  follows the doc literally clears whatever availability or state topic a
  planted body names, with the bridge's credentials (A6). None of the four
  consumers that set `Inspect` does it today: they use the body for an
  ownership check and rebuild the config topic from the parsed topic
  (`go-zendure2mqtt/internal/coordinator/coordinator.go:821-835`,
  `go-homeconnect2mqtt/internal/bridge/reconcile.go:191-202`,
  `go-unifi2mqtt/internal/coordinator/reconcile.go:341-352`,
  `go-daikin2mqtt/internal/coordinator/runtime.go:159-173`; M by grep).
  Their ownership check `IsOwnConfig(body)` reads a field a planter can
  forge; with the topic-rebuild it buys the planter nothing they did not
  have (consumer note, below). HQ-P0-data-22.
- `ParseConfigTopic` parses a topic Home Assistant would ignore or read
  differently (HQ-P0-disc-20).

## Surface 5 — unrouted traffic, callbacks and logs (R2, R3)

An unrouted delivery needs a topic no route matches although it arrived on
one of the router's subscriptions: a broker that delivers outside the filter
(R2) or a route removed while its subscription lingers (`command.go:1153-1158`).
Each costs one `OnUnroutable` call on the read loop with the transport's
uncloned buffer (`:1159-1161`) and one warn line with the topic (`:1162-1163`):
1 000 deliveries → 1 000 lines (P2, M). Peer text reaches logs at warn in
four places, each whole and per message: `publisher.command.rejected` with the
payload (`set.go:213-216`; a 1 MiB malformed `set` produced one line with a
1 048 618-byte attribute, P5, M), `publisher.maintenance.unknown` and
`.loglevel_rejected` with the payload (`instance.go:288-289`, `:305-306`),
`publisher.command.backlog` with the topic once per queued job
(`command_pool.go:135-138`; 99 744 lines for 100 000 messages, P1, M). The
stdlib `slog` Text and JSON handlers quote control characters, so the
injection half depends on the consumer's handler; the volume half does not.
No CodeQL `go/log-injection` alert is open (the two open alerts are
HQ-P0-sup-20, M). Findings: HQ-P0-bound-22, HQ-P0-conc-20, HQ-P0-data-24.

## Surface 6 — device strings into topics and discovery JSON (R1 data, module sanitising)

`Safe` replaces `/ + #`, U+0000, space, tab, CR, LF (`topic/topic.go:130-147`);
ill-formed UTF-8 becomes U+FFFD through the `range` loop (P4, M). It passes
every other C0 control, DEL, the C1 block, U+2028, the non-characters
U+FFFE/U+FFFF and U+FDD0–U+FDEF, and a leading `$` (`Join("$SYS","x")` =
`$SYS/x`, P4, M). libmosquitto's UTF-8 validator refuses exactly those code
points: `mosquitto_pub -t $'a\x01b'` (and `\x7f`, U+0085, U+FFFE) answers
"Malformed UTF-8" (M, client side); the broker runs the same check on an
inbound PUBLISH topic and closes the connection (I). go-mqtt lets them out
(`protocol/topic.go:134-152` at v1.9.0 checks only UTF-8 validity, U+0000 and
wildcards). HQ-P0-data-20.

`Slug` is the `[a-z0-9_-]` form (`:173-204`) and is lossy: `a/b`, `a_b` and
`a.b` all slug to `a_b`; any UID without a Latin letter or digit becomes `x`
(`温度`, `Температура`, P2 probe, M). `Safe` maps `a/b` and `a_b` to the same
segment. Node ids and unique ids derive from it (`discovery/naming.go:19`,
`:32`, `:50-52`); `Render` refuses a duplicate entity key within one device
(`discovery/render.go:270`) and `Inspect` a duplicate unique id within one
bundle (`discovery/inspect.go:634`), but nothing sees two devices collapsing
onto one node id. HQ-P0-data-21.

Discovery JSON is written by `encoding/json`, which escapes control
characters; no finding there (I).

## Surface 7 — the tools over a hostile capture (R4)

What holds (M, P-tools, `…/scratchpad/tm/*.ndjson`): one 8 MiB line with
700 000 keys → `hacheck` 1.96 s, 97 MB max RSS; `hadoctor` 1.69 s, 84 MB; a
331 MB capture of 40 such lines → 65 s / 148 MB and 73 s / 142 MB: memory
does not grow with the capture, because `hadoctor` keeps only topics and
small per-entity records (`cmd/hadoctor/main.go:131-140`); 9 000 levels of
nesting are decoded and rejected in 0.06 s; output stays three lines.
`encoding/json`'s depth limit bounds the rest.

Gap: report lines print topic-derived labels and finding texts with `%s`
(`cmd/hacheck/main.go:207`, `cmd/hadoctor/main.go:299`) and the reader's
error names the raw topic (`internal/dump/dump.go:51`). A capture topic
carrying `ESC[2J` and an OSC title sequence reached `hacheck`'s stdout
byte for byte (M). HQ-P0-tool-20.

`dump.ParseTopic` shares `ParseConfigTopic`'s divergence from core
(HQ-P0-disc-20).

## Surface 8 — concurrency a peer can drive

- `deliver` holds `r.mu` across `pool.enqueue` by design (`command.go:497-506`,
  `:1176-1181`), and `enqueue` logs under it (`command_pool.go:131-138`). The
  comment at `command.go:1121-1125` says the logger "must not run under the
  route lock at all". Under a flood the backlog warning runs once per message
  under `r.mu` on the read loop; a consumer handler that blocks stalls the
  read loop, and one that calls `Route`/`Claims` (both take `r.mu`,
  `:986-1000`) deadlocks it (I). HQ-P0-conc-20.
- `Stop` drains the whole queue (`command.go:950-952`, `pool.close`
  `command_pool.go:144-152`); a flooded backlog makes shutdown — including the
  maintenance `restart` path — take backlog × handler time (I). Part of
  HQ-P0-bound-20.
- The birth replay runs on `WithoutCancel` (`birth.go:229`) and `Close`
  waits for it (`:249-257`, `:309-314`); nothing can cancel a replay stuck on
  a stalled broker, so shutdown waits for every per-publish timeout of the
  remaining configs (I). HQ-P0-conc-21.
- `acquireSweepSlot` (`sweep.go:470-488`) hands a lock taken after
  cancellation back on a goroutine; holds (I). The router lock order
  `lifeMu → mu → pool queue` (`command.go:489`) holds for every path read
  here apart from the logger above (I).
- A handler panic is not recovered in the worker (`command_pool.go:110-119`)
  and kills the process; the input that triggers it is peer data
  (HQ-P0-data-23, I).

## Surface 9 — supply chain, release, settings (R5)

Measured with `gh api`, 2026-11-30: required checks `lint`, `test` × 3,
`codeql (go)` on app 15368, strict; `enforce_admins` on; reviews required
with 0 approvals (the owner is the only collaborator, M); force-push and
deletion off on `main`; ruleset 28322320 `release tags` on `refs/tags/v*`
(creation, update, deletion, non-fast-forward) with a bypass for repository
role 5 (admin) `always`; `allowed_actions: selected` (GitHub-owned plus
`dependabot/fetch-metadata@*`, `softprops/action-gh-release@*`),
`sha_pinning_required: true`; default workflow permissions `read`; immutable
releases on; private vulnerability reporting on; secret scanning and push
protection on; auto-merge allowed. All `uses:` are SHA-pinned
(`ci.yml:41-42`, `:81-82`; `codeql.yml:28-41`; `dependabot-auto-merge.yml:29`;
`release-on-tag.yml:28`, `:35`, `:60`). The Dependabot gate (#62) checks
author and actor (`dependabot-auto-merge.yml:22-24`) and excludes the family
(`:37-42`); it checks out nothing.

Gaps: HQ-P0-sup-20 to -23, HQ-P0-doc-21.

## Findings

| ID | Severity | Where | Claim | M/I | Hold |
| --- | --- | --- | --- | --- | --- |
| HQ-P0-bound-20 | medium | `command_pool.go:57-66`, `:128-139`; `command.go:1172-1181`, `:950-952` | A publisher on any routed topic grows the command queue without bound while a handler is slow: 100 000 × 1 KiB → +113.7 MiB heap and 99 744 warn lines; `Stop` then drains the whole backlog | M | **hold** |
| HQ-P0-bound-21 | low | `command.go:1203-1214`, `:1540-1541`; `publisher/topic.go:102` | Matching splits the topic once per route per message under `r.mu` on the read loop: a 65 535-byte topic costs 3.0 ms / 0.56 MiB at 1 route, 74.7 ms / 25 MiB at 50; reachable through any `#` route, the default maintenance route included | M | **hold** |
| HQ-P0-bound-22 | low | `set.go:213-216`; `instance.go:288-289`, `:305-306`; `command_pool.go:135-138` | Peer payloads and topics go into warn lines whole and per message: one 1 MiB `set` → one 1 MiB line; no truncation, no rate limit | M | **hold** |
| HQ-P0-bound-23 | low | `birth.go:218-246`; `publisher.go:1062-1091` | A forged `online` replays every declared config; a stream of births keeps the replay running back to back (902 births/s → 1 200 publishes/s at 200 configs, transport-bound) | M | **hold** |
| HQ-P0-peer-20 | low | `sweep.go:266-290` | The sweep counts live (non-retained) publishes in its window as retained configs: 50 000 injected in 500 ms were all owned, unclaimed and inspected, and a retracting pass would clear them; slices unbounded | M | **hold** |
| HQ-P0-cmd-20 | low | `instance.go:77-80`, `:265-327` | Maintenance is on by default and is remote control for any publisher on `<name>/maintenance/set/#`: log level to `debug`/`error`, and under a supervisor a restart loop; no doc says the topic needs an ACL | I | no |
| HQ-P0-conc-20 | low | `command.go:1121-1125`, `:1176-1181`; `command_pool.go:131-138` | The logger runs under `r.mu` on the read loop (backlog and after-close warnings), against the comment that says it must not; a blocking handler stalls delivery, one that calls `Route`/`Claims` deadlocks it | I | no |
| HQ-P0-data-20 | low | `topic/topic.go:130-147` | `Safe` passes C0 controls (bar tab/CR/LF), DEL, C1, U+FFFE/U+FFFF, U+FDD0–U+FDEF and a leading `$`; libmosquitto refuses those topics as malformed UTF-8, so a device string carrying one disconnects the bridge on publish | M (Safe, mosquitto client), I (broker) | no |
| HQ-P0-data-21 | low | `topic/topic.go:173-204`, `:130-147`; `discovery/naming.go:19-52` | `Slug` and `Safe` are not injective (`a/b`=`a_b`=`a.b`; every non-Latin UID → `x`); two devices can share a node id, unique ids and topics with nothing reporting it | M | no |
| HQ-P0-data-22 | low | `sweep.go:136-151`; `publisher.go:915-933`; `state.go:634-660`; `availability.go:663-684` | `Inspect`'s doc tells consumers to retract topics found in a sweep body, which is peer data; the retract paths accept any topic, so following the doc clears other systems' retained topics with the bridge's credentials (no consumer does it today) | M (consumer grep), I | no |
| HQ-P0-data-23 | low | `command_pool.go:110-119`; `birth.go:293-307` | No `recover` around a command handler or the birth job: a handler panic on hostile input kills the process | I | **hold** |
| HQ-P0-disc-20 | low | `publisher/topic.go:97-122`; `internal/dump/dump.go:138-153` | Both topic parsers diverge from core's `TOPIC_MATCHER` (`components/mqtt/discovery.py:75-78`, `:604-615`): `<prefix>/device/<node>/<obj>/config` is a device document in core but parses as platform `device`; ids outside `[a-zA-Z0-9_-]` that core ignores are inspected, counted and cleared | M | no |
| HQ-P0-tool-20 | low | `cmd/hacheck/main.go:207`; `cmd/hadoctor/main.go:299`; `internal/dump/dump.go:51` | Terminal control sequences in a capture's topics and values reach the operator's terminal raw (ESC[2J and an OSC title reproduced) | M | no |
| HQ-P0-sup-20 | low | code scanning alerts #1, #2; `publisher/publisher.go:1140-1141` | Two open high `go/allocation-size-overflow` alerts on `main` since 2026-10-06 (`len(b.Components)*len(forms)` capacity hints) | M | no |
| HQ-P0-sup-21 | low | `release-on-tag.yml:7-10`, `:27-41`; ruleset 28322320 | Release on any tag while the ruleset covers `v*` only; no check that the tag is on `main`; the tagged tree's `go test` runs with the persisted write token and the Go cache in a `contents: write` job | M | no |
| HQ-P0-doc-20 | low | `birth.go:193-196` | The doc says Home Assistant publishes its birth retained; core's default is not retained (`components/mqtt/const.py:315`, `:365-370`), so a retained `online` there is someone else's and replays on every subscribe | M (read) | no |
| HQ-P0-conc-21 | note | `birth.go:229`, `:249-257`, `:309-314` | A birth replay cannot be cancelled; `Close` waits out a replay stalled on the broker | I | no |
| HQ-P0-data-24 | note | `command.go:152-171`, `:397-404`, `:1159-1161`; `sweep.go:145-151`, `:282` | The contracts do not say which fields are peer-controlled or how large they are; `OnUnroutable` gets the transport's uncloned buffer on the read loop and `Inspect` the uncloned body, neither documented as call-scoped | I | no |
| HQ-P0-cite-20 | note | `discovery/inspect.go:106-109` | Cites `discovery.py:60-63` and `:399-409` for `TOPIC_MATCHER` and the illegal-topic warning; at 2026.11.3 they are `:75-78` and `:604-615` | M | no |
| HQ-P0-sup-22 | note | `ci.yml:18-20`, `:45`, `:85`; `codeql.yml:19-21`, `:32`; all workflows | `cancel-in-progress` on `main` pushes; Go cache on in the `security-events: write` job; no `timeout-minutes` anywhere | M | no |
| HQ-P0-sup-23 | note | `dependabot.yml:3-4`, `:12-13`, `:33-34`, `:40-42`; no `.github/CODEOWNERS` | `reviewers` instead of `CODEOWNERS`; the stale "no dependencies" comment; the grouped `github-actions` update auto-merges a minor of `softprops/action-gh-release`, which runs with `contents: write` (7-day cooldown, SHA pin and allow-list mitigate) | M | no |
| HQ-P0-doc-21 | note | `README.md` (no section); no `SECURITY.md` | No security statement: trust model, which topics need a broker ACL (commands, maintenance, birth, discovery prefix), what a sweep body is, the handler contracts against peer data, reporting through private vulnerability reporting (enabled, M) | M | no |

Counts: medium 1, low 15, note 6 (22). Held: 6.

### Details, preconditions, fixes and standing guards

**HQ-P0-bound-20 — medium, hold.** Attack: a client that may publish on a
topic one `+`/`#` route matches publishes as fast as the broker forwards
while at least one handler is slow (a device write behind a retry stack is
the normal case, `command.go:189-195`). Every message is cloned
(`command.go:1172`) and appended (`command_pool.go:63`); past the soft depth
each one logs (`:135-138`). Probe P1: one blocked handler, 100 000 deliveries
of 1 KiB: heap +113.7 MiB, read-loop cost 9.7 µs per message, 99 744
`publisher.command.backlog` lines. At go-mqtt's 1 MiB cap a few hundred
messages reach a Raspberry Pi's memory. Every queued command also runs —
A1 — and `Stop` waits for all of them. Existing mitigation: the warning; the
broker ACL. The reason for not blocking (`command_pool.go:31-42`) argues
against back-pressure on the read loop, not against a cap that drops.
Fix: a hard cap per worker in jobs and bytes (`CommandConfig.MaxQueued`,
`MaxQueuedBytes`, defaults e.g. 1 024 jobs / 16 MiB) that drops the new job
with a counter, never blocks; the backlog warning on threshold crossings
(once up, once down) with the depth, not per job; `Stop` honouring its
context — jobs not started when it ends are discarded and counted. Guard: a
test that floods a blocked handler and asserts the heap and the line count
stay under the cap, and a `Stop(ctx)` that returns by its deadline.

**HQ-P0-bound-21 — low, hold.** `resolveLocked` calls `captureFilter` per
route and each call runs `strings.Split(topic, "/")` (`command.go:1541`);
probe P3 with a 65 535-byte topic of 32 768 levels: 3.01 ms and 0.56 MiB per
message with one route, 74.69 ms and 25.06 MiB with 50, all under `r.mu` on
the read loop. Reachable through any route whose subscription delivers a
deep topic — every `#` route, and `Register` adds one by default. About 13
such messages a second at 50 routes occupy the read loop entirely.
`ParseConfigTopic` splits the same way (1.89 ms per call, P3). Fix: split
the topic once in `resolveLocked`, or walk it without allocating as go-mqtt
v1.9.0's `matchLevels` does (`protocol/topic.go:105-126`); in
`ParseConfigTopic`, count separators and bail out above five levels before
splitting. Guard: an allocation test (`testing.AllocsPerRun`) for a deep
topic across many routes.

**HQ-P0-bound-22 — low, hold.** Unbounded volume, peer-chosen content.
Fix: one helper that truncates peer text for logs (e.g. 256 bytes plus a
`len` attribute) used at all three payload sites and for long topics;
`publisher.maintenance.unknown` and `.command.rejected` rate-limited per
topic. A constant-bounded helper is also what CodeQL's taint tracking can see
(`decisions.md`, "Lessons carried in"). Guard: a test logging a 1 MiB
payload asserts the attribute is bounded.

**HQ-P0-bound-23 — low, hold.** Precondition: publish rights on
`<prefix>/status`, which Home Assistant's own ACL entry usually holds alone,
but many brokers leave the discovery tree writable to every integration.
Fix: a minimum interval between replays (`Config.BirthCooldown`, default in
the tens of seconds; a birth inside it is folded into one trailing replay),
and the replay count in the existing `publisher.birth.resync` line. Guard:
P6 as a test — N births inside the cooldown produce at most two replays.

**HQ-P0-peer-20 — low, hold.** Fix: `collect` drops a delivery whose retain
flag is false — the subscribe-time replay is the only thing the pass is
about (`sweep.go:209-212`); a live config published during the window is
the publisher's current state, not an orphan. Optionally a cap on the
number of topics a window collects, reported in `SweepResult`. Check the
fake transport (`newFake`) sets the flag on its replay, or existing sweep
tests turn red for the wrong reason. Guard: P7 as a test.

**HQ-P0-cmd-20 — low.** Spec-mandated behaviour (mqtt-smarthome §7), so the
fix is doc and defaults, not removal: state on `InstanceConfig` and in
`README.md` that `<name>/maintenance/set/#` must be writable only by the
operator's tooling; optionally refuse `restart` within a grace period after
`Started` so a loop needs the supervisor's restart delay to pass each time.

**HQ-P0-conc-20 — low.** Fix: `enqueue` returns the depth and the
accepted flag; `deliver` logs after `r.mu.Unlock()`. Guard: a test whose
logger handler calls `r.Claims` from inside `Handle` (deadlocks today under
a backlog; expect it to complete).

**HQ-P0-data-20 — low.** Device data is trusted (decision 6), but `Safe`
exists to keep it from changing the topic's shape or validity, and these
code points make the topic invalid on the most common broker. Fix: `Safe`
maps `unicode.IsControl`, U+FFFE/U+FFFF, U+FDD0–U+FDEF and U+2028/U+2029 to
`_`, and a leading `$` of the first segment of `Join` to `_`. A behaviour
change for topics: CHANGELOG line, and the consumers' retained topics under
the old spelling need the usual sweep — measure first whether any consumer's
fleet has such a segment (decision 58). Guard: table test over the code
points above, plus a fuzz property "`Join` output passes a mosquitto-equivalent
validator".

**HQ-P0-data-21 — low.** Fix: document that `Slug` is lossy; add a
non-Latin fallback that keeps identity (e.g. `x_<short hash of the input>`
when the slug would be empty — a behaviour change with a CHANGELOG line);
optionally a render-set check over several devices for colliding node ids.
Consumers use addresses, so measure the fleets before changing (decision 58).

**HQ-P0-data-22 — low.** Fix: the `Inspect` doc says the body is written by
whoever can publish under the prefix and that a topic taken from it may be
retracted only after the consumer checked it lies under its own layout's
root; optionally a helper `OwnTopics(body, root)` that does the check.

**HQ-P0-data-23 — low, hold.** Same class as go-mqtt MQ-P0-data-23. Fix:
`recover` in the worker loop and in the dispatcher, logging the topic (not
the payload) at error and continuing; the panic value is consumer code's, the
input is the peer's. Guard: a handler that panics on one payload, the next
command on the same worker still runs.

**HQ-P0-disc-20 — low.** Fix: accept `device/<node>/<obj>` as a document
(`Bundle: true`, both ids kept) in both parsers, and expose whether the ids
match core's character class so `Owns` and the tools can skip what core
ignores (core logs it as illegal, `discovery.py:604-615`). Consumers that
rebuild topics from `ConfigTopic` (`go-zendure2mqtt` `coordinator.go:833-835`)
must read the new field. Guard: table test against the regex.

**HQ-P0-tool-20 — low.** Fix: print topics, labels and finding texts through
`strconv.Quote` or a filter that escapes non-printables, in both report
writers and in `dump.Read`'s error. Guard: a capture with ESC in topic and
value; assert no byte below 0x20 other than `\n` in the output.

**HQ-P0-sup-20 — low.** Fix: drop the `len(b.Components)*len(forms)`
capacity hints at `publisher.go:1140-1141` (or bound them), so `main` has no
open alert; do not dismiss — a dismissed false positive re-opens when the
line moves (go-mqtt MQ-P0-sup-20).

**HQ-P0-sup-21 — low.** Fix: trigger on `v*` only; verify
`git merge-base --is-ancestor "$GITHUB_SHA" origin/main`; run `go test` in a
job with `contents: read` and `persist-credentials: false`, the release in a
second job that runs no repository code; `cache: false` there;
`timeout-minutes`. As go-mqtt MQ-P0-sup-21 and go-modbus MB-P1-sup-52, -53.

**HQ-P0-doc-20 — low.** Fix: the doc states core's default (not retained;
`const.py:315`, `:365-370`) and why the subscribe-time delivery still matters
(an operator who enabled retain); cite per decision 59.

Notes (HQ-P0-conc-21, -data-24, -cite-20, -sup-22, -sup-23, -doc-21): fixes
as stated in the table — a cancellable replay context cancelled by `Close`;
contract paragraphs on `Command`, `OnUnroutable` and `Inspect` naming peer
fields, sizes and buffer lifetime (or clone both); the two line numbers;
`cancel-in-progress: ${{ github.ref != 'refs/heads/main' }}`, `cache: false`
in `codeql.yml`, `timeout-minutes` per job; `CODEOWNERS` in place of
`reviewers` and the comment corrected; a `SECURITY.md` (go-mqtt MQ-P0-doc-20
did the same).

## Not findings (checked, holds)

- Retained commands and retained maintenance triggers are dropped
  (`command.go:1166-1170`, `instance.go:276-279`).
- `$`-topics never reach a leading-wildcard route (`command.go:1542-1547`).
- Subscription-identifier misrouting by a broker cannot cross routes: the
  route is chosen from the topic (`command.go:1133`).
- The sweep cannot be made to retract a claimed topic (`sweep.go:285-287`,
  `:340-342`) or a topic other than the one a message arrived on.
- The snapshot subscription is always torn down and gated
  (`sweep.go:436-463`); the slot is returned after cancellation (`:470-488`).
- `ParseSet` validates before it decodes; `Number` rejects NaN, Inf and
  overflow (`set.go:62-64`, `:107-110`).
- The tools' memory does not grow with the capture (Surface 7, M).
- Discovery JSON escapes device strings (`encoding/json`).
- Overwriting a retained config or the bridge's status topic is within any
  publisher's reach on the broker; the module cannot and does not claim to
  prevent it (broker ACL, R3).

## Consumer notes (decision 58; issues or lift-wave items there, no fix here)

- `go-unifi2mqtt` copies every inspected body into a map
  (`internal/coordinator/reconcile.go:349-351`): bounded only by what the
  window delivers (HQ-P0-peer-20).
- `IsOwnConfig(body)` in `go-zendure2mqtt`, `go-homeconnect2mqtt`,
  `go-daikin2mqtt` judges ownership from a field a planter can forge;
  harmless as long as the retraction topic is rebuilt from the parsed topic,
  as it is today.

## Candidate owner questions (recommendation first)

1. HQ-P0-bound-20: **a hard cap that drops** (jobs and bytes, counted and
   logged on crossings) — or keep the queue unbounded and document it.
2. HQ-P0-data-20 / -21: **widen `Safe` now, `Slug`'s fallback after measuring
   the fleets** — or both now, or document only.
3. HQ-P0-cmd-20: **doc plus a restart grace period** — or doc only, or make
   maintenance opt-in (a default flip in every consumer).
4. HQ-P0-bound-23: **a birth cooldown with a trailing replay** — or keep the
   collapse alone.
