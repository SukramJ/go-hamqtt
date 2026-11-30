# Phase 1 — unit M: model, topic layouts, payload, tools

| | |
| --- | --- |
| Unit | M (`README.md` "Phase 1 units"): `model/`, `topic/`, `payload/`, `cmd/hacheck`, `cmd/hadoctor`, `internal/dump` |
| HEAD | `ed20579` (branch `review/p1`, = `origin/main` after phase 0, #64) |
| Read whole (production) | `model/description.go` 416, `device.go` 353, `entity.go` 239, `slot.go` 231, `state.go` 94; `topic/topic.go` 262, `smarthome.go` 288, `pulse.go` 177; `payload/payload.go` 300, `params.go` 173; `cmd/hacheck/main.go` 240, `runtime.go` 192; `cmd/hadoctor/main.go` 386, `runtime.go` 290; `internal/dump/dump.go` 219 — 3 860 lines |
| Read (tests, for what they pin) | `model/model_test.go` 296, `helpers_test.go` 366; `topic/topic_test.go` 224, `safe_test.go` 116, `smarthome_test.go` 260, `pulse_test.go` 126; `payload/payload_test.go` 271, `params_test.go` 277; `cmd/hacheck/*_test.go` 581; `cmd/hadoctor/*_test.go` 594; `internal/dump/*_test.go` 351 (test names all, bodies where a finding touches them) |
| Read for context | `CLAUDE.md`; this directory's `README.md`, `decisions.md` (6, 56–67), `phase-0-slug-measure.md`, `threat-model.md` (Surfaces 6, 7; data-20/-21, tool-20), `phase-0-register.md`, `phase-0-verify.md`; `discovery/naming.go`, `discovery/render.go:242-272`, `:510-541`; `publisher/topic.go:60-95`; `catalog/catalog.go:405-425` |
| References | Home Assistant core 2026.11.3 (`…/scratchpad/core/homeassistant`, decision 59): `components/mqtt/discovery.py`, `abbreviations.py`, `const.py`, `schemas.py`; go-mqtt v1.9.0 `protocol/topic.go:129-152` (`ValidateTopicName`); consumers as `git archive origin/main` exports in `…/scratchpad/consumers/` (decision 58, evidence only) |
| Probes | Copy `…/scratchpad/p1/M-probe` (`git archive HEAD`); files `topic/m_probe_test.go`, `payload/m_probe_test.go`, `cmd/hacheck/m_probe_test.go`, `cmd/hacheck/m_probe3_test.go`, `cmd/hadoctor/m_probe_test.go`. Run: `GOMAXPROCS=1 go test -p 1 -count=1 -run TestMProbe -v ./topic/ ./payload/ ./cmd/hacheck/ ./cmd/hadoctor/`. One probe (recursive embedded type) ran separately with `timeout 120` and was removed afterwards |

`…/scratchpad` = `/tmp/claude-1000/-home-markus-Dokumente-GitHub/e6ee4aa4-9f29-423c-8c06-6be009386c41/scratchpad`.
Every claim is labelled **measured** (a probe at this HEAD printed it) or
**inferred** (read from the code or the reference). Trust (decision 6):
the caller and its configuration are trusted; device-sourced strings and a
capture fed to the tools are not.

## Summary

| ID | Severity | Status | One line |
| --- | --- | --- | --- |
| HQ-P1-tool-150 (held) | high | open | (held) |
| HQ-P1-tool-151 | medium | open | Both tools ignore core's key abbreviations and the `~` topic base: an abbreviated config is reported blocking / dead, exit 1 |
| HQ-P1-tool-152 | low | open | Components under a document's `child_devices` are read by neither tool |
| HQ-P1-tool-153 | low | open | The tools validate configs on topics core never reads (`TOPIC_MATCHER` id class); `CoreReads` exists but is not used |
| HQ-P1-tool-154 | low | open | A blank-string config payload is counted as a retraction; core refuses it as unparsable |
| HQ-P1-tool-155 | low | open | Positional arguments are ignored: `hacheck capture.ndjson` reads stdin and exits 0 on "0 payload(s) checked"; `-h` exits 2 |
| HQ-P1-bound-156 | low | open | `hacheck` keeps every finding until the end: ≈9× the input on the heap, linear in the capture |
| HQ-P1-tool-157 | note | open | `hadoctor` never forgets a topic a later retraction cleared; an over-long line ends the run without a line number |
| HQ-P1-data-158 | low | open | `Default` and `SmartHome` are not injective: reserved leaves and dropped empty segments let distinct slots share a topic (incl. `Command(p)` = `State(p+"set")`) |
| HQ-P1-data-159 | low | open | Layouts render an unaddressable slot: zero slot → `<root>`, `<root>/set`, `<root>/availability`; `Default{}` → `""` |
| HQ-P1-data-160 | low | open | `Slot.Key`/`Equal` are not injective (`"a.b"` = `["a","b"]`, `|` in a segment) though the doc promises "unique" |
| HQ-P1-data-161 | low | open | `UniqueID`/`ObjectID` join slugged parts with `_`, so (`a_b`,`c`) and (`a`,`b_c`) collide across devices, independent of `Slug`'s fallback |
| HQ-P1-api-162 | low | open | `Identity.Valid` is true while `UID` is `""` (zero primary with alternates or connections only) → node id `x`; zero identifiers compare `Equal` |
| HQ-P1-api-163 | low | open | `payload.For` panics on a nil embedded pointer (doc promises a partial device is harmless) and does not return on a self-embedding type |
| HQ-P1-api-164 | low | open | Embedded fields win over outer fields of the same name when declared later, against Go's promotion rule |
| HQ-P1-api-165 | note | open | Tag typos and tags on unexported fields are ignored silently; `Kind(0)` matches a field tagged `unknown` |
| HQ-P1-data-166 | low | open | `ParamFloat64` accepts `"NaN"`, `"Inf"`, `"-infinity"`, hex floats from the command payload |
| HQ-P1-data-167 | low | open | `ParamString` formats a JSON number with `%v`: `1000000` → `"1e+06"` |
| HQ-P1-api-168 | low | open | `Description.Clone` shares the pointer fields and `Options.Labels[…].Lang`; its test claims isolation |
| HQ-P1-bound-169 | note | open | `Safe` triples an invalid byte and bounds nothing: `Join` can exceed 65 535 bytes (go-mqtt then refuses the publish) |
| HQ-P1-data-170 | note | open | `NewSmartHome` accepts invalid UTF-8, controls and spaces in the name; every topic is then refused by go-mqtt |
| HQ-P1-test-171 | low | open | `FuzzJoin` does not assert the level count or length; no property target for `Slug` or for layout collisions |
| HQ-P1-doc-172 | note | open | `Localized.In` normalises the query, not the keys (`"DE"` key unreachable); `Availability.Resolved` returns the caller's slice |

Counts: high 1 (held), medium 1, low 16, note 5 — 23 rows.

Phase-0 rows re-read in this unit: HQ-P0-data-20 (`Safe`, `Join`'s `$`
rule) — fix holds (measured: control, invalid-UTF-8 and `$` cases of the
probe; `FuzzJoin` green); gaps beside it are -bound-169 and -test-171.
HQ-P0-tool-20 (`Printable`) — holds; every report line and the reader's
error go through it (`hacheck/main.go:218`, `hadoctor/main.go:315`,
`dump.go:53`). HQ-P0-tool-03 — holds. HQ-P0-data-21 — doc fixed; the
decision is the last section. HQ-P0-disc-20 — fixed in `publisher`, but
the tools' parser does not use it: -tool-153.

## Findings

### HQ-P1-tool-151 — medium

**Where.** `cmd/hacheck/main.go:137` (`body["components"]`), `:163`
(`comp["platform"]`), `:132` (`ValidateBody` on the raw body);
`cmd/hacheck/runtime.go:147-191`; `cmd/hadoctor/main.go:167`, `:201-229`,
`runtime.go:76-119`.

**Claim.** Core expands abbreviated keys before it reads a config —
document level, `availability` entries, `origin`, `device`, every
component (`components/mqtt/discovery.py:208-263`, called at `:363` for a
device document and `:721` for a per-entity config) — and substitutes the
`~` topic base in every `*topic` key (`:267-290`, called at `:735-736`;
`TOPIC_BASE = "~"` `:90`). Neither tool does either. ESPHome and Tasmota
publish abbreviated keys and `~`; a capture of a shared broker carries
them.

**Measured** (`cmd/hacheck/m_probe_test.go`, `cmd/hadoctor/m_probe_test.go`):
- `hacheck`, per-entity config with `stat_t`, `avty_t`, `uniq_id`, `dev`:
  `sensor: unique_id is required`, blocking, exit 1.
- `hacheck`, device document with `dev`, `o`, `cmps` and a component with
  `p`: `a device bundle needs a "components" object`, blocking, exit 1.
- `hadoctor`, the ESPHome config: `no-availability` (it has `avty_t`).
- `hadoctor`, a Tasmota-style config with `"~":"tas/"`,
  `state_topic:"~stat/POWER"`: `dead-availability` and `dead-state` on the
  literal `~…` strings, exit 1, while both expanded topics were in the
  capture.

**Inferred.** `discovery.ValidateBody` does not expand either (no
abbreviation table in the module, `git grep -i abbrev`); that half is unit
D's to judge (`Inspect`/`Contain` read retained bodies from any
publisher). The tools are documented as reading "retained Home Assistant
discovery payloads" (`hacheck/main.go:4-5`), not only this module's.

