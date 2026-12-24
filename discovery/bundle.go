// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.
// core citations: 2026.12.2 (Home Assistant; TestCoreCitationsArePinned)

// Package discovery renders a device and its entities into Home Assistant's
// MQTT discovery format, and validates the result before anyone publishes it.
//
// Device-based discovery is the recommendation. One retained document per
// device at <prefix>/device/<node_id>/config carries the device block, the
// origin block and every component. The per-entity form Home Assistant also
// accepts repeats the full device block once per entity — forty copies for a
// device with forty entities — and its updates are not atomic;
// [RenderComponent] produces it for a consumer whose retained configs are
// already per-entity and cannot switch.
//
// This package owns every Home Assistant JSON key name in the module. Nothing
// below it knows what "state_topic" is called.
//
// # Validation
//
// The entry points, from oldest to newest. [Validate] returns one
// all-or-nothing error and is frozen: it answers exactly as it did in
// v0.36.0. [Inspect] reports every finding with the scope Home Assistant
// acts on — the whole document, or one component — and the severity it acts
// with; [InspectBody] and [InspectDocument] do the same for one decoded
// per-entity config and one decoded device document. [Contain] turns that
// into the document Home Assistant would accept:
// components it refuses are withheld (never tombstoned), the rest published.
// Home Assistant refuses a whole device document for very little — its
// device and origin blocks, the document-level shared options and
// child devices, duplicate component ids, and a component's `platform` or
// `unique_id` — and everything else one entity at a time; the comment at
// the top of inspect.go has the rule and the core references.
package discovery

import (
	"encoding/json"
	"fmt"
	"maps"
	"sort"

	hacatalog "sukramj.dev/go-ha-catalog"
)

// DefaultPrefix is Home Assistant's own default discovery prefix.
const DefaultPrefix = "homeassistant"

// Origin identifies the software that published a bundle. Home Assistant
// requires it on a device bundle, and it is what lets an operator — and the
// orphan sweep — tell one bridge's retained topics from another's.
type Origin struct {
	// Name is the publishing software's name, the block's `name`.
	Name string `json:"name"`
	// SW and URL carry Home Assistant's canonical spellings, `sw_version` and
	// `support_url`. Its abbreviation table maps `sw` and `url` onto them and
	// it accepts either, but every other key this package emits is the long
	// form — a payload that mixes the two reads as though one of them were a
	// different key.
	SW  string `json:"sw_version,omitempty"`
	URL string `json:"support_url,omitempty"`
}

// DeviceInfo is the `device` block.
type DeviceInfo struct {
	Identifiers      []string    `json:"identifiers,omitempty"`
	Connections      [][2]string `json:"connections,omitempty"`
	Name             string      `json:"name,omitempty"`
	Manufacturer     string      `json:"manufacturer,omitempty"`
	Model            string      `json:"model,omitempty"`
	ModelID          string      `json:"model_id,omitempty"`
	SWVersion        string      `json:"sw_version,omitempty"`
	HWVersion        string      `json:"hw_version,omitempty"`
	SerialNumber     string      `json:"serial_number,omitempty"`
	SuggestedArea    string      `json:"suggested_area,omitempty"`
	ConfigurationURL string      `json:"configuration_url,omitempty"`
	ViaDevice        string      `json:"via_device,omitempty"`
	// ChildDevice moves the entity onto a child device of this one. The rest
	// of the block keeps describing the parent.
	//
	// Legal in the per-entity form only. Home Assistant accepts
	// `child_device` in MQTT_ENTITY_DEVICE_INFO_SCHEMA and leaves it out of
	// MQTT_DEVICE_INFO_SCHEMA, the device block of a device document
	// (components/mqtt/schemas.py:193-211 at core 2026.12.2), where child
	// devices are the top-level `child_devices` list [Bundle.ChildDevices]
	// renders. Both schemas are strict, so a core before 2026.11.0 — which
	// declares the key in neither — refuses the block, and with it the
	// entity.
	ChildDevice *ChildDeviceInfo `json:"child_device,omitempty"`
}

