// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package topic_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"sukramj.dev/go-hamqtt/model"
	"sukramj.dev/go-hamqtt/topic"
)

// unusableRunes are the code points mosquitto's UTF-8 check refuses in a
// topic, plus the two Unicode line separators. A segment carrying one made
// every publish on its topic fail, so mapping them changes no topic that
// worked.
var unusableRunes = []rune{
	0x01, 0x07, 0x1b, 0x1f, // C0 (tab, CR, LF and U+0000 were already mapped)
	0x7f,             // DEL
	0x80, 0x9b, 0x9f, // C1
	0xfdd0, 0xfdef, // the non-character block
	0xfffe, 0xffff, 0x1fffe, 0x10ffff, // the plane-final non-characters
	0x2028, 0x2029, // line and paragraph separator
}

// TestSafeMapsWhatABrokerRefuses pins each of those code points to `_`.
func TestSafeMapsWhatABrokerRefuses(t *testing.T) {
	t.Parallel()

	for _, r := range unusableRunes {
		in := "a" + string(r) + "b"
		if got := topic.Safe(in); got != "a_b" {
			t.Errorf("Safe(%q) = %q, want %q", in, got, "a_b")
		}
	}
	// The neighbours stay: these are ordinary characters a device name may
	// carry, and Safe is weak on purpose.
	for _, keep := range []string{" ", "﷏", "ﷰ", "�", "￼", "‧", "温度", "$"} {
		in := "a" + keep + "b"
		if got := topic.Safe(in); got != in {
			t.Errorf("Safe(%q) = %q, want it unchanged", in, got)
		}
	}
}

// TestJoinKeepsTheTopicOutOfTheBrokersNamespace: a first level starting
// with `$` is the broker's namespace ($SYS), which a `#` subscriber never
// sees. Only the first level is affected; `$` elsewhere is ordinary.
func TestJoinKeepsTheTopicOutOfTheBrokersNamespace(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		parts []string
		want  string
	}{
		{[]string{"$SYS", "x"}, "_SYS/x"},
		{[]string{"", "$dev", "$x"}, "_dev/$x"}, // the first non-empty segment is the first level
		{[]string{"root", "$dev"}, "root/$dev"},
		{[]string{"a$", "b"}, "a$/b"},
		{[]string{"$"}, "_"},
	} {
		if got := topic.Join(c.parts...); got != c.want {
			t.Errorf("Join(%q) = %q, want %q", c.parts, got, c.want)
		}
	}

	// A layout with no root starts the topic at the device address: device
	// data is what would otherwise open it.
	d := topic.Default{}
	slot := model.Slot{Address: "$SYS", Bucket: model.BucketValues}
	if got := d.State(slot); strings.HasPrefix(got, "$") {
		t.Errorf("State = %q, a device address opened the broker's namespace", got)
	}

	// The SmartHome item path sits below `<name>/<function>/`, so a `$`
	// there is not the first level and stays.
	l, err := topic.NewSmartHome("home")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := l.Status("$item"), "home/status/$item"; got != want {
		t.Errorf("Status = %q, want %q", got, want)
	}
}

// FuzzJoin: whatever the segments, Join's output is a topic a broker
// accepts and that cannot change shape — valid UTF-8 with none of the
// refused code points, no wildcard, no empty level and no `$` first level.
func FuzzJoin(f *testing.F) {
	f.Add("root", "dev", "x")
	f.Add("$SYS", "a/b", "c+#")
	f.Add("", "\x1b[2J", " ￾")
	f.Add("\xff\xfe", "\x00", "\u009b")
	f.Add("a", "b/c", "d") // a separator inside a segment, not at its edge
	f.Fuzz(func(t *testing.T, a, b, c string) {
		got := topic.Join(a, b, c)
		// Shape: one level per segment that is not empty once sanitised,
		// so a segment can never add a level of its own — and no more bytes
		// than a topic name may have.
		want := 0
		for _, p := range []string{a, b, c} {
			if topic.Safe(p) != "" {
				want++
			}
		}
		if len(got) > topic.MaxTopicLen {
			t.Fatalf("Join(%q, %q, %q) = %d bytes, past the limit", a, b, c, len(got))
		}
		if got != "" && strings.Count(got, "/")+1 != want {
			t.Fatalf("Join(%q, %q, %q) = %q: %d levels from %d segments", a, b, c, got, strings.Count(got, "/")+1, want)
		}
		if !utf8.ValidString(got) {
			t.Fatalf("Join(%q, %q, %q) = %q: invalid UTF-8", a, b, c, got)
		}
		if strings.HasPrefix(got, "$") {
			t.Fatalf("Join(%q, %q, %q) = %q: first level starts with $", a, b, c, got)
		}
		if got != "" && (strings.HasPrefix(got, "/") || strings.HasSuffix(got, "/") || strings.Contains(got, "//")) {
			t.Fatalf("Join(%q, %q, %q) = %q: empty level", a, b, c, got)
		}
		for _, r := range got {
			if r == '+' || r == '#' || r == ' ' || r == 0 ||
				(r < 0x20) || (r >= 0x7f && r <= 0x9f) ||
				(r >= 0xfdd0 && r <= 0xfdef) || r&0xfffe == 0xfffe ||
				r == 0x2028 || r == 0x2029 {
				t.Fatalf("Join(%q, %q, %q) = %q: carries %U", a, b, c, got, r)
			}
		}
	})
}