**Fix.** One `dump.Normalize(body, component bool)` that applies core's
three tables (read from the pinned core, or go-ha-catalog if it carries
them — a Fable read decides the source) and the `~` substitution, called
by both tools before any key is read; a core-citation comment per step.
**Red test:** the two `hacheck` captures above exit 0 with no finding;
the Tasmota capture gives `hadoctor` exit 0. **Standing guard:** a table
test that every key of core's `ABBREVIATIONS`, `DEVICE_ABBREVIATIONS` and
`ORIGIN_ABBREVIATIONS` maps (generated or checked against the source, so a
new core abbreviation turns it red).

### HQ-P1-tool-152 — low

**Where.** `cmd/hacheck/main.go:136-180`, `cmd/hadoctor/main.go:166-183`.

**Claim.** Core 2026.11 reads `child_devices[*].components` as entities of
the document (`discovery.py:642-650`); both tools read only `components`.
**Measured:** a document whose only invalid component sits under
`child_devices` (`device_class: "nonsense"`, unknown key) → `hacheck`
"1 payload(s) checked, 0 blocking", exit 0. **Inferred:** `hadoctor` does
not declare those entities, so their dead state or availability topics
and their unique ids (form conflicts) are invisible.

**Fix.** Iterate both lists, labelling child components
`<node>/<child>/<key>`. **Red test:** the probe capture → one blocking
finding. **Guard:** the same capture in `hadoctor`'s tests with a dead
state topic.

