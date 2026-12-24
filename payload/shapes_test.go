// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package payload

import (
	"errors"
	"maps"
	"math"
	"strconv"
	"testing"
	"time"
)

type shapeInner struct {
	Name  string `payload:"info"`
	Model string `payload:"info"`
}

type shapeNilEmbedded struct {
	*shapeInner
	Serial string `payload:"info"`
}

type shapeSelf struct {
	*shapeSelf
	V string `payload:"info"`
}

type shapeMutualA struct {
	*shapeMutualB
	A string `payload:"info"`
}

type shapeMutualB struct {
	*shapeMutualA
	B string `payload:"info"`
}

type shapeOuterFirst struct {
	Name string `payload:"info"`
	shapeInner
}

type shapeOuterLast struct {
	shapeInner
	Name string `payload:"info"`
}

// shapeOuterUntagged: the outer Name is not part of the payload, and it
// still hides the promoted one — a selector `x.Name` never reaches the
// inner field either.
type shapeOuterUntagged struct {
	Name string
	shapeInner
}

type shapeTieA struct {
	Name string `payload:"info"`
}

type shapeTieB struct {
	Name string `payload:"info"`
}

// shapeTie: two promoted fields of one name at the same depth are
// ambiguous in Go and neither is harvested.
type shapeTie struct {
	shapeTieA
	shapeTieB
	Serial string `payload:"info"`
}

type shapeEmbeddedNonStruct struct {
	time.Duration
	Serial string `payload:"info"`
}

// TestHarvestShapes is the shape table HQ-P1-api-163/-164 ask for: every
// call returns, a nil embedded pointer contributes nothing, and a name
// resolves the way Go's promotion resolves it.
func TestHarvestShapes(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		obj  any
		want map[string]any
	}{
		{"nil embedded pointer", shapeNilEmbedded{Serial: "s"}, map[string]any{"serial": "s"}},
		{
			"set embedded pointer",
			shapeNilEmbedded{shapeInner: &shapeInner{Name: "n"}, Serial: "s"},
			map[string]any{"name": "n", "serial": "s"},
		},
		{"self embedding", shapeSelf{V: "v"}, map[string]any{"v": "v"}},
		{"self embedding, set", shapeSelf{shapeSelf: &shapeSelf{V: "inner"}, V: "outer"}, map[string]any{"v": "outer"}},
		{"mutual embedding", shapeMutualA{A: "a"}, map[string]any{"a": "a"}},
		{
			"mutual embedding, set",
			shapeMutualA{shapeMutualB: &shapeMutualB{B: "b"}, A: "a"},
			map[string]any{"a": "a", "b": "b"},
		},
		{
			"outer declared first",
			shapeOuterFirst{Name: "outer", shapeInner: shapeInner{Name: "inner", Model: "m"}},
			map[string]any{"name": "outer", "model": "m"},
		},
		{
			"outer declared last",
			shapeOuterLast{Name: "outer", shapeInner: shapeInner{Name: "inner", Model: "m"}},
			map[string]any{"name": "outer", "model": "m"},
		},
		{"outer zero hides inner", shapeOuterLast{shapeInner: shapeInner{Name: "inner"}}, map[string]any{}},
		{
			"untagged outer hides inner",
			shapeOuterUntagged{Name: "outer", shapeInner: shapeInner{Name: "inner"}},
			map[string]any{},
		},
		{"same-depth tie", shapeTie{shapeTieA{"a"}, shapeTieB{"b"}, "s"}, map[string]any{"serial": "s"}},
		{"embedded non-struct", shapeEmbeddedNonStruct{Duration: time.Second, Serial: "s"}, map[string]any{"serial": "s"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			done := make(chan map[string]any, 1)
			go func() { done <- For(tc.obj, Info) }()
			select {
			case got := <-done:
				if !maps.Equal(got, tc.want) {
					t.Errorf("For = %v, want %v", got, tc.want)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("For did not return")
			}
		})
	}
}

type shapeUnknownKind struct {
	Name   string `payload:"unknown"`
	Serial string `payload:"info"`
}

type shapeBadTags struct {
	Name   string `payload:"infos"`
	serial string `payload:"info"` //nolint:unused // the tag on an unexported field is what Check must report
	Model  string `payload:"info,alt=model_id"`
}

// TestUndeclaredKindMatchesNoField: Kind(0) and any undeclared kind
// stringify as "unknown"; a field tagged "unknown" must not be harvested
// for them (HQ-P1-api-165).
func TestUndeclaredKindMatchesNoField(t *testing.T) {
	t.Parallel()

	obj := shapeUnknownKind{Name: "n", Serial: "s"}
	for _, k := range []Kind{0, 4, 255} {
		if got := For(obj, k); len(got) != 0 {
			t.Errorf("For(kind %d) = %v, want nothing", k, got)
		}
	}
}