// ChildDeviceInfo is a child device as Home Assistant's MQTT discovery
// declares one: the `child_device` block inside a per-entity `device` block,
// and the identity of one `child_devices` entry of a device document.
//
// Identifiers has no `omitempty`, for the reason [AvailabilityEntry.Topic]
// has none: Home Assistant requires the key with at least one entry, so a
// block without one is refused either way and the empty list is the more
// legible diagnostic.
type ChildDeviceInfo struct {
	Identifiers []string `json:"identifiers"`
	Name        string   `json:"name,omitempty"`
}

// AvailabilityEntry is one entry of an `availability` list.
//
// The list is per component, not per device: it comes from
// [model.Description.Availability], which every entity carries and which
// [Context.Availability] resolves entity by entity. A fleet whose entities
// disagree — some gated on the bridge alone, some on the bridge and the
// object — expresses that with [model.BridgeOnly] beside the zero
// [model.Availability] and needs no second bundle and no escape hatch.
//
// ValueTemplate is what lets an entry point at a topic that was not published
// as an availability signal: it maps whatever that topic carries onto
// `payload_available`/`payload_not_available`. [StdContext] emits one for
// [model.LevelSelf]; a consumer whose entries are spelled in its own
// vocabulary — its object's state topic, its own words for online — overrides
// [Context.Availability], which is an interface method for that reason.
//
// Topic deliberately has no `omitempty`, unlike every other key this package
// emits: Home Assistant's MQTT_AVAILABILITY_SCHEMA declares it
// `vol.Required(CONF_TOPIC): valid_subscribe_topic`, so an entry without one
// is refused either way and the empty string is the more legible diagnostic.
type AvailabilityEntry struct {
	// Topic is the topic the entry reads; never omitted, see above.
	Topic string `json:"topic"`
	// ValueTemplate maps what Topic carries onto PayloadAvailable or
	// PayloadNotAvailable; empty leaves the key out.
	ValueTemplate string `json:"value_template,omitempty"`
	// PayloadAvailable and PayloadNotAvailable are the payloads (after
	// ValueTemplate) that mean available and not available; empty leaves
	// the key out.
	PayloadAvailable    string `json:"payload_available,omitempty"`
	PayloadNotAvailable string `json:"payload_not_available,omitempty"`
}

