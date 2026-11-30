# Phase 3 — the dispositions

Branch `review/p3` from `34b5ee9`; the pull request is squashed, its single
commits stay retrievable through the pull request's reference. Sources: the
unit reports `phase-3-A.md` (architecture and tests), `phase-3-D.md` (docs
and supply chain), `phase-3-C.md` (citations), the verification
`phase-3-verify.md` (37 rows; 3 struck as duplicates) with its held appendix
`phase-3-verify-held.md`, both published with this pull request, the
implementer report `phase-3-fix-impl.md` (per-row tests and red lines), the
pre-merge read `phase-3-premerge.md`, and `decisions.md` rows 77–81. All
reads by Opus (owner rule of 2026-11-24). Decision 77 puts every verified
row with a proposed fix into this pull request.

Baseline gates at `34b5ee9` all green (check, cover-check, generate-check,
fuzz-smoke, vuln, `GOARCH=386`).

| ID | Disposition | Commit | Test or guard |
| --- | --- | --- | --- |
| HQ-P3-test-01 (low) | fixed: `cover-check` keeps the test log (`cover-test.log`) and prints it on failure | `d73c900` | the recipe (probe in `phase-3-fix-impl.md`) |
| HQ-P3-test-02 (note) | fixed: the floor is statement-weighted per package | `d73c900` | the recipe |
| HQ-P3-test-03 (low) | fixed: one key→rule table `coreValueRules` (pure refactor, messages unchanged); a refusing and an accepting case per rule | `9dccd05` | `TestEveryCoreValueRuleHasARefusingAndAnAcceptingCase`, `TestCoreValueRulesRefuseThroughInspect` (both reviewer mutations red) |
| HQ-P3-test-04 (low; production half held) | fixed: the sweep's `retract_failed` warning under a `noise` limiter (held half); the guard reads every non-test file of `publisher` and every record method | `68ed84c`, `79151fd`, `e829627` | `TestSweepRetractFailuresAreLimited` (red: 2 000 warnings for 2 000 failures); `TestPeerDrivenDiagnosticsSitUnderALimiter` (bite: limiter removed → red; pre-merge PM-02 shapes else-branch and `With` → red) |
| HQ-P3-test-05 (low) | fixed: the fake fans out as go-mqtt does (n×n), no `$share/` replay, an empty seed deletes, delivery after `Publish`/`Subscribe` return available; comments say it models a transport without No Local | `ea146c0`, `e829627` | `TestFakeDispatchesAsGoMQTTDoes` (4 new subtests); `async_delivery_test.go` |
| HQ-P3-test-06 (note) | fixed: the permanently skipped test deleted; the micro-sign skip is a failure | `faa1e25` | — |
| HQ-P3-api-07 (note) | fixed: two comments no longer name the removed `catalog/` | `5ac1302` | — |
| HQ-P3-api-08 (note) | fixed: an import allow-list per package | `929a882` | `TestPackageImportsStayInsideTheCut` (red with a go-mqtt import in `model`) |
| HQ-P3-api-09 (note) | fixed (decision 81): `notes/` is its own module, out of the module zip (983 kB → 741 kB, measured with `golang.org/x/mod/zip` on the tree) | `5a9e33b` | — (pre-merge PM-09: no tool trips over it) |
| HQ-P3-api-10 (note) | carried: input for the phase-4 API pass (521 exported identifiers, 166 used by no consumer) | — | — |
| HQ-P3-test-11 (note) | fixed: `* text=auto eol=lf` | `04c2d21` | — |
| HQ-P3-test-12 (note) | fixed: a failing fuzz smoke run uploads its crashers (`actions/upload-artifact`, pinned SHA) | `ab382b3` | — |
| HQ-P3-test-13 (note) | struck: inventory, no defect | — | — |
| HQ-P3-doc-50 (low) | fixed: `hadoctor`'s advisory kinds in one map; README and package doc follow it | `b764f9a` | `TestExitCodeDocsMatchBlockingKinds` |
| HQ-P3-doc-51 (low) | fixed (doc): `Slug`'s expansion is this module's convention; core's python-slugify 9.1.3 writes `grosse` (verifier measured); `Slug` frozen | `29ecb30` | — |
| HQ-P3-doc-52 | struck: duplicate of cite-100 | — | — |
| HQ-P3-doc-53 (low) | fixed: "six consumers" → the consumers or "nine (2026-11-30)"; ADR wording kept | `def5010`, `7f7ea75` | — |
| HQ-P3-doc-54 (low) | fixed: `docs/open-items.md` refreshed (catalog v0.5.0, nine consumers, core 2026.11.3, hand tables, lift-wave pointer) | `ae33ddd` | — |
| HQ-P3-doc-55 (note) | fixed: four package-doc sentences (dedup holds bytes, gomqtt size, discovery entry points) | `def5010`, `464e86b`, `e9210b9`, `7f7ea75` | — |
| HQ-P3-doc-56 (note) | fixed: `StateConfig` names the status-object QoS 0 default | `5a9e33b` | — |
| HQ-P3-doc-57 (note) | fixed: two dead doc links | `e9210b9` | — |
| HQ-P3-doc-58 (note) | fixed: `CLAUDE.md` status line, `object_id` as history, guard set incl. `vuln`/`fuzz-smoke`/`tidy-check`, `[0.34.1]` pointer; README status | `5a9e33b`, `e829627` | — |
| HQ-P3-doc-59 (note) | fixed: the plan says its line references stay at its baseline `f65d57d` (the implementer's renumbering `4d0eed0` reverted, it drifted again with this phase's `CLAUDE.md` edits) | `7f7ea75` | — |
| HQ-P3-doc-60 (low) | fixed: four `Migration:` sentences in `CHANGELOG.md`; retro break ledgers in the phase-0/1 registers | `5a9e33b`, `0c7437d` | — |
| HQ-P3-doc-61 (note) | fixed: three consumer statements dated and attributed | `5a9e33b` | — |
| HQ-P3-sup-62 (note) | fixed (decision 78): `softprops/action-gh-release@*` removed from the Actions allow-list by `gh api` (exact call shown to the owner first) | — (setting) | read back with the GET |
| HQ-P3-sup-63 | struck: duplicate of test-01 | — | — |
| HQ-P3-sup-64 (note) | fixed: CI calls the make targets; the Makefile is the one pin of gofumpt, golangci-lint, govulncheck (`go run …@version`); `make tidy-check` | `ab382b3` | — |
| HQ-P3-sup-65 (note) | fixed: release checklist in `release-on-tag.yml` | `d8ba181` | — |
| HQ-P3-cite-100 (low) | fixed (decision 79): README's refusal table re-read and rewritten at 2026.11.3; `CLAUDE.md` and `discovery/bundle.go` name the document-level classes | `5a9e33b`, `e829627` | `TestCoreCitationsArePinned` |
| HQ-P3-cite-101 (low) | fixed: 29 `inspectCases` names re-cited at 2026.11.3; golden labels regenerated (26 label lines, no verdict line) | `785ff9a` | golden |
| HQ-P3-cite-102 (low) | fixed: eight comments re-cited, incl. `model/device.go`'s exported doc | `0194032` | `TestCoreCitationsArePinned` |
| HQ-P3-cite-103 (note) | fixed: `schemas.py:219` → `:218` | `a07ad76` | — |
| HQ-P3-cite-104 | struck: duplicate of doc-54 | — | — |
| HQ-P3-disc-105 (low) | fixed (decision 80, doc): `Publish`/`PublishBundle` document core's partial apply (core `discovery.py:749-757`, read by the coordinator) and the birth-replay cure | `5a9e33b` | — (doc; inferred, no running core) |
| HQ-P3-cite-106 (note) | fixed: the standing guard. (a) CI: `TestCoreCitationsArePinned` — every citing file carries `core citations: 2026.11.3`, equal to `hacatalog.SnapshotVersion`; a line with a citation or a follow-on range names no other version; skipped in a consumer that selects another catalog. (b) Manual: `make cite-check CORE=<export>` (`script/citecheck`) resolves 198 citations incl. follow-ons and compares fingerprints in `script/citecheck/citations.tsv` | `5daac13`, `e829627` | bites: wrong pin, missing pin, foreign version beside a citation and on a follow-on line → red; altered fingerprint → listed |
| HQ-P3-cite-107 (note) | accepted: released CHANGELOG entries are history; the guard reads only the Unreleased section | — | — |

