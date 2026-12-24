// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package main

import (
	"strings"
	"testing"
)

// TestTheReportOfOneRecordIsBounded: the per-entity cap bounded the lines
// about one entity, but not how many entities of one record were reported,
// nor the length of a finding that quotes a value from the body. A capture
// of a few megabytes produced a report of tens of megabytes — one line of
// four megabytes for one long value. A record prints at most maxPerRecord
// lines, a finding at most maxText bytes of text, and the summary still
// counts every finding.
func TestTheReportOfOneRecordIsBounded(t *testing.T) {
	t.Parallel()

	const n = 1000
	code, out, _ := runCLI(t, nil, string(longNodeDocument(10, n))+"\n")
	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	printed := strings.Count(out, "\n- ") + strings.Count(out, "\n~ ")
	if strings.HasPrefix(out, "- ") || strings.HasPrefix(out, "~ ") {
		printed++
	}
	if printed > maxPerRecord {
		t.Errorf("%d findings printed for one record, want at most %d", printed, maxPerRecord)
	}
	if !strings.Contains(out, "more finding(s) in this record") {
		t.Errorf("the report does not say how many it left out:\n%s", out[max(0, len(out)-400):])
	}

	long := `{"topic":"homeassistant/sensor/n/a/config","payload":{"unique_id":"a","state_topic":"x",` +
		`"availability_topic":"y","device_class":"` + strings.Repeat("x", 100_000) + `"}}`
	code, out, _ = runCLI(t, nil, long+"\n")
	if code != 1 {
		t.Errorf("long value: exit %d, want 1", code)
	}
	for line := range strings.SplitSeq(out, "\n") {
		if len(line) > maxText+maxLabel+16 {
			t.Errorf("a report line of %d bytes: %.200s…", len(line), line)
		}
	}
}