// Component is one entity inside a bundle.
//
// The common keys are typed; anything platform-specific goes in Fields, and
// Extra is the last resort. All three are flattened into one JSON object on
// marshal, in that order, later winning — the same single precedence rule the
// whole render pipeline uses.
//
// # Every key here is absent until it is set
//
// Two rules hold across this struct, every [FieldsIndex] struct and
// [AvailabilityEntry], and `TestNoComponentKeySerialisesAZeroValue` enforces
// both:
//
//   - every key carries `omitempty`, so a field nobody set emits nothing; and
//   - every scalar is a pointer — see [Ptr] — so a field somebody set to
//     `false` or `0` emits that.
//
// The first rule is not cosmetic. Home Assistant's discovery schemas are
// `extra=REMOVE_EXTRA`: a key the platform does not declare is dropped during
// validation with nothing on the wire and no line in any log, and the entity
// comes up looking correct. A single missing `omitempty` on a key shared by
// most platforms therefore puts a silently-dropped key on every entity of the
// platforms that lack it — measured on one consumer's own payload builder,
// where `state_topic` and `optimistic` without `omitempty` made all six of its
// `button` configs carry `"state_topic": ""` and `"optimistic": false`.
//
// The second rule is why `omitempty` is not a blanket good. A bare `bool` with
// `omitempty` cannot say `false` at all, and for `optimistic`, `retain`,
// `enabled_by_default` and `force_update` that is the interesting value.
//
// The two rules together are also why a key whose *empty* value is meaningful
// gets neither, and needs a decision of its own rather than a tag: see
// UnitOfMeasure below, where the empty string is a no-op Home Assistant pops
// during schema validation, and NameNull, where an explicit JSON null is read
// differently from an absent key and so is carried by a separate bool.
type Component struct {
	// Platform is the bundle's discriminator: a component inside a document
	// has no topic to say what it is. `omitempty` is what lets
	// [RenderComponent] drop it for the per-entity form, whose topic already
	// carries it and on whose platforms Home Assistant declares no such key.
	// Inside a bundle it is never empty — [Bundle.Remove] refuses to write a
	// component without one.
	Platform hacatalog.Platform `json:"platform,omitempty"`
	Name     string             `json:"name,omitempty"`
	UniqueID string             `json:"unique_id,omitempty"`
	// DefaultEntityID seeds the entity id Home Assistant assigns. There is
	// deliberately no ObjectID field: `object_id` is not a legal MQTT
	// discovery key on any platform as of Home Assistant 2026.9 — it was
	// replaced by this one — and Home Assistant drops unknown keys in
	// silence, so publishing it does nothing at all.
	DefaultEntityID string               `json:"default_entity_id,omitempty"`
	DeviceClass     string               `json:"device_class,omitempty"`
	StateClass      hacatalog.StateClass `json:"state_class,omitempty"`
	// UnitOfMeasure is `omitempty`, so an empty string is an absent key and
	// there is deliberately no second field — no `*string`, no sentinel — to
	// publish `"unit_of_measurement": ""`.
	//
	// Unlike NameNull below, which exists because Home Assistant reads an
	// explicit null differently from an absent key, a blank unit is not a
	// distinction MQTT discovery can carry. The MQTT sensor platform strips it
	// during schema validation, before the entity is ever constructed —
	// `components/mqtt/sensor.py`:
	//
	//	if (
	//	    unit_of_measurement := config.get(CONF_UNIT_OF_MEASUREMENT)
	//	) is not None and not unit_of_measurement.strip():
	//	    config.pop(CONF_UNIT_OF_MEASUREMENT)
	//
	// and that validator wraps both PLATFORM_SCHEMA_MODERN and
	// DISCOVERY_SCHEMA, so it covers the discovery path this package feeds.
	// (Core's generic helpers/entity.py guards the state attribute with
	// `is not None` and would show an empty unit, but no MQTT payload can
	// reach that branch.)
	//
	// So publishing the empty string is exactly equivalent to omitting the
	// key, and a consumer migrating a fleet that emits it is reproducing a
	// no-op. Where byte-equality against an already-published payload is the
	// goal, Extra is the right and sufficient route — it is validated like any
	// other key. Where it is not, the key is better dropped.
	UnitOfMeasure    string                   `json:"unit_of_measurement,omitempty"`
	Icon             string                   `json:"icon,omitempty"`
	EntityCategory   hacatalog.EntityCategory `json:"entity_category,omitempty"`
	EnabledByDefault *bool                    `json:"enabled_by_default,omitempty"`
	Precision        *int                     `json:"suggested_display_precision,omitempty"`
	StateTopic       string                   `json:"state_topic,omitempty"`
	CommandTopic     string                   `json:"command_topic,omitempty"`
	ValueTemplate    string                   `json:"value_template,omitempty"`
	Availability     []AvailabilityEntry      `json:"availability,omitempty"`
	AvailabilityMode string                   `json:"availability_mode,omitempty"`
	Options          []string                 `json:"options,omitempty"`
	Min              *float64                 `json:"min,omitempty"`
	Max              *float64                 `json:"max,omitempty"`
	Step             *float64                 `json:"step,omitempty"`

	// The keys below are accepted by nearly every platform (28 to 30 of the
	// 32), so they live here rather than in a per-platform Fields struct.
	CommandTemplate   string `json:"command_template,omitempty"`
	Optimistic        *bool  `json:"optimistic,omitempty"`
	EntityPicture     string `json:"entity_picture,omitempty"`
	VisibleByDefault  *bool  `json:"visible_by_default,omitempty"`
	Encoding          string `json:"encoding,omitempty"`
	QoS               *int   `json:"qos,omitempty"`
	Retain            *bool  `json:"retain,omitempty"`
	MessageExpiry     *int   `json:"message_expiry_interval,omitempty"`
	AvailabilityTopic string `json:"availability_topic,omitempty"`
	AvailabilityTmpl  string `json:"availability_template,omitempty"`
	PayloadAvailable  string `json:"payload_available,omitempty"`
	PayloadNotAvail   string `json:"payload_not_available,omitempty"`
	// Group is accepted by all 32 platforms. It lists the unique ids of the
	// entities this one groups — a list, not a name, which is the kind of
	// thing the catalog's per-key type exists to settle.
	Group []string `json:"group,omitempty"`

	// JSONAttributesTopic and its template attach a whole JSON document to an
	// entity as attributes. It is how a consumer publishes a datapoint's
	// descriptor — ranges, value lists, units — alongside its value without
	// inventing an entity per field.
	JSONAttributesTopic    string `json:"json_attributes_topic,omitempty"`
	JSONAttributesTemplate string `json:"json_attributes_template,omitempty"`

	// NameNull publishes `name: null`.
	//
	// That is how Home Assistant is told the entity has no name of its own
	// and should be shown as the device's name alone, and it is *not* the
	// same as leaving Name empty. entity.py's _set_entity_name reads
	// `config.get(CONF_NAME, UNDEFINED)`: an explicit null comes back as None
	// and becomes the entity's name, while an absent key comes back UNDEFINED
	// and makes Home Assistant derive a default from the platform or the
	// device class instead.
	//
	// A consumer that publishes one composite entity per device needs the
	// null: without it every entity carries the device name twice.
	NameNull bool `json:"-"`

	// Device and Origin are the per-entity discovery form's frame.
	//
	// A device bundle carries them once at the top, and [Bundle] is where they
	// belong there — a component inside a bundle leaves both nil. But the
	// per-entity form Home Assistant still accepts repeats them in every
	// retained config, and that is what five of the six consuming projects
	// publish today. Without these fields such a consumer cannot express its
	// payload as a Component at all, which is what kept its frame untyped.
	//
	// Pointers rather than values so the bundle form omits them instead of
	// emitting an empty object, which Home Assistant would read as a device
	// with no identifiers.
	Device *DeviceInfo `json:"device,omitempty"`
	Origin *Origin     `json:"origin,omitempty"`

	// Fields carries platform-specific keys as a typed struct — see
	// [ClimateFields]. Marshalled by flattening, so it must encode to a JSON
	// object.
	Fields any `json:"-"`
	// Extra carries anything else. Applied last, so it overrides everything,
	// which makes it both the escape hatch and the way to silently break a
	// payload. Prefer a typed field.
	Extra map[string]any `json:"-"`
}

