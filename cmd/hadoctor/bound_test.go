// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package main

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

// frameFanOut is one device document with n components that inherit a
// frame-level availability list of k topics nobody publishes, plus one
// published topic outside the prefix so the capture is a full one.
func frameFanOut(n, k int) string {
	var b strings.Builder
	b.WriteString(`{"topic":"homeassistant/device/d/config","payload":{"device":{"identifiers":["d"]},"origin":{"name":"p"},"availability":[`)
	for i := range k {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"topic":"a/%d"}`, i)
	}
	b.WriteString(`],"components":{`)
	for i := range n {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `"c%d":{"platform":"sensor","unique_id":"u%d"}`, i, i)
	}
	b.WriteString("}}}\n")
	b.WriteString(`{"topic":"other/x","payload":"1"}` + "\n")
	return b.String()
}

// TestAFrameAvailabilityFanOutIsLinear: every component of a document
// inherits the frame's availability list, so the report is one line per
// distinct dead topic with the number of entities it gates — not one line
// per entity per topic, which grew with the product of the two and made one
// document of a few hundred kilobytes outlast any operator's patience.
func TestAFrameAvailabilityFanOutIsLinear(t *testing.T) {
	t.Parallel()

	const n, k = 400, 400
	c, err := load(strings.NewReader(frameFanOut(n, k)), "homeassistant")
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	found := diagnose(c)
	if len(found) > k+5 {
		t.Fatalf("%d diagnoses for %d dead topics, want one per topic", len(found), k)
	}
	if !strings.Contains(found[0].text, fmt.Sprintf("the %d entities it gates", n)) {
		t.Errorf("the diagnosis does not say how many entities the topic gates: %q", found[0].text)
	}
	var out bytes.Buffer
	if code := report(&out, found); code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	if lines := strings.Count(out.String(), "\n"); lines > k+10 {
		t.Errorf("%d report lines for %d dead topics", lines, k)
	}
}

// TestTheReportIsCapped: whatever fan-out a capture holds, the report
// prints a bounded number of diagnoses and says how many it left out; the
// counts per kind and the exit code still cover all of them.
func TestTheReportIsCapped(t *testing.T) {
	t.Parallel()

	found := make([]diagnosis, maxReported+7)
	for i := range found {
		found[i] = diagnosis{entity: fmt.Sprint(i), kind: "dead-state", text: "x"}
	}
	var out bytes.Buffer
	if code := report(&out, found); code != 1 {
		t.Errorf("exit %d", code)
	}
	if strings.Count(out.String(), "- [dead-state]") != maxReported ||
		!strings.Contains(out.String(), "… and 7 more") ||
		!strings.Contains(out.String(), fmt.Sprintf("dead-state           %d", maxReported+7)) {
		t.Errorf("report tail:\n%s", out.String()[max(0, out.Len()-300):])
	}
}

// FuzzHadoctor bounds the report by the capture: output bytes at most a
// constant times the input bytes plus a constant, whatever shape the
// capture has. A finding that fans out over the product of two input
// dimensions breaks it on a small input.
func FuzzHadoctor(f *testing.F) {
	f.Add([]byte(frameFanOut(3, 3)))
	f.Add([]byte(frameFanOut(60, 60))) // the product shape: red when the report fans out
	f.Add([]byte(lines(unifiConfig, unifiTopics)))
	f.Add([]byte(lines(mtecConfig, mtecState)))
	f.Add([]byte(`{"topic":"homeassistant/device/` + strings.Repeat("n", 200) + `/config","payload":{"availability":[{"topic":"a/1"},{"topic":"a/2"},{"topic":"a/3"}],"components":{"a":{"p":"sensor","uniq_id":"u"},"b":{"p":"sensor","uniq_id":"u"},"c":{"p":"sensor","uniq_id":"u"}}}}` + "\n" + `{"topic":"x","payload":"1"}`))
	f.Fuzz(func(t *testing.T, in []byte) {
		var out, errOut bytes.Buffer
		cli(nil, bytes.NewReader(in), &out, &errOut)
		if limit := 64*len(in) + 4096; out.Len() > limit {
			t.Fatalf("%d input bytes gave %d output bytes (limit %d)", len(in), out.Len(), limit)
		}
	})
}
