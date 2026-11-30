# Phase 2, unit X1 — the hostile publisher

Reviewer X1 (Opus), read-only, 2026-11-30.

- **Unit:** whoever can publish on the broker the bridge is connected to,
  end to end from go-mqtt's dispatch through `publisher/gomqtt` into the
  runtime: command and maintenance topics and payloads, a forged or
  replayed birth, retained configs under the discovery prefix that the
  sweep and the supersede snapshot read, unrouted floods, the command
  queue's growth, the restart latch.
- **HEAD:** `e5826a8` (origin/main after phase 1, #65), branch `review/p2`.
- **Read whole (lines):** `publisher/command_pool.go` 335, `set.go` 232,
  `birth.go` 424, `sweep.go` 557, `peer.go` 84, `gomqtt/gomqtt.go` 208,
  `supervised.go` 75 (header only), `instance.go` 59-230 and 300-415 of 460.
- **Read in part:** `publisher/command.go` (1986: `CommandConfig`
  376-475, `handle` 727-776, `Start`/`Resubscribe`/`Stop`/`WaitIdle`
  860-1115, `CheckDisjoint` 1126-1178, subscribe and delivery 1180-1440,
  specificity, `$share`, filter validation and matching 1500-1830);
  `publisher.go` (`Config` birth/supersede fields 196-262, `New` 461-480,
  `Publish` 560-670, `PublishBundle` ownership 740-960, `supersede` and
  `retainedConfigs` 1031-1222, `Reset` 1236-1275, `checkGeneration`,
  `Republish` 1311-1429); `topic.go` (`ParseConfigTopic` 141-188).
- **Read for context:** `fake_test.go`, `command_test.go` helpers,
  `instance_test.go` rig, `maintenance_bound_test.go`,
  `republish_race_test.go` test list, `birth_test.go` cooldown and birth
  topic tests; README "Security and trust"; `decisions.md` 60-73,
  `threat-model.md`, both registers, phase-1 held C row bound-03.
- **References:** go-mqtt v1.9.0 `pump.go:887-960` (`dispatch`); Home
  Assistant core 2026.11.3 `components/mqtt/entity.py:1412-1413`
  (unchanged discovery payload ignored); consumers (call sites only):
  `Command.Wildcards` checks in go-mtec2mqtt, go-keba2mqtt,
  go-zendure2mqtt, go-daikin2mqtt; openccu-loom `OnUnroutable`.
- **Probes:** in a copy
  (`/tmp/claude-1000/-home-markus-Dokumente-GitHub/9475c9be-176c-4bf2-a62b-2d8ee1caa35d/scratchpad/p2/X1-probe`,
  `git archive HEAD`), file `publisher/x1_probe_test.go`, tests
  `TestX1ProbeDebugFloodAfterLoglevel`, `TestX1ProbeStopDrainsTheFlood`,
  `TestX1ProbeBirthDutyCycle`, `TestX1ProbeSnapshotMemoKeepsPlantedTopics`,
  `TestX1ProbeCombinedStorm`, `TestX1ProbeParseSetCost`, run as
  `GOMAXPROCS=1 go test -p 1 -count=1 -run 'TestX1Probe' -v ./publisher/`;
  the combined storm also as
  `GOMAXPROCS=2 go test -p 1 -count=5 -race -run 'TestX1ProbeCombined' ./publisher/`.

## Phase-0/1 fixes re-checked under a combined attack

`TestX1ProbeCombinedStorm` drives, at once and on one transport: a command
flood on a routed topic (2 workers, `MaxQueued` 64), a birth storm with a
`Reset` after every birth (a reconnect per birth), a `Sweep` over 300 planted
retained configs, and then a maintenance `restart` whose `Shutdown` stops
the router and closes the runtime. Measured, five runs under `-race`: no
race, no panic, the restart completes, goroutines back to baseline
(`handled 753, dropped 9403, goroutines 2 -> 2`). Holding under it:
HQ-P0-bound-20 (bound, drop and count), -bound-23/-conc-21 (cooldown,
`Close` cancels the replay), -cmd-20/-cmd-50 (latch, `sync.Once`),
-data-23 (containment), HQ-P1-conc-02 (held pool during `Start`),
HQ-P1-api-09 (`Close` final). One phase-1 fix is incomplete
(HQ-P1-bound-03, see the held row bound-01).

## Summary

| ID | Severity | Status | One line |
| --- | --- | --- | --- |
| HQ-P2-bound-01 (held) | low | open | — |
| HQ-P2-bound-02 (held) | low | open | — |
| HQ-P2-peer-03 (held) | low | open | — |
| HQ-P2-bound-04 (held) | low | open | — |
| HQ-P2-bound-05 (held) | low | open | — |
| HQ-P2-doc-06 | low | open | The README's ACL table names `<prefix>/status` as the birth topic; since decision 72 the runtime listens on `homeassistant/status` whatever the prefix |
| HQ-P2-peer-07 | note | open | The birth payload is compared trimmed against an untrimmed `Config.BirthPayload`; a configured payload with surrounding white space never matches |
| HQ-P2-cmd-08 | note | accepted (decision 61, `CommandConfig.MaxQueued` doc) | A publisher on a `+` route picks a topic that hashes to a victim's worker; its overflow refuses the victim's commands, counted in `Dropped` |

Counts: high 0, medium 0, low 6 (five held), note 2.

## Findings

### HQ-P2-doc-06 — low — README names the wrong birth topic for the ACL

- **Where:** `README.md:543` ("the birth topic, `<prefix>/status` by
  default | Home Assistant only").
- **Claim:** decision 72 (HQ-P1-api-08) made `Config.BirthTopic` default to
  `DefaultBirthTopic`, `homeassistant/status`, whatever the discovery
  prefix (`publisher/birth.go:30-33`, `publisher.go:245-253`, `:474-476`).
  The ACL table still tells an operator with a non-default prefix to lock
  `<prefix>/status`, which the runtime no longer listens on, and leaves the
  topic it does listen on unnamed. The table is the one place the README
  tells a deployment which topics a hostile publisher must not reach.
- **Evidence (inferred):** reading; `BirthTopic(prefix)` (`birth.go:40-52`)
  still returns `<prefix>/status` and its doc says `WatchBirth` listens on
  `Config.BirthTopic` instead.
- **Proposed fix:** "the birth topic, `Config.BirthTopic`
  (`homeassistant/status` by default, whatever the prefix)".
- **Guard:** — (doc); phase 3 docs pass.

### HQ-P2-peer-07 — note — birth payload trimmed on one side only

- **Where:** `publisher/birth.go:241` (`want := []byte(r.cfg.BirthPayload)`),
  `:246` (`bytes.TrimSpace(payload)`); `publisher.go:477-479`.
- **Claim:** the received payload is trimmed, the configured one is not. A
  `BirthPayload` set to `" online"` or `"online\n"` (copied from a YAML
  block scalar, say) never matches anything, and the replay never runs,
  silently.
- **Evidence (inferred):** reading.
- **Proposed fix:** trim `BirthPayload` in `New` (and refuse an all-blank
  one, which would make an empty retained clear a birth).
- **Guard:** a table case in `TestBirthTopicIsHomeAssistantsNotThePrefix`.

### HQ-P2-cmd-08 — note — targeted worker overflow (accepted)

- **Where:** `publisher/command_pool.go:328-335` (`poolIndex`, FNV-1a over
  the topic), `:106-115` (`full`), `publisher/command.go:398-412`
  (`MaxQueued` doc: "a full queue refuses the commands of every topic hashed
  to that worker").
- **Claim:** the threat model measured a colliding topic for a chosen device
  in three tries; since HQ-P0-bound-20 the effect of a flood on that topic
  is that the victim's commands are refused (counted) rather than delayed.
  Decision 61 chose this and the field doc states it.
- **Evidence (inferred):** reading; the drop is visible in
  `TestX1ProbeCombinedStorm` (`dropped 9403`).
- **Proposed fix:** none required. Option if ever wanted: per-topic fair
  share inside a worker (at most k queued per key), so one topic cannot
  fill a worker.
- **Guard:** —

## Checked, holds

- **Retained commands** (inferred, with the existing tests): dropped before
  the enqueue unless `DeliverRetained` (`command.go:1354-1356`), so a
  retained `-r` command left on the broker is not re-run by the replay on
  `Start`, `Resubscribe` or go-mqtt's own resubscribe after a reconnect;
  maintenance drops them whatever the router says (`instance.go:324-327`).
  The adapter hands go-mqtt's `msg.Retain` through and sets no Retain As
  Published (`gomqtt.go:128-133`), so a live retained publish arrives with
  RETAIN 0 and runs once (MQTT 5.0 §3.3.1.3).
- **`$`-topics:** a leading `+`/`#` never matches a `$` topic
  (`command.go:1759-1764`), `$share/` routes match their wrapped filter and
  overlap checks see it (`filterParts`).
- **Overlapping routes:** refused without attribution; with it, resolved
  once per topic and outranked copies dropped (`command.go:1336-1350`);
  go-mqtt's `dispatch` checks a stamped copy's topic against the filter
  (`pump.go:897-905`), so a broker cannot steer a copy to another route.
- **A command for a node this instance does not own:** the router routes by
  filter only; the four consumers that take wildcards check the serial or
  device id before acting (call sites above). A library concern only if a
  helper ever maps topics to devices.
- **Maintenance:** `restart` behind `Supervised`, the latch and
  `sync.Once`; `loglevel` warnings limited; unknown commands limited.
- **Birth:** compared in place; `Close` drops a pending trailing replay and
  cancels a running one; `WatchBirth` after `Close` refused; the snapshot
  filters (`<prefix>/+/+/config`, `+/+/+/config`) cannot carry a retained
  birth into the birth handler.
- **Sweep and snapshot:** only RETAIN 1 deliveries count; a claimed,
  announced or kept topic is never retracted and re-checked right before the
  retraction; the retraction goes to the topic the planter could already
  write. The collision index (`reserveOwner`, `ErrDeviceCollision`) is fed
  only by this runtime's own bundles; no peer input reaches it.
- **Unrouted floods:** the warning is limited and the topic cut;
  `OnUnroutable` is the consumer's per-message hook by contract.
- **Queue growth:** per-worker job and byte bounds hold under the storm; the
  overflow and backlog warnings are once per episode with hysteresis.
