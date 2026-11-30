# Owner decisions, whole-codebase review

Each put as a wizard step with the recommendation first; the owner's choice
is the row. IDs are `HQ-…` (`README.md`, "Finding IDs"). Decisions of the
earlier family reviews are cited as "ha2fabric decision n"
(`go-ha2fabric/notes/review/2026-11-23/decisions.md`) and "go-mqtt decision
n" (`go-mqtt/notes/review/2026-11-28/decisions.md`). Rows 1–20 are copied
verbatim from go-mqtt's `decisions.md`, which copied them from
go-ha-catalog's; the `CR-…` and `MB-…` IDs in them are go-ha-catalog's and
go-modbus's.

**Numbering.** One family numbering: rows 21–55 are go-mqtt's own
decisions and are not copied here; the decisions of this review continue
at 56. A number cited without a repository name below 21 is a family row
of this file; 21–55 always carry "go-mqtt decision".

## 2026-11-28, for the five libraries

The same rows stand in go-ha-catalog, go-modbus, go-mqtt, go-hamqtt and
go-hamapping. Two wizards of four questions; the owner took the
recommendation in seven of eight and chose otherwise in row 4.

| # | Subject | Decision |
| --- | --- | --- |
| 1 | Cut | **Staggered.** go-mqtt, go-hamqtt, go-hamapping: the adapted five phases of go-ha2fabric (0 basis with threat model and fuzz, 1 package pass, 2 flows and adversarial, 3 architecture, tests, docs and supply chain, 4 convergence). go-modbus and go-ha-catalog (each under 1 000 hand-written lines): **compact, three phases** (0 basis, 1 full pass including adversarial and supply chain, 2 convergence) |
| 2 | Order | **Bottom-up by dependency**: go-ha-catalog and go-modbus together, then go-mqtt, go-hamqtt, go-hamapping; fixes below are pinned before the libraries above are read |
| 3 | Releases | **One tag per repository at the end of its review.** Phase pull requests merge into main untagged; after a repository converges it is released, then one consumer lift wave (the bridges, openccu-loom, go-ha2fabric, the libraries above) |
| 4 | API breaks | **Allowed everywhere, go-mqtt included** (owner chose this over "v0 yes, go-mqtt no"): a clean API before compatibility; each break with a `CHANGELOG.md` line and a migration note; a break in go-mqtt means a `/v2` module (row 8) |
| 5 | The go-fabric-server audit (ha2fabric decision 55) | **After the five libraries**; go-ha2fabric and the server lift the new library versions in the consumer wave before the server is read |
| 6 | Trust in the threat models | **The caller trusted, the peer not**: the consuming code is trusted; everything from outside is not: the MQTT broker and its payloads (go-mqtt), the Modbus device or gateway (go-modbus), discovery payloads (go-hamqtt), Home Assistant entity data (go-hamapping); for go-ha-catalog the regeneration pipeline from Home Assistant's source is the supply-chain surface |
| 7 | Process | **As go-ha2fabric, unchanged**: every role Opus (owner rule of 2026-11-24 in place of Fable), at most five agents per phase for review and verification, at most two implementers, no sub-agents in implementer briefs, one fresh session per phase, one bundled fix pull request per phase (squash, auto-merge), open security items held back until their fix merges, owner questions as a wizard. go-ha-catalog and go-modbus run each phase in the same session, the cap counting both |
| 8 | go-mqtt v1 if a v2 is cut | **v1 frozen**: every consumer belongs to the owner and moves to v2 in the lift wave; v1 gets no further release, its README points to v2 |

## 2026-11-29, phase 0

Two wizards of four questions after the phase-0 verification (go-ha-catalog
and go-modbus together); the owner took the recommendation in seven of eight
and chose otherwise in row 16. Rows 9–10 stand family-wide; rows 11–14 concern
go-ha-catalog, row 15 go-modbus. The security rows they answer are held
(`held/phase-0-verify.md`) and are named here by ID only.

