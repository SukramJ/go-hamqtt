// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package discovery

import (
	"bytes"
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"sync/atomic"
	"testing"

	hacatalog "sukramj.dev/go-ha-catalog"
)

// The targets below feed the discovery checks arbitrary JSON, decoded the
// way the package and the tools decode it: a body as a map (validate.go's
// componentBody, hacheck's dump.Object), a component rebuilt from a body
// (contain.go's componentFromBody). A captured config is a peer's bytes —
// hacheck runs ValidateBody on every one — and a consumer's bundle carries
// device-sourced strings in Extra and Fields.

// fzExecs counts executions across the targets, so the catalog check below
// runs often enough to catch a write and rarely enough not to dominate.
var fzExecs atomic.Uint64

// fzCatalogPristine fails when anything has written to the catalog tables
// the package decodes once and shares (the lift's loadCatalog). A check that
// mutated them would change every later answer of every caller in the
// process.
func fzCatalogPristine(t *testing.T) {
	t.Helper()
	if fzExecs.Add(1)%512 != 0 {
		return
	}
	pristine, err := CatalogCopyIsPristine()
	if err != nil {
		t.Fatal(err)
	}
	if !pristine {
		t.Fatal("the shared catalog tables were written to")
	}
}

var fzSeeds = []string{
	`{"name":"Temp","unique_id":"u1","state_topic":"s/t","device_class":"temperature","unit_of_measurement":"°C","state_class":"measurement"}`,
	`{"name":"PM","unique_id":"u2","state_topic":"s","device_class":"pm25","unit_of_measurement":"µg/m³"}`,
	`{"unique_id":"n","command_topic":"c","min":10,"max":1,"step":0}`,
	`{"availability":{"topic":"a"},"unique_id":"x"}`,
	`{"availability":[{"topic":"a","payload_available":1},{}],"availability_mode":"all"}`,
	`{"name":null,"unique_id":"","entity_category":"config","enabled_by_default":false}`,
	`{"options":["a",1,null],"device_class":"enum","unit_of_measurement":""}`,
	`{"platform":"sensor","object_id":"legacy","default_entity_id":"sensor.x","last_reset_value_template":"{{x}}"}`,
	`{"suggested_display_precision":-1,"state_class":"total_increasing","device_class":"energy","unit_of_measurement":"Wh"}`,
	`{}`, `[]`, `null`, `"x"`, `{"a":{"b":{"c":[[[[1]]]]}}}`,
}

// FuzzValidateBody pins ValidateBody, the check hacheck runs on every
// captured per-entity config, over any body and platform name.
//
// Invariants: it never panics, it does not write to the body it checks
// (hacheck reuses it for its report), and the shared catalog stays as
// decoded.
func FuzzValidateBody(f *testing.F) {
	for _, s := range fzSeeds {
		for _, p := range []string{"sensor", "number", "light", "", "device", "../x"} {
			f.Add(p, []byte(s))
		}
	}
	f.Fuzz(func(t *testing.T, platform string, data []byte) {
		var body, before map[string]any
		if json.Unmarshal(data, &body) != nil || json.Unmarshal(data, &before) != nil {
			return
		}
		_ = ValidateBody(hacatalog.Platform(platform), body)
		if !reflect.DeepEqual(body, before) {
			t.Fatalf("ValidateBody(%q) wrote to its body: %v -> %v", platform, before, body)
		}
		fzCatalogPristine(t)
	})
}

// fzBundle decodes a fuzz document into a bundle: `device` and `origin`
// typed as far as they decode, every object under `components` rebuilt by
// componentFromBody, falling back to the identity-plus-Extra form it uses
// itself for a value a typed field cannot hold.
func fzBundle(data []byte) (*Bundle, bool) {
	var doc map[string]json.RawMessage
	if json.Unmarshal(data, &doc) != nil {
		return nil, false
	}
	b := &Bundle{NodeID: "fz", Components: map[string]Component{}}
	_ = json.Unmarshal(doc["device"], &b.Device)
	_ = json.Unmarshal(doc["origin"], &b.Origin)
	var comps map[string]any
	_ = json.Unmarshal(doc["components"], &comps)
	for key, v := range comps {
		body, ok := v.(map[string]any)
		if !ok {
			continue
		}
		comp, ok := componentFromBody(body)
		if !ok {
			comp = Component{Extra: maps.Clone(body)}
			comp.Platform = hacatalog.Platform(str(body, "platform"))
			comp.UniqueID = str(body, "unique_id")
		}
		b.Components[key] = comp
	}
	return b, true
}

