# Phase 3, unit A — architecture and tests

- **Unit:** A (architecture and tests), Opus, read-only on the repository.
- **HEAD:** `34b5ee9` (`review/p3` = origin/main after #66).
- **Pins:** go-mqtt v1.9.0 and go-ha-catalog v0.5.0 from the module cache;
  the nine consumers' `git archive origin/main` exports in
  `SCRATCH/consumers/` (all nine pin go-hamqtt v0.41.0).
- **Read:** `CLAUDE.md`; this directory's `README.md` (Phase 3 units,
  Finding IDs, Method), `decisions.md` row 71, the phase-0/1/2 registers;
  `Makefile` (143), `.github/workflows/ci.yml` (142), `.gitattributes`;
  `publisher/fake_test.go` (217), `fake_self_test.go` (69),
  `command_test.go:30-165` (`cmdBroker`), `debug_bound_test.go` (170),
  `maintenance_bound_test.go:100-150`, `conformance_invariants_test.go:130-150`,
  `sweep_slot_test.go`, `observed_memo_test.go`, `snapshot_test.go:300-320`,
  `p0_guards_test.go:230-260`, `publisher/sweep.go:270-392`,
  `publisher/gomqtt/gomqtt.go:1-200`, `publisher/command.go:1312-1320`,
  `:1764-1800`; `discovery/core_values.go:100-200`, `validate.go:510-535`,
  `catalog_once_test.go`, `validate_unchanged_test.go:140-230`,
  `validate_verdicts_test.go:32-95`, `component_types_test.go:15-80`,
  `constraints_test.go:195-215`; `cmd/hacheck/decode_bound_test.go`; every
  `func Fuzz` body (17); go-mqtt v1.9.0 `pump.go:863-960` (`dispatch`),
  `adapter_tcp.go:1608-1640` (`addSubscription`), `session.go` (deprecations).
- **Measured, and how** (all on a `git archive HEAD` copy at
  `SCRATCH/p3/A-probe`, `GOMAXPROCS=1 go test -p 1`; scripts in
  `SCRATCH/p3/A-tools/`):
  - imports per package: `go list -f '{{.Imports}}' ./...`, `go list -deps`;
  - exported surface: a `go/ast` walker (`A-tools/surf`) over the seven
    library packages → `A-tools/surface.tsv`; references counted in the
    consumers' go-hamqtt-importing files (268 files) and in the module's
    other packages → `A-tools/usage.tsv`;
  - consumers compiled and vetted against HEAD with
    `go mod edit -replace` (`A-tools/consumers.sh`);
  - tests that cannot fail: a `go/ast` walker (`A-tools/noassert`) over all
    693 `Test`/`Fuzz` functions;
  - coverage per package, statement-weighted (from the profile) and
    per-function unweighted (the `cover-check` arithmetic);
  - bite proofs: `A-tools/bite.sh` (mutate the guarded line with a
    `perl` substitution, run the guard, restore, run again);
  - surviving mutations in `discovery/core_values.go` against the whole
    `discovery` suite;
  - a probe test of the two publisher fakes (`A-tools/zz_a_fake_probe_test.go.txt`, copied into
    `publisher/` of the copy);
  - CI: `gh run list` / `gh api …/actions/runs?created=>=2026-11-30` on
    `SukramJ/go-hamqtt` (the remote), `gh run view --log-failed`.

## Findings

