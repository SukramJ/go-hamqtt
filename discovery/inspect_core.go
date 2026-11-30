// SPDX-License-Identifier: MIT
// Copyright (C) 2026 go-hamqtt authors.

package discovery

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	hacatalog "sukramj.dev/go-ha-catalog"
)

// textMaxLength is MAX_LENGTH_STATE_STATE (const.py, used by
// components/mqtt/text.py:61-69 at 2026.11.3), also text's default `max`.
const textMaxLength = 255

// coreValues applies the value validators core's entity schemas name and
// the catalog does not carry, each refusing the entity: the topic
// validators on every topic key, valid_qos_schema on `qos`, cv.string on a
// key the catalog types "str" (a list or an object is refused,
// helpers/config_validation.py:663-678), the encoding's type, and
// cv.positive_int on `expire_after` / valid_message_expiry_interval.
func (in *inspector) coreValues(key string, body map[string]any, allowed map[string]hacatalog.SchemaKey) {
	platform, _ := body["platform"].(string)
	for _, name := range sortedKeys(body) {
		entry, known := allowed[name]
		if !known || in.ignore[name] {
			continue
		}
		v := body[name]
		var msg string
		switch {
		case topicKindFor(platform, name) == "publish":
			if v != nil {
				msg = publishTopicProblem(v)
			}
		case topicKindFor(platform, name) == "subscribe":
			if v != nil {
				msg = subscribeTopicProblem(v)
			}
		case name == "qos" && len(entry.Allowed) == 0:
			// Where the catalog carries the In list (light's JSON
			// schema), constraints already judged it.
			msg = qosProblem(v)
		case name == "encoding":
			msg = encodingProblem(v)
		case name == "message_expiry_interval":
			msg = expiryProblem(v)
		case name == "expire_after":
			// cv.positive_int: Coerce(int) truncates a float and needs an
			// integer literal in a string.
			if !positiveInt(v) {
				msg = "not a non-negative whole number of seconds"
			}
		case entry.Type == "str":
			switch v.(type) {
			case []any, map[string]any:
				msg = "a list or an object where a string is expected"
			}
		}
		if msg == "" {
			continue
		}
		kind := KindKeyValue
		if topicKindFor(platform, name) != "" {
			kind = KindTopic
		}
		in.comp(kind, key, SeverityError, []string{name}, fmt.Sprintf(
			"%s: %s %s: %s; Home Assistant refuses the entity", key, name, quoteValue(v), msg))
	}
}

// text applies valid_text_size_configuration (components/mqtt/text.py:61-69
// at 2026.11.3): min ≤ max, max ≤ 255; absent bounds default to 0 and 255.
func (in *inspector) text(key string, body map[string]any) {
	bound := func(name string, fallback float64) (float64, bool) {
		raw, present := body[name]
		if !present {
			return fallback, true
		}
		v, ok := asFloat(raw)
		return math.Trunc(v), ok
	}
	low, lowOK := bound("min", 0)
	high, highOK := bound("max", textMaxLength)
	if highOK && high > textMaxLength {
		in.comp(KindKeyValue, key, SeverityError, []string{"max"}, fmt.Sprintf(
			"%s: max text length %v is above Home Assistant's limit of %d; it refuses the entity", key, high, textMaxLength))
	}
	if lowOK && highOK && low > high {
		in.comp(KindKeyValue, key, SeverityError, []string{"min", "max"}, fmt.Sprintf(
			"%s: text length min %v is greater than max %v; Home Assistant refuses the entity", key, low, high))
	}
}

// entityBlocks checks the `device` and `origin` blocks of a per-entity
// config ([InspectBody]). A device block that fails
// MQTT_ENTITY_DEVICE_INFO_SCHEMA (components/mqtt/schemas.py:193-201 at
// 2026.11.3) refuses the entity; an origin that fails
// MQTT_ORIGIN_INFO_SCHEMA makes core drop the config before any schema
// (discovery.py:378-392). A `via_device` naming one of the device's own
// identifiers is dropped with a warning (schemas.py:143-160).
func (in *inspector) entityBlocks(key string, body map[string]any) {
	refuse := func(keys []string, format string, a ...any) {
		in.comp(KindDocumentValue, key, SeverityError, keys,
			key+": "+fmt.Sprintf(format, a...)+"; Home Assistant refuses the entity")
	}
	if raw, ok := body["device"]; ok {
		dev, isMap := raw.(map[string]any)
		if !isMap {
			refuse([]string{"device"}, "device is not an object")
		} else {
			allowed := map[string]bool{deprecatedViaHub: true}
			for k := range in.t.mqtt.DeviceInfoSchema {
				allowed[k] = true
			}
			for _, k := range sortedKeys(dev) {
				if !allowed[k] {
					refuse([]string{"device." + k}, "%s is not a key of the device block", quoteValue(k))
				}
			}
			in.deviceBlock(dev, "device", refuse)
			if len(stringList(dev["identifiers"])) == 0 && len(ensureList(dev["connections"])) == 0 {
				refuse([]string{"device.identifiers", "device.connections"}, "device needs at least one identifier or connection")
			}
			if raw, ok := dev["child_device"]; ok {
				child, isMap := raw.(map[string]any)
				switch {
				case !isMap:
					refuse([]string{"device.child_device"}, "device.child_device is not an object")
				default:
					for _, k := range sortedKeys(child) {
						if k != "identifiers" && k != "name" {
							refuse([]string{"device.child_device." + k}, "%s is not a key of device.child_device", quoteValue(k))
						}
					}
					if ids, ok := stringListStrict(child["identifiers"]); !ok || len(ids) == 0 {
						refuse([]string{"device.child_device.identifiers"}, "device.child_device needs at least one identifier, each a string")
					}
				}
			}
			if via, ok := coreString(dev["via_device"]); ok && slices.Contains(stringList(dev["identifiers"]), via) {
				in.comp(KindViaDevice, key, SeverityWarning, []string{"device.via_device"}, fmt.Sprintf(
					"%s: device.via_device %s is one of the device's own identifiers; Home Assistant ignores it", key, quoteValue(via)))
			}
		}
	}
	if raw, ok := body["origin"]; ok {
		org, isMap := raw.(map[string]any)
		if !isMap {
			refuse([]string{"origin"}, "origin is not an object")
			return
		}
		for _, k := range sortedKeys(org) {
			if _, known := in.t.mqtt.OriginInfoSchema[k]; !known {
				refuse([]string{"origin." + k}, "%s is not a key of the origin block", quoteValue(k))
			}
		}
		in.originBlock(org, "origin", refuse)
	}
}

// positiveInt is cv.positive_int (helpers/config_validation.py:184 at
// 2026.11.3): Coerce(int) — a number truncated toward zero, a bool as 0 or 1,
// a string only as an integer literal — then not negative.
func positiveInt(v any) bool {
	switch x := v.(type) {
	case float64:
		return math.Trunc(x) >= 0
	case bool:
		return true
	case string:
		n, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		return err == nil && n >= 0
	}
	return false
}