### HQ-P1-tool-153 — low

**Where.** `internal/dump/dump.go:192-219`; callers `hacheck/main.go:93`,
`hadoctor/main.go:147`.

**Claim.** Core matches the trimmed topic against
`(?P<component>\w+)/(?:(?P<node_id>[a-zA-Z0-9_-]+)/)?(?P<object_id>[a-zA-Z0-9_-]+)/config`
(`discovery.py:75-78`) and ignores, with a warning, a config whose ids
fall outside it (`:604-615`). Phase 0 added that test as
`publisher.ConfigTopic.CoreReads` (`publisher/topic.go:68-95`);
`dump.ParseTopic` accepts any id. **Measured:** a config on
`homeassistant/sensor/aa:bb.cc/temp/config` (a MAC- or dotted-serial node
id) → "0 blocking", exit 0 — for an entity core never creates.

**Fix.** `dump.Topic` gets the same check (shared helper, or `dump` calls
an exported predicate in `discovery`); an id outside the class is a
blocking finding "Home Assistant ignores this topic". **Red test:** the
probe capture → exit 1. **Guard:** a differential test of the two parsers
(`dump.ParseTopic` and `publisher.ParseConfigTopic`) over the fuzz corpus:
same form, same ids, same `CoreReads`.

### HQ-P1-tool-154 — low

**Where.** `internal/dump/dump.go:115-135` (`Object`: a JSON string whose
content is blank → `nil, nil`), `:138-151` (`IsEmpty`: the same string is
not empty).

**Claim.** An MQTT retraction is a zero-length payload. Core treats only
that as one (`discovery.py:344`, `:711` `if payload else {}`) and logs
"Unable to parse JSON" for a payload of spaces (`:353-360`, `:710-718`).
`Object` maps a blank string to "retraction". **Measured:**
`"payload":"  "` on a config topic → counted as checked, no finding,
exit 0. The two helpers also disagree on it (`hadoctor` marks the topic
published, `hacheck` treats it as empty).

**Fix.** `Object` returns `nil` only for what `IsEmpty` calls empty and
an error for a blank non-empty string (→ the `malformed-config` path of
HQ-P0-tool-03). **Red test:** the probe line → one blocking finding.
**Guard:** a property in `FuzzObject`: `Object(x) == (nil, nil)` iff
`IsEmpty(x)`.

### HQ-P1-tool-155 — low

**Where.** `cmd/hacheck/main.go:65-73`, `cmd/hadoctor/main.go:54-60`.

**Claim.** Neither tool checks `fs.Args()`. **Measured:**
`cli([]string{"capture.ndjson"}, <empty stdin>)` → `hacheck` exit 0 with
"0 payload(s) checked"; `hadoctor` exit 2 "holds no discovery configs";
`-h` exits 2 in both. **Inferred:** on a terminal the call waits on stdin
with no prompt; in a CI step that redirects stdin from `/dev/null`,
`hacheck file` passes green having read nothing — the case the summary
line was written to make visible (`main.go:224-226`), but only for a human
reading it.

**Fix.** Either read the named files (and stdin for `-` or none), or
refuse positional arguments with exit 2 and a usage line; `flag.ErrHelp`
→ exit 0. **Red test:** `cli([]string{"x"}, …)` ≠ 0 (or reads the file).
**Guard:** the existing `TestCLIExitCodes` tables gain both rows.

