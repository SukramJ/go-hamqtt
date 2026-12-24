// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package main

import (
	"io"
	"runtime"
	"strings"
	"testing"
)

// TestOneConfigLineCostsABoundedMultipleOfItsBytes: a config is decoded into
// a tree of Go maps and slices before it is checked, which costs many times
// its bytes. The tools refuse a config over their decode budget before
// decoding it, so one line costs a small multiple of its bytes, and the
// refusal is a blocking finding rather than a clean run.
//
// Not parallel: the heap counter is process-wide, and parallel tests start
// only after the sequential ones have finished.
func TestOneConfigLineCostsABoundedMultipleOfItsBytes(t *testing.T) {
	const head = `{"topic":"homeassistant/sensor/n/o/config","payload":` +
		`{"unique_id":"u","state_topic":"s","availability":[`
	lines := map[string]string{
		// Under the size cap, over the value budget.
		"many empty objects": head + strings.Repeat(`{},`, 300_000) + `{}]}}`,
		// Over the size cap.
		"many small objects": head + strings.Repeat(`{"t":"a"},`, 400_000) + `{"t":"a"}]}}`,
	}
	for name, line := range lines {
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		var out strings.Builder
		code := cli(nil, strings.NewReader(line+"\n"), &out, io.Discard)
		runtime.ReadMemStats(&after)

		if code != 1 || !strings.Contains(out.String(), "not checked") {
			t.Errorf("%s: exit %d, report %q; want the config refused as blocking", name, code, out.String())
		}
		// Reading the line copies it a few times (scanner, record,
		// payload); decoding it into maps costs tens of times more.
		if got, limit := after.TotalAlloc-before.TotalAlloc, uint64(10*len(line)); got > limit {
			t.Errorf("%s: %d bytes allocated for a %d-byte line, want at most %d", name, got, len(line), limit)
		}
	}
}