// MarshalJSON flattens the typed keys, Fields and Extra into one object.
func (c Component) MarshalJSON() ([]byte, error) {
	// The alias sheds MarshalJSON so the typed half can be encoded normally
	// without recursing into this method.
	type alias Component
	base, err := json.Marshal(alias(c))
	if err != nil {
		return nil, fmt.Errorf("discovery: encode component: %w", err)
	}
	merged := map[string]any{}
	// Cannot fail: base is json.Marshal's encoding of a struct, an object.
	_ = json.Unmarshal(base, &merged)

	if c.Fields != nil {
		raw, err := json.Marshal(c.Fields)
		if err != nil {
			return nil, fmt.Errorf("discovery: encode platform fields: %w", err)
		}
		fields := map[string]any{}
		if err := json.Unmarshal(raw, &fields); err != nil {
			return nil, fmt.Errorf("discovery: platform fields must encode to an object: %w", err)
		}
		maps.Copy(merged, fields)
	}
	maps.Copy(merged, c.Extra)
	if c.NameNull {
		// After Fields and Extra, so an explicit request for the device's own
		// name is not undone by a stray name key from either.
		merged["name"] = nil
	}
	return json.Marshal(merged)
}

// EntityJSON encodes the component for the per-entity discovery form: the
// same object [Component.MarshalJSON] produces, without `platform`.
//
// The platform is the bundle's discriminator, carried because a component
// inside a document has no topic to say what it is. A per-entity config says
// so in its topic, and Home Assistant declares the key on no platform — so a
// consumer on that form needs the field on the struct to address the topic
// and needs it gone from the bytes.
func (c Component) EntityJSON() ([]byte, error) {
	raw, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	var body map[string]any
	// Cannot fail: raw is [Component.MarshalJSON]'s encoding of a map.
	_ = json.Unmarshal(raw, &body)
	delete(body, "platform")
	return json.Marshal(body)
}

