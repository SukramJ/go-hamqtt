// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors. Portions derived from Home Assistant Core, Copyright The Home Assistant Authors, Apache-2.0.

package main

import (
	"strings"
	"testing"
)

// TestAConfigHomeAssistantCannotParseIsMalformed: Home Assistant parses a
// config with orjson and drops one with invalid UTF-8, a lone surrogate
// escape or nesting deeper than 1 024 levels, so no entity exists for it.
// The tool read it with encoding/json and diagnosed an entity that is not
// there.
func TestAConfigHomeAssistantCannotParseIsMalformed(t *testing.T) {
	t.Parallel()

	const head = `{"topic":"homeassistant/sensor/n/o/config","payload":`
	cases := map[string]string{
		"lone surrogate": head + `{"name":"\udc00","unique_id":"u","state_topic":"s","availability_topic":"a"}}`,
		"invalid UTF-8":  head + "{\"name\":\"\xc0\xaf\",\"unique_id\":\"u\",\"state_topic\":\"s\",\"availability_topic\":\"a\"}}",
		"nested 1 025 deep": head + `{"unique_id":"u","state_topic":"s","availability_topic":"a","x":` +
			strings.Repeat("[", 1024) + strings.Repeat("]", 1024) + `}}`,
	}
	for name, line := range cases {
		code, out, errOut := runCLI(t, nil, lines(line, `{"topic":"s","payload":"1"}`, `{"topic":"a","payload":"online"}`))
		if code != 1 {
			t.Errorf("%s: exit %d, want 1; stderr %q", name, code, errOut)
		}
		if !strings.Contains(out, "- [malformed-config] n/o: Home Assistant cannot parse this payload") {
			t.Errorf("%s: report does not say Home Assistant cannot parse it:\n%s", name, out)
		}
	}
}
