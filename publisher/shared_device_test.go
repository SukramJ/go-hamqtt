// SPDX-License-Identifier: MIT
// Copyright (C) 2026 go-hamqtt authors.
// core citations: 2026.11.3 (Home Assistant; TestCoreCitationsArePinned)

package publisher

import (
	"context"
	"errors"
	"testing"

	"sukramj.dev/go-hamqtt/discovery"
)

// sharedDoc is a document on node for the device identified by ids, with
// unique ids of its own (testBundleFor prefixes them with the node).
func sharedDoc(node string, shared bool, ids ...string) *discovery.Bundle {
	b := testBundleFor(node)
	b.Device.Identifiers = ids
	b.SharedDevice = shared
	return b
}

// The opt-in's purpose: several documents of one runtime describe one
// device — a hub card split over several node ids — and Home Assistant's
// device registry merges them into that device, because it looks a device
// up by any of its identifiers or connections
// (helpers/device_registry.py:1543-1570, :2645-2649 at 2026.11.3) and
// merges the identifiers and connections a later call brings into it
// (helpers/device_registry.py:2831-2835, :3606-3617).
// Without the flag the second document is refused; with it on all of them
// every document goes out and the claim index holds the device once per
// document.
func TestSharedDeviceDocumentsAllPublish(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFake()
	r := New(f, Config{})
	for _, node := range []string{"ccu_central", "ccu_system", "ccu_sysvars", "ccu_programs"} {
		if _, err := r.PublishBundle(ctx, sharedDoc(node, true, "loom_central_ccu")); err != nil {
			t.Fatalf("%s: %v", node, err)
		}
		if !f.holds(BundleConfigTopic("", node)) {
			t.Fatalf("%s is not on the broker", node)
		}
	}
	checkClaimIndex(t, r)

	// The same set in another order, and a MAC in another spelling, is the
	// same identity: format_mac normalises it before the registry compares
	// (helpers/device_registry.py:506-535 at 2026.11.3).
	a := sharedDoc("mac_a", true, "m1", "m2")
	a.Device.Connections = [][2]string{{"mac", "AA:BB:CC:DD:EE:FF"}}
	b := sharedDoc("mac_b", true, "m2", "m1")
	b.Device.Connections = [][2]string{{"mac", "aabbccddeeff"}}
	for _, d := range []*discovery.Bundle{a, b} {
		if _, err := r.PublishBundle(ctx, d); err != nil {
			t.Fatalf("%s: %v", d.NodeID, err)
		}
	}
	checkClaimIndex(t, r)
}

// The flag survives containment: [discovery.Contain] copies the bundle, and
// a copy that dropped it would refuse every shared document on a runtime
// with Config.Contain set.
func TestSharedDeviceSurvivesContainment(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r := New(newFake(), Config{Contain: &discovery.ContainOptions{}})
	for _, node := range []string{"hub_a", "hub_b"} {
		if _, err := r.PublishBundle(ctx, sharedDoc(node, true, "central")); err != nil {
			t.Fatalf("%s: %v", node, err)
		}
	}
}

// What the opt-in does not loosen. Each pair is refused with the flag set
// on both documents: a (platform, unique_id) in two documents is one entity
// Home Assistant keeps only once; a node id is one topic, so a document for
// a different device there replaces the first device's; and two devices
// that share one identifier but not the whole set are two devices the
// registry would merge anyway — the opt-in says "the same device", not
// "merge whatever overlaps". A child device stays one document's claim.
func TestSharedDeviceKeepsTheOtherProtections(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	refused := map[string][2]*discovery.Bundle{
		"a unique_id in two documents": {
			sharedDoc("hub_a", true, "central"), func() *discovery.Bundle {
				b := sharedDoc("hub_b", true, "central")
				c := b.Components["temperature"]
				c.UniqueID = "hub_a_" + testBundle().Components["temperature"].UniqueID
				b.Components["temperature"] = c
				return b
			}(),
		},
		"a node id another device holds": {
			sharedDoc("hub_a", true, "central"), sharedDoc("hub_a", true, "elsewhere"),
		},
		"one identifier shared, the sets differ": {
			sharedDoc("hub_a", true, "central"), sharedDoc("hub_b", true, "central", "alt"),
		},
		"the identifiers agree, a connection differs": {
			sharedDoc("hub_a", true, "central"), func() *discovery.Bundle {
				b := sharedDoc("hub_b", true, "central")
				b.Device.Connections = [][2]string{{"mac", "00:11:22:33:44:55"}}
				return b
			}(),
		},
		"a child device that is another document's shared device": {
			sharedDoc("hub_a", true, "central"), func() *discovery.Bundle {
				b := sharedDoc("hub_b", true, "other")
				b.AssignChild(discovery.ChildDeviceInfo{Identifiers: []string{"central"}}, b.Keys()[0])
				return b
			}(),
		},
	}
	for name, pair := range refused {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := New(newFake(), Config{})
			if _, err := r.PublishBundle(ctx, pair[0]); err != nil {
				t.Fatal(err)
			}
			if _, err := r.PublishBundle(ctx, pair[1]); !errors.Is(err, ErrDeviceCollision) {
				t.Fatalf("second document: err = %v, want ErrDeviceCollision", err)
			}
			checkClaimIndex(t, r)
		})
	}
}

