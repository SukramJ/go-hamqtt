// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors. Portions derived from Home Assistant Core, Copyright The Home Assistant Authors, Apache-2.0.

package topic_test

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"testing"

	"sukramj.dev/go-hamqtt/topic"
)

// slugGolden pins Slug byte for byte. Its output is a node id, an object id and
// part of a unique id in every consumer on the discovery defaults, and Home
// Assistant has no migration for either: a changed output is a new device or
// entity beside the old one. Slug is frozen for that reason; a row here changes
// only together with a CHANGELOG entry that says who moves.
var slugGolden = []struct{ in, want string }{
	{"", "x"},
	{" ", "x"},
	{"x", "x"},
	{"X", "x"},
	{"x!!", "x"},
	{"a", "a"},
	{"Größe", "groesse"},
	{"Temperatur Wohnzimmer", "temperatur_wohnzimmer"},
	{"a/b", "a_b"},
	{"a_b", "a_b"},
	{"A_B", "a_b"},
	{"a.b", "a_b"},
	{"a  b", "a_b"},
	{"__a__", "a"},
	{"-a-", "-a-"},
	{"a-b_c", "a-b_c"},
	{"温度", "x"},
	{"Температура", "x"},
	{"!!", "x"},
	{"Złoty", "z_oty"},
	{"z_oty", "z_oty"},
	{"Ölstand 2", "oelstand_2"},
	{"Café crème", "cafe_creme"},
	{"über/Ünter", "ueber_uenter"},
	{"naïve", "na_ve"},
	{"ÆØÅ", "aeoea"},
	{"señor", "senor"},
	{"x_1", "x_1"},
	{"123", "123"},
	{"  lead and trail  ", "lead_and_trail"},
	{"a\tb\nc", "a_b_c"},
	{"emoji😀name", "emoji_name"},
	{"\xff\xfe", "x"},
	{"ß", "ss"},
	{"Ελληνικά-1", "-1"},
}

func TestSlugIsUnchanged(t *testing.T) {
	t.Parallel()

	for _, c := range slugGolden {
		if got := topic.Slug(c.in); got != c.want {
			t.Errorf("Slug(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestSlugIDKeepsAnIdentityThatSlugFoldsToThePlaceholder: SlugID equals
// Slug wherever Slug keeps something of the input, so adopting it moves no
// existing id; where Slug has nothing left of a non-empty input and answers
// its placeholder, SlugID answers a short hash of the input instead, so two
// such names no longer share one id.
func TestSlugIDKeepsAnIdentityThatSlugFoldsToThePlaceholder(t *testing.T) {
	t.Parallel()

	// The golden inputs Slug keeps nothing of. "x!!" is not one: Slug keeps
	// its `x`, and only happens to answer the placeholder's spelling.
	hashed := map[string]bool{" ": true, "温度": true, "Температура": true, "!!": true, "\xff\xfe": true}
	for _, c := range slugGolden {
		got := topic.SlugID(c.in)
		if !hashed[c.in] {
			if got != c.want {
				t.Errorf("SlugID(%q) = %q, want Slug's %q", c.in, got, c.want)
			}
			continue
		}
		sum := sha256.Sum256([]byte(c.in))
		if want := "x_" + hex.EncodeToString(sum[:])[:8]; got != want {
			t.Errorf("SlugID(%q) = %q, want %q", c.in, got, want)
		}
	}
	if topic.SlugID("温度") == topic.SlugID("湿度") {
		t.Error("two non-Latin names share an id")
	}
	// The empty input keeps Slug's placeholder: it names nothing, and a
	// consumer that tests for "x" to mean "no name" keeps working.
	if got := topic.SlugID(""); got != "x" {
		t.Errorf(`SlugID("") = %q, want "x"`, got)
	}
}

var slugShape = regexp.MustCompile(`^[a-z0-9_-]+$`)

// FuzzSlug: whatever the input, Slug's output is a non-empty id of Home
// Assistant's class without a leading or trailing underscore, and Slug is
// idempotent — a slug fed back in is unchanged, so a consumer that slugs an
// already-slugged id does not move it. SlugID has the same shape and agrees
// with Slug except on the placeholder.
func FuzzSlug(f *testing.F) {
	for _, c := range slugGolden {
		f.Add(c.in)
	}
	f.Fuzz(func(t *testing.T, s string) {
		got := topic.Slug(s)
		if !slugShape.MatchString(got) {
			t.Fatalf("Slug(%q) = %q: not [a-z0-9_-]+", s, got)
		}
		if got[0] == '_' || got[len(got)-1] == '_' {
			t.Fatalf("Slug(%q) = %q: untrimmed", s, got)
		}
		if again := topic.Slug(got); again != got {
			t.Fatalf("Slug(Slug(%q)) = %q, want %q", s, again, got)
		}
		id := topic.SlugID(s)
		if !slugShape.MatchString(id) {
			t.Fatalf("SlugID(%q) = %q: not [a-z0-9_-]+", s, id)
		}
		if id != got && (got != "x" || len(id) != 10 || id[:2] != "x_") {
			t.Fatalf("SlugID(%q) = %q, Slug = %q", s, id, got)
		}
		if topic.SlugID(id) != id {
			// Fed back in, an id stays: a hashed one is itself Latin.
			t.Fatalf("SlugID(SlugID(%q)) moved %q", s, id)
		}
	})
}
