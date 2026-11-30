# Read inventory — phase 1, unit M (a map, never cited)

HEAD `ed20579`, 2026-11-30. What was read, and where things sit.

## Production, read whole

| File | Lines | What is where |
| --- | --- | --- |
| `model/slot.go` | 231 | `Bucket` + `String` 16-65; `Slot` 78-98; `S`/`In`/`Leaf` 105-127; `Valid` 129-141; `Key`/`String`/`Equal` 143-168; `BindMode` 171-200; roles 205-214; `Binding` 217-231 |
| `model/state.go` | 94 | `Origin`, `State`, `IsZero`, `OriginPolicy`, `Precedence` 74-85, `Accept` |
| `model/device.go` | 353 | `Identifier` + `String`/`IsZero` 31-64; `Connection`; `Identity` + `UID`/`Valid`/`Equal`/`Merge` 81-161; `Device` 169-200 (payload tags on info fields); `ChildDevice` 210-213; `Localized` + `In` 226-256; `Enum` + `Label`/`Options`/`Code`/`Languages` 264-347; `normalizeLang` |
| `model/entity.go` | 239 | errors; `Entity`, `Basic`, `Bind`, `Command`; capability interfaces (`Commander`, `Invoker`, `Suppressor`, `Deriver`, `EntitySource`, `Enricher`); `Enrich`, `Suppressed`, `ApplySuppression` |
| `model/description.go` | 416 | `DeviceClass`, `Unit`, availability levels/modes, `Availability.Resolved`/`Has`, `NoAvailability`, `BridgeOnly`; `Description` 180-367; `Clone` 372-402; `NoValueTemplate`; `Ptr` |
| `topic/topic.go` | 262 | `Layout` 37-58; `Default` 69-107; `Join` 125-131, `joinLevels` 135-143; `Safe` 165-179, `unsafeRune` 182-194; transliterations 200-211; `Slug` 231-262 |
| `topic/smarthome.go` | 288 | function constants, `IsFunction`, `FunctionHA`, `IsReservedFunction`; `SmartHomeLayout`; `SmartHome`, `NewSmartHome`, `NewSmartHomeMultiLevel`, `checkName` 162-182; `fn` 194-202; Status/Set/Meta/HA/Maintenance/Connected/Info; `Item`, State/Command/Availability/Bridge/Pulse |
| `topic/pulse.go` | 177 | `PulseKind`, `Leaf`, `String`, `Valid`; `PulseLayout`, `PulseTopic`; `Default.Pulse` 157-177 |
| `payload/payload.go` | 300 | `Kind`, `Extra`, `Naming`, `Options`; `For`/`ForWith` 124-165; `Merge`; cache `fieldsOf` 202-211; `collect` 213-255; `parseTag`; `snake` |
| `payload/params.go` | 173 | `ParamBool`, `ParamFloat64`, `ParamInt32`, `ParamString` |
| `cmd/hacheck/main.go` | 240 | `cli` 65-80; `run` 82-124; `check`, `checkBundle` 136-180; `collect`; `report` 203-233 |
| `cmd/hacheck/runtime.go` | 192 | `checkRuntime`, `checkAvailabilityTree`, `checkSelfEcho`, `commandTopicKeys`, `topicsWithSuffix`, `availabilityTopicsIn` |
| `cmd/hadoctor/main.go` | 386 | `cli` 54-80; `capture`, `entity`; `load` 137-194; `read` 201-211; `diagnose` 238-277; `rank`; `report` 309-339; `noteMarker`, `noteUniqueID` |
| `cmd/hadoctor/runtime.go` | 290 | `availabilityPayloads`, `maxMarkerPayload`; `commandTopicsOf`, `readTopicsOf`; form conflicts, command echoes, orphan availability |
| `internal/dump/dump.go` | 219 | `Read` 36-57 (8 MiB lines); `Printable` 69-106; `Object` 115-135; `IsEmpty` 138-151; `Topic`, `Label`, `ParseTopic` 192-219 |

## Tests (names all; bodies where a finding touched them)

`model/model_test.go`, `model/helpers_test.go` (`TestSlotKeyDistinguishesCoordinates`, `TestDescriptionCloneIsolatesMutableFields`), `topic/*_test.go` (`FuzzJoin`, `TestSafeMapsWhatABrokerRefuses`, `TestJoinKeepsTheTopicOutOfTheBrokersNamespace`), `payload/*_test.go`, `cmd/hacheck/*_test.go`, `cmd/hadoctor/*_test.go`, `internal/dump/*_test.go` (`FuzzRead`, `FuzzObject`).

## Context outside the unit

`discovery/naming.go` (NodeID/ObjectID/UniqueID), `discovery/render.go:242-272`, `:510-541` (`deviceInfo`), `discovery/inspect.go:630-636`, `publisher/topic.go:60-95` (`CoreReads`), `catalog/catalog.go:405-425`.

## References

- Core 2026.11.3 `components/mqtt/discovery.py`: `TOPIC_MATCHER` 75-78, `TOPIC_BASE` 90, abbreviation replacement 195-263, topic base 267-290, device payload parse 333-370, child_devices 642-650, shared options merge 681-685, per-entity parse 708-736; `abbreviations.py` (`cmps` 36, `dev` 47, `o` 114, `p` 123); `const.py:273` `CONF_CHILD_DEVICES`; `schemas.py:75` `SHARED_OPTIONS`.
- go-mqtt v1.9.0 `protocol/topic.go:129-152` `ValidateTopicName`.
- Consumers (exports): loom `internal/model/naming/discovery_slug.go:68`, `discovery_scope.go:72-77`, `internal/north/mqtt/hub_discovery.go`, `retain_cleanup.go`, `internal/payload/payload.go:91-96`, `params.go`, `model/custom/valve/payload.go:78-90`, `:243-252`, `model/custom/switch/payload.go:144-152`, `model/hub/messages.go:102`, `:401`; keba `internal/hass/hass.go:215-228`; mtec `internal/hass/hamqtt.go:185-195`; `topic.Slug` mentions in daikin/homeconnect/zendure/unifi/mtec are comments.

## Probes

`…/scratchpad/p1/M-probe/{topic,payload,cmd/hacheck,cmd/hadoctor}/m_probe*_test.go`.
