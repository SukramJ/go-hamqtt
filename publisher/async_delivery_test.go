// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package publisher

import (
	"context"
	"reflect"
	"slices"
	"testing"
	"time"
)

// The tests below repeat one sweep, one birth and one supersede test with
// the fake delivering after the call returns (asyncDelivery). By default the
// fake delivers inside Subscribe and Publish — one order a broker can
// produce; go-mqtt's Subscribe returns on the SUBACK and the retained
// copies arrive on the read loop afterwards, which is the other. A runtime
// that only worked when the replay landed before Subscribe returned would
// pass every other test of this package (HQ-P3-test-05).

func TestSweepWithDeliveryAfterReturn(t *testing.T) {
	t.Parallel()
	f := newFake()
	f.asyncDelivery(t)
	f.seed("homeassistant/sensor/ccu_old/temperature/config", []byte(`{"old":1}`))
	f.seed("homeassistant/device/ccu_gone/config", []byte(`{"old":2}`))
	f.seed("homeassistant/sensor/ccu_live/temperature/config", []byte(`{"live":0}`))
	f.seed("homeassistant/sensor/zigbee_thing/x/config", []byte(`{"theirs":1}`))

	r := New(f, Config{})
	ctx := context.Background()
	if _, err := r.Publish(ctx, "homeassistant/sensor/ccu_live/temperature/config", []byte(`{"live":1}`)); err != nil {
		t.Fatal(err)
	}
	res, err := r.Sweep(ctx, SweepRequest{Owns: ownsNode("ccu_"), Window: 500 * time.Millisecond})
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	slices.Sort(res.Retracted)
	want := []string{
		"homeassistant/device/ccu_gone/config",
		"homeassistant/sensor/ccu_old/temperature/config",
	}
	if !reflect.DeepEqual(res.Retracted, want) {
		t.Fatalf("retracted %v want %v", res.Retracted, want)
	}
	if res.Inspected != 3 {
		t.Fatalf("inspected %d want 3", res.Inspected)
	}
	if !f.holds("homeassistant/sensor/zigbee_thing/x/config") {
		t.Fatal("another integration's retained config must not be touched")
	}
}

func TestBirthResyncWithDeliveryAfterReturn(t *testing.T) {
	t.Parallel()
	f := newFake()
	f.asyncDelivery(t)
	done := make(chan int, 4)
	r := New(f, Config{OnResync: func(n int, err error) {
		if err != nil {
			t.Errorf("resync: %v", err)
		}
		done <- n
	}})
	defer r.Close()

	ctx := context.Background()
	if _, err := r.Publish(ctx, "homeassistant/sensor/n/o/config", []byte(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	if err := r.WatchBirth(ctx); err != nil {
		t.Fatal(err)
	}
	if err := f.Publish(ctx, BirthTopic(""), []byte("online"), 1, true); err != nil {
		t.Fatal(err)
	}
	select {
	case n := <-done:
		if n != 1 {
			t.Fatalf("replayed %d configs, want 1", n)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no resync after the birth message")
	}
}

func TestSupersedeObservedWithDeliveryAfterReturn(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	held := "homeassistant/sensor/ccu_abc/temperature/config"
	document := "homeassistant/device/ccu_abc/config"

	f := newFake()
	f.asyncDelivery(t)
	f.seed(held, []byte(`{"previous":"build"}`))
	r := New(f, Config{SupersedeObserved: true, SweepWindow: 500 * time.Millisecond})

	if _, err := r.PublishBundle(ctx, testBundle()); err != nil {
		t.Fatal(err)
	}
	if got := f.retractions(); !slices.Equal(got, []string{held}) {
		t.Fatalf("retractions = %v, want only the retained %q", got, held)
	}
	if idx := slices.Index(f.publishes(), held); idx > slices.Index(f.publishes(), document) {
		t.Fatalf("the retraction must precede the document: %v", f.publishes())
	}
}