### HQ-P1-bound-156 — low

**Where.** `cmd/hacheck/main.go:82-124` (all findings collected), `:203-233`.

**Claim / measured.** One line with 20 000 availability topics inside the
prefix yields 20 000 advisory findings; 16 such lines (9.8 MB input) keep
320 000 findings, 90 MB of heap, 1.8 s; linear (1 line 6 MB, 4 lines
23 MB). Linear, but an
unbounded ≈9× factor over the capture. **Fix.** Count while reading and
print findings as they arrive (the report order is the capture's order
already; only the totals need the end), or cap the per-entity findings
with "… and N more". **Red test:** heap after a 16-line run below a
constant bound. **Guard:** a `FuzzHacheck` target whose
property bounds output and heap by a constant times the input.

### HQ-P1-tool-157 — note

`cmd/hadoctor/main.go:144-146` sets `published[topic]` on a non-empty
payload and never clears it, so in a capture of live traffic (`-W 5` over
`#`) a topic retracted after its last value still counts as published
(inferred). `internal/dump/dump.go:56` returns `bufio.ErrTooLong` without
the line number (measured: a 9 MiB line → `hacheck: bufio.Scanner: token
too long`, exit 2). Fix: `delete` on an empty payload; wrap `sc.Err()`
with the line counter.

### HQ-P1-data-158 — low

**Where.** `topic/topic.go:76-107` (`Default`), `:125-143` (`Join` drops
empty segments), `topic/pulse.go:157-177`, `topic/smarthome.go:237-288`.

**Claim / measured** (`topic/m_probe_test.go`), each pair renders the
same topic:

| Layout | Slot A | Slot B | Topic |
| --- | --- | --- | --- |
| Default | `Command` of path `[a]` | `State` of path `[a, set]` | `r/dev/values/a/set` |
| Default | `State`, bucket unset, path `[availability]` | `Availability` | `r/dev/availability` |
| Default | `Pulse(DataPointEvent)`, ch `1`, path `[x]` | `State`, ch `1`, unset, path `[event, x]` | `r/dev/1/event/x` |
| Default | `State`, ch `""`, values, `[x]` | `State`, ch `values`, unset, `[x]` | `r/dev/values/x` |
| Default, SmartHome | scope `[a]`, addr `b` | addr `a`, ch `b` | `…/a/b/values/x` |
| SmartHome | `State`, unset, path `[online]` | `Availability` | `home/status/dev/online` |
| SmartHome | `Pulse(ChannelEvent)`, ch `1` | `State`, ch `1`, unset, `[event]` | `home/status/dev/1/event` |

The first row is the self-echo class `hacheck` and `hadoctor` exist to
report (`hacheck/runtime.go:84-100`): a state published on the topic a
command route subscribes to. **Inferred scope:** no consumer uses
`topic.Default` in production (`git grep 'topic.Default{'` over the nine
exports: none); all wrap `SmartHome` and override `State`/`Command`, so
the SmartHome rows are the live ones, and they need a device-sourced
leaf spelled `online`, `event`, `impulse` or `device_error` on an
unset-bucket slot, or a channel spelled like a bucket.

**Fix.** Document the reserved leaves and the empty-segment rule on
`Layout`, and add `topic.Collides(l Layout, slots []model.Slot)` (or a
`discovery`/`publisher` start-up check over the declared bindings) that
reports two slots — or a slot and its device's availability/pulse
topics — rendering the same string. Changing the rendering would move
topics and is not proposed. **Red test:** the table above through
`Collides`. **Guard:** a fuzz property over random valid slots:
`State(a) == State(b)` ⇒ `a.Equal(b)` for a layout that claims
injectivity, run against `SmartHome` with the reserved leaves excluded.

### HQ-P1-data-159 — low

**Where.** `topic/topic.go:77-107`; `model/slot.go:129-141`.

**Claim / measured.** `Slot.Valid` is not enforced by any layout, nor by
`discovery` or `publisher` (`git grep '\.Valid()'` there finds only
`Identity.Valid`). With `Root: "r"`, the zero slot renders `State` = `r`,
`Command` = `r/set`, `Availability` = `r/availability`; with `Root: ""`
`State` = `""`, which go-mqtt refuses ("empty topic name"). `Pulse` and
`SmartHome.Availability` do return `""` for an empty address; `State` and
`Command` do not. **Inferred:** `catalog.Static` fills an unbound slot
with `dev.UID()` (`catalog/catalog.go:420-424`), which is `""` in the
-api-162 case, so the slot of every such device publishes under the root.

