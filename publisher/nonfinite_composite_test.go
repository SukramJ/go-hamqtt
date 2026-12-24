// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package publisher

import (
	"errors"
	"math"
	"strings"
	"testing"
)

// Decision 70 inside a composite value (HQ-P2-data-59): a NaN in an
// interface slot of a map or slice is "no value" (`null`) and the rest of
// the value is published; one in a typed slot is refused with
// ErrNonFiniteValue, never encoding/json's anonymous error. Before the fix
// every case below failed the marshal and left the previous value retained.
func TestNonFiniteInsideACompositeValue(t *testing.T) {
	t.Parallel()
	nan := math.NaN()
	nulled := map[string]any{
		"map of any":   map[string]any{"a": 1.5, "b": nan},
		"slice of any": []any{1.0, math.Inf(1), "x"},
		"nested":       map[string]any{"r": []any{map[string]any{"v": nan}}},
	}
	for name, v := range nulled {
		env, err := Envelope{Value: v, Available: true}.JSON()
		if err != nil {
			t.Errorf("%s: envelope: %v", name, err)
		} else if !strings.Contains(string(env), "null") {
			t.Errorf("%s: envelope %s carries no null", name, env)
		}
		raw, err := RenderRawValue(v)
		if err != nil || !strings.Contains(string(raw), "null") {
			t.Errorf("%s: raw = %s, %v; want the value with null", name, raw, err)
		}
	}
	refused := map[string]any{
		"float slice": []float64{1, nan},
		"struct":      struct{ V float64 }{nan},
		"typed map":   map[string]float64{"a": nan},
	}
	for name, v := range refused {
		if _, err := (Envelope{Value: v}).JSON(); !errors.Is(err, ErrNonFiniteValue) {
			t.Errorf("%s: envelope err = %v, want ErrNonFiniteValue", name, err)
		}
		if _, err := RenderRawValue(v); !errors.Is(err, ErrNonFiniteValue) {
			t.Errorf("%s: raw err = %v, want ErrNonFiniteValue", name, err)
		}
	}
	p := &StatePublisher{}
	if _, _, err := p.marshalObservation(Observation{Value: map[string]any{"a": nan}}); !errors.Is(err, ErrNonFiniteValue) {
		t.Errorf("status object of a composite with NaN: err = %v, want ErrNonFiniteValue", err)
	}
	// A finite composite is untouched.
	if env, err := (Envelope{Value: map[string]any{"a": 1}}).JSON(); err != nil || string(env) != `{"value":{"a":1},"available":false}` {
		t.Errorf("finite composite: %s, %v", env, err)
	}
}

// marshalNaNAsNull renders its NaN itself, so its JSON is finite.
type marshalNaNAsNull struct{ F float64 }

func (marshalNaNAsNull) MarshalJSON() ([]byte, error) { return []byte(`{"f":null}`), nil }

// The status object refuses only what the marshal cannot spell (pre-merge
// P2-L2): a json.Marshaler that renders its own NaN and a finite value
// nested deeper than the walk's cut-off are published.
func TestStatusObjectRefusesOnlyWhatJSONCannotSpell(t *testing.T) {
	t.Parallel()
	p := &StatePublisher{}
	if _, _, err := p.marshalObservation(Observation{Value: marshalNaNAsNull{F: math.NaN()}}); err != nil {
		t.Errorf("a Marshaler with its own NaN: %v", err)
	}
	var deep any = 1.0
	for range maxNonFiniteDepth + 10 {
		deep = []any{deep}
	}
	if _, _, err := p.marshalObservation(Observation{Value: deep}); err != nil {
		t.Errorf("a finite value nested deep: %v", err)
	}
}
