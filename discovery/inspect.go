// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors. Portions derived from Home Assistant Core, Copyright The Home Assistant Authors, Apache-2.0.
// core citations: 2026.12.4 (Home Assistant; TestCoreCitationsArePinned)

package discovery

import (
	"fmt"
	"math"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"

	hacatalog "sukramj.dev/go-ha-catalog"
)

// # What Home Assistant refuses, and at which granularity
//
// Every classification in this file is read off Home Assistant core
// 2026.12.4, whose schemas are built with `probatio`. The schema rules were
// run against core's own schemas, imported into a Python process, at
// 2026.10.0b2 (`a2ebb12561f`); at 2026.12.4 they are read, except the cover
// tilt and climate `modes` rules, measured with probatio 0.13.0. The rules
// that are not schema rules were read only. The file:line references below
// are into 2026.12.4.
//
// A device document is validated as a whole for very little. The MQTT
// integration's `_parse_device_payload`
// (homeassistant/components/mqtt/discovery.py:329-374) runs
// DEVICE_DISCOVERY_SCHEMA (components/mqtt/schemas.py:297-311) and
// validate_device_discovery_components (schemas.py:319-350) and, on
// failure, logs one WARNING and returns an empty payload — every component of
// the document is then lost. That schema checks the `device` block
// (schemas.py:133-140, 205-211: at least one identifier or connection),
// the `origin` block (schemas.py:213-221: `name` present, any string), the
// document-level shared options, and for each component exactly two things
// (schemas.py:261-279): `platform` is one of SUPPORTED_COMPONENTS, and an
// entry with more than a platform on an entity platform carries a
// `unique_id`. Nothing else about a component is looked at there: the
// component schema is `extra=True`.
//
// Everything else is validated per component, later, by the platform's own
// DISCOVERY_SCHEMA inside `_async_setup_entity_entry_from_discovery`
// (components/mqtt/entity.py:395-440): a `probatio.Invalid` there costs that
// one entity and nothing else. Those schemas are `extra=REMOVE_EXTRA`
// (e.g. components/mqtt/sensor.py:168-171; vacuum's keeps an unknown key,
// components/mqtt/vacuum.py:190-192), and the setting reaches the
// entries of the `availability` list nested inside them, so an unknown key —
// top-level or inside a list entry — is stripped, not refused. And some
// rules are not schema rules at all: they run when the entity writes a
// state (sensor/entity.py:538-572), the first time while it is being added
// (helpers/entity.py:1488-1493), where they either fail that one entity or
// only log.
//
// So a finding has two coordinates, and they are independent:
//
//   - [Scope] is what Home Assistant refuses: the whole document, or one
//     component.
//   - [Finding.Component] is the bundle key whose content caused it, empty
//     for the document's own keys.
//
// The pair that matters most is a document-scope finding WITH a component:
// a component missing its `unique_id` makes Home Assistant refuse the whole
// document, but withholding that one component makes the rest acceptable
// again. That is what [Contain] does with it.

// Scope is what Home Assistant refuses when a finding is an error, and what
// it acts on when it is a warning.
type Scope string

const (
	// ScopeDocument is the whole device document: Home Assistant logs
	// "Invalid MQTT device discovery payload" and processes none of its
	// components (components/mqtt/discovery.py:364-373).
	ScopeDocument Scope = "document"
	// ScopeComponent is one component: Home Assistant refuses or adjusts
	// that entity and processes every other one normally
	// (components/mqtt/entity.py:395-440).
	ScopeComponent Scope = "component"
)

// Severity says whether Home Assistant refuses the thing in scope.
type Severity string

const (
	// SeverityError means Home Assistant refuses the thing in [Scope]: the
	// document is dropped, or the entity is not created (or, for the
	// add-time and state-time rules, cannot be added or never holds a
	// state).
	SeverityError Severity = "error"
	// SeverityWarning means Home Assistant accepts it, and drops or
	// rewrites the key, or logs a warning about it.
	SeverityWarning Severity = "warning"
)

// FindingKind is a stable identifier for a class of finding. The values are
// part of the API: a consumer may count, filter or alert on them.
type FindingKind string

