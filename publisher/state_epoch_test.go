// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package publisher

import (
	"context"
	"sync"
	"testing"
)

// hookedPublish runs before inside Publish, synchronously, so a test can
// place a call exactly while a write is in flight.
type hookedPublish struct {
	*fakeTransport
	before func(topic string)
}

func (h *hookedPublish) Publish(ctx context.Context, topic string, payload []byte, qos byte, retain bool) error {
	if h.before != nil {
		h.before(topic)
	}
	return h.fakeTransport.Publish(ctx, topic, payload, qos, retain)
}

// A first write in flight across a Reset may have gone to the connection
// the reset is about; it settles ungated, so the same value goes out once
// more (HQ-P2-conc-102), on the envelope path and the status-object path
// alike. Before the fix the second publish was deduped.
func TestAStateWriteAcrossAResetIsNotGated(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	const topic = "bridge/dev/temp/state"
	for name, publish := range map[string]func(*StatePublisher) (bool, error){
		"envelope": func(p *StatePublisher) (bool, error) { return p.Publish(ctx, topic, []byte(`{"v":1}`)) },
		"status":   func(p *StatePublisher) (bool, error) { return p.PublishStatus(ctx, topic, Observation{Value: 1}) },
	} {
		f := &hookedPublish{fakeTransport: newFake()}
		p := NewStatePublisher(f, StateConfig{})
		var once sync.Once
		f.before = func(string) { once.Do(p.Reset) }
		if _, err := publish(p); err != nil {
			t.Fatal(err)
		}
		if sent, err := publish(p); err != nil || !sent {
			t.Errorf("%s: the value written across the reset was deduped (sent=%v, err=%v)", name, sent, err)
		}
	}
}

// A StateFor publisher shares the runtime's transport, so it follows a
// Generational transport's reconnect as the runtime does (HQ-P2-api-103):
// after the reconnect an unchanged value goes out once more.
func TestStateForFollowsTheGeneration(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newGenerationalFake()
	p := StateFor(New(f, Config{}), StateConfig{})
	const topic = "bridge/dev/temp/state"
	if _, err := p.Publish(ctx, topic, []byte(`{"v":1}`)); err != nil {
		t.Fatal(err)
	}
	if sent, _ := p.Publish(ctx, topic, []byte(`{"v":1}`)); sent {
		t.Fatal("an unchanged value was sent twice on one connection")
	}
	f.reconnect()
	if sent, err := p.Publish(ctx, topic, []byte(`{"v":1}`)); err != nil || !sent {
		t.Errorf("after a reconnect the unchanged value stayed deduped (sent=%v, err=%v)", sent, err)
	}
}
