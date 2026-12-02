# Shared device documents — `discovery.Bundle.SharedDevice` (2026-12-02)

- **Branch:** `feat/shared-device-documents`, based on v0.42.0 (`2c2ab6b`). Unreleased; the release is a separate PR on the owner's go.
- **Owner decision (2026-12-02):** an explicit opt-in that lets several documents of one runtime describe the same device on purpose; Home Assistant's device registry merges them, which is intended. Still refused with the opt-in on: a (platform, unique_id) pair in two documents; a node id already used by a different device; documents that merely share one identifier while describing different devices.
- **Trigger:** openccu-loom's hub plane in device-bundle mode publishes one document per hub node (`<central>_central`, `_connectivity`, `_messages`, `_programs`, `_system`, `_sysvars`), each with the central's device block; v0.42.0 lets only the first through (loom L3 report, 2026-12-02).

## Design

- **API:** `discovery.Bundle.SharedDevice bool` (`json:"-"`), read only by `publisher.Runtime.PublishBundle`. No new method, no new error.
- **Per document, not per runtime:** a runtime-wide `Config` switch would lift the collision guard for every document of the consumer, including the accidental slug collisions decision 69 exists for. Per document, the consumer marks exactly the documents that share.
- **A field, not an option argument:** consumers declare `PublishBundle(ctx context.Context, b *discovery.Bundle) (bool, error)` in interfaces of their own (go-homeconnect2mqtt, go-zendure2mqtt, measured by grep 2026-12-02); a variadic `...BundleOption` changes the method type and would break those interfaces at compile time. The field sits beside `Tombstones`, `Withheld`, `ChildDevices`: document properties that are not payload. `discovery.Contain` copies the bundle (`out := *b`), so the flag survives containment (test `TestSharedDeviceSurvivesContainment`).
- **"The same device" = the identical set of the device's own identifiers and connections**, order-insensitive, a MAC normalised as `format_mac` does (the existing `connectionClaim`). Stored as `bundleOwner.sig` (the sorted identity claims).
  - Not "same first identifier": the registry gives the first identifier no role; `get_entry` walks the whole set and then the connections (helpers/device_registry.py:1543-1570 at 2026.11.3), and `async_get_or_create` looks the device up by both (:2645-2649).
  - Not "any shared identifier": that is the registry's *merge* rule — a later call's identifiers and connections are unioned into the matched device (`merge_identifiers`/`merge_connections`, :2831-2835, :3606-3617) — and exactly what the owner wants refused when two documents describe different devices. With identical sets the union adds nothing, so no document widens the device the others describe.
  - Child devices are never shared: a child's identifiers stay one document's claim.
