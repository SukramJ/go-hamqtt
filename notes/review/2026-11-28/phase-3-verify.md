# Phase 3 — verify (units A, D, C)

- **HEAD:** `cca3900` (`review/p3`; the unit reports on top of `34b5ee9`, no code change between). Read-only; this file and `held/phase-3-verify-held.md` are the only writes.
- **Inputs:** `notes/review/2026-11-28/phase-3-A.md` (13 rows), `phase-3-D.md` (16), `phase-3-C.md` (8).
- **Pins:** core 2026.11.3 at `SCRATCH/core/homeassistant`; go-mqtt v1.9.0 in the module cache.
- **Measured** (copy `SCRATCH/p3/verify-probe`, `git archive cca3900`, `GOMAXPROCS=1 go test -p 1 -count=1`):
  - test-03 M1 (`encodingProblem`: `ok || !ok`, `core_values.go:151`): `./discovery` **ok 30.9 s** — survives.
  - test-03 M2 (`expiryProblem`: `x < -1e18`, `core_values.go:169`): `./discovery` **ok 35.5 s**, `./publisher` ok, `./cmd/...` ok — survives the whole module's suites that reach it.
  - doc-51: venv in the probe, `pip install python-slugify==9.1.3` (core's pin, `package_constraints.txt:64`; pulls text-unidecode 1.3): `slugify('Größe', separator='_')` = **`grosse`**; `'Ärger Öl Übel'` → `arger_ol_ubel`. Core's `slugify` is `unicode_slug.slugify(text, separator=separator)` with `import slugify as unicode_slug` (`homeassistant/util/__init__.py:13`, `:39-44`).
- **Read at HEAD:** `publisher/sweep.go:247-407`, `:454-507`, `:574-591`; `publisher/publisher.go:621-700`, `:1597-1620`; `peer.go:37-60`; go-mqtt `publish.go:20-31`, `adapter_tcp.go:1298-1319`; core `components/mqtt/discovery.py:620-805`, `entity.py:326-339` grep, `schemas.py:123-148`, `:218-219`, `util.py:353-365`, `sensor.py:90`, `binary_sensor.py:55,63`, `sensor/__init__.py` (158 lines); `discovery/core_values.go:100-185`, `inspect_core.go:160-182`; `topic/topic.go:13-18`, `:242-248`, `topic_test.go:12-16`; `Makefile:98-106`; `README.md:318-334`, `:356-370`; `cmd/hadoctor/main.go:20-40`, `:655-664`; `docs/open-items.md:1-34`; `CHANGELOG.md:186-200`, `:345-356`, `:617`; `phase-2-register.md:55-66`; the sample lines below.

## Special-weight items

### HQ-P3-test-04 — confirmed low; production half HELD

The guard gap (public half) is confirmed: `debug_bound_test.go:77` lists three files and only `Debug`/`Warn`. The production line it misses is peer-driven: the topics are the broker's retained replay, and the failure is the broker's choice (go-mqtt returns a `*ReasonError` per refused PUBACK, `ErrNotConnected` fast after a loss; the loop breaks only on `ctx`). Count per sweep ≤ distinct retained configs in the window (the ceiling accepted for HQ-P0-peer-20), 1 line per delivery, lines cut to 256 bytes: **low, not medium**. Same class as HQ-P2-bound-01 (low, held) → the production half, its evidence and fix are in the held appendix (`held/phase-3-verify-held.md`); **phase-3-A.md states it in the clear (`:53`, `:146-177`, `:406`) and must be redacted to a placeholder before the PR is pushed** (`cca3900` is local only).

### HQ-P3-disc-105 — confirmed low

Core at 2026.11.3: the device-document branch builds `discovered_components` (`discovery.py:652-700`), then loops (`:729`); for a component whose hash is in `discovery_pending_discovered` it queues that payload and **`return`s from the whole handler** (`:749-757`), so the remaining components of the message are never processed. The pending entry exists from `async_process_discovery_payload` (`:770-797`) until `send_discovery_done` (`entity.py:189`, `:838`, and the add paths `:339`, `:1056-1414`). The queued payload is replayed for that one hash only (`discovery_done`, `:777-786`). This module: `Publish` records the bytes after a successful write (`publisher.go:654-657` gate, `:709-713` record), so an identical retry is deduped; `Republish` bypasses the gate (`:1597-1620`). Scenario real: doc v2 published while any component of v1 is still pending → components after the pending one in dict order keep v1 until the next byte change, a birth replay or a core restart (which re-reads the retained v2 whole). Not run (no HA runtime). Low: needs a document change inside the add window; self-heals on birth replay/restart; no data loss. Shape → owner question 3.

### HQ-P3-test-03 — confirmed low (M1, M2 both survive, see Measured).

### HQ-P3-doc-51 — confirmed low (measured with core's pinned 9.1.3: `grosse`). Fix text: "`Slug` expands umlauts to ae/oe/ue/ss — the family's convention (openccu-loom's); Home Assistant's own `slugify` (python-slugify 9.1.3) folds them, 'Größe' → `grosse`". Same in `topic_test.go:12-15`.

## Every other low

| ID | Verdict | Evidence at HEAD |
| --- | --- | --- |
| test-01 | confirmed | `Makefile:103` `… ./... >/dev/null` |
| test-05 | confirmed (read, probe not re-run) | `fake_test.go:80-91` fan-out before return, "exactly as a broker does" |
| doc-50 | confirmed | `README.md:331` "Everything but the last sets exit 1" and table lacks 3 kinds; `main.go:36` "last two"; exit set `main.go:660-662` excludes `no-availability` too |
| doc-52 | **struck, duplicate of cite-100** | same table `README.md:360-369`; its extra scope (`CLAUDE.md:92-94`, `discovery/bundle.go:24-26`, both "only over device/origin … platform/unique_id") folds into cite-100's fix |
| doc-53 | confirmed | "six" at `CLAUDE.md:51,80,96`, `README.md:339,349`, `model/slot.go:73`, `validate_unchanged_test.go:20`, `docs/open-items.md:4,30`; `README.md:457`, `topic/topic.go:21` are ADR wording (keep) |
| doc-54 | confirmed, **survivor** (absorbs cite-104) | `open-items.md:3-4` v0.37.0/six; `:31` `nonEntityPlatforms` (0 hits in `discovery/*.go`), v0.3.0; `:33` 2026.10.0b2 |
| doc-60 | confirmed | `CHANGELOG.md:190-192` StopDrain is a "Behaviour" line without a migration sentence; ledger exists only in `phase-2-register.md:55-63`; `:345-352` `payload.For` without migration |
| cite-100 | confirmed, **survivor** (absorbs doc-52) | `schemas.py:123-130` availability tail; `discovery.py:302-306` `_generate_device_config`; `entity.py:326` `_async_add_discovered_entity`; `sensor/__init__.py` is 158 lines; `util.py:353-365` used at `sensor.py:90`, `binary_sensor.py:63` |
| cite-101 | confirmed (sample) | `inspect_test.go:74` "(2026.10.0b2)"; `:185` cites `mqtt/sensor.py:79` for a `door` binary sensor, core's line is `binary_sensor.py:55` |
| cite-102 | confirmed (sample) | `model/device.go:209-210` cites `schemas.py:141-148 at 2026.11.1`; at 2026.11.3 `:141` starts `remove_self_referencing_via_device` |
| cite-104 | **struck, duplicate of doc-54** | `open-items.md:31`, `:33`; its `README.md:361` part is cite-100's |

## Sampled notes (≥ 2 per unit, all hold)

- A test-06: `conformance_invariants_test.go:146-150` unconditional `t.Skip`, false reason (`command.go` exists). A api-07: `model/clone_test.go:14`, `helpers_test.go:239` "Static source". Both hold.
- D doc-56: `state.go:156-164` "zero value … QoS 1" vs `:386-389` status-object default QoS 0. D doc-57: `document.go:145` `[ParseConfigTopic]`, `bundle.go:134` `[TestNoComponentKeySerialisesAZeroValue]`. Both hold.
- C cite-103: `schemas.py:218` is the `support_url` validator, `:219` is `}`; `inspect.go:467` cites `:219`. C cite-107: `CHANGELOG.md:617` (0.38.0) `entity.py:1153-1187`, released history. Both hold.

## Duplicates

| Pair | Survivor |
| --- | --- |
| D sup-63 / A test-01 | **test-01** (measured; sup-63 inferred) |
| D doc-52 / C cite-100 | **cite-100** (doc-52's CLAUDE.md / bundle.go sentences join its fix) |
| D doc-54 / C cite-104 | **doc-54** (whole file; cite-104's corrections join it) |
| D doc-51 / C (noted "overlap with C") | doc-51 (C has no row) |

New IDs from this verify: none (HQ-P3-*-150+ unused); the only new evidence is the held part of test-04.

## Register

Group: **C** = coordinator (public API/doc of publisher/discovery/payload, discovery semantics, CHANGELOG, reference statements in CLAUDE.md), **I** = implementer (tests, docs, tools, Makefile, workflows), **O** = owner, **—** = no action.

| ID | Final | Verdict | Proposed fix (one line) | Group |
| --- | --- | --- | --- | --- |
| HQ-P3-test-01 | low | confirmed | `cover-check` keeps the test log and prints it on failure | I |
| HQ-P3-test-02 | note | sampled-not | gate on statement-weighted coverage (optional) | I |
| HQ-P3-test-03 | low | confirmed (M1, M2 measured) | refusing + accepting case per value rule; key→rule table + completeness test | I |
| HQ-P3-test-04 | low | confirmed; production half **held** | widen guard to all non-test files and all levels (public); limiter on `retract_failed` (held) | I (guard) / C (held fix) |
| HQ-P3-test-05 | low | confirmed | shared fan-out helper, no `$share/` replay, empty seed deletes, async switch; reword `fake_test.go:80` | I |
| HQ-P3-test-06 | note | confirmed (sample) | delete skipped test; micro-sign skip → `t.Fatal` | I |
| HQ-P3-api-07 | note | confirmed (sample) | reword two comments | I |
| HQ-P3-api-08 | note | not re-checked | import allow-list test; doc sentences | I |
| HQ-P3-api-09 | note | not re-checked | owner: keep `notes/` in the module zip? | O |
| HQ-P3-api-10 | note | not re-checked | input for phase-4 API pass | — |
| HQ-P3-test-11 | note | not re-checked | optional `* text=auto eol=lf` | I |
| HQ-P3-test-12 | note | not re-checked | upload fuzz crashers as CI artifact | I |
| HQ-P3-test-13 | note | not re-checked | none | — |
| HQ-P3-doc-50 | low | confirmed | README table + both texts name the advisory set; one `blockingKinds` map + doc/README test | I |
| HQ-P3-doc-51 | low | confirmed (measured `grosse`) | say ae/oe/ue is the family convention, HA writes `grosse` (doc + test comment) | I (text above) |
| HQ-P3-doc-52 | — | struck: dup of cite-100 | — | — |
| HQ-P3-doc-53 | low | confirmed | "the consumers" / "nine (2026-11-30)"; keep ADR wording | I (CLAUDE.md lines: C) |
| HQ-P3-doc-54 | low | confirmed, survivor (+cite-104) | refresh `docs/open-items.md` (v0.5.0, nine, 2026.11.3, drop `nonEntityPlatforms`, add hand tables, lift-wave section) | I |
| HQ-P3-doc-55 | note | not re-checked | reword four sentences | I |
| HQ-P3-doc-56 | note | confirmed (sample) | name the status-object QoS 0 exception in `StateConfig` docs | C |
| HQ-P3-doc-57 | note | confirmed (sample) | plain text / backticks for two dead links | I |
| HQ-P3-doc-58 | note | not re-checked | reword CLAUDE.md status/object_id/guard-set/pointer lines | C |
| HQ-P3-doc-59 | note | not re-checked | fix line refs in plan and decisions (notes) | I |
| HQ-P3-doc-60 | low | confirmed | four `Migration:` sentences in CHANGELOG; retro ledgers in phase-0/1 registers | C (CHANGELOG) / I (notes) |
| HQ-P3-doc-61 | note | not re-checked | date and attribute three CHANGELOG consumer statements | C |
| HQ-P3-sup-62 | note | confirmed by D's GET | owner: drop `softprops/action-gh-release@*` (exact PUT in D) | O |
| HQ-P3-sup-63 | — | struck: dup of test-01 | — | — |
| HQ-P3-sup-64 | note | not re-checked | CI calls make targets; pinned lint/vuln via `go run …@ver` | I |
| HQ-P3-sup-65 | note | not re-checked | comment `v*`; release checklist renames `[Unreleased]` | I |
| HQ-P3-cite-100 | low | confirmed, survivor (+doc-52) | rewrite README validation table at 2026.11.3 from `inspect.go:21-60`; CLAUDE.md:92-94 and `bundle.go:24-26` name the document-level classes | C |
| HQ-P3-cite-101 | low | confirmed (sample) | rename 29 cases with 2026.11.3 cites, "refused by the platform schema"; regenerate golden labels | I |
| HQ-P3-cite-102 | low | confirmed (sample) | re-cite eight comments per C's list (incl. exported `model/device.go:210`) | I |
| HQ-P3-cite-103 | note | confirmed (sample) | `:219` → `:218` (two places) | I |
| HQ-P3-cite-104 | — | struck: dup of doc-54 | — | — |
| HQ-P3-disc-105 | low | confirmed (core read; effect inferred) | document partial apply on `Publish`/`PublishBundle` with the core cite; birth replay cures it | C |
| HQ-P3-cite-106 | note | not re-checked | committed cite-check guard extracts `:NNN` follow-ons, wrapped ranges, fingerprints | C (which guard: Fable) |
| HQ-P3-cite-107 | note | confirmed (sample) | none; guard skips released sections | — |

**Counts (final):** high 0, medium 0, low 13 (one with a held half), note 21, struck as duplicate 3 — 37 rows. Held: 1 (`held/phase-3-verify-held.md`).

## Owner questions

1. **sup-62:** remove `softprops/action-gh-release@*` from the Actions allow-list (D's PUT) — yes/no.
2. **README validation table (cite-100):** rewrite by hand at 2026.11.3 from `inspect.go`'s header, or shrink it to a short summary that points at `inspect.go` (one source of truth, no second citation set to rot)?
3. **disc-105 shape:** doc note only (recommended); plus a `hadoctor` check for two different payloads on one device topic within N ms; or a publisher-side settle/re-publish (not observable from the broker — not recommended).
4. **api-09:** keep review `notes/` inside the published module (22 % of the zip, growing) or move them out?
5. **test-04 (held):** fix in the phase-3 fix wave with redaction of `phase-3-A.md` before push — confirm.
