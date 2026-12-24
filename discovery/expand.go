// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors. Portions derived from Home Assistant Core, Copyright The Home Assistant Authors, Apache-2.0.
// core citations: 2026.12.3 (Home Assistant; TestCoreCitationsArePinned)

// Structure: parallel to homeassistant/components/mqtt/discovery.py (Home Assistant Core) — which key wins
// depends on the order of the replacements, so each step has its counterpart.

package discovery

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	hacatalog "sukramj.dev/go-ha-catalog"
)

// topicBase is core's TOPIC_BASE key, `~`.
const topicBase = "~"

// ExpandBody returns a copy of a received discovery body with the
// abbreviated keys and the `~` topic base expanded the way Home Assistant
// expands them before its schema sees the body. Home Assistant accepts
// either form on the wire; [ValidateBody], [Inspect] and [Contain] read keys
// literally, so a body captured from a third-party publisher (ESPHome,
// Tasmota and others abbreviate) is expanded first.
//
// document says whether body is a device document (`device/…/config`) or a
// per-entity config. The abbreviations follow core
// `components/mqtt/discovery.py:195-264` at 2026.12.3: the top level and its
// `availability` entries; then — for an entity config and a document alike —
// `origin`, `device` and its `child_device`, every `child_devices` entry,
// and each component of `components` (top level and availability only). The
// tables are go-ha-catalog's ([hacatalog.MQTT].Abbreviations,
// DeviceAbbreviations, OriginAbbreviations). The topic base follows
// `:267-288`: for an entity config on the body, for a document on each
// component, child devices' components included, never on the document's own level (core applies it to the
// per-component configs it builds, `:735-736`, and `~` is not a shared
// option).
//
// A short key wins over its long form when both are present, as in core.
// The input is not modified. Only the maps the expansion rewrites are
// copied; every other value (an unknown key's subtree, a list of options)
// is shared with the input. If the
// catalog cannot be read the copy is returned unexpanded.
func ExpandBody(body map[string]any, document bool) map[string]any {
	if body == nil {
		return nil
	}
	t, err := loadCatalog()
	if err != nil {
		out, _ := copyJSON(body).(map[string]any)
		return out
	}
	out := copyExpandable(body, t.mqtt)
	m := t.mqtt
	expandAll(out, m, false)
	if !document {
		if _, ok := out[topicBase]; ok {
			replaceTopicBase(out)
		}
		return out
	}
	// Core flattens the components of the document and of every child
	// device into one list and replaces the topic base on each
	// (`discovery.py:636-652`, `:735-736` at 2026.12.3).
	baseEach(out)
	for _, c := range ensureList(out["child_devices"]) {
		if child, ok := c.(map[string]any); ok {
			baseEach(child)
		}
	}
	return out
}

// baseEach replaces the topic base in each component of p's `components`.
func baseEach(p map[string]any) {
	comps, ok := p["components"].(map[string]any)
	if !ok {
		return
	}
	for _, c := range comps {
		if comp, ok := c.(map[string]any); ok {
			if _, ok := comp[topicBase]; ok {
				replaceTopicBase(comp)
			}
		}
	}
}

// expandAll is core's _replace_all_abbreviations.
func expandAll(p map[string]any, m hacatalog.MQTT, componentOnly bool) {
	expandKeys(p, m.Abbreviations)
	for _, a := range ensureList(p["availability"]) {
		if am, ok := a.(map[string]any); ok {
			expandKeys(am, m.Abbreviations)
		}
	}
	if componentOnly {
		return
	}
	if o, ok := p["origin"].(map[string]any); ok {
		expandKeys(o, m.OriginAbbreviations)
	}
	if d, ok := p["device"].(map[string]any); ok {
		expandKeys(d, m.DeviceAbbreviations)
		if cd, ok := d["child_device"].(map[string]any); ok {
			expandKeys(cd, m.DeviceAbbreviations)
		}
	}
	for _, c := range ensureList(p["child_devices"]) {
		child, ok := c.(map[string]any)
		if !ok {
			continue
		}
		expandKeys(child, m.DeviceAbbreviations)
		expandKeys(child, m.Abbreviations)
		expandComponents(child, m)
	}
	expandComponents(p, m)
}

