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

// TestATopicBaseIsExpandedBeforeTopicsAreRead: Home Assistant substitutes
// the `~` topic base and expands abbreviated keys before it reads a topic.
// Read literally, such a config named topics nobody publishes, and the tool
// reported dead topics that were in the capture.
func TestATopicBaseIsExpandedBeforeTopicsAreRead(t *testing.T) {
	t.Parallel()

	in := lines(
		`{"topic":"homeassistant/switch/tas/power/config","payload":{"~":"tas/","uniq_id":"tas_power","stat_t":"~stat/POWER","cmd_t":"~cmnd/POWER","avty_t":"~tele/LWT"}}`,
		`{"topic":"tas/stat/POWER","payload":"ON"}`,
		`{"topic":"tas/tele/LWT","payload":"Online"}`,
	)
	code, out, errOut := runCLI(t, nil, in)
	if code != 0 || out != "" {
		t.Errorf("exit %d, stdout %q, stderr %q; want a clean report", code, out, errOut)
	}
}

// TestAChildDevicesComponentIsDeclared: a child device's components are
// entities of the document, so their dead topics are the operator's problem
// as much as the parent's.
func TestAChildDevicesComponentIsDeclared(t *testing.T) {
	t.Parallel()

	in := lines(
		`{"topic":"homeassistant/device/hub/config","payload":{"device":{"identifiers":["hub"]},"origin":{"name":"x"},"availability":[{"topic":"hub/status"}],"components":{},"child_devices":[{"identifiers":["kid"],"components":{"t":{"platform":"sensor","unique_id":"kid_t","state_topic":"hub/kid/t"}}}]}}`,
		`{"topic":"hub/status","payload":"online"}`,
	)
	c, err := load(strings.NewReader(in), "homeassistant")
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	found := diagnose(c)
	if len(found) != 1 || found[0].kind != "dead-state" || found[0].entity != "hub/kid/t" {
		t.Errorf("found = %+v, want the child's dead state topic", found)
	}
}

// TestAConfigHomeAssistantNeverReadsIsReported: a config on a topic outside
// the matcher creates no entity, so its topics depend on nothing and its
// absence from Home Assistant is the only finding.
func TestAConfigHomeAssistantNeverReadsIsReported(t *testing.T) {
	t.Parallel()

	in := lines(
		`{"topic":"homeassistant/sensor/aa:bb/temp/config","payload":{"unique_id":"u","state_topic":"x/y","availability_topic":"x/s"}}`,
		`{"topic":"x/y","payload":"1"}`,
		`{"topic":"x/s","payload":"online"}`,
	)
	code, out, _ := runCLI(t, nil, in)
	if code != 1 || !strings.Contains(out, "[ignored-config] aa:bb/temp: Home Assistant ignores this topic") {
		t.Errorf("exit %d, report:\n%s", code, out)
	}
}

// TestPositionalArgumentsAreRefused: the capture is read from stdin only,
// and a file name used to be ignored silently.
func TestPositionalArgumentsAreRefused(t *testing.T) {
	t.Parallel()

	code, out, errOut := runCLI(t, []string{"capture.ndjson"}, lines(unifiConfig, unifiTopics))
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

// TestALaterRetractionClearsATopic: in a capture of live traffic a topic can
// carry a value and then be retracted; what Home Assistant sees at the end
// is the retraction, so the topic is dead.
func TestALaterRetractionClearsATopic(t *testing.T) {
	t.Parallel()

	c, err := load(strings.NewReader(lines(unifiConfig, unifiTopics,
		`{"topic":"unifi/device/ap/state","payload":""}`)), "homeassistant")
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	found := diagnose(c)
	if len(found) != 1 || found[0].kind != "dead-availability" {
		t.Errorf("found = %+v, want the retracted availability topic", found)
	}
}
