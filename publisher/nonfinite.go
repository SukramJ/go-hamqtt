// SPDX-License-Identifier: MIT
// Copyright (C) 2026 go-hamqtt authors.

package publisher

import (
	"encoding/json"
	"errors"
	"math"
	"reflect"
)

// maxNonFiniteDepth bounds the walk of [nfWalk.null]; a value nested
// deeper is refused rather than walked.
const maxNonFiniteDepth = 64

// errValueCycle is the walk's answer for a value that contains itself,
// which encoding/json refuses as well; it is not [ErrNonFiniteValue],
// because the value's trouble is its shape, not a float (HQ-P4-data-141).
var errValueCycle = errors.New("publisher: value contains a cycle")

// walkKey identifies a map, slice or pointer on the walk's current path,
// as encoding/json's cycle check does: the same pointer with the same
// length is the same value.
type walkKey struct {
	ptr uintptr
	n   int
}

// nfWalk is one walk over a value. path holds the maps, slices and
// pointers between the root and the element being visited, so a value that
// contains itself is recognised at its second visit instead of being
// unrolled to [maxNonFiniteDepth] — which, with two edges back to the
// root, is 2^64 visits (HQ-P4-data-141, a regression of HQ-P2-data-59's
// walk).
type nfWalk struct {
	path map[walkKey]struct{}
}

// enter records rv on the path; it reports false when rv is already on it
// (a cycle). leave must follow a true enter. Values that cannot hold a
// reference back (everything but a non-nil map, slice or pointer) are not
// recorded.
func (w *nfWalk) enter(rv reflect.Value) (walkKey, bool) {
	var k walkKey
	switch rv.Kind() {
	case reflect.Map, reflect.Pointer:
		if rv.IsNil() {
			return k, true
		}
		k = walkKey{ptr: rv.Pointer()}
	case reflect.Slice:
		if rv.IsNil() {
			return k, true
		}
		k = walkKey{ptr: rv.Pointer(), n: rv.Len()}
	default:
		return k, true
	}
	if _, ok := w.path[k]; ok {
		return k, false
	}
	if w.path == nil {
		w.path = make(map[walkKey]struct{})
	}
	w.path[k] = struct{}{}
	return k, true
}

func (w *nfWalk) leave(k walkKey) {
	if k != (walkKey{}) {
		delete(w.path, k)
	}
}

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
	var w nfWalk
	clean, err := w.null(reflect.ValueOf(v), 0)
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
	var w nfWalk
	if !w.has(rv, 0) {
		return v, nil
	}
	return w.null(rv, 0)
}

// hasNonFinite reports a non-finite float anywhere below rv; see
// [nfWalk.has].
func hasNonFinite(rv reflect.Value) bool {
	var w nfWalk
	return w.has(rv, 0)
}

// null returns v with every non-finite float held by an interface slot
// replaced by nil; it rebuilds only the interface-holding maps and slices
// on the way and refuses a non-finite float in a typed slot. A part that
// holds no non-finite float is returned as it is, a reference back to a
// value on the path included, so a cycle reaches the marshal, which
// refuses it.
func (w *nfWalk) null(rv reflect.Value, depth int) (any, error) {
	if !rv.IsValid() {
		return nil, nil
	}
	if depth > maxNonFiniteDepth {
		return nil, ErrNonFiniteValue
	}
	switch rv.Kind() {
	case reflect.Interface, reflect.Pointer, reflect.Slice:
		if rv.IsNil() {
			return rv.Interface(), nil
		}
	default:
	}
	// has enters and leaves rv itself, so it runs before rv is entered.
	if !w.has(rv, depth) {
		return rv.Interface(), nil
	}
	k, ok := w.enter(rv)
	if !ok {
		return nil, errValueCycle
	}
	defer w.leave(k)
	switch rv.Kind() {
	case reflect.Interface, reflect.Pointer:
		return w.null(rv.Elem(), depth+1)
	case reflect.Float32, reflect.Float64:
		// has is true: the float is NaN or an infinity, "no value".
		return nil, nil
	case reflect.Map:
		if rv.Type().Elem().Kind() != reflect.Interface {
			return nil, ErrNonFiniteValue
		}
		out := reflect.MakeMapWithSize(rv.Type(), rv.Len())
		it := rv.MapRange()
		for it.Next() {
			e, err := w.null(it.Value(), depth+1)
			if err != nil {
				return nil, err
			}
			out.SetMapIndex(it.Key(), interfaceValue(rv.Type().Elem(), e))
		}
		return out.Interface(), nil
	case reflect.Slice, reflect.Array:
		if rv.Type().Elem().Kind() != reflect.Interface {
			return nil, ErrNonFiniteValue
		}
		out := make([]any, rv.Len())
		for i := range rv.Len() {
			e, err := w.null(rv.Index(i), depth+1)
			if err != nil {
				return nil, err
			}
			out[i] = e
		}
		return out, nil
	default:
		// A struct carrying one: its float field is typed.
		return nil, ErrNonFiniteValue
	}
}

// interfaceValue is e as a value of interface type t (nil as t's zero).
func interfaceValue(t reflect.Type, e any) reflect.Value {
	if e == nil {
		return reflect.Zero(t)
	}
	return reflect.ValueOf(e)
}

// has reports a non-finite float anywhere below rv (exported struct fields
// only, as encoding/json reads them).
func (w *nfWalk) has(rv reflect.Value, depth int) bool {
	if !rv.IsValid() || depth > maxNonFiniteDepth {
		// Past the cut-off the walk stops; a value that deep is left to
		// the marshal.
		return false
	}
	k, ok := w.enter(rv)
	if !ok {
		// A cycle: left to the marshal, which refuses it.
		return false
	}
	defer w.leave(k)
	switch rv.Kind() {
	case reflect.Interface, reflect.Pointer:
		return !rv.IsNil() && w.has(rv.Elem(), depth+1)
	case reflect.Float32, reflect.Float64:
		f := rv.Float()
		return math.IsNaN(f) || math.IsInf(f, 0)
	case reflect.Map:
		it := rv.MapRange()
		for it.Next() {
			if w.has(it.Value(), depth+1) {
				return true
			}
		}
	case reflect.Slice, reflect.Array:
		for i := range rv.Len() {
			if w.has(rv.Index(i), depth+1) {
				return true
			}
		}
	case reflect.Struct:
		for i := range rv.NumField() {
			if rv.Type().Field(i).IsExported() && w.has(rv.Field(i), depth+1) {
				return true
			}
		}
	default:
		// Scalars other than floats, strings, channels and functions hold
		// no float.
	}
	return false
}
