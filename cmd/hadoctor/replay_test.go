// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors. Portions derived from Home Assistant Core, Copyright The Home Assistant Authors, Apache-2.0.
// core citations: 2026.12.2 (Home Assistant; TestCoreCitationsArePinned)

package main

import (
	"strings"
	"testing"
)

// kinds lists the kinds of a diagnosis list, in order.
func kinds(found []diagnosis) []string {
	out := make([]string, len(found))
	for i, d := range found {
		out[i] = d.kind
	}
	return out
}

// TestTheCaptureIsReplayed: a capture of live traffic (`mosquitto_sub -t '#'
// -W 5`, the source this tool's doc names) can carry a config and then its
// retraction or replacement on the same topic. The broker keeps the last
// one, and so does Home Assistant; the tool kept every one it read, and
// reported entities that no longer exist — and a form conflict exactly when
// a migration was done right.
func TestTheCaptureIsReplayed(t *testing.T) {
	t.Parallel()

	const perEntity = `{"topic":"homeassistant/sensor/n/o/config","payload":{"name":"x","unique_id":"u",` +
		`"state_topic":"dev/s","availability_topic":"dev/a"}}`
	const retraction = `{"topic":"homeassistant/sensor/n/o/config","payload":""}`

	t.Run("a retracted config declares nothing", func(t *testing.T) {
		t.Parallel()
		code, out, errOut := runCLI(t, nil, lines(perEntity, retraction, `{"topic":"other/x","payload":"1"}`))
		if code != 0 || out != "" {
			t.Errorf("exit %d, report:\n%s%s; want a clean run: the entity is gone", code, out, errOut)
		}
	})

	t.Run("a migration done right is no conflict", func(t *testing.T) {
		t.Parallel()
		code, out, errOut := runCLI(t, nil, lines(perEntity, retraction,
			`{"topic":"homeassistant/device/n/config","payload":{"dev":{"ids":["n"]},"o":{"name":"b"},`+
				`"cmps":{"o":{"p":"sensor","uniq_id":"u","stat_t":"dev/s","avty_t":"dev/a"}}}}`,
			`{"topic":"dev/s","payload":"1"}`, `{"topic":"dev/a","payload":"online"}`))
		if code != 0 || out != "" {
			t.Errorf("exit %d, report:\n%s%s; want a clean run: only the document is retained", code, out, errOut)
		}
	})

	t.Run("a replaced config declares only its last body", func(t *testing.T) {
		t.Parallel()
		c, err := load(strings.NewReader(lines(
			`{"topic":"homeassistant/sensor/n/o/config","payload":{"name":"x","unique_id":"u","state_topic":"dev/s"}}`,
			`{"topic":"homeassistant/sensor/n/o/config","payload":{"name":"x","unique_id":"u","state_topic":"dev/s2"}}`,
			`{"topic":"dev/s2","payload":"1"}`)), "homeassistant")
		if err != nil {
			t.Fatal(err)
		}
		if got := kinds(diagnose(c)); len(got) != 1 || got[0] != "no-availability" {
			t.Errorf("kinds = %v, want one no-availability and no dead state on the replaced topic", got)
		}
	})

	t.Run("a config that replaces a broken one clears it", func(t *testing.T) {
		t.Parallel()
		c, err := load(strings.NewReader(lines(
			`{"topic":"homeassistant/sensor/n/o/config","payload":"not json"}`,
			perEntity, `{"topic":"dev/s","payload":"1"}`, `{"topic":"dev/a","payload":"online"}`)), "homeassistant")
		if err != nil {
			t.Fatal(err)
		}
		if found := diagnose(c); len(found) != 0 {
			t.Errorf("found = %+v, want nothing: the broken payload was replaced", found)
		}
	})

	t.Run("a retracted marker is no orphan", func(t *testing.T) {
		t.Parallel()
		c, err := load(strings.NewReader(lines(unifiConfig, unifiTopics,
			`{"topic":"unifi/device/gone/state","payload":"online"}`,
			`{"topic":"unifi/device/gone/state","payload":""}`)), "homeassistant")
		if err != nil {
			t.Fatal(err)
		}
		if found := diagnose(c); len(found) != 0 {
			t.Errorf("found = %+v, want nothing: the marker was retracted", found)
		}
	})
}

// TestARetainedMigrationRequestIsNotAnEntity: Home Assistant reads a config
// payload of only `{"migrate_discovery": true}` (or its abbreviation) as a
// request to migrate the entity on that topic, not as an entity
// (components/mqtt/discovery.py:125-139). The tool counted it as an entity
// without availability.
func TestARetainedMigrationRequestIsNotAnEntity(t *testing.T) {
	t.Parallel()

	for _, payload := range []string{`{"migrate_discovery":true}`, `{"migr_discvry":true}`} {
		c, err := load(strings.NewReader(lines(
			`{"topic":"homeassistant/sensor/n/o/config","payload":`+payload+`}`,
			`{"topic":"other/x","payload":"1"}`)), "homeassistant")
		if err != nil {
			t.Fatal(err)
		}
		found := diagnose(c)
		if got := kinds(found); len(got) != 1 || got[0] != "migration-request" {
			t.Errorf("%s: kinds = %v, want one migration-request", payload, got)
		}
		if code := report(new(strings.Builder), found); code != 0 {
			t.Errorf("%s: exit %d, want 0: a migration request is advisory", payload, code)
		}
	}
}

// TestAFormConflictNeedsTheSamePlatform: Home Assistant's entity registry
// keys an entity by its platform and unique id
// (components/mqtt/entity.py:1896-1899), so a sensor and a binary sensor
// sharing a unique id across the two forms are two entities, not a
// conflict.
func TestAFormConflictNeedsTheSamePlatform(t *testing.T) {
	t.Parallel()

	c, err := load(strings.NewReader(lines(
		`{"topic":"homeassistant/sensor/n/o/config","payload":{"unique_id":"u","state_topic":"s","availability_topic":"a"}}`,
		`{"topic":"homeassistant/device/n/config","payload":{"device":{"identifiers":["n"]},"origin":{"name":"b"},`+
			`"components":{"b":{"platform":"binary_sensor","unique_id":"u","state_topic":"s","availability_topic":"a"}}}}`,
		`{"topic":"s","payload":"1"}`, `{"topic":"a","payload":"online"}`)), "homeassistant")
	if err != nil {
		t.Fatal(err)
	}
	if found := diagnose(c); len(found) != 0 {
		t.Errorf("found = %+v, want nothing", found)
	}
}