| ID | Sev | Where | Claim |
| --- | --- | --- | --- |
| HQ-P3-test-01 | low | `Makefile:103` | `cover-check` discards the test output; a failing test shows only `make: *** Error 1` (carried from phase 0) |
| HQ-P3-test-02 | note | `Makefile:104-110` | the floor is a per-function unweighted average; measured it decides nothing today but hides 29 `discovery` functions under 80 % |
| HQ-P3-test-03 | low | `discovery/core_values.go:150-185`, `inspect_core.go:169` | the phase-2 value validators have refusal branches no test reaches; two mutations survive the whole `discovery` suite (incomplete test of HQ-P2-disc-57) |
| HQ-P3-test-04 | low | `publisher/debug_bound_test.go:77`, `publisher/sweep.go:382-384` | the limiter guard reads three files; widened to its sibling's list it goes red on an unlimited peer-driven `publisher.sweep.retract_failed` |
| HQ-P3-test-05 | low | `publisher/fake_test.go:58-125`, `fake_self_test.go` | the fake still differs from go-mqtt + broker in five measured ways, none pinned; the two fakes of `publisher` disagree on live fan-out (carried HQ-P1-test-05, self-test part) |
| HQ-P3-test-06 | note | `publisher/conformance_invariants_test.go:146-150` | a permanently skipped test whose skip reason is false; the invariant is covered elsewhere |
| HQ-P3-api-07 | note | `model/clone_test.go:14`, `model/helpers_test.go:239` | `catalog/` leftovers in two test comments (`catalog.Static`) |
| HQ-P3-api-08 | note | `CLAUDE.md` "Layout", whole module | the package cut holds; no explicit guard — Go's import-cycle rule enforces it as long as `topic` imports `model`; the diagram is inexact |
| HQ-P3-api-09 | note | module root | `notes/` (22 % of the module zip, growing each phase), `.claude/`, `cmd/`, `internal/` ship in every `go get`; no extra requires |
| HQ-P3-api-10 | note | exported surface | inventory: 521 exported identifiers, 166 referenced by no consumer, 97 by no consumer and no other package; no doc-less or deprecated export |
| HQ-P3-test-11 | note | `.gitattributes`, CI | one failed CI run since `ed20579`: Windows CRLF on the verdict golden, fixed in #65; both defences in place; no other byte-compared file |
| HQ-P3-test-12 | note | `Makefile:113-134`, fuzz targets | 17 targets, all discovered by `fuzz-smoke`, all with an oracle; no committed corpus; a CI crasher is lost with the runner |
| HQ-P3-test-13 | note | process-wide-state tests | the six measuring tests are sequential and sound; no helper collisions; no assertion-free test besides test-06 |

### HQ-P3-test-01 — low — `cover-check` hides why it failed

- **Where:** `Makefile:103`:
  `@CGO_ENABLED=1 $(GO) test -count=1 -covermode=atomic -coverprofile=coverage.out ./... >/dev/null`
  under `.SHELLFLAGS := -euo pipefail -c` (`Makefile:9`).
- **Claim:** `go test` writes test failures to stdout, which the recipe
  discards; `-e` then aborts the recipe. The CI job `cover-check`
  (`ci.yml:101-112`) runs `make cover-check`, so a test that fails only
  there (no `-race`, a different timing) leaves a red job with no reason.
- **Evidence (measured):** the recipe copied verbatim into a one-package
  module whose test does `t.Fatal("THE-REASON")`: the whole output is
  `make: *** [Makefile:6: cover-check] Fehler 1`, exit 2; `THE-REASON`
  appears nowhere (`SCRATCH/p3/A-tools/covhide/`).
- **Fix:** keep the log and print it on failure:
  `if ! $(GO) test … ./... > cover-test.log; then cat cover-test.log; exit 1; fi`
  (or filter only the `ok` lines: `| grep -v '^ok'` with `pipefail`).
- **Red test / guard:** the probe module above, red (reason hidden) before,
  reason visible after; the recipe itself is the guard (one place, no
  defect class beyond it).

### HQ-P3-test-02 — note — the floor averages functions, not statements

- **Where:** `Makefile:104-110`: per package, the mean of
  `go tool cover -func`'s per-function percentages.