| # | Subject | Decision |
| --- | --- | --- |
| 9 | Dependabot auto-merge (CR-P0-sup-25, -26, -36; MB-P0-sup-20, -21) | **One sweep across the family**: gate on the pull request's author, auto-merge only listed update types, never auto-merge `github-actions` in a repository whose workflows hold a PAT or App key (go-ha-catalog), exclude the family libraries from auto-merge in go-hamapping |
| 10 | Repository settings (CR-P0-sup-27; MB-P0-sup-22, -23, -24) | **All**: tag ruleset for `v*`, immutable releases, `enforce_admins`, SHA pinning required, required checks pinned to app 15368; each as an exact `gh api` call, run after the owner approves it |
| 11 | Gate before a catalog release (CR-P0-sup-21, -gen-20, -gen-22) | **Environment on the tag job**: regeneration pull requests keep auto-merging behind a path allow-list (`data/`, `hacatalog.go`, `gen_vocab.go`); the tag job waits in an environment `release` for the owner's approval |
| 12 | Identity of the catalog automation (CR-P0-sup-28) | **A GitHub App** installed on go-ha-catalog only (contents and pull requests write), short-lived tokens per run; `RELEASE_PAT` is retired once the App runs |
| 13 | The regeneration job (CR-P0-sup-20, -24) | **Two jobs, caches off**: an extract job without secrets (`contents: read`) uploading `data/*.json` only; a publish job with the App token and the path allow-list; the Go cache off in every workflow that holds a write token |
| 14 | The stalled 2026.11 regeneration (CR-P0-sup-01, CR-P0-data-50) | **Model, then catch up**: phase 1 G models core's "`components` or `child_devices`" rule and adjusts `TestDeviceBundleSchema`; the catch-up to 2026.11.x runs only behind row 11's gate |
| 15 | go-modbus API and docs | **All four recommendations**: MB-P0-peer-20 README corrected, behaviour accepted; MB-P0-conc-21 `Connect` dials outside the lock; MB-P0-api-20 unit ID 0 documented, go-mtec2mqtt gets a `MODBUS_SLAVE` default in the consumer wave; MB-P0-err-01 a cancelled or expired context yields an error matching `context.Canceled` / `context.DeadlineExceeded`, `Close` during a call yields `ErrNotConnected` |
| 16 | Scope of the phase-0 fix wave | **Everything in phase 0** (owner chose this over "code and docs now, settings later"): every confirmed row of both repositories, the catalog's pipeline rework (rows 11–13), and row 9's Dependabot sweep in go-mqtt, go-hamqtt and go-hamapping in this phase; one pull request per repository; the settings of row 10 and the App of row 12 need the owner's hand |
| 17 | Who may release the catalog (CR-P1-sup-01) | **A second, release-only GitHub App**: its key only in environment `release`; a tag ruleset lets only that App and the owner create `v*` tags; the regeneration App loses tag rights |
| 18 | Scope of the 2026.11 model (decision 14, CR-P1 G design) | **Full design** (owner chose this over the verifier's trimmed cut): `device_discovery_required_one_of` checked against core's own validator, `bundle_device_info_schema`, the child-device schema, `entity_platforms`, the identifiers/connections rule; `TestDeviceBundleSchema` asserts the rule; then the catch-up to 2026.11.3 behind row 11's gate |
| 19 | Allowed actions (CR-P1-sup-23) | **Allow-list in all five libraries**: GitHub-owned actions plus the actions in use, each as an exact `gh api` call run after the owner approves it |
| 20 | Scope of the phase-1 fix wave | **Everything**: every confirmed medium, low and actionable note of both repositories, including data and API breaks (decision 4); notes without an action are accepted with a reason |

## Reading for go-hamqtt

How rows 1–20 bind this repository (the coordinator's reading, not a new
decision).

| Rows | Here |
| --- | --- |
| 1 | The five phases of go-ha2fabric (`README.md`, "Phases") |
| 2 | Fourth in the order; this review reads against go-mqtt v1.9.0 (2026-11-30) and go-ha-catalog v0.5.0 (2026-11-29), the tags their reviews ended with; when the pins move is open question 1. go-hamapping's review reads against this repository's new tag |
| 3 | One tag at the end, v0.42.0 or v1.0.0 (open question 2); then the lift wave: go-hamapping and go-ha2fabric, the six bridges, openccu-loom |
| 4 | Breaks allowed; the module is v0 (`go.mod:1`, `CLAUDE.md:76-77`), so a break is a minor bump with a `CHANGELOG.md` line and a migration note; no `/vN` path |
| 8 | No counterpart: row 8 concerns a go-mqtt `/v2`; go-mqtt cut none (go-mqtt decision 46, v1.9.0) |
| 5 | The go-fabric-server audit waits for all five libraries |
| 6 | The consuming bridge and its configuration trusted, including the device data it hands to `model`/`discovery`; the broker, every publisher on a subscribed topic (commands, maintenance, birth, retained configs under the discovery prefix) and a capture fed to `hacheck`/`hadoctor` not |
| 7 | As written; this repository's `CLAUDE.md` is stricter (`CLAUDE.md:133`, `:156-163`, `:192-193`, `:273`; `README.md`, "Method per phase") |
| 9, 16 | Done here: the Dependabot gate merged as #62 (`2f7f8f7`, in the baseline `f65d57d`); phase 0 reads it, it does not redo it |
| 10, 19 | Applied here in the family sweep (required checks `lint`, `test` × 3, `codeql (go)` on app 15368, `enforce_admins`, `release tags` ruleset, SHA pinning, actions allow-list, immutable releases; measured 2026-11-30, `README.md`, "Facts the cut rests on"); phase 0 reads them back as evidence. A new CI job (`fuzz-smoke`, `cover-check`, `vuln`) joins the required checks by one exact `gh api` call with the full list |
| 11–15, 17, 18 | go-ha-catalog and go-modbus only; no counterpart here (no App, no PAT, no regeneration job, no environment). Row 18's 2026.11 model reaches this module through go-ha-catalog v0.5.0's tables (`MQTT.EntityPlatforms`, `BundleDeviceInfoSchema`, `ChildDeviceDiscoverySchema`, the one-of rules) |
| 20 | Scope of those repositories' phase-1 wave; the scope of each fix wave here is put to the owner at its phase |

## Lessons carried in

From the go-ha-catalog and go-modbus runs (`go-modbus/notes/review/2026-11-28/phase-1-register.md`,
`phase-1-premerge.md`; the go-ha-catalog phase-0 and phase-1 registers) and
the go-mqtt run (`go-mqtt/notes/review/2026-11-28/phase-*-register.md`, the
coordinator's notes of 2026-11-28 to 2026-11-30). Each applies to every fix
wave here.

| Lesson | Here |
| --- | --- |
| Python's YAML loader accepts duplicate keys; a workflow edit is linted with yamllint's `key-duplicates` | Run on every workflow change; no yamllint in CI at the baseline (`ci.yml:36-90`) |
| Windows checks out text with CRLF; a test that compares committed bytes needs `.gitattributes` or a line-ending-neutral comparison | No `.gitattributes` at the baseline; `discovery/gen_fields.go` (diffed by `generate-check`), test fixtures and any new fuzz corpus are the committed bytes to check |
| A test helper that reads state after starting the goroutine it races with flakes on Windows | `TestSweepTrimsTheWindowToTheBudget` failed on Windows once (`publisher/sweep_test.go:184-198`, run 45718613336); phase 0 sweeps the timing tests of `publisher` for the class |
| `actions/setup-python` needs a minor version the runner image has, not a patch | No Python here; applies only if a cross-check against core's own validator is added |
| A sub-agent must not run the full gate or a repo-wide lint | Also this repository's rule (`CLAUDE.md:192-193`); the coordinator runs the gates in phase 0 too |
| Held wording stays out of commit subjects, `CHANGELOG.md` and docs until the fix merges | Migration notes included |
| Release only from a commit on `main`; concurrency per event; `timeout-minutes`; `go-version-file` | go-modbus MB-P1-sup-52, -53, -56; `go-version-file` is in place here (`ci.yml:44`), the rest read in phase 0 and 3 |
| Run `gofumpt -l` and `golangci-lint` on a merge before the full gate: sed-inserted imports break the grouping, and `typeDefFirst`, SA4000 and `thelper` fire on merged code that each branch passed | Every integration of an implementer's branch or a scripted edit; `make generate` too, since it formats `gen_fields.go` (`Makefile:50-53`) |
| A probe agent's exploit tests are good regression sources | Phase 2's failing tests become the fix wave's red tests, kept as standing guards |
| An existing test can pin the contract a fix wants to break; find a non-breaking shape before flipping it | `TestValidateIsUnchanged` (`discovery/validate_unchanged_test.go:164`) pins the frozen `Validate`; the delivery and ordering tests of `publisher/command_test.go` pin the router |
| A test that relies on a blocked socket write must fill the buffer first | Applies to any test against a real go-mqtt client over a socket; the fake transport here does not block |
| Test helper names collide across parallel authors' files in one package | Prefix helpers per author or unit when two writers add tests to `publisher` or `discovery` in one wave |
| `gh pr merge --auto` on the phase pull request needs the owner's explicit words | Each phase pull request; Dependabot's own auto-merge (row 9) is separate |
| A new lock that teardown also takes can deadlock | `CommandRouter.Stop`, `Runtime.Close`, the sweep slot and the birth dispatcher take locks a delivery or a worker holds (`command.go:489`, `sweep.go:470-488`, `birth.go:249-315`) |
| Windows CRLF and goroutine-race test helpers flake on Windows | See the two rows above; `test (windows-latest)` is a required check |
| A scheme-first URL check can leak the userinfo of a URL into a log | Any broker or capture URL a tool or doc example prints |
| CodeQL taint needs a constant barrier; a sanitiser it cannot see through does not clear the alert | Peer text into logs (`publisher/instance.go:289`, `:306`, `set.go:215`, `command.go:1162`) |
| Required checks are set by `PATCH …/required_status_checks` with the full list, never one context at a time | Row 10's reading above |

## 2026-11-30, go-hamqtt

Owner decisions on the plan's open questions 1–4 (wizard, 2026-11-30); the
owner took the recommendation in all four.

| # | Subject | Decision |
| --- | --- | --- |
| 56 | When go-mqtt v1.9.0 and go-ha-catalog v0.5.0 are lifted (open question 1) | **Phase 0, the first commit of its fix wave**: both pins move, the catalog is loaded once (CR-P1-api-155), no deprecated go-mqtt identifier, `make generate` and `TestValidateIsUnchanged` read against the new tables; phase 1 reads against the new pins |
| 57 | The version at the end (open question 2) | **v0.42.0**: breaks from the review as a minor bump (decision 4); v1.0.0 is a separate decision after the lift wave |
| 58 | How far the review reads the nine consumers (open question 3) | **Call sites as evidence** (as go-mqtt decision 23): reviewers read how the consumers call go-hamqtt to judge API findings; a defect in a consumer becomes an issue there or a lift-wave item, not a fix here |
| 59 | The Home Assistant core reference (open question 4) | **Core 2026.11.3**, the snapshot go-ha-catalog v0.5.0 carries, fetched in phase 0 with its SHA-256; phase 3 cite re-reads every core citation against it, a changed line is a finding |

## 2026-11-30, phase 0

Two wizards of four questions after the phase-0 verification; the owner
took the recommendation in seven of eight and chose otherwise in row 60.
Rows on held findings name them by ID only.

| # | Subject | Decision |
| --- | --- | --- |
| 60 | Scope of the phase-0 fix wave | **Everything now** (owner chose this over "the rows the verifier assigns to phase 0"): every confirmed row of phase 0, including those the verifier placed in phase 1 or 3, in the one phase-0 pull request; HQ-P0-test-50 struck by the coordinator (the recipe runs under `.SHELLFLAGS := -euo pipefail`, `Makefile:9`; a crasher and a compile failure both exit 2, reproduced 2026-11-30) |
| 61 | HQ-P0-bound-20 | **A per-worker cap that drops and counts**: job and byte bounds as additive `CommandConfig` fields, a warning on crossings only, `Stop` keeps draining what was accepted; the "never drops" wording changes with a `CHANGELOG.md` line |
| 62 | HQ-P0-data-23 | **Recover as go-mqtt v1.9.0 does** (`callHandler`): in the command workers and the birth dispatcher, logged with a stack but without payload or topic, rate-limited |
| 63 | HQ-P0-cmd-20, -cmd-50 | **Document, plus a restart latch**: the maintenance doc names who can reach it; a `restart` after the first is ignored for a latch period (as openccu-loom's 30 s latch); `Shutdown` called once (`sync.Once`) |
| 64 | HQ-P0-bound-23 | **Cooldown with one trailing replay** |
| 65 | HQ-P0-data-20, -data-21 | **`topic.Safe` now, `Slug` after measuring**: `Safe` is tightened in phase 0 (it changes only topics that were unusable); which fleet IDs a `Slug` change would move is measured, and the `Slug` change is decided in phase 1 |
| 66 | Publication of the threat model | **Whole, in the fix pull request** (as go-mqtt): `held/threat-model.md` becomes `threat-model.md` with the pull request that fixes its held rows |
| 67 | HQ-P0-cmd-03 | **Trim the wrapped value; blank is empty**: `{"val":""}` and `{"val":"   "}` yield `ErrEmptySet` as a blank plain payload does; `CHANGELOG.md` line |
| 68 | Scope of the phase-1 fix wave | **Everything now** (owner chose this over the verifier's split, as decision 60): every confirmed row of phase 1, including those the verifier placed in phase 2 (X2), phase 3 (cite) or the lift wave, in the one phase-1 pull request; a consumer defect stays a lift-wave item (decision 58) |
| 69 | HQ-P0-data-21, HQ-P1 Slug rows (decision 65) | **Freeze `Slug`, add `SlugID`**: `Slug` stays byte-identical under a golden test; an additive `SlugID` hashes only non-empty inputs that would collapse to `x`; a check refuses duplicate node and unique ids across devices; no consumer id moves, openccu-loom's `slug == "x"` check keeps working |
| 70 | HQ-P1-data-50 | **Non-finite is "no value" everywhere**: `null` in the JSON envelope, `None` on raw state topics, refused with an error in the status object; one documented rule, `CHANGELOG.md` line |
| 71 | HQ-P1-api-50, -api-115 | **Remove `catalog/` and `AvailabilityPublisher`** before v0.42.0 (no consumer uses either; both carry confirmed defects); keep the runtime diagnostics and the remaining unused surface, each documented with its purpose; break-ledger rows with migration notes |
| 72 | HQ-P1-api-08 | **`Config.BirthTopic` and `Config.BirthPayload`, core's defaults**: `homeassistant/status` and `online` whatever the discovery prefix; behaviour changes only for a non-default prefix; `CHANGELOG.md` line and migration note |
| 73 | Phase-0 leftovers | **Removed**: branch `p0-impl` and its agent worktree in the main checkout (content merged in #64), 2026-11-30 |
| 74 | HQ-P2-bound-02 (revisits 61) | **Bounded drain**: `Stop` drains what was accepted on a fixed budget detached from the caller's context, then discards and counts the rest (`Dropped`); an ordinary shutdown still finishes accepted commands; `CHANGELOG.md` line |
| 75 | HQ-P2-data-58, -data-150 | **Home Assistant's device identity**: two documents are the same device iff their identifier sets or their normalised connection sets intersect (core's device registry); the collision check uses this rule, so reordered identifiers or a connection in other case are the same device and two devices sharing one are refused; `CHANGELOG.md` line |
| 76 | Scope of the phase-2 fix wave | **Everything now** (as decisions 60 and 68): every verified phase-2 row in the one phase-2 pull request; a consumer defect stays a lift-wave item (decision 58) |

## 2026-11-30, phase 3

Two wizards after the phase-3 verification (`phase-3-verify.md`); the owner
took the recommendation in four of five and chose otherwise in row 81.

| # | Subject | Decision |
| --- | --- | --- |
| 77 | Scope of the phase-3 fix wave | **Everything now** (as decisions 60, 68, 76): every verified phase-3 row with a proposed fix, including the held half of HQ-P3-test-04, in the one phase-3 pull request; HQ-P3-api-10 is input for the phase-4 API pass |
| 78 | HQ-P3-sup-62 | **Remove `softprops/action-gh-release@*` from the Actions allow-list now**: the exact `gh api` call goes to the owner first; nothing in this repository uses it since the phase-0 release rework |
| 79 | HQ-P3-cite-100 (+doc-52) | **Rewrite the README validation table at 2026.11.3** from `discovery/inspect.go`'s header, with the document-level refusal classes also named in `CLAUDE.md` and `discovery/bundle.go` |
| 80 | HQ-P3-disc-105 | **Doc note only**: `Publish`/`PublishBundle` document core's partial apply of a device document while a component is still being added (core `discovery.py:749-757`) and that a birth replay cures it; no behaviour change (inferred from core's code, not measured on a running core) |
| 81 | HQ-P3-api-09 | **Exclude `notes/` from the module zip by a nested `notes/go.mod`** (owner chose this over keeping it as the other family libraries do); repository browsing unchanged; a family-wide pattern to carry to the other libraries later |

## 2026-11-30, phase 4

One wizard after the run-1 verification (`phase-4-run1-verify.md`): run 1
yielded no new high or medium, so phase 4 converged in run 1 (README,
row "4 Convergence"). The owner took the recommendation in all four rows.

| # | Subject | Decision |
| --- | --- | --- |
| 82 | Scope of the phase-4 fix wave | **Everything now** (as decisions 60, 68, 76, 77): every verified run-1 row with a proposed fix in the one phase-4 pull request, notes included; consumer defects and consumer test breaks (HQ-P4-api-147, -api-180) are lift-wave items (decision 58); the fix pull request gets a pre-merge read over its own delta |
| 83 | HQ-P4-api-145 | **Accessor plus `Deprecated:`**: `(*Runtime).BirthTopic()` returns the resolved `Config.BirthTopic`; `BirthTopic(prefix)` is marked `Deprecated:` so the owner rule on deprecated identifiers moves the four bridges' call sites in the lift wave; no compile break |
| 84 | Unused surface (HQ-P4-api-146, HQ-P3-api-10) | **Remove `discovery.Dynamic`** before v0.42.0 (break-ledger row, no user); `model.OriginPolicy`, `OriginPolicyFunc` and `Precedence` stay as documented utilities (decision 71) |
| 85 | Release of v0.42.0 (decision 57) | **Owner's go first**: after the merge, the gates on `main` and the pre-merge read, the coordinator presents the `CHANGELOG.md` section and the exact tag command; the tag is pushed only on the owner's word |
