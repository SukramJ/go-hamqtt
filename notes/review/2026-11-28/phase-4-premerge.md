# Phase 4 — pre-merge read of the fix delta (review/p4)

- **Unit:** phase-4 pre-merge reader (Opus), read-only on the repo (this file only). IDs `PM-01…`.
- **HEAD:** `8d8cb23` (`review/p4`); delta `git diff 914761b..HEAD` (18 files, +997/−117), read in full.
- **Inputs:** `held/phase-4-run1-verify.md` (fix shapes), core 2026.11.3 at `SCRATCH/core` (`components/mqtt/discovery.py:72-80, :598-620, :828-860`), consumers at `SCRATCH/consumers` (grep).
- **Measured** in `SCRATCH/p4/premerge-probe/` (`head` = `git archive HEAD`, `base` = `git archive 914761b`, mutants `m1…m5`), always `GOMAXPROCS=1 go test -p 1`:
  - bites: `m1`/`m3` = pre-fix re-retract (unstamped, unmarked), `m2`/`m4` = stamped but **unmarked** (K's shape), config/state plane; `m5` = `nfWalk.enter` without the path check;
  - probes `zz_pm_order_test.go` (verifier's order), `zz_pm_inflight_test.go` (in-flight publish, memory after replay), `zz_pm_data_test.go` (perf, json.Number, named pointer/[]byte);
  - `go test -race -count=3 -run 'TestP4|TestInboundErrors|TestPMVerifierOrder' ./publisher ./script/citecheck` green; `go test ./publisher ./discovery ./model ./script/citecheck` green at HEAD.

## Verdict per fix row

| Row | Verdict |
| --- | --- |
| doc-101 | done; Stop doc matches `closeWithin` (`command_pool.go:300-326`, negative = `close`), `stop_discarded` at `command.go:1113`. |
| data-102 | done (`peerText` in the three errors); test + AST guard. |
| conc-103 | done (doc on `Config.OnResync`). |
| conc-140 | shape as asked (stamp + mark, both planes; waits in `Runtime.Publish`/`PublishBundle`, `StatePublisher.Publish`/`PublishStatus`; `PublishValue`/`PublishComponent`/`PublishComponentValue` reach them; `Pulse`/`PulseStatus` are non-retained and rightly do not wait). Lock order sound (mu never held across `tr.Publish`; marks closed in defers, also on transport error/ctx cancel/panic). Verifier's order fixed: measured — `TestPMVerifierOrder` red on `m1`, `m2`, `m4`, green at HEAD. **But** PM-01 (config-plane in-flight case regressed) and PM-02 (mark half untested). |
| data-141 | done; cycle terminates on all four entry points (bite: `m5` → `Envelope.JSON` still walking after 2 s). No perf regression (200k-wide `[]any` with a NaN: 587 ms base, 616 ms head). PM-07 (dead `errValueCycle`). |
| err-149 | done (`status.go:233-237`). |
| data-142 | done incl. the Marshaler/TextMarshaler exclusion; PM-05, PM-06. |
| disc-143 | done; no consumer calls `PublishComponent` (measured grep over the nine `origin/main` exports: 0 call sites), so the platform check rejects nothing a consumer passes today. Citations `discovery.py:75-78`, `:604-615`, `:833-857` hold. |
| api-144/180 | Migration sentences checked against code: all true (BirthPayload v0.41.0 compared trimmed against `online`, `git show v0.41.0:publisher/birth.go:219`; Shutdown `sync.Once` `instance.go:408-418`; hacheck/hadoctor exit 2 for unreadable capture `cmd/hacheck/main.go:84-90`; default node id `topic.Slug(dev.UID())` `discovery/naming.go:18-20`; `component_withheld` `publisher.go:1153`). No consumer named in the present tense. |
| api-145/146 | done (`Runtime.BirthTopic`, `Deprecated:` on `BirthTopic(prefix)`; `discovery.Dynamic` removed, CHANGELOG names the method `DiscoveryTriggers` correctly). |
| tool-104, doc-148 | done; citecheck tests are filepath-clean (`FromSlash`/`ToSlash`), not parallel with `t.Chdir`. Field docs checked against `Identity.Equal` (`model/device.go:132-139`, IDs only), `Enum.Label`, bundle keys. |

## Findings

| ID | Sev | file:line | Claim | Evidence | Fix |
| --- | --- | --- | --- | --- | --- |
| PM-01 | low | `publisher/publisher.go:1696-1700` → `sweep.go:580-596` (`settleRetractionLocked`, `publisher.go:1092-1108`) | conc-140 on the config plane reuses the sweep's settle, which assumes no publish was in flight (the sweep skips `announced` topics, `sweep.go:371`; the replay does not). A `Publish` stamped before the re-retraction was decided and settled before it lands is **deleted** from `declared` (plus `keepLocked(t,nil)`, `releaseOwnerLocked`): it returned `sent=true`, the broker holds `""`, `Declared()` is empty, and the next birth replay does not restore it. Base `914761b` restored it at the next birth (that was the verifier's reason for grading the class low). Contradicts the new doc ("one already in flight … settles ungated", `publisher.go:1714-1720`) and CHANGELOG ("keeps its gate open … Before, the entity could stay deleted until the next birth"). `StatePublisher.reEvict` (`state.go:976-988`) keeps the entry ungated — the planes disagree. | **Measured** `zz_pm_inflight_test.go`: HEAD `broker="" declared=[]`, second `Republish` replayed 0; base `declared=[topic]`, second replay restored `{"v":2}`. | A replay variant of the settle, as `reEvict`: when `declared[t]` exists at settle (only an in-flight write can have recorded it while the mark held), keep it with `gated=false` and leave `kept`/owners alone; otherwise `settleRetractionLocked`. Red test: the probe — after the replay `Declared()` holds t and a second `Republish` puts `newP` back. |
| PM-02 | low | `publisher/review_p4_test.go:272-366` | `TestP4ReplayReRetractKeepsALaterPublish` bites only the stamp: it is green on `m2`/`m4` (stamped, unmarked; `-count=5`) and red only on `m1`/`m3`. The second half ("waits for it and lands after it") does not prove the wait: the beside goroutine may run after the re-retraction anyway. The verifier's order — the reason the mark exists — has no red test. | **Measured** bites above; `TestPMVerifierOrder` (probe) red on `m2` (config) and `m4` (state), green at HEAD. | Add the verifier's order (publish started from the re-retract's `before`, its `after` held until the re-retract settled, then an identical publish must reach the broker). Deterministic form: use `Runtime.retractWait` for the config plane and an equivalent test hook in `awaitReEvictLocked` for the state plane instead of my 300 ms select. |
| PM-03 | note | `publisher/sweep.go:370-378` | The sweep sets `r.retracting[t]` without awaiting an existing mark; now that a replay also marks, a sweep retracting the same topic (unclaimed while the consumer's `Retract` left it undeclared) overwrites the replay's mark and the replay's defer deletes the sweep's. A publish then skips the wait for the sweep's retraction; the stamp still opens the gate, so the cost is the ordering only. | Inferred (code read). | `awaitRetractionLocked(ctx, t)` before `claimsLocked` in the sweep loop. |
| PM-04 | note | `sweep.go:587` via conc-140 | Same root as PM-01: a `PublishBundle` in flight (`announced`, `keepUnion` done, document publish waiting on the mark) loses its `kept` set to the re-retract's `keepLocked(t,nil)` until its own `keep` after the publish; a sweep in that window may retract a per-entity config the old document withheld. | Inferred. | Covered by PM-01's fix (do not touch `kept`/owners when `announced[t] > 0` or an entry was recorded). |
| PM-05 | note | `publisher/state.go:1300-1322` | `json.Number` (a named string without `MarshalJSON`; encoding/json special-cases it) now passes through `renderNamedScalar`: `json.Number("")` → `""` (was `0`; `Publish` now returns `ErrEmptyStatePayload`), `json.Number("abc")` → `abc` (was an error). | **Measured** `zz_pm_data_test.go` base vs head. | Exclude `json.Number` in the type switch (marshal gives the same bare literal for a valid number), or validate it; not in CHANGELOG. |
| PM-06 | note | `publisher/state.go:1300-1322` | A pointer to a named scalar (`*Mode`) is still JSON-quoted and a named `[]byte` still base64, while plain `[]byte` passes raw; CHANGELOG's "a value of a named scalar type renders as its kind" holds for non-pointer values only. Unchanged from base. | **Measured** (`"\"heat\""`, `"\"YWI=\""` on both). | Deref one pointer level and add `Kind()==Slice && Elem==Uint8` in `renderNamedScalar`, or say "non-pointer" in the CHANGELOG. |
| PM-07 | note | `publisher/nonfinite.go:19, :150-153` | `errValueCycle` is unreachable: `null` calls `has(rv)` first, and `has` returns false on a revisit, so `null` returns before `enter` can fail. Its doc calls it "the walk's answer for a value that contains itself"; the actual answer is json's cycle error (as CHANGELOG says). | Inferred (code read); no test reaches it (`TestP4CyclicValueIsRefusedNotWalked` sees json's error). | Drop `errValueCycle` and the `!ok` branch in `null`, or make it the reported error and say so. |

Docs/citations in the delta: every core file:line cited (`discovery.py:75-78`, `:604-615`, `:833-857`) exists at 2026.11.3 and says what the sentence claims. Tests: no goroutine counting; timeouts only on the failure path (2 s / 5 s); helper names `p4*`/`TestP4*`/`writeFiles`/`fakeCore` compile in-package without collision; no Windows/macOS-specific path or timing dependence found.

## Summary

| Severity | Count | Rows |
| --- | --- | --- |
| high | 0 | — |
| medium | 0 | — |
| low | 2 | PM-01, PM-02 |
| note | 5 | PM-03 … PM-07 |
| held | 0 | |

Recommendation: fix PM-01 and PM-02 before merge (small, same function, symmetric with the state plane); PM-03/PM-05/PM-07 cheap in the same pass; PM-04 follows PM-01; PM-06 doc or accept.
