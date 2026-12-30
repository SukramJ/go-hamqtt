// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package main

import (
	"encoding/json"
	"fmt"
	"io"
	"runtime"
	"strings"
	"testing"
)

type sharedShape struct {
	line    string
	checked bool
}

// sharedShapes are device documents in which one part is long and many
// components refer to it. checked says whether the tool judges the document
// or refuses it as over what it decodes.
func sharedShapes(t *testing.T) map[string]sharedShape {
	t.Helper()
	const n = 1000
	long := strings.Repeat("x", 60_000)
	line := func(node string, comp func(i int) map[string]any, frame map[string]any) string {
		comps := map[string]any{}
		for i := range n {
			if c := comp(i); c != nil {
				comps[fmt.Sprintf("c%d", i)] = c
			}
		}
		doc := map[string]any{
			"device": map[string]any{"identifiers": []string{"d"}}, "origin": map[string]any{"name": "o"},
			"availability": []any{map[string]any{"topic": "a"}}, "components": comps,
		}
		for k, v := range frame {
			doc[k] = v
		}
		raw, err := json.Marshal(map[string]any{"topic": "homeassistant/device/" + node + "/config", "payload": doc})
		if err != nil {
			t.Fatal(err)
		}
		// One published topic outside the prefix makes the capture a full one.
		return string(raw) + "\n" + `{"topic":"other/x","payload":"1"}` + "\n"
	}
	entity := func(i int) map[string]any {
		return map[string]any{"platform": "switch", "unique_id": fmt.Sprintf("u%d", i), "command_topic": "c"}
	}
	list := func(format string) []any {
		out := make([]any, 2*n)
		for i := range out {
			out[i] = map[string]any{"topic": fmt.Sprintf(format, i)}
		}
		return out
	}
	ids := make([]string, 2*n)
	for i := range ids {
		ids[i] = fmt.Sprintf("d%d", i)
	}
	wide := entity(0)
	for i := range n {
		wide[fmt.Sprintf("k%d", i)] = 1
	}
	base := entity(0)
	base["~"] = long
	for i := range n {
		base[fmt.Sprintf("k%d_topic", i)] = "~/x"
	}
	return map[string]sharedShape{
		"inherited availability": {line("n", entity, map[string]any{"availability": list("a/%d")}), false},
		"device identifiers":     {line("n", entity, map[string]any{"device": map[string]any{"identifiers": ids}}), false},
		"long node id":           {line(long, entity, nil), true},
		"long shared topic": {line("n", func(i int) map[string]any {
			c := entity(i)
			delete(c, "command_topic")
			return c
		}, map[string]any{"command_topic": long, "state_topic": long}), false},
		"topic base on inherited availability": {line("n", func(i int) map[string]any {
			c := entity(i)
			c["~"] = "b"
			return c
		}, map[string]any{"availability": list("~/%d")}), false},
		"long topic base": {line("n", func(i int) map[string]any {
			if i > 0 {
				return nil
			}
			return base
		}, nil), false},
		"long component id": {line("n", entity, map[string]any{"components": map[string]any{long: wide}}), false},
	}
}

// TestAPartManyComponentsShareIsHeldOnce: what a run holds grows with the
// capture, not with the product of a long part of a document and the number
// of components that refer to it.
//
// Not parallel, as TestOneConfigLineCostsABoundedMultipleOfItsBytes.
func TestAPartManyComponentsShareIsHeldOnce(t *testing.T) {
	for name, s := range sharedShapes(t) {
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		var out strings.Builder
		cli(nil, strings.NewReader(s.line), &out, io.Discard)
		runtime.ReadMemStats(&after)

		if checked := !strings.Contains(out.String(), "not checked"); checked != s.checked {
			t.Errorf("%s: checked = %v, want %v: %.300q", name, checked, s.checked, out.String())
		}
		// 20 MiB is far above what these lines of at most 200 KB need and
		// far below the product, 60 MB at least.
		if got := after.TotalAlloc - before.TotalAlloc; got > 20<<20 {
			t.Errorf("%s: %d MiB allocated for a line of %d KB", name, got>>20, len(s.line)>>10)
		}
	}
}
