// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package publisher

import (
	"context"
	"errors"
	"math"
	"testing"

	"sukramj.dev/go-hamqtt/discovery"
)

// TestNonFiniteIsNoValueEverywhere: NaN and the infinities are no value —
// null in the envelope, None on a raw topic, an error from a status object.
func TestNonFiniteIsNoValueEverywhere(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, v := range []any{math.NaN(), math.Inf(1), math.Inf(-1), float32(math.NaN())} {
		f := newFake()
		env := NewStatePublisher(f, StateConfig{})
		if _, err := env.PublishValue(ctx, "a/env", v, true); err != nil {
			t.Fatalf("envelope %v: %v", v, err)
		}
		if got := string(f.retained["a/env"]); got != `{"value":null,"available":true}` {
			t.Errorf("envelope %v = %s", v, got)
		}
		raw := NewStatePublisher(f, StateConfig{Encoding: discovery.RawEncoding})
		if _, err := raw.PublishValue(ctx, "a/raw", v, true); err != nil {
			t.Fatalf("raw %v: %v", v, err)
		}
		if got := string(f.retained["a/raw"]); got != "None" {
			t.Errorf("raw %v = %q, want None", v, got)
		}
		st := NewStatePublisher(f, StateConfig{Encoding: discovery.StatusObjectEncoding})
		if _, err := st.PublishStatus(ctx, "a/status", Observation{Value: v}); !errors.Is(err, ErrNonFiniteValue) {
			t.Errorf("status %v: err = %v, want ErrNonFiniteValue", v, err)
		}
	}
}

// TestATypedNilStatusValueIsRefused: a nil pointer in the interface is as
// much a missing value as nil itself.
func TestATypedNilStatusValueIsRefused(t *testing.T) {
	t.Parallel()
	f := newFake()
	st := NewStatePublisher(f, StateConfig{Encoding: discovery.StatusObjectEncoding})
	if _, err := st.PublishStatus(context.Background(), "a/status", Observation{Value: (*int)(nil)}); !errors.Is(err, ErrNilStatusValue) {
		t.Fatalf("err = %v, want ErrNilStatusValue", err)
	}
	if n := f.count("publish"); n != 0 {
		t.Fatalf("%d publishes", n)
	}
}

type celsius float64

// TestNonFiniteOfANamedOrPointedFloat: the rule goes by the value, not by
// its static type.
func TestNonFiniteOfANamedOrPointedFloat(t *testing.T) {
	t.Parallel()
	nan := math.NaN()
	for _, v := range []any{celsius(math.Inf(1)), &nan} {
		if !nonFinite(v) {
			t.Errorf("nonFinite(%T) = false", v)
		}
		if got, err := RenderRawValue(v); err != nil || string(got) != "None" {
			t.Errorf("RenderRawValue(%T) = %q, %v", v, got, err)
		}
	}
	if nonFinite((*float64)(nil)) || nonFinite(celsius(1)) {
		t.Error("a nil pointer or a finite value reported non-finite")
	}
}
