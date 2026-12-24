// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors. Portions derived from Home Assistant Core, Copyright The Home Assistant Authors, Apache-2.0.
// core citations: 2026.12.3 (Home Assistant; TestCoreCitationsArePinned)

package discovery

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

// coverLegacyTilt and coverTiltPositions are LEGACY_TILT_OPTIONS and
// TILT_POSITION_OPTIONS (components/mqtt/cover.py:107-113 at 2026.12.3).
var (
	coverLegacyTilt    = []string{"tilt_opened_value", "tilt_closed_value"}
	coverTiltPositions = []string{"tilt_start_angle", "tilt_end_angle", "open_tilt_position", "closed_tilt_positions"}
)

// cover applies the tilt part of cover's validate_options
// (components/mqtt/cover.py:199-228 at 2026.12.3): the two angles come
// together and differ, the legacy tilt values do not mix with the four new
// keys, and the open tilt position, as resolve_tilt_positions (:134-154)
// derives it, is none of the closed ones. validate_options runs only on a
// config the schema accepted (:295-303), so
// a legacy or new tilt key whose own value the schema refuses (reported by
// coreValues or constraints) skips these checks.
func (in *inspector) cover(key string, body map[string]any) {
	for _, name := range slices.Concat(coverLegacyTilt, coverTiltPositions) {
		if in.ignore[name] {
			return
		}
		v, have := body[name]
		if !have {
			continue
		}
		if rule := coreValueRules[name]; rule != nil && rule(v) != "" {
			return
		}
	}
	if v, have := body["closed_tilt_positions"]; have &&
		intInListProblem(in.t.mqtt.Platforms["cover"].Keys["closed_tilt_positions"], v) != "" {
		return
	}
	_, start := body["tilt_start_angle"]
	_, end := body["tilt_end_angle"]
	if start != end {
		in.comp(KindKeyGroup, key, SeverityError, []string{"tilt_start_angle", "tilt_end_angle"}, fmt.Sprintf(
			"%s: tilt_start_angle and tilt_end_angle must be set together; Home Assistant refuses the entity", key))
		return
	}
	if start && pyNum(body["tilt_start_angle"]) == pyNum(body["tilt_end_angle"]) {
		in.comp(KindKeyValue, key, SeverityError, []string{"tilt_start_angle", "tilt_end_angle"}, fmt.Sprintf(
			"%s: tilt_start_angle and tilt_end_angle must differ; Home Assistant refuses the entity", key))
		return
	}
	legacy := presentKeys(body, coverLegacyTilt)
	positions := presentKeys(body, coverTiltPositions)
	if len(legacy) > 0 && len(positions) > 0 {
		in.comp(KindKeyGroup, key, SeverityError, append(legacy, positions...), fmt.Sprintf(
			"%s: %s cannot be used together with %s; Home Assistant refuses the entity",
			key, strings.Join(legacy, ", "), strings.Join(positions, ", ")))
		return
	}
	open, closed := resolveTiltPositions(body)
	if slices.Contains(closed, open) {
		in.comp(KindKeyValue, key, SeverityError, presentKeys(body, coverTiltPositions), fmt.Sprintf(
			"%s: the open tilt position %v is one of the closed tilt positions %v; Home Assistant refuses the entity",
			key, open, closed))
	}
}

// resolveTiltPositions is resolve_tilt_positions (components/mqtt/cover.py:134-154
// at 2026.12.3) over a body the schema accepted: the open position is the
// configured one, else derived from the two angles with Python's round
// (half to even) and clamped to 0..100, else 100; the closed positions are
// the configured ones, else the end whose angle is flattest (both on a tie),
// else 100 when the open position is 0 and 0 otherwise.
func resolveTiltPositions(body map[string]any) (open float64, closed []float64) {
	_, haveStart := body["tilt_start_angle"]
	_, haveEnd := body["tilt_end_angle"]
	angles := haveStart && haveEnd
	start, end := pyNum(body["tilt_start_angle"]), pyNum(body["tilt_end_angle"])
	if v, have := body["open_tilt_position"]; have && v != nil {
		open = pyNum(v)
	} else if angles {
		open = math.Min(math.Max(math.RoundToEven(-start*100/(end-start)), 0), 100)
	} else {
		open = 100
	}
	if v, have := body["closed_tilt_positions"]; have && v != nil {
		values := []any{v}
		if list, ok := v.([]any); ok {
			values = list
		}
		for _, x := range values {
			closed = append(closed, pyNum(x))
		}
	} else if angles {
		flattest := math.Max(math.Abs(start), math.Abs(end))
		if math.Abs(start) == flattest {
			closed = append(closed, 0)
		}
		if math.Abs(end) == flattest {
			closed = append(closed, 100)
		}
	} else if open == 0 {
		closed = []float64{100}
	} else {
		closed = []float64{0}
	}
	return open, closed
}

// pyNum is the numeric value of a JSON number or bool, as Python's
// arithmetic and == see it (true is 1). Anything else is 0; callers pass
// only values the schema accepted.
func pyNum(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case bool:
		if x {
			return 1
		}
	}
	return 0
}

// presentKeys lists the names of keys that body carries, in keys' order.
func presentKeys(body map[string]any, keys []string) []string {
	var out []string
	for _, k := range keys {
		if _, have := body[k]; have {
			out = append(out, k)
		}
	}
	return out
}

// climate applies climate's `modes` validator
// (components/mqtt/climate.py:274-284 at 2026.12.3): one value or a list, and
// every entry must be an HVACMode value, written exactly
// ("OFF" and 1 are refused; null and [] pass as an empty list). The values
// are go-ha-catalog's `hvac_mode` enum, the HVACMode members of the same
// core snapshot. Measured with probatio 0.13.0, core's pin.
func (in *inspector) climate(key string, body map[string]any) {
	v, have := body["modes"]
	if !have || v == nil || in.ignore["modes"] || len(in.t.hvacModes) == 0 {
		return
	}
	values := []any{v}
	if list, ok := v.([]any); ok {
		values = list
	}
	var bad []string
	for _, x := range values {
		if s, ok := x.(string); !ok || !slices.Contains(in.t.hvacModes, s) {
			bad = append(bad, quoteValue(x))
		}
	}
	if len(bad) > 0 {
		in.comp(KindKeyValue, key, SeverityError, []string{"modes"}, fmt.Sprintf(
			"%s: modes %s is not one of %s; Home Assistant refuses the entity",
			key, strings.Join(bad, ", "), strings.Join(in.t.hvacModes, ", ")))
	}
}
