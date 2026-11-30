# Phase 2 — the dispositions

Branch `review/p2` from `e5826a8`; the pull request is squashed, its single
commits stay retrievable through the pull request's reference. Sources: the
unit reports `phase-2-X1.md`, `phase-2-X2.md`, `phase-2-X3.md`, the
verification `phase-2-verify.md` (31 rows; published with this pull request
together with the held unit files `phase-2-X1-held.md`, `phase-2-X2-held.md`,
`phase-2-X3-held.md`), the implementer reports `phase-2-fix-impl.md` and
`phase-2-fix-impl2.md` (per-row tests and red lines), and `decisions.md`
rows 74–76. Decision 76 puts every verified row into this pull request,
including the notes the verifier placed in phase 3; a consumer defect stays
a lift-wave item (decision 58).

Every fix below was shown red without it (by the writer of the test), unless
the row says otherwise. Commits named are on this branch.

| ID | Disposition | Commit | Test or guard |
| --- | --- | --- | --- |
| HQ-P2-bound-01 (low, held) | fixed: the router's and the maintenance handler's per-message debug lines sit under per-kind limiters as the warnings do (completes HQ-P1-bound-03) | `4d97490`, `af608cb` | `TestPeerDrivenDebugLinesAreLimited`; standing `go/ast` guard `TestPeerDrivenDiagnosticsSitUnderALimiter` (Debug and Warn, no allow-list left) |
| HQ-P2-bound-02 (low, held) | fixed (decision 74): `CommandConfig.StopDrain`, default 5 s, detached from the caller's context; the rest discarded and counted, `publisher.command.stop_discarded` | `d497f4d` | `TestStopDrainsOnABudget` (synctest) |
| HQ-P2-peer-03 (low, held) | fixed: the birth cooldown runs from the end of a replay | `d497f4d` | `TestBirthReplayRestsForTheCooldown` (red: busy 2m0s of 2m0s) |
| HQ-P2-bound-04 (low, held) | fixed: `ParseSet` finds `val` in one pass over the top level, no map | `d497f4d` | `TestParseSetDoesNotDecodeEveryKey` (red: 12.9 MB for a 649 kB object); `FuzzTopLevelMemberMatchesAMapDecode` (differential) |
| HQ-P2-bound-05 (low, held) | fixed: the supersede snapshot memo keeps a 64-bit hash per topic, at most 65 536, else the blind round | `efbaef5` | `TestTheSupersedeSnapshotMemoDoesNotKeepTheTopics`, `TestTheSupersedeSnapshotMemoIsBoundedInCount` |
| HQ-P2-doc-06 (low) | fixed: README ACL row names `Config.BirthTopic` | `8384f3b` | — (doc) |
| HQ-P2-peer-07 (note) | fixed: `Config.BirthPayload` trimmed; blank is the default | `d497f4d` | `TestBirthPayloadIsComparedTrimmed` |
| HQ-P2-cmd-08 (note) | accepted (decision 61): a peer can fill the worker its topic hashes to; documented on `CommandConfig.MaxQueued` | — | — |
| HQ-P2-tool-50 (medium) | fixed: `discovery.InspectDocument` (new) applies the document-level rules core applies to a raw device document, migration request first; `hacheck` runs it, a document-scope error is blocking | `8e8023e`, `85b2334` | `TestInspectDocumentRefusesWhatCoreRefusesWhole` (17 cases + control), `TestInspectDocumentSkipsAMigrationRequest`; `cmd/hacheck` `TestHacheckJudgesTheDocumentAsCoreDoes` (red on old code: every case exit 0) |
| HQ-P2-tool-51 (low, re-graded from medium) | fixed with tool-50: `hacheck` adds `Inspect`'s later per-entity refusals beside `ValidateBody`'s | `85b2334` | `TestHacheckJudgesTheDocumentAsCoreDoes` (entity cases) |
| HQ-P2-tool-52 (low) | fixed: `discovery.DocumentComponents` (new) builds each component as core does (shared options merged, then `~`); `DocumentComponent.Inherited`; both tools use it | `8e8023e`, `85b2334` | `TestDocumentComponentsInheritSharedOptions`; `cmd/hadoctor` `TestAnInheritedStateTopicIsJudged` |
| HQ-P2-tool-53 (low) | fixed: `hadoctor` judges what is retained at the capture's end; migration request is the advisory kind `migration-request`; form conflicts keyed by (platform, unique id) | `26b4c8e`, `f644896` | `TestTheCaptureIsReplayed`, `TestARetainedMigrationRequestIsNotAnEntity`, `TestAFormConflictNeedsTheSamePlatform`, `TestIsMigrationRequestFollowsCore` |
| HQ-P2-tool-54 (low) | fixed: `dump.Object` refuses what core's JSON parser refuses (invalid UTF-8, lone surrogate, nesting > 1 024, measured against orjson 3.13.0) | `1e8c3c5` | `TestObjectRefusesWhatHomeAssistantCannotParse`, `TestAConfigHomeAssistantCannotParseIsBlocking`, `TestAConfigHomeAssistantCannotParseIsMalformed` |
| HQ-P2-bound-55 (low, held) | fixed: a pre-scan bounds the decode work per config payload (1 MiB, 100 000 values); `ExpandBody` copies only the maps it rewrites | `1e8c3c5`, `8e8023e` | `TestObjectBoundsTheDecodeWork`, `TestOneConfigLineCostsABoundedMultipleOfItsBytes`, `TestExpandBodySharesWhatItDoesNotRewrite` |
| HQ-P2-bound-56 (low) | fixed: `hacheck` ≤ 200 findings per record, texts clipped to 512 bytes; `hadoctor` clips and names three topics per form | `bda7171` | `TestTheReportOfOneRecordIsBounded`, `TestADiagnosisIsBounded` |
| HQ-P2-disc-57 (low) | fixed: `Inspect`/`InspectBody` apply core's topic validators (`KindTopic`), qos, `cv.string` on lists, `expire_after`, text sizes, and the per-entity `device`/`origin` blocks | `8e8023e` | `TestInspectBodyAppliesCoreValueValidators` (17 cases + 4 accepted) |
| HQ-P2-data-58 (low) | fixed (decision 75): device identity is the registry's — identifiers or normalised connections intersect; a shared one across documents is `ErrDeviceCollision` | `a70c83b` | `TestDeviceIdentityIsHomeAssistantsRegistryRule` |
| HQ-P2-data-59 (low) | fixed: non-finite inside a composite is `null` in an interface slot, `ErrNonFiniteValue` in a typed one; status object refuses | `35da2c1` | `TestNonFiniteInsideACompositeValue` |
| HQ-P2-data-60 (note) | fixed (doc): `RenderRawValue` states core's 255-character state limit | `b0415e1` | — (doc) |
| HQ-P2-disc-61 (note) | fixed: a numeric `~` follows Python's repr for fractions; whole numbers stay integers (documented) | `b0415e1` | `TestNumericTopicBaseFollowsPython` |
| HQ-P2-disc-62 (note) | fixed: per-entity self `via_device` is a `KindViaDevice` warning | `8e8023e` | `TestInspectBodyAppliesCoreValueValidators` (via case) |
| HQ-P2-conc-100 (medium) | fixed: the sweep's claim re-check, stamp and in-flight mark are one step under the lock; a publish of a topic being retracted waits for it; `PublishBundle` holds its in-flight claim for the whole call | `ed7992c` | `TestTheSweepLeavesADocumentBeingPublishedAlone`, `TestADocumentPublishedBesideTheSweepsRetractionSurvives`, `TestADocumentPublishedAfterTheSweepsRetractionStaysDeclared` (deterministic hook) |
| HQ-P2-conc-101 (low) | fixed with conc-100: all retraction paths settle through `settleRetractionLocked` (forget only while the retraction is the latest write); the claim index counts holders | `ed7992c` | `TestAFailedPublishBesideASuccessfulOneKeepsTheClaims`, `TestARetractBesidePublishBundleKeepsTheNewDocumentsClaims`, `TestARetractSettlingAfterANewerPublishKeepsItDeclared` |
| HQ-P2-conc-102 (low) | fixed: `StatePublisher` reset epoch; a write in flight across `Reset` settles ungated (envelope and status object) | `b0415e1` | `TestAStateWriteAcrossAResetIsNotGated` |
| HQ-P2-api-103 (low) | fixed: `StatePublisher` follows a `Generational` transport as `Runtime` does | `b0415e1` | `TestStateForFollowsTheGeneration` |
| HQ-P2-conc-104 (low) | fixed (doc): `Close` and the rebuild recommendation state the retire order | `b0415e1` | — (doc; the transport keys by filter, nothing to guard in this module) |
| HQ-P2-bound-105 (low) | fixed: the snapshot slot is a one-place channel; a waiter that gives up leaves nothing parked | `1f391ca` | `TestACancelledSlotWaiterLeavesNoGoroutine` (red: 202 parked) |
| HQ-P2-test-106 (note) | fixed: the three negative assertions run in a synctest bubble; the birth test publishes births one at a time | `3ddf69a` | the three tests (bite proofs in `phase-2-fix-impl.md`) |
| HQ-P2-test-107 (note) | struck: inventory, no defect (every timing test deterministic; 1 000 runs, 0 failures) | — | — |
| HQ-P2-doc-108 (note) | fixed (doc): the rebuild recommendation says to cancel the old runtime's sweep | `b0415e1` | — (doc) |
| HQ-P2-data-150 (low, verifier) | fixed with data-58 (decision 75): the same device with identifiers reordered or MAC in another form passes | `a70c83b` | `TestDeviceIdentityIsHomeAssistantsRegistryRule` (`same` cases) |
| HQ-P2-disc-151 (low, coordinator) | fixed: `origin.support_url` accepts the `homeassistant` scheme (core `schemas.py:219`, `cv.configuration_url`); the phase-1 test that refused it was wrong | `8e8023e` | `TestContainRefusesDocumentsCoreDropsByValue` (`ok` case `support homeassistant`) |