// The kinds [Inspect] reports. The comment on each gives its scope, its
// severity and the Home Assistant code that decides both.
const (
	// KindNoDocument: document, error. A nil bundle.
	KindNoDocument FindingKind = "no_document"
	// KindCatalog: document, error. The embedded catalog could not be
	// read, so nothing could be judged; fail closed.
	KindCatalog FindingKind = "catalog"
	// KindNodeID: document, error. The node id is the object-id segment of
	// `<prefix>/device/<node_id>/config`, and TOPIC_MATCHER
	// (components/mqtt/discovery.py:75-78) only matches `[a-zA-Z0-9_-]+`
	// there; a topic it does not match is logged as illegal and ignored
	// (discovery.py:604-615).
	KindNodeID FindingKind = "node_id"
	// KindOrigin: document, warning. [Origin] always encodes `name`, so
	// the key Home Assistant declares Required (components/mqtt/schemas.py:
	// 216, 304) is present, and its validator, cv.string, accepts the
	// empty string — the document is processed. [Validate] calls an empty
	// name an issue; Home Assistant does not refuse it. It is still worth
	// fixing: the origin is how an operator, a log line and an orphan sweep
	// tell one bridge's documents from another's.
	KindOrigin FindingKind = "origin"
	// KindDeviceIdentity: document, error. The device needs an identifier
	// or a connection (components/mqtt/schemas.py:133-140, 209, 299).
	KindDeviceIdentity FindingKind = "device_identity"
	// KindChildDevice: document, error. The document's child devices are
	// not ones Home Assistant accepts, each a refusal of the whole document
	// (references at core 2026.12.4):
	//
	//   - the device block carries a `child_device`: MQTT_DEVICE_INFO_SCHEMA
	//     is strict and does not declare the key
	//     (components/mqtt/schemas.py:172-211); only the per-entity form's
	//     device block does;
	//   - a child device has no identifier (schemas.py:163-170);
	//     a declared child with no component is not encoded at all, and is
	//     a warning instead;
	//   - two child devices share an identifier, or one shares it with the
	//     device (validate_device_discovery_components, schemas.py:319-350);
	//   - a component is assigned to a child device the bundle does not
	//     declare, which [Bundle.MarshalJSON] cannot encode.
	//
	// A child's component on a platform that is not an entity platform is
	// [KindPlatformUnsupported]: _CHILD_DEVICE_COMPONENT_CONFIG_SCHEMA
	// admits ENTITY_PLATFORMS only (schemas.py:282-287).
	KindChildDevice FindingKind = "child_device"
	// KindNoComponents: document, warning. DEVICE_DISCOVERY_SCHEMA accepts
	// an empty `components` object (schemas.py:300-302, 325-328); the document then
	// does nothing. [Validate] calls this an issue; Home Assistant does not.
	KindNoComponents FindingKind = "no_components"
	// KindDocumentValue: document, error. A value of the device block, the
	// origin or the document itself that DEVICE_DISCOVERY_SCHEMA validates
	// by value: `configuration_url` and `origin.support_url` must be a URL
	// with scheme http, https or homeassistant, a host,
	// no control character and no whitespace in the host (core
	// `components/mqtt/schemas.py:189`, `:218`,
	// `helpers/config_validation.py:173-175`, `:862-888` at 2026.12.4), and
	// the document's `qos` must be 0, 1 or 2 (`schemas.py:308`). One
	// failing value drops the whole document (`discovery.py:363-373`).
	// [Contain] drops an unusable URL, which is optional, and keeps the device.
	KindDocumentValue FindingKind = "document_value"
	// KindUnencodable: document, error, attributed to a component. The
	// component cannot be encoded as JSON, so neither can the document it
	// sits in — nothing reaches Home Assistant at all.
	KindUnencodable FindingKind = "unencodable"
	// KindNonFinite: document, error, attributed to a component. A NaN or
	// infinite min/max/step: encoding/json refuses it, so the whole
	// document fails to marshal. (Home Assistant's own schema would accept
	// it — components/mqtt/number.py:91-92 is a bare Coerce(float) — but it
	// never gets the chance.)
	KindNonFinite FindingKind = "non_finite"
	// KindPlatformMissing: document, error, attributed to a component.
	// `platform` is Required in every component entry
	// (components/mqtt/schemas.py:274-279).
	KindPlatformMissing FindingKind = "platform_missing"
	// KindPlatformUnsupported: document, error, attributed to a component.
	// `platform` must be one of SUPPORTED_COMPONENTS (schemas.py:276,
	// components/mqtt/const.py:459-492).
	KindPlatformUnsupported FindingKind = "platform_unsupported"
	// KindUniqueIDMissing: document, error, attributed to a component.
	// check_unique_id (components/mqtt/schemas.py:266-271) requires one on
	// an entity platform whose entry carries more than a platform. Not on
	// `device_automation` or `tag`, which are not ENTITY_PLATFORMS
	// (components/mqtt/const.py:424-455) — [Validate] requires it there
	// too; Home Assistant does not.
	KindUniqueIDMissing FindingKind = "unique_id_missing"
	// KindUniqueIDDuplicate: component, error. Two components on one
	// platform with one `unique_id`: the registry keys on
	// (domain, platform, unique_id), and the second entity is "ignored"
	// with an error (helpers/entity_platform.py:1048-1074). Reported on the
	// later component in the order Home Assistant processes them — the
	// device's own components in key order, then each child device's.
	KindUniqueIDDuplicate FindingKind = "unique_id_duplicate"
	// KindUnknownKey: component, warning, strippable. The platform schemas
	// are `extra=REMOVE_EXTRA` (e.g. components/mqtt/sensor.py:168-171): the
	// key is dropped and the entity is created without it (vacuum's schema
	// keeps it, and nothing reads it). [Validate] calls this an issue; Home
	// Assistant does not refuse anything over it.
	KindUnknownKey FindingKind = "unknown_key"
	// KindRequiredKey: component, error. A key the platform schema marks
	// Required is missing, and the platform refuses the entity
	// (components/mqtt/entity.py:435-437).
	KindRequiredKey FindingKind = "required_key"
	// KindDeviceClass: component, error. The platform's
	// DEVICE_CLASSES_SCHEMA is a Coerce into its enum (e.g.
	// components/mqtt/sensor.py:80), so an undeclared class refuses the
	// entity.
	KindDeviceClass FindingKind = "device_class"
	// KindStateClass: component. A state class that is not one of the
	// sensor state classes is an error: the schema coerces it into the enum
	// after lowercasing it (sensor/const.py:600-602 at 2026.12.4) and
	// refuses the entity. A state class impossible for the sensor's device
	// class is a warning, NOT strippable: the sensor entity logs it once and
	// keeps the state class (sensor/entity.py:547-572), and the recorder
	// compiles long-term statistics for it (sensor/recorder.py:135-157), so
	// removing it would end the entity's statistics. [Validate] calls the
	// impossible pair an issue; Home Assistant creates the entity.
	KindStateClass FindingKind = "state_class"
	// KindOptions: component, error. A sensor's `options` must be
	// non-empty, must come with `device_class: enum`, and exclude
	// `state_class` and `unit_of_measurement`
	// (components/mqtt/sensor.py:112-128).
	KindOptions FindingKind = "options"
	// KindLegacyUnit: component, warning. A legacy unit spelling (the micro
	// sign U+00B5, `VAr` for `var`) that Home Assistant rewrites through
	// AMBIGUOUS_UNITS
	// (components/mqtt/sensor.py:141-146, components/mqtt/number.py:73-77).
	// Not strippable: the key is accepted, only respelled.
	KindLegacyUnit FindingKind = "legacy_unit"
	// KindUnitDeviceClass: component, error. A sensor unit outside its
	// device class's unit set (components/mqtt/sensor.py:148-158, after the
	// AMBIGUOUS_UNITS rewrite). Sensor only: the MQTT number platform does
	// not check it.
	KindUnitDeviceClass FindingKind = "unit_device_class"
	// KindUnitStateClass: component, error. A sensor unit outside its state
	// class's unit set (components/mqtt/sensor.py:130-139) — today only
	// `measurement_angle`, which requires `°`, absent unit included.
	KindUnitStateClass FindingKind = "unit_state_class"
	// KindLastReset: component, error. `last_reset_value_template` requires
	// `state_class: total` (components/mqtt/sensor.py:97-104).
	KindLastReset FindingKind = "last_reset"
	// KindNumericExpectation: component, error. A sensor whose device class
	// is non-numeric (`date`, `enum`, `timestamp`, `uptime`;
	// sensor/const.py:561-566) but which carries a unit: the sensor's
	// `state` property raises on every write, the first one at add time
	// included (sensor/entity.py:538-545, helpers/entity.py:1488-1493), so
	// the entity either fails to be added or never holds a state.
	KindNumericExpectation FindingKind = "numeric_expectation"
	// KindEntityCategory: component, error. `entity_category` must be
	// `config` or `diagnostic` (helpers/entity.py:248), and the MQTT
	// `sensor` and `binary_sensor` schemas refuse `config`
	// (entity_category_without_config, components/mqtt/util.py:355-367,
	// used at components/mqtt/sensor.py:90 and binary_sensor.py:63) — that
	// entity only, before it is created. The entity classes' own add-time
	// check (sensor/entity.py:234-238, binary_sensor/entity.py:38-42) is
	// not reached.
	KindEntityCategory FindingKind = "entity_category"
	// KindNumberBounds: component, error. A `number` whose step is below
	// 0.001 (components/mqtt/number.py:98-100) or whose min exceeds its max
	// once the defaults 0 and 100 are applied (number.py:79-80, 91-92;
	// number/const.py:93-94), or whose bound is not a number at all.
	KindNumberBounds FindingKind = "number_bounds"
	// KindAvailabilityTopic: component, error. An `availability` entry
	// without a topic: `topic` is Required and must be a non-empty
	// subscribe topic (components/mqtt/schemas.py:113).
	KindAvailabilityTopic FindingKind = "availability_topic"
	// KindAvailabilityKey: component, warning, strippable. A key other than
	// topic, payload_available, payload_not_available and value_template in
	// a component's `availability` entry (components/mqtt/schemas.py:
	// 109-124). Inside a component it is stripped with the rest of the
	// REMOVE_EXTRA schema; it would refuse the DOCUMENT only in a
	// document-level `availability` list, which [Bundle] cannot express.
	KindAvailabilityKey FindingKind = "availability_key"
	// KindKeyGroup: component, error. The platform schema puts keys in a
	// `probatio.Exclusive` group (at most one of them: `availability` and
	// `availability_topic`, schemas.py:91-111 at 2026.12.4; `image_topic`
	// and `url_topic`) or an `Inclusive` group (all or none: a climate's or
	// fan's `preset_modes` and `preset_mode_command_topic`), and the body
	// breaks it; the platform refuses the entity. The groups are
	// go-ha-catalog's. Also the key pairs of cover's validate_options
	// (components/mqtt/cover.py:199-221): `tilt_start_angle` without
	// `tilt_end_angle` or the other way round, and the legacy
	// `tilt_opened_value`/`tilt_closed_value` beside any of the four new
	// tilt keys.
	KindKeyGroup FindingKind = "key_group"
	// KindKeyValue: component, error. A value the platform's validator
	// refuses: one outside the key's `probatio.In` list as go-ha-catalog
	// records it (`availability_mode`, climate's `precision`, a JSON light's
	// `supported_color_modes`, …), a cover's `closed_tilt_positions` that,
	// a scalar wrapped into a list, is not a non-empty list of distinct 0
	// and 100 (components/mqtt/cover.py:274-280), equal tilt angles or an
	// open tilt position that is one of the closed ones (:205-211, :223-228),
	// a climate's `modes` entry that is no HVACMode (climate.py:274-284),
	// an `icon` that, stripped, lacks the `prefix:name` colon or holds
	// whitespace, as `cv.icon` requires (helpers/config_validation.py:479-486), an
	// `entity_picture` that is not a URL `cv.url` accepts (:862-883), or a
	// light or infrared `schema` that names no variant. The platform
	// refuses the entity.
	KindKeyValue FindingKind = "key_value"
	// KindComponentID: component, warning. A component key outside
	// `[a-zA-Z0-9_-]`. Home Assistant accepts it, but its device cleanup
	// splits the stored discovery id `"<node> <component>"` on spaces
	// (components/mqtt/discovery.py:317-320 at 2026.12.4), so a key with a
	// space is misparsed and its entity is not removed with the device.
	KindComponentID FindingKind = "component_id"
	// KindViaDevice: document, warning. The device's `via_device` names one
	// of its own identifiers; Home Assistant logs a warning and drops the
	// key (components/mqtt/schemas.py:143-160 at 2026.12.4).
	KindViaDevice FindingKind = "via_device"
	// KindDefaultEntityID: component, warning. A `default_entity_id` of
	// another domain is rewritten to the entity's own with a warning
	// (components/mqtt/entity.py:1882-1897 at 2026.12.4); one without a
	// dot has no object id and seeds no name.
	KindDefaultEntityID FindingKind = "default_entity_id"
	// KindTopic is a topic value core's topic validators refuse
	// (components/mqtt/util.py:253-338 at 2026.12.4): not a string, empty,
	// over 65 535 bytes, a NUL, a control character or a non-character, a
	// misplaced wildcard on a subscribed topic, any wildcard on a published
	// one. The entity is refused; at the document level, the document.
	KindTopic FindingKind = "topic"
)

