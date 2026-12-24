// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors. Portions derived from Home Assistant Core, Copyright The Home Assistant Authors, Apache-2.0.

package main

import (
	"strings"
	"testing"
)

// runCLI is cli over a capture string, returning exit code, stdout and stderr.
func runCLI(t *testing.T, args []string, in string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut strings.Builder
	code = cli(args, strings.NewReader(in), &out, &errOut)
	return code, out.String(), errOut.String()
}

// TestAnAbbreviatedConfigIsExpandedFirst: Home Assistant accepts abbreviated
// keys and the `~` topic base on the wire. Read literally, such a config has
// no unique_id and no state topic, and the tool failed a capture Home
// Assistant reads without complaint.
func TestAnAbbreviatedConfigIsExpandedFirst(t *testing.T) {
	t.Parallel()

	const in = `{"topic":"homeassistant/sensor/esp/temp/config","payload":{"~":"esp/temp","name":"T","uniq_id":"esp_temp","stat_t":"~/state","avty_t":"esp/status","dev":{"ids":["esp"],"name":"ESP"}}}`
	code, out, _ := runCLI(t, nil, in)
	if code != 0 || !strings.Contains(out, "1 payload(s) checked, 0 blocking, 0 advisory") {
		t.Errorf("exit %d, report:\n%s", code, out)
	}
}

// TestAnAbbreviatedDocumentIsExpandedFirst: the device document has
// abbreviations of its own (`dev`, `o`, `cmps`, `p`), and without them the
// document read as one with no components at all.
func TestAnAbbreviatedDocumentIsExpandedFirst(t *testing.T) {
	t.Parallel()

	const in = `{"topic":"homeassistant/device/esp/config","payload":{"dev":{"ids":["esp"],"name":"ESP"},"o":{"name":"esphome"},"cmps":{"t":{"p":"sensor","~":"esp/t","uniq_id":"esp_t","stat_t":"~/state"}}}}`
	code, out, _ := runCLI(t, nil, in)
	if code != 0 || !strings.Contains(out, "1 payload(s) checked, 0 blocking, 0 advisory") {
		t.Errorf("exit %d, report:\n%s", code, out)
	}
}

// TestAChildDevicesComponentIsChecked: Home Assistant creates the
// components listed under a document's child_devices as entities of that
// document, so a broken one there is as broken as one under components —
// and was not looked at.
func TestAChildDevicesComponentIsChecked(t *testing.T) {
	t.Parallel()

	const in = `{"topic":"homeassistant/device/hub/config","payload":{"device":{"identifiers":["hub"],"name":"Hub"},"origin":{"name":"x"},"components":{"ok":{"platform":"sensor","unique_id":"hub_ok","state_topic":"hub/ok"}},"child_devices":[{"identifiers":["kid"],"components":{"bad":{"platform":"sensor","unique_id":"kid_bad","state_topic":"hub/kid/bad","device_class":"nonsense"}}}]}}`
	code, out, _ := runCLI(t, nil, in)
	if code != 1 {
		t.Errorf("exit %d, want 1; report:\n%s", code, out)
	}
	if !strings.Contains(out, "hub/kid/bad:") {
		t.Errorf("the child's component is not named as <node>/<child>/<key>:\n%s", out)
	}
}

// TestAConfigHomeAssistantNeverReadsIsBlocking: a node id outside the
// topic matcher's class (a MAC with colons, a dotted serial) makes Home
// Assistant ignore the config, so the entity does not exist however valid
// its body is. One finding saying so, rather than a clean bill of health.
func TestAConfigHomeAssistantNeverReadsIsBlocking(t *testing.T) {
	t.Parallel()

	const in = `{"topic":"homeassistant/sensor/aa:bb.cc/temp/config","payload":{"unique_id":"u","state_topic":"x/y"}}`
	code, out, _ := runCLI(t, nil, in)
	if code != 1 {
		t.Errorf("exit %d, want 1; report:\n%s", code, out)
	}
	if strings.Count(out, "\n- ") != 0 || !strings.Contains(out, "- aa:bb.cc/temp: Home Assistant ignores this topic") {
		t.Errorf("want exactly the one ignored-topic finding:\n%s", out)
	}
	if !strings.Contains(out, "1 blocking, 0 advisory") {
		t.Errorf("summary:\n%s", out)
	}
}

// TestPositionalArgumentsAreRefused: hacheck reads stdin only. A file name
// on the command line used to be ignored, so `hacheck capture.ndjson` with
// stdin from /dev/null passed green having read nothing.
func TestPositionalArgumentsAreRefused(t *testing.T) {
	t.Parallel()

	code, out, errOut := runCLI(t, []string{"capture.ndjson"}, "")
	if code != 2 || out != "" || !strings.Contains(errOut, "usage") {
		t.Errorf("exit %d, stdout %q, stderr %q; want 2 and a usage line", code, out, errOut)
	}
}

// TestHelpExitsZero: asking for help is not an error.
func TestHelpExitsZero(t *testing.T) {
	t.Parallel()

	if code, _, errOut := runCLI(t, []string{"-h"}, ""); code != 0 || !strings.Contains(errOut, "-prefix") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}

// TestABlankConfigIsAFinding: only an empty payload retracts a config. A
// payload of spaces is one Home Assistant cannot parse, and was counted as
// a retraction with no finding.
func TestABlankConfigIsAFinding(t *testing.T) {
	t.Parallel()

	for _, payload := range []string{`"  "`, `"null"`} {
		code, out, _ := runCLI(t, nil, `{"topic":"homeassistant/sensor/n/o/config","payload":`+payload+`}`)
		if code != 1 || !strings.Contains(out, "1 blocking") {
			t.Errorf("%s: exit %d, report:\n%s", payload, code, out)
		}
	}
}
