// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors. Portions derived from Home Assistant Core, Copyright The Home Assistant Authors, Apache-2.0.
// core citations: 2026.12.4 (Home Assistant; TestCoreCitationsArePinned)

package discovery_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"sukramj.dev/go-hamqtt/discovery"
)

// A device document Home Assistant refuses as a whole must not be called
// publishable: DEVICE_DISCOVERY_SCHEMA validates the device's
// configuration_url, the origin's support_url and the document's qos by value,
// and one failing value drops every component. A URL is optional and
// decorative, so containment drops it and keeps the device; the qos decides how
// every component is subscribed, so it refuses the document.
func TestContainHandlesWhatCoreRefusesByValue(t *testing.T) {
	t.Parallel()
	three := 3
	b := validBundle()
	b.QoS = &three
	if c := discovery.Contain(b, discovery.ContainOptions{}); c.Publishable() {
		t.Fatal("Contain calls a document publishable that Home Assistant refuses whole")
	}

	const conf, support = "device.configuration_url", "origin.support_url"
	cases := map[string]struct {
		key, url string
	}{
		"configuration_url without scheme": {conf, "192.168.1.5"},
		"configuration_url ftp":            {conf, "ftp://nas.local/"},
		"configuration_url control char":   {conf, "http://a\tb/"},
		"configuration_url without host":   {conf, "http:////"},
		"configuration_url bad port":       {conf, "http://10.0.0.5:99999/"},
		"support_url without scheme":       {support, "github.com/x/y"},
		"support_url ftp":                  {support, "ftp://nas.local/"},
		"support_url without host":         {support, "https://"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := validBundle()
			if tc.key == conf {
				b.Device.ConfigurationURL = tc.url
			} else {
				b.Origin.URL = tc.url
			}
			c := discovery.Contain(b, discovery.ContainOptions{})
			if !c.Publishable() || c.Err() != nil {
				t.Fatalf("an unusable %s withholds the device: %v", tc.key, c.Err())
			}
			if c.Bundle.Device.ConfigurationURL != "" || c.Bundle.Origin.URL != "" {
				t.Errorf("the URL is still in the document: %q, %q", c.Bundle.Device.ConfigurationURL, c.Bundle.Origin.URL)
			}
			want := []discovery.StrippedKey{{Key: tc.key, Kind: discovery.KindDocumentValue}}
			if !slices.Equal(c.Stripped, want) {
				t.Errorf("Stripped = %v, want %v", c.Stripped, want)
			}
			if len(c.Findings.DocumentErrors()) != 1 {
				t.Errorf("findings = %v, want the refusal reported", c.Findings)
			}
			if b.Device.ConfigurationURL == "" && b.Origin.URL == "" {
				t.Error("Contain changed its input")
			}
			if again := discovery.Contain(c.Bundle, discovery.ContainOptions{}); len(again.Findings.DocumentErrors()) != 0 {
				t.Errorf("the contained document is still refused: %v", again.Err())
			}
			// Nothing else is excused with it.
			b.Device.Identifiers = nil
			if discovery.Contain(b, discovery.ContainOptions{}).Publishable() {
				t.Error("publishable without a device identity")
			}
		})
	}

	ok := map[string]func(*discovery.Bundle){
		"http":          func(b *discovery.Bundle) { b.Device.ConfigurationURL = "http://192.168.1.5" },
		"https port":    func(b *discovery.Bundle) { b.Device.ConfigurationURL = "https://dev.local:8443/x" },
		"homeassistant": func(b *discovery.Bundle) { b.Device.ConfigurationURL = "homeassistant://config/devices" },
		"support https": func(b *discovery.Bundle) { b.Origin.URL = "https://github.com/x/y" },
		// cv.configuration_url (schemas.py:218 at 2026.12.4) takes this scheme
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
