# Phase 1 — fix implementation: tools, dump, topic, model

Branch `p1-impl` from `0c18774`, local only (no push, no PR). Scope:
`cmd/hacheck`, `cmd/hadoctor`, `internal/dump`, `topic`, `model`. Nothing in
`publisher/`, `discovery/`, `payload/` or `CHANGELOG.md` was touched.

Acceptance (run, pinned, green on `f130dcf`):
`GOMAXPROCS=2 go vet ./cmd/... ./internal/... ./topic/... ./model/...` and
`GOMAXPROCS=2 go test -race -p 2 -count=1 ./cmd/... ./internal/... ./topic/... ./model/...`;
`gofumpt -l` clean. Read-only cross-check: `go test ./...` green
(discovery, publisher, catalog still pass with the model and topic changes).
Fuzz targets run locally 15–45 s each, no failure: `FuzzParseTopic`,
`FuzzObject`, `FuzzHacheck`, `FuzzHadoctor`, `FuzzJoin`, `FuzzSlug`,
`FuzzSlotKey` (all picked up by `make fuzz-smoke`).

"Red" below is the test observed failing on the pre-fix code (for a new
symbol: with a stub that compiles — `CoreReads` returning true, `SlugID`
returning `Slug`, the two bound constants declared).

## Commits

| Commit | Rows |
| --- | --- |
| `c25bad6` | tool-154 + tool-201, tool-153 (dump half), tool-157 (line half) |
| `6a52061` | tool-151, tool-152, tool-153 (tools), tool-155, tool-157 (retraction half) |
| `40674b3` | bound-156 incl. bound-107 |
| `1ca0993` | tool-150 (held) |
| `6945fd8` | data-158 (doc), data-159, bound-169, data-170, test-171 (Join) |
| `beca5f3` | Slug decision 69, test-171 (Slug) |
| `f130dcf` | data-160, api-162 (model side), api-168, doc-172 |

## Per row

