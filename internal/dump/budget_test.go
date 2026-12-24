// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors. Portions derived from Home Assistant Core, Copyright The Home Assistant Authors, Apache-2.0.

package dump_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"sukramj.dev/go-hamqtt/internal/dump"
)

// nested is a config whose `x` holds n nested arrays, so the deepest array
// sits at depth n+1 counting the object itself.
func nested(n int) string {
	return `{"x":` + strings.Repeat("[", n) + strings.Repeat("]", n) + `}`
}

// TestObjectRefusesWhatHomeAssistantCannotParse: Home Assistant decodes a
// payload as UTF-8 and parses it with orjson, which refuses invalid UTF-8, a
// surrogate escape that is not half of a pair, and nesting deeper than 1 024
// (measured with orjson 3.13.0: depth 1 024 parses, 1 025 does not).
// encoding/json replaces the first two with U+FFFD and nests to 10 000, so
// without this check the tools called such a config clean while Home
// Assistant drops it.
func TestObjectRefusesWhatHomeAssistantCannotParse(t *testing.T) {
	t.Parallel()

	refused := map[string]string{
		"lone high surrogate":         `{"name":"\ud800"}`,
		"lone low surrogate":          `{"name":"\udc00"}`,
		"high then high":              `{"name":"\ud800\ud800"}`,
		"high then text":              `{"name":"\ud800x"}`,
		"high then other escape":      `{"name":"\ud800\n"}`,
		"surrogate in a key":          `{"\ud800":1}`,
		"surrogate, string form":      `"{\"name\":\"\\ud800\"}"`,
		"surrogate in the outer":      `"{\"name\":\"\ud800\"}"`,
		"invalid byte":                "{\"name\":\"\xff\"}",
		"encoded surrogate":           "{\"name\":\"\xed\xa0\x80\"}",
		"invalid byte, string form":   "\"{\\\"name\\\":\\\"\xff\\\"}\"",
		"depth 1 025":                 nested(1024),
		"depth 1 025, string form":    mustQuote(t, nested(1024)),
		"depth 1 025 of objects only": strings.Repeat(`{"a":`, 1025) + `1` + strings.Repeat(`}`, 1025),
	}
	for name, raw := range refused {
		body, err := dump.Object(json.RawMessage(raw))
		if !errors.Is(err, dump.ErrUnparseable) || body != nil {
			t.Errorf("%s: Object = %d keys, %v; want ErrUnparseable", name, len(body), err)
		}
	}

	accepted := map[string]string{
		"surrogate pair":  `{"name":"\ud83d\ude00"}`,
		"escaped slash u": `{"name":"\\ud800"}`,
		"depth 1 024":     nested(1023),
		"NUL escape":      `{"name":"\u0000"}`,
		"multibyte text":  `{"name":"Küche µg/m³"}`,
	}
	for name, raw := range accepted {
		if body, err := dump.Object(json.RawMessage(raw)); err != nil || body == nil {
			t.Errorf("%s: Object = %d keys, %v; want it parsed", name, len(body), err)
		}
	}
}

// TestObjectBoundsTheDecodeWork: a config payload is decoded into a tree of
// Go maps and slices, which costs far more than its bytes. A config over the
// tools' value budget or size cap is refused before it is decoded. A
// forty-entity device document is far inside both.
func TestObjectBoundsTheDecodeWork(t *testing.T) {
	t.Parallel()

	many := `{"availability":[` + strings.Repeat(`{"t":"a"},`, dump.MaxConfigValues) + `{"t":"a"}]}`
	if len(many) > dump.MaxConfigPayload {
		t.Fatalf("test payload of %d bytes is over the size cap; it must test the value budget", len(many))
	}
	if body, err := dump.Object(json.RawMessage(many)); !errors.Is(err, dump.ErrTooLarge) || body != nil {
		t.Errorf("many small objects: Object = %d keys, %v; want ErrTooLarge", len(body), err)
	}
	empties := `{"x":[` + strings.Repeat(`{},`, dump.MaxConfigValues) + `{}]}`
	if _, err := dump.Object(json.RawMessage(empties)); !errors.Is(err, dump.ErrTooLarge) {
		t.Errorf("many empty objects: err = %v, want ErrTooLarge", err)
	}
	big := `{"name":"` + strings.Repeat("x", dump.MaxConfigPayload) + `"}`
	if _, err := dump.Object(json.RawMessage(big)); !errors.Is(err, dump.ErrTooLarge) {
		t.Errorf("one long value: err = %v, want ErrTooLarge", err)
	}
	if _, err := dump.Object(json.RawMessage(mustQuote(t, big))); !errors.Is(err, dump.ErrTooLarge) {
		t.Errorf("one long value, string form: err = %v, want ErrTooLarge", err)
	}

	// Inside the budget: a document of forty components with an
	// availability list each parses.
	var doc strings.Builder
	doc.WriteString(`{"device":{"identifiers":["d"]},"components":{`)
	for i := range 40 {
		if i > 0 {
			doc.WriteString(",")
		}
		doc.WriteString(`"c` + strings.Repeat("x", i) + `":{"platform":"sensor","unique_id":"u","state_topic":"s",` +
			`"availability":[{"topic":"a"},{"topic":"b"}]}`)
	}
	doc.WriteString(`}}`)
	if _, err := dump.Object(json.RawMessage(doc.String())); err != nil {
		t.Errorf("a forty-component document: %v", err)
	}
}

func mustQuote(t *testing.T, s string) string {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
