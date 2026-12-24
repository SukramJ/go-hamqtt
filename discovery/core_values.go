// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors. Portions derived from Home Assistant Core, Copyright The Home Assistant Authors, Apache-2.0.
// core citations: 2026.12.3 (Home Assistant; TestCoreCitationsArePinned)

// Structure: parallel to homeassistant/components/mqtt/util.py (Home Assistant Core) — one function per
// validator, so that a new core release is compared validator by validator.

package discovery

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	hacatalog "sukramj.dev/go-ha-catalog"
)

// The value validators of core's MQTT schemas that go-ha-catalog does not
// carry (it records a key's type, never the validator function). Each
// returns "" for a value core accepts and otherwise the reason it refuses
// it, cited to the line at 2026.12.3.

// topicProblem is valid_topic (components/mqtt/util.py:253-292): cv.string
// (a number is coerced, null, a list and an object are refused), not empty,
// at most 65 535 bytes, no NUL, no control character (U+0000–U+001F,
// U+007F–U+009F), no non-character (U+FDD0–U+FDEF, U+xFFFE, U+xFFFF).
//
// The UTF-8 check core makes on the encoded topic cannot be repeated here:
// encoding/json has already replaced what does not encode.
func topicProblem(v any) string {
	s, ok := coreString(v)
	if !ok {
		return "a topic must be a string"
	}
	if s == "" {
		return "a topic must not be empty"
	}
	if len(s) > 65535 {
		return "a topic must not be longer than 65535 bytes"
	}
	for _, r := range s {
		switch {
		case r == 0:
			return "a topic must not contain a null character"
		case r <= 0x1f || (r >= 0x7f && r <= 0x9f):
			return "a topic must not contain control characters"
		case (r >= 0xfdd0 && r <= 0xfdef) || r&0xfffe == 0xfffe:
			return "a topic must not contain non-characters"
		}
	}
	return ""
}

// subscribeTopicProblem is valid_subscribe_topic (util.py:295-320): a `+`
// occupies a whole level, a `#` is the last character and follows a `/`
// (or stands alone).
func subscribeTopicProblem(v any) string {
	if msg := topicProblem(v); msg != "" {
		return msg
	}
	s, _ := coreString(v)
	for i := range len(s) {
		if s[i] != '+' {
			continue
		}
		if (i > 0 && s[i-1] != '/') || (i < len(s)-1 && s[i+1] != '/') {
			return "a single-level wildcard must occupy an entire level of the filter"
		}
	}
	if i := strings.IndexByte(s, '#'); i != -1 {
		if i != len(s)-1 {
			return "a multi-level wildcard must be the last character of the filter"
		}
		if len(s) > 1 && s[i-1] != '/' {
			return "a multi-level wildcard must follow a topic level separator"
		}
	}
	return ""
}

// publishTopicProblem is valid_publish_topic (util.py:332-338): no wildcard
// at all.
func publishTopicProblem(v any) string {
	if msg := topicProblem(v); msg != "" {
		return msg
	}
	s, _ := coreString(v)
	if strings.ContainsAny(s, "+#") {
		return "wildcards cannot be used in topic names"
	}
	return ""
}

// topicKindFor tells which topic validator core applies to a body key: the
// command topics and the two set-topics are published to
// (valid_publish_topic), every other `…_topic` key is subscribed to
// (valid_subscribe_topic). It returns "" for any other key, a bare `topic`
// included: an availability entry's is checked where the entry is, and
// camera's and tag's own (components/mqtt/camera.py:46, tag.py:47, a
// subscribe topic) is not checked here. Read from the platform schemas of
// components/mqtt at 2026.12.3 (apart from vacuum below, every
// `valid_publish_topic` is on a `*_command_topic`, `set_position_topic` or
// `set_fan_speed_topic`). The one platform exception: vacuum's `state_topic`
// is validated as a publish topic (components/mqtt/vacuum.py:180 at
// 2026.12.3).
func topicKindFor(platform, key string) string {
	if platform == "vacuum" && key == "state_topic" {
		return "publish"
	}
	switch {
	case strings.HasSuffix(key, "command_topic"), key == "set_position_topic", key == "set_fan_speed_topic":
		return "publish"
	case strings.HasSuffix(key, "_topic"):
		return "subscribe"
	}
	return ""
}

