# Phase 0 — mechanical evidence (go-hamqtt)

- **Code:** branch `review/p0`, HEAD `4c6d9de` (baseline `f65d57d`, the
  plan notes, and the lift to go-mqtt v1.9.0 / go-ha-catalog v0.5.0 with
  the catalog decoded once). The three fuzz files and the `Makefile`
  change are in the working tree, uncommitted (list at the end). The
  coordinator's gates ran before they existed; `make check` and
  `make fuzz-smoke` must run again with them.
- **Toolchain:** go1.27.4 linux/amd64, gofumpt v0.11.0 and golangci-lint
  v2.14.0 (the `Makefile` / `ci.yml` pins).
- **Date:** 2026-11-30. Coordinator gates 07:08:39–07:14:27Z; this agent's
  fuzz runs and probes after that.
- **Machine:** 5 cores, Linux 7.0.0-44. Every command of this agent was
  pinned to two cores (`GOMAXPROCS=2`, `-p 2`, fuzz `-parallel 2`,
  `golangci-lint --concurrency=2`); the coordinator ran its gates on three
  in parallel.

## Guards

From the coordinator's summary (`scratchpad/gates/summary.txt`), HEAD
`4c6d9de`. `make check`, `make cover-check` and `make generate-check` are
not in that summary; they are the coordinator's to record.

| Guard | Result | Duration | Summary |
| --- | --- | --- | --- |
| `make test-cover` | ok | 56 s | `coverage.out` (atomic); `publisher` 96.0 %, `publisher/gomqtt` 94.4 %, `discovery` 93.3 %, `payload` 98.5 %, `topic` 93.3 %, `model` 84.5 %, `script/genfields` 0.0 % |
| weighted re-measure | ok | 22 s | per-package statement coverage as above |
| `govulncheck ./...` | ok | 5 s | **No vulnerabilities found** |
| `GOARCH=386 go test ./...` | ok | 24 s | every package ok |
| stress, timing tests, `-cpu 1` | ok | 38 s | `publisher` 34.6 s, no failure |
| stress, timing tests, `-cpu 1,2` | ok | 54 s | `publisher` 52.3 s, no failure |
| `TestSweepTrimsTheWindowToTheBudget`, `-cpu 1` | ok | 54 s | no failure on Linux |
| `TestSweepTrimsTheWindowToTheBudget`, `-cpu 1,2` | ok | 95 s | no failure on Linux |

The Windows failure does not reproduce on Linux as written; the reading
in HQ-P0-test-01 explains it.

## Fuzz targets

None existed at the baseline. Nine targets in three new files, helpers
prefixed `fz`. Each run: `GOMAXPROCS=2 go test -run '^$' -fuzz '^FuzzX$'
-fuzztime 60s -parallel 2 ./pkg/`. No crasher; nothing written to
`testdata/fuzz/`.