// Bundle is the retained document published for one device.
type Bundle struct {
	// NodeID is the topic segment the bundle is published under. Not part of
	// the payload.
	NodeID string `json:"-"`

	// Device is the document's `device` block.
	Device DeviceInfo `json:"device"`
	// Origin is the document's `origin` block: the software that
	// published it.
	Origin Origin `json:"origin"`
	// Components are the document's entities, keyed by component id, the
	// device's own and its child devices' alike (see ChildDevices below).
	Components map[string]Component `json:"components"`

	// Tombstones remembers what a removed component was, keyed the same way
	// [Bundle.Components] is. Not part of the payload, and it must not be:
	// Home Assistant deletes a component when its entry carries a platform
	// and nothing else, so putting the `unique_id` back into the entry would
	// un-remove the entity this field exists to finish removing.
	//
	// The measured need is the retraction of the removed entity's OLD
	// per-entity config. [Bundle.Remove] writes `Component{Platform: …}`,
	// which has no `unique_id` — so a consumer on the node-id-less legacy
	// form ([sukramj.dev/go-hamqtt/publisher.LegacyTopicByUniqueID],
	// go-zendure2mqtt's fleet, measured 2026-09-12) got no legacy topic for
	// a tombstone at all, and the deleted entity kept being rediscovered
	// from its stale retained config on every MQTT-integration restart. The
	// identity is not in the payload any more, so it lives here.
	//
	// Populated by [Bundle.Remove] from the entry it overwrites and by
	// [Bundle.RemoveComponents] from the components handed to it; a consumer
	// that fills it directly is doing the same thing by hand.
	Tombstones map[string]Component `json:"-"`

	// Withheld holds the components [Contain] took out of this document
	// because Home Assistant would refuse them, keyed the same way
	// [Bundle.Components] is. Not part of the payload.
	//
	// A withheld component is NOT removed, and the difference is the whole
	// reason this field exists. Omitting a key from a device document
	// leaves Home Assistant's entity as it was (discovery.py only removes
	// what an entry with nothing but a platform names), while a tombstone
	// deletes the entity together with its registry entry — its entity id,
	// its name, the automations and dashboards that reference it. So
	// [Bundle.Remove] and [Bundle.RemoveComponents] skip a key listed here,
	// whichever order a consumer calls them in, and [Bundle.KeepSet] counts
	// it as still declared, so next cycle's "what disappeared?" diff does
	// not see it disappear.
	//
	// Nil on every bundle [Contain] did not produce.
	Withheld map[string]Component `json:"-"`

	// ChildDevices are the device's child devices, and ChildOf says which
	// component sits on which: it maps a [Bundle.Components] key to the
	// first identifier of a ChildDevices entry. A component without an entry
	// sits on the device itself. [Bundle.AssignChild] fills both.
	//
	// Components stays the one flat map of everything the document
	// declares, whichever device a component is on. That is Home
	// Assistant's own rule rather than a convenience: the component ids of
	// a device document are one namespace across the device and its child
	// devices (validate_device_discovery_components,
	// components/mqtt/schemas.py:319-350 at core 2026.12.2), so a key cannot
	// occur twice anyway — and it is what lets [Bundle.Remove], [Contain],
	// [Bundle.KeepSet] and every publisher sweep keep working on one map.
	// [Bundle.MarshalJSON] sorts the components into `components` and
	// `child_devices` on the way out; neither field is part of the payload
	// by itself.
	//
	// Home Assistant reads `child_devices` from core 2026.11.0. An earlier
	// core refuses the whole document over the key, so a consumer sets
	// these for a fleet it knows to be on that version or later.
	ChildDevices []ChildDeviceInfo `json:"-"`
	ChildOf      map[string]string `json:"-"`

	// SharedDevice says this document is one of several that describe the
	// same device on purpose, and Home Assistant's device registry is meant
	// to merge them into one device. Not part of the payload; it is read
	// only by [sukramj.dev/go-hamqtt/publisher.Runtime.PublishBundle], which
	// otherwise refuses a second document for a device another document
	// already holds (ErrDeviceCollision there).
	//
	// A document may share its device only with documents that set it too
	// and whose device carries the identical set of identifiers and
	// connections (a MAC compared in its normalised form). A document that
	// shares one identifier but not the whole set may describe another
	// device, which the registry would merge into the first or refuse
	// (helpers/device_registry.py:4268-4278 at 2026.12.2), and is still
	// refused, as are a (platform, unique_id) pair in two documents and a
	// node id another device's document holds. Child devices are not
	// shared: a child device's identifiers stay the claim of one document.
	//
	// The set may change while it is shared: a document that already shares
	// it may be republished with a set that is a superset or a subset of
	// the set of every other document holding any identifier or connection
	// it had or now has, so its documents can move one at a time to a new
	// identifier or connection and the sets stay nested. A move that would
	// leave two documents with sets neither of which contains the other is
	// refused — it would split the device's documents into two groups. To
	// replace an identifier, every document first takes the union, then
	// every document drops the old one. A new document joins only with the
	// identical set of every holder, so not while the documents disagree.
	SharedDevice bool `json:"-"`

	// QoS, if set, applies to every component that does not set its own.
	QoS *int `json:"qos,omitempty"`
}

