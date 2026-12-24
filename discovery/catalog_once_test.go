// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package discovery_test

import (
	"testing"

	hacatalog "sukramj.dev/go-ha-catalog"

	"sukramj.dev/go-hamqtt/discovery"
	"sukramj.dev/go-hamqtt/model"
)

// maxBytesPerCall bounds the memory one ValidateBody, Validate or Inspect
// call allocates. A decode of the catalog per call (go-ha-catalog v0.5.0
// deep-copies on every Load) costs about 287 KB for LoadMQTT alone, so the
// bound bites on a reload long before it bites on ordinary growth of the
// checks.
const maxBytesPerCall = 128 << 10

// TestCatalogIsDecodedOncePerProcess guards go-ha-catalog CR-P1-api-155:
// Validate, ValidateBody and Inspect read one shared copy of the catalog
// instead of decoding it per call. Not parallel: the allocation count is the
// process's, and Go runs a sequential top-level test while no parallel test
// of the package runs.
func TestCatalogIsDecodedOncePerProcess(t *testing.T) {
	body := map[string]any{"name": "Power", "state_topic": "dev/power", "unique_id": "dev_power"}
	bundle := validBundle()
	calls := map[string]func(){
		"ValidateBody": func() { _ = discovery.ValidateBody(hacatalog.PlatformSensor, body) },
		"Validate":     func() { _ = discovery.Validate(bundle) },
		"Inspect":      func() { _ = discovery.Inspect(bundle, discovery.InspectOptions{}) },
	}
	for name, call := range calls {
		// The first call may decode.
		call()
		res := testing.Benchmark(func(b *testing.B) { //nolint:thelper // a benchmark body, not a helper
			b.ReportAllocs()
			for b.Loop() {
				call()
			}
		})
		if got := res.AllocedBytesPerOp(); got > maxBytesPerCall {
			t.Errorf("%s: %d bytes allocated per call, want at most %d: is the catalog decoded per call again?", name, got, maxBytesPerCall)
		}
	}
}

// TestCatalogCopyStaysPristine guards the other half of loading once: the
// shared copy is read, never written. It runs the whole equivalence corpus
// through Validate and Inspect, renders a bundle, and then compares the copy with a fresh
// decode.
func TestCatalogCopyStaysPristine(t *testing.T) {
	t.Parallel()
	for _, b := range equivalenceCorpus() {
		_ = discovery.Validate(b)
		_ = discovery.Inspect(b, discovery.InspectOptions{})
	}
	dev := testDevice()
	addr := dev.UID()
	entities := []model.Entity{sensor("temperature", "temperature", addr), sensor("power", "power", addr), newClimate(addr)}
	if _, err := discovery.Render(testContext(), dev, entities, discovery.Origin{Name: "x"}); err != nil {
		t.Fatalf("Render: %v", err)
	}
	ok, err := discovery.CatalogCopyIsPristine()
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("the shared catalog copy differs from a fresh decode: something in discovery wrote to it")
	}
}
