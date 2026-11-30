# Reads — phase 1, reviewer C

A map of what was read for `notes/review/2026-11-28/phase-1-C.md`. Never cited
as evidence. HEAD `ed20579`.

| File | Lines | Purpose |
| --- | --- | --- |
| `CLAUDE.md` | 1-308 | rules, model split, hard rules |
| `notes/review/2026-11-28/README.md` | 1-436 | aspects, method, IDs, phase-1 units |
| `notes/review/2026-11-28/decisions.md` | rows 6, 56-67 | trust model, phase-0 decisions |
| `notes/review/2026-11-28/threat-model.md` | findings table 290-316 | phase-0 rows |
| `notes/review/2026-11-28/phase-0-register.md` | 1-101 | fixed rows, pre-merge read |
| `notes/review/2026-11-28/phase-0-verify.md` | verdict tables | what was confirmed, narrowed |
| `publisher/command.go` | 1-1905 | unit, whole |
| `publisher/command_pool.go` | 1-271 | unit, whole |
| `publisher/set.go` | 1-229 | unit, whole |
| `publisher/instance.go` | 1-430 | unit, whole |
| `publisher/supervised.go` | 1-75 | unit, whole |
| `publisher/stats.go`, `stats_cpu_other.go`, `stats_cpu_unix.go` | 1-130, 1-12, 1-20 | unit, whole |
| `publisher/sweep.go` | 1-513 | unit, whole |
| `publisher/topic.go` | 1-341 | unit, whole |
| `publisher/birth.go` | 1-375 | unit, whole |
| `publisher/peer.go` | 1-84 | unit, whole |
| `publisher/gomqtt/gomqtt.go` | 1-195 | unit, whole |
| `publisher/fake_test.go` | 1-200 | fake transport fidelity |
| `publisher/instance_test.go` | 20-60 | `testInstance` helper |
| `publisher/command_test.go` | test list; 1295-1349, 1595-1625 | failed-start and shared-route tests |
| `publisher/*_test.go` (sweep, birth, set, p0_guards, gomqtt) | test lists | what is pinned |
| `publisher/publisher.go` | `Config` 174-239, `New` 405-416 | birth cooldown, sweep window |
| go-mqtt v1.9.0 `publish.go` | 300-560 | Subscribe/Unsubscribe context and rollback |
| go-mqtt v1.9.0 `pump.go` | 860-1000, 1040-1090 | dispatch, callHandler, toMessage |
| go-mqtt v1.9.0 `protocol/subscribe.go` | 80-110 | No Local on shared subscription |
| go-mqtt v1.9.0 `options.go` | 244-255 | subscribeUnsupported |
| core 2026.11.3 `components/mqtt/const.py` | 284-285, 300-320, 355-375 | birth defaults |
| core 2026.11.3 `components/mqtt/client.py` | 1260-1275 | birth publish |
| core 2026.11.3 `components/mqtt/config_flow.py` | 4440-4510 | birth options |
| openccu-loom `internal/north/mqtt/birth_sync.go` | 1-140 | WatchBirth/Close use |
| openccu-loom `cmd/openccu-loom/mqtt_supervisor.go` | 900-1050 | router/birth lifecycle |
| openccu-loom `internal/north/mqtt/command_subscriber.go` | 780-900 | router Start, onUnroutable |
| go-zendure2mqtt `internal/coordinator/coordinator.go` | 420-470 | WatchBirth retry |
| go-unifi2mqtt `internal/coordinator/reconcile.go` | 320-360 | Sweep/Inspect use |
| consumers (grep) | — | Sweep, WatchBirth, BirthTopic, `$share`, Subscribe call sites |