// Finding is one thing [Inspect] has to say about a bundle.
type Finding struct {
	// Scope is what Home Assistant refuses (error) or adjusts (warning).
	Scope Scope
	// Component is the bundle key whose content caused the finding, or
	// empty for the document's own keys (node id, device, origin). A
	// document-scope finding WITH a component is curable: withholding that
	// component makes the document acceptable again.
	Component string
	// Kind is the stable class of the finding.
	Kind FindingKind
	// Severity says whether Home Assistant refuses the thing in Scope.
	Severity Severity
	// Keys are the offending keys where one can be named. An availability
	// entry's key is spelled `availability[<i>].<key>`.
	Keys []string
	// Strippable marks a warning whose keys [Contain] may remove: Home
	// Assistant discards or ignores them anyway, so removing them changes
	// nothing it would have kept.
	Strippable bool
	// Message is the human-readable finding. For a check [Validate] also
	// performs it is the same text [Validate] reports.
	Message string
}

// String renders the finding for a log line.
func (f Finding) String() string {
	where := "document"
	if f.Component != "" {
		where = f.Component
	}
	return fmt.Sprintf("%s %s/%s [%s]: %s", f.Severity, f.Scope, where, f.Kind, f.Message)
}

// Findings is everything [Inspect] found, documents first, then by
// component key, then by message.
type Findings []Finding

// Errors returns the findings Home Assistant refuses something over.
func (fs Findings) Errors() Findings {
	return fs.filter(func(f Finding) bool { return f.Severity == SeverityError })
}

// Warnings returns the findings Home Assistant tolerates.
func (fs Findings) Warnings() Findings {
	return fs.filter(func(f Finding) bool { return f.Severity == SeverityWarning })
}

// ForComponent returns the findings attributed to one bundle key.
func (fs Findings) ForComponent(key string) Findings {
	return fs.filter(func(f Finding) bool { return f.Component == key })
}

// DocumentErrors returns the errors no component can be withheld to cure:
// the document's own node id, device and origin. While any is present Home
// Assistant refuses the document whatever it contains.
func (fs Findings) DocumentErrors() Findings {
	return fs.filter(func(f Finding) bool { return f.Severity == SeverityError && f.Component == "" })
}

