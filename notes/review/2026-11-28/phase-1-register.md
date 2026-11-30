# Phase 1 — the dispositions

Branch `review/p1` from `ed20579`; the pull request is squashed, its single
commits stay retrievable through the pull request's reference. Sources: the
unit reports `phase-1-C.md`, `phase-1-S.md`, `phase-1-D.md`, `phase-1-M.md`,
the verification `phase-1-verify.md` (77 rows, published with this pull
request together with the held unit files), the implementer reports
`phase-1-fix-impl.md` and `phase-1-fix-impl2.md` (per-row tests and red
lines), and `decisions.md` rows 68–73. Decision 68 puts every confirmed row
into this pull request, including those the verifier placed in phase 2
(X2), phase 3 (cite) or the lift wave; a consumer defect stays a lift-wave
item (decision 58).

Every fix below was shown red without it (by the writer of the test), unless
the row says otherwise. Commits named are on this branch.

| ID | Disposition | Commit | Test or guard |
| --- | --- | --- | --- |
| HQ-P1-err-01 (low) | fixed: router `Stop`, rollback and snapshot teardown unsubscribe on `teardownContext` (caller's values, no cancellation, 5 s) | `0f18619`, `15fa6bf` | `publisher/command_start_test.go` |
| HQ-P1-conc-02 (low) | fixed: commands accepted while `Start` subscribes are held, run after success, dropped and counted on failure (`start_discarded`) | `0f18619` | `command_start_test.go` |
| HQ-P1-bound-03 (low, held) | fixed: the remaining warning branches bounded | `ec15f82` | `maintenance_bound_test.go` (incl. a standing `go/ast` guard) |
| HQ-P1-peer-04 (low) | fixed: snapshot windows subscribe `<prefix>/+/+/config` and `<prefix>/+/+/+/config`, not `<prefix>/#` | `15fa6bf` | `snapshot_test.go` |
| HQ-P1-test-05 (note) | fixed (fake): live publishes forwarded with RETAIN 0, replay to every matching subscription; the self-test part stays phase 3 | `fe4dff0` | `fake_self_test.go` |
| HQ-P1-peer-06 (low) | fixed: a config delivered twice in one window counted once | `15fa6bf` | `snapshot_test.go` |
| HQ-P1-api-07 (low) | fixed: no No Local on a `$share/` route (router and `gomqtt`) | `3568afc` | `TestRouterSubscribesASharedRouteWithoutNoLocal`, `TestSharedSubscriptionsCarryNoNoLocal` |
| HQ-P1-api-08 (low) | fixed (decision 72): `Config.BirthTopic`/`BirthPayload`, default `homeassistant/status` + `online` | `e3e5a4a` | `TestBirthTopicIsHomeAssistantsNotThePrefix` (red by compile for the new fields; the non-default-prefix case red on behaviour) |
| HQ-P1-api-09 (note) | fixed: `Close` final and unsubscribes; `WatchBirth` after it `ErrRuntimeClosed` | `e3e5a4a` | `TestCloseIsSafeTwiceAndWithoutAWatch`, `TestCloseTakesTheBirthSubscriptionDown` |
| HQ-P1-doc-10 (note) | fixed (doc): a handler never calls `Stop`/`WaitIdle` | `0f18619` | — |
| HQ-P1-err-11 (note) | fixed: a failed SUBSCRIBE is followed by an UNSUBSCRIBE (router, snapshot) | `0f18619`, `15fa6bf` | `command_start_test.go`, `snapshot_test.go` |
| HQ-P1-cmd-12 (note) | fixed: `SetValue.Number` decimal only | `e3e5a4a` | `TestNumberReadsDecimalsOnly` |
| HQ-P1-bound-13 (note) | fixed: the birth payload compared in place | `f38e862` | allocation test in the commit |
| HQ-P1-conc-50 (medium) | fixed: per-topic write stamps on `StatePublisher` and `Runtime`, replay settles only its own stamp | `f5a2f29`, `7ac2294` | `republish_race_test.go` (6 subtests red on old code) |
| HQ-P1-conc-51 (low) | fixed: memo writes carry the epoch they were decided in | `c2a1f3a` | `TestARetractionInFlightAcrossAResetIsSentAgain` |
| HQ-P1-conc-52 (low) | fixed: a successful publish clears the topic's supersede memo | `c2a1f3a` | `TestAComponentRepublishedBetweenTwoDocumentsIsRetractedAgain` |
| HQ-P1-err-50 (low) | fixed: kept topics replaced only after the document publish (union while in flight) | `c2a1f3a` | `TestAFailedDocumentKeepsWhatTheRetainedOneWithholds` |
| HQ-P1-disc-50 (low) | fixed: a retracted document releases its kept topics (`Retract`, empty `Publish`, sweep) | `c2a1f3a` | `TestRetractingADocumentReleasesWhatItKept` |
| HQ-P1-disc-51 (low) | fixed: `PublishBundle` refuses a node id core ignores (`ErrUnpublishable`) | `c2a1f3a` | `TestPublishBundleRefusesANodeIDHomeAssistantIgnores` |
| HQ-P1-data-50 (low) | fixed (decision 70): non-finite = `null` / `None` / `ErrNonFiniteValue` | `d07fe5f` | `TestNonFiniteIsNoValueEverywhere` |
| HQ-P1-peer-50 (low, held) | fixed: the supersede snapshot counts only retained configs | `137dee5` | `snapshot_test.go` |
| HQ-P1-conc-53 (note) | fixed (doc): `Runtime` states the one-writer-per-topic contract | `3f3ad75` | — |
| HQ-P1-err-51 (note) | fixed: `Runtime.Retract` skips an empty topic, as `Evict` | `c2a1f3a` | `TestRetractSkipsAnEmptyTopic` |
| HQ-P1-err-52 (note) | fixed: a failed snapshot stands for the connection, warned once | `cce176f` | `TestSupersedeSnapshotFailureIsRememberedForTheConnection` |
| HQ-P1-err-53 (note) | fixed with conc-50: `Republish` re-gates | `f5a2f29`, `7ac2294` | `republish_race_test.go` |
| HQ-P1-data-51 (note) | fixed: a typed nil status value is `ErrNilStatusValue` | `d07fe5f` | `TestATypedNilStatusValueIsRefused` |
| HQ-P1-bound-50 (note) | fixed: the in-flight claim dropped on success; `Claimed`'s bound stated | `25b75f8` | `memo_bound_test.go` |
| HQ-P1-api-50 (note) | decided (decision 71): `AvailabilityPublisher` removed; the remaining unused surface kept, each documented with its purpose (`Kept` doc added) | `42a9622`, `73a2265` | conformance fleet on a `StatePublisher` adapter |
| HQ-P1-api-51 (note) | consumer: lift-wave item (below) | — | — |
| HQ-P1-doc-50 (note) | fixed: the pulse-QoS warning names an inherited QoS | `a9b2403` | test in the commit |
| HQ-P1-doc-51 (note) | fell away with `AvailabilityPublisher` (decision 71) | `42a9622` | — |
| HQ-P1-cite-50 (note) | fixed: `entity.py:1355-1390` at 2026.11.3 | `3f3ad75` | phase-3 citation pass |
| HQ-P1-disc-100 (low, merged into tool-151) | fixed: `discovery.ExpandBody` | `0c18774`, `1008487` | `TestExpandBodyCoversEveryCatalogAbbreviation` |
| HQ-P1-disc-101 (medium) | fixed: `KindDocumentValue`; nil components encode `{}` | `4365563` | `discovery/document_value_test.go` (8 red) |
| HQ-P1-disc-102 (low) | fixed: `KindKeyGroup` (Exclusive/Inclusive), `KindKeyValue` (Allowed, `cv.icon`, `cv.url`) | `22e4c8a` | `TestInspectAppliesCoreConstraints` (16 of 17 probes red on old code); `TestInspectReadsEverySchemaKeyField` |
| HQ-P1-disc-103 (low) | fixed: an impossible state class is a kept warning, not strippable | `22e4c8a` | `TestStrippableMeansCoreDropsTheKey` (class guard); homeconnect tests updated |
| HQ-P1-disc-104 (low) | fixed: `device_class` (not humidifier) and `state_class` lowercased, numeric `unique_id` coerced, invalid state class an error | `22e4c8a` | `TestInspectAppliesCoreConstraints` |
| HQ-P1-disc-105 (low) | fixed: light defaults to `basic` (lowercased), infrared needs `schema`, unknown variant an error | `22e4c8a` | `TestInspectAppliesCoreConstraints` |
| HQ-P1-disc-106 (low) | fixed: children judged as encoded (`Bundle.encodedChildren`) | `bdffdf7` | `TestInspectJudgesChildDevicesAsEncoded` (3 red) |
| HQ-P1-bound-107 (low, held → released) | fixed with bound-156 | `40674b3` | see bound-156 |
| HQ-P1-data-108 (note) | fixed: body values quoted in messages | `22e4c8a` | `TestInspectMessagesQuoteBodyValues` |
| HQ-P1-disc-109 (low) | fixed: `discovery.InspectBody` (per-entity form, `unique_id` optional); `ValidateBody` frozen, doc says so; `hacheck` stays on `ValidateBody` (its blocking-unknown-key design, e.g. `object_id`) | `6653cc8` | `TestInspectBodyJudgesThePerEntityForm` |
| HQ-P1-test-110 (low) | fixed: golden verdict file | `e6c948c` | `TestValidateVerdictsAreGolden` (`-update-verdicts`) |
| HQ-P1-gen-111 (low) | fixed: `git ls-files` before the diff (Makefile and CI), `GOFUMPT` defaults to the pin, non-entity platforms derived from the catalog, `Component` key types against the catalog; the three hand tables stay, cited and re-read in phase 3 | `009bd06` | `TestComponentKeyTypesMatchTheCatalog` |
| HQ-P1-disc-112 (note) | fixed: `KindComponentID` warning | `d39eacb` | `TestInspectAppliesCoreConstraints` |
| HQ-P1-disc-113 (note) | fixed: duplicates judged in core's processing order | `bdffdf7` | `TestInspectJudgesChildDevicesAsEncoded` |
| HQ-P1-disc-114 (note) | fixed: a non-finite coerced bound is `KindNumberBounds` | `22e4c8a` | `TestInspectAppliesCoreConstraints` |
| HQ-P1-api-115 (low) | decided (decision 71): `catalog/` removed | `42a9622` | — |
| HQ-P1-data-116 (low) | fell away with `catalog/` | `42a9622` | — |
| HQ-P1-doc-117 (low) | fell away with `catalog/` | `42a9622` | — |
| HQ-P1-cite-118 (low) | fixed: the `discovery` citations re-read at 2026.11.3, the header no longer claims an exercise against 2026.11.3's `probatio` schemas | see the commit "discovery: cite core 2026.11.3"; substance notes: `entity_category: config` is now a schema refusal (message adjusted), `validate_device_discovery_components` documented, core's early return on a pending discovery hash (discovery.py:749-757) noted for phase 3 | phase-3 citation pass |
| HQ-P1-disc-119 (note) | fixed: `KindViaDevice`, `KindDefaultEntityID` warnings | `d39eacb` | `TestInspectAppliesCoreConstraints` |
| HQ-P1-tool-150 (medium, held) | fixed | `1ca0993` | `cmd/hadoctor/bound_test.go`, `FuzzHadoctor` |
| HQ-P1-tool-151 (medium) | fixed: the tools expand abbreviations and `~` | `0c18774`, `6a52061` | see `phase-1-fix-impl.md` |
| HQ-P1-tool-152 (low) | fixed | `6a52061` | see `phase-1-fix-impl.md` |
| HQ-P1-tool-153 (low) | fixed: shared `IsCoreID` predicate | `0c18774`, `c25bad6`, `6a52061` | see `phase-1-fix-impl.md` |
| HQ-P1-tool-154 (low, absorbs tool-201) | fixed | `c25bad6` | see `phase-1-fix-impl.md` |
| HQ-P1-tool-155 (low) | fixed | `6a52061` | see `phase-1-fix-impl.md` |
| HQ-P1-bound-156 (low, absorbs bound-107) | fixed: `hacheck` streams | `40674b3` | see `phase-1-fix-impl.md` |
| HQ-P1-tool-157 (note) | fixed | `c25bad6`, `6a52061` | see `phase-1-fix-impl.md` |
| HQ-P1-data-158 (low) | fixed (doc); cross-device half covered by the collision check (data-161) | `6945fd8`, `56f9cc9` | see data-161 |
| HQ-P1-data-159 (low) | fixed: no topic for an addressless slot | `6945fd8` | see `phase-1-fix-impl.md` |
| HQ-P1-data-160 (low) | fixed: `Slot.Key` injective | `f130dcf` | see `phase-1-fix-impl.md` |
| HQ-P1-data-161 (low) | fixed (decision 69): `ErrDeviceCollision` in `PublishBundle` (node id of another device, a unique id another device's document holds) | `56f9cc9` | `TestADocumentCollidingWithAnotherDeviceIsRefused` |
| HQ-P1-api-162 (low) | fixed: `Identity.Valid` needs a primary (model); `Render` lists no zero identifier | `f130dcf`, `56f9cc9` | `TestAnIdentityWithoutAPrimaryIsNotValid`, `TestRenderListsNoZeroIdentifier` |
| HQ-P1-api-163 (low) | fixed: nil embedded pointer, self embedding | `ca4e6fe` | `TestHarvestShapes` (panic on old code) |
| HQ-P1-api-164 (low) | fixed: names resolved as Go's promotion | `ca4e6fe` | `TestHarvestShapes` |
| HQ-P1-api-165 (note) | fixed: an undeclared kind matches nothing; `payload.Check` | `ca4e6fe` | `TestUndeclaredKindMatchesNoField`, `TestCheckReportsTagMistakes` |
| HQ-P1-data-166 (low) | fixed: params finite and decimal | `ca4e6fe` | `TestParamFloat64RefusesNonDecimal`, `FuzzParams` |
| HQ-P1-data-167 (low) | fixed: `ParamString` without exponent | `ca4e6fe` | `TestParamStringFormatsNumbersWithoutExponent` |
| HQ-P1-api-168 (low) | fixed: `Clone` copies every pointer | `f130dcf` | `model/clone_test.go` |
| HQ-P1-bound-169 (note) | fixed: `MaxTopicLen` | `6945fd8` | see `phase-1-fix-impl.md` |
| HQ-P1-data-170 (note) | fixed: `NewSmartHome` refuses names no topic carries | `6945fd8` | see `phase-1-fix-impl.md` |
| HQ-P1-test-171 (low) | fixed: `Join` and `Slug` pinned | `6945fd8`, `beca5f3` | golden table |
| HQ-P1-doc-172 (note) | fixed | `f130dcf` | — |
| HQ-P1-conc-200 (low, new) | fixed with conc-50 | `f5a2f29`, `7ac2294` | `republish_race_test.go` |
| HQ-P1-tool-201 (low, new) | fixed with tool-154 | `c25bad6` | — |

Held after this pull request: none. The three held rows (tool-150, bound-03,
peer-50) are fixed, bound-107 was released by the verifier; their held
unit files are published with this pull request.

## Break ledger (retro, phase 3)

Written in phase 3 (HQ-P3-doc-60) from this register's rows and the
`[Unreleased]` entries of `CHANGELOG.md`; the migration column quotes or
condenses the CHANGELOG entry, and says so where it has none.

| Change | Row | Kind | Migration |
| --- | --- | --- | --- |
| `publisher.AvailabilityPublisher`, `NewAvailability`, `AvailabilityConfig`, `ErrNoAvailabilityLayout`, `ErrStatusItemAvailability` removed | HQ-P1-api-50 (decision 71) | removal | device availability through a second `StatePublisher`; `DeviceSlot`, `ParentSlot`, `SelfAvailabilityPayload` stay (CHANGELOG) |
| the `catalog` package removed | HQ-P1-api-115 (decision 71) | removal | implement `model.Enricher` / `model.EntitySource` in the consumer (CHANGELOG) |
| `model.Identity.Valid` needs a non-empty primary identifier | HQ-P1-api-162 | behaviour | give every device a non-empty first identifier (CHANGELOG) |
| `model.Slot.Key` / `String` quote every segment | HQ-P1-data-160 | behaviour | do not persist or parse keys — they are map keys, not a format (CHANGELOG) |
| `topic.Default` renders `""` for a slot without an address | HQ-P1-data-159 | behaviour | give the slot an address (CHANGELOG) |
| `NewSmartHome` / `NewSmartHomeMultiLevel` refuse names no topic carries (`ErrInvalidName`) | HQ-P1-data-170 | behaviour | an instance name with a space must be changed (CHANGELOG) |
| `WatchBirth` listens on `Config.BirthTopic` (default `homeassistant/status`) | HQ-P1-api-08 (decision 72) | behaviour | pass an operator-configured birth topic as `Config.BirthTopic` (CHANGELOG) |
| `Runtime.Close` is final; `WatchBirth` after it is `ErrRuntimeClosed` | HQ-P1-api-09 | behaviour | none in CHANGELOG; a runtime is not watched again after `Close` |
| `ErrDeviceCollision` in `PublishBundle` | HQ-P1-data-161 (decision 69) | behaviour | the migration is stated with its phase-2 refinement (decision 75, CHANGELOG) |
| `PublishBundle` refuses a node id core ignores (`ErrUnpublishable`) | HQ-P1-disc-51 | behaviour | none in CHANGELOG; such a document was never read by core |
| non-finite floats are no value (`null`, `None`, `ErrNonFiniteValue`); a typed nil status value is `ErrNilStatusValue` | HQ-P1-data-50, -51 | behaviour | none in CHANGELOG |
| `SetValue.Number` reads decimals only | HQ-P1-cmd-12 | behaviour | none in CHANGELOG |
| `payload.For` / `ForWith` resolve names as Go's promotion | HQ-P1-api-163, -164 | behaviour | none in CHANGELOG until phase 3 (HQ-P3-doc-60 adds it): a struct relying on the later field winning, or on two same-depth names, renames one |
| `Inspect` judges more (`KindDocumentValue`, `KindKeyGroup`, `KindKeyValue`, lowercased classes, light/infrared variants, children as encoded); a nil components map encodes `{}` | HQ-P1-disc-101 – -106 | behaviour | `Contain` withholds what core refuses; nothing to change unless a component is withheld, which the log names |

Additive: `discovery.InspectBody`, `discovery.ExpandBody`,
`Config.BirthTopic`, `Config.BirthPayload`, `ErrRuntimeClosed`,
`payload.Check`, `topic.MaxTopicLen`, the new finding kinds.

## Owner calls

Decisions 68–73 (`decisions.md`). No further owner call is open for this
phase.

## Lift-wave items (decision 58)

- **HQ-P1-api-51:** go-homeconnect2mqtt and openccu-loom hand-write what
  `publisher.QoSFromWire` does; switch to it.
- **Decision 71:** go-unifi2mqtt `internal/coordinator/plane.go:43-50` and
  openccu-loom's tests (`internal/north/mqtt/availability_runtime_test.go`,
  `state_runtime_command_guard_test.go`) name `AvailabilityConfig` /
  `ErrStatusItemAvailability` in comments only; reword.
- **Decision 72:** go-mtec2mqtt, go-keba2mqtt and go-homeconnect2mqtt pass a
  configurable HASS base to `BirthTopic`; pass the operator's birth topic
  as `Config.BirthTopic` instead (default `homeassistant/status`).
- **HQ-P1-api-162:** `Identity.Valid` needs a primary identifier: go-unifi2mqtt
  `hamqtt.go:565-588` (a connections-only device) must give it one.
- **HQ-P1-data-161:** `ErrDeviceCollision` — every bridge on `PublishBundle`
  should see it at boot if two of its devices collide; nothing to change
  unless it fires.
- Phase 0's zendure item stands (rebuild a retraction topic with
  `ConfigTopic.Topic`).

