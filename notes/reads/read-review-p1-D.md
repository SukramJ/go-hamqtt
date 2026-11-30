# Reads — phase 1, reviewer D

A map of what was read for `notes/review/2026-11-28/phase-1-D.md`. Never
cited as evidence. HEAD `ed20579`.

| File | Lines | Purpose |
| --- | --- | --- |
| `CLAUDE.md` | 1-308 | rules, frozen `Validate`, coordinator-only paths |
| `notes/review/2026-11-28/README.md` | 1-436 | aspects, method, IDs, phase-1 units, catalog facts |
| `notes/review/2026-11-28/decisions.md` | rows 6, 56-67 | trust, lift, core pin |
| `notes/review/2026-11-28/threat-model.md` | grep: discovery, Inspect | phase-0 discovery rows |
| `notes/review/2026-11-28/phase-0-register.md` | 1-101 | fixed rows |
| `notes/review/2026-11-28/phase-0-verify.md` | grep: disc, cite | verdicts |
| `discovery/validate.go` | 1-575 | unit, whole |
| `discovery/bundle.go` | 1-656 | unit, whole |
| `discovery/inspect.go` | 1-908 | unit, whole |
| `discovery/contain.go` | 1-334 | unit, whole |
| `discovery/context.go` | 1-441 | unit, whole |
| `discovery/naming.go` | 1-54 | unit, whole |
| `discovery/render.go` | 1-683 | unit, whole |
| `discovery/render_frame.go` | 1-104 | unit, whole |
| `discovery/enum_templates.go` | 1-110 | unit, whole |
| `discovery/availability_check.go` | 1-186 | unit, whole |
| `discovery/gen_fields.go` | header, list fields, 500-543 | generated output |
| `script/genfields/main.go` | 1-246 | generator, whole |
| `catalog/catalog.go` | 1-484 | unit, whole |
| `Makefile` | 1-138 | generate, generate-check, fuzz-smoke |
| `.github/workflows/ci.yml` | 55-80 | CI generate check |
| `discovery/validate_unchanged_test.go` | 1-229 | the frozen guard |
| `discovery/validate_v036_test.go` | 1-30, func list | frozen copy, table loader |
| `discovery/fuzz_test.go` | grep: targets, properties | fuzz coverage |
| `discovery/*_test.go`, `catalog/*_test.go` | test-name lists | what is pinned |
| `discovery/inspect_test.go`, `validate_test.go` | fixtures | probe bases |
| `cmd/hacheck/main.go` | 90-192 | untrusted path into `ValidateBody` |
| `model/description.go` | 372-402 | `Clone` |
| core `components/mqtt/schemas.py` | 1-350 | document, device, origin, availability schemas |
| core `components/mqtt/discovery.py` | 60-870 | parse, abbreviations, device fan-out, ids |
| core `components/mqtt/sensor.py` | 70-175 | sensor schema and validator |
| core `components/mqtt/number.py` | 60-115 | number schema |
| core `components/mqtt/entity.py` | 394-440, 1855-1915 | per-entity setup, default_entity_id |
| core `components/mqtt/util.py` | 294-370 (grep) | topic, qos, entity_category validators |
| core `components/mqtt/light/{__init__,schema}.py`, `infrared.py` | grep | variant dispatch |
| core `components/mqtt/abbreviations.py`, `const.py` | grep | tables, platform lists |
| core `components/sensor/{entity,const,recorder}.py` | 225-245, 520-720; 565-602; 110-157 | state/unit checks, Lower, statistics |
| core `helpers/config_validation.py` | 177-179, 451-458, 826-852 | url, icon |
| core `helpers/entity.py` | 141-175 | entity id generation |
| go-ha-catalog v0.5.0 `hacatalog.go` | 76-260 | SchemaKey, MQTT, Sensor tables |
| consumers (nine exports) | grep | catalog import, Contain/StripWarnings, ConfigURL |
| probes `$SP/p1/D-probe/{discovery,catalog}/d_probe*_test.go` | own | measurements |
