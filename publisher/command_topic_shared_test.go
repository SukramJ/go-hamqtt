// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package publisher

import (
	"context"
	"strings"
	"testing"

	hacatalog "sukramj.dev/go-ha-catalog"

	"sukramj.dev/go-hamqtt/discovery"
	"sukramj.dev/go-hamqtt/topic"
)

// Two device names can keep distinct node ids and still render one command
// topic, because topic.Safe folds characters topic.SlugID tells apart. A
// command for one device then reaches both, so the second document is
// reported when it is published. It is published all the same: two devices
// may share a command topic on purpose.
func TestACommandTopicOfTwoDevicesIsReported(t *testing.T) {
	t.Parallel()
	const msg = "publisher.bundle.command_topic_shared"
	ctx := context.Background()
	device := func(name string) *discovery.Bundle {
		return &discovery.Bundle{
			NodeID: topic.SlugID(name),
			Device: discovery.DeviceInfo{Identifiers: []string{name}, Name: name},
			Origin: discovery.Origin{Name: "go-hamqtt"},
			Components: map[string]discovery.Component{"power": {
				Platform: hacatalog.PlatformSwitch, UniqueID: topic.SlugID(name) + "_power",
				CommandTopic: topic.Join("bridge", name, "set"),
			}},
		}
	}
	a, b := device("温/度"), device("温_度")
	if a.NodeID == b.NodeID || a.Components["power"].CommandTopic != b.Components["power"].CommandTopic {
		t.Fatalf("fixture: node ids %q, %q; command topics %q, %q", a.NodeID, b.NodeID,
			a.Components["power"].CommandTopic, b.Components["power"].CommandTopic)
	}

	log := &syncLog{}
	r := New(newFake(), Config{Logger: log.logger()})
	publish := func(b *discovery.Bundle, want int) {
		t.Helper()
		if _, err := r.PublishBundle(ctx, b); err != nil {
			t.Fatal(err)
		}
		if got := countMsg(log.String(), msg); got != want {
			t.Fatalf("%d warnings, want %d:\n%s", got, want, log.String())
		}
	}
	publish(a, 0)
	publish(b, 1)
	if !strings.Contains(log.String(), "command_topic=bridge/温_度/set") {
		t.Errorf("the warning does not name the topic:\n%s", log.String())
	}
	// Said once for a document that keeps the topic, whatever else changes.
	b.Device.Name = "renamed"
	publish(b, 1)
	publish(a, 1)

	// A retracted document holds nothing any more.
	if err := r.Retract(ctx, a.Topic(r.Prefix()), b.Topic(r.Prefix())); err != nil {
		t.Fatal(err)
	}
	publish(b, 1)

	// Documents of one device share its command topics legitimately.
	c, d := device("one"), device("one")
	c.SharedDevice, d.SharedDevice = true, true
	d.NodeID = "one_b"
	other := d.Components["power"]
	other.UniqueID = "one_b_power"
	d.Components["power"] = other
	publish(c, 1)
	publish(d, 1)
}