- **Both sides must opt in.** A key held by an unflagged document (in `Runtime.uniques`) refuses a flagged one, and a key held as shared refuses an unflagged one. Effect for loom: flagging the hub documents cannot pull a physical device's own (unflagged) document into a merge.
- **Unchanged checks:** (platform, unique_id) claims stay in `Runtime.uniques` (one holder); the node-id check (`sameDevice` against the topic's owner) is untouched.
- **A differing set may be another device** (fixup round, re-read of `fe9cf7a`): the registry merges it into the first, or raises `DeviceInfoError` when the extra identifiers or connections are already a live device of the same config entry (helpers/device_registry.py:4184-4194 at 2026.11.3). Either way it is refused here.
- **The set may change while shared** (fixup round). Identical sets alone would freeze it: with three documents sharing `{central}`, a new MAC on all of them refuses every republish, so none can move first. Rule in `sharedConflictLocked`: when the republished topic already holds the key as shared, another holder's set may also be a superset or a subset of the new set (`nestedSigs`). The registry merges the superset and finds the same device by the subset. Limits:
  - a key the topic does not hold yet needs the identical set, so a superset taking in an identifier or connection another device's document holds (shared or not) stays refused;
  - two documents moving to sets neither of which contains the other are refused;
  - while the holders disagree, a new document joins with neither set; after the last document moved it joins with the new one.
  - `sig` quotes each claim (`strconv.Quote`) before joining with `\x02`, so `nestedSigs` can split it exactly.
- **Attributes are not compared.** Name, model, sw_version etc. are written by each document's `async_get_or_create` call (the last write wins). Requiring identical blocks would refuse the first republished document during a version change while the others still carry the old block; the consumer keeps the blocks identical.

## Bookkeeping and retract

- `Runtime.shared map[claim]map[sharedHold{topic, sig}]int`: a shared identity claim has many holders, each counted like `uniqueRefs` (its owner plus its open reservations). A shared key is never in `uniques` for another topic.
- `reserveOwner`: for each claim, a holder in `uniques` on another topic refuses (as before); otherwise `sharedConflictLocked` refuses when another topic holds the key as shared and this document does not share it, or shares it under another `sig`.
- `dropClaimsLocked(topic, owner)` now takes the owner, so a shared claim decrements its own hold. Retracting one shared document (`settleRetractionLocked` → `releaseOwnerLocked`) releases that document's holds only; the key leaves the index with its last holder, after which an unflagged document may take the identity.
- Home Assistant keeps the merged device while any entity, trigger, tag or child device is left on it: the MQTT integration removes a device only then (components/mqtt/util.py:502-533 at 2026.11.3). The identifiers the retracted document brought stay on the registry device (merge only adds), which with identical sets is nothing new.
- A shared document that drops the flag on republish while another still shares the device is refused and keeps its earlier claims; alone, it may drop it (test `TestSharedDocumentLeavingTheShare`).
- `checkClaimIndex` (test helper) now also checks the shared index at rest.

## Tests (`publisher/shared_device_test.go`)

- `TestSharedDeviceDocumentsAllPublish` — four hub-like documents, one device; plus reordered identifiers and a MAC in another spelling count as the same set.
- `TestSharedDeviceKeepsTheOtherProtections` — with the flag on both: duplicate unique_id; node id of another device; one identifier shared, sets differ; identifiers agree, a connection differs; a child device that is another document's shared device. All `ErrDeviceCollision`.
- `TestSharedDeviceNeedsTheFlagOnBothDocuments` — neither / first only / second only: refused (negative controls).
- `TestRetractingOneSharedDocumentKeepsTheOthers`, `TestSharedDocumentLeavingTheShare` — retract and ownership.
- Fixup round: `TestSharedDeviceSetMigratesOneDocumentAtATime` (superset: a MAC added across three documents; subset: an identifier dropped; a newcomer refused mid-move and accepted after), `TestSharedDeviceSetMigrationKeepsOtherDevicesOut` (an identifier of another shared device, a connection of an unshared device, two divergent moves), `TestSharedDocumentRepublishedInPlace`, `TestSharedDocumentsPublishedConcurrently` (six shared documents and one unflagged one for the same device, 20 rounds: never both kinds out), and a child-device case with the same shared device on both sides so only the child differs. `checkClaimIndex` asserts a key is never in both indexes. `dropClaimsLocked` skips a shared hold it does not find.
- Bite proofs (2026-12-02): dropping the `sig` comparison turned the two "sets differ"/"connection differs" cases red; not decrementing a shared hold on drop turned both retract tests red; allowing a nested set for a newcomer turned the mid-move newcomer check red; removing the nested allowance turned both migration cases red; restored, green.

## openccu-loom findings (read 2026-12-02 at `cdcebd7f`, go-hamqtt v0.42.0)

- The hub documents carry `hubDeviceBlock` (identifiers `[openccu-loom_central_<central>]` plus name/model/version), identical across the hub node ids — the shape the opt-in is for. Loom would set `SharedDevice` on the bundles of the hub node ids only (`hubNodeID(central, kind)`), after the bundle store hands them out.
- **Linked sysvars and programs:** a sysvar or program with a `DeviceAddress` gets `hubEntityDeviceBlock` = identifiers `[physicalDeviceIdentifier(central, address)]`, `via_device` the central — the same identifier set the physical device's own document carries (`deviceDescriptor`: identifiers `[parentID]`). It is still routed to the hub node `<central>_sysvars` / `_programs`.
- In bundle mode one document has one `device` block, and the store keeps the first block it was given, replaced only by a block the kept one `hangsOn` (the kept block's `via_device` names one of the new block's identifiers). Measured 2026-12-02 with a throwaway test against loom's `discoveryBundleStore` (`Put` twice into `ccu_sysvars`, then `Bundle`; file deleted after):
  - central block, then a linked block → frame = central block (2 components);
  - linked block, then the central block → frame = central block (the linked block hangs on it and is replaced);
  - two linked blocks (different devices), no unlinked entity → frame = the **first linked physical device's** block (`identifiers [openccu-loom_abc0000001]`, `via_device` central).
- So: while a hub node holds at least one entity with the central block, linked sysvars/programs are folded onto the central card in bundle mode (their link to the physical device is lost there; the per-entity form keeps it) and the physical identifier is not in the hub document. When a `_sysvars` or `_programs` node holds **only** linked entities — or, outside a batch, while the first entity put into it is a linked one — the hub document claims a physical device's identifier while that device's own document holds it, and puts every entity of the node on that device. v0.42.0 refuses whichever of the two comes second (`ErrDeviceCollision`, identifier already a device of the other document).
- The opt-in does not change that answer as long as loom flags only the hub documents: the physical device's document is unflagged, so the pair stays refused. Flagging the physical device documents too would let it through and merge every entity of that hub document into the physical device — the wrong merge. Such a hub document also has no central identifier, so it would not share with the other hub documents either.
- Consequence for loom (its call): in bundle mode a linked sysvar/program would need to go into the physical device's document (or a node of its own), or be published with the central block; and the all-linked hub node is the case to test.

## Open questions

1. Should the hub documents' device blocks be compared beyond identity (name/model/version), e.g. an `Inspect`-style warning when two shared documents disagree? Not done: a version change necessarily passes through a disagreeing state.
2. Should a shared document's child devices be shareable too? Not done: no consumer needs it, and a child is per document in HA's schema.
3. The loom linked-sysvar case above was measured against loom's bundle store only, not against a live Home Assistant.
