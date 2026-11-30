# Phase 4, run 1 — unit P (peer side: phase-1 units C + M, with the delta)

Unit P, HEAD `31ff841` (branch `review/p4`), read by Opus on 2026-11-30.
Finding IDs `HQ-P4-<theme>-101 … 139`.

## What was read

- Publisher inbound, full non-comment code plus the doc blocks named
  below: `publisher/command.go` (2021 lines, ~900 code), `command_pool.go`
  (369), `set.go` (318), `instance.go` (468), `supervised.go` (75),
  `stats.go` (130), `stats_cpu_*.go` (32), `sweep.go` (596), `topic.go`
  (331), `birth.go` (436), `peer.go` (84), `publisher/gomqtt/gomqtt.go`
  (208); `publisher.go` only where these call into it
  (`checkGeneration`, `settleRetractionLocked`, `awaitRetractionLocked`,
  `stampLocked`, `Config.OnResync`).
- `topic/topic.go`, `topic/smarthome.go`; `model/description.go`
  (`Clone`), `model/slot.go` (diff); `payload/params.go`;
  `internal/dump/dump.go` (505); `cmd/hacheck/main.go` (385),
  `cmd/hadoctor/main.go` (734), `cmd/hadoctor/runtime.go` (306);
  `script/citecheck/main.go` (328, new in phase 3).
- Delta first: `git diff 34b5ee9..31ff841` on these paths (production:
  hadoctor `blockingKinds`, sweep `retract_failed` limiter, pin-note
  headers, `Slug` doc, citecheck), then `git diff f65d57d..31ff841`
  (56 files on this side).
- Core 2026.11.3 at `SCRATCH/core/homeassistant`:
  `components/mqtt/discovery.py:75-78, 90-139, 598-640, 834-855`,
  `util/__init__.py:39-44`, `package_constraints.txt:64`.
- Consumer call sites (evidence only): openccu-loom
  `internal/north/mqtt/discovery_runtime.go:59-65`,
  `command_subscriber.go:1243`; go-unifi2mqtt
  `internal/coordinator/command.go:264-269, 303-310`.

## What was measured