- **Evidence (measured, HEAD):**

  | package | statement-weighted | unweighted (cover-check) | functions | < 80 % | 0 % |
  | --- | --- | --- | --- | --- | --- |
  | model | 88.4 | 87.6 | 51 | 10 | 3 |
  | payload | 98.9 | 98.8 | 20 | 0 | 0 |
  | topic | 93.4 | 95.9 | 38 | 1 | 1 |
  | discovery | 88.3 | 89.6 | 169 | 29 | 5 |
  | publisher | 95.2 | 96.8 | 223 | 7 | 0 |
  | publisher/gomqtt | 95.2 | 97.4 | 13 | 1 | 0 |
  | internal/dump | 89.4 | 83.7 | 15 | 3 | 1 |
  | cmd/hacheck | 97.1 | 90.9 | 15 | 1 | 1 (`main`) |
  | cmd/hadoctor | 97.0 | 92.9 | 27 | 1 | 1 (`main`) |

  Every package passes 80 % either way, so the arithmetic decides nothing
  today; the two differ by up to 6.2 points (`cmd/hacheck`), in both
  directions. A one-line getter at 100 % weighs as much as a 60-statement
  validator, which is how `discovery`'s 29 functions under 80 % (test-03
  names four) sit inside an 89.6 % average.
- **Fix:** gate on the statement-weighted figure (sum of covered over all
  statements per package from `coverage.out`, which is the number
  `go test -cover` prints). Optional: report the functions under 50 % as
  information. No guard beyond the recipe.

### HQ-P3-test-03 — low — the value validators' refusals are untested

- **Where:** `discovery/core_values.go:146-155` (`encodingProblem`),
  `:157-185` (`expiryProblem`), `:113-144` (`qosProblem`),
  `discovery/inspect_core.go:166-180` (`positiveInt`); dispatched from
  `inspect_core.go:47-55` and `document.go:501-511`.
- **Claim:** these rules decide whether `Inspect`/`InspectDocument` (and so
  `Contain`) refuse a component or a document by value (HQ-P2-disc-57,
  pre-merge L1). Their refusing branches are reached by no test, so a
  rule that refuses everything or nothing passes the gate.
- **Evidence (measured):** package coverage: `encodingProblem` 0.0 %,
  `expiryProblem` 22.2 %, `positiveInt` 33.3 %, `qosProblem` 56.2 %; with
  `-coverpkg=./discovery` over `cmd/...`, `internal/...` and `publisher`,
  `encodingProblem`, `expiryProblem` and `positiveInt` stay at 0 %.
  Mutation M1 (`encodingProblem` refuses every value:
  `if _, ok := coreString(v); ok || !ok {`) and mutation M2
  (`expiryProblem` accepts negatives: `if x < -1e18 {`) each leave the full
  `discovery` suite green (`ok … 23.9s`, `ok … 24.4s`). The existing cases
  (`document_test.go:144-170`, `:251-280`) cover `expire_after` and the
  coercions core accepts, not these refusals.
- **Inferred:** no consumer sets `encoding` or `message_expiry_interval`
  (grep over the nine), so no withheld entity today.
- **Fix:** per rule one refusing and one accepting case in
  `TestInspectBodyAppliesCoreValueValidators`: `encoding` null / list /
  object refused, `"utf-8"` and `""` accepted; `message_expiry_interval`
  `-1`, `1.5`, `"5"`, `[1]` refused, `5`, `true`, `{"seconds":5}` accepted;
  qos `3`, `"x"`, `"1__0"` refused; the `positive_int` keys with `-1`
  refused. Red: M1 and M2.