// FailingComponents returns the sorted keys of the components carrying an
// error — the ones [Contain] withholds.
func (fs Findings) FailingComponents() []string {
	seen := map[string]bool{}
	for _, f := range fs {
		if f.Severity == SeverityError && f.Component != "" {
			seen[f.Component] = true
		}
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (fs Findings) filter(keep func(Finding) bool) Findings {
	var out Findings
	for _, f := range fs {
		if keep(f) {
			out = append(out, f)
		}
	}
	return out
}

// InspectOptions parameterises [Inspect].
type InspectOptions struct {
	// Ignore is the deliberate-key set [ValidateIgnoring] takes: keys the
	// consumer publishes on purpose. An ignored key is not reported as
	// unknown and, for `availability`, its entries are not looked into.
	Ignore map[string]bool
}

// Inspect reports what Home Assistant would do with a bundle, finding by
// finding, each with the scope Home Assistant acts on and the severity it
// acts with.
//
// It is the structured successor to [Validate], which it does not replace
// and does not change: [Validate] still returns exactly what it returned
// before, an all-or-nothing verdict a consumer has typically used to
// withhold the whole document. That verdict is stricter than Home Assistant
// in two ways that cost entities. It treats every finding as a reason to
// refuse the document, while Home Assistant refuses a document for a handful
// of document-level keys only and handles everything else per component; and
// it counts some things as issues that Home Assistant merely warns about or
// silently strips — an unknown key, a state class impossible for its device
// class. See the comment at the top of this file for the rule and the core
// references, and each [FindingKind] for its classification.
//
// Inspect also checks rules [Validate] never did, each read off Home
// Assistant core 2026.12.4, among them the entity category a platform
// refuses, a number's bounds and step, a sensor's unit against its device
// class and state class, a non-numeric sensor that carries a unit,
// `last_reset_value_template`, and the keys of an `availability` entry.
// Adding them to [Validate] would make it withhold documents it accepted
// yesterday; they live here instead.
//
// What a finding means for publishing is [Contain]'s job.
func Inspect(b *Bundle, opts InspectOptions) Findings {
	in := &inspector{}
	if b == nil {
		in.doc(KindNoDocument, "", SeverityError, nil, "nil bundle")
		return in.sorted()
	}
	tables, err := loadInspectTables()
	if err != nil {
		in.doc(KindCatalog, "", SeverityError, nil, err.Error())
		return in.sorted()
	}
	in.t = tables
	in.ignore = opts.Ignore

	switch {
	case b.NodeID == "":
		in.doc(KindNodeID, "", SeverityError, nil, "node id is empty")
	case !discoveryIDPattern.MatchString(b.NodeID):
		in.doc(KindNodeID, "", SeverityError, nil, fmt.Sprintf(
			"node id %q is not a legal discovery topic segment; Home Assistant ignores <prefix>/device/%s/config (allowed: a-z A-Z 0-9 _ -)",
			b.NodeID, b.NodeID))
	}
	if b.Origin.Name == "" {
		in.doc(KindOrigin, "", SeverityWarning, []string{"origin.name"},
			"origin.name is empty; Home Assistant accepts the document, but nothing names the software that published it")
	}
	if len(b.Device.Identifiers) == 0 && len(b.Device.Connections) == 0 {
		in.doc(KindDeviceIdentity, "", SeverityError, []string{"device.identifiers", "device.connections"},
			"device needs at least one identifier or connection")
	}
	if u := b.Device.ConfigurationURL; u != "" && !coreURL(u, true) {
		in.doc(KindDocumentValue, "", SeverityError, []string{"device.configuration_url"}, fmt.Sprintf(
			"device.configuration_url %q is not a URL Home Assistant accepts (scheme http, https or homeassistant, and a host); it refuses the whole document",
			sanitizeCheck(u)))
	}
	if u := b.Origin.URL; u != "" && !coreURL(u, true) {
		// cv.configuration_url, as for the device (schemas.py:218).
		in.doc(KindDocumentValue, "", SeverityError, []string{"origin.support_url"}, fmt.Sprintf(
			"origin.support_url %q is not a URL Home Assistant accepts (scheme http, https or homeassistant, and a host); it refuses the whole document",
			sanitizeCheck(u)))
	}
	if b.QoS != nil && (*b.QoS < 0 || *b.QoS > 2) {
		in.doc(KindDocumentValue, "", SeverityError, []string{"qos"}, fmt.Sprintf(
			"qos %d is not 0, 1 or 2; Home Assistant refuses the whole document", *b.QoS))
	}
	if via := b.Device.ViaDevice; via != "" && slices.Contains(b.Device.Identifiers, via) {
		in.doc(KindViaDevice, "", SeverityWarning, []string{"device.via_device"}, fmt.Sprintf(
			"device.via_device %s is one of the device's own identifiers; Home Assistant ignores it", quoteValue(via)))
	}
	for _, key := range b.Keys() {
		if !discoveryIDPattern.MatchString(key) {
			in.comp(KindComponentID, key, SeverityWarning, nil, fmt.Sprintf(
				"component id %s is not of a-z A-Z 0-9 _ -; Home Assistant will not remove its entity with the device", quoteValue(key)))
		}
	}
	if b.Device.ChildDevice != nil {
		in.doc(KindChildDevice, "", SeverityError, []string{"device.child_device"},
			"device.child_device is not a key of a device document's device block; Home Assistant accepts it in the per-entity form only, a document lists its child devices in child_devices")
	}
	in.childDevices(b)
	if len(b.Components) == 0 {
		in.doc(KindNoComponents, "", SeverityWarning, []string{"components"},
			"bundle has no components; Home Assistant accepts it and creates nothing")
	}

	// In the order the encoded document carries the components and Home
	// Assistant processes them: the device's own, then each child's
	// (components/mqtt/discovery.py:635-652 at 2026.12.4), so a duplicate
	// unique_id is blamed on the component core would refuse.
	in.seen = map[identityKey]string{}
	own, perChild := b.encodedChildren()
	for _, key := range own {
		in.component(key, b.Components[key])
	}
	for _, keys := range perChild {
		for _, key := range keys {
			in.component(key, b.Components[key])
		}
	}
	for _, key := range b.Keys() {
		// A component assigned to an undeclared child is judged too; the
		// document error above already refuses it.
		if id, assigned := b.ChildOf[key]; assigned {
			if _, declared := b.childIndex()[id]; !declared {
				in.component(key, b.Components[key])
			}
		}
	}
	return in.sorted()
}

// InspectBody is [Inspect] for one body of the per-entity form — one
// retained config per entity at <prefix>/<platform>/[<node_id>/]<object_id>
// /config — which never passes through a [Bundle]. It reports each finding
// with [ScopeComponent] and the platform's name as [Finding.Component];
// there is no document level.
//
// The one rule that differs from a device document's component is
// `unique_id`: optional in this form (components/mqtt/schemas.py:243 at
// 2026.12.4, where the device form's check_unique_id does not run), so its
// absence is a warning — unless the body's device block names a
// `child_device`, which requires one. [ValidateBody] keeps applying the
// device form's rule, unchanged.
//
// body must be in long form; run [ExpandBody] first on a body read off a
// broker. Its `platform` key, if any, is ignored in favour of platform.
func InspectBody(platform hacatalog.Platform, body map[string]any, opts InspectOptions) Findings {
	in := &inspector{perEntity: true, seen: map[identityKey]string{}}
	tables, err := loadInspectTables()
	if err != nil {
		in.doc(KindCatalog, "", SeverityError, nil, err.Error())
		return in.sorted()
	}
	in.t = tables
	in.ignore = opts.Ignore
	b := make(map[string]any, len(body)+1)
	for k, v := range body {
		b[k] = v
	}
	b["platform"] = string(platform)
	in.body(string(platform), b)
	for i := range in.out {
		in.out[i].Scope = ScopeComponent
	}
	return in.sorted()
}

// discoveryIDPattern is the node-id/object-id group of TOPIC_MATCHER
// (components/mqtt/discovery.py:75-78).
var discoveryIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

// The hand-maintained tables. Each is the smallest set the rule needs, cited
// to the core line it mirrors, and each belongs in go-ha-catalog rather than
// here — go-ha-catalog v0.6.3 (snapshot 2026.12.4) carries no table for any
// of them. They are not covered by generate-check: a core bump that moves
// one needs a reader.
var (
	// configCategoryRefused are the platforms whose MQTT schema refuses
	// `entity_category: config` (entity_category_without_config,
	// components/mqtt/util.py:355-367, used at components/mqtt/sensor.py:90
	// and binary_sensor.py:63). No other MQTT platform schema uses it, and
	// no other entity class refuses the category when added.
	configCategoryRefused = map[string]bool{
		string(hacatalog.PlatformSensor):       true,
		string(hacatalog.PlatformBinarySensor): true,
	}
	// discriminatorLower are the dispatching platforms whose discriminator
	// core lowercases before it picks the variant: a light's `schema`
	// (components/mqtt/light/schema.py:7-13 at 2026.12.4). An infrared
	// entity's `schema` is matched as written (infrared.py:67-93).
	discriminatorLower = map[string]bool{string(hacatalog.PlatformLight): true}
	// deviceClassExact are the platforms whose `device_class` validator does
	// NOT lowercase the value: humidifier's is a plain `probatio.In`
	// (components/mqtt/humidifier.py:132-136 at 2026.12.4). Every other
	// MQTT platform with a device class coerces it through `probatio.Lower`
	// into its enum (sensor/const.py:568-570, binary_sensor/const.py:
	// 102-104, components/mqtt/number.py:88-90, and the cover, switch,
	// button, update, valve and event schemas).
	deviceClassExact = map[string]bool{string(hacatalog.PlatformHumidifier): true}
	// availabilityEntryKeys are the four keys of an `availability` list
	// entry (components/mqtt/schemas.py:112-122).
	availabilityEntryKeys = map[string]bool{
		"topic": true, "payload_available": true, "payload_not_available": true, "value_template": true,
	}
)

// numberMinStep is the smallest step an MQTT number accepts:
// `probatio.Range(min=1e-3)` (components/mqtt/number.py:98-100). Belongs in
// go-ha-catalog, which records the key's default but not its range.
const numberMinStep = 1e-3

type inspectTables struct {
	mqtt          hacatalog.MQTT
	relations     hacatalog.Relations
	deviceClasses map[string][]string
	sensor        hacatalog.Sensor
	// nonEntity are the SUPPORTED_COMPONENTS that are not ENTITY_PLATFORMS
	// (`device_automation` and `tag`): check_unique_id does not apply to
	// them (components/mqtt/schemas.py:266-270 at 2026.12.4), and a child
	// device cannot carry them. Derived from the catalog's two lists.
	nonEntity map[string]bool
	// nonNumeric is derived rather than hand-kept: the sensor device
	// classes minus the catalog's numeric ones, which is exactly
	// NON_NUMERIC_DEVICE_CLASSES (sensor/const.py:561-566) — a test pins
	// that.
	nonNumeric map[string]bool
	// hvacModes is go-ha-catalog's `hvac_mode` enum, the values climate's
	// `modes` accepts (components/mqtt/climate.py:274-284 at 2026.12.4).
	hvacModes []string
}

// loadInspectTables derives Inspect's tables from the shared catalog copy
// once per process (see loadCatalog).
var loadInspectTables = sync.OnceValues(func() (inspectTables, error) {
	c, err := loadCatalog()
	if err != nil {
		return inspectTables{}, err
	}
	nonNumeric := map[string]bool{}
	for _, dc := range c.deviceClasses[string(hacatalog.PlatformSensor)] {
		if !slices.Contains(c.sensor.NumericDeviceClasses, dc) {
			nonNumeric[dc] = true
		}
	}
	nonEntity := map[string]bool{}
	for _, p := range c.mqtt.SupportedComponents {
		if !slices.Contains(c.mqtt.EntityPlatforms, p) {
			nonEntity[p] = true
		}
	}
	enums, err := hacatalog.LoadEnums()
	if err != nil {
		return inspectTables{}, fmt.Errorf("discovery: load catalog enums: %w", err)
	}
	return inspectTables{
		mqtt: c.mqtt, relations: c.relations, deviceClasses: c.deviceClasses,
		sensor: c.sensor, nonNumeric: nonNumeric, nonEntity: nonEntity,
		hvacModes: enums["hvac_mode"],
	}, nil
})

// nonNumericSensorClasses is exported to the tests through export_test.go.
func nonNumericSensorClasses() ([]string, error) {
	t, err := loadInspectTables()
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(t.nonNumeric))
	for dc := range t.nonNumeric {
		out = append(out, dc)
	}
	sort.Strings(out)
	return out, nil
}

type inspector struct {
	t      inspectTables
	ignore map[string]bool
	seen   map[identityKey]string
	out    Findings
	// perEntity judges a body of the per-entity form (InspectBody), where
	// unique_id is optional.
	perEntity bool
}

func (in *inspector) doc(kind FindingKind, component string, sev Severity, keys []string, msg string) {
	in.out = append(in.out, Finding{
		Scope: ScopeDocument, Component: component, Kind: kind, Severity: sev, Keys: keys, Message: msg,
	})
}

func (in *inspector) comp(kind FindingKind, component string, sev Severity, keys []string, msg string) {
	in.out = append(in.out, Finding{
		Scope: ScopeComponent, Component: component, Kind: kind, Severity: sev, Keys: keys, Message: msg,
	})
}

func (in *inspector) strippable(kind FindingKind, component string, keys []string, msg string) {
	in.out = append(in.out, Finding{
		Scope: ScopeComponent, Component: component, Kind: kind, Severity: SeverityWarning,
		Keys: keys, Strippable: true, Message: msg,
	})
}

func (in *inspector) sorted() Findings {
	sort.SliceStable(in.out, func(i, j int) bool {
		a, b := in.out[i], in.out[j]
		if a.Component != b.Component {
			return a.Component < b.Component
		}
		return a.Message < b.Message
	})
	return in.out
}

// childDevices checks [Bundle.ChildDevices] and [Bundle.ChildOf]; see
// [KindChildDevice] for the rules and where Home Assistant states them.
//
// It judges the children the encoder emits, not the ones declared: a
// declared child that carries no component is left out of `child_devices`
// by [Bundle.MarshalJSON], so Home Assistant never sees it, and its missing
// or repeated identifier refuses nothing. Such a child is a warning.
func (in *inspector) childDevices(b *Bundle) {
	own := map[string]bool{}
	for _, id := range b.Device.Identifiers {
		own[id] = true
	}
	_, perChild := b.encodedChildren()
	declared := map[string]bool{}
	seen := map[string]bool{}
	reported := map[string]bool{}
	for i, child := range b.ChildDevices {
		if len(child.Identifiers) > 0 {
			declared[child.Identifiers[0]] = true
		}
		if len(perChild[i]) == 0 {
			in.doc(KindChildDevice, "", SeverityWarning, []string{"child_devices"},
				fmt.Sprintf("child device %d carries no component, so the document does not encode it", i))
			continue
		}
		for _, id := range child.Identifiers {
			switch {
			case reported[id]:
			case own[id]:
				reported[id] = true
				in.doc(KindChildDevice, "", SeverityError, []string{"child_devices"},
					fmt.Sprintf("child device identifier %s is also an identifier of the device", quoteValue(id)))
			case seen[id]:
				reported[id] = true
				in.doc(KindChildDevice, "", SeverityError, []string{"child_devices"},
					fmt.Sprintf("child device identifier %s is declared more than once", quoteValue(id)))
			}
			seen[id] = true
		}
	}
	for _, key := range b.Keys() {
		id, assigned := b.ChildOf[key]
		if !assigned {
			continue
		}
		if !declared[id] {
			in.doc(KindChildDevice, key, SeverityError, nil, fmt.Sprintf(
				"%s: assigned to child device %s, which the bundle does not declare, so the document cannot be encoded", key, quoteValue(id)))
			continue
		}
		if platform := string(b.Components[key].Platform); in.t.nonEntity[platform] {
			in.doc(KindPlatformUnsupported, key, SeverityError, []string{"platform"}, fmt.Sprintf(
				"%s: %q cannot sit on a child device; Home Assistant admits entity platforms there only", key, platform))
		}
	}
}

func (in *inspector) component(key string, comp Component) {
	// Checked on the struct, before encoding: encoding/json refuses a NaN or
	// an infinity with a message that names neither the key nor the value.
	var bad []string
	for name, v := range map[string]*float64{"min": comp.Min, "max": comp.Max, "step": comp.Step} {
		if v != nil && (math.IsNaN(*v) || math.IsInf(*v, 0)) {
			bad = append(bad, name)
		}
	}
	if len(bad) > 0 {
		sort.Strings(bad)
		in.doc(KindNonFinite, key, SeverityError, bad, fmt.Sprintf(
			"%s: %s is not a finite number, so the component — and with it the whole document — cannot be encoded as JSON",
			key, strings.Join(bad, ", ")))
		return
	}
	body, err := componentBody(comp)
	if err != nil {
		in.doc(KindUnencodable, key, SeverityError, nil, fmt.Sprintf(
			"%s: cannot encode component, so the whole document cannot be encoded: %v", key, err))
		return
	}
	in.body(key, body)
}

func (in *inspector) body(key string, body map[string]any) {
	platform := str(body, "platform")
	if platform == "" {
		in.doc(KindPlatformMissing, key, SeverityError, []string{"platform"}, key+": platform is required")
		return
	}
	if !slices.Contains(in.t.mqtt.SupportedComponents, platform) {
		in.doc(KindPlatformUnsupported, key, SeverityError, []string{"platform"},
			fmt.Sprintf("%s: %q is not an MQTT-capable platform", key, platform))
		return
	}
	// A platform and nothing else is the removal marker: Home Assistant
	// removes the entity and validates nothing (discovery.py:665-669,
	// components/mqtt/entity.py:1408-1416).
	if isRemoval(body) {
		return
	}

	// cv.string coerces a number to its text (schemas.py:243, :262 at
	// 2026.12.4), so a numeric unique_id from Extra is a unique_id.
	uniqueID, _ := coreString(body["unique_id"])
	switch {
	case uniqueID == "" && !in.t.nonEntity[platform] && in.perEntity:
		device, _ := body["device"].(map[string]any)
		if _, child := device["child_device"]; child {
			// validate_child_device_has_unique_id
			// (components/mqtt/schemas.py:249-258 at 2026.12.4).
			in.comp(KindUniqueIDMissing, key, SeverityError, []string{"unique_id"},
				key+": unique_id is required when device.child_device is set")
		} else {
			in.comp(KindUniqueIDMissing, key, SeverityWarning, []string{"unique_id"},
				key+": no unique_id; Home Assistant creates the entity, but it cannot be edited in the UI or renamed")
		}
	case uniqueID == "" && !in.t.nonEntity[platform]:
		in.doc(KindUniqueIDMissing, key, SeverityError, []string{"unique_id"}, key+": unique_id is required")
		return
	case uniqueID != "":
		id := identityKey{platform: platform, uniqueID: uniqueID}
		if prev, dup := in.seen[id]; dup {
			in.comp(KindUniqueIDDuplicate, key, SeverityError, []string{"unique_id"},
				fmt.Sprintf("%s: unique_id %q already used by %q on platform %q", key, uniqueID, prev, platform))
		} else {
			in.seen[id] = key
		}
	}

	if schema, ok := in.t.mqtt.Platforms[platform]; ok {
		in.keys(key, platform, body, schema)
	}
	if !in.ignore["availability"] {
		in.availability(key, body)
	}

	if dc := str(body, "device_class"); dc != "" {
		if !deviceClassExact[platform] {
			dc = strings.ToLower(dc)
		}
		if classes, known := in.t.deviceClasses[platform]; known && !slices.Contains(classes, dc) {
			in.comp(KindDeviceClass, key, SeverityError, []string{"device_class"},
				fmt.Sprintf("%s: device_class %q is not valid for platform %q", key, dc, platform))
		}
	}
	in.entityCategory(key, platform, body)
	if seed, ok := body["default_entity_id"].(string); ok && seed != "" {
		domain, object, _ := strings.Cut(seed, ".")
		switch {
		case object == "":
			in.comp(KindDefaultEntityID, key, SeverityWarning, []string{"default_entity_id"}, fmt.Sprintf(
				"%s: default_entity_id %s has no \"<domain>.<object id>\" form; Home Assistant seeds no name from it", key, quoteValue(seed)))
		case domain != platform:
			in.comp(KindDefaultEntityID, key, SeverityWarning, []string{"default_entity_id"}, fmt.Sprintf(
				"%s: default_entity_id %s is not in the %s domain; Home Assistant uses %s.%s instead", key, quoteValue(seed), platform, platform, object))
		}
	}

	switch platform {
	case string(hacatalog.PlatformSensor):
		in.sensor(key, body)
	case string(hacatalog.PlatformNumber):
		in.number(key, body)
	case string(hacatalog.PlatformText):
		in.text(key, body)
	case string(hacatalog.PlatformCover):
		in.cover(key, body)
	case string(hacatalog.PlatformClimate):
		in.climate(key, body)
	}
	if in.perEntity {
		in.entityBlocks(key, body)
	}
}

func (in *inspector) keys(key, platform string, body map[string]any, schema hacatalog.PlatformSchema) {
	allowed := schema.Keys
	if len(allowed) == 0 && schema.Discriminator != "" {
		allowed = in.variant(key, platform, body, schema)
	}
	if len(allowed) == 0 {
		return
	}
	for name := range body {
		if name == "platform" || in.ignore[name] {
			continue
		}
		if _, legal := allowed[name]; !legal {
			in.strippable(KindUnknownKey, key, []string{name}, fmt.Sprintf(
				"%s: %q is not a valid key for platform %q (Home Assistant would drop it silently)", key, name, platform))
		}
	}
	for name, entry := range allowed {
		if !entry.Required {
			continue
		}
		if _, have := body[name]; !have {
			in.comp(KindRequiredKey, key, SeverityError, []string{name},
				fmt.Sprintf("%s: %q is required by platform %q", key, name, platform))
		}
	}
	in.constraints(key, body, allowed)
	in.coreValues(key, body, allowed)
}

// variant picks the key set of a dispatching platform (`light`, `infrared`)
// the way core's TaggedUnion does: the discriminator as written — lowercased
// where core lowercases it — or its schema default when absent. A missing
// required discriminator, or one that names no variant, refuses the entity;
// it reports that and returns nil.
func (in *inspector) variant(key, platform string, body map[string]any, schema hacatalog.PlatformSchema) map[string]hacatalog.SchemaKey {
	d := schema.Discriminator
	names := make([]string, 0, len(schema.Variants))
	var fallback string
	required := false
	for name, v := range schema.Variants {
		names = append(names, name)
		e := v.Keys[d]
		if def, ok := e.Default.(string); ok {
			fallback = def
		}
		required = required || e.Required
	}
	sort.Strings(names)

	raw, present := body[d]
	if !present || raw == nil {
		if required || fallback == "" {
			in.comp(KindRequiredKey, key, SeverityError, []string{d}, fmt.Sprintf(
				"%s: %q is required by platform %q (it selects the schema: %s)", key, d, platform, strings.Join(names, ", ")))
			return nil
		}
		return schema.Variants[fallback].Keys
	}
	tag, isString := raw.(string)
	if isString && discriminatorLower[platform] {
		tag = strings.ToLower(tag)
	}
	v, found := schema.Variants[tag]
	if !isString || !found {
		in.comp(KindKeyValue, key, SeverityError, []string{d}, fmt.Sprintf(
			"%s: %s %s is not one of %s; Home Assistant refuses the entity", key, d, quoteValue(raw), strings.Join(names, ", ")))
		return nil
	}
	return v.Keys
}

// constraints applies what go-ha-catalog records beyond presence — the
// Exclusive and Inclusive groups and the Allowed lists — and the two common
// value validators the catalog does not carry, `cv.icon` and `cv.url`.
func (in *inspector) constraints(key string, body map[string]any, allowed map[string]hacatalog.SchemaKey) {
	exclusive := map[string][]string{}
	inclusive := map[string][]string{}
	present := map[string]bool{}
	names := make([]string, 0, len(allowed))
	for name := range allowed {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		entry := allowed[name]
		_, have := body[name]
		present[name] = have
		if entry.Exclusive != "" && have {
			exclusive[entry.Exclusive] = append(exclusive[entry.Exclusive], name)
		}
		if entry.Inclusive != "" {
			inclusive[entry.Inclusive] = append(inclusive[entry.Inclusive], name)
		}
		if have && !in.ignore[name] && intInLists[name] {
			if problem := intInListProblem(entry, body[name]); problem != "" {
				in.comp(KindKeyValue, key, SeverityError, []string{name}, fmt.Sprintf(
					"%s: %s %s; Home Assistant refuses the entity", key, name, problem))
			}
			continue
		}
		if !have || in.ignore[name] || len(entry.Allowed) == 0 || name == "device_class" {
			// device_class has its own rule (KindDeviceClass) over the
			// catalog's per-platform class list.
			continue
		}
		if bad := outsideAllowed(entry, body[name]); len(bad) > 0 {
			in.comp(KindKeyValue, key, SeverityError, []string{name}, fmt.Sprintf(
				"%s: %s %s is not one of %s; Home Assistant refuses the entity",
				key, name, strings.Join(bad, ", "), strings.Join(entry.Allowed, ", ")))
		}
	}
	for _, group := range sortedKeys(exclusive) {
		if members := exclusive[group]; len(members) > 1 {
			in.comp(KindKeyGroup, key, SeverityError, members, fmt.Sprintf(
				"%s: %s are exclusive (at most one of them); Home Assistant refuses the entity",
				key, strings.Join(members, " and ")))
		}
	}
	for _, group := range sortedKeys(inclusive) {
		var have, missing []string
		for _, name := range inclusive[group] {
			if present[name] {
				have = append(have, name)
			} else {
				missing = append(missing, name)
			}
		}
		if len(have) > 0 && len(missing) > 0 {
			in.comp(KindKeyGroup, key, SeverityError, missing, fmt.Sprintf(
				"%s: %s needs %s as well (all or none); Home Assistant refuses the entity",
				key, strings.Join(have, ", "), strings.Join(missing, ", ")))
		}
	}
	if _, known := allowed["icon"]; known && !in.ignore["icon"] {
		if raw, have := body["icon"]; have && raw != nil {
			if !coreIcon(raw) {
				in.comp(KindKeyValue, key, SeverityError, []string{"icon"}, fmt.Sprintf(
					"%s: icon %s is not of the form \"prefix:name\"; Home Assistant refuses the entity", key, quoteValue(raw)))
			}
		}
	}
	if _, known := allowed["entity_picture"]; known && !in.ignore["entity_picture"] {
		if raw, have := body["entity_picture"]; have && raw != nil {
			if s, ok := coreString(raw); !ok || !coreURL(s, false) {
				in.comp(KindKeyValue, key, SeverityError, []string{"entity_picture"}, fmt.Sprintf(
					"%s: entity_picture %s is not a URL Home Assistant accepts (scheme http or https, and a host); it refuses the entity",
					key, quoteValue(raw)))
			}
		}
	}
}

// coreIcon is `cv.icon` at core 2026.12.4 (helpers/config_validation.py:479-486):
// the value as str(), stripped, must hold a colon and no whitespace left
// inside. Whitespace is Python's `\s` and str.strip() set, which is
// unicode.IsSpace plus U+001C–U+001F (pyWhitespace).
func coreIcon(raw any) bool {
	s, _ := coreString(raw)
	s = strings.TrimFunc(s, pyWhitespace)
	return strings.Contains(s, ":") && strings.IndexFunc(s, pyWhitespace) < 0
}

// pyWhitespace reports whether Python's str.isspace() holds for r: Go's
// unicode.IsSpace, which leaves out the four separators U+001C–U+001F that
// Python counts.
func pyWhitespace(r rune) bool {
	return unicode.IsSpace(r) || (r >= 0x1c && r <= 0x1f)
}

// intInLists names the list keys whose In-list core writes with int members.
// go-ha-catalog records them as Type "list" with the members as strings and
// does not carry the element type, so the set is read from core, not from
// the strings: cover's `closed_tilt_positions`, one or both of 0 and 100
// without a repeat (components/mqtt/cover.py:274-280).
var intInLists = map[string]bool{"closed_tilt_positions": true}

// intInListProblem judges v as core's validators do, and returns why core
// refuses it, or "". EnsureList wraps a scalar and turns null into [];
// In compares with Python's ==, so a JSON number equal to a member passes as
// int or float, false passes as 0 and true as 1, and a string never does;
// Length(min=1) refuses the empty list; Unique compares with == as well, so
// [0, 0.0] and [0, false] are duplicates. Measured against probatio 0.13.0,
// core's pin (package_constraints.txt:60).
func intInListProblem(entry hacatalog.SchemaKey, v any) string {
	var values []any
	switch t := v.(type) {
	case nil:
	case []any:
		values = t
	default:
		values = []any{t}
	}
	var bad []string
	var seen []float64
	duplicate := false
	for _, x := range values {
		f, ok := pyIntMember(entry, x)
		if !ok {
			bad = append(bad, quoteValue(x))
			continue
		}
		duplicate = duplicate || slices.Contains(seen, f)
		seen = append(seen, f)
	}
	switch {
	case len(bad) > 0:
		return fmt.Sprintf("%s is not one of %s", strings.Join(bad, ", "), strings.Join(entry.Allowed, ", "))
	case len(values) == 0:
		return "is empty; it needs at least one of " + strings.Join(entry.Allowed, ", ")
	case duplicate:
		return "names a position twice"
	}
	return ""
}

// pyIntMember is Python's `x in [<int members>]` for a decoded JSON value:
// a number or a bool equal to a member (ok), with its numeric value.
func pyIntMember(entry hacatalog.SchemaKey, x any) (float64, bool) {
	var f float64
	switch n := x.(type) {
	case float64:
		f = n
	case bool:
		if n {
			f = 1
		}
	default:
		return 0, false
	}
	for _, a := range entry.Allowed {
		if want, err := strconv.ParseFloat(a, 64); err == nil && want == f {
			return f, true
		}
	}
	return 0, false
}

// outsideAllowed lists, quoted, the values of v that are not in the key's
// Allowed list. A list is judged element by element — `supported_features`
// and `supported_color_modes` are lists of allowed values, and core wraps a
// single value into a list first (`EnsureList`) where it does that at all.
// Numeric keys compare after core's coercion (`probatio.Coerce(int)` or
// `Coerce(float)`), every other key compares the string as written: none of
// the catalog's In-lists sits behind a `Lower`. A null is left to the
// schema's own `None` handling.
func outsideAllowed(entry hacatalog.SchemaKey, v any) []string {
	values := []any{v}
	if list, ok := v.([]any); ok {
		values = list
	}
	var bad []string
	for _, x := range values {
		if x == nil || inAllowed(entry, x) {
			continue
		}
		bad = append(bad, quoteValue(x))
	}
	return bad
}

func inAllowed(entry hacatalog.SchemaKey, x any) bool {
	switch entry.Type {
	case "int", "float":
		f, ok := asFloat(x)
		if !ok || math.IsNaN(f) {
			return false
		}
		if entry.Type == "int" {
			if s, isString := x.(string); isString {
				// int("1.5") is a ValueError; int(1.5) truncates.
				n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
				if err != nil {
					return false
				}
				f = float64(n)
			}
			f = math.Trunc(f)
		}
		for _, a := range entry.Allowed {
			if want, err := strconv.ParseFloat(a, 64); err == nil && want == f {
				return true
			}
		}
		return false
	default:
		s, ok := x.(string)
		return ok && slices.Contains(entry.Allowed, s)
	}
}

// coreString is what `cv.string` makes of a decoded JSON value: a string as
// is, a number or a bool as Python's str() writes it. A list, an object or
// null is refused (ok false).
func coreString(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case float64:
		// A JSON integer is a Python int and prints every digit; a
		// fraction prints as Python's repr does for the common cases.
		if x == math.Trunc(x) && math.Abs(x) < 1e21 {
			return strconv.FormatFloat(x, 'f', -1, 64), true
		}
		return strconv.FormatFloat(x, 'g', -1, 64), true
	case bool:
		if x {
			return "True", true
		}
		return "False", true
	default:
		return "", false
	}
}