- `GOMAXPROCS=1 go test -p 1 -count=1` over `./publisher/... ./topic/
  ./model/ ./payload/ ./cmd/... ./internal/... ./script/...`: all ok at
  HEAD. This is the regression check below. No race run (the gate is
  the coordinator's).
- `go run ./script/citecheck -core SCRATCH/core` (compare mode, writes
  nothing): `198 citations at core 2026.11.3 match`.
- Probe in `SCRATCH/p4/P-probe/` (archive copy, `topic/zz_probe_test.go`):
  the layouts on addressless, `/`, `+` and `$` input. `Default` returns
  `""` for an addressless slot. `SmartHome.State`/`Command` still render
  one (`loom/status/1/values/LEVEL`). That is the known, documented
  leftover of HQ-P1-data-159 (`phase-1-fix-impl.md:241-242`), not new.
- Python 3 `re` on core's `TOPIC_MATCHER`: `match()` is not anchored at
  the end (`sensor/obj/config/x` → `('sensor', None, 'obj')`). Core
  subscribes only `<prefix>/<component>/+/config`,
  `…/+/+/config`, `device/+/config`, `device/+/+/config`
  (`discovery.py:834-855`), so such a topic never arrives.
  `ParseConfigTopic`/`dump.ParseTopic` agree with what core receives. No
  finding.

## Findings

| ID | Sev | Where | Claim | Evidence | Proposed fix | Red test / guard |
| --- | --- | --- | --- | --- | --- | --- |
| HQ-P4-doc-101 | low | `publisher/command.go:1042-1057` | The doc of `CommandRouter.Stop` still promises that an accepted command "does run to completion". It also says "No handler starts after Stop is entered" and does not name `StopDrain`. Since decision 74 (HQ-P2-bound-02), `Stop` discards what is still queued once the budget ends, and queued handlers do start during the drain. The phase-2 fix changed the code, `CommandConfig.StopDrain` (`:424-434`), `DefaultCommandStopDrain` (`:152-155`) and `CHANGELOG.md:195-198`, but not the doc of the method a consumer reads. HQ-P2-bound-02's fix is incomplete on the doc side. | Read: `Stop` calls `pool.closeWithin(r.cfg.StopDrain)` (`:1105`), and `commandPool.closeWithin` discards after the budget (`command_pool.go:300-326`). | Rewrite the paragraph: no *new* delivery is accepted after Stop is entered; queued commands run for at most `StopDrain`; the rest is discarded, counted into `Dropped` and logged as `publisher.command.stop_discarded`; Stop still waits for the handler that is running. | — (doc). |
| HQ-P4-data-102 | low | `publisher/set.go:111, :126, :172` | `SetValue.Bool`, `Number` and `Enum` put the whole peer text into their error with `%q`. A publisher on a command topic chooses that text, up to the transport's packet limit. The router's own lines cut peer text to 256 bytes (`peer.go:20-39`, HQ-P0/P1/P2 bound rows), but these errors go straight to the consumer. Measured call site: go-unifi2mqtt logs `err.Error()` as `reason` (`coordinator/command.go:305-307` → `:264-269`). | Read. A 1 MiB plain payload yields an error over 1 MiB. Not medium: the same consumer also logs the raw payload itself, which is a lift-wave item (decision 58). | Format `peerText(v.Text)` in the three errors. `ErrSetConversion` stays the sentinel. | A test that `Bool`/`Number`/`Enum` on a 1 MiB text return an error of at most `maxPeerLogBytes` + 64 bytes. Standing guard for the class: extend `TestPeerDrivenDiagnosticsSitUnderALimiter`'s AST walk (or a sibling) to flag a `fmt.Errorf` that formats a `SetValue.Text`/`Command.Payload` without `peerText`. |
| HQ-P4-conc-103 | note | `publisher/publisher.go:236-242`; `birth.go:271, :423, :435` | `Config.OnResync` runs on the birth dispatcher's goroutine, inside `runContained`. If it calls `Runtime.Close`, that call reaches `dispatcher.close` → `d.idle.Wait()`, which waits for the goroutine that is making the call: a self-deadlock. The `OnResync` doc does not say this. `CommandHandler` says the same thing about `Stop`/`WaitIdle` (`command.go:226-231`), and `Instance` avoids it with `go Shutdown()`. | Inferred from the code path; not run. No consumer does it today: loom's `OnResync` only logs (`discovery_runtime.go:59-65`). | One sentence on `OnResync`: never call `Close` from it; start a goroutine. | — (doc). |
| HQ-P4-tool-104 | note | `script/citecheck/main.go:56, :137` | citecheck only sees `.py` citations: both the regex and the core index stop at `.py`. `topic/topic.go:21` cites `package_constraints.txt:64` at 2026.11.3 (read: `python-slugify==9.1.3`, it holds). Neither `make cite-check` nor the fingerprint table can see that citation. `script/citecheck` also has no test, so its collector (follow-on ranges, `resolve` preference) is checked only by the 198-row table. | Read; `go test ./script/...` → `[no test files]`. | Accept `.txt`/`.json`/`.yaml` in the regex and in `indexCore`, or state the `.py`-only scope in the command doc. Add a small table test of `collect`/`resolve` over a synthetic core tree. | The table test: an export where a cited line changes construct → a reported row; a `.txt` citation → a row. |

## Regressions of earlier fixes: outcome

None found. Every fixed row on this side keeps its guard green at HEAD
(measured run above). Phase-1 C/M rows err-01, conc-02, bound-03, peer-04,
api-07, api-09, err-11, cmd-12, bound-13, data-159…171 and tool-150…157.
Phase-2 bound-01/02/04/05, peer-03/07, tool-50…56, bound-105.
Phase-3 test-04 (the sweep `retract_failed` limiter) and doc-50
(`blockingKinds`: the same six kinds as the replaced condition).

Re-read in code: the lock order lifeMu → mu → queue is held in `Start`
(hold under mu), `deliverLocked` (enqueue under mu), `Stop`/`WaitIdle`
(pool calls outside mu) and the Start-failure `discard` (outside mu).
`discard` keeps flush barriers, so a `WaitIdle` during a failed Start
returns. The sweep slot is a one-place channel, and `retracting` is
written only by the sweep under that slot. The birth dispatcher's Close
cancels and waits outside `r.mu`. `checkGeneration` compares and resets
under mu.

Fuzz: 14 targets on this side. Each drives the parser it names.
`FuzzFilterAgreesWithGoMQTT` is a differential against go-mqtt's
`protocol`. `FuzzTopLevelMemberMatchesAMapDecode` is a differential
against `encoding/json`. `FuzzParseTopic` is a Go-vs-Go differential
(`dump` vs `publisher`), not against core's regex; core's subscriptions
make that enough (measured above). `make fuzz-smoke` lists targets per
package with `go test -list`, so all 14 run.

## Summary

| Severity | Count |
| --- | --- |
| high | 0 |
| medium | 0 |
| low | 2 (doc-101, data-102) |
| note | 2 (conc-103, tool-104) |
| held | 0 |

Carried items: none by name. Regressions of earlier fixes: none (above).
HQ-P4-doc-101 names HQ-P2-bound-02 as incompletely carried into the
method doc.
