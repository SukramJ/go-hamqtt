# Phase 0 verification — go-hamqtt (held)

Untracked (`held/`). Verifier: one Opus agent, 2026-11-30, read-only on the
worktree. Pins: HEAD `ae40bd1` on `review/p0` (the evidence and threat model
cite `4c6d9de`; `23d67a1` adds only the three fuzz files and the `Makefile`
targets, so every production `file:line` cited is unchanged). go1.27.4
linux/amd64; go-mqtt v1.9.0 and go-ha-catalog v0.5.0 from the module cache;
Home Assistant core 2026.11.3 (`92da9f1`, decision 59) under
`…/scratchpad/ha-core-2026.11.3/homeassistant`.

Probes (scratchpad = `/tmp/claude-1000/-home-markus-Dokumente-GitHub/8c1446e6-a1cb-4189-adb9-5670ce457358/scratchpad`):
the threat model's module `…/tm/probe/` re-run unchanged, and a copy
`…/verify/probe/v_test.go` (same `replace` onto the worktree, nothing
written there), all `GOMAXPROCS=2`, `-race` for V1/V2. `…/verify/mk/Makefile`
reproduces the `fuzz-smoke` shell construct.

| Probe | Result |
| --- | --- |
| P1 re-run (threat model `TestQueueGrowth`), 100 000 × 1 KiB on `dev/+/set`, one blocked handler | heap **+113.7 MiB**, 5.9 µs/msg on the read loop, **99 736** `publisher.command.backlog` lines (TM: 113.7 MiB, 99 744) |
| P3 re-run, 65 535-byte topic of 32 768 levels | 1 route **1.86 ms / 0.56 MiB** per message; 50 routes **45.1 ms / 25.06 MiB**; `ParseConfigTopic` 0.83 ms (TM: 3.0 / 74.7 ms, 1.89 ms — host load) |
| P6 re-run, 200 configs, births every ms for 1 s | 822 births → **2 200** publishes (11 replays back to back) (TM: 902 → 1 200) |
| P7 re-run, 50 000 non-retained configs inside a 500 ms window | `inspected=owned=unclaimed=50000`, `Inspect` called 50 000×, +3.8 MiB |
| V1 `Sweep` with a 200 ms budget, `Window: time.Hour`, a stall injected in `Unsubscribe` (after the window timer) | stall 0 / 30 / 45 ms → retracted 1, `nil`; **55 / 80 ms → retracted 0, `context deadline exceeded`** (the bare error of test-01); budget 2 s + 80 ms stall → retracted 1, `nil` |
| V2 the same pass inside `synctest.Test`, 20 runs + 1 timed | 20/20 retracted 1, `nil`; virtual elapsed exactly **150 ms** (the trim made observable) |
| M1 `fuzz-smoke`'s loop with a failing `-list` substitution and a failing `go test` | `make` prints "2 ok", **exit 0** |

## Verdicts — highs and mediums (all re-read)

| ID | Orig | Verdict | Reason (`file:line` at `ae40bd1`) |
| --- | --- | --- | --- |
| HQ-P0-test-01 | medium | **confirmed, medium** | The bare "context deadline exceeded" can only be `snapshot`'s `return ctx.Err()` (`sweep.go:465`): every other error of `Sweep` is wrapped `publisher: …` (`:256`, `:431`, `:445`) and the retraction loop breaks to `return result, nil` (`:333`, `:353`). V1 shows the mechanism exactly: the window is trimmed to 150 ms (`:427-434`), anything ≥ ~50 ms between the timer firing and `:465` (a late timer wake-up, a descheduled goroutine under `-race` with every `t.Parallel` test, a slow `Unsubscribe`) returns the error and retracts nothing; when the timer and `ctx.Done()` are both ready the `select` (`:447-450`) also picks at random. The Windows cause (which stall) stays inferred. Medium: `test (windows-latest)` is a required check. **Fix:** run the test body in `synctest.Test` (V2: deterministic, and it can then assert the 150 ms trim exactly, which wall time cannot); a 2 s budget is the fallback. Same for test-02 |
| HQ-P0-bound-20 | medium | **confirmed, medium; hold** | `command_pool.go:57-66` appends without limit, `:128-139` one warn per job past the soft depth; `command.go:1172-1180` clones and enqueues every routed delivery; `CommandConfig.QueueDepth` promises "never blocks and never drops" (`command.go:371-373`); `Stop` drains everything (`command.go:950-952`, doc `:915-919`). P1 re-measured. **Fix refinement:** a hard cap per worker in jobs and bytes that drops the new job and counts it, the backlog line on threshold crossings only — but keep `Stop`'s drain (it is a documented promise, `:915-919`, and the cap bounds it); do not make `Stop(ctx)` discard. Note for the owner: with the topic-keyed workers (FNV, a collision in 3 tries) a full queue drops a *victim's* commands on the same worker; a per-topic sub-cap limits that to the attacker's own topics only when the attacker cannot reach the victim's topic |

