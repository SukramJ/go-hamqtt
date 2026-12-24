// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package model_test

import (
	"reflect"
	"slices"
	"testing"

	"sukramj.dev/go-hamqtt/model"
)

// TestDescriptionCloneSharesNothingMutable: Clone is what keeps one device's
// enrichment out of another's description when an enricher writes through
// a shared description. Every pointer, map and slice reachable from a
// Description — nested ones included, such as an option label's
// translations — must be a copy, or an enricher writing through it reaches every device of the
// model. The walk is by reflection so a field added later cannot be
// forgotten. Extra's values are the one exception: they are `any`, and the
// walk stops there.
func TestDescriptionCloneSharesNothingMutable(t *testing.T) {
	t.Parallel()

	orig := &model.Description{}
	fill(reflect.ValueOf(orig).Elem())
	clone := orig.Clone()
	for _, path := range aliased(reflect.ValueOf(orig).Elem(), reflect.ValueOf(clone).Elem(), "Description") {
		t.Errorf("%s is shared between the original and the clone", path)
	}

	// The same as writes an enricher could make.
	*clone.Min = 9
	clone.Options.Labels["k"].Lang["k"] = "changed"
	if *orig.Min == 9 {
		t.Error("a write through clone.Min reached the original")
	}
	if orig.Options.Labels["k"].Lang["k"] == "changed" {
		t.Error("a write into a cloned option label's translations reached the original")
	}
}

// fill sets every nil pointer, map and slice reachable from v to a value
// holding one element, recursively.
func fill(v reflect.Value) {
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			v.Set(reflect.New(v.Type().Elem()))
		}
		fill(v.Elem())
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				fill(v.Field(i))
			}
		}
	case reflect.Map:
		m := reflect.MakeMap(v.Type())
		key := reflect.New(v.Type().Key()).Elem()
		if key.Kind() == reflect.String {
			key.SetString("k")
		}
		elem := reflect.New(v.Type().Elem()).Elem()
		if elem.Kind() == reflect.Interface {
			elem.Set(reflect.ValueOf("v"))
		} else {
			fill(elem)
		}
		m.SetMapIndex(key, elem)
		v.Set(m)
	case reflect.Slice:
		s := reflect.MakeSlice(v.Type(), 1, 1)
		fill(s.Index(0))
		v.Set(s)
	case reflect.String:
		v.SetString("s")
	default:
		// Scalars hold nothing that could be shared.
	}
}

// aliased lists the paths at which a and b share a pointer, map or slice.
func aliased(a, b reflect.Value, path string) []string {
	var out []string
	switch a.Kind() {
	case reflect.Pointer:
		if a.IsNil() || b.IsNil() {
			return nil
		}
		if a.Pointer() == b.Pointer() {
			out = append(out, path)
		}
		out = append(out, aliased(a.Elem(), b.Elem(), path)...)
	case reflect.Struct:
		for i := range a.NumField() {
			if a.Type().Field(i).IsExported() {
				out = append(out, aliased(a.Field(i), b.Field(i), path+"."+a.Type().Field(i).Name)...)
			}
		}
	case reflect.Map:
		if a.IsNil() || b.IsNil() {
			return nil
		}
		if a.Pointer() == b.Pointer() {
			out = append(out, path)
		}
		for _, k := range a.MapKeys() {
			if bv := b.MapIndex(k); bv.IsValid() {
				out = append(out, aliased(a.MapIndex(k), bv, path+"[…]")...)
			}
		}
	case reflect.Slice:
		if a.Len() > 0 && b.Len() > 0 && a.Pointer() == b.Pointer() {
			out = append(out, path)
		}
		for i := range min(a.Len(), b.Len()) {
			out = append(out, aliased(a.Index(i), b.Index(i), path+"[i]")...)
		}
	default:
		// Scalars cannot alias.
	}
	return out
}

// TestResolvedReturnsACopy: a caller that appends to or edits the levels it
// was given must not edit the description they came from.
func TestResolvedReturnsACopy(t *testing.T) {
	t.Parallel()

	a := model.Availability{Levels: []model.AvailabilityLevel{model.LevelBridge, model.LevelDevice}}
	levels, _ := a.Resolved()
	levels[0] = model.LevelSelf
	if a.Levels[0] != model.LevelBridge {
		t.Error("editing Resolved's result edited the description")
	}
	if !slices.Equal(a.Levels, []model.AvailabilityLevel{model.LevelBridge, model.LevelDevice}) {
		t.Errorf("levels = %v", a.Levels)
	}
}

// TestLocalizedMatchesTagsEitherWay: tags are compared case- and
// space-insensitively in both directions — a hand-written catalog may key
// "DE" as well as a config may ask for it — and a regional tag falls back
// to its language.
func TestLocalizedMatchesTagsEitherWay(t *testing.T) {
	t.Parallel()

	l := model.Localized{Default: "Power", Lang: map[string]string{"DE": "Leistung", "fr": "Puissance"}}
	for lang, want := range map[string]string{
		"de": "Leistung", "DE" + " ": "Leistung", "De": "Leistung", "de-AT": "Leistung",
		"fr": "Puissance", "FR": "Puissance", "fr_CA": "Puissance", "it": "Power", "": "Power",
	} {
		if got := l.In(lang); got != want {
			t.Errorf("In(%q) = %q, want %q", lang, got, want)
		}
	}
	// An exact regional key still wins over its language.
	r := model.Localized{Default: "x", Lang: map[string]string{"de": "a", "de-AT": "b"}}
	if got := r.In("de-AT"); got != "b" {
		t.Errorf("In(de-AT) = %q, want the regional entry", got)
	}
}
