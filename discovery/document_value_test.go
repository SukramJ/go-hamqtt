// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors. Portions derived from Home Assistant Core, Copyright The Home Assistant Authors, Apache-2.0.
// core citations: 2026.12.3 (Home Assistant; TestCoreCitationsArePinned)

package discovery_test

import (
	"encoding/json"
	"strings"
	"testing"

	"sukramj.dev/go-hamqtt/discovery"
)

// A device document Home Assistant refuses as a whole must not be called
// publishable: DEVICE_DISCOVERY_SCHEMA validates the device's
// configuration_url, the origin's support_url and the document's qos by value,
// and one failing value drops every component.
func TestContainRefusesDocumentsCoreDropsByValue(t *testing.T) {
	t.Parallel()
	three := 3
	cases := map[string]func(*discovery.Bundle){
		"configuration_url without scheme": func(b *discovery.Bundle) { b.Device.ConfigurationURL = "192.168.1.5" },
		"configuration_url ftp":            func(b *discovery.Bundle) { b.Device.ConfigurationURL = "ftp://nas.local/" },
		"configuration_url control char":   func(b *discovery.Bundle) { b.Device.ConfigurationURL = "http://a\tb/" },
		"support_url without scheme":       func(b *discovery.Bundle) { b.Origin.URL = "github.com/x/y" },
		"support_url ftp":                  func(b *discovery.Bundle) { b.Origin.URL = "ftp://nas.local/" },
		"qos 3":                            func(b *discovery.Bundle) { b.QoS = &three },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := validBundle()
			mutate(b)
			if c := discovery.Contain(b, discovery.ContainOptions{}); c.Publishable() {
				t.Fatal("Contain calls a document publishable that Home Assistant refuses whole")
			}
		})
	}

	ok := map[string]func(*discovery.Bundle){
		"http":          func(b *discovery.Bundle) { b.Device.ConfigurationURL = "http://192.168.1.5" },
		"https port":    func(b *discovery.Bundle) { b.Device.ConfigurationURL = "https://dev.local:8443/x" },
		"homeassistant": func(b *discovery.Bundle) { b.Device.ConfigurationURL = "homeassistant://config/devices" },
		"support https": func(b *discovery.Bundle) { b.Origin.URL = "https://github.com/x/y" },
		// cv.configuration_url (schemas.py:218 at 2026.12.3) takes this scheme
		// too.
		"support homeassistant": func(b *discovery.Bundle) { b.Origin.URL = "homeassistant://config" },
	}
	for name, mutate := range ok {
		t.Run("accepted "+name, func(t *testing.T) {
			t.Parallel()
			b := validBundle()
			mutate(b)
			if c := discovery.Contain(b, discovery.ContainOptions{}); !c.Publishable() {
				t.Fatalf("a URL core accepts was refused: %v", c.Err())
			}
		})
	}
}

// `"components": null` is not an object and core refuses the document over
// it; a bundle without components encodes an empty object instead.
func TestBundleWithoutComponentsEncodesAnEmptyObject(t *testing.T) {
	t.Parallel()
	b := validBundle()
	b.Components = nil
	raw, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"components":{}`) {
		t.Fatalf("nil components encoded as %s", raw)
	}
}
