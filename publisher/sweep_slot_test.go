// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package publisher

import (
	"context"
	"runtime"
	"strings"
	"testing"
	"time"
)

// A Sweep whose context ends while another holds the snapshot slot gives
// up without leaving anything behind: no goroutine waits for the slot on
// its behalf, however many callers gave up.
func TestACancelledSlotWaiterLeavesNoGoroutine(t *testing.T) {
	r := New(newFake(), Config{Logger: discardLogger()})
	r.sweepSlot <- struct{}{}
	// Counted are the goroutines inside the runtime, not the process's:
	// NumGoroutine also counts what an earlier test is still winding
	// down, which flaked this on a CI runner (PR #67).
	base := r3cRuntimeGoroutines()
	for range 100 {
		ctx, cancel := context.WithTimeout(context.Background(), time.Microsecond)
		if _, err := r.Sweep(ctx, SweepRequest{SelfClaimed: true}); err == nil {
			t.Fatal("a sweep took a held slot")
		}
		cancel()
	}
	during := r3cRuntimeGoroutines()
	<-r.sweepSlot
	if during > base {
		t.Fatalf("runtime goroutines %d while the slot is held, %d before: cancelled waiters are parked", during, base)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := r.Sweep(ctx, SweepRequest{SelfClaimed: true, Window: time.Millisecond}); err != nil {
		t.Fatalf("the slot was not handed back: %v", err)
	}
}

// r3cRuntimeGoroutines counts the goroutines whose stack is inside a
// *Runtime method of this package.
func r3cRuntimeGoroutines() int {
	buf := make([]byte, 1<<20)
	for {
		n := runtime.Stack(buf, true)
		if n < len(buf) {
			buf = buf[:n]
			break
		}
		buf = make([]byte, 2*len(buf))
	}
	count := 0
	for _, g := range strings.Split(string(buf), "\n\n") {
		if strings.Contains(g, "go-hamqtt/publisher.(*Runtime).") {
			count++
		}
	}
	return count
}
