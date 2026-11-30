# Phase 2, unit X3 — held rows

Reviewer X3 (Opus), 2026-11-30, HEAD `e5826a8`.

No held rows. Unit X3's findings (HQ-P2-conc-100 … HQ-P2-doc-108) are
races and life-cycle defects of the consumer's own call sequences; none is
reachable by a hostile broker publisher or capture alone (the sweep race
conc-100 needs the consumer's own `PublishBundle` to land inside the
retraction phase; a planted retained config only makes a topic a sweep
candidate, which is the designed, Owns-scoped behaviour). They stay in the
public report in full.