// quoteValue renders a body value for a message: a string quoted with its
// control bytes escaped, anything else as Go prints it. The value can come
// from Extra, which may carry peer data.
func quoteValue(v any) string {
	if s, ok := v.(string); ok {
		return strconv.Quote(s)
	}
	return strconv.Quote(fmt.Sprint(v))
}

// availability checks the entries of the component's `availability` list.
// Home Assistant accepts a single object there as a one-entry list
// (`probatio.EnsureList()`, components/mqtt/schemas.py:109-110), so both shapes
// are read.
func (in *inspector) availability(key string, body map[string]any) {
	raw, ok := body["availability"]
	if !ok || raw == nil {
		return
	}
	var entries []any
	switch v := raw.(type) {
	case []any:
		entries = v
	case map[string]any:
		entries = []any{v}
	default:
		return
	}
	for i, e := range entries {
		entry, ok := e.(map[string]any)
		if !ok {
			continue
		}
		if t, _ := entry["topic"].(string); t == "" {
			in.comp(KindAvailabilityTopic, key, SeverityError, []string{fmt.Sprintf("availability[%d].topic", i)},
				fmt.Sprintf("%s: availability[%d] has no topic, so nothing can ever mark this entity available", key, i))
		} else if msg := subscribeTopicProblem(t); msg != "" {
			// valid_subscribe_topic on the entry's topic (schemas.py:111-112).
			in.comp(KindTopic, key, SeverityError, []string{fmt.Sprintf("availability[%d].topic", i)},
				fmt.Sprintf("%s: availability[%d].topic %s: %s; Home Assistant refuses the entity", key, i, quoteValue(t), msg))
		}
		extra := make([]string, 0, len(entry))
		for name := range entry {
			if !availabilityEntryKeys[name] {
				extra = append(extra, name)
			}
		}
		sort.Strings(extra)
		for _, name := range extra {
			in.strippable(KindAvailabilityKey, key, []string{fmt.Sprintf("availability[%d].%s", i, name)},
				fmt.Sprintf("%s: availability[%d] carries %q, which is not a key of an availability entry (Home Assistant drops it)",
					key, i, name))
		}
	}
}

