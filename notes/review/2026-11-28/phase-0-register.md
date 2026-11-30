# Phase 0 — the dispositions

Branch `review/p0` from `f65d57d`; the pull request is squashed, its single
commits stay retrievable through the pull request's reference. Sources:
`phase-0-evidence.md` (IDs 01–06), `threat-model.md` (IDs 20–43, published
whole with this pull request, decision 66), `phase-0-verify.md` (verdicts,
IDs 50+, published with it), `phase-0-slug-measure.md` (the data-21
measurement), `decisions.md` rows 56–67. Decision 60 puts every confirmed
row into this pull request, including those the verifier placed in phase 1
or 3; HQ-P0-test-50 was struck by the coordinator (decision 60).

Commits of the wave: `4c6d9de` (lift, decision 56), `23d67a1` (fuzz
targets, `fuzz-smoke`, `vuln`), coordinator `0978b9b` (command queue
bounds, delivery diagnostics after the lock, recover in workers, one
bounded split, `ParseSet`, restart latch and once, bounded and limited peer
log text), `82aecec` (birth cooldown, recover in the dispatcher, `Close`
cancels the replay, birth retain doc), `c84f676` (sweep retained-only,
`Inspect` contract, reserve), `e17b6b6` (device four-level form in both
parsers, `ConfigTopic.Topic`, `CoreReads`, `discovery.IsSupportedComponent`,
citations), `c220f52` (unreachable branches, capacity hints), `35668ae`
(peer-field docs), `4e46bf2` + one more (`CHANGELOG.md`); implementer
(`p0-impl`, merged) `666a7eb`, `ea84136` (tests), `f887ee7` (tools),
`96f2c45`, `b985c7b` (topic, slug note), `4898ac6`, `0f84cf3`, `ad3f6f2`
(workflows, CODEOWNERS, dependabot), `c91d9a0` (`SECURITY.md`, README).

Every guard below was shown red without its fix (bite proof by the writer
of the guard), unless the row says otherwise.