// AssignChild puts components on a child device, declaring the child if the
// bundle does not know it yet. A child is recognised by its first
// identifier; a later call with the same one updates its name and remaining
// identifiers. A child without an identifier is ignored — [Inspect] reports
// one that was appended by hand.
func (b *Bundle) AssignChild(child ChildDeviceInfo, keys ...string) {
	if len(child.Identifiers) == 0 {
		return
	}
	id := child.Identifiers[0]
	known := false
	for i := range b.ChildDevices {
		if len(b.ChildDevices[i].Identifiers) > 0 && b.ChildDevices[i].Identifiers[0] == id {
			b.ChildDevices[i] = child
			known = true
			break
		}
	}
	if !known {
		b.ChildDevices = append(b.ChildDevices, child)
	}
	if len(keys) > 0 && b.ChildOf == nil {
		b.ChildOf = make(map[string]string, len(keys))
	}
	for _, k := range keys {
		b.ChildOf[k] = id
	}
}

// bundleWire is the document as it goes on the wire. Its first three and
// its last field repeat [Bundle]'s payload fields in [Bundle]'s order, so a
// bundle without child devices encodes to the bytes it always did;
// TestBundleWithoutChildDevicesEncodesAsBefore holds the two together.
type bundleWire struct {
	Device       DeviceInfo           `json:"device"`
	Origin       Origin               `json:"origin"`
	Components   map[string]Component `json:"components"`
	ChildDevices []childDeviceWire    `json:"child_devices,omitempty"`
	QoS          *int                 `json:"qos,omitempty"`
}

// childDeviceWire is one `child_devices` entry: _CHILD_DEVICE_DISCOVERY_SCHEMA
// (components/mqtt/schemas.py:289-295 at core 2026.12.2), the child's
// identity plus its own required `components`.
type childDeviceWire struct {
	Identifiers []string             `json:"identifiers"`
	Name        string               `json:"name,omitempty"`
	Components  map[string]Component `json:"components"`
}