## Verdicts — sampled lows and notes

Evidence (lows and notes 4/5 read): test-02, cmd-03, tool-03, test-06.
Threat model (lows and notes 15/21 read): all five held rows, plus data-22,
cmd-20, conc-20, conc-21, disc-20, doc-20, cite-20, sup-20, sup-22.

| ID | Orig | Verdict | Reason |
| --- | --- | --- | --- |
| HQ-P0-test-02 | low | confirmed | `sweep_test.go:158-161` cancels after `testWindow/2` = 10 ms (`:16`); `acquireSweepSlot`'s `select` (`sweep.go:478-481`) or a cancel before the replay empties the result. Same class and fix as -01 |
| HQ-P0-cmd-03 | low | confirmed, **widened** | `set.go:55`, `:80-85`: only the plain form is trimmed and blank-checked; the wrapped string is used verbatim, so not only `{"val":""}` → `Text ""` but `{"val":" on "}` → `" on "` (then `Bool` fails, while plain `" on "` → `"on"`). The type doc's "arrive as the same Text" (`:35-38`) is false for both |
| HQ-P0-tool-03 | low | confirmed (read) | `cmd/hacheck/main.go:97-100`, `cmd/hadoctor/main.go:149-152` return `dump.Object`'s error from the visitor; `dump.Read` (`internal/dump/dump.go:51-52`) ends the run. Core logs and skips such a payload, so a finding is the faithful reading |
| HQ-P0-test-06 | note | confirmed; **ordered after test-50** | `ci.yml` jobs `lint`, `test` only. A CI job on today's target would be a required check that cannot fail (test-50) |
| HQ-P0-bound-21 | low | confirmed (P3 re-measured); hold ✓ | `command.go:1541` `strings.Split` per route per message in `resolveLocked` (`:1203-1214`) under `r.mu`; `publisher/topic.go:102` |
| HQ-P0-bound-22 | low | confirmed; hold ✓; **backlog-line part moves to bound-20** | payload sites `set.go:213-216`, `instance.go:288-289`, `:305-306` whole; the per-job `publisher.command.backlog` (`command_pool.go:135-138`) is bound-20's fix. Unroutable warn with the raw topic (`command.go:1162-1163`) belongs here too |
| HQ-P0-bound-23 | low | confirmed (P6 re-measured); hold ✓ | `birth.go:218-246`: any `online` (retained or live) enqueues a full `Republish`; the one-slot dispatcher (`:275-307`) collapses a burst but runs replays back to back |
| HQ-P0-peer-20 | low | confirmed (P7 re-measured); hold ✓ | `collect` takes `_ bool` (`sweep.go:266`). The fix is sound: go-mqtt's adapter passes `msg.Retain` (`gomqtt/gomqtt.go:129`, `:148`, `:187`), a broker sets RETAIN 1 only on subscribe-time delivery when Retain As Published is off, and the in-package fake replays with `true` (`fake_test.go:105-107`), so existing sweep tests stay green |
| HQ-P0-data-23 | low | confirmed, **narrowed**; hold ✓ | No `recover` in the module (`grep`). go-mqtt v1.9.0 now recovers every handler on its read loop (`pump.go:961-990`, `callHandler`), so `deliver`, `collect`→`Inspect` and `OnUnroutable` are covered on that transport; the command workers (`command_pool.go:110-119`) and the birth dispatcher (`birth.go:293-307`) are not. Fix: mirror `callHandler` (stack, no value, no topic; burst then rate) |
| HQ-P0-data-22 | low | confirmed (read) | `SweepRequest.Inspect` doc `sweep.go:136-151` says "collect the topics here and retract them" without naming the body as peer data |
| HQ-P0-cmd-20 | low | confirmed (read) | `instance.go:265-327`; on by default. Evidence for the grace option: openccu-loom already latches its own restart for 30 s (`cmd/openccu-loom/daemon_mqtt_maintenance.go:29-31`) |
| HQ-P0-conc-20 | low | confirmed (read); **hold until bound-20 merges** | `pool.enqueue` under `r.mu` (`command.go:1175-1180`) logs (`command_pool.go:131-138`) against `command.go:1121-1125`. Its prose describes the flood mechanics of bound-20, so it is held with it (or reworded) |
| HQ-P0-conc-21 | note | confirmed (read) | `birth.go:229` `WithoutCancel`; `Close` waits (`:249-257`, `:309-314`) |
| HQ-P0-disc-20 | low | confirmed (core read), **widened** | core `discovery.py:75-78` `TOPIC_MATCHER`, `:604-615`; core subscribes `<prefix>/device/+/+/config` (`:854`), so the 4-level device topic is real. Also: core subscribes only `<prefix>/<component>/…` for its supported components (`:845-849`), so a platform core does not know is never read by core but is parsed, counted and cleared here |
| HQ-P0-doc-20 | low | confirmed (core read) | `birth.go:193-196` vs core `const.py:315` `DEFAULT_RETAIN = False`, `:365-370` `DEFAULT_BIRTH` |
| HQ-P0-cite-20 | note | confirmed | `discovery/inspect.go:106-109` cites `:60-63` / `:399-409`; at 2026.11.3 `:75-78` / `:604-615` |
| HQ-P0-sup-20 | low | confirmed (`gh api` GET today) | open alerts #1, #2 `go/allocation-size-overflow`, `publisher/publisher.go:1140`, `:1141`, since 2026-10-06 |
| HQ-P0-sup-22 | note | confirmed (grep) | `cancel-in-progress: true` (`ci.yml:20`, `codeql.yml:21`, `release-on-tag.yml:19`), `cache: true` in `codeql.yml:32`, no `timeout-minutes` anywhere |

