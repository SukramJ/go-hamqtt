// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors. Portions derived from Home Assistant Core, Copyright The Home Assistant Authors, Apache-2.0.
// core citations: 2026.12.2 (Home Assistant; TestCoreCitationsArePinned)

package main

import (
	"strings"
	"testing"
)

// TestAConfigHomeAssistantCannotParseIsBlocking: Home Assistant parses a
// config with orjson and drops one with invalid UTF-8, a lone surrogate
// escape or nesting deeper than 1 024 levels. The tool read such a config
// with encoding/json, which accepts all three, and passed it clean — exit 0
// for an entity that never appears.
func TestAConfigHomeAssistantCannotParseIsBlocking(t *testing.T) {
	t.Parallel()

	const head = `{"topic":"homeassistant/sensor/n/o/config","payload":`
	cases := map[string]string{
		"lone surrogate":              head + `{"name":"\ud800","uniq_id":"u","stat_t":"s","avty_t":"a"}}`,
		"lone surrogate, string form": head + `"{\"name\":\"\\ud800\",\"uniq_id\":\"u\",\"stat_t\":\"s\",\"avty_t\":\"a\"}"}`,
		"invalid UTF-8":               head + "{\"name\":\"\xff\",\"uniq_id\":\"u\",\"stat_t\":\"s\",\"avty_t\":\"a\"}}",
		"nested 1 100 deep": head + `{"name":"x","uniq_id":"u","stat_t":"s","avty_t":"a","dev":{"ids":["i"],"name":` +
			strings.Repeat("[", 1100) + strings.Repeat("]", 1100) + `}}}`,
	}
	for name, line := range cases {
		code, out, errOut := runCLI(t, nil, line+"\n")
		if code != 1 {
			t.Errorf("%s: exit %d, want 1; stderr %q", name, code, errOut)
		}
		if !strings.Contains(out, "- n/o: Home Assistant cannot parse this payload") {
			t.Errorf("%s: report does not say Home Assistant cannot parse it:\n%s", name, out)
		}
	}
}

// TestARetainedMigrationRequestIsAdvisory: Home Assistant reads a config
// payload of only `{"migrate_discovery": true}` (or its abbreviation) as a
// request to migrate the entity on that topic, not as an entity
// (components/mqtt/discovery.py:125-139). The tool checked it as an entity
// and failed it for having no unique_id.
func TestARetainedMigrationRequestIsAdvisory(t *testing.T) {
	t.Parallel()

	for _, payload := range []string{`{"migrate_discovery":true}`, `{"migr_discvry":true}`, `"{\"migrate_discovery\":true}"`} {
		code, out, errOut := runCLI(t, nil, `{"topic":"homeassistant/sensor/n/o/config","payload":`+payload+"}\n")
		if code != 0 {
			t.Errorf("%s: exit %d, want 0; stderr %q", payload, code, errOut)
		}
		if !strings.Contains(out, "~ n/o: retained discovery migration request") ||
			!strings.Contains(out, "0 blocking, 1 advisory") {
			t.Errorf("%s: report:\n%s", payload, out)
		}
	}
	// A payload with more than the request is not one: Home Assistant
	// validates it as a config, and so does the tool.
	code, out, _ := runCLI(t, nil, `{"topic":"homeassistant/sensor/n/o/config","payload":{"migrate_discovery":true,"name":"x"}}`+"\n")
	if code != 1 || strings.Contains(out, "migration request") {
		t.Errorf("request plus a key: exit %d, report:\n%s", code, out)
	}
}