### HQ-P1-tool-150 (held) — `1ca0993`
Tests: `cmd/hadoctor/bound_test.go` `TestAFrameAvailabilityFanOutIsLinear`,
`TestTheReportIsCapped`, `FuzzHadoctor` (output ≤ 64·input + 4096).
Red: `160000 diagnoses for 400 dead topics, want one per topic`; the cap
test printed all 10 007; `FuzzHadoctor/seed#1: 3870 input bytes gave 466827
output bytes (limit 251776)`. After: N=K=20 000 (1.4 MB) runs in 0.4 s.
Shape: a document's frame availability list is one shared `availList`;
every pass walks distinct lists; one diagnosis per distinct dead
availability or state topic, naming the count and the first three labels;
report capped at 10 000 lines then "… and N more"; labels clipped to 120
bytes; a form-conflict lists each topic once.
CHANGELOG: "hadoctor reports each dead availability or state topic once,
with the number of entities it gates and the first three of them, instead
of one line per entity; the report is capped at 10 000 diagnoses ('… and
N more'), the counts per kind and the exit code still cover all. Work and
output are now linear in the capture."

### HQ-P1-tool-151 — `6a52061`
Tests: `cmd/hacheck/wire_test.go` `TestAnAbbreviatedConfigIsExpandedFirst`,
`TestAnAbbreviatedDocumentIsExpandedFirst`; `cmd/hadoctor/wire_test.go`
`TestATopicBaseIsExpandedBeforeTopicsAreRead`.
Red: `sensor: unique_id is required` (exit 1); `a device bundle needs a
"components" object` (exit 1); hadoctor `[no-availability] tas/power`.
Both tools call `discovery.ExpandBody(body, form == bundle)` after
`dump.Object`, before any key is read.
CHANGELOG: "hacheck and hadoctor expand abbreviated keys and the `~` topic
base (discovery.ExpandBody) before reading a config, so a capture of
ESPHome or Tasmota configs is judged as Home Assistant reads it."

### HQ-P1-tool-152 — `6a52061`
Tests: `TestAChildDevicesComponentIsChecked` (hacheck),
`TestAChildDevicesComponentIsDeclared` (hadoctor).
Red: hacheck exit 0 "0 blocking"; hadoctor `found = []`.
Labels `<node>/<child>/<key>`, child = first identifier or its index.
CHANGELOG: "hacheck and hadoctor read the components of a device
document's `child_devices` as well, labelled `<node>/<child>/<key>`."

### HQ-P1-tool-153 — `c25bad6`, `6a52061`
Tests: `internal/dump/coreread_test.go` `TestCoreReadsFollowsTheTopicMatcher`,
`TestParseTopicAgreesWithThePublisher` + `FuzzParseTopic` (differential:
`dump.ParseTopic`+`CoreReads` vs `publisher.ParseConfigTopic`+`CoreReads`,
test-only import, no cycle); `TestAConfigHomeAssistantNeverReadsIsBlocking`
(hacheck), `TestAConfigHomeAssistantNeverReadsIsReported` (hadoctor).
Red: six topics `CoreReads = true, want false`; differential red at
`homeassistant/sensor//obj/config` and five more seeds; both tools exit 0.
`dump.Topic.CoreReads` uses `discovery.IsSupportedComponent` and
`discovery.IsCoreID`. `dump.ParseTopic` now refuses an empty id level as
the publisher's parser does (such a topic is skipped, no longer judged).
hadoctor gains the blocking kind `ignored-config` (ranked with
`malformed-config`).
CHANGELOG: "hacheck and hadoctor report a config on a topic Home Assistant
never reads — a platform it does not support for discovery, or a node or
object id outside `[a-zA-Z0-9_-]` — as one blocking finding ('Home
Assistant ignores this topic'; hadoctor kind `ignored-config`) instead of
validating its body."

### HQ-P1-tool-154 incl. tool-201 — `c25bad6`
Tests: `TestObjectRefusesWhatIsNotARetraction`; `FuzzObject` gains the
converse property (`Object` = nil, nil ⇒ `IsEmpty`); hacheck
`TestABlankConfigIsAFinding` (written after the dump fix, green on
arrival; the dump test carries the red).
Red: `"   ": Object = map[], <nil>, want an error` (also `"null"`,
`" null "`, `"\t"`).
CHANGELOG: "A config payload that is a blank string or the text `null`
inside a string is reported as not a JSON object; only an empty payload
counts as a retraction."

### HQ-P1-tool-155 — `6a52061`
Tests: `TestPositionalArgumentsAreRefused`, `TestHelpExitsZero` (both tools).
Red: `hacheck capture.ndjson` exit 0 "0 payload(s) checked"; hadoctor exit
0; `-h` exit 2.
CHANGELOG: "hacheck and hadoctor refuse a positional argument with exit 2
and a usage line (they read stdin only); `-h` exits 0."

### HQ-P1-bound-156 incl. bound-107 — `40674b3`
Tests: `cmd/hacheck/bound_test.go` `TestFindingsAreStreamed` (io.Pipe: the
first finding must arrive while stdin is open), `TestFindingsPerEntityAreCapped`,
`FuzzHacheck` (output ≤ 64·input + 4096).
Red: `no finding printed while the capture was still open`; `200 findings
printed, want at most 50`; `FuzzHacheck/seed#3: 13147 input bytes gave
1211638 output bytes (limit 845504)`.
`run`/`report` moved to `helpers_test.go` over the new `scan` + `reporter`.
CHANGELOG: "hacheck prints findings as each record is checked and keeps
only the counts, so its memory no longer grows with the capture; at most
50 findings per entity per record are printed, then '… and N more'; the
summary counts all. On an unreadable capture the findings before the bad
line are already printed; exit 2 as before."

### HQ-P1-tool-157 — `c25bad6`, `6a52061`
Tests: `TestReadNamesTheLineOfAnOverlongRecord`, `TestALaterRetractionClearsATopic`.
Red: `err = bufio.Scanner: token too long, want it to name line 2`;
`found = []`.
CHANGELOG: "hadoctor treats a topic retracted after its last value as
unpublished; an over-long capture line is reported with its line number."

### HQ-P1-data-158 (doc) — `6945fd8`
No test (documentation): `Layout`, `Default`, `SmartHome` state that they
are not injective and name the reserved leaves and the empty-segment rule.
No `Collides` (phase 3).
CHANGELOG: "topic: Layout, Default and SmartHome document that distinct
slots can render one topic, and which leaves are reserved."

### HQ-P1-data-159 — `6945fd8`
Test: `topic/bounds_test.go` `TestDefaultRendersNoTopicForASlotWithoutAnAddress`.
Red: `{Root:r} State(…) = "r"`, `Command = "r/set"`, `Availability =
"r/availability"` (and the root-less forms).
CHANGELOG: "topic.Default renders \"\" ('no topic') for a slot without an
address from State, Command and Availability, as Pulse already did.
Migration: a consumer that published an addressless slot under the root
gets \"\" now; give the slot an address."

### HQ-P1-bound-169 — `6945fd8`
Test: `TestJoinRendersNoTopicPastTheMQTTLimit`.
Red: `Join of a 75 002-byte topic = 75002 bytes`.
New `topic.MaxTopicLen = 65535`; `Join` and `SmartHome` return "" past it.
CHANGELOG: "topic.Join and SmartHome return \"\" for a topic longer than
65 535 bytes (new constant MaxTopicLen), which MQTT cannot carry."

### HQ-P1-data-170 — `6945fd8`
Test: `TestNewSmartHomeRefusesANameNoTopicCanCarry`.
Red: all seven names (`a\xff`, `a\x01`, `a b`, U+2028, U+FDD0, DEL, C1)
accepted, single- and multi-level.
CHANGELOG: "NewSmartHome and NewSmartHomeMultiLevel refuse a name with
invalid UTF-8, a control, a space, U+2028/U+2029 or a non-character
(ErrInvalidName) — every topic of such an instance was refused at publish.
Migration: an instance name with a space must be changed."

### HQ-P1-test-171 — `6945fd8`, `beca5f3`
`FuzzJoin` asserts one level per segment non-empty after `Safe` and the
length bound (bite proof: `/` removed from `unsafeRune` → `Join("$SYS",
"a/b", "c+#") = "_SYS/a/b/c__": 4 levels from 3 segments`, restored,
green). `FuzzSlug`: `^[a-z0-9_-]+$`, trimmed, idempotent; `SlugID` same
shape, agrees with `Slug` off the placeholder, idempotent.
CHANGELOG: none (tests).

### Slug, owner decision 69 — `beca5f3`
Tests: `topic/slug_test.go` `TestSlugIsUnchanged` (35-row golden: empty,
blank, Latin, umlauts, Cyrillic, CJK, Greek, mixed, punctuation, invalid
bytes, emoji), `TestSlugIDKeepsAnIdentityThatSlugFoldsToThePlaceholder`.
Red (stub): `SlugID("温度") = "x", want "x_3732e264"` ×5, "two non-Latin
names share an id". Golden green by construction (a pin, not a fix).
Note: the brief's predicate "Slug(s) would be x" would also hash the
literal `x`/`X`/`x!!`; implemented per M's spec instead — hashed only when
Slug kept nothing of a non-empty input (internal `slug` returns a
placeholder flag), so `SlugID("x") == "x"`.
CHANGELOG: "topic.SlugID: Slug for an identity — identical to Slug except
for a non-empty input Slug keeps nothing of (no Latin letter, digit or
hyphen), where it returns `x_` plus 8 hex digits of the input's SHA-256
instead of the shared `x`. Slug itself is unchanged and pinned byte for
byte. The hash is over raw bytes: NFC and NFD spellings differ."

### HQ-P1-data-160 — `f130dcf`
Tests: `model/identity_test.go` `TestSlotKeyIsInjective`, `FuzzSlotKey`.
Red: `["a.b"]`/`["a","b"]`, `["a|b"]`/`["a","b"]`, `a|b`+`c`/`a`+`b|c`, two
unknown buckets — same key; three fuzz seeds red.
`Key` quotes each segment, brackets scope and path, writes the bucket's
number; `Equal` compares fields; `String` stays `= Key` (the existing test
pins that), so its spelling changes. `topic_test.go` no longer pins the old
key spelling.
CHANGELOG: "model.Slot.Key (and String) quote every segment, so two
different coordinates never share a key; Equal compares the fields. The
spelling changed (`[\"s\"]|\"d\"|\"\"|1|[\"x\"]`); a consumer that
persisted or parsed keys must not — they are map keys, not a format."

### HQ-P1-api-162 (model side) — `f130dcf`
Tests: `TestAnIdentityWithoutAPrimaryIsNotValid` (incl. property `Valid ⇔
UID != ""` over a table), `TestZeroIdentifiersDoNotMakeIdentitiesEqual`;
`TestIdentityValidity` and `TestAnIdentifierWithNoValueNamesNothing`
updated (they pinned connection-only as valid).
Red: three identities `Valid with UID ""`; zero identifiers `Equal`.
CHANGELOG: "model.Identity.Valid holds only when the primary identifier has
a value (UID non-empty); a connection-only identity or one whose primary is
empty is no longer valid, so Render refuses it instead of rendering it
under the shared node id `x`. Migration: give every device a non-empty
first identifier. A zero identifier no longer makes two identities Equal."

### HQ-P1-api-168 — `f130dcf`
Test: `model/clone_test.go` `TestDescriptionCloneSharesNothingMutable`
(reflection walk over every pointer/map/slice, plus the two writes).
Red: Enabled, Precision, Min, Max, Step, Optimistic, Multiplier,
`Options.Labels[…].Lang` shared; `*clone.Min = 9` reached the original.
CHANGELOG: "Description.Clone copies the pointer fields and each option
label's translations; only Extra's values remain shared."

### HQ-P1-doc-172 — `f130dcf`
Tests: `TestResolvedReturnsACopy`, `TestLocalizedMatchesTagsEitherWay`.
Red: `editing Resolved's result edited the description`; `In("de")` on key
`DE` → Default (also `DE `, `De`, `de-AT`, `fr_CA`).
CHANGELOG: "Localized.In matches a key spelled in another case or with
spaces and falls back from a regional tag (`de-AT`) to its language;
Availability.Resolved returns a copy."

## Stops

None hit.

## Left for the coordinator

1. `discovery.ExpandBody` substitutes `~` only in the document's top-level
   `components`, not in `child_devices[*].components`; the tools now read
   child components (tool-152), so a child component with `~` is read
   unexpanded. Whether core substitutes there (it flattens both lists
   before building per-component configs, per `discovery/bundle.go`'s
   comment) is a Fable read in `discovery/`.
2. Behaviour changes with consumer reach (CHANGELOG migration notes above):
   `Identity.Valid` (api-162), `Slot.Key`/`String` spelling (data-160),
   `NewSmartHome` refusing spaces (data-170), `Default` addressless "".
3. `SmartHome.State`/`Command` still render an addressless slot (doc says
   so); only `Default` was changed, as the spec's fix names.