func (in *inspector) entityCategory(key, platform string, body map[string]any) {
	raw, present := body["entity_category"]
	if !present || raw == nil {
		return
	}
	category, isString := raw.(string)
	if !isString || !hacatalog.EntityCategory(category).Valid() {
		in.comp(KindEntityCategory, key, SeverityError, []string{"entity_category"},
			fmt.Sprintf("%s: entity_category %s is neither \"config\" nor \"diagnostic\"", key, quoteValue(raw)))
		return
	}
	if category == string(hacatalog.EntityCategoryConfig) && configCategoryRefused[platform] {
		in.comp(KindEntityCategory, key, SeverityError, []string{"entity_category"},
			fmt.Sprintf("%s: a %s cannot have entity_category \"config\"; Home Assistant refuses the entity", key, platform))
	}
}

// sensor applies components/mqtt/sensor.py's
// validate_sensor_state_and_device_class_config (sensor.py:95-160) and the
// sensor entity's own add-time and state-time rules, in that order.
func (in *inspector) sensor(key string, body map[string]any) {
	// Both are coerced through probatio.Lower first (sensor/const.py:568-570,
	// :600-602 at 2026.12.4).
	stateClass := strings.ToLower(str(body, "state_class"))
	deviceClass := strings.ToLower(str(body, "device_class"))
	// A blank unit is popped before anything reads it (sensor.py:106-110).
	unit := str(body, "unit_of_measurement")
	if strings.TrimSpace(unit) == "" {
		unit = ""
	}

	if _, has := body["last_reset_value_template"]; has && stateClass != string(hacatalog.StateClassTotal) {
		in.comp(KindLastReset, key, SeverityError, []string{"last_reset_value_template", "state_class"},
			fmt.Sprintf("%s: last_reset_value_template requires state_class \"total\", got %q", key, stateClass))
	}

	options, hasOptions := body["options"]
	if hasOptions && options != nil {
		if isEmptyList(options) {
			in.comp(KindOptions, key, SeverityError, []string{"options"}, key+": options must not be an empty list")
		} else {
			if deviceClass != "enum" {
				in.comp(KindOptions, key, SeverityError, []string{"options", "device_class"},
					fmt.Sprintf("%s: options require device_class \"enum\", got %q", key, deviceClass))
			}
			if stateClass != "" {
				in.comp(KindOptions, key, SeverityError, []string{"options", "state_class"},
					key+": options cannot be combined with state_class")
			}
			if unit != "" {
				in.comp(KindOptions, key, SeverityError, []string{"options", "unit_of_measurement"},
					key+": options cannot be combined with unit_of_measurement")
			}
		}
	}

	if allowed, constrained := in.t.sensor.StateClassUnits[stateClass]; stateClass != "" && constrained &&
		!slices.Contains(allowed, unit) {
		in.comp(KindUnitStateClass, key, SeverityError, []string{"unit_of_measurement", "state_class"},
			fmt.Sprintf("%s: unit_of_measurement %q is not valid for state_class %q (allowed: %s)",
				key, unit, stateClass, joinOrNone(nonEmpty(allowed))))
	}

	normalized := unit
	if canonical, ambiguous := in.t.relations.AmbiguousUnits[unit]; unit != "" && ambiguous && canonical != unit {
		in.comp(KindLegacyUnit, key, SeverityWarning, []string{"unit_of_measurement"},
			fmt.Sprintf("%s: unit_of_measurement %q is the legacy spelling; Home Assistant rewrites it to %q",
				key, unit, canonical))
		normalized = canonical
	}
	if allowed, constrained := in.t.sensor.DeviceClassUnits[deviceClass]; normalized != "" && deviceClass != "" &&
		constrained && !slices.Contains(allowed, normalized) {
		in.comp(KindUnitDeviceClass, key, SeverityError, []string{"unit_of_measurement", "device_class"},
			fmt.Sprintf("%s: unit_of_measurement %q is not valid for device_class %q (allowed: %s)",
				key, normalized, deviceClass, joinOrNone(nonEmpty(allowed))))
	}

	switch {
	case stateClass != "" && len(in.t.sensor.StateClasses) > 0 && !slices.Contains(in.t.sensor.StateClasses, stateClass):
		in.comp(KindStateClass, key, SeverityError, []string{"state_class"}, fmt.Sprintf(
			"%s: state_class %q is not a sensor state class (%s); Home Assistant refuses the entity",
			key, stateClass, joinOrNone(in.t.sensor.StateClasses)))
	case stateClass != "" && deviceClass != "":
		if allowed, known := in.t.relations.SensorDeviceClassStateClasses[deviceClass]; known &&
			!slices.Contains(allowed, stateClass) {
			in.comp(KindStateClass, key, SeverityWarning, []string{"state_class"}, fmt.Sprintf(
				"%s: state_class %q is not allowed for device_class %q (allowed: %s); Home Assistant logs a warning, keeps the state class and compiles statistics for it",
				key, stateClass, deviceClass, joinOrNone(allowed)))
		}
	}

	// Options with a unit are already refused above, by the schema, before
	// the entity exists; this is the case the schema lets through.
	if in.t.nonNumeric[deviceClass] && unit != "" && !hasOptions {
		in.comp(KindNumericExpectation, key, SeverityError, []string{"unit_of_measurement", "device_class"},
			fmt.Sprintf("%s: device_class %q is non-numeric but the sensor carries unit_of_measurement %q; Home Assistant raises on every state it writes",
				key, deviceClass, unit))
	}
}

