# Phase 1 — fix implementation, second round: publisher internals

Branch `p1-impl2` from `42a9622`, local only (no push, no PR). Scope:
`publisher/` internals and tests — `command.go`, `command_pool.go`,
`sweep.go`, `birth.go` (handler only), `instance.go`, `publisher.go`
(internals and doc), `state.go` (doc-50 only), `fake_test.go` and new test
files. No exported identifier was added, removed or changed. Nothing in
`discovery/`, `payload/`, `cmd/`, `model/`, `topic/`, `CHANGELOG.md` or
`README.md` was touched. Rows: unit C err-01, conc-02, bound-03 (held),
peer-04, test-05 (fake part), peer-06, doc-10, err-11, bound-13; unit S
peer-50 (held), conc-53, err-52, bound-50, doc-50, cite-50.

Acceptance (run, pinned, green on `3f3ad75`):
`GOMAXPROCS=2 go vet ./publisher/...`,
`GOMAXPROCS=2 go test -race -p 2 -count=1 ./publisher/...`, and every new
test at `-race -count=3`. `gofumpt@v0.11.0 -l publisher` lists only
`publisher/qos_test.go`, which this branch does not touch (it was already
listed at `42a9622`). `make check`, `make cover-check` and the repo-wide lint
were not run (coordinator's gate).

"Red" is the new test observed failing on the code before the fix (for
peer-04/disjointness: with `configFilters` stubbed to return `<prefix>/#`, the
old filter).

## Commits

| Commit | Rows |
| --- | --- |
| `fe4dff0` | test-05 (fake) |
| `0f18619` | err-01 (router), conc-02, err-11 (router), doc-10 |
| `a9b2403` | doc-50 |
| `15fa6bf` | peer-04, peer-06, err-11 (snapshot), err-01 (snapshot guard) |
| `137dee5` | peer-50 (held) |
| `cce176f` | err-52 |
| `f38e862` | bound-13 |
| `ec15f82` | bound-03 (held) |
| `25b75f8` | bound-50 |
| `3f3ad75` | conc-53, cite-50 |

## Per row

### HQ-P1-test-05 — `fe4dff0`
Test: `fake_self_test.go` `TestFakeDispatchesAsGoMQTTDoes`.
Red: `live delivery retain flags = [true], want [false]`; `older
subscription retain flags = [true], want [true true]`; `replays on a +
filter = 0, want 1`.
Shape: the fake forwards a live publish with RETAIN 0; a subscribe's
retained replay goes to every matching subscription (go-mqtt v1.9.0
`pump.go:906-923`); `matches` is `MatchFilter` (`+` included). The whole
suite stayed green on the corrected fake.
CHANGELOG: none (test fixture).

### HQ-P1-err-01 — `0f18619`, `15fa6bf`
Tests: `command_start_test.go` `TestCommandRouterStartRollsBackAfterItsContextEnded`,
`TestCommandRouterStopUnsubscribesUnderAnEndedContext`;
`snapshot_test.go` `TestSnapshotUnsubscribesUnderAnEndedContext` (guard,
green before: the snapshot already tore down on its own context). The test
transport models go-mqtt's `Unsubscribe` on a done context
(`publish.go:453-472`).
Red: `still subscribed after the failed Start: [a/+/set b/+/set]`;
`stop = publisher: unsubscribe a/+/set: context canceled, want nil`.
Shape: one helper `teardownContext(ctx)` = `WithTimeout(WithoutCancel(ctx),
5s)`, used by Start's rollback, Stop and the snapshot teardown.
CHANGELOG (Fixed): "**Behaviour:** `CommandRouter.Stop` and the rollback of
a failed `Start` unsubscribe on their own context (the caller's values, its
cancellation dropped, at most 5 s), so a shutdown context that has already
ended no longer leaves the filters registered on the client, and a `Start`
that failed because its context ended can be retried instead of closing the
router."

### HQ-P1-conc-02 — `0f18619`
Test: `TestCommandRouterFailedStartRunsNoCommandOfItsWindow`.
Red: `a failed Start ran 1 handlers of its subscribe window, want 0`.
Shape: the pool is created held (`commandPool.hold`); workers take no job
until `release` after the last subscribe succeeded. A failed Start calls
`discard`: queued commands are dropped, counted in `Dropped`, one warning
`publisher.command.start_discarded`; flush barriers still run.
`TestCommandRouterDeliversInsideTheSubscribeWindow` stays green.
CHANGELOG (Fixed): "**Behaviour:** a command delivered while
`CommandRouter.Start` is still subscribing runs only once `Start` has
succeeded; a `Start` that fails drops such commands, counts them in
`Dropped` and logs `publisher.command.start_discarded`, instead of running
them before it returns its error."

### HQ-P1-bound-03 (held) — `ec15f82`
Bound the remaining maintenance warning branches.

### HQ-P1-peer-04 — `15fa6bf`
Tests: `TestSweepDoesNotReplayTheRetainedBirthIntoWatchBirth` (synctest),
`TestRuntimeSubscriptionsAreDisjoint` (standing guard: `filtersOverlap` over
the snapshot filters and `BirthTopic`, plus each `ParseConfigTopic` form
matching exactly one snapshot filter).
Red: `resyncs after three report-only sweeps = 4, want 1`;
`"homeassistant/#" and "homeassistant/status" overlap`.
Shape: `configFilters(prefix)` = `<prefix>/+/+/config`,
`<prefix>/+/+/+/config`; `snapshot` takes a filter list and is used by the
sweep and the supersede snapshot. Four existing tests counting one
(un)subscribe per window now count `len(configFilters(""))`.
CHANGELOG (Changed): "**Behaviour:** `Runtime.Sweep` and the
`SupersedeObserved` snapshot subscribe `<prefix>/+/+/config` and
`<prefix>/+/+/+/config` instead of `<prefix>/#` (two SUBSCRIBE/UNSUBSCRIBE
pairs per window). They cover every config topic form, and a retained birth
on `<prefix>/status` no longer reaches `WatchBirth` on every sweep and
starts a replay."

### HQ-P1-peer-06 — `15fa6bf`
Test: `TestSweepCountsAReplayedConfigOnce`.
Red: `inspected=2 owned=[t t] unclaimed=[t t] retracted=[t t …]`.
Shape: a seen-set in the sweep collector; the first delivery wins (counted,
listed, passed to `Inspect`, retracted once).
CHANGELOG (Fixed): "`Runtime.Sweep` counts, lists, inspects and retracts a
config delivered twice in one window (a reconnect inside it) once."

### HQ-P1-doc-10 — `0f18619`
Test: `TestCommandRouterHandlerStopsTheRouterFromAGoroutine` (synctest; the
documented workaround). No red (doc row).
Shape: `Stop`, `WaitIdle` and `CommandHandler` say never to call Stop or
WaitIdle from a handler, start a goroutine instead; the "a handler is free
to call back into the router" comment in Stop now names the non-blocking
methods.
CHANGELOG: none (doc).

### HQ-P1-err-11 — `0f18619`, `15fa6bf`
Tests: `TestCommandRouterFailedStartUnsubscribesTheFailedFilter`,
`TestSnapshotUnsubscribesAFailedSubscribe`.
Red: `still subscribed after the failed Start: [b/+/set]`; `still
subscribed after a failed snapshot: [homeassistant/#]`.
Shape: "always try": on a failed subscribe the router also unsubscribes the
failed filter (best effort, Debug on failure, not counted as live); the
snapshot unsubscribes the filters up to and including the failed one.
CHANGELOG (Fixed): "A SUBSCRIBE of the router or a snapshot window that
fails (a timeout may have left it applied at the broker) is followed by an
UNSUBSCRIBE of that filter."

### HQ-P1-bound-13 — `f38e862`
Test: `TestBirthHandlerDoesNotCopyThePayload` (non-parallel, `AllocsPerRun`).
Red: `birth handler allocates 1 times per non-birth payload, want 0`.
Shape: `bytes.Equal(bytes.TrimSpace(payload), birthPayload)`.
CHANGELOG: none (internal), or Changed: "The birth handler compares the
payload without copying it."

### HQ-P1-peer-50 (held) — `137dee5`
The supersede snapshot counts only retained configs, as the sweep does.

### HQ-P1-err-52 — `cce176f`
Test: `TestSupersedeSnapshotFailureIsRememberedForTheConnection`.
Red: `snapshot subscribes on one connection = 3, want 1`.
Shape: a failed (not cancelled) snapshot stores "taken, no set" under the
epoch check, which is the blind round; `Reset` (or a new generation) clears
it. One warning per connection.
CHANGELOG (Changed): "**Behaviour:** a `SupersedeObserved` snapshot that
fails falls back to the blind retraction round for the rest of the
connection and warns once, instead of being retried and warned about on
every `PublishBundle`."

### HQ-P1-bound-50 — `25b75f8`
Test: `memo_bound_test.go` `TestAnnouncedHoldsOnlyPublishesInFlight`.
Red: `announced holds 100 topics after their publishes returned, want 0`.
Shape: a successful `Publish` deletes `announced[topic]` (declared carries
the claim). `Claimed` documents its bound (distinct topics ever published,
never cleared, `Reset` included).
CHANGELOG: none (memory only).

### HQ-P1-conc-53 — `3f3ad75`
Doc only: the `Runtime` type states the one-writer-per-topic contract in
`StatePublisher`'s words, and that its own replay stamps its writes and is
not a second caller. `AvailabilityPublisher` no longer exists. No test.

### HQ-P1-doc-50 — `a9b2403`
Test: `qos_from_wire_test.go` `TestStateForNamesAnInheritedQoSInTheWarning`.
Red: `the warning must name the inheritance, log was "… effect=\"StateConfig.QoS is stated …`.
Shape: the warning stays (the pulses still publish at QoS 0 under an
inherited state QoS); `StateFor` passes `inherited` to an internal
`newStatePublisher` and the `effect` text says "inherited from the Runtime's
Config.QoS". `StateFor`'s doc says so.
CHANGELOG (Changed): "`StateFor`'s `publisher.state.pulse_qos_unstated`
warning says when `StateConfig.QoS` was inherited from the runtime."

### HQ-P1-cite-50 — `3f3ad75`
`Config.SupersedeObserved` doc now cites core 2026.11.3
`components/mqtt/entity.py:1355-1390` (the entity update path: the topic is
read at :1355, compared at :1359, the conflicting-discovery warning and
return end at :1390), with the empty-payload branch after it at :1393.
Checked at the pinned export. For Fable's read of the citation.
CHANGELOG: none.

## Stops

None hit; no row needed an exported identifier.

## Left for the coordinator

1. HQ-P1-bound-03 and HQ-P1-peer-50 (held): details, tests and the
   proposed CHANGELOG wording are in the coordinator's held notes, not here.
2. The snapshot's two filters are a wire change for consumers with a broker
   ACL on SUBSCRIBE: the README's ACL table lists publish rights only;
   `<prefix>/#` subscribe rights cover both filters.
3. The router now issues an UNSUBSCRIBE for a filter whose SUBSCRIBE failed
   (err-11). If two components on one client registered the identical
   filter, this takes the other's down too; the router's own overlap rules
   already make that case a misconfiguration.
