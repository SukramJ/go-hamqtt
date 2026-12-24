// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors. Portions derived from Home Assistant Core, Copyright The Home Assistant Authors, Apache-2.0.

// core citations: 2026.12.2 (Home Assistant; TestCoreCitationsArePinned)

package publisher

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"

	"sukramj.dev/go-mqtt/protocol"
)

// The fuzz targets below are the standing guards of the inbound path: every
// one of them takes bytes a peer on the broker chooses — a `set` payload, a
// retained topic under the discovery prefix, a topic a subscription
// delivers. Each states the invariant it holds beyond "does not panic", so a
// corpus entry that breaks it names a contract, not just a crash.

// FuzzParseSet pins ParseSet over any payload a command topic can carry.
//
// Invariants: it never panics; an error is one of the two sentinels; a
// success is either Text or Params, never both; Params is valid JSON; and a
// plain value is its own fixed point — feeding the Text of a plain parse
// back in yields the same Text, which is what lets a consumer log and replay
// the value it acted on.
func FuzzParseSet(f *testing.F) {
	for _, s := range []string{
		"21.5", " on\n", "", "  \n", "ON", "0",
		`{"val":21.5}`, `{"val": true}`, `{"val":"eco"}`, `{"val":"say \"hi\""}`,
		`{"val":{"id":"netflix"}}`, `{"val":[1,2]}`, `{"id":"netflix","params":{}}`,
		`{"minutes": 5}`, `{}`, `[]`, `["HDMI_1","HDMI_2"]`, `{"val":null}`,
		`{"val":`, `[1,`, `{val: 1}`, `{"val":""}`, `{"val":"  "}`, `{"val":1,"val":null}`,
		"\ufeff{\"val\":1}", "{\"val\":\"\\u0000\"}", "\x00", "[" + strings.Repeat("[", 64),
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, payload []byte) {
		in := bytes.Clone(payload)
		v, err := ParseSet(payload)
		if !bytes.Equal(in, payload) {
			t.Fatalf("ParseSet wrote to its input: %q -> %q", in, payload)
		}
		if err != nil {
			if !errors.Is(err, ErrEmptySet) && !errors.Is(err, ErrMalformedSet) {
				t.Fatalf("ParseSet(%q) = %v, not a sentinel", payload, err)
			}
			if v.Text != "" || v.Params != nil {
				t.Fatalf("ParseSet(%q) returned a value with error %v: %+v", payload, err, v)
			}
			return
		}
		if v.Structured() {
			if v.Text != "" {
				t.Fatalf("ParseSet(%q) = Text %q and Params %q", payload, v.Text, v.Params)
			}
			if !json.Valid(v.Params) {
				t.Fatalf("ParseSet(%q) = Params %q, not JSON", payload, v.Params)
			}
			return
		}
		fzPlainFixedPoint(t, v.Text)
	})
}

// fzPlainFixedPoint checks that a Text a plain payload would carry parses
// back to itself. Only a Text that is a plain payload's own spelling is
// checked: a `val` string may legitimately carry spaces or open with `{`.
func fzPlainFixedPoint(t *testing.T, text string) {
	t.Helper()
	if text == "" || text != strings.TrimSpace(text) || text[0] == '{' || text[0] == '[' {
		return
	}
	again, err := ParseSet([]byte(text))
	if err != nil || again.Text != text || again.Structured() {
		t.Fatalf("ParseSet(%q) = %+v, %v; want the same Text back", text, again, err)
	}
}