| Target | Package | Invariants beyond "never panics" | Execs (60 s) | New interesting | Result |
| --- | --- | --- | --- | --- | --- |
| `FuzzParseSet` | `publisher` | does not write to its input; an error is `ErrEmptySet` or `ErrMalformedSet` and comes with a zero value; a success is Text xor Params; Params is valid JSON; a plain Text parses back to itself | 561 322 | 283 | PASS |
| `FuzzParseConfigTopic` | `publisher` | a parse is one of the three forms with its mandatory segments non-empty; it renders back to the same topic (`EntityConfigTopic`, `BundleConfigTopic`, the node-less form); builder output from slash-free segments parses back to them | 527 318 | 9 | PASS |
| `FuzzFilterAgreesWithGoMQTT` | `publisher` | `ValidateFilter` accepts exactly what go-mqtt v1.9.0 `protocol.ValidateTopicFilter` accepts, wrapping `ErrInvalidFilter`; for an accepted filter and a valid topic name `MatchFilter` equals `protocol.MatchTopic`; a wildcard-free, non-shared filter matches only itself, valid or not | 452 860 | 92 | PASS |
| `FuzzMaintenance` | `publisher` | through a started router on the in-memory broker (`newMaintenanceRig`): the restart path (`Supervised` called) is reached only by a live message on exactly `set/restart`; a log level is set only by a live message on exactly `set/loglevel` whose value names it | 229 655 | 116 | PASS |
| `FuzzRead` | `internal/dump` | an error names its line; the visited records, re-encoded one per line, read back as the same records | 564 050 | 302 | PASS |
| `FuzzObject` | `internal/dump` | `IsEmpty` ⇒ `Object` returns no body and no error; an object and the same object wrapped in a JSON string decode alike | 826 604 | 387 | PASS |
| `FuzzValidateBody` | `discovery` | the body is not written to; the shared catalog copy stays pristine (`CatalogCopyIsPristine`, every 512th exec) | 333 624 | 203 | PASS |
| `FuzzInspect` | `discovery` | deterministic; every finding names the document or an existing component; neither `Inspect` nor `Validate` writes to the bundle; catalog pristine | 446 848 | 69 | PASS |
| `FuzzContain` | `discovery` | with and without `StripWarnings`: kept and withheld partition the input's components; nothing kept fails a second `Inspect`; containing the result again keeps the same set and the same `Publishable`; the input is not written to; catalog pristine | 501 042 | 42 | PASS |

The discovery targets decode the fuzz bytes as the package does: a body
as `map[string]any` (`validate.go:206-216`), a component rebuilt with
`componentFromBody` (`contain.go:281-326`), falling back to the
identity-plus-Extra form it uses itself. The file is an internal test
(`package discovery`) for that reason.

Not done: a bite proof per invariant (no production change was allowed);
the filter differential is the standing form of
`TestFilterRulesAgreeWithGoMQTT` (`command_test.go:1557`), whose 109
`$share` disagreements it would have caught.

### `Makefile`

- `fuzz-smoke`: for each package of `go list ./...`, lists `^Fuzz` with
  `go test -list` (a compile failure aborts the target, it is not read as
  "no targets"), runs each target for `FUZZTIME` (default 10s) with
  `GOMAXPROCS=$(FUZZPROCS)` and `-parallel $(FUZZPROCS)` (default 2), and
  fails when the total is zero (go-modbus MB-P1-sup-50). The zero-target
  branch is read, not executed.
- `vuln`: `govulncheck ./...`.
- No CI job: `.github/workflows` was out of scope (HQ-P0-test-06).

## Acceptance

