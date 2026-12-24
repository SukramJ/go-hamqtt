// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package main

import (
	"fmt"
	"strings"
	"testing"
)

// TestADiagnosisIsBounded: a form conflict named every topic of both forms,
// and a diagnosis quoting a topic from a body quoted all of it; a capture of
// many per-entity configs for one unique id gave one report line of more
// than a megabyte. A form conflict names the first few topics of each form
// and how many more there are, and a diagnosis prints at most maxText bytes.
func TestADiagnosisIsBounded(t *testing.T) {
	t.Parallel()

	const n = 50
	in := make([]string, 0, n+3)
	for i := range n {
		in = append(in, fmt.Sprintf(`{"topic":"homeassistant/sensor/n/o%d/config","payload":`+
			`{"unique_id":"u","state_topic":"s","availability_topic":"a"}}`, i))
	}
	in = append(in, `{"topic":"homeassistant/device/n/config","payload":{"device":{"identifiers":["n"]},`+
		`"origin":{"name":"b"},"components":{"c":{"platform":"sensor","unique_id":"u","state_topic":"s",`+
		`"availability_topic":"a"}}}}`,
		`{"topic":"s","payload":"1"}`, `{"topic":"a","payload":"online"}`)
	c, err := load(strings.NewReader(lines(in...)), "homeassistant")
	if err != nil {
		t.Fatal(err)
	}
	var conflict *diagnosis
	for _, d := range diagnose(c) {
		if d.kind == "form-conflict" {
			conflict = &d
		}
	}
	if conflict == nil {
		t.Fatal("no form conflict reported")
	}
	if got := strings.Count(conflict.text, "/config"); got > 2*maxLabels {
		t.Errorf("the form conflict names %d topics, want at most %d: %s", got, 2*maxLabels, conflict.text)
	}
	if !strings.Contains(conflict.text, fmt.Sprintf("and %d more", n-maxLabels)) {
		t.Errorf("the form conflict does not count the topics it left out: %s", conflict.text)
	}

	long := strings.Repeat("s", 100_000)
	code, out, _ := runCLI(t, nil, lines(
		`{"topic":"homeassistant/sensor/n/o/config","payload":{"unique_id":"u","state_topic":"`+long+`"}}`,
		`{"topic":"x","payload":"1"}`))
	if code != 1 {
		t.Errorf("long topic: exit %d, want 1", code)
	}
	for line := range strings.SplitSeq(out, "\n") {
		if len(line) > maxText+maxLabel+32 {
			t.Errorf("a report line of %d bytes: %.200s…", len(line), line)
		}
	}
}
