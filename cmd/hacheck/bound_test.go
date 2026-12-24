// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"
)

// TestFindingsAreStreamed: a finding is printed when its record is read, not
// kept until the capture ends. Keeping them all held about nine times the
// capture on the heap; a report that arrives as the capture is read also
// shows progress on a long one.
func TestFindingsAreStreamed(t *testing.T) {
	t.Parallel()

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan int, 1)
	go func() {
		done <- cli(nil, inR, outW, io.Discard)
		_ = outW.Close()
	}()
	go func() {
		_, _ = io.WriteString(inW, `{"topic":"homeassistant/sensor/n/a/config","payload":{"unique_id":"a","state_topic":"x","object_id":"o"}}`+"\n")
	}()

	first := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(outR).ReadString('\n')
		first <- line
		_, _ = io.Copy(io.Discard, outR)
	}()
	select {
	case line := <-first:
		if !strings.Contains(line, "object_id") {
			t.Errorf("first line = %q", line)
		}
	case <-time.After(5 * time.Second):
		t.Error("no finding printed while the capture was still open")
	}
	_ = inW.Close()
	if code := <-done; code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
}

// TestFindingsPerEntityAreCapped: one config can carry thousands of
// findings of one kind; the report prints the first ones and how many it
// left out, and the summary still counts all of them.
func TestFindingsPerEntityAreCapped(t *testing.T) {
	t.Parallel()

	var b strings.Builder
	b.WriteString(`{"topic":"homeassistant/sensor/n/a/config","payload":{"unique_id":"a","state_topic":"x","availability":[`)
	const k = 200
	for i := range k {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"topic":"homeassistant/x/%d"}`, i)
	}
	b.WriteString("]}}\n")
	code, out, _ := runCLI(t, nil, b.String())
	if code != 0 {
		t.Errorf("exit %d", code)
	}
	if got := strings.Count(out, "\n~ ") + 1; got > maxPerEntity+1 {
		t.Errorf("%d findings printed, want at most %d", got, maxPerEntity)
	}
	if !strings.Contains(out, fmt.Sprintf("… and %d more", k-maxPerEntity)) ||
		!strings.Contains(out, fmt.Sprintf("0 blocking, %d advisory", k)) {
		t.Errorf("report:\n%s", out[max(0, len(out)-400):])
	}
}

// FuzzHacheck bounds the report by the capture: output bytes at most a
// constant times the input bytes plus a constant, whatever shape the
// capture has.
func FuzzHacheck(f *testing.F) {
	f.Add([]byte(`{"topic":"homeassistant/sensor/n/a/config","payload":{"unique_id":"a","state_topic":"x","object_id":"o"}}`))
	f.Add([]byte(`{"topic":"homeassistant/device/` + strings.Repeat("n", 300) + `/config","payload":{"availability":[{"topic":"homeassistant/1"},{"topic":"homeassistant/2"}],"components":{"a":{"p":"sensor","x":1},"b":{"p":"sensor","y":1},"c":{"p":"sensor","z":1}}}}`))
	f.Add([]byte(`{"topic":"homeassistant/sensor/n/a/config","payload":"  "}`))
	f.Add(longNodeDocument(4000, 300)) // a long label repeated on every finding
	f.Fuzz(func(t *testing.T, in []byte) {
		var out bytes.Buffer
		cli(nil, bytes.NewReader(in), &out, io.Discard)
		if limit := 64*len(in) + 4096; out.Len() > limit {
			t.Fatalf("%d input bytes gave %d output bytes (limit %d)", len(in), out.Len(), limit)
		}
	})
}

// longNodeDocument is one device document whose node id is nodeLen bytes,
// with n components that each carry an unknown key.
func longNodeDocument(nodeLen, n int) []byte {
	var b strings.Builder
	b.WriteString(`{"topic":"homeassistant/device/` + strings.Repeat("n", nodeLen) + `/config","payload":{"components":{`)
	for i := range n {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `"c%d":{"p":"sensor","q%d":1}`, i, i)
	}
	b.WriteString("}}}")
	return []byte(b.String())
}
