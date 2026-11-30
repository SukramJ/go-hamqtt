# Phase 2, unit X1 — held rows

Held (git-excluded) until the pull request that fixes them; the public
report `notes/review/2026-11-28/phase-2-X1.md` lists them by ID only.
HEAD `e5826a8`. Probe copy
`/tmp/claude-1000/-home-markus-Dokumente-GitHub/9475c9be-176c-4bf2-a62b-2d8ee1caa35d/scratchpad/p2/X1-probe`,
file `publisher/x1_probe_test.go`, run as
`GOMAXPROCS=1 go test -p 1 -count=1 -run 'TestX1Probe<Name>' -v ./publisher/`.

| ID | Severity | Status | One line |
| --- | --- | --- | --- |
| HQ-P2-bound-01 | low | open | HQ-P1-bound-03's debug half was not fixed: six debug diagnostics stay one line per peer message, and one `loglevel` message from the same peer makes them visible |
| HQ-P2-bound-02 | low | open | `CommandRouter.Stop` drains a flooded queue whatever its context says: a publisher who fills the queues before a shutdown (or a `restart` it triggers) stretches the shutdown to `MaxQueued` × handler time per worker |
| HQ-P2-peer-03 | low | open | `BirthCooldown` is measured from a replay's start, so once a replay outlasts the cooldown one birth per cooldown keeps the replay running without pause |
| HQ-P2-bound-04 | low | open | `ParseSet` unmarshals a whole object into a map to find `val`: a 1 MiB object of distinct keys costs 90–165 ms and 14 MiB per message (json.Valid alone 4.9 ms), on every `HandleSet`/`NormalizeSet` route and on the default-on `maintenance/set/loglevel` |
| HQ-P2-bound-05 | low | open | The supersede snapshot memo keeps every retained config topic under the prefix for the whole connection, whoever planted it: 2 000 planted configs with 30 kB object ids pin 62 MiB |

### HQ-P2-bound-01 — low — peer-driven debug lines unlimited (HQ-P1-bound-03 incomplete)

- **Where:** `publisher/command.go:1270` (`after_stop`), `:1272-1274`
  (`superseded`), `:1288` (`retained_drop`); `publisher/set.go:221`
  (`empty_set`); `publisher/instance.go:325` (`maintenance.retained_drop`),
  `:410` (`restart_pending`). The level switch: `instance.go:329-331`,
  `:344-379` (`setLogLevel`, a `LevelVar` via `LevelVarSetter`).
