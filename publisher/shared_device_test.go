// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors. Portions derived from Home Assistant Core, Copyright The Home Assistant Authors, Apache-2.0.
// core citations: 2026.12.2 (Home Assistant; TestCoreCitationsArePinned)

package publisher

import (
	"context"
	"errors"
	"strconv"
	"sync"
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

// withChild puts b's first component on a child device identified by id.
func withChild(b *discovery.Bundle, id string) *discovery.Bundle {
	b.AssignChild(discovery.ChildDeviceInfo{Identifiers: []string{id}}, b.Keys()[0])
	return b
}

// The opt-in's purpose: several documents of one runtime describe one
// device — a hub card split over several node ids — and Home Assistant's
// device registry merges them into that device, because it looks a device
// up by any of its identifiers or connections
// (helpers/device_registry.py:1607-1634, :2732-2736 at 2026.12.2) and
// merges the identifiers and connections a later call brings into it
// (helpers/device_registry.py:2902-2906, :3676-3699).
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
	// (helpers/device_registry.py:570-599 at 2026.12.2).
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
		// The same shared device on both sides, so only the child differs
		// from the accepted case: a child device is one document's.
		"the same child device under two documents of one shared device": {
			withChild(sharedDoc("hub_a", true, "central"), "kid"),
			withChild(sharedDoc("hub_b", true, "central"), "kid"),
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
// keeps a device while anything still hangs on it, a disabled entity or a
// child device included (components/mqtt/util.py:489-519 at 2026.12.2). Once
// the last shared document is gone the identity is free again.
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

// A shared device's identity set can change. Each document moves on its own
// republish, so the set is a superset (a MAC is added) or a subset (an
// identifier is dropped) of what the others still carry: Home Assistant
// merges the superset into the device and finds the same device by the
// subset (helpers/device_registry.py:2902-2906, :3676-3699 at 2026.12.2).
// Refusing it, as an identical-set rule alone would, leaves no document
// able to move first.
func TestSharedDeviceSetMigratesOneDocumentAtATime(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	nodes := []string{"hub_a", "hub_b", "hub_c"}
	withMAC := func(node string) *discovery.Bundle {
		b := sharedDoc(node, true, "central")
		b.Device.Connections = [][2]string{{"mac", "AA:BB:CC:00:11:22"}}
		return b
	}
	for name, step := range map[string]struct {
		from, to func(string) *discovery.Bundle
	}{
		"superset: a MAC is added": {
			from: func(n string) *discovery.Bundle { return sharedDoc(n, true, "central") },
			to:   withMAC,
		},
		"subset: an identifier is dropped": {
			from: func(n string) *discovery.Bundle { return sharedDoc(n, true, "central", "alt") },
			to:   func(n string) *discovery.Bundle { return sharedDoc(n, true, "central") },
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := New(newFake(), Config{})
			for _, n := range nodes {
				if _, err := r.PublishBundle(ctx, step.from(n)); err != nil {
					t.Fatal(err)
				}
			}
			for i, n := range nodes {
				if _, err := r.PublishBundle(ctx, step.to(n)); err != nil {
					t.Fatalf("%s moving (%d of %d moved): %v", n, i, len(nodes), err)
				}
				checkClaimIndex(t, r)
				if i < len(nodes)-1 {
					// Halfway, the holders disagree: a newcomer joins with
					// neither set.
					for _, nb := range []*discovery.Bundle{step.from("hub_new"), step.to("hub_new")} {
						if _, err := r.PublishBundle(ctx, nb); !errors.Is(err, ErrDeviceCollision) {
							t.Fatalf("a newcomer during the move: err = %v, want ErrDeviceCollision", err)
						}
					}
				}
			}
			if _, err := r.PublishBundle(ctx, step.to("hub_new")); err != nil {
				t.Fatalf("a newcomer with the new set after the move: %v", err)
			}
			checkClaimIndex(t, r)
		})
	}
}

// The move never reaches another device's claims: a superset that takes in
// an identifier or connection another device's document holds is refused,
// shared or not — Home Assistant refuses a key another device registered
// since its start holds, and takes it away from an older entry
// (helpers/device_registry.py:4268-4303 at 2026.12.2) — and so are
// two documents moving to sets neither of which contains the other.
func TestSharedDeviceSetMigrationKeepsOtherDevicesOut(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	group := func(r *Runtime) {
		t.Helper()
		for _, n := range []string{"hub_a", "hub_b"} {
			if _, err := r.PublishBundle(ctx, sharedDoc(n, true, "central")); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Run("an identifier of another shared device", func(t *testing.T) {
		t.Parallel()
		r := New(newFake(), Config{})
		group(r)
		if _, err := r.PublishBundle(ctx, sharedDoc("other", true, "x")); err != nil {
			t.Fatal(err)
		}
		if _, err := r.PublishBundle(ctx, sharedDoc("hub_a", true, "central", "x")); !errors.Is(err, ErrDeviceCollision) {
			t.Fatalf("err = %v, want ErrDeviceCollision", err)
		}
		checkClaimIndex(t, r)
	})
	t.Run("a connection of an unshared device", func(t *testing.T) {
		t.Parallel()
		r := New(newFake(), Config{})
		group(r)
		plain := sharedDoc("plain", false, "p")
		plain.Device.Connections = [][2]string{{"mac", "00:11:22:33:44:55"}}
		if _, err := r.PublishBundle(ctx, plain); err != nil {
			t.Fatal(err)
		}
		b := sharedDoc("hub_a", true, "central")
		b.Device.Connections = [][2]string{{"mac", "001122334455"}}
		if _, err := r.PublishBundle(ctx, b); !errors.Is(err, ErrDeviceCollision) {
			t.Fatalf("err = %v, want ErrDeviceCollision", err)
		}
		checkClaimIndex(t, r)
	})
	t.Run("two divergent moves", func(t *testing.T) {
		t.Parallel()
		r := New(newFake(), Config{})
		group(r)
		if _, err := r.PublishBundle(ctx, sharedDoc("hub_a", true, "central", "a")); err != nil {
			t.Fatal(err)
		}
		if _, err := r.PublishBundle(ctx, sharedDoc("hub_b", true, "central", "b")); !errors.Is(err, ErrDeviceCollision) {
			t.Fatalf("err = %v, want ErrDeviceCollision", err)
		}
		checkClaimIndex(t, r)
	})
}

// A shared document republished with other bytes while the others still
// hold the device is an ordinary update: it goes out and the index keeps one
// hold per document.
func TestSharedDocumentRepublishedInPlace(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFake()
	r := New(f, Config{})
	for _, n := range []string{"hub_a", "hub_b"} {
		if _, err := r.PublishBundle(ctx, sharedDoc(n, true, "central")); err != nil {
			t.Fatal(err)
		}
	}
	b := sharedDoc("hub_a", true, "central")
	b.Device.Name = "renamed"
	sent, err := r.PublishBundle(ctx, b)
	if err != nil || !sent {
		t.Fatalf("sent = %v, err = %v; want a publish", sent, err)
	}
	checkClaimIndex(t, r)
}

// Concurrent publishes of one shared device's documents all go out, and a
// concurrent unflagged document for the same device never goes out beside
// them: the reservation is taken under mu, so whichever side reserved
// first refuses the other.
func TestSharedDocumentsPublishedConcurrently(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for range 20 {
		r := New(newFake(), Config{})
		const n = 6
		errs := make(chan error, n+1)
		var wg sync.WaitGroup
		for i := range n {
			wg.Go(func() {
				_, err := r.PublishBundle(ctx, sharedDoc("hub_"+strconv.Itoa(i), true, "central"))
				errs <- err
			})
		}
		var plainErr error
		wg.Go(func() { _, plainErr = r.PublishBundle(ctx, sharedDoc("plain", false, "central")) })
		wg.Wait()
		close(errs)
		shared := 0
		for err := range errs {
			if err == nil {
				shared++
			} else if !errors.Is(err, ErrDeviceCollision) {
				t.Fatal(err)
			}
		}
		switch {
		case plainErr == nil && shared != 0:
			t.Fatalf("the unflagged document and %d shared ones all went out", shared)
		case plainErr != nil && !errors.Is(plainErr, ErrDeviceCollision):
			t.Fatal(plainErr)
		case plainErr != nil && shared != n:
			t.Fatalf("%d of %d shared documents went out beside a refused unflagged one", shared, n)
		}
		checkClaimIndex(t, r)
	}
}

// A move must not split the device's documents into two groups. With
// {X,Y} on A and B, A may move to {X}; B moving to {Y} would then leave
// A={X} and B={Y}, no key in common, one Home Assistant device: B's move
// is refused because a key it drops (X) is held by A under a set that is
// not nested with {Y}. B may move to {X} and the group is whole again.
func TestSharedDeviceMoveCannotSplitTheGroup(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r := New(newFake(), Config{})
	for _, n := range []string{"hub_a", "hub_b"} {
		if _, err := r.PublishBundle(ctx, sharedDoc(n, true, "X", "Y")); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.PublishBundle(ctx, sharedDoc("hub_a", true, "X")); err != nil {
		t.Fatalf("A to {X}: %v", err)
	}
	if _, err := r.PublishBundle(ctx, sharedDoc("hub_b", true, "Y")); !errors.Is(err, ErrDeviceCollision) {
		t.Fatalf("B to {Y} beside A={X}: err = %v, want ErrDeviceCollision", err)
	}
	checkClaimIndex(t, r)
	if _, err := r.PublishBundle(ctx, sharedDoc("hub_b", true, "X")); err != nil {
		t.Fatalf("B to {X}: %v", err)
	}
	checkClaimIndex(t, r)
}

// Replacing the identity ({X} to {Y}) works in the safe order — every
// document first to {X,Y}, then every document to {Y} — and the unsafe
// step, one document to {Y} while another still has {X}, is refused
// rather than leaving the other stuck: from {X} it could reach neither
// {X,Y} nor {Y} any more, and only a retraction (which deletes its
// entities in Home Assistant) would free it.
func TestSharedDeviceIdentityReplacedInTheSafeOrder(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r := New(newFake(), Config{})
	pub := func(node string, ids ...string) error {
		_, err := r.PublishBundle(ctx, sharedDoc(node, true, ids...))
		return err
	}
	for _, n := range []string{"hub_a", "hub_b"} {
		if err := pub(n, "X"); err != nil {
			t.Fatal(err)
		}
	}
	if err := pub("hub_a", "X", "Y"); err != nil {
		t.Fatalf("A to {X,Y}: %v", err)
	}
	if err := pub("hub_a", "Y"); !errors.Is(err, ErrDeviceCollision) {
		t.Fatalf("A to {Y} while B has {X}: err = %v, want ErrDeviceCollision", err)
	}
	checkClaimIndex(t, r)
	for _, step := range []struct {
		node string
		ids  []string
	}{
		{"hub_b", []string{"X", "Y"}},
		{"hub_a", []string{"Y"}},
		{"hub_b", []string{"Y"}},
	} {
		if err := pub(step.node, step.ids...); err != nil {
			t.Fatalf("%s to %v: %v", step.node, step.ids, err)
		}
		checkClaimIndex(t, r)
	}
	if err := pub("hub_c", "X"); err != nil {
		t.Fatalf("X is free once no document holds it: %v", err)
	}
}