- **Standing guard for the class** ("a refusal rule without a refusing
  and an accepting case"): make the key→rule dispatch of
  `inspect_core.go:47-55` a table (`map[string]func(any) string`) and add
  a test that requires, for every key of that table, at least one case
  that refuses and one that passes.

### HQ-P3-test-04 — low — the limiter guard does not see `sweep.go`

- **Where:** `publisher/debug_bound_test.go:77` (file list
  `command.go`, `set.go`, `instance.go`); its sibling
  `maintenance_bound_test.go:135` reads `… sweep.go, birth.go` as well.
  `publisher/sweep.go:380-385`:
  `r.log.Warn("publisher.sweep.retract_failed", peerAttr("topic", t), …)`,
  no limiter.
- **Claim:** the standing guard of HQ-P2-bound-01
  (`TestPeerDrivenDiagnosticsSitUnderALimiter`) covers fewer files than the
  cut guard of the same class, and it checks only `Debug` and `Warn`
  (`debug_bound_test.go:94`), not `Info`, `Error` or the `…Context`
  forms. One peer-driven line is outside it today: a retraction that fails
  logs one warning per topic, and the topics are the retained configs a
  publisher under the owned prefix planted; a connection lost mid-sweep
  fails every remaining one.
- **Evidence (measured):** bite B4b — the file list widened to
  `sweep.go, birth.go, publisher.go, state.go, peer.go, command_pool.go,
  status.go` turns the guard red with exactly one record:
  `sweep.go:382:4: Warn publisher.sweep.retract_failed carries a peer string
  and is not under a limiter's tick`. The line is cut
  (`TestSweepRetractFailedCutsTheTopic`), so the bytes per line are
  bounded; the count per sweep is not.
- **Inferred:** the count is bounded by the snapshot (one window's
  retained configs), so this is noise, not exhaustion.
- **Fix:** a per-kind limiter on `retract_failed` (or one summary record
  per sweep with the count and the first topic); the guard walks every
  non-test `.go` file of `publisher` (`filepath.Glob`, minus `_test.go`)
  and every slog level method.
- **Red test:** the widened guard (red on HEAD as above); a flood test as
  `TestPeerDrivenDebugLinesAreLimited` for `retract_failed` with
  `failPublish` set.

### HQ-P3-test-05 — low — the fake against go-mqtt (carried HQ-P1-test-05, self-test part)

- **Where:** `publisher/fake_test.go:58-125` (`Publish`, `Subscribe`),
  `:80-82` (comment), `fake_self_test.go` (three cases);
  `publisher/command_test.go:89-127` (`cmdBroker.fanout`).
- **What is pinned (measured):** live delivery with RETAIN 0
  (bite B6: forwarding the sender's flag → `fake_self_test.go:32` red),
  replay to every matching subscription, `+` matching;
  `MatchFilter` ≡ go-mqtt `protocol.MatchTopic` and `ValidateFilter` ≡
  `protocol.ValidateTopicFilter` by `FuzzFilterAgreesWithGoMQTT`
  (`publisher/fuzz_test.go:187`), including `$share/` filters and the `$`
  rule (probe: `$share/g/a/#` vs `a/b` both true, `#` vs `$SYS/x` both
  false).
- **What differs and is not pinned (measured on the copy,
  `A-tools/zz_a_fake_probe_test.go.txt`, run as `publisher/zz_a_fake_probe_test.go`):**
  1. **Live fan-out on overlapping identifier-less subscriptions:**
     `fakeTransport` calls each of two overlapping handlers once;
     `cmdBroker` in the same package calls each twice; go-mqtt's
     `dispatch` (`pump.go:863-960`) re-matches every copy and documents a
     broker sending one copy per matching subscription (measured there
     against Mosquitto 2.1.2), i.e. N calls per handler. The two fakes
     contradict each other; `cmdBroker`'s comment (`command_test.go:89-107`)
     is the measured model.
  2. **Replay timing:** the fake runs the retained replay inside
     `Subscribe`, before it returns (probe: 1 delivery seen before return).
     go-mqtt registers the handler pending (`adapter_tcp.go:1608-1640`) and
     `Subscribe` returns on SUBACK; the broker's retained copies arrive on
     the read loop afterwards (inferred from the code path; not measured
     against a broker).
  3. **Live fan-out timing:** every handler has run before `Publish`
     returns; the comment says "exactly as a broker does"
     (`fake_test.go:80`). A broker forwards asynchronously; the echo may
     arrive before or after the PUBACK. Only one order is ever tested.
  4. **Retained replay to a `$share/` subscription:** the fake delivers it
     (probe: 1); MQTT 5.0 sends no retained messages for a new shared
     subscription (§4.8.2 — from the specification, not read in this
     unit).
  5. **Empty retained payload:** `seed(topic, []byte{})` is replayed
     (probe: 1); a broker deletes it and replays nothing.
- **Inferred impact:** the runtime's own subscriptions do not overlap (the
  two snapshot filters differ in depth, `WatchBirth` is one literal topic)
  and the router does not run on `fakeTransport`, so no runtime defect is
  hidden today; the fake is the fixture every sweep, birth and supersede
  test stands on, and 2 and 3 are the orders a real connection produces.
- **Fix:** one fan-out helper shared by `fakeTransport` and `cmdBroker`
  (N copies × matching handlers, as `cmdBroker` does); no replay for a
  `$share/` filter; `seed` with an empty payload deletes; an
  `asyncDelivery` switch on `fakeTransport` that queues deliveries and
  flushes them on a goroutine after `Publish`/`Subscribe` return, used by
  one variant of the sweep, birth and supersede tests; reword
  `fake_test.go:80-82`.
- **Red test / guard:** `TestFakeDispatchesAsGoMQTTDoes` gains cases
  1, 4, 5 (red on HEAD per the probe) and one asserting that, with
  `asyncDelivery`, nothing is delivered before return. A differential
  against go-mqtt itself is not possible in this module without a broker
  (go-mqtt v1.9.0 exports none; its mock broker is in `_test.go` files) —
  see "carried items".

### HQ-P3-test-06 — note — a skipped test with a false reason

- **Where:** `publisher/conformance_invariants_test.go:146-150`,
  `TestConformanceCommandRoutingDispatchesToTheAdvertisedTopic`:
  `t.Skip("the command-routing plane (publisher/command.go) is not in this tree; …")`.
- **Claim:** `command.go` is in the tree; what the skip promises is
  pinned by `conformance_command_test.go:85`
  (`TestConformanceEveryAdvertisedCommandTopicIsRouted`) and `:257`
  (`…ReconnectRestoresSubscriptionsWithDiscoveryAndState`). The skip is
  the only test of the 693 the `go/ast` walker found with no failure path.
  A second, conditional skip reads like a pass if the catalog changes:
  `discovery/validate_test.go:271` skips `TestValidateWarnsAboutTheMicroSign`
  when the catalog maps no micro-sign unit (measured: it runs at v0.5.0).
- **Fix:** delete the skipped test; turn the micro-sign skip into a
  `t.Fatal` ("the catalog lost the micro-sign mapping — re-read
  sensor/__init__.py") so a catalog bump is noticed.
- **Guard:** a `go/ast` test over `*_test.go` that refuses an
  unconditional `t.Skip` as a function's first statement.

### HQ-P3-api-07 — note — `catalog/` leftovers

- **Where:** `model/clone_test.go:14` ("catalog.Static clones per
  device"), `model/helpers_test.go:239` ("the Static source's promise").
- **Evidence (measured):** `grep` over the tree outside `notes/` and
  `CHANGELOG.md`: no code, test, `Makefile`, workflow, README or `docs/`
  reference to the removed package or to `AvailabilityPublisher` besides
  these two comments (the CHANGELOG entries are history and stay).
- **Fix:** reword both to "an enricher that writes through a shared
  description". No guard (one-off).

### HQ-P3-api-08 — note — the package cut

- **Evidence (measured, `go list -f '{{.Imports}}'`):**
  `model` → stdlib + go-ha-catalog; `payload` → stdlib; `topic` → `model`;
  `discovery` → `model`, `topic`, go-ha-catalog; `publisher` →
  `discovery`, `model`, `topic`; `publisher/gomqtt` → `publisher`, go-mqtt;
  `internal/dump` → `discovery`; `cmd/hacheck` → `discovery`,
  `internal/dump`, go-ha-catalog; `cmd/hadoctor` → `discovery`,
  `internal/dump`. `go list -deps ./publisher` has no go-mqtt; only
  `publisher/gomqtt` does (non-test). Nothing points upward.
- **Claim:** no test or lint states the cut, but Go enforces most of it:
  `topic`, `discovery` and `publisher` all import `model`, so `model`
  importing any of them is an import cycle and does not compile. The rule
  CLAUDE.md calls the premise would lose that protection only if `topic`
  stopped importing `model`. Two inexact sentences: the diagram
  `discovery → {topic, model} → go-ha-catalog` hides `topic → model` and
  that `topic` does not import the catalog; "go-mqtt … is imported by
  `publisher/gomqtt` alone" holds for non-test code only —
  `publisher/fuzz_test.go` and `command_test.go:1549-1570` import
  `go-mqtt/protocol` (deliberately, as the oracle).
- **Fix:** an import allow-list test (stdlib `go/parser` over each
  package's non-test files: `model` → stdlib + go-ha-catalog; go-mqtt only
  in `publisher/gomqtt`); bite: add `_ "sukramj.dev/go-mqtt"` to a
  `model` file. Doc sentences to the docs unit.

### HQ-P3-api-09 — note — what `go get` ships

- **Evidence (measured):** `git archive --format=zip HEAD` 913 430 bytes,
  of which `notes/` 200 799 (22 %; 6 588 lines of review notes, growing
  every phase), plus `.claude/`, `CLAUDE.md`, `cmd/` and `internal/`.
  `cmd/` needs nothing beyond go-ha-catalog, so it adds no require to a
  consumer's graph; the cost is zip size and download only. The v0.41.0
  zip in the cache is 569 401 bytes.
- **Proposal (phase 4 / owner):** whether review notes stay in the module
  tree; not a defect.

### HQ-P3-api-10 — note — exported surface against the consumers

- **Evidence (measured):** 553 exported identifiers (types, funcs,
  methods, consts, vars) in `model` 101, `payload` 20, `topic` 52,
  `discovery` 182 (32 of them `gen_fields.go` types), `publisher` 166,
  `publisher/gomqtt` 12, `internal/dump` 20. Of the 521 hand-written,
  166 are referenced by none of the nine consumers' 268 go-hamqtt files
  (they pin v0.41.0, so the phase-1/2 additions are among them by
  construction) and 97 by no consumer and no other package of the module
  (`A-tools/usage.tsv`). Doc-less exports: none (two `Error`/`Is`
  methods of an unexported type). `Deprecated:` exports: none; go-mqtt
  v1.9.0's deprecated `SessionStore` family is not used; staticcheck is
  enabled (`.golangci.yaml:26`).
- **Not on decision 71's list and used by nobody:** `model.Enricher`,
  `EnricherFunc`, `Enrich`, `EntitySource`, `EntitySourceFunc`,
  `Suppressed`, `OriginPolicy`, `OriginPolicyFunc`, `Enum.Languages`;
  `topic/pulse.go` whole (`PulseKind`, four constants, `PulseLayout`,
  `PulseTopic`); `discovery.Substitute`, `BindingSlot`, `RenderFrame`,
  `PresetModeTemplates`, `PresetModeField`, `Dynamic`,
  `StdContext.EntityStateTopic`, `StdContext.AvailabilityFrom`;
  `gomqtt.TransportV311`, `SplitV311`. The "enricher chain" of CLAUDE.md's
  one precedence rule is `model.Enrich`, which neither `Render` nor any
  consumer calls.
- **Proposal (phase 4, API pass):** decision 71 stands (unused surface kept
  and documented); the list above is the input for the purpose check. No
  additive API proposal from this unit.

### HQ-P3-test-11 — note — CI failures since `ed20579`, and CRLF

- **Evidence (measured):** 21 runs created on 2026-11-30 (all branches);
  one failure: run 46396441121, `ci`, `review/p1` at `509eba5`, job
  `test (windows-latest)`: `TestValidateVerdictsAreGolden`
  "verdict moved at line 1" with identical text — the golden read with
  CRLF. Classified: **CRLF, deterministic**, fixed in the same pull
  request (#65): `.gitattributes` `discovery/testdata/*.golden text eol=lf`
  and the `\r\n` normalisation at `validate_verdicts_test.go:71-73`; both
  at HEAD. No re-run (`run_attempt > 1`: none); no other failure on any
  OS.
- **Byte-compared committed files:** the verdict golden is the only file
  a test reads (`os.ReadFile` in tests: one). `discovery/gen_fields.go` is
  compared by `git diff` in the Linux lint job and `make generate-check`
  only; Go source on Windows is safe (raw strings drop CR). Nothing else
  under `testdata/`.
- **Proposal:** the family pattern (third time) is closed for good by
  `* text=auto eol=lf` in `.gitattributes`, which covers a future golden
  without a new line; optional.

### HQ-P3-test-12 — note — fuzz

- **Evidence (measured):** 17 targets — `cmd/hacheck` 1, `cmd/hadoctor` 1,
  `discovery` 3, `internal/dump` 3, `model` 1, `payload` 1, `publisher` 5,
  `topic` 2; packages without one: `publisher/gomqtt` (a pass-through
  adapter) and `script/genfields`. `fuzz-smoke` lists targets per package
  with `go test -list '^Fuzz'`, runs each anchored, and fails on zero
  (`Makefile:113-134`); CI runs it (`ci.yml:131-142`, 17 × 10 s within
  the 20-minute timeout). No `testdata/fuzz` corpus is committed; seeds
  are `f.Add` only. Every target asserts beyond no-panic: differential
  (`FuzzFilterAgreesWithGoMQTT`, `FuzzTopLevelMemberMatchesAMapDecode`,
  `FuzzParseTopic`), round trip (`FuzzRead`, `FuzzObject`,
  `FuzzParseConfigTopic`, `FuzzParams`), invariants (`FuzzJoin`,
  `FuzzSlug`, `FuzzSlotKey`, `FuzzParseSet`, `FuzzMaintenance`,
  `FuzzContain`, `FuzzInspect`), input not written (`FuzzValidateBody`);
  weakest: `FuzzHacheck`/`FuzzHadoctor` (output size bound only).
- **Gap:** a crasher found in CI is written to the runner's
  `testdata/fuzz/<Target>/` and lost with it; the log has its path and
  the failure message (most messages quote the input, not all).
- **Proposal:** upload `**/testdata/fuzz/**` as an artifact on failure
  (to the docs-and-supply unit), and commit any crasher as a regression
  seed when fixed.

### HQ-P3-test-13 — note — process-wide state, helpers, assertion-free tests

- **Measured:** the tests reading process-wide counters —
  `cmd/hacheck/decode_bound_test.go:21` (`MemStats.TotalAlloc`),
  `publisher/observed_memo_test.go:26` (`HeapAlloc`),
  `publisher/sweep_slot_test.go:16` (`NumGoroutine`),
  `snapshot_test.go:316`, `p0_guards_test.go:246`, `:459`
  (`AllocsPerRun`), `discovery/catalog_once_test.go:27`
  (`testing.Benchmark`) — are all sequential top-level tests; Go releases
  parallel top-level tests only after every sequential one has run, so no
  parallel test overlaps them. No test mutates a package-level variable
  (`osProbes`, `processStart`, `nextSubscriptionID`, … — grep). Helper
  names: no collision between a package's internal and `_test` test files
  in any of the eight tested directories. Assertion-free: the walker
  found one test with no failure path (test-06); 21 more fail only through
  a helper or `t.Run`, each read and real.
- **Residual (inferred):** a goroutine left running by an earlier
  sequential test can still allocate during a measurement; no flake seen
  (CI: none; HQ-P2-test-107: 1 000 runs). Nothing to do.

## Bite proofs of standing guards

Each: the guarded line mutated on the copy, the guard run alone, then the
file restored and the guard green again (all restored runs `ok`).

| # | Guard | Mutation | Result |
| --- | --- | --- | --- |
| B1 | `TestCatalogIsDecodedOncePerProcess` | `loadCatalog` without `sync.OnceValues` (`validate.go:517`) | red: `ValidateBody: 331768 bytes allocated per call, want at most 131072` |
| B2 | `TestValidateIsUnchanged` | message text `has no topic` → `has no topik` (`validate.go:293`) | red: `Validate: message changed` |
| B3 | `TestValidateVerdictsAreGolden` | same | red: `Validate's verdict moved at line 4` |
| B3b | `TestValidateIsUnchanged` | `issues.add("bundle has no components")` removed (`validate.go:158`) | red: `got <nil>, want … bundle has no components` |
| B3c | `TestValidateVerdictsAreGolden` | same | red: `verdict moved at line 15` |
| B4 | `TestPeerDrivenDiagnosticsSitUnderALimiter` (`go/ast`) | `unroutable.tick()` replaced by `uint64(0), true` (`command.go:1316`) | red: `command.go:1317:4: Warn publisher.command.unroutable … not under a limiter's tick` |
| B4b | same, file list widened | — (no production change) | red on HEAD: `sweep.go:382` (test-04) |
| B5 | `TestSweepIgnoresLivePublishes` | `if !retained { return }` removed (`sweep.go:285-287`) | red: 27 inspected, 26 live configs retracted |
| B6 | `TestFakeDispatchesAsGoMQTTDoes` | fake forwards the sender's retain flag (`fake_test.go:90`) | red: `live delivery retain flags = [true], want [false]` |
| B7 | `TestComponentKeyTypesMatchTheCatalog` | `ProbeA bool \`json:"expire_after"\`` added to `Component` (`bundle.go:168`) | red: `Component key types against the catalog:` |

Seven guards, nine mutations, all bite. Two mutations that should bite and
do not: M1, M2 (test-03).

## Consumers against HEAD

`go mod edit -replace sukramj.dev/go-hamqtt=<copy>` then `go vet ./...`
per consumer (tests included): **all nine compile and vet clean against
HEAD** — daikin, homeconnect, keba, mtec, unifi, zendure, ha2fabric and
hamapping over `./...`; openccu-loom over the 16 packages that import
go-hamqtt (its whole tree exceeded 500 s at one core). The phase-0 to
phase-2 breaks are behavioural, not source breaks, for every consumer as
pinned today (`A-tools/consumers.out`, `A-cons/loom-vet.txt`).

## Summary

| Severity | Count |
| --- | --- |
| high | 0 |
| medium | 0 |
| low | 4 (test-01, test-03, test-04, test-05) |
| note | 9 |

Held: none (`held/phase-3-A-held.md` not written). The verifier held the production half of HQ-P3-test-04
(`phase-3-verify-held.md`); it is fixed in the same pull request (`68ed84c`),
which publishes this report.

## Carried items: outcome

- **HQ-P1-test-05, self-test part:** partly closed. Pinned: RETAIN 0 on
  live delivery (bite B6), replay cross-delivery, `+` matching, and the
  matcher against go-mqtt's own by fuzz. Not pinned, measured different
  from go-mqtt + broker: live fan-out multiplicity (and the two fakes
  disagree), replay and fan-out timing, `$share/` replay, empty retained
  seed → HQ-P3-test-05 (low). A true differential needs a broker; go-mqtt
  v1.9.0 exports none, so the self-test stays a pinned description of
  go-mqtt's documented behaviour, with `pump.go:863-960` cited per case.
- **Phase 0 "cover-check hides test output on failure":** confirmed by
  measurement → HQ-P3-test-01 (low), fix proposed.
- **HQ-P2-test-107 (reference):** its inventory (every timing test
  deterministic; 1 000 runs, 0 failures) stands; this unit found no flake
  on any OS since `ed20579` (test-11) and no `t.Parallel` overlap with a
  process-wide measurement (test-13).