// MarshalJSON renders the document, sorting [Bundle.Components] into the
// device's own `components` and one `child_devices` entry per child that
// has any.
//
// A tombstone goes wherever its key is assigned, like any other component.
// Home Assistant flattens both lists into one before it looks at a single
// component (components/mqtt/discovery.py:635-651 at core 2026.12.2), and a
// component's discovery id is its key alone, so a removal marker is found
// from either place.
//
// A child with no component in the document is left out: its `components`
// is required, and an entry that declares nothing creates nothing. A
// component assigned to a child the bundle does not declare is an error
// rather than a silent move onto the parent.
func (b Bundle) MarshalJSON() ([]byte, error) {
	wire := bundleWire{Device: b.Device, Origin: b.Origin, Components: b.Components, QoS: b.QoS}
	if wire.Components == nil {
		// `null` is not an object, and DEVICE_DISCOVERY_SCHEMA refuses the
		// whole document over it (core `components/mqtt/schemas.py:300-302`
		// at 2026.12.2); an empty object is the same intent, accepted.
		wire.Components = map[string]Component{}
	}
	if len(b.ChildDevices) == 0 && len(b.ChildOf) == 0 {
		return json.Marshal(wire)
	}

	index := b.childIndex()
	children := make([]childDeviceWire, len(b.ChildDevices))
	for i, child := range b.ChildDevices {
		children[i] = childDeviceWire{Identifiers: child.Identifiers, Name: child.Name}
	}
	wire.Components = make(map[string]Component, len(b.Components))
	for key := range b.Components {
		id, assigned := b.ChildOf[key]
		if !assigned {
			wire.Components[key] = b.Components[key]
			continue
		}
		i, declared := index[id]
		if !declared {
			return nil, fmt.Errorf("discovery: component %q is assigned to child device %q, which the bundle does not declare", key, id)
		}
		if children[i].Components == nil {
			children[i].Components = map[string]Component{}
		}
		children[i].Components[key] = b.Components[key]
	}
	for _, child := range children {
		if len(child.Components) > 0 {
			wire.ChildDevices = append(wire.ChildDevices, child)
		}
	}
	return json.Marshal(wire)
}

// childIndex maps a child device's first identifier to its position — the
// key [Bundle.ChildOf] names a child by. A later child with the same first
// identifier wins, exactly as the encoder places components.
func (b *Bundle) childIndex() map[string]int {
	index := make(map[string]int, len(b.ChildDevices))
	for i, child := range b.ChildDevices {
		if len(child.Identifiers) > 0 {
			index[child.Identifiers[0]] = i
		}
	}
	return index
}

// encodedChildren reports, per declared child device, whether
// [Bundle.MarshalJSON] puts it on the wire: only a child that carries a
// component does. It also returns, per child, the sorted keys of its
// components, and the sorted keys of the device's own components — the
// order the encoded document carries them in, device first.
func (b *Bundle) encodedChildren() (own []string, perChild [][]string) {
	index := b.childIndex()
	perChild = make([][]string, len(b.ChildDevices))
	for _, key := range b.Keys() {
		id, assigned := b.ChildOf[key]
		if !assigned {
			own = append(own, key)
			continue
		}
		if i, declared := index[id]; declared {
			perChild[i] = append(perChild[i], key)
		}
	}
	return own, perChild
}

// Topic returns where the bundle is published. An empty prefix uses
// [DefaultPrefix].
func (b *Bundle) Topic(prefix string) string {
	if prefix == "" {
		prefix = DefaultPrefix
	}
	return prefix + "/device/" + b.NodeID + "/config"
}

