# Phase 2, fix wave round 1 — implementer report

Implementer (Opus), worktree `go-hamqtt-p2-impl`, branch `p2-impl` from
`review/p2` `8a132c8`, 2026-11-30. Local commits only.

| Row | Commit | Guard test(s) | Red observed on the old code | Fix |
| --- | --- | --- | --- | --- |
| HQ-P2-tool-54 | `1e8c3c5` | `internal/dump` `TestObjectRefusesWhatHomeAssistantCannotParse`; `cmd/hacheck` `TestAConfigHomeAssistantCannotParseIsBlocking`; `cmd/hadoctor` `TestAConfigHomeAssistantCannotParseIsMalformed` | `budget_test.go:50: lone high surrogate: Object = map[name:�], <nil>; want ErrUnparseable`; `parity_test.go:30: lone surrogate: exit 0, want 1` | `dump.Object` pre-scans the payload (outer string and inner object): invalid UTF-8, a surrogate escape not forming a pair, nesting > 1 024 → `ErrUnparseable`; both tools report it via `dump.Reason` ("Home Assistant cannot parse this payload: …"), blocking / `malformed-config`. Boundary measured with orjson 3.13.0: depth 1 024 OK, 1 025 refused |
| HQ-P2-bound-55 (1)(2), held | `1e8c3c5` | `internal/dump` `TestObjectBoundsTheDecodeWork`; `cmd/hacheck` `TestOneConfigLineCostsABoundedMultipleOfItsBytes` | held — details in the coordinator's held notes (the reply of this agent) | the pre-scan of tool-54 also bounds the decode work per config payload (`ErrTooLarge`) |
| HQ-P2-tool-53 | `26b4c8e` | `cmd/hadoctor` `TestTheCaptureIsReplayed` (5 subtests), `TestARetainedMigrationRequestIsNotAnEntity`, `TestAFormConflictNeedsTheSamePlatform`; `cmd/hacheck` `TestARetainedMigrationRequestIsAdvisory`; `internal/dump` `TestIsMigrationRequestFollowsCore` | `replay_test.go:37: exit 1 … [dead-availability] … [dead-state]`; `replay_test.go:48: exit 1 … [form-conflict] u`; `replay_test.go:110: kinds = [no-availability], want one migration-request`; `parity_test.go:49: {"migrate_discovery":true}: exit 1, want 0` | hadoctor keeps the last config per topic (replaced on update, removed on retraction) and derives entities, lists and unique ids after the read; a retracted/replaced marker is forgotten. `dump.IsMigrationRequest` (core `discovery.py:125-140` at 2026.12.0b2): new advisory kind `migration-request` (hadoctor, non-failing), advisory finding (hacheck). Form conflicts keyed by (platform, unique id) |
| HQ-P2-bound-56 | `bda7171` | `cmd/hacheck` `TestTheReportOfOneRecordIsBounded`; `cmd/hadoctor` `TestADiagnosisIsBounded` | `size_test.go:31: 1000 findings printed for one record, want at most 200`; `size_test.go:45: a report line of 100065 bytes`; `size_test.go:44: the form conflict names 51 topics, want at most 6` | hacheck: ≤ 200 findings per record + "… and N more finding(s) in this record", text clipped to 512 B. hadoctor: text clipped to 512 B; form conflict names the first 3 topics per form + "and N more" |
| HQ-P2-doc-06 | `8384f3b` | — (doc) | — | README ACL row: "`Config.BirthTopic` (`homeassistant/status` by default, whatever the prefix)" |
| HQ-P2-test-106 | `3ddf69a` | the three converted tests | bite proofs (temporary edits, reverted): extra birth subscription on `ha/status` → `birth_test.go:295: 1 resyncs: the prefix's status topic triggered one`; `shutdown.Do` removed → `p0_guards_test.go:370: Shutdown ran 5 times, want once`; `!retained` check removed → `p0_guards_test.go:421: inspected 27 …` | `synctest.Test` + `synctest.Wait`. The birth test's negative half could never bite: two births before the worker starts collapse onto one replay; the births are now published one at a time |

## Notes for the coordinator

- **bound-55:** held; the deviation from its proposed fix and the
  measurements are in this agent's reply, not here.
- **Reference wording needing the Fable read:** the "Home Assistant cannot
  parse this payload" text and the orjson facts (`dump.go` docs), the
  migration-request semantics and citation in `dump.IsMigrationRequest`
  (read at core 2026.12.0b2; values other than bool `true` are not treated
  as a request — Python would accept `1`), the registry-key citation
  (`entity.py:1892-1895`) in hadoctor.
- hadoctor: a capture whose configs were all retracted is now a clean run
  (exit 0), not "holds no discovery configs" (exit 2); exit 2 stays for a
  capture with no config record at all.
- Not run (CLAUDE.md:192-193): `make check`, `make cover-check`, golangci-lint.

## Proposed CHANGELOG.md Unreleased lines

- `hacheck` and `hadoctor` report a config Home Assistant cannot parse — invalid
  UTF-8, a lone surrogate escape, nesting deeper than 1 024 levels — instead of
  calling it clean.
- `hacheck` and `hadoctor` bound the decode work per config payload (at most
  1 MiB and 100 000 values) and report a larger one as not checked.
- `hadoctor` judges a capture by what is retained at its end: a later config on
  a topic replaces the earlier one and a retraction removes it, so a live
  capture no longer reports retracted entities, and a correctly done migration
  is no form conflict. Form conflicts need the same platform and unique id.
- A retained discovery migration request (`migrate_discovery`) is not an
  entity: `hadoctor` reports it as the advisory kind `migration-request`,
  `hacheck` as an advisory finding.
- `hacheck` prints at most 200 findings per record and clips a finding's text
  to 512 bytes; `hadoctor` clips a diagnosis's text and names at most three
  topics per form in a form conflict, with a count of the rest.
- README: the broker ACL table names `Config.BirthTopic`
  (`homeassistant/status` by default) as the birth topic.

## Acceptance

`GOMAXPROCS=2 go test -p 2 -race -count=1 ./cmd/... ./internal/...` ok;
the three test-106 tests `-race -count=5` ok, `./publisher/` `-race` ok;
`go vet ./cmd/... ./internal/... ./publisher/` clean; gofumpt v0.11.0
`-l` on every changed `.go` file prints nothing. Fuzz smoke (15–20 s each):
`FuzzObject`, `FuzzHacheck`, `FuzzHadoctor` pass.
