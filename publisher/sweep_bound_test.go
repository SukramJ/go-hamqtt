// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package publisher

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

// TestSweepRetractFailuresAreLimited pins that a sweep whose retractions all
// fail writes a bounded number of warnings. The topics come from the
// broker's retained tree and the failures from its answers, so without the
// limiter one pass writes one line per retained config (HQ-P3-test-04).
func TestSweepRetractFailuresAreLimited(t *testing.T) {
	t.Parallel()
	f := newFake()
	for i := range floodN {
		f.seed(fmt.Sprintf("homeassistant/sensor/ccu_old%d/x/config", i), []byte(`{"old":1}`))
	}
	f.failPublish = func(topic string) error {
		if strings.HasPrefix(topic, "homeassistant/sensor/ccu_old") {
			return errors.New("refused")
		}
		return nil
	}
	log := &syncLog{}
	r := New(f, Config{Logger: slog.New(slog.NewTextHandler(log, &slog.HandlerOptions{Level: slog.LevelDebug}))})
	res, err := r.Sweep(context.Background(), SweepRequest{Owns: ownsNode("ccu_"), Window: testWindow})
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if len(res.Retracted) != 0 {
		t.Fatalf("retracted %d topics, want none", len(res.Retracted))
	}
	if got := countMsg(log.String(), "publisher.sweep.retract_failed"); got < 1 || got > floodLimit {
		t.Fatalf("%d failed retractions wrote %d warnings, want 1..%d", floodN, got, floodLimit)
	}
}

// r3cEmptyReplay is a transport whose broker replays an empty retained
// message for one topic on subscribe — a broker clearing it right now, or
// one that does not conform. The fake itself deletes a topic seeded empty,
// as a conforming broker does, so this is the only way to reach the sweep's
// empty-payload branch.
type r3cEmptyReplay struct {
	*fakeTransport
	topic string
}

func (e r3cEmptyReplay) Subscribe(ctx context.Context, filter string, qos byte, h Handler) error {
	if err := e.fakeTransport.Subscribe(ctx, filter, qos, h); err != nil {
		return err
	}
	if MatchFilter(filter, e.topic) {
		h(e.topic, nil, true)
	}
	return nil
}

// TestSweepLeavesAnEmptyRetainedReplayAlone pins that an empty retained
// message in the window is neither inspected nor retracted: the broker is
// already clearing that topic, and retracting it again is a message for
// nothing (HQ-P3 pre-merge PM-01).
func TestSweepLeavesAnEmptyRetainedReplayAlone(t *testing.T) {
	t.Parallel()
	f := newFake()
	f.seed("homeassistant/sensor/ccu_old/x/config", []byte(`{"old":1}`))
	tr := r3cEmptyReplay{fakeTransport: f, topic: "homeassistant/sensor/ccu_empty/x/config"}
	r := New(tr, Config{})
	res, err := r.Sweep(context.Background(), SweepRequest{Owns: ownsNode("ccu_"), Window: testWindow})
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if res.Inspected != 1 || len(res.Retracted) != 1 || res.Retracted[0] != "homeassistant/sensor/ccu_old/x/config" {
		t.Fatalf("inspected %d, retracted %v; want 1 and only the leftover", res.Inspected, res.Retracted)
	}
}
