// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors. Portions derived from Home Assistant Core, Copyright The Home Assistant Authors, Apache-2.0.

package publisher

import (
	"context"
	"strconv"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// slowPublishFake spends delay of virtual time on every publish and sums it.
type slowPublishFake struct {
	*fakeTransport
	delay time.Duration
	busy  atomic.Int64
}

func (s *slowPublishFake) Publish(ctx context.Context, topic string, payload []byte, qos byte, retain bool) error {
	time.Sleep(s.delay)
	s.busy.Add(int64(s.delay))
	return s.fakeTransport.Publish(ctx, topic, payload, qos, retain)
}

// The birth cooldown runs from the end of a replay: a replay that outlasts
// the cooldown is still followed by a full cooldown, so one birth per
// cooldown cannot keep the publish path replaying back to back. Here a
// replay takes 20 s against the default 10 s cooldown; the replay's share of
// two minutes must stay near 20/(20+10). A cooldown that ran from the start
// of the replay would keep the path busy for all 120 s.
func TestBirthReplayRestsForTheCooldown(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newFake()
		s := &slowPublishFake{fakeTransport: f}
		r := New(s, Config{Logger: discardLogger()})
		ctx := context.Background()
		const configs = 4000
		for k := range configs {
			if _, err := r.Publish(ctx, "homeassistant/sensor/n/o"+strconv.Itoa(k)+"/config", []byte(`{"a":1}`)); err != nil {
				t.Fatal(err)
			}
		}
		s.delay = 5 * time.Millisecond // a replay: 4 000 × 5 ms = 20 s
		s.busy.Store(0)
		if err := r.WatchBirth(ctx); err != nil {
			t.Fatal(err)
		}
		const span = 120 * time.Second
		for start := time.Now(); time.Since(start) < span; {
			_ = f.Publish(ctx, DefaultBirthTopic, []byte("online"), 0, false)
			time.Sleep(DefaultBirthCooldown)
		}
		r.Close()
		busy := time.Duration(s.busy.Load())
		if limit := span * 20 / 30 * 11 / 10; busy > limit {
			t.Errorf("publish path busy %v of %v, want at most %v (replay / (replay + cooldown) plus slack)", busy, span, limit)
		}
	})
}

// Config.BirthPayload is trimmed as the received payload is, and a blank one
// is the default: a configured "online\n" must still match Home Assistant's
// "online".
func TestBirthPayloadIsComparedTrimmed(t *testing.T) {
	t.Parallel()
	for _, configured := range []string{"online\n", " online", "   "} {
		r := New(newFake(), Config{BirthPayload: configured})
		if r.cfg.BirthPayload != "online" {
			t.Errorf("BirthPayload %q became %q, want online", configured, r.cfg.BirthPayload)
		}
	}
}