**Fix.** `Default` returns `""` for a slot without an address (as `Pulse`
does) and `Layout`'s doc says `""` means "no topic, do not publish"; the
publisher already refuses an empty topic through go-mqtt. **Red test:**
zero slot → `""` from all three. **Guard:** the fuzz property of
-test-171 ("valid slot ⇒ valid topic; invalid ⇒ `""`").

### HQ-P1-data-160 — low

**Where.** `model/slot.go:143-168`.

**Claim / measured.** `Key` joins scope and fields with `|` and the path
with `.`, unescaped: path `["a.b"]` and `["a","b"]` share a key (their
topics differ: `r/d/values/a.b`, `r/d/values/a/b`); scope `["a|b"]` and
`["a","b"]` share one; address `a|b`/channel `c` equals address
`a`/channel `b|c`. `Equal` is defined as key equality, so two slots with
different topics compare equal. The doc promises "unique and stable for a
given coordinate" (`:146`). A Home Connect feature is "a dotted name six
segments deep" (`:75-76`) — the one shape where a consumer could hold the
unsplit and the split spelling. **Inferred scope:** no production use of
`Slot.Key`/`Equal` in the module (besides `String`) or in the nine
consumers (`git grep`).

**Fix.** Length-prefix or escape each part (`strconv.Quote` per segment is
enough); `Equal` compares fields directly. Key spelling is not a wire
format, but `String` appears in logs — CHANGELOG line. **Red test:** the
three pairs above unequal. **Guard:** `FuzzSlotKey`: `a.Key() == b.Key()`
⇒ fields equal.

### HQ-P1-data-161 — low

