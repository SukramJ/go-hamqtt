// SPDX-License-Identifier: MIT
// Copyright (C) 2026 go-hamqtt authors.

package publisher

import (
	"context"
	"runtime"
	"testing"
	"time"
)

// A Sweep whose context ends while another holds the snapshot slot gives
// up without leaving anything behind: no goroutine waits for the slot on
// its behalf, however many callers gave up.
func TestACancelledSlotWaiterLeavesNoGoroutine(t *testing.T) {
	r := New(newFake(), Config{Logger: discardLogger()})
	r.sweepSlot <- struct{}{}
	base := runtime.NumGoroutine()
	for range 100 {
		ctx, cancel := context.WithTimeout(context.Background(), time.Microsecond)
		if _, err := r.Sweep(ctx, SweepRequest{SelfClaimed: true}); err == nil {
			t.Fatal("a sweep took a held slot")
		}
		cancel()
	}
	during := runtime.NumGoroutine()
	<-r.sweepSlot
	if during > base {
		t.Fatalf("goroutines %d while the slot is held, %d before: cancelled waiters are parked", during, base)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := r.Sweep(ctx, SweepRequest{SelfClaimed: true, Window: time.Millisecond}); err != nil {
		t.Fatalf("the slot was not handed back: %v", err)
	}
}
