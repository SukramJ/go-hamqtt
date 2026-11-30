# Phase 1, unit C — the inbound path

Reviewer C (Opus), read-only, 2026-11-30.

- **Unit:** the inbound path — command routing and the pool, `ParseSet`,
  maintenance, the sweep window, the birth dispatcher, topic parsing, the
  go-mqtt adapter.
- **HEAD:** `ed20579` (origin/main after phase 0, #64), branch `review/p1`.
- **Read whole (lines):** `publisher/command.go` 1905, `command_pool.go` 271,
  `set.go` 229, `instance.go` 430, `supervised.go` 75, `stats.go` 130,
  `stats_cpu_other.go` 12, `stats_cpu_unix.go` 20, `sweep.go` 513,
  `topic.go` 341, `birth.go` 375, `peer.go` 84, `gomqtt/gomqtt.go` 195
  (4 580).
- **Read for context:** `fake_test.go`; the test lists of `command_test.go`,
  `sweep_test.go`, `birth_test.go`, `set_test.go`, `instance_test.go`,
  `p0_guards_test.go`, `gomqtt/gomqtt_test.go` and the bodies of
  `TestCommandRouterFailedStartRunsNoHandlerEvenWhenRollbackFails`,
  `TestCommandRouterRoutesASharedSubscription`; `publisher.go` (`Config`
  birth fields, `New`); the plan, `decisions.md`, `threat-model.md`,
  `phase-0-register.md`, `phase-0-verify.md`.
- **References:** go-mqtt v1.9.0 (`publish.go` Subscribe/Unsubscribe,
  `pump.go` dispatch, `protocol/subscribe.go`); Home Assistant core
  2026.11.3 (`components/mqtt/const.py`, `client.py`, `config_flow.py`,
  `__init__.py`); consumers as `git archive` exports (openccu-loom,
  go-zendure2mqtt, go-mtec2mqtt, go-keba2mqtt, go-homeconnect2mqtt,
  go-unifi2mqtt, go-daikin2mqtt) — call sites as evidence only.
- **Probes:** in a copy (`$SP/p1/C-probe`, `git archive HEAD`), files
  `publisher/c_probe_test.go` and `publisher/gomqtt/c_probe_test.go`, run as
  `GOMAXPROCS=1 go test -p 1 -count=1 -run TestCProbe -v ./publisher/...`.
  Two probes use a transport that models a go-mqtt behaviour (named per
  finding); those results are labelled "measured (model)" — the router code
  is real, the transport is a stand-in for the cited go-mqtt lines.

Phase-0 rows re-checked and holding: bound-20 (caps, measured green by the
guards), bound-21 (one bounded split), conc-20/-50 (logging after the lock),
data-23 (`runContained` in workers and dispatcher), cmd-03, cmd-50,
peer-20, conc-21, bound-23. One phase-0 fix is incomplete: bound-22 (and the
pre-merge "`restart_refused` unlimited") — see the held row.

## Summary

| ID | Severity | Status | One line |
| --- | --- | --- | --- |
| HQ-P1-err-01 | low | open | `Start`'s rollback and `Stop` unsubscribe under the caller's context; a context that already ended makes go-mqtt keep every registration, so a deadline-failed `Start` closes the router for good |
| HQ-P1-conc-02 | low | open | A failed `Start` drains and runs the commands accepted inside its subscribe window, before it returns the error |
| HQ-P1-bound-03 (held) | low | open | — |
| HQ-P1-peer-04 | low | open | The sweep's `<prefix>/#` window overlaps the birth subscription on the same client, so every `Sweep` hands a retained birth to `WatchBirth` and triggers a full replay |
| HQ-P1-test-05 | note | open | The fake transport replays retained messages to the new handler only and forwards live publishes with their retain flag; go-mqtt and a broker do neither |
| HQ-P1-peer-06 | low | open | The sweep does not de-duplicate: a retained config delivered twice in one window is inspected, listed and retracted twice |
| HQ-P1-api-07 | low | open | A `$share/` route cannot start on the shipped MQTT 5 adapter: the router always asks for No Local, which go-mqtt refuses on a shared subscription |
| HQ-P1-api-08 | low | open | `BirthTopic(prefix)` follows the discovery prefix; Home Assistant's default birth topic is `homeassistant/status` whatever the prefix, and topic and payload are configurable |
| HQ-P1-api-09 | note | open | `WatchBirth` after `Close` subscribes, returns nil and drops every birth; `Close` leaves the birth subscription registered |
| HQ-P1-doc-10 | note | open | `Stop` or `WaitIdle` called from a command handler deadlock; the doc says a handler may call back into the router |
| HQ-P1-err-11 | note | open | A SUBSCRIBE that failed by timeout or context may be live at the broker; neither the snapshot nor `Start` tries to take it down |
| HQ-P1-cmd-12 | note | open | `SetValue.Number` accepts hex floats and digit underscores; the doc and spec §5.3 say decimal |
| HQ-P1-bound-13 | note | open | The birth handler copies every payload on the birth topic into a string before comparing it |

Counts: high 0, medium 0, low 7 (one held), note 6.

## Findings

### HQ-P1-err-01 — low — rollback and Stop unsubscribe under the caller's context

- **Where:** `publisher/command.go:884` (`r.rollback(ctx, done)`), `:911-920`,
  `:1003`; contrast `publisher/sweep.go:475-484`.
- **Claim:** `Start` rolls back with the same `ctx` whose expiry is the
  likeliest reason the subscribe failed, and `Stop` unsubscribes with the
  caller's `ctx`, typically a shutdown context that has already ended.
  go-mqtt's `Unsubscribe` with a context that is already done returns
  `ctx.Err()` and changes nothing: the local registration stays and is
  re-subscribed on every reconnect. For `Start` that turns a retryable
  failure into "rollback failed, still subscribed …; router closed"
  (`:890`, `:898-900`) and `ErrRouterStarted` on every retry. For `Stop`, the
  filters stay registered on the client; a later router on the same client
  with an overlapping (not identical) unstamped filter then gets both
  copies of every command, the multiplication `command.go:507-522` names.
  The sweep already does this right: its teardown runs on
  `WithoutCancel(ctx)` with its own timeout. openccu-loom works around it
  for its own `Close` (`cmd/openccu-loom/mqtt_supervisor.go:981-987`).
- **Reference:** go-mqtt v1.9.0 `publish.go:453-465` (doc: "A ctx that is
  already done when Unsubscribe is called changes nothing"), `:470-472`,
  `:489-491`.
- **Measured (model):** transport whose `Unsubscribe` returns `ctx.Err()`
  for a done context (as `publish.go:470-472`) and whose second subscribe
  waits out a 50 ms deadline: `Start` = "subscribe b/+/set: context deadline
  exceeded (rollback failed, still subscribed: a/+/set; router closed)",
  the retry = `ErrRouterStarted`.
- **Fix:** one helper, `teardownContext(ctx)` =
  `context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)`, used by
  the rollback, `Stop` and the snapshot teardown. Red test: the probe's
  transport; `Start` under an expiring context leaves the router un-started
  and a second `Start` succeeds; `Stop` with a cancelled context still
  unsubscribes. Standing guard: a table test over every unsubscribe path of
  the package (rollback, `Stop`, snapshot) with a cancelled caller context.

### HQ-P1-conc-02 — low — a failed Start runs the commands of its subscribe window

- **Where:** `publisher/command.go:875-878` (pool before the first
  subscribe), `:891-897` (`pool.close()` drains); doc `:830-839`.
- **Claim:** the pool exists before the first SUBSCRIBE so a delivery inside
  the window is not lost (pinned by
  `TestCommandRouterDeliversInsideTheSubscribeWindow`). When a later
  subscribe fails, `pool.close()` drains what was accepted, so those
  handlers run inside the failed `Start`, before the consumer is told and
  while it "has not finished wiring itself" — the hazard the doc says the
  closed gate prevents. `TestCommandRouterFailedStartRunsNoHandlerEvenWhenRollbackFails`
  delivers only after `Start` returned, so it does not see this.
- **Measured:** transport delivering `a/x/set` from inside the first
  `Subscribe`, the second failing: `Start` returns its error and the handler
  has run once.
- **Fix:** on a failed `Start`, close the pool without draining (count the
  discarded jobs into `Dropped`, one warning), or hold accepted jobs until
  the last subscribe succeeded. Red test: the probe's shape, handler count
  0. Standing guard: the same test beside the existing failed-start tests.

### HQ-P1-bound-03 (held)

See `held/phase-1-C-held.md`.

### HQ-P1-peer-04 — low — every Sweep replays the configs when a retained birth stands

- **Where:** `publisher/sweep.go:309` (`<prefix>/#`), `:464`;
  `publisher/birth.go:222-251` (`<prefix>/status`, plain `Subscribe`);
  `publisher/gomqtt/gomqtt.go:127-131`.
- **Claim:** both runtime subscriptions are unstamped and on one client.
  go-mqtt delivers an identifier-less PUBLISH to every unstamped
  subscription whose filter matches. The broker's retained replay for the
  sweep's new `<prefix>/#` includes `<prefix>/status`, so a retained
  `online` there — Home Assistant's birth when the operator configured it
  retained (`birth.go:194-201` names the case) — reaches the birth handler
  on every `Sweep` and enqueues a full `Republish` (folded by the cooldown,
  but at least one per sweep). Live births inside a window arrive as two
  copies, each dispatched to both handlers. The sweep itself discards the
  status topic, so the cost is only the extra replays.
- **Reference:** go-mqtt v1.9.0 `pump.go:906-923` (identifier-less copy →
  every matching unstamped subscription).
- **Measured (model):** transport following `pump.go:906-923` with a retained
  `homeassistant/status online`: one resync after `WatchBirth`, four after
  three report-only sweeps (`BirthCooldown: -1`).
- **Fix:** subscribe the window on the two config shapes,
  `<prefix>/+/+/config` and `<prefix>/+/+/+/config`, which cover every form
  `ParseConfigTopic` accepts and never match `<prefix>/status` (and carry
  less unrelated traffic); or have the birth handler ignore retained
  deliveries once its own subscribe has returned. Red test: the probe, with
  the fake of HQ-P1-test-05 fixed. Standing guard: a test that every
  runtime subscription pair is disjoint (`filtersOverlap` over the filters
  the runtime subscribes).

### HQ-P1-test-05 — note — the fake does not dispatch as go-mqtt does

- **Where:** `publisher/fake_test.go:84` (live fan-out with the publish's
  retain flag), `:98-104` (retained replay to the new handler only).
- **Claim:** a broker forwards a live publish with RETAIN 0 (no Retain As
  Published is set anywhere in this module), and go-mqtt dispatches every
  delivery — the subscribe-time replay included — to every unstamped
  matching subscription (`pump.go:906-923`). The fake does neither, so the
  cross-delivery class of HQ-P1-peer-04 and the live-retained case of
  HQ-P0-peer-20 are invisible to every test on it.
- **Fix:** live fan-out with `retained=false`; replay dispatched by topic to
  all matching subscriptions. Red test: HQ-P1-peer-04's test turns red on
  the fixed fake. Standing guard: a fixture self-test pinning both
  behaviours against the cited go-mqtt lines (phase 3, arch and tests).

### HQ-P1-peer-06 — low — the sweep does not de-duplicate a replayed config

- **Where:** `publisher/sweep.go:275-307`, `:347-371`.
- **Claim:** a retained config can reach `collect` twice in one window — a
  reconnect inside the window (go-mqtt replays the subscription, the broker
  replays the retained set) or an overlapping unstamped subscription.
  `Inspected` then counts it twice, `Owned`/`Unclaimed`/`Retracted` list it
  twice, a retracting pass publishes two retractions, and `Inspect` sees the
  body twice. `SweepResult.Inspected` is documented as the owned config
  *topics* the window delivered (`:171-172`). The consumers that act on the
  result key it into maps, so they are unaffected.
- **Measured (model):** transport replaying the retained set twice on
  subscribe: `inspected=2`, both lists and `Retracted` with the topic twice.
- **Fix:** a seen-set in `collect`; count and list each topic once (last
  body to `Inspect`, or first only). Red test: the probe's transport,
  `Inspected == 1`, one retraction. Standing guard: the same test.

### HQ-P1-api-07 — low — shared-subscription routes fail on the MQTT 5 adapter

- **Where:** `publisher/command.go:1169-1170` (No Local preferred for every
  route), `publisher/gomqtt/gomqtt.go:146-150`, `:183-189` (No Local set
  unconditionally); doc `command.go:1561-1574`, `:1640-1647`.
- **Claim:** `ValidateFilter` and `MatchFilter` support `$share/…` routes for
  a multi-instance consumer. On `gomqtt.Transport` the router subscribes
  every route through `SubscribeNoLocal` (or `SubscribeAttributed`, which
  also sets No Local). MQTT 5.0 [MQTT-3.8.3-4] makes No Local on a shared
  subscription a protocol error and go-mqtt's encoder refuses it, so such a
  router never starts. `TestCommandRouterRoutesASharedSubscription` runs on
  a transport without No Local. No consumer registers a shared route today
  (grep).
- **Reference:** go-mqtt v1.9.0 `protocol/subscribe.go:99-102`.
- **Measured:** router over `Split(pub, recordingSubscriber)` whose
  `Subscribe` encodes the SUBSCRIBE with go-mqtt's encoder: `Start` =
  "subscribe $share/grp/a/+/set: mqtt: protocol violation: No Local on a
  shared subscription". The full TCP client path is inferred (same encoder).
- **Fix:** no No Local for a filter `splitShared` accepts — plain
  `Subscribe` in the router, no `WithNoLocal` in `SubscribeAttributed` for
  it — and say on both that `CheckDisjoint` is then the only echo guard.
  Red test: the probe as a `gomqtt` test, plus a router test with a No
  Local recording fake. Standing guard: the same pair.

### HQ-P1-api-08 — low — the birth topic is not the discovery prefix's

- **Where:** `publisher/birth.go:29-38` (`BirthTopic`, its doc), `:251`.
- **Claim:** the runtime watches `<Config.Prefix>/status` for `online`. Core
  2026.11.3 builds its default birth topic from the constant default prefix,
  not from the configured discovery prefix, and lets the operator set both
  birth topic and payload. A runtime with a non-default prefix therefore
  watches a topic Home Assistant does not publish to by default, and there
  is no `Config` field for a configured birth. go-mtec2mqtt, go-keba2mqtt
  and go-homeconnect2mqtt pass a configurable HASS base to `BirthTopic`.
  Effect: no resync after a birth on such installations (silent).
- **Reference (inferred, core read; for Fable's reading):** core
  `components/mqtt/const.py:284-285` (`DEFAULT_BIRTH_WILL_TOPIC =
  DEFAULT_PREFIX + "/status"`), `:365-370`; `client.py:1266`;
  `__init__.py:419` (discovery prefix separate); `config_flow.py:4474-4480`
  (birth topic/payload from the options form).
- **Fix:** decision for the owner (a behaviour change for non-default
  prefixes): additive `Config.BirthTopic` / `Config.BirthPayload` with
  core's defaults, `BirthTopic`'s doc corrected after Fable's read. Red
  test: a runtime with `Prefix: "ha"` reacts to `homeassistant/status`
  unless configured otherwise. Standing guard: that test.

### HQ-P1-api-09 — note — WatchBirth after Close is silently dead

- **Where:** `publisher/birth.go:215-219`, `:259-266`, `:305-310`.
- **Claim:** `Close` closes the dispatcher but leaves `r.birth` set; a later
  `WatchBirth` reuses the closed one, subscribes, returns nil, and every
  birth is dropped by `enqueue`. `Close` does not unsubscribe either, so the
  handler stays registered with the client and is replayed on reconnect.
  openccu-loom builds a new runtime per stack generation and is unaffected.
- **Measured:** `WatchBirth`, `Close`, `WatchBirth` → nil; a birth → zero
  resyncs.
- **Fix:** `WatchBirth` after `Close` returns an error (or `Close` is
  documented as final); `Close` unsubscribes under a teardown context
  (HQ-P1-err-01's helper). Red test: the probe. Standing guard: it.

### HQ-P1-doc-10 — note — Stop and WaitIdle from a handler deadlock

- **Where:** `publisher/command.go:1008-1010` ("a handler is free to call back
  into the router"), `:1025-1030`; `publisher/command_pool.go:220-228`,
  `:233-248`.
- **Claim:** `Stop` drains with `wg.Wait`, which waits for the worker running
  the calling handler; `WaitIdle` queues a sentinel behind the calling job
  on its own worker and waits for it. Both block forever when called from a
  handler. `InstanceConfig.Shutdown` already runs on its own goroutine for
  this reason (`instance.go:99-105`); the router's own doc does not say it.
- **Measured:** `WaitIdle` from a handler: still blocked after 500 ms.
- **Fix:** doc on `Stop`, `WaitIdle` and `CommandHandler`: never from a
  handler; start a goroutine. Red test: none needed for a doc; optionally a
  test asserting the documented workaround.

### HQ-P1-err-11 — note — a timed-out SUBSCRIBE is not taken down

- **Where:** `publisher/sweep.go:464-466`; `publisher/command.go:883-884`
  (rollback covers only `done`).
- **Claim:** a SUBSCRIBE that failed by context or ack timeout was written;
  the broker may have applied it, while go-mqtt removed only the local
  registration. For the snapshot that leaves `<prefix>/#` forwarded to the
  client — the whole retained discovery tree and all live traffic under the
  prefix — with no handler, until the session ends; for `Start`, one command
  filter.
- **Reference:** go-mqtt v1.9.0 `publish.go:444-446`
  (`restoreSubscription` on any error).
- **Inferred.**
- **Fix:** on a subscribe error that is not a `*mqtt.ReasonError` (not
  reachable as a type here; use "not a broker refusal" via a transport
  contract or always try), attempt `Unsubscribe` under the teardown context.
  Red test: a transport that applies a subscribe and then reports a timeout;
  the filter is unsubscribed afterwards.

### HQ-P1-cmd-12 — note — Number reads more than decimals

- **Where:** `publisher/set.go:113-122`.
- **Claim:** `strconv.ParseFloat` accepts Go syntax: `"0x1p4"` → 16,
  `"1_000"` → 1000. The doc says "a decimal number" (spec §5.3). NaN and
  infinities are already refused.
- **Measured:** as stated (`"0x10"`, `"Inf"`, `"1e400"` refused).
- **Fix:** refuse a value with a byte outside `[0-9+-.eE]` before parsing, or
  document. Red test: the two inputs → `ErrSetConversion`.

### HQ-P1-bound-13 — note — the birth handler copies the payload

- **Where:** `publisher/birth.go:223`.
- **Claim:** `strings.TrimSpace(string(payload))` copies every payload on the
  birth topic, up to the transport's packet limit, on the read loop, only to
  compare it with six bytes.
- **Inferred.**
- **Fix:** `bytes.Equal(bytes.TrimSpace(payload), []byte(BirthPayload))`.
  Red test: `testing.AllocsPerRun` on the handler = 0.

## Consumer notes (decision 58; no fix here)

- openccu-loom `internal/north/mqtt/command_subscriber.go:860-862` `onUnroutable`
  logs the peer's topic uncut on every unroutable delivery; the router's own
  line is cut and limited.
- go-mtec2mqtt, go-keba2mqtt, go-homeconnect2mqtt derive the birth topic
  from their configurable HASS base (HQ-P1-api-08).
- openccu-loom's `CommandSubscriber.Close` already tears down under its own
  context (HQ-P1-err-01); with the fix it may drop the workaround.