Not sampled (left as reported): test-04, err-05, data-20, data-21, tool-20,
sup-21, sup-23, data-24, doc-21.

## Duplicates and overlaps

No full duplicate between the two reports. Overlaps, one survivor each:

- The per-job backlog warning appears in bound-20, bound-22 and conc-20:
  **bound-20** owns it (log on crossings); bound-22 keeps the payload and
  unroutable sites; conc-20 keeps the lock order.
- The `Inspect` contract: **data-22** (low) survives for the "retract
  topics from a body" sentence; data-24 keeps `Command`/`OnUnroutable`
  fields and buffer lifetime. One doc commit.
- Maintenance ACL wording: **cmd-20** owns the `InstanceConfig`/README
  paragraph; doc-21's `SECURITY.md` links to it.
- `ParseConfigTopic`: bound-21's "count separators first" lands in the same
  rewrite as disc-20 (both parsers).
- test-01 and test-02: one fix commit (synctest), two IDs kept.

## New findings

| ID | Sev | Where | Claim | M/I |
| --- | --- | --- | --- | --- |
| HQ-P0-test-50 | **medium** | `Makefile` `fuzz-smoke` (`23d67a1`) | The recipe is one `sh -c` line without `set -e`: a failing `go test -fuzz` (a crasher) and a failing `go test -list` (a package that does not compile) are both swallowed, the loop goes on and the target prints "N targets ok" with exit 0 (M1). Only "every package fails" reaches `total=0`. The evidence's "a compile failure aborts the target" and its acceptance row "9 targets ok" therefore prove nothing; same defect as go-mqtt MQ-P0-test-05 (medium there). Fix: `set -e;` first, `listed=$$(…) \|\| exit 1`, and a bite proof (a target that fails → non-zero exit) before the CI job of test-06 | M |
| HQ-P0-bound-50 | note | `sweep.go:427-434`, `:451-465` | The trim reserves `min(1 s, remaining/4)` for the teardown (its own timeout is 5 s, `:455`) and every retraction; `snapshot` returns `ctx.Err()` even when the timer won. A broker whose UNSUBACK is slower than the reserve turns a full window into "retracted nothing" (V1 is the 200 ms instance of it). Fix: phase 1 C decides between a larger reserve and returning `nil` when the window completed (a change of `Sweep`'s error contract) | M (V1), I |
| HQ-P0-conc-50 | note | `command.go:1126-1181` | `deliver` unlocks `r.mu` by hand on each path, no `defer`. With go-mqtt v1.9.0 recovering handler panics on its read loop (`pump.go:973-990`), a panic under `r.mu` — today only the consumer's logger inside `enqueue` — no longer ends the process but leaves `r.mu` locked, and the next delivery blocks the read loop for good. conc-20's fix (log after unlock) removes the only consumer code under the lock; add a `defer`-safe unlock or a comment | I |
| HQ-P0-cmd-50 | note | `instance.go:316-326`, doc `:88-92` | Each live `restart` spawns `go i.cfg.Shutdown()`; nothing says `Shutdown` may be called repeatedly and concurrently. Every consumer passes an idempotent `cancel` or latches itself (grep: zendure, daikin, keba, mtec `cancel`; loom 30 s latch), so harmless today. Fix: `sync.Once` around the call, or say it on the field | M (grep), I |

## Hold check

The evidence (`phase-0-evidence.md`, committed locally in `ae40bd1`, not
pushed) names no held mechanism. The threat model's held **rows** are
right, but its "may be committed" prose describes them: Surface 1 last
paragraph (worker collision, queue front-running → bound-20), Surface 3's
P6 figures (bound-23), Surface 4's first gap (peer-20), Surface 5's log
figures (bound-22), Surface 8 bullets 1, 2 and 5 (conc-20/bound-20 flood,
data-23), the bound-20/-21/-22/-23/peer-20/data-23 detail paragraphs, and
candidate questions 1 and 4. Either publish `threat-model.md` only in the
fix pull request (recommended) or strip those passages. conc-20 joins the
held set until bound-20 merges.

## Register

Columns: original severity; verdict; final; held; fix shape (one line);
API = touches the exported surface or documented semantics of
`publisher`/`discovery`/`payload` (→ coordinator only, `CLAUDE.md`);
phase = 0 (this fix wave), 1 (package pass), 3 (docs/cite).

| ID | Orig | Verdict | Final | Held | Fix shape | API | Phase |
| --- | --- | --- | --- | --- | --- | --- | --- |
| HQ-P0-test-01 | medium | confirmed | medium | no | `synctest.Test` bubble, assert the 150 ms trim; fallback 2 s budget | no | 0 |
| HQ-P0-test-02 | low | confirmed | low | no | same bubble (or cancel from `Inspect`) | no | 0 |
| HQ-P0-cmd-03 | low | confirmed, widened | low | no | trim the unwrapped string, blank → `ErrEmptySet` (or document) | yes (`ParseSet` semantics) | 1 |
| HQ-P0-tool-03 | low | confirmed | low | no | malformed payload → blocking finding for its topic, go on | no | 1 |
| HQ-P0-test-04 | note | not sampled | note | no | assert on the synchronous `Supervised` call | no | 1 |
| HQ-P0-err-05 | note | not sampled | note | no | comment as unreachable or drop locally | no | 1 |
| HQ-P0-test-06 | note | confirmed | note | no | `fuzz-smoke` CI job (after test-50) + required-check `PATCH` (owner `gh api`) | no | 0 |
| HQ-P0-bound-20 | medium | confirmed | medium | **yes** | per-worker job+byte cap that drops and counts, warn on crossings, `Stop` drain kept | yes (additive `CommandConfig` fields; `QueueDepth` "never drops" changes) | 0 |
| HQ-P0-bound-21 | low | confirmed | low | **yes** | split once per delivery or zero-alloc walk; separator count first in `ParseConfigTopic` | no | 0 |
| HQ-P0-bound-22 | low | confirmed | low | **yes** | one constant-bounded truncation helper for peer text; rate-limit unknown/rejected | no | 0 |
| HQ-P0-bound-23 | low | confirmed | low | **yes** | minimum interval between replays with one trailing replay | yes if a `Config` field (additive); no if an internal constant | 0 |
| HQ-P0-peer-20 | low | confirmed | low | **yes** | `collect` drops `retained == false`; optional topic cap in `SweepResult` | yes (`Sweep` semantics) | 0 |
| HQ-P0-cmd-20 | low | confirmed | low | no | doc the ACL on `InstanceConfig`/README; restart grace after start (Q3) | yes (doc; grace = behaviour) | 0 |
| HQ-P0-conc-20 | low | confirmed | low | **yes (with bound-20)** | `enqueue` returns depth; log after `r.mu.Unlock()` | no | 0 |
| HQ-P0-data-20 | low | not sampled | low | no | `Safe` maps controls, non-characters, U+2028/9 and a leading `$` | no (`topic`; behaviour + CHANGELOG) | 1 |
| HQ-P0-data-21 | low | not sampled | low | no | doc lossiness; hashed fallback after measuring fleets | no (`topic`), output of `discovery` naming changes | 1 |
| HQ-P0-data-22 | low | confirmed | low | no | `Inspect` doc: body is peer data, only retract under own root | yes (doc) | 0 |
| HQ-P0-data-23 | low | confirmed, narrowed | low | **yes** | `recover` in worker and dispatcher, as go-mqtt `callHandler` | yes (handler contract) | 0 |
| HQ-P0-disc-20 | low | confirmed, widened | low | no | `device/<node>/<obj>` as a document; expose core's id class; unknown platforms | yes (`ConfigTopic`, `ParseConfigTopic`) | 1 |
| HQ-P0-tool-20 | low | not sampled | low | no | escape non-printables in both report writers and `dump.Read`'s error | no | 1 |
| HQ-P0-sup-20 | low | confirmed | low | no | drop or bound the two capacity hints; do not dismiss | no | 0 |
| HQ-P0-sup-21 | low | not sampled | low | no | `v*` only, ancestor-of-main check, test job read-only, `persist-credentials: false` | no | 0 |
| HQ-P0-doc-20 | low | confirmed | low | no | state core's non-retained default (cite per decision 59) | yes (doc, reference claim) | 3 |
| HQ-P0-conc-21 | note | confirmed | note | no | cancellable replay context cancelled by `Close` | yes (`Close` behaviour) | 1 |
| HQ-P0-data-24 | note | not sampled | note | no | contract paragraphs on peer fields, sizes, buffer lifetime (or clone) | yes (doc) | 3 |
| HQ-P0-cite-20 | note | confirmed | note | no | update the two line numbers | no | 3 |
| HQ-P0-sup-22 | note | confirmed | note | no | `cancel-in-progress` off on `main`, `cache: false` in CodeQL, `timeout-minutes` | no | 0 |
| HQ-P0-sup-23 | note | not sampled | note | no | `CODEOWNERS`, fix the stale comment | no | 0 |
| HQ-P0-doc-21 | note | not sampled | note | no | `SECURITY.md` + README trust section | no | 0 |
| HQ-P0-test-50 | — | new | medium | no | `set -e`, checked `-list`, bite proof | no | 0 |
| HQ-P0-bound-50 | — | new | note | no | larger reserve or `nil` after a completed window | yes (`Sweep` error contract) | 1 |
| HQ-P0-conc-50 | — | new | note | no | falls out of conc-20; `defer`-safe unlock | no | 0 |
| HQ-P0-cmd-50 | — | new | note | no | `sync.Once` around `Shutdown` or doc it | yes (`InstanceConfig`) | 1 |

Counts (33 rows: 7 evidence + 22 threat model + 4 new): confirmed 20
(3 widened or narrowed), regraded 0, refuted 0, duplicate 0, not sampled 9,
new 4 (one medium). Mediums at the end: test-01, bound-20, test-50; no high.

## Recommended fix wave (phase 0)

Coordinator (public API, held): bound-20 + conc-20 + conc-50 (one
`command_pool.go`/`command.go` change), bound-21, bound-22, data-23,
peer-20, bound-23 (after Q4), cmd-20 + data-22 docs. One implementer
(disjoint files): `Makefile` (test-50 first), `sweep_test.go`
(test-01/-02), `ci.yml`/`codeql.yml`/`release-on-tag.yml`/`dependabot.yml`/
`CODEOWNERS` (test-06, sup-21, -22, -23), `publisher.go:1140-1141`
(sup-20), `SECURITY.md` (doc-21). Then `make check`, `make cover-check`,
`make generate-check`, `make fuzz-smoke` (fixed) by the coordinator.

## Owner questions (recommendation first)

1. **bound-20 queue:** a per-worker cap in jobs and bytes that drops new jobs, counted, warned on crossings, `Stop` still drains (recommended) — or unbounded and documented — or a `Stop(ctx)` that discards (breaks the documented drain promise).
2. **data-20/-21 topic strings:** widen `Safe` now, `Slug`'s fallback after measuring the fleets (recommended) — or both now — or document only.
3. **cmd-20 maintenance:** doc plus a restart grace period after start, as loom's 30 s latch (recommended) — or doc only — or opt-in maintenance (flips every consumer).
4. **bound-23 birth:** a cooldown with one trailing replay (recommended) — or the collapse alone.
5. **test-01/-02 shape:** `synctest` bubble, the 150 ms trim asserted exactly (recommended) — or a 2 s wall-clock budget.
6. **Publishing the threat model:** only in the fix pull request, whole (recommended) — or now with the held passages above stripped.
7. **data-23 panics:** recover in the worker and the birth dispatcher, logged as go-mqtt v1.9.0 does (recommended) — or document that a handler panic ends the process.
8. **cmd-03 `{"val":…}`:** trim and treat blank as `ErrEmptySet`, like the plain form (recommended, behaviour change in phase 1) — or document the difference.
