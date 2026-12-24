// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package publisher

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// Decision 74 (HQ-P2-bound-02): Stop drains what it accepted on the
// router's own budget, detached from the caller's context, then discards
// the rest and counts it. An ordinary stop within the budget still runs
// every accepted command; a full queue of slow handlers cannot hold Stop
// past budget + one handler. Before the fix a full queue (1 024 commands of
// 50 ms) held Stop for 51 s.
func TestStopDrainsOnABudget(t *testing.T) {
	t.Parallel()
	run := func(t *testing.T, cfg CommandConfig, commands int) (ran int64, dropped uint64, took time.Duration) {
		t.Helper()
		synctest.Test(t, func(t *testing.T) {
			b := newCmdBroker()
			cfg.Workers, cfg.Logger = 1, discardLogger()
			r := NewCommandRouter(b, cfg)
			var n atomic.Int64
			if err := r.Handle("dev/+/set", func(context.Context, Command) {
				n.Add(1)
				time.Sleep(50 * time.Millisecond)
			}); err != nil {
				t.Fatal(err)
			}
			if err := r.Start(context.Background()); err != nil {
				t.Fatal(err)
			}
			for range commands {
				b.fanout("dev/x/set", []byte("on"), false)
			}
			before := r.Dropped()
			// An already-ended context, as a shutdown path hands over.
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			start := time.Now()
			_ = r.Stop(ctx)
			took = time.Since(start)
			ran, dropped = n.Load(), r.Dropped()-before
		})
		return ran, dropped, took
	}

	t.Run("flood", func(t *testing.T) {
		t.Parallel()
		ran, dropped, took := run(t, CommandConfig{}, 1024)
		if took > DefaultCommandStopDrain+100*time.Millisecond {
			t.Errorf("Stop took %v, want at most the %v budget and one handler", took, DefaultCommandStopDrain)
		}
		if dropped == 0 || int64(dropped)+ran != 1024 {
			t.Errorf("ran %d + discarded %d, want 1024 with some discarded", ran, dropped)
		}
	})
	t.Run("ordinary stop finishes what it accepted", func(t *testing.T) {
		t.Parallel()
		ran, dropped, _ := run(t, CommandConfig{}, 20)
		if ran != 20 || dropped != 0 {
			t.Errorf("ran %d, discarded %d; want all 20 run with an ended caller context", ran, dropped)
		}
	})
	t.Run("negative budget drains everything", func(t *testing.T) {
		t.Parallel()
		ran, dropped, _ := run(t, CommandConfig{StopDrain: -1}, 200)
		if ran != 200 || dropped != 0 {
			t.Errorf("ran %d, discarded %d; want all 200", ran, dropped)
		}
	})
}