Counts: medium 2 (tool-50, conc-100), low 22, note 8; 6 held, all fixed
here and published with this pull request; one struck (test-107).

## Break ledger

| Change | Kind | Migration |
| --- | --- | --- |
| `ErrDeviceCollision` identity (decision 75) | behaviour | a bridge that reports two devices under one placeholder MAC or one shared alternate identifier drops the shared value from one of them (`CHANGELOG.md`) |
| `Inspect`/`InspectBody` new refusals | behaviour | `Contain` withholds a component core refuses by value; nothing to change unless a component is now withheld, which the log names (`publisher.bundle.component_withheld`) |
| `CommandRouter.Stop` bounded by `StopDrain` | behaviour | a consumer that needs every accepted command run sets a larger or negative `StopDrain` |
| `ExpandBody` shares unrewritten subtrees | behaviour | a caller that mutates a nested value of the result copies it first |
| `StatePublisher` follows `Generational` | behaviour | none; a consumer calling `Reset` by hand may drop the call |

Additive: `InspectDocument`, `DocumentComponents`, `DocumentComponent`,
`KindTopic`, `CommandConfig.StopDrain`, `DefaultCommandStopDrain`.

## Owner calls

Decisions 74–76 (`decisions.md`). No further owner call is open for this
phase.

## Lift-wave items (decision 58)

