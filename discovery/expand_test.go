// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors. Portions derived from Home Assistant Core, Copyright The Home Assistant Authors, Apache-2.0.
// core citations: 2026.12.2 (Home Assistant; TestCoreCitationsArePinned)

package discovery

import (
	"reflect"
	"testing"

	hacatalog "sukramj.dev/go-ha-catalog"
)

// Every abbreviation the catalog carries is expanded at the place core expands
// it (components/mqtt/discovery.py:195-263). The test walks the catalog, so an
// abbreviation a future snapshot adds is covered on the bump.
func TestExpandBodyCoversEveryCatalogAbbreviation(t *testing.T) {
	m, err := hacatalog.LoadMQTT()
	if err != nil {
		t.Fatal(err)
	}
	for short, long := range m.Abbreviations {
		got := ExpandBody(map[string]any{short: "v"}, false)
		if got[long] != "v" || (short != long && got[short] != nil) {
			t.Errorf("top level %q: got %v, want %q", short, got, long)
		}
		doc := ExpandBody(map[string]any{"cmps": map[string]any{"a": map[string]any{short: "v"}}}, true)
		comp := doc["components"].(map[string]any)["a"].(map[string]any)
		if comp[long] != "v" {
			t.Errorf("component %q: got %v, want %q", short, comp, long)
		}
	}
	for short, long := range m.DeviceAbbreviations {
		got := ExpandBody(map[string]any{"dev": map[string]any{short: "v"}}, false)
		if d := got["device"].(map[string]any); d[long] != "v" {
			t.Errorf("device %q: got %v, want %q", short, d, long)
		}
	}
	for short, long := range m.OriginAbbreviations {
		got := ExpandBody(map[string]any{"o": map[string]any{short: "v"}}, false)
		if o := got["origin"].(map[string]any); o[long] != "v" {
			t.Errorf("origin %q: got %v, want %q", short, o, long)
		}
	}
}

// The topic base follows core (components/mqtt/discovery.py:267-286): both ends
// of a `…topic` value, availability topics, the key removed; a document's own
// `~` is not applied (core applies it per component, and `~` is not a shared
// option).
func TestExpandBodyTopicBase(t *testing.T) {
	in := map[string]any{
		"~":      "home/dev",
		"stat_t": "~/state",
		"cmd_t":  "set/~",
		"name":   "~/not-a-topic",
		"avty":   []any{map[string]any{"t": "~/avail"}},
	}
	got := ExpandBody(in, false)
	want := map[string]any{
		"state_topic":   "home/dev/state",
		"command_topic": "set/home/dev",
		"name":          "~/not-a-topic",
		"availability":  []any{map[string]any{"topic": "home/dev/avail"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v\nwant %v", got, want)
	}
	if _, ok := in["stat_t"]; !ok {
		t.Fatal("the input was modified")
	}

	doc := ExpandBody(map[string]any{
		"~":    "base",
		"cmps": map[string]any{"a": map[string]any{"p": "sensor", "~": "c", "stat_t": "~/s"}, "b": map[string]any{"p": "sensor", "stat_t": "~/s"}},
	}, true)
	comps := doc["components"].(map[string]any)
	if s := comps["a"].(map[string]any)["state_topic"]; s != "c/s" {
		t.Errorf("component with its own base: %v", s)
	}
	if s := comps["b"].(map[string]any)["state_topic"]; s != "~/s" {
		t.Errorf("document base must not reach a component: %v", s)
	}
	if doc["~"] != "base" {
		t.Errorf("document level ~ is kept as core keeps it: %v", doc["~"])
	}

	child := ExpandBody(map[string]any{
		"child_devices": []any{map[string]any{"ids": []any{"c1"}, "cmps": map[string]any{"x": map[string]any{"p": "sensor", "~": "kid", "stat_t": "~/s"}}}},
	}, true)
	kids := child["child_devices"].([]any)[0].(map[string]any)["components"].(map[string]any)
	if s := kids["x"].(map[string]any)["state_topic"]; s != "kid/s" {
		t.Errorf("a child device's component keeps its ~: %v", s)
	}
}
