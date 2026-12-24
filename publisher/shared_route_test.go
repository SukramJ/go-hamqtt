// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package publisher

import (
	"context"
	"sync"
	"testing"
)

// noLocalRecorder is the fake transport with the No Local capability,
// recording which filters went out through it.
type noLocalRecorder struct {
	*fakeTransport
	mu      sync.Mutex
	noLocal []string
}

func (n *noLocalRecorder) SubscribeNoLocal(ctx context.Context, filter string, qos byte, h Handler) error {
	n.mu.Lock()
	n.noLocal = append(n.noLocal, filter)
	n.mu.Unlock()
	return n.Subscribe(ctx, filter, qos, h)
}

// TestRouterSubscribesASharedRouteWithoutNoLocal: the router asks for No
// Local on every other route, never on a shared one (HQ-P1-api-07).
func TestRouterSubscribesASharedRouteWithoutNoLocal(t *testing.T) {
	t.Parallel()
	tr := &noLocalRecorder{fakeTransport: newFake()}
	r := NewCommandRouter(tr, CommandConfig{})
	for _, f := range []string{"$share/g/a/+/set", "b/+/set"} {
		if err := r.Handle(f, func(context.Context, Command) {}); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	if err := r.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Stop(ctx) }()
	tr.mu.Lock()
	defer tr.mu.Unlock()
	if len(tr.noLocal) != 1 || tr.noLocal[0] != "b/+/set" {
		t.Errorf("No Local requested for %q, want only b/+/set", tr.noLocal)
	}
}
