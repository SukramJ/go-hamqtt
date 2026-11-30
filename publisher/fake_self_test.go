// SPDX-License-Identifier: MIT
// Copyright (C) 2026 go-hamqtt authors.

package publisher

import (
	"context"
	"testing"
)

// The fixture dispatches as go-mqtt and a broker do, because two classes of
// defect live exactly in the difference: a live publish counted as a
// retained config, and a retained message one subscription's replay hands
// to another subscription on the same client. Both were invisible while the
// fake forwarded the sender's retain flag and replayed to the new handler
// only.
func TestFakeDispatchesAsGoMQTTDoes(t *testing.T) {
	ctx := context.Background()

	t.Run("a live publish arrives with RETAIN 0", func(t *testing.T) {
		f := newFake()
		var got []bool
		if err := f.Subscribe(ctx, "a/#", 0, func(_ string, _ []byte, retained bool) {
			got = append(got, retained)
		}); err != nil {
			t.Fatal(err)
		}
		if err := f.Publish(ctx, "a/b", []byte("x"), 0, true); err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0] {
			t.Fatalf("live delivery retain flags = %v, want [false]", got)
		}
	})

	t.Run("a subscribe's replay reaches every matching subscription", func(t *testing.T) {
		f := newFake()
		f.seed("p/status", []byte("online"))
		var older []bool
		if err := f.Subscribe(ctx, "p/status", 0, func(_ string, _ []byte, retained bool) {
			older = append(older, retained)
		}); err != nil {
			t.Fatal(err)
		}
		var newer int
		if err := f.Subscribe(ctx, "p/#", 0, func(string, []byte, bool) { newer++ }); err != nil {
			t.Fatal(err)
		}
		if newer != 1 {
			t.Fatalf("new subscription got %d replays, want 1", newer)
		}
		// One from its own subscribe, one from the overlapping one's.
		if len(older) != 2 || !older[0] || !older[1] {
			t.Fatalf("older subscription retain flags = %v, want [true true]", older)
		}
	})

	t.Run("filters match with + as a broker does", func(t *testing.T) {
		f := newFake()
		f.seed("p/sensor/n/o/config", []byte("{}"))
		n := 0
		if err := f.Subscribe(ctx, "p/+/+/+/config", 0, func(string, []byte, bool) { n++ }); err != nil {
			t.Fatal(err)
		}
		if n != 1 {
			t.Fatalf("replays on a + filter = %d, want 1", n)
		}
	})
}
