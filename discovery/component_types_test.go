// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors. Portions derived from Home Assistant Core, Copyright The Home Assistant Authors, Apache-2.0.

package discovery

import (
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
)

// TestComponentKeyTypesMatchTheCatalog compares the Go type of every key
// Component declares itself — the keys generate-check does not see, because the
// generator leaves them out (script/genfields) — with the catalog type of that
// key on every platform that has it.
//
// The one accepted difference is text's min and max: core validates them
// with cv.positive_int, a Coerce(int), and a float64 that holds an integer
// encodes as one; Render writes them only from integral lengths.
func TestComponentKeyTypesMatchTheCatalog(t *testing.T) {
	t.Parallel()
	c, err := loadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	accepted := []string{"max float64 int text", "min float64 int text"}

	var got []string
	typ := reflect.TypeFor[Component]()
	for i := range typ.NumField() {
		f := typ.Field(i)
		if f.Anonymous {
			continue
		}
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "" || name == "-" {
			continue
		}
		gt := f.Type
		for gt.Kind() == reflect.Pointer {
			gt = gt.Elem()
		}
		check := func(platform, catalogType string) {
			ok := true
			switch catalogType {
			case "bool":
				ok = gt.Kind() == reflect.Bool
			case "int":
				ok = gt.Kind() == reflect.Int
			case "float":
				ok = gt.Kind() == reflect.Float64
			case "list":
				ok = gt.Kind() == reflect.Slice
			case "str":
				ok = gt.Kind() == reflect.String
			}
			if !ok {
				got = append(got, fmt.Sprintf("%s %s %s %s", name, gt.Kind(), catalogType, platform))
			}
		}
		for platform, schema := range c.mqtt.Platforms {
			if e, ok := schema.Keys[name]; ok {
				check(platform, e.Type)
			}
			for _, v := range schema.Variants {
				if e, ok := v.Keys[name]; ok {
					check(platform, e.Type)
				}
			}
		}
	}
	sort.Strings(got)
	got = slices.Compact(got)
	if !slices.Equal(got, accepted) {
		t.Errorf("Component key types against the catalog:\n got %q\nwant %q", got, accepted)
	}
}
