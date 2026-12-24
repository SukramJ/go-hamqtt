// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.
// core citations: 2026.12.2 (Home Assistant; TestCoreCitationsArePinned)

package publisher

import (
	"encoding/json"

	"sukramj.dev/go-hamqtt/discovery"
	"sukramj.dev/go-hamqtt/model"
)

// The helpers in this file are what is left of the availability plane: pure
// renderings of the coordinates and payloads the declaring side writes into
// every config's `availability` list. A consumer publishes availability
// with a [StatePublisher] (retained, gated on transitions) on
// `layout.Availability(DeviceSlot(dev, e))`; these functions are how it
// reaches the same strings the config names without deriving them a second
// time.

// DeviceSlot is the coordinate [model.LevelDevice] resolves against: the
// device's address, in the containers its entities sit in.
//
// It delegates to [discovery.DeviceSlot] rather than deriving the coordinate
// a second time: the declaring and the publishing side addressing different
// topics is precisely the defect this function exists to prevent, and two
// copies of the derivation are how that happens.
func DeviceSlot(dev *model.Device, e model.Entity) model.Slot {
	return discovery.DeviceSlot(dev, e)
}

// ParentSlot is the coordinate [model.LevelParent] resolves against: the
// parent device's address, in the same containers the child's entities sit
// in. The second return is false when the device declares no parent, which is
// the normal case for a description written once and reused across device
// shapes — [discovery.StdContext.Availability] skips the level there rather
// than rendering a broken topic, and so must a consumer.
//
// It exists for the same reason [DeviceSlot] does, and the seam it closes is
// the one [DeviceSlot] left open. The declaring side derives this coordinate
// inline: the device slot, with the address swapped for the parent's UID and
// — the part a hand-derivation gets wrong — the channel left in place. A
// consumer that rebuilt it and dropped the channel, or took the parent's own
// scope instead of the child's bindings', publishes to a topic no config
// names. Any sub-device declaring [model.LevelParent] — a battery pack under
// an inverter, say — then has every one of its children greyed out forever,
// with nothing on the wire naming the mismatch.
func ParentSlot(dev *model.Device, e model.Entity) (model.Slot, bool) {
	if dev == nil || dev.Via == nil {
		return model.Slot{}, false
	}
	s := DeviceSlot(dev, e)
	s.Address = dev.Via.UID()
	return s, true
}

// selfEnvelope is the two keys the [model.LevelSelf] templates read. It is
// deliberately not the consumer's full state envelope: this path publishes a
// datapoint the state plane does not drive, and inventing timestamps for it
// would put a second, disagreeing writer on a topic that already has one.
type selfEnvelope struct {
	Value     bool `json:"value"`
	Available bool `json:"available"`
}

// SelfAvailabilityPayload renders what a [model.LevelSelf] datapoint must
// carry so the config that declares it actually matches on the wire.
//
// Three mistakes are possible in this one payload, and all three are silent
// — Home Assistant ignores an availability payload that matches neither
// token (core components/mqtt/entity.py:780-792 at 2026.12.2), so the entity
// never becomes available:
//
//   - The explicit [model.RoleAvailability] binding is read through
//     [discovery.SelfAvailabilityTemplate], which reaches for `value`, not
//     `available`. The envelope's own flag answers a different question —
//     whether that datapoint is itself reachable — so the value is where the
//     answer goes.
//   - Under [discovery.RawEncoding] the config carries no template at all,
//     because there is nothing to reach into. The payload is therefore the
//     bare boolean; publishing an envelope there renders `value_json`
//     undefined, which matches neither payload token.
//   - The tokens are `true` and `false`, lower case, not online/offline.
//     That is what the declaring side writes into `payload_available` for
//     this level, and the templates pipe through `| lower` to meet it.
//
// Exported as a pure function because a consumer whose state plane already
// owns that datapoint's topic must be able to render the same bytes without
// a second writer.
//
// Under [discovery.StatusObjectEncoding] there is no pure rendering — the
// status object carries `ts` and `lc` (spec §5.2) — and it returns nil:
// publish such a datapoint with [StatePublisher.PublishStatus], whose gate on
// `val` gives the same transition semantics.
func SelfAvailabilityPayload(enc discovery.Encoding, available bool) []byte {
	if enc == discovery.StatusObjectEncoding {
		return nil
	}
	if enc == discovery.RawEncoding {
		if available {
			return []byte("true")
		}
		return []byte("false")
	}
	// Marshalling two bools cannot fail, and an error return on a function
	// whose only input is a bool would be noise at every call site.
	body, _ := json.Marshal(&selfEnvelope{Value: available, Available: true})
	return body
}