**Where.** `discovery/naming.go:31-54` (read for this unit because it is
where `Slug`'s output becomes an identity).

**Claim / measured.** `UniqueID("ns", uid "a_b", key "c")` =
`UniqueID("ns", uid "a", key "b_c")` = `ns_a_b_c`; `ObjectID` likewise
`a_b_c`. The separator is a character `Slug` itself produces, so the
boundary between device and key is lost; this is independent of the
non-Latin fallback discussed below and is not touched by it. **Inferred
scope:** only consumers on the defaults reach it (keba and mtec override
`UniqueID` and `ObjectID`; `phase-0-slug-measure.md`); within one device
`Inspect` catches a duplicate unique id (`discovery/inspect.go:634`), across
devices nothing does. Needs one device's UID to be another's plus `_…`.

**Fix.** Not a rendering change (it would move every default unique id).
A cross-device check where the bundles are known — `publisher` holds
every rendered bundle — that logs or refuses a second device whose unique
ids or node id collide with one already published. That check also
covers -data-158's cross-device half and the `Slug` collisions of the
last section. **Red test:** two devices as above → the check fires.
**Guard:** the check itself, with a test per collision source (separator,
case fold, non-Latin, punctuation).

### HQ-P1-api-162 — low

**Where.** `model/device.go:92-110` (`UID` from `IDs[0]` only, `Valid`
from any ID or connection), `:54-64` (`String` of `{ns, ""}` = `ns:`),
`:121-128` (`Equal`).

**Claim / measured.** `Identity{IDs: [{serial, ""}, {"", "X"}]}` and
`Identity{Connections: [mac]}`: `Valid` true, `UID` `""`, `NodeID` `x`.
`Render` admits both (`discovery/render.go:246`), so every such device
shares node id `x`, `ObjectID` `x_<key>` and `UniqueID` `<ns>_x_<key>`,
and the device block lists the zero identifier as `"serial:"`
(`render.go:522-524`; inferred: Home Assistant then keys every such device
on the same string). Two identities each holding a zero identifier compare
`Equal` (measured). keba's and mtec's identities carry one identifier and
no connection, so their empty-serial case is refused by `Valid`
(`phase-0-slug-measure.md`); the hole needs an alternate or a connection.

**Fix.** `Valid` requires a non-zero primary (`UID() != ""`); `Equal` and
`Merge` skip zero identifiers; `deviceInfo` skips zero identifiers. A
`Valid` tightening refuses a render that "works" today — the frozen-`Validate`
reasoning of `CLAUDE.md` applies, so a CHANGELOG line and the consumers
checked (none of the nine builds a zero primary beside alternates, by
reading their identity constructors — inferred). **Red test:** the two
identities above → `Valid` false. **Guard:** a model property test:
`Valid() ⇒ UID() != ""`.

### HQ-P1-api-163 — low

**Where.** `payload/payload.go:119-165`, `:213-233`.

**Claim / measured.**
- `For(outer{Inner: nil}, Info)` with tagged fields in `*Inner` panics:
  `reflect: indirection through nil pointer to embedded struct`
  (`FieldByIndex`, `:147`). The doc says "a nil pointer yields an empty
  map rather than panicking, because a partially built device is a normal
  intermediate state" (`:121-123`) — true only at the top.
- `type Node struct { *Node; V string \`payload:"info"\` }`: `collect`
  recurses into the embedded type without a visited set; the probe did not
  return within 120 s (killed by `timeout`; inferred: it ends in a stack
  overflow, a fatal error no `recover` sees).

Caller-trusted types, so low. **Fix.** `FieldByIndexErr` and skip the
field on error; a visited set of types in `collect` (as `encoding/json`'s
`typeFields` does). **Red test:** both cases return (the first without the
`Inner` keys). **Guard:** `FuzzFor` is not useful for types; a table of
shapes (nil embedded pointer, self-embedding, mutual embedding, embedded
non-struct, embedded unexported struct) in `payload_test.go`.

### HQ-P1-api-164 — low

**Where.** `payload/payload.go:224-233`, `:146-159`.

**Claim / measured.** `struct { Name string \`payload:"info"\`; Inner }`
with `Inner.Name` tagged: `{Name: "outer", Inner{Name: "inner"}}` →
`map[name:inner]`; with the outer zero → `map[name:inner]` too. Go's
promotion (and `encoding/json`) let the shallower field win. Here the
field declared later wins, and an omitted zero outer lets the inner
through. **Fix.** Resolve names in `collect` by depth (shallowest wins,
same-depth ties dropped, as `encoding/json`). Behaviour change for a
struct that relied on the order; CHANGELOG line. **Red test:** both maps
→ `outer` / absent. **Guard:** the shape table of -api-163.

### HQ-P1-api-165 — note

`payload/payload.go:238-246`, `:257-272`: a kind that is not `info`,
`config` or `state` (`payload:"infos"`) and a tag on an unexported field
are skipped without a word (measured: the field is absent); `Kind(0)` and
any undeclared kind stringify as `unknown`, so a field tagged
`payload:"unknown"` is harvested for them (measured). openccu-loom's
`sharedKind` relies on "an unknown kind … matches no field"
(`internal/payload/payload.go:91-93` of its export). Fix: `ForWith`
returns empty for `!k.valid()`; an exported `payload.Check(type)` (or a
test helper) that reports unknown kinds and tags on unexported fields, for
a consumer's own test.

### HQ-P1-data-166 — low

**Where.** `payload/params.go:86-108`.

**Claim / measured.** `ParamFloat64` takes a string through
`strconv.ParseFloat`, which accepts `"NaN"` → NaN, `"Inf"` → +Inf,
`"-infinity"` → −Inf, `"0x1p4"` and `"0x_1p4"` → 16 (all with a nil
error). The doc's reason for `ParseFloat` is strictness (`:82-85`). The
params are a command's body — peer data. **Inferred consequence** in a
consumer: openccu-loom passes the result to
`time.Duration(d*float64(time.Second))` (`valve/payload.go:81-83`,
`switch/payload.go:146-150` of its export) and to `SetLevel`
(`valve/payload.go:246-250`); a float-to-int conversion of NaN or ±Inf is
implementation-defined in Go. **Fix.** Refuse non-finite results (and,
optionally, anything but decimal syntax) with `ErrInvalidParam`;
`ParamInt32`'s float64 branch refuses NaN too (unreachable from
`encoding/json`, reachable from a caller-built map). **Red test:** the
four strings → `ErrInvalidParam`. **Guard:** `FuzzParams`: every nil-error
result of `ParamFloat64` is finite.

### HQ-P1-data-167 — low

**Where.** `payload/params.go:161-173`.

**Claim / measured.** `ParamString` formats a number with `%v`:
`1000000.0` → `"1e+06"`, `1234567.0` → `"1.234567e+06"`, `1e21` →
`"1e+21"`. A JSON number always decodes as float64, so any integer of
seven digits or more sent unquoted arrives in exponent form. **Inferred
consequence:** openccu-loom reads `item_id` with it
(`hub/messages.go:102`, `:401` of its export), and text-display fields;
an id sent as a number no longer matches. **Fix.**
`strconv.FormatFloat(v, 'f', -1, 64)` for float types (the "canonical"
form the doc means). **Red test:** the three values → `"1000000"`,
`"1234567"`, `"1000000000000000000000"`. **Guard:** a round-trip test:
for float64 `v` with `v == math.Trunc(v)` and `|v| < 2^53`,
`ParseInt(ParamString(v)) == v`.

### HQ-P1-api-168 — low

**Where.** `model/description.go:369-402`; test
`model/helpers_test.go` `TestDescriptionCloneIsolatesMutableFields`.

