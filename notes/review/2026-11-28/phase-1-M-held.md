# Phase 1 M — held rows

Unit M, HEAD `ed20579`. Public report: `notes/review/2026-11-28/phase-1-M.md`
lists these only as `(held)`. Probe copy:
`/tmp/claude-1000/-home-markus-Dokumente-GitHub/e6ee4aa4-9f29-423c-8c06-6be009386c41/scratchpad/p1/M-probe`
(`cmd/hadoctor/m_probe_test.go`, `TestMProbeQuadratic`), run with
`GOMAXPROCS=1 go test -p 1 -count=1 -run TestMProbe -v ./cmd/hadoctor/`.

## HQ-P1-tool-150 — high (by the unit's definition: exhaustion from untrusted input), held

**Where.** `cmd/hadoctor/main.go:166-182` (every bundle component becomes a
`declared` entity), `:201-210` (`read`: a component without its own
availability recomputes `availabilityTopics(frame)` — a fresh slice of the
frame's whole list — per component), `:238-261` (`diagnose`: one
`dead-availability` diagnosis with a formatted text per entity *per*
unpublished availability topic, all kept in one slice before the report),
`cmd/hadoctor/runtime.go:189-201` (`diagnoseCommandEchoes` walks the same
N×K pairs again).

**Claim.** One retained device document under the discovery prefix with N
components (each with one key beside `platform`, so not a tombstone) and a
frame-level `availability` list of K topics nobody publishes costs
`hadoctor` O(N·K) time and memory: N slices of K strings at load, N·K
diagnoses with an `fmt.Sprintf` text each, sorted and printed. The input
grows as N+K, the work as N·K. Whoever can retain a message under
`<prefix>/device/…/config` on the broker the operator captures from (R3/R4
of the threat model) chooses N and K; one line of the 8 MiB the reader
allows holds N≈K≈150 000.

**Measured** (`TestMProbeQuadratic`, GOMAXPROCS=1, this host):

| N = K | line | exit | time | allocated |
| --- | --- | --- | --- | --- |
| 250 | 13 KB | 1 | 0.16 s | 29 MB |
| 500 | 26 KB | 1 | 0.53 s | 118 MB |
| 1 000 | 53 KB | 1 | 2.38 s | 460 MB |
| 2 000 | 108 KB | 1 | 10.4 s | 1 852 MB |

Factor 4 per doubling, as O(N·K) predicts. **Inferred** by extrapolation:
an 8 MiB line (≈75× the last row in each dimension) needs ≈5 600× the
last row — hours of CPU and terabytes of allocation, i.e. the process is
killed by the OOM killer long before it reports. The threat model's
Surface 7 measurement ("memory does not grow with the capture") used key
counts, not this frame × component product, so it did not see it.

`hacheck` is not affected: it checks the frame's list once
(`cmd/hacheck/main.go:153`) and each component's own list only
(`runtime.go:38-43`), linear (measured, `cmd/hacheck/m_probe_test.go`).

**Reference.** Core merges the frame's shared options into each component
that does not set them itself (`components/mqtt/discovery.py:681-685`,
`_merge_common_device_options` `:415`, `SHARED_OPTIONS`
`schemas.py:75` at 2026.11.3), so the *semantics* — a component inherits
the frame's availability — are right; only the per-pair report is the
cost.

**Proposed fix.**
1. `read` keeps a pointer to one shared frame list (compute
   `availabilityTopics(frame)` once per document, `main.go:166`), so load is
   O(N+K).
2. `diagnose` checks each *distinct* availability topic once and reports it
   once, with the count (and, bounded, the first few labels) of the entities
   it gates: "availability topic %q carries nothing; gates N entities
   (a, b, c, …)". Same for `dead-state` keyed by topic. That changes the
   report shape for the common case (one bridge LWT gating 200 entities
   reads as one line instead of 200), which is also what an operator wants.
3. A hard bound on diagnoses kept (for example 10 000) with a final
   "… and N more" line, as the defence for any other fan-out not yet seen.

**Red test.** `TestAFrameAvailabilityFanOutIsLinear`: a document with
N=K=2 000 built in the test; assert the run returns within a budget the
linear version meets with margin (or, deterministic: assert the number of
diagnoses ≤ K + a small constant and the output lines ≤ K + kinds + 2).
Red today: 4 000 000 diagnoses.

**Standing guard for the class (fan-out in the tools).** A `FuzzHadoctor`
target over `cli` with a size-normalised property: output bytes ≤
c·input bytes + d (c small, for example 64), and a fuzz seed carrying the
frame × component shape; the same property added to a `FuzzHacheck`.
Plus `make fuzz-smoke` picks both up (it runs every package with a
target).

**Severity note for the verifier.** High by the unit's definition
(exhaustion from untrusted input). The blast radius is the operator's
machine running a diagnostic tool on a capture, not the runtime or Home
Assistant; a verifier may weigh that down to medium. Either way it stays
held until the fix pull request (it describes a crafted input).