// qosProblem is valid_qos_schema (util.py:370-373): coerced to an int, then
// one of 0, 1 and 2. The coercion truncates a float (1.5 is 1) and parses a
// decimal string.
func qosProblem(v any) string {
	var n float64
	switch x := v.(type) {
	case float64:
		n = math.Trunc(x)
	case bool:
		if x {
			n = 1
		}
	case string:
		// Python's int(): surrounding blanks, a sign, leading zeros and
		// digit underscores are accepted.
		i, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		if err != nil {
			u, uerr := strconv.ParseInt(strings.ReplaceAll(strings.TrimSpace(x), "_", ""), 10, 64)
			if uerr != nil || strings.Contains(x, "__") {
				return "not 0, 1 or 2"
			}
			i = u
		}
		n = float64(i)
	default:
		return "not 0, 1 or 2"
	}
	if n != 0 && n != 1 && n != 2 {
		return "not 0, 1 or 2"
	}
	return ""
}

// encodingProblem is valid_encoding (util.py:342-352) as far as it can be
// repeated without Python's codec registry: cv.string refuses null, a list
// and an object. An encoding name Python does not know is refused by core
// too, but is not judged here.
func encodingProblem(v any) string {
	if _, ok := coreString(v); !ok {
		return "an encoding must be a string"
	}
	return ""
}

// expiryProblem is valid_message_expiry_interval (schemas.py:224-228): an
// int through cv.positive_int, anything else through
// cv.positive_time_period_dict. A JSON integer arrives here as a whole
// float64 (encoding/json cannot tell 5 from 5.0, which core would refuse);
// a negative one, a fraction, a string or a list is refused. An object is a
// time-period dict and is not judged here.
func expiryProblem(v any) string {
	switch x := v.(type) {
	case float64:
		if x != math.Trunc(x) {
			return "not a whole number of seconds"
		}
		if x < 0 {
			return "must not be negative"
		}
		return ""
	case bool:
		// isinstance(True, int) holds in Python: True is 1, False 0.
		return ""
	case map[string]any:
		return ""
	default:
		return "not a whole number of seconds"
	}
}

// expireAfterProblem is cv.positive_int on `expire_after` (see
// [positiveInt]).
func expireAfterProblem(v any) string {
	if !positiveInt(v) {
		return "not a non-negative whole number of seconds"
	}
	return ""
}

// coreValueRules is the key→rule table of the value validators above that
// a component (inspect_core.go) or a device document (document.go) applies
// by key name. One table, so that a test can require a refusing and an
// accepting case for every rule in it: a rule no test sees refuse can refuse
// everything or nothing and still pass.
var coreValueRules = map[string]func(any) string{
	"qos":                     qosProblem,
	"encoding":                encodingProblem,
	"message_expiry_interval": expiryProblem,
	"expire_after":            expireAfterProblem,
	"tilt_start_angle":        tiltAngleProblem,
	"tilt_end_angle":          tiltAngleProblem,
	"open_tilt_position":      openTiltPositionProblem,
	"tilt_closed_value":       strictIntProblem,
	"tilt_min":                strictIntProblem,
	"tilt_max":                strictIntProblem,
	"tilt_opened_value":       strictIntProblem,
}

// strictIntProblem is cover's plain int check on `tilt_closed_value`,
// `tilt_min`, `tilt_max` and `tilt_opened_value`
// (components/mqtt/cover.py:260-264 at 2026.12.3): an isinstance check, see
// [strictIntRangeProblem].
func strictIntProblem(v any) string { return strictIntRangeProblem(v, math.Inf(-1), math.Inf(1)) }

// tiltAngleProblem is cover's int from -90 to 90 on `tilt_start_angle` and
// `tilt_end_angle` (components/mqtt/cover.py:265-270 at 2026.12.3).
func tiltAngleProblem(v any) string { return strictIntRangeProblem(v, -90, 90) }