// expandComponents is core's _replace_component_abbreviations.
func expandComponents(p map[string]any, m hacatalog.MQTT) {
	comps, ok := p["components"].(map[string]any)
	if !ok {
		return
	}
	for _, c := range comps {
		if comp, ok := c.(map[string]any); ok {
			expandAll(comp, m, true)
		}
	}
}

// expandKeys is core's _replace_abbreviations: each short key present is
// moved to its long form, overwriting a long key already there. Core walks a
// set (no defined order); the short keys are taken sorted so two short
// forms of one long key resolve the same way on every run.
func expandKeys(p map[string]any, table map[string]string) {
	var short []string
	for k := range p {
		if _, ok := table[k]; ok {
			short = append(short, k)
		}
	}
	sort.Strings(short)
	for _, k := range short {
		v := p[k]
		delete(p, k)
		p[table[k]] = v
	}
}

// replaceTopicBase is core's _replace_topic_base. Both ends are tested
// against the original value, so a value with `~` at both ends keeps the
// leading one, as in core.
func replaceTopicBase(p map[string]any) {
	base, _ := p[topicBase].(string)
	if _, isString := p[topicBase].(string); !isString {
		// core formats any value as text; a JSON scalar other than a
		// string is rare enough that it is rendered the way JSON would.
		base = scalarText(p[topicBase])
	}
	delete(p, topicBase)
	for k, v := range p {
		s, ok := v.(string)
		if !ok || s == "" || !strings.HasSuffix(k, "topic") {
			continue
		}
		if s[0] == '~' {
			p[k] = base + s[1:]
		}
		if s[len(s)-1] == '~' {
			p[k] = s[:len(s)-1] + base
		}
	}
	if !truthy(p["availability"]) {
		return
	}
	for _, a := range ensureList(p["availability"]) {
		am, ok := a.(map[string]any)
		if !ok {
			continue
		}
		s, ok := am["topic"].(string)
		if !ok || s == "" {
			continue
		}
		if s[0] == '~' {
			am["topic"] = base + s[1:]
		}
		if s[len(s)-1] == '~' {
			am["topic"] = s[:len(s)-1] + base
		}
	}
}

// ensureList is probatio.EnsureList: nil is empty, a list is itself,
// anything else a list of one.
func ensureList(v any) []any {
	switch x := v.(type) {
	case nil:
		return nil
	case []any:
		return x
	default:
		return []any{x}
	}
}

// truthy is Python truthiness for a JSON value.
func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case float64:
		return x != 0
	case []any:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	default:
		return true
	}
}

// scalarText renders a non-string `~` value as Python's str() does in core's
// f-string, as far as a decoded JSON value allows: a
// fraction as Python's repr (exponent form below 1e-4 and from 1e16 on); a
// whole number as an integer, which is right for a JSON integer and wrong
// for a JSON float written `1.0` (Python prints `1.0`) — encoding/json
// cannot tell the two apart; a list or an object only approximately.
func scalarText(v any) string {
	switch x := v.(type) {
	case nil:
		return "None"
	case bool:
		if x {
			return "True"
		}
		return "False"
	case float64:
		if x == math.Trunc(x) && math.Abs(x) < 1e16 {
			return strconv.FormatFloat(x, 'f', -1, 64)
		}
		if a := math.Abs(x); a != 0 && (a < 1e-4 || a >= 1e16) {
			// Python's repr: shortest digits, a two-digit exponent at least.
			return strconv.FormatFloat(x, 'e', -1, 64)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	default:
		return fmt.Sprint(x)
	}
}

// copyJSON deep-copies the maps and slices of a decoded JSON value.
func copyJSON(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = copyJSON(e)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = copyJSON(e)
		}
		return out
	default:
		return v
	}
}
