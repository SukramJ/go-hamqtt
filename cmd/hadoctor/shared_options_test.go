// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.
// core citations: 2026.12.2 (Home Assistant; TestCoreCitationsArePinned)

package main

import (
	"strings"
	"testing"
)

// A component inherits the document's shared state topic, also through its
// own topic base (components/mqtt/discovery.py:395-418, :683, :735 at
// 2026.12.2), so a shared state topic nothing publishes is a dead state
// topic of that component (HQ-P2-tool-52: before the fix hadoctor saw no
// state topic and reported nothing).
func TestAnInheritedStateTopicIsJudged(t *testing.T) {
	t.Parallel()
	for name, doc := range map[string]string{
		"shared":           `{"stat_t":"dev/s","avty_t":"dev/a","dev":{"ids":["n"]},"o":{"name":"b"},"cmps":{"t":{"p":"sensor","uniq_id":"u"}}}`,
		"through the base": `{"stat_t":"~/s","avty_t":"dev/a","dev":{"ids":["n"]},"o":{"name":"b"},"cmps":{"t":{"p":"sensor","uniq_id":"u","~":"dev"}}}`,
	} {
		c, err := load(strings.NewReader(lines(
			`{"topic":"homeassistant/device/n/config","payload":`+doc+`}`,
			`{"topic":"dev/a","payload":"online"}`)), "homeassistant")
		if err != nil {
			t.Fatalf("%s: load: %v", name, err)
		}
		found := diagnose(c)
		if len(found) != 1 || found[0].kind != "dead-state" || !strings.Contains(found[0].text, "dev/s") {
			t.Errorf("%s: found = %+v, want the inherited state topic dev/s dead", name, found)
		}
	}
}

// A document Home Assistant refuses whole creates no entity: hadoctor
// reports it as malformed and judges none of its components (pre-merge N7).
func TestARefusedDocumentHasNoEntities(t *testing.T) {
	t.Parallel()
	c, err := load(strings.NewReader(lines(
		`{"topic":"homeassistant/device/n/config","payload":{"dev":{"ids":["n"]},"cmps":{"t":{"p":"sensor","uniq_id":"u","stat_t":"dead"}}}}`)),
		"homeassistant")
	if err != nil {
		t.Fatal(err)
	}
	found := diagnose(c)
	if c.entities != 0 || len(found) != 1 || found[0].kind != "malformed-config" {
		t.Errorf("entities = %d, found = %+v; want no entity and one malformed-config", c.entities, found)
	}
}