| Command | Result |
| --- | --- |
| `GOMAXPROCS=2 go test -race -count=1 -p 2 ./publisher/ ./discovery/ ./internal/dump/` | ok (2.5 s, 49.9 s, 1.1 s; `discovery` took 46.2 s in the coordinator's run without the fuzz seeds) |
| `gofumpt -l` on the three files (v0.11.0) | empty |
| `golangci-lint run --concurrency=2 ./publisher/ ./discovery/ ./internal/dump/` | 0 issues |
| `make fuzz-smoke FUZZTIME=3s` | 9 targets ok |

## Uncovered peer-reachable error paths

Zero-count blocks of `coverage.out` (HEAD `4c6d9de`) in the inbound files.
The full list is `scratchpad/uncov.txt`, the code in `scratchpad/uncov-src.txt`.

**Reachable by a peer or by a broker's behaviour, untested:**

| Range | Path |
| --- | --- |
| `publisher/sweep.go:439-440` | a delivery after the window closed (the gate the comment at `:410-412` rests on) |
| `publisher/sweep.go:460-463` | the snapshot unsubscribe fails: the wildcard handler stays installed |
| `publisher/sweep.go:431-432` | no budget left for a window |
| `publisher/sweep.go:333` | the context ends during the retractions: the loop breaks and `Sweep` returns `nil` with a short `Retracted` (`:356-360`) |
| `publisher/birth.go:231-234` | the replay after a birth fails (`publisher.birth.resync` warning) |
| `publisher/command.go:946-947` | `Stop`'s unsubscribe fails |
| `publisher/command.go:1214` | two equally specific routes for one topic |
| `publisher/command.go:1408-1409` | `splitShared` on a malformed `$share` filter |
| `publisher/command.go:1708-1709` | a component body that does not decode |
| `publisher/instance.go:310-312` | `loglevel` with no `SetLogLevel` configured |
| `publisher/set.go:151-152` | `Enum` matching a label's default text |
| `publisher/gomqtt/gomqtt.go:148-149` | the No Local subscription's delivery callback |
| `internal/dump/dump.go:51-52` | `visit` returning an error (both tools' abort path, HQ-P0-tool-03) |
| `internal/dump/dump.go:72-73`, `:95-96` | a payload that opens with `"` and is not a JSON string (now covered by `FuzzObject`) |
| `discovery/contain.go:247-273` | `stripKey` refusals: a malformed `availability[i].key`, an index out of range, an absent key |
| `discovery/contain.go:284-323` | `componentFromBody` giving up (no exact round trip) |
| `discovery/inspect.go:845-849` | a number entity's legacy unit (`AmbiguousUnits`) |
| `discovery/inspect.go:722`, `:727` | `availability` neither list nor object; a non-object entry |
| `discovery/inspect.go:893-895` | `asFloat` on a JSON number type it does not list |
| `cmd/hacheck/main.go:182-183`, `:189-190` | a non-`ValidationError` from `ValidateBody`; warnings |
| `cmd/hadoctor/main.go:151-155` | `dump.Object` failing (HQ-P0-tool-03) or returning no body |

**Unreachable or not peer-driven** (defensive, HQ-P0-err-05):
`set.go:69-70` and `:83-84` (after `json.Valid` the decode cannot fail),
`bundle.go:294-305`, `:328-333`, `validate.go:213-214` (re-reading this
package's own `json.Marshal` output), `validate.go:513-523`,
`inspect.go:378-380`, `:470-471`, `:488-489` (embedded catalog),
`instance.go:139-150` (constructor panics and defaults),
`command.go:1077-1079` (2²⁸ subscription identifiers).

## Timing tests in `publisher`

Read: every `time.Sleep`, `time.After`, `WithTimeout` and short window in
`publisher/*_test.go`.

| Test | Where | Class | Risk |
| --- | --- | --- | --- |
| `TestSweepTrimsTheWindowToTheBudget` | `sweep_test.go:184-198`, budget `:189` | short budget: the window is trimmed to 150 ms of a 200 ms deadline, leaving 50 ms for everything after the timer | **failed on Windows** (HQ-P0-test-01) |
| `TestSweepKeepsWhatTheWindowSawWhenTheContextEnds` | `sweep_test.go:149-178`, sleep `:159` | a goroutine cancels 10 ms after start, racing the `Sweep` it is meant to interrupt after the replay | can fail if `Sweep` takes > 10 ms to reach `Subscribe` (HQ-P0-test-02) |
| `TestSheRestartWithEmptyPayloadFires` | `instance_test.go:435-438` | negative assertion after a fixed 50 ms sleep; `Shutdown` runs on its own goroutine (`instance.go:325`) | false pass only, not a flake (HQ-P0-test-04) |
| `TestCommandRouterHandlerRunsOffTheReadLoop` | `command_test.go:771-774` | "Stop has not returned" checked by a 100 ms wait | false pass only (HQ-P0-test-04) |
| `TestRunStatsPublishes` | `instance_test.go:366-369` | polls up to 5 s | safe |
| `TestLatencySummarisesAcknowledgedPublishes`, `TestLatencyIgnoresASlowFailure` | `state_test.go:626`, `:646`, `:1022` | `slowTransport` sleeps 1–2 ms and asserts a positive median | safe: monotonic clock, only `> 0` asserted |
| the 1 ms windows | `supersede_observed_test.go:17`, `conformance_invariants_test.go:595`, `:680` | the fake replays retained messages inside `Subscribe` (`fake_test.go:89-108`), before the timer starts | safe with the fake |
| `time.After(2 s / 5 s)` waits | `birth_test.go:153`, `:205`, `command_test.go:753`, `:759`, `:778`, `:853`, `:1153`, `instance_test.go:243`, `:442` | generous upper bounds | safe |

The "helper reads state after starting the goroutine it races" class of
the go-mqtt run was not found: `maintenanceRig.send` waits with
`WaitIdle` (`instance_test.go:184-187`) before any assertion.

## Findings

### HQ-P0-test-01 — medium — the sweep budget test leaves 50 ms after the window

`publisher/sweep_test.go:184-198`; `publisher/sweep.go:427-434`, `:451-465`.

**Claim.** The test gives `Sweep` a 200 ms deadline. `snapshot` trims
the window to `remaining - min(1s, remaining/4)` = 150 ms, then after the
timer runs `Unsubscribe` and returns `ctx.Err()`. Any stall of ≥ 50 ms
between arming the timer and that return — the timer firing late, the
goroutine descheduled on a loaded runner with every `t.Parallel` test of
the package and `-race` — turns a full window into
`context.DeadlineExceeded`.

**Measured.** The failure text "sweep: context deadline exceeded"
(run 45718613336) is the bare context error: the other two error returns
before it carry a `publisher:` prefix (`sweep.go:256`, `:444`), and the
retraction loop returns `nil` when the context ends (`:333`, `:360`), so
the error came from `snapshot`'s `return ctx.Err()` (`:465`). On Linux,
`-cpu 1` and `-cpu 1,2` stress runs passed (coordinator).
**Inferred.** The ≥ 50 ms stall on the Windows runner; not reproduced.

**Fix.** A 2 s budget (window trimmed to 1.5 s, 500 ms margin) still pins
the trim, since `Window: time.Hour` would otherwise exceed the deadline;
or assert on the trimmed window through a hook instead of wall time.

### HQ-P0-test-02 — low — the context-ends test cancels on a 10 ms timer

`publisher/sweep_test.go:149-178`, `:158-161`; `sweep.go:255-257`,
`sweep.go:478-481`.

**Claim.** The cancel goroutine sleeps `testWindow/2` (10 ms) and assumes
`Sweep` has by then subscribed and received the replay. If it has not,
`acquireSweepSlot`'s `select` may take `ctx.Done()` (random choice when
both are ready) and `Sweep` returns an empty result: the test fails on a
correct runtime. Same class as -01, read only.
**Fix.** Cancel from the `Inspect` callback of the request (it runs after
the replay delivered the config) instead of a timer.

### HQ-P0-cmd-03 — low — `{"val":""}` is a value, a blank plain payload is not

`publisher/set.go:55-57`, `:80-85`; `ErrEmptySet` doc `:21-25`; type doc
`:35-38`.

**Claim.** A blank plain payload is `ErrEmptySet`, but `{"val":""}` yields
`Text ""` and `{"val":"   "}` yields `Text "   "`, both with a nil error —
though the type promises a plain value and its `{"val": …}` form "arrive
as the same Text".
**Measured** (probe test, removed): `{"val":""}` → `text="" err=<nil>`;
`{"val":"   "}` → `text="   " err=<nil>`; `"   "` → `ErrEmptySet`.
**Inferred.** A `NormalizeSet` router hands the wrapped blank to the
handler where it drops the plain one.
**Fix.** Trim the unwrapped string and report `ErrEmptySet` when it is
empty, or document the difference; a behaviour change, so phase 1 decides.

### HQ-P0-tool-03 — low — one malformed config payload stops both tools

`internal/dump/dump.go:28-33`; `cmd/hacheck/main.go:97-100`;
`cmd/hadoctor/main.go:149-152`.

**Claim.** `dump.Read`'s doc separates a malformed capture (an error) from
a schema violation (a finding). Both tools return `dump.Object`'s error
from the visitor, so a retained payload under a config topic that is not
a JSON object aborts the whole run, and nothing after that line is
checked. Anyone who can publish retained under the discovery prefix
can do that; it is loud (exit 2), not silent.
**Measured.** A two-line capture, line 1
`{"topic":"homeassistant/sensor/a/b/config","payload":"not json"}`:
`hacheck: line 1 (…): invalid character 'o' in literal null` and the same
from `hadoctor`, both exit 1, line 2 never reported.
**Fix.** Report the payload as a blocking finding for that topic and go
on; keep the error for a line that is not a record.

### HQ-P0-test-04 — note — negative assertions by fixed wait

`publisher/instance_test.go:434-438`; `publisher/command_test.go:771-774`.

**Claim.** "Did not happen within 50 ms / 100 ms" passes when the event
is merely late. In the restart test `Shutdown` runs on its own goroutine
(`instance.go:325`), so a retained restart that wrongly reached it could
fire after the check. **Inferred.** **Fix.** Observe the synchronous step
(`Supervised` is called inline, `instance.go:318`), as `FuzzMaintenance`
does.

### HQ-P0-err-05 — note — defensive branches that cannot run

`publisher/set.go:69-70`, `:83-84`; `discovery/bundle.go:294-305`,
`:328-333`; `discovery/validate.go:213-214`.

**Claim.** Each follows a step that already guarantees success (`json.Valid`
before `Unmarshal`; re-reading `json.Marshal` output). They count against
the unweighted per-function coverage gate. **Fix.** Keep and comment as
unreachable, or drop where the guarantee is local; phase 1.

### HQ-P0-test-06 — note — the fuzz gate has no CI job

`Makefile` (`fuzz-smoke`, new); `.github/workflows/ci.yml:36-90`.

**Claim.** The nine targets run only when someone types `make fuzz-smoke`.
The plan's row 0 asks for a CI job; workflows were out of this agent's
scope. **Fix.** A `fuzz-smoke` job (ubuntu, `FUZZTIME=10s`, a
`timeout-minutes`), made a required check by the full-list `PATCH`
(lesson in `decisions.md`).

No open security weakness was found by this agent; nothing is held in
`held/phase-0-evidence-held.md`.

## Drift at HEAD in "Facts the cut rests on"

Bullets touched by this work, read at `4c6d9de`:

- **Discovery:** `ValidateBody` is `validate.go:183` (plan `:182`),
  `Inspect` `inspect.go:370` (`:369`), the body decode
  `validate.go:212` (`:211`); `bundle.go:293`, `:303`, `:331` and
  `contain.go:287`, `:309` unchanged.
- **Catalog loads per call:** superseded by the lift.
  `loadCatalog` (`validate.go:509`, `sync.OnceValues`) decodes the four
  tables once; `loadTables` is `validate.go:527-530`. An exported test
  hook `CatalogCopyIsPristine` (`export_test.go`) checks that nothing
  writes to the shared copy; the discovery fuzz targets call it.
- **Inbound commands, payload parsing, retained reads, tools:**
  `command.go:1462`, `:1529`, `set.go:53`, `topic.go:97`,
  `sweep.go:237`, `:415`, `:427-434`, `:455-463`, `:470-488`,
  `dump.go:34`, `:39` unchanged. The differential test starts at
  `command_test.go:1557` (plan `:1563-1581` is its body).
- **Gates:** `fuzz-smoke` and `vuln` now exist in the working tree.

## Files

Added (uncommitted):

- `publisher/fuzz_test.go` — `FuzzParseSet`, `FuzzParseConfigTopic`,
  `FuzzFilterAgreesWithGoMQTT`, `FuzzMaintenance`
- `discovery/fuzz_test.go` — `FuzzValidateBody`, `FuzzInspect`,
  `FuzzContain` (internal test package)
- `internal/dump/fuzz_test.go` — `FuzzRead`, `FuzzObject`
- `notes/review/2026-11-28/phase-0-evidence.md` — this file

Changed: `Makefile` (`fuzz-smoke`, `FUZZTIME`, `FUZZPROCS`, `vuln`).
No production code, `go.mod` or `.github/workflows` change.