// TestCheckReportsTagMistakes: the harvest skips a misspelt kind and a tag
// on an unexported field without a word; Check is how a consumer's own test
// finds them.
func TestCheckReportsTagMistakes(t *testing.T) {
	t.Parallel()

	err := Check(shapeBadTags{})
	if err == nil {
		t.Fatal("Check accepted a misspelt kind and a tag on an unexported field")
	}
	for _, want := range []string{`Name`, `"infos"`, `serial`} {
		if !containsSub(err.Error(), want) {
			t.Errorf("Check error %q does not name %s", err, want)
		}
	}
	if err := Check(&shapeOuterLast{}); err != nil {
		t.Errorf("Check(valid) = %v", err)
	}
	if err := Check(shapeSelf{}); err != nil {
		t.Errorf("Check(self embedding) = %v", err)
	}
	if err := Check(42); err != nil {
		t.Errorf("Check(non-struct) = %v", err)
	}
	if err := Check(shapeUnknownKind{}); err == nil {
		t.Error(`Check accepted payload:"unknown"`)
	}
}

func containsSub(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// TestParamFloat64RefusesNonDecimal: the params are a command body, peer
// data; NaN and the infinities convert to an implementation-defined integer
// downstream, and hex floats are not the decimal the doc promises
// (HQ-P1-data-166).
func TestParamFloat64RefusesNonDecimal(t *testing.T) {
	t.Parallel()

	for _, raw := range []any{
		"NaN", "nan", "Inf", "+Inf", "-infinity", "0x1p4", "0x_1p4", "-0X1P4", "1_000",
		math.NaN(), math.Inf(1), float32(math.Inf(-1)),
	} {
		if v, err := ParamFloat64(map[string]any{"k": raw}, "k"); !errors.Is(err, ErrInvalidParam) {
			t.Errorf("ParamFloat64(%#v) = %v, %v; want ErrInvalidParam", raw, v, err)
		}
	}
	for raw, want := range map[string]float64{"1e3": 1000, "-2.5": -2.5, "+0.5": 0.5, "42": 42} {
		if v, err := ParamFloat64(map[string]any{"k": raw}, "k"); err != nil || v != want {
			t.Errorf("ParamFloat64(%q) = %v, %v; want %v", raw, v, err, want)
		}
	}
}

func TestParamInt32RefusesNaN(t *testing.T) {
	t.Parallel()

	for _, raw := range []any{math.NaN(), math.Inf(1), math.Inf(-1)} {
		if v, err := ParamInt32(map[string]any{"k": raw}, "k"); !errors.Is(err, ErrInvalidParam) {
			t.Errorf("ParamInt32(%v) = %v, %v; want ErrInvalidParam", raw, v, err)
		}
	}
}

// TestParamStringFormatsNumbersWithoutExponent: a JSON number always decodes
// as float64, so an id of seven digits or more sent unquoted arrived as
// "1e+06" (HQ-P1-data-167).
func TestParamStringFormatsNumbersWithoutExponent(t *testing.T) {
	t.Parallel()

	for raw, want := range map[float64]string{
		1000000: "1000000", 1234567: "1234567", 1e21: "1000000000000000000000", 2.5: "2.5", -0.125: "-0.125",
	} {
		if got, err := ParamString(map[string]any{"k": raw}, "k"); err != nil || got != want {
			t.Errorf("ParamString(%v) = %q, %v; want %q", raw, got, err, want)
		}
	}
	if got, err := ParamString(map[string]any{"k": float32(1e7)}, "k"); err != nil || got != "10000000" {
		t.Errorf("ParamString(float32 1e7) = %q, %v", got, err)
	}
	if _, err := ParamString(map[string]any{"k": math.NaN()}, "k"); !errors.Is(err, ErrInvalidParam) {
		t.Errorf("ParamString(NaN) = %v; want ErrInvalidParam", err)
	}
	// The round trip a consumer reading an integer id relies on.
	for _, v := range []float64{0, 1, -1, 999999, 1 << 52, -(1 << 52), 4503599627370495} {
		s, err := ParamString(map[string]any{"k": v}, "k")
		if err != nil {
			t.Fatal(err)
		}
		if n, err := strconv.ParseInt(s, 10, 64); err != nil || float64(n) != v {
			t.Errorf("ParamString(%v) = %q does not parse back", v, s)
		}
	}
}