**Claim (inferred, by reading).** `Clone` copies the maps and slices but
shares `Enabled`, `Precision`, `Min`, `Max`, `Step`, `Optimistic`,
`Multiplier` and, inside `Options.Labels`, each `Localized.Lang` map. The
doc says "the immutable values are shared"; a `*float64` is not
immutable. The test's comment states the guarded promise as "one device's
enrichment cannot reach another's description" (`catalog.Static`,
`catalog/catalog.go:416`): an enricher that writes `*d.Min = 0` or
`d.Options.Labels["a"].Lang["de"] = …` reaches every device of the model.
No consumer writes through these pointers (`git grep` over the nine
exports), so low. **Fix.** Copy the seven pointers and the nested `Lang`
maps. **Red test:** extend the existing test with `*clone.Min = 9` and a
nested `Lang` write. **Guard:** a reflection test that walks
`Description`'s fields and fails on any pointer, map or slice field
`Clone` does not copy — so a new field cannot be forgotten.

### HQ-P1-bound-169 — note

`topic/topic.go:165-179`: `Safe` writes U+FFFD (3 bytes) per invalid
byte and bounds nothing; measured `Join("r", 25 000×"\xff")` = 75 002
bytes, which go-mqtt's `ValidateTopicName` refuses
(`protocol/topic.go:134-140`, "exceeds 65535"). The failure is an error
at publish, not a malformed topic on the wire, so a note. Fix: document
the 65 535-byte limit on `Layout`/`Join`; optionally `Join` returns `""`
past it (the "no topic" answer of -data-159).

### HQ-P1-data-170 — note

`topic/smarthome.go:162-182`: `checkName` refuses `/`, `+`, `#`, NUL,
leading `$`, empty levels — not invalid UTF-8, controls, U+2028/9 or
non-characters, i.e. not what HQ-P0-data-20 made `Safe` map. Measured:
`NewSmartHome("a\xff\x01")` succeeds and every topic is refused by
go-mqtt ("not valid UTF-8"). The name is operator configuration (trusted);
the failure is late and per publish. Fix: refuse in `checkName` what
`unsafeRune` maps (minus `/` for the multi-level form); `ErrInvalidName`
at start instead.

### HQ-P1-test-171 — low

`topic/safe_test.go` `FuzzJoin` asserts validity and no empty level but
not shape: it would pass a `Join` that let a segment's `/` through as a
level separator, if that output had no empty level. Missing: the number
of levels equals the number of non-empty inputs, and the byte length
(-bound-169). There is no property target for `Slug` (output matches
`^[a-z0-9_-]+$`, non-empty, idempotent: `Slug(Slug(s)) == Slug(s)`,
transliteration table applied) nor for layouts (-data-158, -data-159).
**Red test (inferred by reading the property):** a deliberately broken
`Safe` that no longer maps `/` keeps `FuzzJoin` green for any input whose
`/` is not at a segment's edge (`a/b` adds a level, no empty one); with the
level-count property it turns red. **Guard:** the properties above as fuzz targets in
`make fuzz-smoke`.

### HQ-P1-doc-172 — note

`model/device.go:239-253`: `In` retries with the lower-cased query, so a
catalog key `"DE"` is unreachable from `"de"` and from `"DE "`, the
reverse of the comment's example ("a catalog … says "de", a config file
may well say "DE"" — that direction works); a regional tag (`de-AT`) does
not fall back to `de`. `model/description.go:137-150`: `Resolved` returns
`a.Levels` itself, so a caller that appends to or edits the result edits
the description. Both by reading (inferred); doc or copy.

## Slug decision (decision 65)

### What `Slug` does today

`topic/topic.go:213-262`: lower-case, transliterate 26 Latin letters
(`:200-211`), keep `[a-z0-9-]`, fold every other run into one `_`, trim,
and `"x"` when nothing is left. Measured: `""`, `"温度"`, `"!!"` → `x`;
`"a/b"`, `"a_b"`, `"A_B"` → `a_b`; `"Złoty"` → `z_oty` = `Slug("z_oty")`;
`"x"` → `x`. Not injective in four ways: (1) the `x` placeholder for every
input without a Latin letter, digit or hyphen; (2) punctuation and
whitespace folded to `_`; (3) case folded; (4) letters outside the table
folded to `_`. Phase 0's candidate (HQ-P0-data-21) touches only (1).
-data-161 is a fifth collision, at the join, that no `Slug` change reaches.

### What a change would move, per consumer

From `phase-0-slug-measure.md`, re-checked against the exports where it
matters here:

