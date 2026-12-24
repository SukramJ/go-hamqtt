// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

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

	// HQ-P3-test-05, difference 1: the broker sends one copy per matching
	// subscription and go-mqtt hands each identifier-less copy to every
	// matching handler (pump.go:863-960), so two overlapping filters run
	// each handler twice. The fake called each once while cmdBroker called
	// each twice; both now share r3iFanout.
	t.Run("a live publish on overlapping subscriptions runs each handler once per copy", func(t *testing.T) {
		f := newFake()
		var a, b int
		if err := f.Subscribe(ctx, "x/#", 0, func(string, []byte, bool) { a++ }); err != nil {
			t.Fatal(err)
		}
		if err := f.Subscribe(ctx, "x/+", 0, func(string, []byte, bool) { b++ }); err != nil {
			t.Fatal(err)
		}
		if err := f.Publish(ctx, "x/y", []byte("p"), 0, false); err != nil {
			t.Fatal(err)
		}
		if a != 2 || b != 2 {
			t.Fatalf("handler calls = %d, %d; want 2, 2 (two copies x two handlers)", a, b)
		}
		cb := newCmdBroker()
		var c int
		for _, filter := range []string{"x/#", "x/+"} {
			if err := cb.Subscribe(ctx, filter, 0, func(string, []byte, bool) { c++ }); err != nil {
				t.Fatal(err)
			}
		}
		if err := cb.Publish(ctx, "x/y", []byte("p"), 0, false); err != nil {
			t.Fatal(err)
		}
		if c != a+b {
			t.Fatalf("cmdBroker ran %d handler calls, fakeTransport %d: the two fakes disagree", c, a+b)
		}
	})

	// Difference 4: MQTT 5.0 §4.8.2 sends no retained message for a new
	// shared subscription; the fake replayed one.
	t.Run("a shared subscription gets no retained replay", func(t *testing.T) {
		f := newFake()
		f.seed("a/b", []byte("x"))
		n := 0
		if err := f.Subscribe(ctx, "$share/g/a/#", 0, func(string, []byte, bool) { n++ }); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("replays to a $share/ subscription = %d, want 0", n)
		}
	})

	// Difference 5: a retained PUBLISH with an empty payload deletes the
	// retained message; a broker never replays an empty one.
	t.Run("an empty seed deletes and is not replayed", func(t *testing.T) {
		f := newFake()
		f.seed("a/b", []byte("x"))
		f.seed("a/b", nil)
		n := 0
		if err := f.Subscribe(ctx, "a/#", 0, func(string, []byte, bool) { n++ }); err != nil {
			t.Fatal(err)
		}
		if n != 0 || f.holds("a/b") {
			t.Fatalf("replays after an empty seed = %d (held %v), want 0", n, f.holds("a/b"))
		}
	})

	// Differences 2 and 3: go-mqtt's Subscribe returns on the SUBACK and
	// the retained copies arrive afterwards; a live echo may arrive after
	// the PUBACK. With hold set nothing is delivered inside the call, and
	// flush delivers it in order.
	t.Run("held delivery runs after the call returns", func(t *testing.T) {
		f := newFake()
		f.hold = true
		f.seed("a/b", []byte("x"))
		var got []bool
		if err := f.Subscribe(ctx, "a/#", 0, func(_ string, _ []byte, retained bool) {
			got = append(got, retained)
		}); err != nil {
			t.Fatal(err)
		}
		if err := f.Publish(ctx, "a/c", []byte("y"), 0, false); err != nil {
			t.Fatal(err)
		}
		if len(got) != 0 {
			t.Fatalf("delivered inside the call: %v", got)
		}
		f.flush()
		if len(got) != 2 || !got[0] || got[1] {
			t.Fatalf("after flush retain flags = %v, want [true false] (replay, then the live echo)", got)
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
