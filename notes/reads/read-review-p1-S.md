# Reads — phase 1 S (outbound runtime)

A map of what reviewer S read on 2026-11-30 at HEAD `ed20579`. Never cited.

| File | Lines | Purpose |
| --- | --- | --- |
| `CLAUDE.md` | 1-308 | rules, layout, model roles |
| `notes/review/2026-11-28/README.md` | 1-436 | plan: aspects, method, IDs, phase 1 units |
| `notes/review/2026-11-28/decisions.md` | 30, 57-133 | trust (6), reading for go-hamqtt, lessons, 56-67 |
| `notes/review/2026-11-28/phase-0-register.md` | 1-101 | what phase 0 fixed |
| `notes/review/2026-11-28/threat-model.md` | 150-185, 290-310 (grep) | outbound gaps, hold rows (peer-20) |
| `notes/review/2026-11-28/phase-0-verify.md` | grep only | rows naming the unit's files |
| `publisher/publisher.go` | 1-1200 | unit, whole |
| `publisher/state.go` | 1-1033 | unit, whole |
| `publisher/availability.go` | 1-753 | unit, whole |
| `publisher/status.go` | 1-214 | unit, whole |
| `publisher/qos.go` | 1-178 | unit, whole |
| `publisher/sweep.go` | 246-513 | Sweep, claims, snapshot, slot (interplay with the memos) |
| `publisher/birth.go` | 60-260 | Will, SetConnected, announce, WatchBirth |
| `publisher/fake_test.go` | 1-195 | the probe tool |
| `publisher/publisher_test.go` | 1-130 | helpers, dedup and order tests |
| `publisher/connection_memo_test.go` | 1-60 | generational fake |
| `publisher/contain_test.go` | 1-60 | contain helpers |
| `publisher/supersede_observed_test.go` | 1-50 | observed config helper |
| unit tests (14 files) | test names (grep) | what is pinned |
| `discovery/context.go` | 275-375 | availability resolution (device, parent, self) |
| `discovery/render.go` | 138, 172-177 | availability templates |
| `discovery/validate.go`, `discovery/inspect.go` | grep: node id rules | Contain's node-id check |
| core 2026.11.3 `components/mqtt/entity.py` | 786-789, 1340-1420, grep | availability compare, conflict check, unchanged update |
| core `components/mqtt/discovery.py` | 75-78, 604-611, grep | topic matcher, illegal topic |
| core `components/mqtt/sensor.py` | 290-345 | state update, PAYLOAD_NONE |
| core `components/sensor/entity.py` | 652-680 | non-finite rejection |
| go-mqtt v1.9.0 | grep `ValidateTopicName` | publish validates topic names |
| nine consumer exports | grep matrix of the unit's exported identifiers; zendure `coordinator.go:460-495`; keba `coordinator.go:590-612`; daikin `coordinator.go:325-350`, `internal/hass/discovery.go:360-380`; loom `discovery_runtime.go:20-40`, `state_runtime.go:140-165`, `bridge.go:815-835`, `:2250-2285`, `discovery_bundle_route.go:160-200`, `:240-270`; homeconnect `haplane/qos.go`, `haplane/plane.go:169-179` | call sites |
| `$SP/p1/S-probe/publisher/s_probe_test.go` | written | 13 probes |
