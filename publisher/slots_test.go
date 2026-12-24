// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors. Portions derived from Home Assistant Core, Copyright The Home Assistant Authors, Apache-2.0.
// core citations: 2026.12.3 (Home Assistant; TestCoreCitationsArePinned)

package publisher

import (
	"bytes"
	"strings"
	"testing"

	hacatalog "sukramj.dev/go-ha-catalog"

	"sukramj.dev/go-hamqtt/discovery"
	"sukramj.dev/go-hamqtt/model"
	"sukramj.dev/go-hamqtt/topic"
)

const availRoot = "loom"

func availLayout() topic.Layout { return topic.Default{Root: availRoot} }

func availDevice() *model.Device {
	return &model.Device{
		Identity: model.Identity{IDs: []model.Identifier{{Namespace: "serial", Value: "VEQ0001"}}},
		Name:     model.L("Thermostat"),
	}
}

// availEntity is a sensor in a container hierarchy, which is the shape that
// makes the device availability topic more than a device address.
func availEntity(addr string, withAvailabilityBinding bool) *model.Basic {
	e := &model.Basic{
		EntityKey:      "temperature",
		EntityPlatform: hacatalog.PlatformSensor,
		Description: model.Description{
			Name: model.L("Temperature"),
		},
		Binds: []model.Binding{{
			Role: model.RoleState,
			Slot: model.S(addr, "1", model.BucketValues, "TEMPERATURE").In("ccu-01", "HmIP-RF"),
			Mode: model.Read,
		}},
	}
	if withAvailabilityBinding {
		e.Binds = append(e.Binds, model.Binding{
			Role: model.RoleAvailability,
			Slot: model.S(addr, "1", model.BucketValues, "UNREACH").In("ccu-01", "HmIP-RF"),
			Mode: model.Read,
		})
	}
	return e
}

// TestDeviceSlotIsTheCoordinateTheConfigDeclares is the conformance the
// helpers exist for: the topic a consumer writes and the topic the discovery
// config names have to be the same string, or the entity waits forever on a
// source nothing publishes.
func TestDeviceSlotIsTheCoordinateTheConfigDeclares(t *testing.T) {
	t.Parallel()

	dev := availDevice()
	e := availEntity(dev.UID(), false)
	ctx := discovery.StdContext{Layout: availLayout(), Namespace: availRoot}

	entries := ctx.Availability(dev, e)
	if len(entries) != 2 {
		t.Fatalf("want bridge + device entries, got %+v", entries)
	}
	if got := availLayout().Bridge(); got != entries[0].Topic {
		t.Errorf("bridge topic %q, config declares %q", got, entries[0].Topic)
	}
	got := availLayout().Availability(DeviceSlot(dev, e))
	if got != entries[1].Topic {
		t.Errorf("device topic %q, config declares %q", got, entries[1].Topic)
	}
	if !strings.Contains(got, "ccu-01/HmIP-RF") {
		t.Errorf("topic %q lost the containers the entity binds in", got)
	}
}

// TestSelfPayloadMatchesWhatTheConfigDeclares: a [model.LevelSelf] datapoint
// lives on the state topic of the availability binding and carries the bytes
// [SelfAvailabilityPayload] renders.
func TestSelfPayloadMatchesWhatTheConfigDeclares(t *testing.T) {
	t.Parallel()

	dev := availDevice()
	e := availEntity(dev.UID(), true)
	e.Description.Availability = model.Availability{Levels: []model.AvailabilityLevel{model.LevelSelf}}
	b, ok := model.Bind(e, model.RoleAvailability)
	if !ok {
		t.Fatal("the fixture lost its availability binding")
	}

	for _, tc := range []struct {
		name string
		enc  discovery.Encoding
		want string
	}{
		{"envelope", discovery.EnvelopeEncoding, `{"value":true,"available":true}`},
		{"raw", discovery.RawEncoding, "true"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ctx := discovery.StdContext{Layout: availLayout(), Namespace: availRoot, Enc: tc.enc}
			entries := ctx.Availability(dev, e)
			if len(entries) != 1 {
				t.Fatalf("want one self entry, got %+v", entries)
			}
			entry := entries[0]
			if got := availLayout().State(b.Slot); got != entry.Topic {
				t.Errorf("self topic %q, config declares %q", got, entry.Topic)
			}
			got := string(SelfAvailabilityPayload(tc.enc, true))
			if got != tc.want {
				t.Errorf("payload = %q, want %q", got, tc.want)
			}
			if tc.enc == discovery.RawEncoding && got != entry.PayloadAvailable {
				t.Errorf("payload %q does not match payload_available %q", got, entry.PayloadAvailable)
			}
			if entry.PayloadAvailable != "true" || entry.PayloadNotAvailable != "false" {
				t.Fatalf("the declaring side changed its tokens: %+v", entry)
			}
			if bytes.Equal(SelfAvailabilityPayload(tc.enc, false), SelfAvailabilityPayload(tc.enc, true)) {
				t.Error("the two self payloads are indistinguishable")
			}
		})
	}
}

