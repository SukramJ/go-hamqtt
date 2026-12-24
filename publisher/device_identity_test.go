// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors. Portions derived from Home Assistant Core, Copyright The Home Assistant Authors, Apache-2.0.
// core citations: 2026.12.2 (Home Assistant; TestCoreCitationsArePinned)

package publisher

import (
	"context"
	"errors"
	"testing"

	"sukramj.dev/go-hamqtt/discovery"
)

// Device identity is that of Home Assistant's device registry: two device
// blocks are one device when any identifier or any connection (a MAC
// normalised by format_mac) is the same
// (helpers/device_registry.py:570-599, :1607-1634 at 2026.12.2). So two
// documents of distinct devices sharing a MAC or an alternate identifier
// would become one device there, and this runtime refuses the second; the same
// device republished with its identifiers reordered or its MAC in another
// case is the same device and passes.
func TestDeviceIdentityIsHomeAssistantsRegistryRule(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	withConn := func(node, mac string, ids ...string) *discovery.Bundle {
		b := testBundleFor(node)
		b.Device.Identifiers = ids
		if mac != "" {
			b.Device.Connections = [][2]string{{"mac", mac}}
		}
		return b
	}

	refused := map[string][2]*discovery.Bundle{
		"shared MAC across node ids": {
			withConn("dev_a", "00:00:00:00:00:00", "a"), withConn("dev_b", "00-00-00-00-00-00", "b"),
		},
		"shared alternate identifier": {
			withConn("dev_c", "", "c", "shared-alt"), withConn("dev_d", "", "d", "shared-alt"),
		},
		"a child device that is another document's device": {
			withConn("dev_e", "", "e"), func() *discovery.Bundle {
				b := withConn("dev_f", "", "f")
				b.AssignChild(discovery.ChildDeviceInfo{Identifiers: []string{"e"}}, b.Keys()[0])
				return b
			}(),
		},
		"same node id, another device": {
			withConn("dev_g", "", "g"), withConn("dev_g", "", "not-g"),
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
		})
	}

	same := map[string][2]*discovery.Bundle{
		"identifiers reordered": {
			withConn("dev_h", "", "h1", "h2"), withConn("dev_h", "", "h2", "h1"),
		},
		"identifier prepended": {
			withConn("dev_i", "", "i1"), withConn("dev_i", "", "i0", "i1"),
		},
		"connections-only, MAC in another case and format": {
			withConn("dev_j", "AA:BB:CC:DD:EE:FF"), withConn("dev_j", "aabbccddeeff"),
		},
	}
	for name, pair := range same {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := New(newFake(), Config{})
			if _, err := r.PublishBundle(ctx, pair[0]); err != nil {
				t.Fatal(err)
			}
			if _, err := r.PublishBundle(ctx, pair[1]); err != nil {
				t.Fatalf("the same device republished is refused: %v", err)
			}
		})
	}
}

// A retracted document releases its identity claims: another device may
// then take the MAC (a replaced unit).
func TestRetractedDocumentReleasesItsIdentity(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r := New(newFake(), Config{})
	a := testBundleFor("dev_a")
	a.Device.Connections = [][2]string{{"mac", "00:11:22:33:44:55"}}
	if _, err := r.PublishBundle(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := r.Retract(ctx, a.Topic(r.cfg.Prefix)); err != nil {
		t.Fatal(err)
	}
	b := testBundleFor("dev_b")
	b.Device.Connections = [][2]string{{"mac", "00:11:22:33:44:55"}}
	if _, err := r.PublishBundle(ctx, b); err != nil {
		t.Fatalf("a MAC of a retracted document is still claimed: %v", err)
	}
}
