# Phase 3 — D, docs and supply chain

Unit D (docs and supply), HEAD `34b5ee9` (`review/p3`, origin/main after
#66). Reviewer: Opus, read-only; probes in
`SCRATCH/p3/D-probe/` (a `git archive HEAD` copy), never in the worktree.
IDs `HQ-P3-<theme>-50..65`.

## What was read

- `README.md` (568 lines), `CLAUDE.md` (306), `SECURITY.md` (28),
  `docs/open-items.md` (52), `CHANGELOG.md` top rule and the whole
  `[Unreleased]` section (lines 1–538), the three phase registers, the plan
  (`README.md` of this directory: units, method, finding IDs) and
  `decisions.md` rows 3, 7, 71.
- Package docs of `model`, `topic`, `payload`, `discovery`, `publisher`,
  `publisher/gomqtt`, `internal/dump`, `cmd/hacheck`, `cmd/hadoctor`; the
  `go doc -all` output of the six library packages (7 308 lines) scanned for
  doc links; exported docs read where a README or CHANGELOG claim pointed
  (`StateConfig`, `Containment.Err`, `gomqtt` constructors, `DetectSupervised`,
  `ParseSet`, the `hadoctor` report path, the `hacheck` bounds, the constants
  the CHANGELOG names).
- `.github/workflows/{ci,codeql,dependabot-auto-merge,release-on-tag}.yml`,
  `.github/dependabot.yml`, `.github/CODEOWNERS`, `.gitattributes`,
  `.gitignore`, `.golangci.yaml`, `Makefile`; no `.githooks` exists.
- go-mqtt v1.9.0 and go-ha-catalog v0.5.0 in the module cache (changelogs,
  `pump.go:961-989`, the `Deprecated:` identifiers, `data/mqtt.json`); core
  2026.11.3 `homeassistant/util/__init__.py:39-44`,
  `homeassistant/package_constraints.txt:64`; the nine consumer exports'
  `go.mod`.

## What was measured, and how

- Every README Go snippet that has no `…` (lines 35-82, 95-114, 157-254,
  405-411, 485-512) compiled as a package in the probe copy with the free
  variables as parameters: `go vet ./readmeprobe/` clean. The `…` snippets
  (101-102, 425-436) checked by identifier (`Suppresses`, `Derive`,
  `BuildDiscovery`, `ClimateFields.ModeStateTopic`, `Component.Fields any`).
- Release extraction dry run (the workflow's `awk` verbatim) on a copy of
  `CHANGELOG.md`: at HEAD `v0.42.0` fails with "no section for version
  0.42.0"; with `## [Unreleased]` renamed `## [0.42.0] - 2026-12-01` it
  yields 508 lines, 31 759 bytes, starting at `### Added` and ending before
  `## [0.41.0]` (GitHub's body limit is 125 000 characters). `v0.41.0`
  extracts its 12 lines.
- Action SHA pins resolved through the GitHub API (annotated tags
  dereferenced): checkout v7.0.1, setup-go v7.1.0, codeql-action v4.39.4,
  fetch-metadata v3.1.0 — all four match.
- Repository settings by `gh api` GETs (2026-11-30): see "Settings read back".
- `golangci-lint config verify` (v2.14.0): valid. `go mod tidy -diff` on the
  copy: clean.
- `GOMAXPROCS=1 go test -p 1 -run TestCLIExitCodes ./cmd/hadoctor/`: ok
  (the test that pins `no-availability` as exit 0).
- python-slugify 8.0.4 (local): `slugify('Größe', separator='_')` =
  `grosse`; `text_unidecode.unidecode('Größe')` = `Grosse`. python-slugify
  9.1.3 (core's pin) read from the downloaded wheel, not run:
  `slugify/slugify.py:52-65` transliterates through `unidecode` /
  `text_unidecode`, `Requires-Dist: text-unidecode>=1.3`.
- Doc links: a script over the `go doc` output and every `[X]` in non-test
  comments; two links resolve to nothing (HQ-P3-doc-57).
- Consumers: all nine `go.mod` require `sukramj.dev/go-hamqtt v0.41.0`;
  `"object_id"` literals in non-test Go: 0 in eight, 2 in openccu-loom
  (a log key and an identity-map key, not discovery JSON).

## Findings

| ID | Sev | `file:line` | Claim | Evidence | Proposed fix | Red test or guard |
| --- | --- | --- | --- | --- | --- | --- |
| HQ-P3-doc-50 | low | `README.md:320-333`; `cmd/hadoctor/main.go:24-39` | Both say `no-availability` sets exit 1 (README: "Everything but the last sets exit 1"; package doc: "Everything but the last two"). The README table also lacks `malformed-config`, `ignored-config` and `migration-request`. | Measured: `report` exits 1 only for dead-availability, dead-state, form-conflict, command-echo, malformed-config, ignored-config (`main.go:660-662`); `TestCLIExitCodes` (`main_test.go:185-191`) pins `no-availability` alone as exit 0 ("advisory"), and passes. An operator gating a pipeline on the doc expects a failure that never comes. | README table gets the three kinds; both texts say "`no-availability`, `orphan-availability` and `migration-request` are advisory; everything else sets exit 1". Move the exit set into one `blockingKinds` map `report` reads. | One test in `cmd/hadoctor` that reads the package doc's kind list and `../../README.md`'s table and requires each kind to exist and the advisory set named there to equal the complement of `blockingKinds`. |
| HQ-P3-doc-51 | low | `topic/topic.go:15-17`, `:244-247`; `topic/topic_test.go:13-15` | `Slug` transliterates umlauts "the way Home Assistant's own slugify does, so "Größe" becomes "groesse"". | Core's `slugify` is `unicode_slug.slugify(text, separator=separator)` (`homeassistant/util/__init__.py:39-44` at 2026.11.3), python-slugify pinned 9.1.3 (`package_constraints.txt:64`). Measured with 8.0.4: `grosse`; 9.1.3 read, not run: same unidecode backend (inferred `grosse`). So HA folds ä/ö/ü to a/o/u; `Slug` writes ae/oe/ue. Behaviour is frozen (decision 69) and right for the family; the sentence about Home Assistant is not. | Doc only: say the expansion is the family's convention (loom's), and that HA's own slugify writes `grosse`; the test comment likewise. No behaviour change. Overlap with C (a core claim without a cite). | — (doc); the phase-3 citation pass carries the core line. |
| HQ-P3-doc-52 | low | `README.md:358-369`; `CLAUDE.md:92-94`; `discovery/bundle.go:24-26` | "Read off core 2026.10.0b2"; the whole-document row lists only the device block, `platform` and `unique_id`; CLAUDE.md and the package doc: HA refuses a document "only over `device`/`origin` and a component's `platform`/`unique_id`". | Since phases 1–2 the code (at 2026.11.3, `discovery/inspect.go:20-28`) models more whole-document refusals: `origin`/`origin.name` required, unknown keys at document/device/origin/child-device level, `~` at document level, the shared options' values, `configuration_url`/`support_url`/`qos` (`KindDocumentValue`, `InspectDocument`, CHANGELOG.md:33-45, :141-143). The README's `entity_category: config` row names the add-time mechanism that HQ-P1-cite-118 replaced with a schema refusal. | Re-derive the table from `inspect.go`'s header and `InspectDocument`'s doc at 2026.11.3; state the version once; the three sentences name the document-level classes. Line accuracy is C's. | — (doc). |
| HQ-P3-doc-53 | low | `README.md:339`, `:349`; `CLAUDE.md:51`, `:96`; `publisher/publisher.go:4`; `topic/topic.go:9-10`; `model/slot.go:73`; `discovery/validate_unchanged_test.go:20` | "six consumers / six projects". | Measured: nine consumers require go-hamqtt v0.41.0 (daikin, homeconnect, ha2fabric, zendure, keba, mtec, unifi, hamapping, openccu-loom). Counts attributed to ADR 0083 (`README.md:457`, `topic/topic.go:21`) are the ADR's words and may stay. | "the consumers" (no count), or "nine (2026-11-30)" where the count is the argument. | — (doc). |
| HQ-P3-doc-54 | low | `docs/open-items.md:3-16`, `:30-33` | As of v0.37.0, six consumers, "All six consumers pin v0.36.0", `nonEntityPlatforms` a hand table, go-ha-catalog v0.3.0, rules read at 2026.10.0b2. | All nine pin v0.41.0 (measured). `nonEntityPlatforms` is derived from the catalog since HQ-P1-gen-111 (no such identifier left in `discovery/`), so the file broke its own rule "removed here in the same change" (`:8-9`). Catalog is v0.5.0; its `device_automation` schema still has only `automation_type`, `encoding`, `group`, `qos` (measured `data/mqtt.json`), so row 2.3 stays open. Rules are read at 2026.11.3. The phase 0–2 lift-wave items are nowhere in this file. | Refresh with the v0.42.0 release: date and version, nine consumers, drop `nonEntityPlatforms`, catalog v0.5.0, core 2026.11.3, re-measure the per-consumer rows or mark them as of their date; add a "Lift wave" section pointing at the three registers. | — (doc). |
| HQ-P3-doc-55 | note | `publisher/gomqtt/gomqtt.go:9-10`; `README.md:28`; `publisher/publisher.go:5`; `CLAUDE.md:39`; `discovery/bundle.go:9-11`, `:18` | Package docs: gomqtt is "fifteen lines" (README: "ten"); the publisher does "hash-dedup"; discovery does not produce the per-entity form; "Three entry points". | gomqtt is 208 lines with four constructors and the attribution path. The dedup store holds the bytes, not a digest (`publisher.go:395-396`, `README.md:122`). `RenderComponent` (`render.go:620`), `Component.EntityJSON` and `Runtime.PublishComponent` (`publisher.go:1238`) produce the per-entity form, as `CLAUDE.md:56-63` says. Validation now has `InspectBody` and `InspectDocument` too. | Reword the four sentences. | — (doc). |
| HQ-P3-doc-56 | note | `publisher/state.go:156-164`, `:395-396` | `StateConfig`'s zero value "gives QoS 1"; `QoSUnset` "is QoS 1"; "PulseQoS is the only field here whose default is QoS 0". | Under `discovery.StatusObjectEncoding` the state default is QoS 0 (`state.go:385-390`); `README.md:467` and `state.go:438` say so. | Name the exception in both field docs and the comment. | — (doc). |
| HQ-P3-doc-57 | note | `discovery/document.go:145`; `discovery/bundle.go:134` | Doc links `[ParseConfigTopic]` and `[TestNoComponentKeySerialisesAZeroValue]`. | Measured by the link script: neither resolves in `discovery` — `ParseConfigTopic` is `publisher`'s (`publisher/topic.go:141`), which `discovery` cannot link; the other is a test. | Plain text (`publisher.ParseConfigTopic`, `ConfigTopic.CoreReads`), backticks for the test name. | — |
| HQ-P3-doc-58 | note | `CLAUDE.md:74-75`, `:80-82`, `:263-267`, `:291-294`; `README.md:15-17` | "v0.x until loom and the first bridge run on this"; "All six reference implementations still publish [`object_id`]"; the local guard set is `check` + `generate-check` + `cover-check`; "see the Unreleased CHANGELOG entry"; "The API will move while openccu-loom migrates onto it". | All nine run on it (decision 3 / open question 2 holds the v0.42.0-or-v1.0.0 call). `object_id`: measured 0 of nine consumers put it in discovery JSON; and it is a present-tense consumer diagnosis. CI also runs `vuln` and `fuzz-smoke`, and the plan's method requires `make fuzz-smoke`. The binary entry is under `[0.34.1]` (`CHANGELOG.md:833`). | Reword (not the owner's model table): the `object_id` rule as a capability; the guard set names `make vuln` and `make fuzz-smoke`; the pointer names 0.34.1; the status line after decision 3. | — (doc). |
| HQ-P3-doc-59 | note | `CLAUDE.md:126-133`; plan `README.md` ("Method per phase"); `decisions.md:31`, `:71` | CLAUDE.md gives reference reading, citations and the review read-on-top to Fable; the review runs Opus only. | No silent contradiction: decision 7 (`decisions.md:31`) records the owner rule of 2026-11-24 (Opus in place of Fable); `.claude/agents/hunt.md` still `model: fable` (not used by this review). But the plan's and decision 7's line references into CLAUDE.md drifted: the gate rule is `:190-191` (cited `:192-193`), "at most one Opus agent" is `:271` (cited `:273`). | Update the line refs in the plan and decisions (notes only). No change to CLAUDE.md's model table. | — |
| HQ-P3-doc-60 | low | `CHANGELOG.md:161-170`, `:190-192`, `:195-200`, `:347-354`; `phase-0-register.md`, `phase-1-register.md` | Every API break has a migration note in CHANGELOG and a break-ledger row in its phase register (plan, "Method per phase"; decision 71: "break-ledger rows with migration notes"). | Phase-0 and phase-1 registers have no break ledger at all (phase 1 has the two removals, `Identity.Valid`, `Slot.Key`, addressless `Default` topics, `NewSmartHome` refusals, `BirthTopic`). Phase-2 ledger migrations missing from CHANGELOG: `Stop` bounded (set a larger or negative `StopDrain`), `Inspect` new refusals (the log key `publisher.bundle.component_withheld`, `publisher.go:1128`, tells a reader whether it applies), `StatePublisher` following `Generational` (a manual `Reset` may go). `payload.For`'s promotion change (`:347-354`) has no migration line (a struct relying on the later field winning, or on two same-depth names). The phase-0/1 breaks that exist do carry migrations in CHANGELOG (checked: removals `:520-538`, `Identity.Valid`, `Slot.Key`, `Default`, `NewSmartHome`, `BirthTopic`, `ConfigTopic.Topic`, sweep `retained`, `Close`). | Add the four migration sentences; add retro break ledgers to the phase-0/1 registers (notes only). | — (doc); the verifier checks each ledger row against a CHANGELOG `Migration:`. |
| HQ-P3-doc-61 | note | `CHANGELOG.md:81`, `:525`, `:537` | CHANGELOG's own rule (`:20-29`): a consumer note states a capability; evidence dated and attributed to the measurement. | "the latch openccu-loom puts on its own restart" is a present-tense statement about a consumer's tree; "No consumer constructed the type" / "No consumer imported it" are undated (the measurement is `phase-1-S.md:328`). | "the 30 s latch openccu-loom used (measured 2026-11-29)"; "no consumer constructed … (measured on the consumers' origin/main, 2026-11-29)". | — |
| HQ-P3-sup-62 | note | repository setting `actions/permissions/selected-actions` | Allow-list carries `softprops/action-gh-release@*` (carried, owner call). | Measured: `patterns_allowed` = `dependabot/fetch-metadata@*`, `softprops/action-gh-release@*`; no file outside `notes/`/`held/` names `softprops`; `release-on-tag.yml:97-102` uses `gh release create`. | Owner call: `gh api -X PUT repos/SukramJ/go-hamqtt/actions/permissions/selected-actions -F github_owned_allowed=true -F verified_allowed=false -f 'patterns_allowed[]=dependabot/fetch-metadata@*'` | — (setting; read back with the GET). |
| HQ-P3-sup-63 | note | `Makefile:103` | `cover-check` is the CI gate for coverage. | `go test … ./... >/dev/null`: a failing test inside `cover-check` prints only make's error, in CI as locally (inferred from the recipe; carried from the phase-0 pre-merge read, "phase 3"). Overlap with unit A (the gate's averaging). | Write the test output to a file and print its failure lines when the run fails. | — (the CI job itself). |
| HQ-P3-sup-64 | note | `.github/workflows/ci.yml:53-79`; `Makefile:64-88`, `:136-138` | Every CI step has a make target and the two stay in step (`Makefile:26-29`, `ci.yml:29-37`). | Mapping holds: vet, fmt-check, lint, generate-check, test, cover-check, vuln, fuzz-smoke all have targets; `tools`, `tidy`, `generate`, `test-cover` have no CI step. But the lint job re-implements `fmt-check` and `generate-check` inline (two copies; they agree today), and `make lint` / `make vuln` run whatever binary is on PATH while CI installs the pinned one (gofumpt is pinned both sides). No CI step checks `go mod tidy` (measured clean today). | CI calls `make fmt-check generate-check`; `lint`/`vuln` run `go run …@$(VERSION)` like `GOFUMPT`; optionally `go mod tidy -diff` in lint. | — |
| HQ-P3-sup-65 | note | `.github/workflows/release-on-tag.yml:13-19`, `:79-93` | "Release tags only (vX.Y.Z)"; the body is the CHANGELOG section. | Filter is `v*`, the ruleset's `refs/tags/v*` — consistent, the comment's `vX.Y.Z` is looser than it reads. Dry run: v0.42.0 needs `## [Unreleased]` renamed to `## [0.42.0] - <date>` in the tagged commit, otherwise the job fails loudly (by design); after the rename the section extracts whole. | Comment: "`v*` (meant for vX.Y.Z)"; release checklist: rename the heading in the release pull request. | — |

Held: none (no open security weakness found).

## Settings read back (2026-11-30, GETs)

- Branch protection `main`: required checks `lint`, `test (ubuntu-latest)`,
  `test (macos-latest)`, `test (windows-latest)`, `codeql (go)`,
  `cover-check`, `vuln`, `fuzz-smoke` (app 15368), strict; `enforce_admins`
  on; conversation resolution on; 0 approvals; no force push or deletion.
  Matches the phase-0 owner call.
- Ruleset "release tags" (tag, active, `refs/tags/v*`, creation/update/
  deletion/non-fast-forward, admin role bypass).
- Actions: selected actions, GitHub-owned allowed, `sha_pinning_required:
  true`, default workflow token read, cannot approve pull requests.
- Code scanning: 0 open (alerts 1 and 2, `go/allocation-size-overflow`,
  fixed 2026-11-30 08:20 on main — HQ-P0-sup-20 closed as planned). Default
  setup not configured (the workflow is the only CodeQL).
- Secret scanning and push protection on (non-provider patterns and validity
  checks off); 0 open alerts. Dependabot security updates on, 0 open alerts.
- Immutable releases on; private vulnerability reporting on (SECURITY.md's
  link works). v0.39.0–v0.41.0 report `immutable: false` (created before the
  setting).
- Merge: squash only, auto-merge allowed, branches deleted on merge.

Workflows otherwise hold: top-level `contents: read` in CI, write scopes only
in CodeQL (`security-events`, `cache: false`), auto-merge (no checkout,
author and actor both Dependabot, family modules excluded including grouped
updates) and the release job (no repository code, no cache,
`persist-credentials: false`, ancestor-of-main check, `--verify-tag`); every
job has `timeout-minutes`; main runs are never cancelled; every Go setup uses
`go-version-file: go.mod` (`go 1.27.4`); no `pull_request_target` with a
checkout. `CODEOWNERS` `* @SukramJ`; `.gitattributes` pins the golden file
to LF.

## Claims that hold (checked, no row)

README: every non-`…` snippet compiles; `make check`/`cover-check`
comments; `example_runtime_test.go`, `example_smarthome_test.go`,
`conformance*_test.go` exist; `TransportV311`/`SplitV311` withhold both MQTT
5.0 capabilities and `Handle` wraps `ErrAttributionUnavailable` in
`ErrAmbiguousRoutes`; `DeliverRetained` default off; `DefaultStatsInterval`
60 s; `Containment.Err` semantics; birth topic ACL row; zero third-party
dependencies (`go.sum` has the two family modules only). CHANGELOG
Unreleased: the constants it names (1 024 jobs, 4 MiB, `StopDrain` 5 s,
cooldown 10 s, latch 30 s, teardown 5 s, `MaxTopicLen` 65 535, 65 536
observed configs, 512-byte texts, 200/50 findings, 10 000 diagnoses);
go-mqtt v1.9.0 recovers handler panics (`pump.go:961-989`) and none of its
`Deprecated:` identifiers is used here; go-ha-catalog v0.5.0 deep-copies on
`Load*` (its `CHANGELOG.md:20-24`); `gen_fields.go` header names snapshot
2026.11.3 (`SnapshotVersion` "2026.11.3"); no Unreleased entry diagnoses a
consumer at file and line. No doc outside CHANGELOG and notes still names
`catalog/`, `AvailabilityPublisher` or its identifiers.

## Lift-wave notes against CHANGELOG

Consistent: `ConfigTopic.Topic` (phase 0, `CHANGELOG.md:296-301`), `Close`
cancels the replay, `RestartLatch` (negative = none), `MaxQueued`/`Dropped`,
`BirthTopic` (decision 72, with `Migration:`), `Identity.Valid` (api-162),
`ErrDeviceCollision` (data-161, decision 75 with `Migration:`), the removals
(decision 71), the retire order (conc-104). Missing in CHANGELOG: the
`StopDrain` and `Generational` lift notes (decision 74, api-103) —
HQ-P3-doc-60. `QoSFromWire` (api-51) is not new; its 0.34 entry stands.

## Summary

| Severity | Count |
| --- | --- |
| high | 0 |
| medium | 0 |
| low | 6 (doc-50, -51, -52, -53, -54, -60) |
| note | 10 (doc-55 … -59, -61, sup-62 … -65) |
| held | 0 |

## Carried items: outcome

- **`softprops/action-gh-release@*` allow-list entry:** still in the
  allow-list, used nowhere (release uses `gh release create`) — owner call,
  exact PUT in HQ-P3-sup-62.
- **Dependabot gomod comment (`dependabot.yml:3-4`):** fixed by
  HQ-P0-sup-23 (`ad3f6f2`); at HEAD the comment names go-mqtt and
  go-ha-catalog as family modules held for review, matching `go.mod` and
  `dependabot-auto-merge.yml:38-43`; `reviewers` gone, `CODEOWNERS` present.
  Closed.
- **`docs/open-items.md` staleness:** confirmed stale in six places
  (HQ-P3-doc-54); row 2.3 (catalog `device_automation`) is still open at
  go-ha-catalog v0.5.0.
- **Phase-0 pre-merge note "cover-check hides test output (phase 3)":**
  HQ-P3-sup-63.