// Negative controls: sharing needs the flag on both sides. A document that
// does not set it keeps v0.42.0's answer, whichever of the two came first,
// so a consumer that never sets the flag sees no change and one that sets
// it on its hub documents cannot pull a physical device's own document
// into the merge.
func TestSharedDeviceNeedsTheFlagOnBothDocuments(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, flags := range map[string][2]bool{
		"neither":     {false, false},
		"first only":  {true, false},
		"second only": {false, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := New(newFake(), Config{})
			if _, err := r.PublishBundle(ctx, sharedDoc("hub_a", flags[0], "central")); err != nil {
				t.Fatal(err)
			}
			if _, err := r.PublishBundle(ctx, sharedDoc("hub_b", flags[1], "central")); !errors.Is(err, ErrDeviceCollision) {
				t.Fatalf("second document: err = %v, want ErrDeviceCollision", err)
			}
			checkClaimIndex(t, r)
		})
	}
}

// Retracting one of several documents for a shared device releases that
// document's claims and nothing else: the others stay on the broker and
// keep the device claimed, so an unflagged document for it is still
// refused. Home Assistant keeps the device too — the MQTT integration
// removes a device only once no entity, trigger, tag or child device is
// left on it (components/mqtt/util.py:502-533 at 2026.11.3). Once the
// last shared document is gone the identity is free again.
func TestRetractingOneSharedDocumentKeepsTheOthers(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFake()
	r := New(f, Config{})
	nodes := []string{"hub_a", "hub_b", "hub_c"}
	for _, node := range nodes {
		if _, err := r.PublishBundle(ctx, sharedDoc(node, true, "central")); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Retract(ctx, BundleConfigTopic("", "hub_a")); err != nil {
		t.Fatal(err)
	}
	checkClaimIndex(t, r)
	for _, node := range nodes[1:] {
		if !f.holds(BundleConfigTopic("", node)) {
			t.Fatalf("%s left the broker with hub_a", node)
		}
	}
	if _, err := r.PublishBundle(ctx, sharedDoc("plain", false, "central")); !errors.Is(err, ErrDeviceCollision) {
		t.Fatalf("an unflagged document for the device the others still share: err = %v, want ErrDeviceCollision", err)
	}
	if _, err := r.PublishBundle(ctx, sharedDoc("hub_a", true, "central")); err != nil {
		t.Fatalf("the retracted document back: %v", err)
	}
	checkClaimIndex(t, r)

	if err := r.Retract(ctx, BundleConfigTopic("", "hub_a"), BundleConfigTopic("", "hub_b"), BundleConfigTopic("", "hub_c")); err != nil {
		t.Fatal(err)
	}
	checkClaimIndex(t, r)
	if _, err := r.PublishBundle(ctx, sharedDoc("plain", false, "central")); err != nil {
		t.Fatalf("the identity after the last shared document left: %v", err)
	}
	checkClaimIndex(t, r)
}

// A shared document that drops the flag on republish, while another still
// shares the device, is refused and keeps its earlier claims; alone, it may
// drop it.
func TestSharedDocumentLeavingTheShare(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r := New(newFake(), Config{})
	for _, node := range []string{"hub_a", "hub_b"} {
		if _, err := r.PublishBundle(ctx, sharedDoc(node, true, "central")); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.PublishBundle(ctx, sharedDoc("hub_a", false, "central")); !errors.Is(err, ErrDeviceCollision) {
		t.Fatalf("leaving the share beside hub_b: err = %v, want ErrDeviceCollision", err)
	}
	checkClaimIndex(t, r)
	if err := r.Retract(ctx, BundleConfigTopic("", "hub_b")); err != nil {
		t.Fatal(err)
	}
	if _, err := r.PublishBundle(ctx, sharedDoc("hub_a", false, "central")); err != nil {
		t.Fatalf("leaving the share alone: %v", err)
	}
	checkClaimIndex(t, r)
}