// fzBundleSeeds wraps each component seed into a device document under a
// few platforms, plus documents that break the document-level keys.
func fzBundleSeeds(f *testing.F) {
	f.Helper()
	for _, s := range fzSeeds {
		for _, p := range []string{"sensor", "number", "binary_sensor"} {
			var comp map[string]any
			if json.Unmarshal([]byte(s), &comp) != nil || comp == nil {
				continue
			}
			comp["platform"] = p
			doc, err := json.Marshal(map[string]any{
				"device":     map[string]any{"identifiers": []string{"d1"}, "name": "Dev"},
				"origin":     map[string]any{"name": "fz"},
				"components": map[string]any{"a": comp, "b": map[string]any{"platform": p, "unique_id": "u1"}},
			})
			if err == nil {
				f.Add(doc)
			}
		}
	}
	for _, s := range []string{
		`{"components":{"a":{"platform":"sensor","unique_id":"u"}}}`,
		`{"device":{"identifiers":[],"connections":[["mac"]]},"origin":{},"components":{}}`,
		`{"device":{"identifiers":"x"},"components":{"a":1,"b":{"platform":"sensor"}}}`,
		`{"device":{"name":"D","identifiers":["i"]},"origin":{"name":"o"},"components":{"a":{"platform":"light","unique_id":"u","availability":{"topic":"t","bogus":1}}}}`,
	} {
		f.Add([]byte(s))
	}
}

// FuzzInspect pins Inspect over any device document.
//
// Invariants: it never panics; it is deterministic (two calls agree, so a
// log line and a containment read the same findings); every finding names
// the document or a component the bundle has; and it writes to neither the
// bundle nor the shared catalog.
func FuzzInspect(f *testing.F) {
	fzBundleSeeds(f)
	f.Fuzz(func(t *testing.T, data []byte) {
		b, ok := fzBundle(data)
		if !ok {
			return
		}
		before, merr := json.Marshal(b)
		first := Inspect(b, InspectOptions{})
		second := Inspect(b, InspectOptions{})
		if !reflect.DeepEqual(first, second) {
			t.Fatalf("Inspect is not deterministic:\n%v\n%v", first, second)
		}
		for _, fd := range first {
			if _, known := b.Components[fd.Component]; fd.Component != "" && !known {
				t.Fatalf("finding names unknown component %q: %v", fd.Component, fd)
			}
		}
		_ = Validate(b)
		if after, aerr := json.Marshal(b); merr == nil && (aerr != nil || !bytes.Equal(after, before)) {
			t.Fatalf("Inspect or Validate wrote to the bundle:\n%s\n%s", before, after)
		}
		fzCatalogPristine(t)
	})
}

// FuzzContain pins Contain, the publish-path answer, over any device
// document, with and without stripping.
//
// Invariants: it never panics; the kept and the withheld components
// partition the input's components; nothing it keeps fails a second
// inspection; containing its result again changes nothing (the publisher
// contains a bundle on every cycle); and it writes to neither the input
// nor the catalog.
func FuzzContain(f *testing.F) {
	fzBundleSeeds(f)
	f.Fuzz(func(t *testing.T, data []byte) {
		b, ok := fzBundle(data)
		if !ok {
			return
		}
		before, merr := json.Marshal(b)
		for _, opts := range []ContainOptions{{}, {StripWarnings: true}} {
			c := Contain(b, opts)
			if c == nil || c.Bundle == nil {
				t.Fatalf("Contain(%+v) returned no bundle", opts)
			}
			kept := slices.Sorted(maps.Keys(c.Bundle.Components))
			withheld := slices.Sorted(maps.Keys(c.Withheld))
			all := slices.Sorted(maps.Keys(b.Components))
			if got := slices.Sorted(slices.Values(append(slices.Clone(kept), withheld...))); !slices.Equal(got, all) {
				t.Fatalf("Contain(%+v): kept %v + withheld %v is not %v", opts, kept, withheld, all)
			}
			if failing := Inspect(c.Bundle, InspectOptions{}).FailingComponents(); len(failing) > 0 {
				t.Fatalf("Contain(%+v) kept components that fail inspection: %v", opts, failing)
			}
			again := Contain(c.Bundle, opts)
			if got := slices.Sorted(maps.Keys(again.Bundle.Components)); !slices.Equal(got, kept) {
				t.Fatalf("Contain(%+v) is not idempotent: kept %v then %v", opts, kept, got)
			}
			if c.Publishable() != again.Publishable() {
				t.Fatalf("Contain(%+v): publishable %v then %v", opts, c.Publishable(), again.Publishable())
			}
		}
		if after, aerr := json.Marshal(b); merr == nil && (aerr != nil || !bytes.Equal(after, before)) {
			t.Fatalf("Contain wrote to its input:\n%s\n%s", before, after)
		}
		fzCatalogPristine(t)
	})
}