| ID | Disposition | Test or guard |
| --- | --- | --- |
| HQ-P0-test-01 (medium) | fixed `666a7eb`: the body runs in a `synctest` bubble, the 150 ms trim asserted exactly on virtual time | `TestSweepTrimsTheWindowToTheBudget` (20/20; trim `/5` → red) |
| HQ-P0-test-02 (low) | fixed `666a7eb`, same bubble | `TestSweepKeepsWhatTheWindowSawWhenTheContextEnds` |
| HQ-P0-cmd-03 (low) | fixed `0978b9b` (decision 67): the unwrapped string is trimmed, blank → `ErrEmptySet` | `TestParseSetTrimsTheWrappedValue` |
| HQ-P0-tool-03 (low) | fixed `f887ee7`: a non-object config payload is a blocking finding (`hadoctor` kind `malformed-config`), the run goes on | `TestANonObjectConfigIsAFindingAndTheRunGoesOn` (hacheck), `TestANonObjectConfigIsReportedAndTheRunGoesOn` (hadoctor) |
| HQ-P0-test-04 (note) | fixed `ea84136`: the restart test counts the synchronous `Supervised` call; the stop-drains test uses `synctest.Wait` | the two tests themselves |
| HQ-P0-err-05 (note) | fixed `0978b9b` (`set.go`), `c220f52` (`bundle.go`, `validate.go`): the unreachable error returns are a commented `_ =`; the `Fields` re-read stays (reachable for a non-object encoding) | — (coverage) |
| HQ-P0-test-06 (note) | fixed `0f84cf3`: CI jobs `fuzz-smoke`, `vuln`, `cover-check`; required-check `PATCH` with the full list is an owner call (below) | the jobs |
| HQ-P0-bound-20 (medium) | fixed `0978b9b` (decision 61): `CommandConfig.MaxQueued` / `MaxQueuedBytes` per worker (1 024 jobs / 4 MiB), refused and counted (`CommandRouter.Dropped`), one warning per overflow and one at its end (ending at half the bounds, pre-merge finding), backlog logged on crossings; `Stop` still drains | `TestCommandQueueIsBoundedAndCounts`, `TestCommandQueueByteBound`, `TestCommandOverflowEndIsReported`, `TestCommandPoolClampsItsCountsAndLogsBacklog` |
| HQ-P0-bound-21 (low) | fixed `0978b9b`: one split per delivery bounded by the longest route (`splitLevels`); `e17b6b6`: `ParseConfigTopic` and `dump.ParseTopic` count separators first | `TestRouteResolutionSplitsOncePerDelivery`, `TestParseConfigTopicDeviceForms` (allocations) |
| HQ-P0-bound-22 (low) | fixed `0978b9b`: `peerText` (256 bytes, rune boundary, length) at every peer topic and payload attribute; `unroutable`, `rejected`, `maintenance.unknown` limited (10, then 1 in 1 000) | `TestPeerTextIsBounded`, `TestRejectedSetLogIsLimited` |
| HQ-P0-bound-23 (low) | fixed `82aecec` (decision 64): `Config.BirthCooldown` (10 s), a burst folds into one trailing replay | `TestDispatcherCooldownFoldsBirths` |
| HQ-P0-peer-20 (low) | fixed `c84f676`: `collect` drops `retained == false`; the optional topic cap not taken (the window is bounded by the retained tree once live publishes are out) | `TestSweepIgnoresLivePublishes` (red with the check removed) |
| HQ-P0-cmd-20 (low) | fixed `0978b9b` (decision 63): `InstanceConfig.RestartLatch` (30 s after `Started`), the ACL sentence on `MaintenanceDisabled`; README "Security and trust" `c91d9a0` | `TestRestartLatchAndOnce` |
| HQ-P0-conc-20 (low) | fixed `0978b9b`: `enqueue` returns a result, `deliver` logs after the lock | `TestCommandRouterLogsOutsideItsLock` |
| HQ-P0-data-20 (low) | fixed `96f2c45` (decision 65): `Safe` maps controls, non-characters, U+2028/9; `Join` maps a leading `$`; the `SmartHome` item path keeps it | `TestSafeMapsWhatABrokerRefuses`, `TestJoinKeepsTheTopicOutOfTheBrokersNamespace`, `FuzzJoin` |
| HQ-P0-data-21 (low) | docs fixed `96f2c45`; measured `b985c7b` (`phase-0-slug-measure.md`); the `Slug` change is decided in phase 1 (decision 65) | — |
| HQ-P0-data-22 (low) | fixed `c84f676`: `Inspect` doc names the body as peer data, retract only under the own root, call-scoped | — (doc) |
| HQ-P0-data-23 (low) | fixed `0978b9b`, `82aecec` (decision 62): `runContained` in the command workers and the birth dispatcher, type and stack, no value, burst then rate | `TestCommandHandlerPanicIsContained`, `TestDispatcherContainsAPanic` |
| HQ-P0-disc-20 (low) | fixed `e17b6b6`: `device/<node>/<obj>/config` is a document in both parsers; `ConfigTopic.CoreReads` (core's id class and supported components); `ConfigTopic.Topic` for rebuilding. The sweep still clears an owned topic core does not read | `TestParseConfigTopicDeviceForms`, `TestParseTopicDeviceWithNodeID`, `FuzzParseConfigTopic` (round trip through `Topic`) |
| HQ-P0-tool-20 (low) | fixed `f887ee7`: `dump.Printable` in both report writers and `dump.Read`'s error | `TestTheReportEscapesControlBytes` ×2, `TestPrintableEscapesWhatATerminalActsOn`, `TestReadEscapesTheTopicInItsError` |
| HQ-P0-sup-20 (low) | fixed `c220f52`: the two capacity hints dropped; the alerts close on the next `main` scan (not dismissed) | CodeQL on `main` |
| HQ-P0-sup-21 (low) | fixed `4898ac6`: `v*` only, `permissions: {}`, job `verify` (read, `persist-credentials: false`, ancestor-of-main check, `cache: false`), job `release` runs no repository code, `gh release create --verify-tag` replaces `softprops/action-gh-release` | the workflow |
| HQ-P0-doc-20 (low) | fixed `82aecec`: `WatchBirth` states core's non-retained default (`const.py:315`, `:365-370` at 2026.11.3, read by the coordinator against the pinned tree) | — (doc) |
| HQ-P0-conc-21 (note) | fixed `82aecec`: the replay's context is cancelled by `Close`; a waiting trailing replay is dropped | `TestDispatcherCloseCancelsTheReplay` |
| HQ-P0-data-24 (note) | fixed `35668ae`, `c84f676`: `Command`, `OnUnroutable`, `Inspect` name peer fields, sizes and call-scoped buffers | — (doc) |
| HQ-P0-cite-20 (note) | fixed `e17b6b6`: `discovery.py:75-78`, `:604-615` (also `inspect.go:418` and the test name); the other core citations wait for phase 3 (decision 59) | — |
| HQ-P0-sup-22 (note) | fixed `0f84cf3`: cancel only for `pull_request`, `cache: false` in CodeQL, `timeout-minutes` on every job | — |
| HQ-P0-sup-23 (note) | fixed `ad3f6f2`: `CODEOWNERS`, `reviewers` removed, comment corrected; the `softprops` concern is gone with sup-21 | — |
| HQ-P0-doc-21 (note) | fixed `c91d9a0`: `SECURITY.md`, README "Security and trust" with the broker-ACL table | — |
| HQ-P0-test-50 | struck (decision 60) | — |
| HQ-P0-bound-50 (note) | fixed `c84f676` as the non-breaking option: the reserve cap is 2 s (was 1 s); `Sweep`'s error contract unchanged, documented at the trim | — |
| HQ-P0-conc-50 (note) | fixed `0978b9b`: `deliverLocked` unlocks by `defer`, no consumer code under the lock | `TestCommandRouterLogsOutsideItsLock` |
| HQ-P0-cmd-50 (note) | fixed `0978b9b`: `Shutdown` under `sync.Once` | `TestRestartLatchAndOnce` |

## Break ledger (retro, phase 3)

Written in phase 3 (HQ-P3-doc-60) from this register's rows and the
`[Unreleased]` entries of `CHANGELOG.md`; the migration column quotes or
condenses the CHANGELOG entry, and says so where it has none.

| Change | Row | Kind | Migration |
| --- | --- | --- | --- |
| `ParseSet` trims a `{"val": …}` string; empty or blank is `ErrEmptySet` | HQ-P0-cmd-03 | behaviour | none in CHANGELOG; a handler sees a wrapped value trimmed, as a plain payload already was |
| `Runtime.Sweep` collects only retained deliveries | HQ-P0-peer-20 | behaviour | an in-memory test transport that replays retained configs passes `retained = true` (CHANGELOG) |
| `ParseConfigTopic` reads `<prefix>/device/<node>/<object>/config` as a device document | HQ-P0-disc-20 | behaviour | rebuild a topic from a `ConfigTopic` with `ConfigTopic.Topic` (CHANGELOG) |
| `topic.Safe` / `Join` replace control characters, non-characters, U+2028/9 and a leading `$` | HQ-P0-data-20 | behaviour | only topics that could not be used before change; one retained under the old spelling needs the usual sweep (CHANGELOG) |
| `hacheck` / `hadoctor`: a non-object config is a finding (`malformed-config`, exit 1), not exit 2 | HQ-P0-tool-03 | behaviour (tools) | none in CHANGELOG; a pipeline that read exit 2 as "bad capture" reads the finding |
| `CommandConfig.MaxQueued` / `MaxQueuedBytes` default to 1 024 jobs / 4 MiB per worker | HQ-P0-bound-20 | behaviour | a negative value means no bound (CHANGELOG) |
| `InstanceConfig.RestartLatch` defaults to 30 s | HQ-P0-cmd-20 | behaviour | a negative value means none (CHANGELOG) |
| `Config.BirthCooldown` defaults to 10 s | HQ-P0-bound-23 | behaviour | a negative value means none (CHANGELOG) |
| `Runtime.Close` cancels a birth replay in flight | HQ-P0-conc-21 | behaviour | a test that publishes a birth and closes at once waits for its `OnResync` first (CHANGELOG) |
| the sweep's teardown reserve is at most 2 s (was 1 s) | HQ-P0-bound-50 | behaviour | none |

Additive: `ConfigTopic.Topic`, `ConfigTopic.CoreReads`,
`discovery.IsSupportedComponent`, `CommandRouter.Dropped`,
`DefaultCommandMaxQueued`, `DefaultCommandMaxQueuedBytes`,
`DefaultBirthCooldown`, `DefaultRestartLatch`.

## Owner calls

- Required checks: one `PATCH …/branches/main/protection/required_status_checks`
  with the full list `lint`, `test (ubuntu-latest)`, `test (macos-latest)`,
  `test (windows-latest)`, `codeql (go)`, `cover-check`, `vuln`,
  `fuzz-smoke` (CodeQL on app 15368 as today) — after the jobs ran green
  once on the pull request.
- Actions allow-list: `softprops/action-gh-release` is no longer used here.

## Lift-wave items (decision 58)

- A consumer that rebuilds a bundle retraction topic from a parsed
  `ConfigTopic` with `BundleConfigTopic(prefix, t.NodeID)` drops the object
  level of the four-level device form; use `ConfigTopic.Topic(prefix)`.
- `Runtime.Close` now cancels a birth replay: a consumer test that publishes
  a birth and closes at once waits for `OnResync` first.
- openccu-loom's own 30 s restart latch and `InstanceConfig.RestartLatch`
  now both apply; loom may keep its latch (audit entry) or drop it.
- Consumers that set `CommandConfig.QueueDepth` read the new
  `MaxQueued` / `MaxQueuedBytes` defaults; `Dropped` is a metric candidate.
- `Slug` decision (phase 1, decision 65): loom's `slug == "x"` scope check
  moves with any hashed fallback (`phase-0-slug-measure.md`).

## Pre-merge read

One Opus reviewer over `70a4632..06cecbb`, read-only with probes: no high.
Medium: the overflow warning flapped with handler throughput (proved: 201
starts, 200 ends for 200 handled) — fixed, the overflow ends only at half
the bounds (`TestCommandOverflowDoesNotFlap`). Low: the birth dispatcher
took a pending job after `Close` (fixed: re-checked at pickup);
`restart_refused` unlimited (fixed: noise-limited); the threat model's
**hold** rows become public at push, not merge (accepted, decision 66;
preamble says so). Notes: `peerText` on pure continuation bytes logs only
the length (harmless, kept); `cover-check` hides test output on failure
(pre-existing, phase 3); `Safe` doc said "whitespace" (fixed: ASCII space).
Verified by probe: `splitLevels`/`captureLevels` equal the old full split
(300 000 random cases), `ConfigTopic.Topic` round trip exact.
