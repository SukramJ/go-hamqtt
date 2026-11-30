// SPDX-License-Identifier: MIT
// Copyright (C) 2026 go-hamqtt authors.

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