// Keys returns the component keys in sorted order, for deterministic
// iteration in tests and diffs.
func (b *Bundle) Keys() []string {
	out := make([]string, 0, len(b.Components))
	for k := range b.Components {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Remove marks components as deleted.
//
// Home Assistant removes a component from a device bundle when its entry is
// present but carries only a platform — an empty object is not enough, and
// omitting the key entirely leaves the entity in place. Getting this wrong is
// how a device that switched from separate entities to a composite ends up
// showing both forever.
//
// The entry it overwrites is remembered in [Bundle.Tombstones], so a removal
// performed on a bundle that still declared the component keeps the
// component's `unique_id` available to the legacy-topic retraction. A key
// that was never in the document has no such entry to remember —
// [Bundle.RemoveComponents] is the call for that case, and it is the common
// one: an entity that left the catalogue is not rendered any more, so the
// bundle being published never had it.
func (b *Bundle) Remove(platformOf map[string]hacatalog.Platform, keys ...string) {
	if b.Components == nil {
		b.Components = map[string]Component{}
	}
	for _, k := range keys {
		// A key whose platform is unknown is skipped rather than written as
		// a component with none. Such an entry marshals to `{}`, which Home
		// Assistant ignores — so it would be noise in every future publish
		// while the entity it was meant to delete stays on screen. Refusing
		// makes the caller notice it is deleting something it never
		// declared.
		platform, known := platformOf[k]
		if !known || platform == "" {
			continue
		}
		// Withheld by [Contain], not removed: see [Bundle.Withheld].
		if _, withheld := b.Withheld[k]; withheld {
			continue
		}
		was := b.Components[k]
		was.Platform = platform
		b.rememberTombstone(k, was)
		b.Components[k] = Component{Platform: platform}
	}
}

// RemoveComponents marks components as deleted and remembers what they were.
//
// It is [Bundle.Remove] for the case that actually occurs: an entity that
// left the consumer's catalogue is not rendered into the new document at all,
// so the bundle being published never held it and there is nothing for
// [Bundle.Remove] to remember. was is the component as it was published —
// typically the previous document's [Bundle.Components] — and the platform is
// taken from it, so no separate platform map is needed.
//
// The measured need is the legacy retraction a tombstone alone cannot
// express. Its payload entry carries a platform and nothing else, by Home
// Assistant's rule; a consumer whose installed fleet keys its per-entity
// configs on the `unique_id`
// ([sukramj.dev/go-hamqtt/publisher.LegacyTopicByUniqueID],
// go-zendure2mqtt, measured 2026-09-12) therefore had no topic to retract for
// a removed entity, and its stale retained config went on re-creating the
// entity as a permanently unavailable phantom on every MQTT-integration
// restart. A key whose component carries no platform is skipped, for the
// reason [Bundle.Remove] gives.
func (b *Bundle) RemoveComponents(was map[string]Component, keys ...string) {
	if b.Components == nil {
		b.Components = map[string]Component{}
	}
	for _, k := range keys {
		prev, known := was[k]
		if !known || prev.Platform == "" {
			continue
		}
		// Withheld by [Contain], not removed: see [Bundle.Withheld].
		if _, withheld := b.Withheld[k]; withheld {
			continue
		}
		b.rememberTombstone(k, prev)
		b.Components[k] = Component{Platform: prev.Platform}
	}
}

// KeepSet is what a consumer remembers as "declared" for its next removal
// diff: every entry of [Bundle.Components] plus every component
// [Contain] withheld.
//
// Use it wherever the previous document's Components were used as the
// "was" of [Bundle.RemoveComponents]. Remembering only what was published
// loses a withheld component from the diff twice over: while it is still
// rendered it is not "removed" (harmless), but once it really leaves the
// catalogue nothing tombstones it, and its old entity lingers in Home
// Assistant. The result is a fresh map; the components are shared values.
func (b *Bundle) KeepSet() map[string]Component {
	out := make(map[string]Component, len(b.Components)+len(b.Withheld))
	maps.Copy(out, b.Components)
	for k := range b.Withheld {
		if _, published := out[k]; !published {
			out[k] = b.Withheld[k]
		}
	}
	return out
}

// rememberTombstone records a removed component's identity outside the
// payload. A record that carries a `unique_id` is never replaced by one that
// does not: removing the same key twice, once with the component in hand and
// once without, must not throw away the identity the first call captured.
func (b *Bundle) rememberTombstone(key string, was Component) {
	if b.Tombstones == nil {
		b.Tombstones = map[string]Component{}
	}
	if prev, ok := b.Tombstones[key]; ok && prev.UniqueID != "" && was.UniqueID == "" {
		return
	}
	b.Tombstones[key] = was
}

// Ptr returns a pointer to v.
//
// Every numeric and boolean discovery key is a pointer so a legitimate zero
// survives `omitempty`: a cover's position_closed is 0, a siren's
// support_duration is false, and both are values a consumer means to publish
// rather than omit. Go has no way to take the address of a literal, so without
// this every call site needs a named variable — which is how a builder ends up
// reusing one by accident.
//
//go:fix inline
func Ptr[T any](v T) *T { return new(v) }