// TestRawSelfPayloadIsNotAnEnvelope states the defect the other way round:
// a config under raw encoding has no template, so Home Assistant compares an
// envelope as it is with the two payloads, matches neither and ignores it
// (components/mqtt/entity.py:784-792).
func TestRawSelfPayloadIsNotAnEnvelope(t *testing.T) {
	t.Parallel()

	got := string(SelfAvailabilityPayload(discovery.RawEncoding, false))
	if got != "false" {
		t.Errorf("raw self payload = %q, want %q", got, "false")
	}
}

// TestDeviceSlotOfANilEntity is the shape a consumer whose devices carry no
// entity yet still has to be able to address.
func TestDeviceSlotOfANilEntity(t *testing.T) {
	t.Parallel()

	dev := availDevice()
	if got := DeviceSlot(dev, nil); got.Address != dev.UID() || len(got.Scope) != 0 {
		t.Errorf("DeviceSlot(dev, nil) = %+v", got)
	}
	if got := DeviceSlot(nil, nil); got.Address != "" {
		t.Errorf("DeviceSlot(nil, nil) = %+v", got)
	}
}

// TestParentSlotIsTheCoordinateTheConfigDeclares is the [model.LevelParent]
// half of the seam [DeviceSlot] closes for [model.LevelDevice]: the declaring
// side derives the parent coordinate inline, and a publishing side that
// rebuilt it by hand addresses a different topic.
//
// The two things a hand-derivation gets wrong are both pinned here: the
// channel travels with the scope, and the scope comes from the child's
// bindings rather than the parent's own identity.
func TestParentSlotIsTheCoordinateTheConfigDeclares(t *testing.T) {
	t.Parallel()

	parent := model.Identity{IDs: []model.Identifier{{Namespace: "serial", Value: "INV0001"}}}
	dev := availDevice()
	dev.Via = &parent
	e := availEntity(dev.UID(), false)
	e.Description.Availability = model.Availability{
		Levels: []model.AvailabilityLevel{model.LevelParent},
	}

	dctx := discovery.StdContext{Layout: availLayout(), Namespace: availRoot}
	entries := dctx.Availability(dev, e)
	if len(entries) != 1 {
		t.Fatalf("want the single parent entry, got %+v", entries)
	}

	s, ok := ParentSlot(dev, e)
	if !ok || s.Channel != "1" {
		t.Fatalf("ParentSlot = %+v, %v; want the channel kept", s, ok)
	}
	got := availLayout().Availability(s)
	if got != entries[0].Topic {
		t.Fatalf("parent topic %q, config declares %q", got, entries[0].Topic)
	}
	if !strings.Contains(got, parent.UID()) {
		t.Errorf("the parent topic %q does not name the parent address", got)
	}
	if !strings.Contains(got, "ccu-01/HmIP-RF") {
		t.Errorf("the parent topic %q lost the containers the entity binds in", got)
	}

	// A device with no parent is the normal case for a reused description,
	// and the declaring side skips the level rather than erroring.
	if _, ok = ParentSlot(availDevice(), e); ok {
		t.Error("ParentSlot(no parent) claimed a parent")
	}
	if _, ok = ParentSlot(nil, nil); ok {
		t.Error("ParentSlot(nil, nil) claimed a parent")
	}
}
