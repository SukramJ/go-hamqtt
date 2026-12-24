// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors. Portions derived from Home Assistant Core, Copyright The Home Assistant Authors, Apache-2.0.

package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func blockingFor(t *testing.T, topic, payload string) []finding {
	t.Helper()
	line, err := json.Marshal(map[string]any{"topic": topic, "payload": json.RawMessage(payload)})
	if err != nil {
		t.Fatal(err)
	}
	findings, _, err := run(strings.NewReader(string(line)), "homeassistant")
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	var out []finding
	for _, f := range findings {
		if f.blocking {
			out = append(out, f)
		}
	}
	return out
}

// hacheck exits 1 for a device document Home Assistant drops whole
// (each of these is refused by core 2026.12.3's DEVICE_DISCOVERY_SCHEMA),
// for an entity Inspect's later rules refuse, and not for a document whose
// components inherit the shared options or for a migration request.
func TestHacheckJudgesTheDocumentAsCoreDoes(t *testing.T) {
	t.Parallel()
	const doc = "homeassistant/device/n/config"
	sensor := `"cmps":{"t":{"p":"sensor","uniq_id":"u","stat_t":"s"}}`
	refused := map[string][2]string{
		"no origin":              {doc, `{"dev":{"ids":["d"]},` + sensor + `}`},
		"no device":              {doc, `{"o":{"name":"p"},` + sensor + `}`},
		"device unknown key":     {doc, `{"dev":{"ids":["d"],"foo":1},"o":{"name":"p"},` + sensor + `}`},
		"document unknown key":   {doc, `{"foo":1,"dev":{"ids":["d"]},"o":{"name":"p"},` + sensor + `}`},
		"document tilde":         {doc, `{"~":"x","dev":{"ids":["d"]},"o":{"name":"p"},` + sensor + `}`},
		"origin without name":    {doc, `{"dev":{"ids":["d"]},"o":{"sw":"1"},` + sensor + `}`},
		"qos 3":                  {doc, `{"qos":3,"dev":{"ids":["d"]},"o":{"name":"p"},` + sensor + `}`},
		"configuration_url ftp":  {doc, `{"dev":{"ids":["d"],"cu":"ftp://x/"},"o":{"name":"p"},` + sensor + `}`},
		"command_topic wildcard": {doc, `{"cmd_t":"a/#","dev":{"ids":["d"]},"o":{"name":"p"},"cmps":{"w":{"p":"switch","uniq_id":"u"}}}`},
		"child id is the device's": {doc, `{"dev":{"ids":["d"]},"o":{"name":"p"},
			"child_devices":[{"ids":["d"],"cmps":{"t":{"p":"sensor","uniq_id":"v","stat_t":"s"}}}]}`},
		"entity unit against device class": {
			"homeassistant/sensor/n/t/config",
			`{"uniq_id":"u","stat_t":"s","dev_cla":"temperature","unit_of_meas":"W"}`,
		},
		"entity number min over max": {
			"homeassistant/number/n/t/config",
			`{"uniq_id":"u","cmd_t":"c","min":10,"max":1}`,
		},
		"entity state_topic wildcard": {"homeassistant/sensor/n/t/config", `{"uniq_id":"u","stat_t":"a/#/b"}`},
	}
	for name, c := range refused {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if len(blockingFor(t, c[0], c[1])) == 0 {
				t.Fatal("no blocking finding for a config Home Assistant refuses")
			}
		})
	}
	clean := map[string]string{
		"control":   `{"dev":{"ids":["d"]},"o":{"name":"p"},` + sensor + `}`,
		"migration": `{"migrate_discovery":true}`,
		"inherited shared options": `{"stat_t":"dev/s","cmd_t":"dev/set","dev":{"ids":["d"]},"o":{"name":"p"},
			"cmps":{"t":{"p":"sensor","uniq_id":"d_t"},"w":{"p":"switch","uniq_id":"d_w"}}}`,
		"shared option through the component's base": `{"stat_t":"~/s","dev":{"ids":["d"]},"o":{"name":"p"},
			"cmps":{"t":{"p":"sensor","uniq_id":"d_t","~":"dev"}}}`,
	}
	for name, payload := range clean {
		if fs := blockingFor(t, doc, payload); len(fs) != 0 {
			t.Errorf("%s: blocking findings for a document core accepts: %+v", name, fs)
		}
	}
}