Counts: low 13 (one with a held half), note 21, struck 3 duplicates plus
test-13 as inventory; held 1, fixed and published here.

## Pre-merge read

An Opus read of `34b5ee9..5daac13`, probes on copies: no high or medium.

| Finding | Fix | Guard |
| --- | --- | --- |
| PM-01 (low): with an empty seed deleting, no test reached the sweep's empty-retained branch | a transport that replays an empty retained message | `TestSweepLeavesAnEmptyRetainedReplayAlone` (red with the branch removed) |
| PM-02 (low): the limiter guard accepted a record in a tick-`if`'s `else`, and a peer attribute bound by `With` | only the `if` body counts; `With`/`WithGroup` with a peer attribute is flagged | probe file: both shapes red |
| PM-03 (low): follow-on ranges (`, :325-328`, `// :604-611 at …`) and `(lines a-b)` forms were invisible to both checks | follow-ons resolved against the file named on the same or previous line; the version check reads follow-on lines; the three `(lines …)` cites rewritten | 198 citations (was 178) |
| PM-04 (low): A's report states the held half; verify and premerge not in `notes/` | same-PR fix lifts the hold (as phase 2); A's report says so; verify, held appendix and premerge published | — |
| PM-05 (note) | fake comments: a transport without No Local | — |
| PM-06 (note) | after-return windows 100 → 500 ms | — |
| PM-07 (note) | `CLAUDE.md` names `tidy-check` | — |
| PM-08 (note) | accepted: CI steps lost their `::error::` annotations; each make target prints its own error | — |
| PM-09 (note) | no change: `notes/go.mod` trips no tool | — |
| PM-10 (note) | the citation guard skips when the selected catalog differs from this module's requirement | — |
| PM-11, PM-12 (notes) | CHANGELOG list fixed; README names "neither `components` nor `child_devices`" | — |
| PM-13 (note) | the allow-list change (decision 78) runs before the push | — |

The full gate also found `TestPackageImportsStayInsideTheCut` red on the new
`script/citecheck` (an entry was missing); added.

CI on the pull request: `test (ubuntu-latest)` failed once in
`TestACancelledSlotWaiterLeavesNoGoroutine` (HQ-P2-bound-105's guard): it
compared the process's `runtime.NumGoroutine` and saw one goroutine more,
not of the runtime. It now counts the goroutines inside a `*Runtime` method
(bite: the pre-phase-2 parked-waiter shape → 100 counted).

## Break ledger

None. Behaviour changes, all additive or diagnostic: the sweep's
`retract_failed` warning is rate-limited (it carries `count`); `make
cover-check` is statement-weighted (no package newly fails: every package is
at 88 % or more). The module zip no longer carries `notes/`.

## Owner calls

Decisions 77–81 (`decisions.md`). The allow-list change (decision 78) is a
repository setting.

## Lift-wave items (decision 58)

- **PM-10:** a consumer that selects a newer go-ha-catalog than this
  module requires sees `TestCoreCitationsArePinned` skip in
  `go test all`, not fail.
- Nothing else new for the consumers.

## Carried to phase 4

HQ-P3-api-10 (the exported surface for the API pass); the convergence runs
read this phase's delta.
