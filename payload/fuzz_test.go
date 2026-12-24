// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package payload

import (
	"math"
	"strconv"
	"testing"
)

// FuzzParams drives the string branch of the numeric decoders with
// arbitrary command text: a value they accept is finite, and a string
// ParamString hands back for an accepted float parses as that float again.
func FuzzParams(f *testing.F) {
	for _, s := range []string{"42", "-2.5", "1e3", "NaN", "Inf", "0x1p4", "1_000", "", " 1", "1e400"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		v, err := ParamFloat64(map[string]any{"k": s}, "k")
		if err != nil {
			return
		}
		if math.IsNaN(v) || math.IsInf(v, 0) {
			t.Fatalf("ParamFloat64(%q) = %v, a non-finite value", s, v)
		}
		out, err := ParamString(map[string]any{"k": v}, "k")
		if err != nil {
			t.Fatalf("ParamString(%v): %v", v, err)
		}
		if back, err := strconv.ParseFloat(out, 64); err != nil || back != v {
			t.Fatalf("ParamString(%v) = %q, which reads back as %v, %v", v, out, back, err)
		}
	})
}
