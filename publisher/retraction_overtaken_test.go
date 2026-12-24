// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package publisher

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
)

// A retraction overtaken by a newer write of the same topic — the newer
// write reaches the broker first, or fails — leaves the broker empty; the
// runtime keeps the memo and claims the newer write recorded but opens the
// gate, so the next identical publish goes out (pre-merge P2-M1: red on the
// branch before the fix, `sent=false`).
func TestARetractionOvertakenByANewerPublishOpensTheGate(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := &writeHookTransport{fakeTransport: newFake()}
	r := New(f, Config{})
	topic := "homeassistant/sensor/x/y/config"
	var fired atomic.Bool
	f.before = func(tp string, payload []byte) error {
		if tp == topic && len(payload) == 0 && fired.CompareAndSwap(false, true) {
			if _, err := r.Publish(ctx, topic, []byte(`{"a":1}`)); err != nil {
				t.Errorf("publish: %v", err)
			}
		}
		return nil
	}
	if err := r.Retract(ctx, topic); err != nil {
		t.Fatal(err)
	}
	f.before = nil
	if f.holds(topic) {
		t.Fatal("fixture: broker should be empty")
	}
	sent, err := r.Publish(ctx, topic, []byte(`{"a":1}`))
	if err != nil || !sent {
		t.Errorf("republish sent=%v err=%v: broker empty, runtime still gates the payload", sent, err)
	}
}

// The same with the newer write failing beside the retraction.
func TestAFailedPublishBesideARetractionOpensTheGate(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := &writeHookTransport{fakeTransport: newFake()}
	r := New(f, Config{})
	topic := "homeassistant/sensor/x/y/config"
	if _, err := r.Publish(ctx, topic, []byte(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	var fired atomic.Bool
	f.before = func(tp string, payload []byte) error {
		if tp == topic && len(payload) == 0 && fired.CompareAndSwap(false, true) {
			f.before = nil
			f.before = func(tp string, payload []byte) error {
				if len(payload) > 0 {
					return errors.New("down")
				}
				return nil
			}
			_, _ = r.Publish(ctx, topic, []byte(`{"a":2}`))
			f.before = nil
		}
		return nil
	}
	if err := r.Retract(ctx, topic); err != nil {
		t.Fatal(err)
	}
	if f.holds(topic) {
		t.Fatal("fixture: broker should be empty")
	}
	sent, err := r.Publish(ctx, topic, []byte(`{"a":1}`))
	if err != nil || !sent {
		t.Errorf("republish sent=%v err=%v: retraction did not settle after a failed newer write", sent, err)
	}
}
