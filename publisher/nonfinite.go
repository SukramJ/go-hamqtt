// SPDX-License-Identifier: MIT
// Copyright (C) 2026 go-hamqtt authors.

package publisher

import (
	"encoding/json"
	"errors"
	"math"
	"reflect"
)

// maxNonFiniteDepth bounds the walk of [nullNonFinite]; a value nested
// deeper (or a cycle through interfaces) is refused rather than walked.
const maxNonFiniteDepth = 64

// marshalNoValue is json.Marshal under decision 70's rule for a composite
// value (HQ-P2-data-59): a NaN or infinity inside a map, slice or array
// whose elements are interfaces (an attribute map, a `payload.For`
// harvest, a []any of readings) becomes `null`, "no value", and the rest of
// the value is published. One inside a typed slot (a []float64, a struct
// field of a float type) has no JSON spelling and nothing to replace it
// with there: the marshal is refused with [ErrNonFiniteValue], a named
// error rather than encoding/json's. The walk runs only after a plain
// marshal failed, so a finite value costs nothing extra.
func marshalNoValue(v any) ([]byte, error) {
	b, err := json.Marshal(v)
	var unsupported *json.UnsupportedValueError
	if err == nil || !errors.As(err, &unsupported) {
		return b, err
	}
	clean, err := nullNonFinite(reflect.ValueOf(v), 0)
	if err != nil {
		return nil, err
	}
	return json.Marshal(clean)
}

// noValueInside is [marshalNoValue]'s rule for a value that is marshalled
// as part of another (the envelope's `value`): it returns v unchanged when
// v holds no non-finite float, else v with them nulled, or
// [ErrNonFiniteValue].
func noValueInside(v any) (any, error) {
	rv := reflect.ValueOf(v)
	if !hasNonFinite(rv, 0) {
		return v, nil
	}
	return nullNonFinite(rv, 0)
}

// nullNonFinite returns v with every non-finite float held by an interface
// slot replaced by nil; it rebuilds only the interface-holding maps and
// slices on the way and refuses a non-finite float in a typed slot.
func nullNonFinite(rv reflect.Value, depth int) (any, error) {
	if !rv.IsValid() {
		return nil, nil
	}
	if depth > maxNonFiniteDepth {
		return nil, ErrNonFiniteValue
	}
	switch rv.Kind() {
	case reflect.Interface, reflect.Pointer:
		if rv.IsNil() {
			return rv.Interface(), nil
		}
		if rv.Kind() == reflect.Pointer && !hasNonFinite(rv.Elem(), depth+1) {
			return rv.Interface(), nil
		}
		return nullNonFinite(rv.Elem(), depth+1)
	case reflect.Float32, reflect.Float64:
		if f := rv.Float(); math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, nil
		}
		return rv.Interface(), nil
	case reflect.Map:
		if !hasNonFinite(rv, depth) {
			return rv.Interface(), nil
		}
		if rv.Type().Elem().Kind() != reflect.Interface {
			return nil, ErrNonFiniteValue
		}
		out := reflect.MakeMapWithSize(rv.Type(), rv.Len())
		it := rv.MapRange()
		for it.Next() {
			e, err := nullNonFinite(it.Value(), depth+1)
			if err != nil {
				return nil, err
			}
			out.SetMapIndex(it.Key(), interfaceValue(rv.Type().Elem(), e))
		}
		return out.Interface(), nil
	case reflect.Slice, reflect.Array:
		if rv.Kind() == reflect.Slice && rv.IsNil() {
			return rv.Interface(), nil
		}
		if !hasNonFinite(rv, depth) {
			return rv.Interface(), nil
		}
		if rv.Type().Elem().Kind() != reflect.Interface {
			return nil, ErrNonFiniteValue
		}
		out := make([]any, rv.Len())
		for i := range rv.Len() {
			e, err := nullNonFinite(rv.Index(i), depth+1)
			if err != nil {
				return nil, err
			}
			out[i] = e
		}
		return out, nil
	default:
		if hasNonFinite(rv, depth) {
			// A struct carrying one: its float field is typed.
			return nil, ErrNonFiniteValue
		}
		return rv.Interface(), nil
	}
}

// interfaceValue is e as a value of interface type t (nil as t's zero).
func interfaceValue(t reflect.Type, e any) reflect.Value {
	if e == nil {
		return reflect.Zero(t)
	}
	return reflect.ValueOf(e)
}

// hasNonFinite reports a non-finite float anywhere below rv (exported
// struct fields only, as encoding/json reads them).
func hasNonFinite(rv reflect.Value, depth int) bool {
	if !rv.IsValid() || depth > maxNonFiniteDepth {
		// Past the cut-off the walk stops; a value that deep is left to
		// the marshal.
		return false
	}
	switch rv.Kind() {
	case reflect.Interface, reflect.Pointer:
		return !rv.IsNil() && hasNonFinite(rv.Elem(), depth+1)
	case reflect.Float32, reflect.Float64:
		f := rv.Float()
		return math.IsNaN(f) || math.IsInf(f, 0)
	case reflect.Map:
		it := rv.MapRange()
		for it.Next() {
			if hasNonFinite(it.Value(), depth+1) {
				return true
			}
		}
	case reflect.Slice, reflect.Array:
		for i := range rv.Len() {
			if hasNonFinite(rv.Index(i), depth+1) {
				return true
			}
		}
	case reflect.Struct:
		for i := range rv.NumField() {
			if rv.Type().Field(i).IsExported() && hasNonFinite(rv.Field(i), depth+1) {
				return true
			}
		}
	default:
		// Scalars other than floats, strings, channels and functions hold
		// no float.
	}
	return false
}
