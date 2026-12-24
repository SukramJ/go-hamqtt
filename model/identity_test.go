// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package model_test

import (
	"slices"
	"strings"
	"testing"

	"sukramj.dev/go-hamqtt/model"
)

// TestAnIdentityWithoutAPrimaryIsNotValid: the node id, the object ids and
// the unique ids of the discovery defaults all derive from UID, which is the
// primary identifier alone. An identity that is valid without one renders
// every such device under the same placeholder node id, where they collide;
// Valid holds exactly when UID is not empty.
func TestAnIdentityWithoutAPrimaryIsNotValid(t *testing.T) {
	t.Parallel()

	mac := model.Connection{Type: "mac", Value: "aa:bb:cc:dd:ee:ff"}
	for name, id := range map[string]model.Identity{
		"zero primary, alternate": {IDs: []model.Identifier{ident("serial", ""), ident("", "X")}},
		"connection only":         {Connections: []model.Connection{mac}},
		"zero primary, connection": {
			IDs: []model.Identifier{{}}, Connections: []model.Connection{mac},
		},
	} {
		if id.Valid() {
			t.Errorf("%s: Valid with UID %q", name, id.UID())
		}
	}
	for _, id := range []model.Identity{
		{},
		{IDs: []model.Identifier{ident("serial", "A")}},
		{IDs: []model.Identifier{ident("", "A"), {}}, Connections: []model.Connection{mac}},
		{IDs: []model.Identifier{{}, ident("serial", "B")}},
	} {
		if id.Valid() != (id.UID() != "") {
			t.Errorf("%+v: Valid = %v, UID = %q", id, id.Valid(), id.UID())
		}
	}
}

// TestZeroIdentifiersDoNotMakeIdentitiesEqual: an identifier without a value
// names nothing, so two identities that share only such an identifier are
// not one device — merging them would fold unrelated devices together.
func TestZeroIdentifiersDoNotMakeIdentitiesEqual(t *testing.T) {
	t.Parallel()

	a := model.Identity{IDs: []model.Identifier{ident("serial", ""), ident("", "A")}}
	b := model.Identity{IDs: []model.Identifier{ident("serial", ""), ident("", "B")}}
	if a.Equal(b) {
		t.Error("two identities sharing only a zero identifier are Equal")
	}
	if !a.Equal(model.Identity{IDs: []model.Identifier{ident("", "A")}}) {
		t.Error("a shared real identifier no longer makes them Equal")
	}
}

// TestSlotKeyIsInjective: Key and Equal promise one key per coordinate. An
// unescaped separator inside a segment let two slots with different topics
// share a key and compare Equal — a dotted feature name and its split
// spelling, a `|` in a scope segment or an address.
func TestSlotKeyIsInjective(t *testing.T) {
	t.Parallel()

	v := model.BucketValues
	for _, pair := range [][2]model.Slot{
		{{Address: "d", Bucket: v, Path: []string{"a.b"}}, {Address: "d", Bucket: v, Path: []string{"a", "b"}}},
		{{Scope: []string{"a|b"}, Address: "d", Bucket: v, Path: []string{"x"}}, {Scope: []string{"a", "b"}, Address: "d", Bucket: v, Path: []string{"x"}}},
		{{Address: "a|b", Channel: "c", Bucket: v, Path: []string{"x"}}, {Address: "a", Channel: "b|c", Bucket: v, Path: []string{"x"}}},
		{{Scope: []string{"a"}, Address: "b", Bucket: v, Path: []string{"x"}}, {Address: "a", Channel: "b", Bucket: v, Path: []string{"x"}}},
		{{Address: "d", Bucket: model.Bucket(98)}, {Address: "d", Bucket: model.Bucket(99)}},
	} {
		if pair[0].Key() == pair[1].Key() || pair[0].Equal(pair[1]) {
			t.Errorf("%+v and %+v share key %q", pair[0], pair[1], pair[0].Key())
		}
	}
	a := model.Slot{Scope: []string{"s"}, Address: "d", Bucket: v, Path: []string{"x", "y"}}
	b := model.Slot{Scope: slices.Clone(a.Scope), Address: "d", Bucket: v, Path: slices.Clone(a.Path)}
	if a.Key() != b.Key() || !a.Equal(b) {
		t.Error("one coordinate has two keys")
	}
}

// FuzzSlotKey: two slots share a key exactly when they are the same
// coordinate. Scope and path are given as `/`-separated strings so the
// fuzzer can split and join segments.
func FuzzSlotKey(f *testing.F) {
	f.Add("", "d", "", uint8(1), "a.b", "", "d", "", uint8(1), "a/b")
	f.Add("a|b", "d", "", uint8(1), "x", "a/b", "d", "", uint8(1), "x")
	f.Add("", "a|b", "c", uint8(1), "x", "", "a", "b|c", uint8(1), "x")
	f.Fuzz(func(t *testing.T, s1, a1, c1 string, b1 uint8, p1, s2, a2, c2 string, b2 uint8, p2 string) {
		x := model.Slot{Scope: split(s1), Address: a1, Channel: c1, Bucket: model.Bucket(b1), Path: split(p1)}
		y := model.Slot{Scope: split(s2), Address: a2, Channel: c2, Bucket: model.Bucket(b2), Path: split(p2)}
		same := slices.Equal(x.Scope, y.Scope) && x.Address == y.Address && x.Channel == y.Channel &&
			x.Bucket == y.Bucket && slices.Equal(x.Path, y.Path)
		if (x.Key() == y.Key()) != same {
			t.Fatalf("%+v and %+v: keys %q, %q, same coordinate %v", x, y, x.Key(), y.Key(), same)
		}
		if x.Equal(y) != same {
			t.Fatalf("%+v Equal %+v = %v, same coordinate %v", x, y, x.Equal(y), same)
		}
	})
}

func split(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, "/")
}