- **Claim:** HQ-P1-bound-03 named these lines as its third bullet
  ("unlimited debug lines a peer drives per message, which the same peer can
  make visible by setting `loglevel` to `debug`"); the phase-1 fix bounded
  the warning branches only (register: "the remaining warning branches
  bounded"), and `TestMaintenanceWarningsAreLimitedPerKind` checks warnings
  only. Combined attack: one message `debug` on
  `<name>/maintenance/set/loglevel` (maintenance is on by default), then a
  retained flood on any routed topic (or empty `set` payloads, or overlapping
  copies on an attributed router) writes one line per message. Each line's
  topic is cut to 256 bytes (`peerAttr`); the rate is not limited.
- **Evidence (measured):** `TestX1ProbeDebugFloodAfterLoglevel` — at info,
  10 000 retained commands: 0 lines; after one `loglevel=debug` message,
  10 000 retained + 10 000 empty `set` deliveries:
  `retained_drop=10000 empty_set=4097 total bytes=3409131` (the empty sets
  beyond 4 097 were refused by the queue bound before parsing).
- **Proposed fix:** a `noise` per kind for the six debug sites (as
  `unroutable`), or one shared `noise` for "dropped peer message" at debug;
  `restart_pending` behind the existing `refused` limiter.
- **Guard:** extend `TestMaintenanceWarningsAreLimitedPerKind`'s `go/ast`
  walk to every `log.Debug` in the inbound files whose attributes carry a
  delivery parameter (must sit under a `noise.tick` branch), plus the probe
  as a flood test at debug level.

### HQ-P2-bound-02 — low — `Stop` ignores its context while draining a flood

- **Where:** `publisher/command.go:1046-1081` (`Stop`, `pool.close()` at
  `:1079`), `publisher/command_pool.go:284-295` (`close` drains every queue);
  defaults `command.go:133` (8 workers), `:146` (1 024 jobs per worker).
- **Claim:** decision 61 kept "`Stop` keeps draining what was accepted". It
  did not weigh the bound: a publisher on any routed topic fills each
  worker's queue to `MaxQueued` just before a shutdown, and `Stop` then runs
  every one of those commands — real device writes, chosen by the attacker —
  before it returns, ignoring `ctx`. With maintenance on, the same peer
  triggers the shutdown itself (`restart`, the consumer's `Shutdown` calls
  `Stop`). A supervisor's stop timeout then kills the process mid-drain.
- **Evidence (measured):** `TestX1ProbeStopDrainsTheFlood` (synctest,
  virtual time), `Workers: 1`, handler 50 ms, 5 000 commands:
  `accepted 1024 of 5000, dropped 3976; Stop with a 1 s context took 51.2s
  (virtual)`. Default 8 workers drain in parallel, same per-worker bound.
- **Proposed fix (owner question, it revisits decision 61):** drain until
  `ctx` ends, then discard the rest as a failed `Start` does
  (`commandPool.discard`, counted into `Dropped`, one warning); keep the
  exact accept/drain boundary. Alternatively document the bound as
  `MaxQueued` × handler latency and recommend cancelling `Lifecycle` before
  `Stop`.
- **Guard:** the probe as a test: `Stop` with a 1 s context returns within
  context + one handler, `Dropped` counts the discarded rest.

### HQ-P2-peer-03 — low — the birth cooldown does not bound the replay duty cycle

- **Where:** `publisher/birth.go:383-384` (wait computed from `lastStart`),
  `:407` (`lastStart` set at the start of a job); `Config.BirthCooldown`
  doc `publisher.go:238-243`.
- **Claim:** decision 64 bounded birth replays by a cooldown with one
  trailing replay. The cooldown runs from the replay's start, so a replay
  that takes longer than the cooldown (a large fleet, a slow broker ack) is
  followed immediately by the trailing one. One `online` per 10 s — any
  client that can publish on `homeassistant/status` — then keeps the
  runtime replaying every declared config back to back, with the
  HQ-P1-conc-50 race window open the whole time. Home Assistant skips the
  unchanged payloads (`components/mqtt/entity.py:1412-1413` at 2026.11.3),
  so the cost is the bridge's and the broker's.
- **Evidence (measured):** `TestX1ProbeBirthDutyCycle` (synctest), 4 000
  declared configs, 5 ms per publish (replay 20 s), default cooldown:
  `12 births (one per 10s) over 2m0s: 6 replays, 24000 config publishes,
  publish path busy 2m0s of 2m0s`.
- **Proposed fix:** measure the cooldown from the end of the last replay
  (`lastStart` → `lastEnd`, set after `job` returns), so the replay's duty
  cycle is at most replay / (replay + cooldown); doc names the rule.
- **Guard:** the probe with the busy share asserted ≤ replay/(replay +
  cooldown) + slack.

### HQ-P2-bound-04 — low — `ParseSet` amplifies a large object

- **Where:** `publisher/set.go:55-97`, the map unmarshal at `:71`;
  reached from `parseSet` (`set.go:216-232`) on every `HandleSet` and
  `NormalizeSet` route and on `maintenance/set/loglevel`
  (`instance.go:329-331`, on by default).
- **Claim:** to find one top-level key, `ParseSet` decodes every key of the
  object into a `map[string]json.RawMessage`. A publisher on a routed
  `set` topic (or the maintenance topic) sends objects of distinct keys up
  to the transport's packet limit; each costs about 20–35× the validation
  it already did, on a worker shared by all topics hashed to it. The queue
  bounds memory (4 MiB per worker), not CPU: about 6 such messages a second
  per worker keep all eight workers parsing junk while real commands wait
  or are refused.
- **Evidence (measured):** `TestX1ProbeParseSetCost`, 1 048 555-byte object:
  `91–165 ms and 14 MiB allocated per ParseSet`; `json.Valid alone: 4.9 ms`.
- **Proposed fix:** find `val` with a `json.Decoder` token walk over the top
  level (skip values with `Decoder.Decode(&json.RawMessage{})` or a depth
  counter) — no map — or refuse a `set` payload over a stated size (a
  `set` value is small; `ErrMalformedSet` or a new `ErrSetTooLarge`),
  counted under the `rejected` limiter.
- **Guard:** an allocation bound in `FuzzParseSet`'s sibling: allocated
  bytes ≤ k × input + c for an object of n distinct keys.

### HQ-P2-bound-05 — low — the supersede snapshot memo keeps planted topics

- **Where:** `publisher/publisher.go:1131-1146` (`collect` stores every
  retained topic `ParseConfigTopic` accepts), `:1168-1174` (`r.observed`
  kept for the connection); read only for the topics `supersede` asks about
  (`:1041-1056`).
- **Claim:** HQ-P0-peer-20 accepted the sweep's lists as bounded by the
  retained tree, and they live for one call. The snapshot memo lives for the
  connection and keeps every retained config under the prefix — other
  bridges' and planted ones — although it is only ever asked about the
  superseded per-entity topics of this runtime's bundles. Whoever can retain
  under the prefix pins memory in every `SupersedeObserved` bridge (three
  consumers) 1:1 with what they planted, topic ids up to 65 535 bytes, until
  the next reconnect.
- **Evidence (measured):** `TestX1ProbeSnapshotMemoKeepsPlantedTopics`:
  `planted 2000 retained configs with 30000-byte object ids: memo holds 2000
  topics, dropping it frees 62 MiB` (the fake's own copy cleared first).
- **Proposed fix:** keep only topics in the per-entity forms a supersede
  step can ask about (`ParseConfigTopic` non-bundle), or only topics whose
  node id or object id matches this runtime's legacy forms; or keep a hash
  set (`[32]byte` per topic, constant size) instead of the strings.
- **Guard:** the probe with a heap bound independent of the planted topic
  length.