- **Decision 75:** every bridge on `PublishBundle` sees `ErrDeviceCollision`
  at boot if two of its devices share an identifier or a connection;
  go-unifi2mqtt renders connections from a MAC — check no two devices share
  one. Nothing to change unless it fires.
- **Decision 74:** consumers whose shutdown relies on `Stop` running every
  queued command state `CommandConfig.StopDrain`.
- **HQ-P2-conc-104:** the four consumers that rebuild the `Runtime` per
  connection close the old one before the new one calls `WatchBirth`, if
  they adopt `WatchBirth`.
- **HQ-P2-api-103:** consumers with a `Generational` transport can drop the
  manual `StatePublisher.Reset` in their connect hook.

## Pre-merge read

An Opus read of the whole branch (read-only, probes on a copy against HEAD
and against `e5826a8`) found one medium, two lows and seven nits; all fixed
before the pull request:

| Finding | Fix | Guard |
| --- | --- | --- |
| M1 (medium): a retraction overtaken by a newer write of the same topic (the newer reaching the broker first, or failing) left a gated memo while the broker was empty, so the next identical publish was deduped — a regression of `ed7992c`'s stamp check | the stale retraction and a failed write open the topic's gate; memo and claims stay | `TestARetractionOvertakenByANewerPublishOpensTheGate`, `TestAFailedPublishBesideARetractionOpensTheGate` (red on the branch before the fix) |
| L1 (low): value validators refused what core's coercions accept — a connection of more than two elements, qos `"01"`/`"+1"`, `message_expiry_interval: true`, `expire_after: -0.5` — and missed vacuum's publish-validated `state_topic` | `Length(2)` as a minimum, `Coerce(int)` rules, `topicKindFor` with the vacuum exception | `TestCoreCoercionsAreNotRefused` |
| L2 (low): the status object pre-walked the value: refused a `json.Marshaler` rendering its own NaN and a finite value deeper than the cut-off, and walked every value on every publish | marshal first, `ErrNonFiniteValue` only on `json.UnsupportedValueError`; the depth cut-off stops the walk | `TestStatusObjectRefusesOnlyWhatJSONCannotSpell` |
| N1: `InspectDocument` refused `{"migr_discvry":true,"migrate_discovery":true}`, which core migrates | counting as core pops and re-sets | `TestCoreCoercionsAreNotRefused` |
| N2: components of one child shared one `child_device` map | copied per component; sharing below the rewritten maps documented | — |
| N3: `PublishStatus` stamped before its dedup check | stamp after the decision to send | — |
| N4: a transport panic in the sweep's retraction left the in-flight mark open | `sweepRetract` ends the mark in a defer, settles only after a return | — |
| N5: `InspectDocument` blamed a component for an inherited shared option its platform strips | the component's inherited keys are ignored | `TestCoreCoercionsAreNotRefused` |
| N6: CHANGELOG said an unknown key "at any level" is blocking | reworded (document, device, origin, child-device level) | — |
| N7: `hadoctor` judged the components of a document core refuses whole | reported as `malformed-config`, no entities | `TestARefusedDocumentHasNoEntities` |

The full gate also found nine lint findings (errcheck, exhaustive,
gocritic ×3, prealloc, thelper, tparallel, unused), fixed in the branch.