// FuzzParseConfigTopic pins the parser the sweep uses to decide what a
// retained topic is, against the builders that render the same topics.
//
// Invariants: it never panics; a parse is exactly one of the three forms,
// each with its mandatory segments non-empty; a parse renders back to the
// topic it came from; and a topic the builders render from slash-free,
// non-empty segments parses back to those segments. A parse that does not
// round-trip is a sweep that retracts a topic other than the one it read.
func FuzzParseConfigTopic(f *testing.F) {
	for _, s := range [][5]string{
		{"homeassistant", "sensor", "node", "temp", ""},
		{"", "sensor", "node", "temp", ""},
		{"homeassistant/", "device", "node", "x", ""},
		{"ha", "light", "n", "o", "ha/device/n/config"},
		{"ha", "switch", "n", "o", "ha/switch/o/config"},
		{"ha", "", "", "", "ha/sensor//x/config"},
		{"ha", "", "", "", "ha//config"},
		{"ha", "", "", "", "ha/device//config"},
		{"a/b", "sensor", "n", "o", "a/b/sensor/n/o/config"},
		{"ha", "", "", "", "ha/a/b/c/d/config"},
		{"$share/g", "+", "#", "o", "$share/g/+/#/o/config"},
	} {
		f.Add(s[0], s[1], s[2], s[3], s[4])
	}
	f.Fuzz(func(t *testing.T, prefix, platform, node, object, raw string) {
		fzCheckConfigTopic(t, prefix, raw)
		entity := EntityConfigTopic(prefix, platform, node, object)
		fzCheckConfigTopic(t, prefix, entity)
		bundle := BundleConfigTopic(prefix, node)
		fzCheckConfigTopic(t, prefix, bundle)
		if !fzSegment(platform) || !fzSegment(node) || !fzSegment(object) {
			return
		}
		want := ConfigTopic{Platform: platform, NodeID: node, ObjectID: object}
		if platform == BundleSegment {
			// core reads `device/<node>/<obj>/config` as a device document
			// (components/mqtt/discovery.py:75-78, :617-628 at 2026.12.2).
			want = ConfigTopic{NodeID: node, ObjectID: object, Bundle: true}
		}
		if got, ok := ParseConfigTopic(prefix, entity); !ok || got != want {
			t.Fatalf("ParseConfigTopic(%q, %q) = %+v, %v; rendered from %q/%q/%q",
				prefix, entity, got, ok, platform, node, object)
		}
		if got, ok := ParseConfigTopic(prefix, bundle); !ok ||
			got != (ConfigTopic{NodeID: node, Bundle: true}) {
			t.Fatalf("ParseConfigTopic(%q, %q) = %+v, %v; rendered from node %q", prefix, bundle, got, ok, node)
		}
	})
}

// fzSegment reports whether s can stand as one topic level of a builder.
func fzSegment(s string) bool { return s != "" && !strings.Contains(s, "/") }

// fzCheckConfigTopic checks the shape and the round trip of one parse.
func fzCheckConfigTopic(t *testing.T, prefix, topic string) {
	t.Helper()
	got, ok := ParseConfigTopic(prefix, topic)
	if !ok {
		if got != (ConfigTopic{}) {
			t.Fatalf("ParseConfigTopic(%q, %q) refused with a value %+v", prefix, topic, got)
		}
		return
	}
	var back string
	switch {
	case got.Bundle:
		if got.Platform != "" || got.NodeID == "" {
			t.Fatalf("ParseConfigTopic(%q, %q) = malformed bundle %+v", prefix, topic, got)
		}
		back = BundleConfigTopic(prefix, got.NodeID)
		if got.ObjectID != "" {
			back = topicPrefix(prefix) + BundleSegment + "/" + got.NodeID + "/" + got.ObjectID + "/config"
		}
	case got.NodeID == "":
		if got.Platform == "" || got.ObjectID == "" {
			t.Fatalf("ParseConfigTopic(%q, %q) = malformed node-less entity %+v", prefix, topic, got)
		}
		back = topicPrefix(prefix) + got.Platform + "/" + got.ObjectID + "/config"
	default:
		if got.Platform == "" || got.ObjectID == "" {
			t.Fatalf("ParseConfigTopic(%q, %q) = malformed entity %+v", prefix, topic, got)
		}
		back = EntityConfigTopic(prefix, got.Platform, got.NodeID, got.ObjectID)
	}
	if back != topic {
		t.Fatalf("ParseConfigTopic(%q, %q) = %+v renders back as %q", prefix, topic, got, back)
	}
	if again := got.Topic(prefix); again != topic {
		t.Fatalf("%+v.Topic(%q) = %q, parsed from %q", got, prefix, again, topic)
	}
}