| Consumer | `Slug` on its path | Moves under a hashed fallback for (1) |
| --- | --- | --- |
| daikin, homeconnect, zendure, unifi, ha2fabric, hamapping | no (own slug functions or no discovery; `git grep` of the exports confirms the `topic.Slug` mentions are comments only) | nothing |
| keba, mtec | default `NodeID` = `Slug(serial)` | nothing with a serial; with an empty serial `Valid` refuses the render (single identifier, no connection — -api-162), so the `Slug("")` case is not reached in production |
| openccu-loom | `naming.DiscoverySlug` = `topic.Slug` (`discovery_slug.go:68`), 20 production call sites: central name, topic base, sysvar names, program ids, role keys, interface names | inputs without a Latin letter, digit or hyphen: central name (every per-device and hub node id, the central's device identifier and every `via_device`, the hub plane key, the sweep prefix — a registry identity change), sysvar names (entity key and `default_entity_id` seed only; the unique id uses the numeric id), topic base (below) |

### loom's `slug == "x"` scope check

`internal/model/naming/discovery_scope.go:72-77` of the export:

```go
slug := DiscoverySlug(strings.Trim(base, "/"))
if slug == "" || slug == "x" || slug == DefaultTopicBase {
	return ""
}
```

`slug == ""` is dead today (`Slug` never returns empty). `slug == "x"`
fires for three different inputs: an empty base, a base without a Latin
letter or digit, and the literal base `x`. Scope effect of each option:

- A fallback that hashes **every** input that slugs to the placeholder,
  `""` included (threat model's wording): the empty base becomes the
  scope `x_<hash("")>_`, a non-Latin base becomes `x_<hash>_`; both move
  every node id of that installation unless loom changes the check in the
  same lift. The literal `x` is unchanged.
- A fallback that hashes only **non-empty** inputs (keep `Slug("") ==
  "x"`): the empty base keeps "no scope"; only a non-Latin base becomes a
  scope, which is arguably what the operator asked for, but still a move.
  loom keeps today's behaviour by adding `strings.HasPrefix(slug, "x_")`
  to the check — which would also catch a Latin base that slugs to
  `x_…` (`"X Haus"`), so the check would have to compare against
  `Slug`'s placeholder predicate rather than the string.
- An **additive** function (`Slug` unchanged): nothing moves; loom decides
  per call site.

### Options (for the owner's wizard, recommendation first)

1. **Recommended — keep `Slug` frozen, add an additive identity-preserving
   variant, and detect collisions.** `Slug`'s output is pinned byte for
   byte by a golden test (as `TestValidateIsUnchanged` pins `Validate`);
   a new `topic.SlugID(s)` (name open) returns `Slug(s)` unless `s` is
   non-empty and has no `[A-Za-z0-9-]` after transliteration, in which
   case `x_<8 hex of SHA-256(s)>`; the `discovery` defaults stay on `Slug`.
   Plus the cross-device collision check of -data-161 in `publisher`
   (log, or refuse the second device), which covers all five collision
   sources instead of one. Moves nothing in any consumer; loom adopts
   `SlugID` per call site under its ADR 0068 migration process, with the
   sweep already able to list alternative spellings
   (`retain_cleanup.go:810-830`). Cost: two slug functions to explain; the
   defaults keep colliding for a new consumer that does not read the doc
   (the collision check is what tells it).
2. **Fallback in `Slug` for non-empty placeholder inputs only.** Fixes (1)
   for everyone on upgrade; moves only loom's non-Latin inputs (central
   name → registry identity change, so a loom migration in the same lift
   wave), keeps `Slug("") == "x"` and loom's empty-base sentinel. A
   behaviour change in `Slug`, which outside loom only keba's and mtec's
   default `NodeID` reach — neither moves (table above) — with a CHANGELOG line and a
   lift-wave item for loom (scope check, sweep spelling).
3. **Fallback in `Slug` for every placeholder input, `""` included** (the
   threat model's candidate). As 2, plus the empty base of loom becomes a
   scope and keba/mtec's unreachable empty-serial case changes constant.
   No advantage over 2.
4. **Documentation only** (the state after phase 0, `b985c7b`). Nothing
   moves; the collision stays silent.

The recommendation is 1 because a `Slug` change is a registry identity
change for exactly the one consumer that has a migration process, and
that consumer should time it; the module's job is to make the collision
visible (the check) and to offer the identity-preserving spelling
(`SlugID`). If the owner prefers that new consumers get the safe
behaviour by default, option 2 is the smallest change in `Slug` itself.
Under any option, the hash input should be the raw string; Go's standard
library has no Unicode normalisation, so NFC and NFD spellings of one name
hash differently (inferred) — the doc should say so.

## Open points

- -tool-151 overlaps unit D: whether `ValidateBody`/`Inspect`/`Contain`
  expand abbreviations is D's verdict; the tools' fix can reuse D's.
- -tool-153's shared predicate: `dump` cannot import `publisher` without
  pulling the runtime into the tools; the helper belongs in `discovery`
  (D's API) or a small internal package.
- -api-162's `Valid` tightening and -data-161's collision check are
  `discovery`/`publisher` API — coordinator's, per `CLAUDE.md`.
- Held: HQ-P1-tool-150 in `held/phase-1-M-held.md`.
