// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors. Portions derived from Home Assistant Core, Copyright The Home Assistant Authors, Apache-2.0.

package dump_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"sukramj.dev/go-hamqtt/internal/dump"
	"sukramj.dev/go-hamqtt/publisher"
)

// TestCoreReadsFollowsTheTopicMatcher: a config on a topic Home Assistant
// never reads creates no entity, so judging its body tells the operator
// nothing — the tools have to say the topic is the problem. The id class is
// discovery.IsCoreID; the platform must be one core subscribes for.
func TestCoreReadsFollowsTheTopicMatcher(t *testing.T) {
	t.Parallel()

	for topic, want := range map[string]bool{
		"homeassistant/sensor/node/obj/config":          true,
		"homeassistant/sensor/obj/config":               true,
		"homeassistant/device/node/config":              true,
		"homeassistant/device/node/obj/config":          true,
		"homeassistant/sensor/aa:bb.cc/temp/config":     false, // a MAC as node id
		"homeassistant/sensor/node/te.mp/config":        false,
		"homeassistant/device/aa:bb/config":             false,
		"homeassistant/device/node/o.b/config":          false,
		"homeassistant/not_a_platform/node/obj/config":  false,
		"homeassistant/sensor/knödel/obj/config":        false, // core's class is ASCII
		"homeassistant/binary_sensor/node-1/o_b/config": true,
	} {
		got, ok := dump.ParseTopic(topic, "homeassistant")
		if !ok {
			t.Errorf("%s: not parsed", topic)
			continue
		}
		if got.CoreReads() != want {
			t.Errorf("%s: CoreReads = %v, want %v", topic, got.CoreReads(), want)
		}
	}
}

// TestParseTopicAgreesWithThePublisher: the tools and the publisher's sweep
// read the same retained trees, and a topic one of them takes for a config
// Home Assistant reads while the other does not is a report that contradicts
// the runtime. Differential over a table plus everything FuzzParseTopic
// keeps in its corpus seeds.
func TestParseTopicAgreesWithThePublisher(t *testing.T) {
	t.Parallel()

	for _, topic := range parseTopicSeeds {
		assertSameParse(t, topic)
	}
}

// FuzzParseTopic runs the differential over any topic.
func FuzzParseTopic(f *testing.F) {
	for _, s := range parseTopicSeeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, topic string) {
		assertSameParse(t, topic)
	})
}

var parseTopicSeeds = []string{
	"homeassistant/sensor/node/obj/config",
	"homeassistant/sensor/obj/config",
	"homeassistant/device/node/config",
	"homeassistant/device/node/obj/config",
	"homeassistant/sensor//obj/config",
	"homeassistant//node/obj/config",
	"homeassistant/device//config",
	"homeassistant/device//obj/config",
	"homeassistant/device/node//config",
	"homeassistant/sensor/aa:bb/obj/config",
	"homeassistant/a/b/c/d/config",
	"homeassistant/config",
	"homeassistant//config",
	"homeassistant/sensor/config",
	"homeassistant/nope/node/obj/config",
	"homeassistant/device_tracker/node/phone/config",
	"other/sensor/node/obj/config",
	"homeassistant/sensor/node/obj/state",
}

func assertSameParse(t *testing.T, topic string) {
	t.Helper()
	d, dok := dump.ParseTopic(topic, "homeassistant")
	p, pok := publisher.ParseConfigTopic("homeassistant", topic)
	dReads := dok && d.CoreReads()
	pReads := pok && p.CoreReads()
	if dReads != pReads {
		t.Fatalf("%q: dump reads=%v (%+v, %v), publisher reads=%v (%+v, %v)",
			topic, dReads, d, dok, pReads, p, pok)
	}
	if dok != pok {
		t.Fatalf("%q: dump ok=%v, publisher ok=%v", topic, dok, pok)
	}
	if !dok {
		return
	}
	if (d.Form == dump.FormBundle) != p.Bundle || d.Platform != p.Platform ||
		d.Node != p.NodeID || d.Object != p.ObjectID {
		t.Fatalf("%q: dump %+v, publisher %+v", topic, d, p)
	}
}

// TestObjectRefusesWhatIsNotARetraction: only an empty payload retracts a
// config. A blank string or the JSON text `null` inside a string is a
// payload Home Assistant cannot parse as an object, and counting it as a
// retraction let a broken config pass the check with no finding.
func TestObjectRefusesWhatIsNotARetraction(t *testing.T) {
	t.Parallel()

	for _, raw := range []string{`"   "`, `"null"`, `" null "`, `"\t"`} {
		body, err := dump.Object(json.RawMessage(raw))
		if err == nil || body != nil {
			t.Errorf("%s: Object = %v, %v, want an error", raw, body, err)
		}
		if dump.IsEmpty(json.RawMessage(raw)) {
			t.Errorf("%s: IsEmpty, but it is not a retraction", raw)
		}
	}
}

// TestReadNamesTheLineOfAnOverlongRecord: a record past the reader's bound
// ends the run, and without the line number the operator has no way to find
// it in a capture of thousands of lines.
func TestReadNamesTheLineOfAnOverlongRecord(t *testing.T) {
	t.Parallel()

	var in bytes.Buffer
	in.WriteString("{\"topic\":\"a\"}\n")
	in.WriteString(`{"topic":"b","payload":"` + strings.Repeat("x", 9<<20) + "\"}\n")
	err := dump.Read(&in, func(dump.Record) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "line 2") {
		t.Fatalf("err = %v, want it to name line 2", err)
	}
	if !errors.Is(err, bufio.ErrTooLong) {
		t.Errorf("err = %v, want it to wrap bufio.ErrTooLong", err)
	}
}
