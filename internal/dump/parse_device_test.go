// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors. Portions derived from Home Assistant Core, Copyright The Home Assistant Authors, Apache-2.0.
// core citations: 2026.12.2 (Home Assistant; TestCoreCitationsArePinned)

package dump

import "testing"

// TestParseTopicDeviceWithNodeID: core reads `device/<node>/<obj>/config`
// as a device document (components/mqtt/discovery.py:75-78, :854 at
// 2026.12.2); read as platform `device`, the tools would judge a document
// as an entity config.
func TestParseTopicDeviceWithNodeID(t *testing.T) {
	t.Parallel()
	got, ok := ParseTopic("homeassistant/device/node/obj/config", "homeassistant")
	if !ok || got.Form != FormBundle || got.Node != "node" || got.Object != "obj" || got.Platform != "" {
		t.Fatalf("ParseTopic = %+v, %v; want a device document node/obj", got, ok)
	}
	if _, ok := ParseTopic("homeassistant/sensor/a/b/c/config", "homeassistant"); ok {
		t.Error("a five-level topic parsed")
	}
}