// FuzzFilterAgreesWithGoMQTT is the standing form of
// TestFilterRulesAgreeWithGoMQTT: the router's filter rules and matcher
// against go-mqtt's, over any filter and topic.
//
// Invariants: neither function panics on any string (MatchFilter is
// exported and reachable with filters no validation saw); ValidateFilter
// accepts exactly what protocol.ValidateTopicFilter accepts; and for an
// accepted filter and a valid topic name MatchFilter answers what
// protocol.MatchTopic answers — a disagreement is a route that fires on
// one side and not the other. For a filter both reject, MatchFilter must
// still not match a topic the filter does not literally equal when the
// filter carries no wildcard.
func FuzzFilterAgreesWithGoMQTT(f *testing.F) {
	for _, s := range [][2]string{
		{"a/b", "a/b"},
		{"a/+", "a/b"},
		{"a/#", "a"},
		{"#", "$SYS/x"},
		{"+/b", "$x/b"},
		{"$share/g/a/+", "a/b"},
		{"$share//a", "a"},
		{"$share/g+/a", "a"},
		{"$share/g", "g"},
		{"$share/g/", ""},
		{"a/#/b", "a/x/b"},
		{"a+/b", "a+/b"},
		{"", ""},
		{"/", "/"},
		{"+/+", "/"},
		{"a\x00", "a\x00"},
		{"\xff", "\xff"},
		{"$share/g/#", "$SYS/x"},
		{"homeassistant/+/+/+/set", "homeassistant/light/n/o/set"},
	} {
		f.Add(s[0], s[1])
	}
	f.Fuzz(func(t *testing.T, filter, topic string) {
		matched := MatchFilter(filter, topic)
		ours, theirs := ValidateFilter(filter), protocol.ValidateTopicFilter(filter)
		if (ours == nil) != (theirs == nil) {
			t.Fatalf("ValidateFilter(%q) = %v but protocol.ValidateTopicFilter = %v", filter, ours, theirs)
		}
		if ours != nil && !errors.Is(ours, ErrInvalidFilter) {
			t.Fatalf("ValidateFilter(%q) = %v, not ErrInvalidFilter", filter, ours)
		}
		if ours == nil && protocol.ValidateTopicName(topic) == nil {
			if want := protocol.MatchTopic(filter, topic); matched != want {
				t.Fatalf("MatchFilter(%q, %q) = %v but protocol.MatchTopic = %v", filter, topic, matched, want)
			}
		}
		if matched && !strings.HasPrefix(filter, sharedPrefix) && !strings.ContainsAny(filter, "+#") && filter != topic {
			t.Fatalf("MatchFilter(%q, %q) matched a different literal topic", filter, topic)
		}
	})
}

// FuzzMaintenance drives the maintenance handler through a running router
// over the in-memory broker, with any topic under `maintenance/set/`, any
// payload and either retain flag — what anyone allowed to publish on the
// instance's tree can send.
//
// Invariants: nothing panics; the restart path (observed by the
// synchronous Supervised call) is reached only by a live message on exactly
// `set/restart`; and a log level is set only by a live message on exactly
// `set/loglevel` whose value names that level. A wider match is a peer
// restarting or silencing the instance with a topic it was never offered.
func FuzzMaintenance(f *testing.F) {
	for _, s := range []struct {
		suffix, payload string
		retained        bool
	}{
		{"restart", "", false},
		{"restart", "", true},
		{"restart", "now", false},
		{"loglevel", "debug", false},
		{"loglevel", `{"val":"WARN"}`, false},
		{"loglevel", "", false},
		{"loglevel", "trace", false},
		{"loglevel", "debug", true},
		{"loglevel/x", "debug", false},
		{"restart/", "", false},
		{"", "x", false},
		{"+", "x", false},
		{"#", "", false},
		{"unknown", "\x1b[31m\nlevel=ERROR", false},
		{"loglevel", `{"val":null}`, false},
	} {
		f.Add(s.suffix, []byte(s.payload), s.retained)
	}
	f.Fuzz(func(t *testing.T, suffix string, payload []byte, retained bool) {
		var supervised, levels atomic.Int32
		var level slog.Level
		rig := newMaintenanceRig(t, InstanceConfig{
			Shutdown:    func() {},
			Supervised:  func() bool { supervised.Add(1); return true },
			SetLogLevel: func(l slog.Level) { levels.Add(1); level = l },
		}, CommandConfig{NormalizeSet: true, DeliverRetained: true})
		topic := "zendure/maintenance/set/" + suffix
		rig.send(topic, string(payload), retained)
		if supervised.Load() > 0 && (retained || suffix != "restart") {
			t.Fatalf("restart path reached by %q (retained %v)", topic, retained)
		}
		if levels.Load() == 0 {
			return
		}
		if retained || suffix != "loglevel" {
			t.Fatalf("log level set by %q (retained %v)", topic, retained)
		}
		v, err := ParseSet(payload)
		if err != nil || !strings.EqualFold(v.Text, fzLevelName(level)) {
			t.Fatalf("log level %v set from payload %q", level, payload)
		}
	})
}

// fzLevelName is the maintenance spelling of a slog level.
func fzLevelName(l slog.Level) string {
	if l == slog.LevelWarn {
		return "warn"
	}
	return strings.ToLower(l.String())
}