// number applies components/mqtt/number.py's schema (number.py:85-104) and
// its validate_config (number.py:71-82).
func (in *inspector) number(key string, body map[string]any) {
	if unit := str(body, "unit_of_measurement"); unit != "" {
		if canonical, ambiguous := in.t.relations.AmbiguousUnits[unit]; ambiguous && canonical != unit {
			in.comp(KindLegacyUnit, key, SeverityWarning, []string{"unit_of_measurement"},
				fmt.Sprintf("%s: unit_of_measurement %q is the legacy spelling; Home Assistant rewrites it to %q",
					key, unit, canonical))
		}
	}
	keys := in.t.mqtt.Platforms[string(hacatalog.PlatformNumber)].Keys
	bound := func(name string, fallback float64) (float64, bool) {
		raw, present := body[name]
		if !present {
			if d, ok := keys[name].Default.(float64); ok {
				return d, true
			}
			return fallback, true
		}
		v, ok := asFloat(raw)
		if ok && (math.IsNaN(v) || math.IsInf(v, 0)) {
			// Range(min=1e-3) and the min/max comparison cannot judge a
			// NaN, and Home Assistant cannot use one either.
			ok = false
		}
		if !ok {
			in.comp(KindNumberBounds, key, SeverityError, []string{name},
				fmt.Sprintf("%s: %s %s is not a number", key, name, quoteValue(raw)))
		}
		return v, ok
	}
	low, lowOK := bound("min", 0)
	high, highOK := bound("max", 100)
	step, stepOK := bound("step", 1)
	if stepOK && step < numberMinStep {
		in.comp(KindNumberBounds, key, SeverityError, []string{"step"},
			fmt.Sprintf("%s: step %v is below Home Assistant's minimum of %v", key, step, numberMinStep))
	}
	if lowOK && highOK && low > high {
		in.comp(KindNumberBounds, key, SeverityError, []string{"min", "max"},
			fmt.Sprintf("%s: min %v is greater than max %v (an absent bound defaults to 0 and 100)", key, low, high))
	}
}

