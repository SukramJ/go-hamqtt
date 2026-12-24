// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package payload

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// The decoders below read the *inbound* direction: the body of a service
// call a consumer receives, as JSON already unmarshalled into a
// map[string]any.
//
// They live here because every consumer of this module needs the same
// coercions and for the same reason: Home Assistant's templating decides
// what type reaches the wire, and a caller cannot control it. A
// `{{ value }}` template sends the string "42" where the author meant a
// number, `payload_on` sends whatever the platform's default spelling is,
// and an automation written by hand sends a JSON bool. A consumer that
// accepted only the declared Go type would reject a command that Home
// Assistant considers well formed, and the operator would see a control
// that does nothing.
//
// Nothing here touches a published string. These are the read side, which
// is why the reference consumer's golden payload pins correctly say
// nothing about them.

// ErrMissingParam is returned when a required key is absent from the
// request body. Wrapped with the offending key so a log line names it.
var ErrMissingParam = errors.New("payload: missing required param")

// ErrInvalidParam is returned when a key is present but its value cannot
// be coerced to the expected Go type.
var ErrInvalidParam = errors.New("payload: param has invalid type")

// ParamBool decodes a required bool param.
//
// JSON numbers (1 / 0) coerce to true / false because that is what Home
// Assistant's MQTT layer typically sends through `payload_on` /
// `payload_off` templates, and the listed string spellings are accepted
// for the same reason.
//
// The spelling list is deliberately exact rather than case-insensitive,
// and deliberately excludes "yes"/"no". This decoder coerces north-bound
// service-call JSON, where the set of spellings is whatever Home
// Assistant emits and is therefore knowable; a consumer's own coercion of
// *device* values against a parameter descriptor is a different boundary
// with a different set, and the two are not meant to converge. Widening
// this one to be generous would make a malformed automation look like a
// working one.
func ParamBool(params map[string]any, key string) (bool, error) {
	raw, ok := params[key]
	if !ok {
		return false, fmt.Errorf("%w: %q", ErrMissingParam, key)
	}
	switch v := raw.(type) {
	case bool:
		return v, nil
	case float64:
		return v != 0, nil
	case int:
		return v != 0, nil
	case string:
		switch v {
		case "true", "True", "TRUE", "1", "on", "ON":
			return true, nil
		case "false", "False", "FALSE", "0", "off", "OFF":
			return false, nil
		}
	}
	return false, fmt.Errorf("%w: %q", ErrInvalidParam, key)
}

// ParamFloat64 decodes a required float64 param.
//
// JSON-decoded numbers always arrive as float64; integer types and
// numeric strings are accepted too, which is what lets a plain
// `{{ value }}` template work without an explicit `| float` filter.
//
// A numeric string goes through [strconv.ParseFloat] rather than a
// scanning helper because ParseFloat rejects trailing garbage. "42xyz"
// must be an error: silently reading it as 42 would turn a typo in an
// automation into a command the operator never wrote. For the same reason a
// string must be decimal: ParseFloat's hexadecimal form (`0x1p4`), digit
// underscores and the spellings of NaN and the infinities are refused.
//
// The result is always finite. A NaN or an infinity — from a string, or a
// float a caller put into the map — is [ErrInvalidParam]: the params are a
// command's body, and converting a non-finite float to an integer, which is
// what a duration or a level does next, is implementation-defined in Go.
func ParamFloat64(params map[string]any, key string) (float64, error) {
	raw, ok := params[key]
	if !ok {
		return 0, fmt.Errorf("%w: %q", ErrMissingParam, key)
	}
	switch v := raw.(type) {
	case float64:
		if finite(v) {
			return v, nil
		}
	case float32:
		if finite(float64(v)) {
			return float64(v), nil
		}
	case int:
		return float64(v), nil
	case int32:
		return float64(v), nil
	case int64:
		return float64(v), nil
	case string:
		if !decimal(v) {
			break
		}
		if f, err := strconv.ParseFloat(v, 64); err == nil && finite(f) {
			return f, nil
		}
	}
	return 0, fmt.Errorf("%w: %q", ErrInvalidParam, key)
}

func finite(f float64) bool { return !math.IsNaN(f) && !math.IsInf(f, 0) }

// decimal reports whether s is spelled with decimal digits, a sign, a point
// and an exponent only — none of the hexadecimal, underscore, NaN or
// infinity forms [strconv.ParseFloat] also accepts.
func decimal(s string) bool {
	return s != "" && strings.Trim(s, "0123456789+-.eE") == "" && !strings.Contains(s, "_")
}

// ParamInt32 decodes a required int32 param.
//
// An out-of-RANGE input is an error rather than a truncation. Silent
// truncation would surprise a caller supplying a 64-bit index, and the
// surprise would arrive as a write to the wrong thing rather than as a
// rejected command. Numeric strings go through [strconv.ParseInt] for the
// trailing-garbage reason given on [ParamFloat64].
//
// A FRACTIONAL input is a different question and gets a different answer: a
// JSON number is a float64, Home Assistant sends `2.7` for a field a
// consumer declared as a step count, and that value is truncated toward zero
// to 2 rather than refused. Refusing would turn every slider that lands
// between two steps into a failed command, which is the worse of the two
// surprises — but it IS a truncation, so a consumer that needs rounding must
// read [ParamFloat64] and round it itself.
func ParamInt32(params map[string]any, key string) (int32, error) {
	raw, ok := params[key]
	if !ok {
		return 0, fmt.Errorf("%w: %q", ErrMissingParam, key)
	}
	const maxI32, minI32 = 1<<31 - 1, -(1 << 31)
	switch v := raw.(type) {
	case int32:
		return v, nil
	case int:
		if v > maxI32 || v < minI32 {
			return 0, fmt.Errorf("%w: %q overflows int32", ErrInvalidParam, key)
		}
		return int32(v), nil
	case int64:
		if v > maxI32 || v < minI32 {
			return 0, fmt.Errorf("%w: %q overflows int32", ErrInvalidParam, key)
		}
		return int32(v), nil
	case float64:
		if math.IsNaN(v) {
			return 0, fmt.Errorf("%w: %q is not a number", ErrInvalidParam, key)
		}
		if v > float64(maxI32) || v < float64(minI32) {
			return 0, fmt.Errorf("%w: %q overflows int32", ErrInvalidParam, key)
		}
		return int32(v), nil
	case string:
		if n, err := strconv.ParseInt(v, 10, 32); err == nil {
			return int32(n), nil
		}
	}
	return 0, fmt.Errorf("%w: %q", ErrInvalidParam, key)
}

// ParamString decodes a required string param. A numeric or bool value is
// formatted to its canonical string form, so a caller that wants the raw
// token does not have to type-switch for the case where Home Assistant sent
// a number. A float is written in plain decimal, never with an exponent: a
// JSON number always decodes as float64, and an id of seven digits or more
// sent unquoted must read `1000000`, not `1e+06`. A NaN or an infinity is
// [ErrInvalidParam].
func ParamString(params map[string]any, key string) (string, error) {
	raw, ok := params[key]
	if !ok {
		return "", fmt.Errorf("%w: %q", ErrMissingParam, key)
	}
	switch v := raw.(type) {
	case string:
		return v, nil
	case float64:
		if finite(v) {
			return strconv.FormatFloat(v, 'f', -1, 64), nil
		}
	case float32:
		if finite(float64(v)) {
			return strconv.FormatFloat(float64(v), 'f', -1, 32), nil
		}
	case bool, int, int32, int64:
		return fmt.Sprintf("%v", v), nil
	}
	return "", fmt.Errorf("%w: %q", ErrInvalidParam, key)
}
