// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package publisher

import (
	"context"
	"fmt"
	"testing"
)

// The in-flight claim ends with the publish: after a success the declared
// set carries the claim, so announced holds only what is on the wire right
// now, not every config topic ever written (HQ-P1-bound-50).
func TestAnnouncedHoldsOnlyPublishesInFlight(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFake()
	r := New(f, Config{})
	for i := range 100 {
		topic := fmt.Sprintf("homeassistant/sensor/n/o%d/config", i)
		if _, err := r.Publish(ctx, topic, []byte(`{"a":1}`)); err != nil {
			t.Fatal(err)
		}
		if !r.claims(topic) {
			t.Fatalf("%s: a published topic must still be claimed", topic)
		}
	}
	r.mu.Lock()
	n := len(r.announced)
	r.mu.Unlock()
	if n != 0 {
		t.Fatalf("announced holds %d topics after their publishes returned, want 0", n)
	}
}
