# Phase 1, unit D — held rows

Held (git-excluded) until the pull request that fixes them; the public
report `notes/review/2026-11-28/phase-1-D.md` lists them by ID only.
HEAD `ed20579`, probes as in the public report's header.

| ID | Severity | Status | One line |
| --- | --- | --- | --- |
| HQ-P1-bound-107 | medium | open | `ValidateBody` reports one issue per unknown key without a bound: one 8 MiB capture line yields 845 848 issues, an 85 MB error string and 183 MiB of allocation; `hacheck` keeps every finding of a capture until the end |

### HQ-P1-bound-107 — medium — unbounded issue amplification in `ValidateBody`

- **Where:** `discovery/validate.go:388-403` (`validateKeys`: one formatted
  issue per body key not in the schema), `:557-559`, `:568-575` (all kept,
  sorted, rendered by `ValidationError.Error`, `:40-54`). The untrusted
  path: `cmd/hacheck/main.go:132`, `:176` (`ValidateBody` on each captured
  body or bundle component), `:117` (`findings = append(…)` across the whole
  capture, reported at the end); `internal/dump/dump.go:39` (a capture line
  may be 8 MiB). Unit M owns `hacheck`; the amplification is this unit's.
- **Claim:** a capture is untrusted (decision 6). Whoever can publish under
  the discovery prefix — or hand an operator a capture file — controls the
  number of keys in a body, and each key costs a formatted issue of about
  100 bytes against about 10 bytes of input, plus the sort. One line
  multiplies roughly tenfold in retained strings and twentyfold in
  allocation, and `hacheck` retains the findings of every line, so a
  capture of a few hundred MiB exhausts a workstation running the tool.
  `FuzzValidateBody` checks panics and input mutation, not output size.
- **Measured:** sensor body, `unique_id` plus 845 847 short unknown keys,
  8 388 583 bytes: 845 848 issues, `err.Error()` 85 360 729 bytes,
  `TotalAlloc` +183 MiB, 2.1 s (`TestDProbeValidateBodyAmplification`).
  **Inferred:** the whole-capture retention in `hacheck` (read, not run).
- **Reference:** decision 6 (`decisions.md:70`), threat model surface
  "a capture fed to the tools".
- **Fix:** `ValidateBody` is frozen (`TestValidateIsUnchanged` compares its
  issues), so the bound goes where the untrusted input enters: `hacheck`
  caps the findings per body (e.g. the first 50 unknown keys and a count of
  the rest) and per run, streaming the report instead of collecting it; the
  future `InspectBody` (disc-109) is bounded by construction (keys counted,
  a fixed number named). Red test: a 8 MiB body through `hacheck`'s
  `check` returns at most the cap plus one summary finding and allocates
  under a fixed budget (`testing.AllocsPerRun` / `ReadMemStats` delta).
  **Standing guard:** a size property in `FuzzValidateBody`'s sibling for
  the tool path — output bytes ≤ k × input bytes + c.