// openTiltPositionProblem is cover's int from 0 to 100 on
// `open_tilt_position` (components/mqtt/cover.py:271-273 at 2026.12.3).
func openTiltPositionProblem(v any) string { return strictIntRangeProblem(v, 0, 100) }

// strictIntRangeProblem is an int within bounds: a bare type in a schema is
// an isinstance check, not a coercion, so a string ("45"), a float
// (45.5) and null are refused and a bool passes as 0 or 1 (bool is an int
// in Python). Measured with probatio 0.13.0, core's pin. A whole float64 is
// taken as an int: it is what encoding/json writes as `45`, and a body
// decoded from foreign JSON cannot tell `45.0`, which core refuses, from
// `45`.
func strictIntRangeProblem(v any, low, high float64) string {
	var n float64
	switch x := v.(type) {
	case float64:
		if math.IsInf(x, 0) || x != math.Trunc(x) {
			return "not an integer"
		}
		n = x
	case bool:
		if x {
			n = 1
		}
	default:
		return "not an integer"
	}
	if n < low || n > high {
		return fmt.Sprintf("outside %v..%v", low, high)
	}
	return ""
}

// copyExpandable copies exactly the maps [ExpandBody] and
// [expandDocumentKeys] rewrite — the body, its `availability` entries,
// `origin`, `device` and its `child_device`, each `child_devices` entry,
// each component and the components' `availability` entries, under their
// long or their abbreviated key — and shares every other value with the
// input. Nothing below those maps is written, so a subtree core never reads
// (an unknown key's value) is not copied.
func copyExpandable(body map[string]any, m hacatalog.MQTT) map[string]any {
	c := expandCopier{short: map[string][]string{}}
	for short, long := range m.Abbreviations {
		c.short[long] = append(c.short[long], short)
	}
	for short, long := range m.DeviceAbbreviations {
		if long == "child_device" {
			c.short[long] = append(c.short[long], short)
		}
	}
	return c.frame(body, false)
}

type expandCopier struct {
	// short lists the abbreviations of each long key the copier follows.
	short map[string][]string
}

// each calls f for the value under key's long form and each of its short
// forms present in p, and stores what f returns.
func (c expandCopier) each(p map[string]any, key string, f func(any) any) {
	for _, k := range append([]string{key}, c.short[key]...) {
		if v, ok := p[k]; ok {
			p[k] = f(v)
		}
	}
}

func (c expandCopier) frame(body map[string]any, component bool) map[string]any {
	out := shallow(body)
	c.each(out, "availability", c.availability)
	if component {
		return out
	}
	c.each(out, "origin", mapCopy)
	c.each(out, "device", func(v any) any {
		d, ok := v.(map[string]any)
		if !ok {
			return v
		}
		d = shallow(d)
		c.each(d, "child_device", mapCopy)
		return d
	})
	c.each(out, "child_devices", func(v any) any {
		switch x := v.(type) {
		case []any:
			l := make([]any, len(x))
			for i, e := range x {
				l[i] = c.child(e)
			}
			return l
		default:
			// EnsureList makes a lone object a one-entry list.
			return c.child(x)
		}
	})
	c.each(out, "components", c.components)
	return out
}

func (c expandCopier) child(v any) any {
	child, ok := v.(map[string]any)
	if !ok {
		return v
	}
	child = shallow(child)
	c.each(child, "components", c.components)
	return child
}

func (c expandCopier) components(v any) any {
	comps, ok := v.(map[string]any)
	if !ok {
		return v
	}
	out := make(map[string]any, len(comps))
	for k, e := range comps {
		if comp, ok := e.(map[string]any); ok {
			out[k] = c.frame(comp, true)
		} else {
			out[k] = e
		}
	}
	return out
}

func (c expandCopier) availability(v any) any {
	switch a := v.(type) {
	case []any:
		l := make([]any, len(a))
		for i, e := range a {
			l[i] = mapCopy(e)
		}
		return l
	default:
		return mapCopy(a)
	}
}

func mapCopy(v any) any {
	if m, ok := v.(map[string]any); ok {
		return shallow(m)
	}
	return v
}

func shallow(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