// asFloat mirrors probatio.Coerce(float) for the shapes a decoded JSON body
// can hold.
func asFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
		return f, err == nil
	case bool:
		if n {
			return 1, true
		}
		return 0, true
	default:
		return 0, false
	}
}

// nonEmpty drops the catalog's encoding of Python's None from a unit set.
func nonEmpty(values []string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}

// coreURL mirrors core's cv.url / cv.configuration_url
// (`helpers/config_validation.py:862-888` at 2026.12.4): the value is
// trimmed, holds no control character, parses with a scheme from the
// allowed set, has no whitespace in its host and a port that parses.
// configuration adds the homeassistant scheme. The host is required by the
// last step, probatio.Url (helpers/config_validation.py:883): probatio 0.13.0,
// the version core 2026.12.4 pins, refuses `http://`, `http:////` and
// `homeassistant:///x`, and accepts an authority without a name (`http://:80`).
func coreURL(raw string, configuration bool) bool {
	s := strings.TrimSpace(raw)
	for i := range len(s) {
		if s[i] < 0x20 || s[i] == 0x7f {
			return false
		}
	}
	u, err := url.Parse(s)
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
	case "homeassistant":
		if !configuration {
			return false
		}
	default:
		return false
	}
	if u.Host == "" && u.User == nil {
		return false
	}
	if strings.IndexFunc(u.Hostname(), unicode.IsSpace) >= 0 {
		return false
	}
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || n > 65535 {
			return false
		}
	}
	return true
}