## Pre-merge read

An Opus read of the whole branch (read-only, targeted tests on a copy)
found two mediums, three lows and a nit; all fixed before the pull request:

| Finding | Fix | Guard |
| --- | --- | --- |
| M1 (medium): `ErrDeviceCollision`'s check and record were separate steps, so two concurrent colliding `PublishBundle` calls both passed (reproduced 12/200) | claims reserved under `mu` in a global unique-id index before the publish, settled on success, released on failure | `TestConcurrentCollidingDocumentsCannotBothPass` (200 rounds, `-race`) |
| M2 (medium): the supersede step of `PublishComponent` retracted a document without releasing its owners and kept topics | `supersede` releases both | `TestASupersededDocumentReleasesItsClaims` |
| L1 (low): `nonFinite` missed named float types and pointers | reflect on the float kind | `TestNonFiniteOfANamedOrPointedFloat` |
| L2 (low): a `Close` during `WatchBirth`'s subscribe left the subscription | `WatchBirth` re-checks `closed` after subscribing and takes it down | — (narrow window; reasoning) |
| L3 (low): an entity moving between devices is refused by publish order | documented on `ErrDeviceCollision` and in `CHANGELOG.md` | — |
| nit: `coreString` printed a large integral `unique_id` with an exponent | plain digits up to 1e21 | — |

The full gate also found twelve lint findings (exhaustive switches, gocritic,
prealloc, one unused parameter, one intended unused test field), fixed in the
same commit.
