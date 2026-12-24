// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package topic_test

import (
	"errors"
	"strings"
	"testing"

	"sukramj.dev/go-hamqtt/model"
	"sukramj.dev/go-hamqtt/topic"
)

// TestDefaultRendersNoTopicForASlotWithoutAnAddress: a slot that names no
// device addresses nothing, and rendering it put the datapoint on the
// layout's root (`r`, `r/set`, `r/availability`) — or on the empty topic,
// which a broker refuses. "" is the layout's "no topic, do not publish", as
// Pulse and SmartHome.Availability already answer.
func TestDefaultRendersNoTopicForASlotWithoutAnAddress(t *testing.T) {
	t.Parallel()

	for _, d := range []topic.Default{{Root: "r"}, {}} {
		for _, s := range []model.Slot{{}, {Bucket: model.BucketValues, Path: []string{"x"}}} {
			if got := d.State(s); got != "" {
				t.Errorf("%+v State(%+v) = %q, want no topic", d, s, got)
			}
			if got := d.Command(s); got != "" {
				t.Errorf("%+v Command(%+v) = %q, want no topic", d, s, got)
			}
			if got := d.Availability(s); got != "" {
				t.Errorf("%+v Availability(%+v) = %q, want no topic", d, s, got)
			}
		}
	}
}

// TestJoinRendersNoTopicPastTheMQTTLimit: a topic name is at most 65 535
// bytes on the wire, and Safe can triple a segment (an invalid byte becomes
// U+FFFD). A longer result is refused by the client at publish; "" says so
// where the topic is made.
func TestJoinRendersNoTopicPastTheMQTTLimit(t *testing.T) {
	t.Parallel()

	if got := topic.Join("r", strings.Repeat("\xff", 25000)); got != "" {
		t.Errorf("Join of a 75 002-byte topic = %d bytes, want no topic", len(got))
	}
	exact := strings.Repeat("a", topic.MaxTopicLen-2)
	if got := topic.Join("r", exact); len(got) != topic.MaxTopicLen {
		t.Errorf("Join of exactly %d bytes = %d bytes", topic.MaxTopicLen, len(got))
	}
}

// TestNewSmartHomeRefusesANameNoTopicCanCarry: the name opens every topic of
// the instance, and a name with a control, a space, an invalid byte or a
// non-character makes every one of them a topic the broker refuses. Refused
// at start with ErrInvalidName rather than on every publish.
func TestNewSmartHomeRefusesANameNoTopicCanCarry(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"a\xff", "a\x01", "a b", "a ", "a﷐", "a\x7f", "a\u009b"} {
		if _, err := topic.NewSmartHome(name); !errors.Is(err, topic.ErrInvalidName) {
			t.Errorf("NewSmartHome(%q) err = %v, want ErrInvalidName", name, err)
		}
		if _, err := topic.NewSmartHomeMultiLevel("x/" + name); !errors.Is(err, topic.ErrInvalidName) {
			t.Errorf("NewSmartHomeMultiLevel(%q) err = %v, want ErrInvalidName", "x/"+name, err)
		}
	}
	// What Safe leaves alone stays legal: non-ASCII letters and `$` inside.
	for _, name := range []string{"wohnung", "küche", "a$b", "温度"} {
		if _, err := topic.NewSmartHome(name); err != nil {
			t.Errorf("NewSmartHome(%q): %v", name, err)
		}
	}
	if _, err := topic.NewSmartHomeMultiLevel("a/b"); err != nil {
		t.Errorf("multi-level a/b: %v", err)
	}
}
