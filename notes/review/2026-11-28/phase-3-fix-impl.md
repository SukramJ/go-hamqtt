# Phase 3 — implementer report (group I)

Branch `p3-impl` from `68ed84c`, local only (no push, no PR). Per touched
package: `GOMAXPROCS=2 go test -count=1 -p 2`, gofumpt v0.11.0 `-l`,
`golangci-lint run --concurrency=2` — all green at the last commit for
`model`, `topic`, `discovery`, `publisher`, `publisher/gomqtt`,
`cmd/hadoctor`. `make check` / `make cover-check` not run (coordinator).

## Per row

| ID | Commit | Test / guard | Red seen |
| --- | --- | --- | --- |
| test-01 | `d73c900` | the recipe; probe module in the scratchpad (`p3i-cov/`) | before: reason hidden (A's probe); after: `a_test.go:5: THE-REASON` printed, log kept in `cover-test.log` (git-ignored, `make clean` removes it) |
| test-02 | `d73c900` | the recipe | taken (simple): the floor is now covered statements / all statements per package from `coverage.out`; probe: 66.7 % passes 60, fails 80. All packages were ≥ 88 % weighted (A's table), so no package newly fails; not re-measured here (no `cover-check`) |
| test-03 | `9dccd05` | `coreValueRules` (one key→rule table, used by `inspect_core.go` and `document.go`, messages unchanged); `TestEveryCoreValueRuleHasARefusingAndAnAcceptingCase` (completeness + per-rule cases), `TestCoreValueRulesRefuseThroughInspect` (InspectBody sensor + InspectDocument) | M1 (`ok \|\| !ok`): `rule "encoding" refuses "utf-8"`; M2 (`x < -1e18`): `rule "message_expiry_interval" accepts -1` and `document message_expiry_interval -1: no document-value error` |
| test-04 (public) | `79151fd` | `TestPeerDrivenDiagnosticsSitUnderALimiter` reads every non-test `.go` (glob, ≥ 10 files asserted) and Debug/Info/Warn/Error, the `*Context` forms, `Log`, `LogAttrs` | GREEN at base, no other line red. Bite: `sweep.go:384` tick replaced by `uint64(0), true` → `sweep.go:385:5: Warn publisher.sweep.retract_failed … not under a limiter's tick`; restored |
| test-05 | `ea146c0` | shared `r3iFanout` (both fakes); `$share/` no replay; empty `seed` deletes; `hold`/`flush`/`asyncDelivery`; 4 new subtests of `TestFakeDispatchesAsGoMQTTDoes`; `async_delivery_test.go`: sweep, birth, supersede after-return variants (`-race -count=5` green); `fake_test.go:80` reworded | the three new difference cases are red on base per A's probe (1 handler call not 2; 1 `$share/` replay; empty seed replayed); not re-run on base here. No runtime test went red with the fixes or in async mode |
| test-06 | `faa1e25` | skipped conformance test deleted; micro-sign skip → `t.Fatal` | — |
| api-07 | `5ac1302` | — | — |
| api-08 | `929a882` | `model/import_cut_test.go` `TestPackageImportsStayInsideTheCut` (every package dir needs an entry) | `_ "sukramj.dev/go-mqtt"` in `model/description.go` → `imports sukramj.dev/go-mqtt, outside the cut`; restored |
| test-11 | `04c2d21` | `* text=auto eol=lf`; `--renormalize` changed nothing | — |
| test-12 | `ab382b3` | `actions/upload-artifact@cf430e0…` (v7.0.2, lightweight tag resolved by `gh api`), `if: failure()` | — |
| sup-64 | `ab382b3` | CI steps call `make vet/fmt-check/lint/generate-check/tidy-check/vuln`; `GOLANGCI_LINT`/`GOVULNCHECK` are `go run …@$(VERSION)` (checked: v2.14.0 / v1.8.0 run); new `tidy-check` (clean); CI env versions removed (Makefile is the one pin) | — |
| sup-65 | `d8ba181` | comment + release checklist in `release-on-tag.yml` header | — |
| doc-50 | `b764f9a` | `blockingKinds`; `TestExitCodeDocsMatchBlockingKinds` (doc list = README table, advisory sentence = complement) | README sentence without `migration-request` → `README calls [no-availability orphan-availability] advisory; … is [migration-request no-availability orphan-availability]` |
| doc-51 | `29ecb30` | doc + test comment; core `util/__init__.py:13,39-44`, `package_constraints.txt:64` re-read | — |
| doc-53 | `def5010` | D's list + `model/device.go:28`, `model_test.go:78` | — |
| doc-54 | `ae33ddd` | — | — |
| doc-55 | `def5010` (publisher dedup), `464e86b` (gomqtt, README), `e9210b9` (discovery package doc lines 7-11, 18; not 24-26) | — | — |
| doc-57 | `e9210b9` | — | — |
| doc-59 | `4d0eed0` | `:192-193`→`:190-191`, `:273`→`:271`, `:132, :134`→`:130, :132` | — |
| doc-60 (notes) | `0c7437d` | retro ledgers in phase-0/1 registers | — |
| cite-101 | `785ff9a` | 29 citations per C's appendix, each core line re-read; `-update-verdicts`: golden diff 26 lines, all `inspect: ` labels, 0 verdict lines | — |
| cite-102 | `0194032` | eight comments, incl. `model/device.go:210` | — |
| cite-103 | `a07ad76` | — | — |

## For the coordinator

- CLAUDE.md (not touched): api-08's layout sentences (`topic → model`; go-mqtt
  also in two `publisher` test files as the oracle); doc-55's
  `CLAUDE.md:39` "hash-dedup"; sup-64 changes what "pinned to match ci.yml"
  means. doc-59's refs go stale again if CLAUDE.md's lines move.
- `sweep_test.go:43` `seed(…, nil)` now deletes (comment reworded).
- Left as dated history: "six" in `bundle.go:147,263`, `fields_test.go:201`,
  `topic/pulse.go:101`, `topic/smarthome.go:90`, `render_frame.go:43`.

## Proposed CHANGELOG lines (Unreleased)

- `make cover-check` keeps the test output in `cover-test.log` and prints it
  when a test fails; the floor is statement-weighted per package.
- CI calls the make targets; `make lint` and `make vuln` run the pinned tool
  versions through `go run`; new `make tidy-check`; a failing fuzz-smoke
  uploads its crashers.
- `hadoctor`: `no-availability`, `orphan-availability` and `migration-request`
  are advisory; the docs said otherwise (behaviour unchanged).
- Docs: `topic.Slug`'s ae/oe/ue/ss expansion is the family's convention;
  Home Assistant's own slugify (python-slugify 9.1.3) writes `grosse`.
