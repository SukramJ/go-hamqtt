// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors. Portions derived from Home Assistant Core, Copyright The Home Assistant Authors, Apache-2.0.
// core citations: 2026.12.4 (Home Assistant; TestCoreCitationsArePinned)

package discovery

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	hacatalog "sukramj.dev/go-ha-catalog"
)

// sharedOptions is core's SHARED_OPTIONS (components/mqtt/schemas.py:75-87
// at 2026.12.4): the document-level keys every component inherits unless it
// sets the key itself (discovery.py:395-418, called per component at :683).
var sharedOptions = []string{
	"availability", "availability_mode", "availability_template", "availability_topic",
	"command_topic", "encoding", "message_expiry_interval", "payload_available",
	"payload_not_available", "state_topic", "qos",
}

// deprecatedViaHub is CONF_DEPRECATED_VIA_HUB (components/mqtt/const.py:277 at
// 2026.12.4). The device schemas drop it with cv.removed(…,
// raise_if_present=False) before they validate (schemas.py:193-211), so a
// device block that carries it is accepted.
const deprecatedViaHub = "via_hub"

// DocumentComponent is one component of a device document as Home Assistant
// builds it from the document before it validates the entity
// (components/mqtt/discovery.py:631-700 at 2026.12.4).
type DocumentComponent struct {
	// ID is the component's key in its `components` object.
	ID string
	// Child is the first identifier of the `child_devices` entry the
	// component belongs to, or "" for a component of the device itself.
	Child string
	// Body is the component's config in long form: the document's shared
	// options merged where the component does not set them, then the
	// component's `~` topic base applied, and — unless the component is a
	// removal marker (platform alone) — the document's `device` (with the
	// child's `child_device` block for a child's component) and `origin`.
	// `platform` is kept. The maps core writes are the component's own;
	// lists and nested values below them may be shared with the input, so
	// a caller that changes one in place copies it first.
	Body map[string]any
	// Inherited lists the shared options Body took from the document, sorted.
	// A platform whose schema does not know one strips it silently (vacuum's
	// keeps it and nothing reads it, components/mqtt/vacuum.py:190-192), so a
	// checker does not blame the component for it.
	Inherited []string
}

// DocumentComponents returns the components of a device document — its own,
// then each child device's, as core does, and within each sorted by id, since
// a decoded object has no order — the way Home Assistant builds each from the
// document (see [DocumentComponent]). body is
// the document as decoded off the wire: abbreviated keys are expanded here,
// so do not run [ExpandBody] first. The input is not modified.
//
// A component that is not a JSON object is left out; [InspectDocument]
// reports it. A migration request (`migrate_discovery`) yields none.
func DocumentComponents(body map[string]any) []DocumentComponent {
	if body == nil || isMigration(body) {
		return nil
	}
	t, err := loadCatalog()
	if err != nil {
		return nil
	}
	doc := expandDocumentKeys(body, t.mqtt)
	return documentComponents(doc)
}

// documentComponents is [DocumentComponents] over a document whose keys are
// already expanded (expandDocumentKeys); doc is not modified.
func documentComponents(doc map[string]any) []DocumentComponent {
	device, _ := doc["device"].(map[string]any)
	origin, hasOrigin := doc["origin"]
	var out []DocumentComponent
	add := func(comps map[string]any, child string, childBlock map[string]any) {
		for _, id := range sortedKeys(comps) {
			raw, ok := comps[id].(map[string]any)
			if !ok {
				continue
			}
			body := make(map[string]any, len(raw)+len(sharedOptions)+2)
			for k, v := range raw {
				body[k] = v
			}
			var inherited []string
			if !isRemoval(body) {
				for _, opt := range sharedOptions {
					if v, set := doc[opt]; set {
						if _, own := body[opt]; !own {
							body[opt] = copyJSON(v)
							inherited = append(inherited, opt)
						}
					}
				}
				sort.Strings(inherited)
				if device != nil {
					d, _ := copyJSON(device).(map[string]any)
					if childBlock != nil {
						d["child_device"] = copyJSON(childBlock)
					}
					body["device"] = d
				}
				if hasOrigin {
					body["origin"] = copyJSON(origin)
				}
			}
			if _, ok := body[topicBase]; ok {
				replaceTopicBase(body)
			}
			out = append(out, DocumentComponent{ID: id, Child: child, Body: body, Inherited: inherited})
		}
	}
	own, _ := doc["components"].(map[string]any)
	add(own, "", nil)
	for _, c := range ensureList(doc["child_devices"]) {
		child, ok := c.(map[string]any)
		if !ok {
			continue
		}
		comps, _ := child["components"].(map[string]any)
		ids := stringList(child["identifiers"])
		block := map[string]any{"identifiers": anyList(ids)}
		if name, ok := child["name"]; ok {
			block["name"] = name
		}
		first := ""
		if len(ids) > 0 {
			first = ids[0]
		}
		add(comps, first, block)
	}
	return out
}

// InspectDocument is [Inspect] for a device document as read off the wire —
// a retained `<prefix>/device/<node_id>/config` from any publisher — which
// never passes through a [Bundle]. body is the decoded JSON; abbreviated
// keys are expanded here, so do not run [ExpandBody] first. The node id is
// the topic's and is not checked here (publisher.ParseConfigTopic does).
//
// It applies the rules Home Assistant applies to the raw document before it
// builds a component (components/mqtt/discovery.py:329-375,
// schemas.py:88-350 at 2026.12.4), each a refusal of the whole document
// ([ScopeDocument], [SeverityError]): a migration request is recognised
// first and yields no finding (discovery.py:125-139, :361-362); then the
// key sets of the document, its `device`, `origin` and each `child_devices`
// entry (probatio refuses an unknown key unless a schema says otherwise —
// the component wrappers are the exception); the required `device` and
// `origin` and `origin.name`; components or child devices present; each
// component an object with a supported platform (an entity platform on a
// child) and a `unique_id` on an entity component that is not a removal
// marker; component ids and child identifiers unique, a child identifier
// not one of the device's; the document-level shared options' values
// (topics, qos, encoding, message expiry, availability). Then each
// component as [DocumentComponents] builds it is judged as [Inspect]
// judges a component.
func InspectDocument(body map[string]any, opts InspectOptions) Findings {
	in := &inspector{seen: map[identityKey]string{}}
	if body == nil {
		in.doc(KindNoDocument, "", SeverityError, nil, "nil document")
		return in.sorted()
	}
	if isMigration(body) {
		return nil
	}
	tables, err := loadInspectTables()
	if err != nil {
		in.doc(KindCatalog, "", SeverityError, nil, err.Error())
		return in.sorted()
	}
	in.t = tables
	in.ignore = opts.Ignore
	m := tables.mqtt

	doc := expandDocumentKeys(body, m)
	refused := in.documentFrame(doc)
	if refused {
		return in.sorted()
	}
	for _, c := range documentComponents(doc) {
		// A shared option the platform does not know is stripped by core
		// without a word; it is the document's, not the component's.
		in.ignore = opts.Ignore
		if len(c.Inherited) > 0 {
			in.ignore = make(map[string]bool, len(opts.Ignore)+len(c.Inherited))
			for k, v := range opts.Ignore {
				in.ignore[k] = v
			}
			for _, k := range c.Inherited {
				in.ignore[k] = true
			}
		}
		in.body(c.ID, c.Body)
	}
	return in.sorted()
}

// documentFrame applies the document-level rules of [InspectDocument] and
// reports whether one refuses the document (the components are then not
// judged: core builds none).
func (in *inspector) documentFrame(doc map[string]any) bool {
	m := in.t.mqtt
	before := len(in.out)
	refuse := func(keys []string, format string, a ...any) {
		in.doc(KindDocumentValue, "", SeverityError, keys,
			fmt.Sprintf(format, a...)+"; Home Assistant refuses the whole document")
	}
	unknown := func(where string, block map[string]any, allowed map[string]bool) {
		for _, k := range sortedKeys(block) {
			if allowed[k] {
				continue
			}
			name, level := k, "top level"
			if where != "" {
				name, level = where+"."+k, where+" block"
			}
			in.doc(KindUnknownKey, "", SeverityError, []string{name}, fmt.Sprintf(
				"%s is not a key of a device document's %s; Home Assistant refuses the whole document",
				quoteValue(name), level))
		}
	}
	top := map[string]bool{}
	for k := range m.DeviceDiscoverySchema {
		top[k] = true
	}
	unknown("", doc, top)

	// device (MQTT_DEVICE_INFO_SCHEMA, schemas.py:203-211).
	switch dev := doc["device"].(type) {
	case nil:
		if _, present := doc["device"]; present {
			refuse([]string{"device"}, "device is null")
		} else {
			in.doc(KindRequiredKey, "", SeverityError, []string{"device"},
				"device is required; Home Assistant refuses the whole document")
		}
	case map[string]any:
		allowed := map[string]bool{deprecatedViaHub: true}
		for k := range m.BundleDeviceInfoSchema {
			allowed[k] = true
		}
		unknown("device", dev, allowed)
		in.deviceBlock(dev, "device", refuse)
		ids := stringList(dev["identifiers"])
		conns := ensureList(dev["connections"])
		if len(ids) == 0 && len(conns) == 0 {
			in.doc(KindDeviceIdentity, "", SeverityError, []string{"device.identifiers", "device.connections"},
				"device needs at least one identifier or connection; Home Assistant refuses the whole document")
		}
	default:
		refuse([]string{"device"}, "device is not an object")
	}

	// origin (MQTT_ORIGIN_INFO_SCHEMA, schemas.py:213-221).
	switch org := doc["origin"].(type) {
	case nil:
		if _, present := doc["origin"]; present {
			refuse([]string{"origin"}, "origin is null")
		} else {
			in.doc(KindRequiredKey, "", SeverityError, []string{"origin"},
				"origin is required; Home Assistant refuses the whole document")
		}
	case map[string]any:
		allowed := map[string]bool{}
		for k := range m.OriginInfoSchema {
			allowed[k] = true
		}
		unknown("origin", org, allowed)
		in.originBlock(org, "origin", refuse)
	default:
		refuse([]string{"origin"}, "origin is not an object")
	}

	// The document's own shared options (schemas.py:88-128, :297-311).
	in.sharedValues(doc, refuse)

	// components and child_devices (schemas.py:261-350).
	_, hasComps := doc["components"]
	_, hasChildren := doc["child_devices"]
	if !hasComps && !hasChildren {
		in.doc(KindNoComponents, "", SeverityError, []string{"components", "child_devices"},
			"a device document needs components or child_devices; Home Assistant refuses the whole document")
	}
	var componentIDs []string
	checkComponents := func(where string, v any, platforms []string) {
		comps, ok := v.(map[string]any)
		if !ok {
			refuse([]string{where}, "%s is not an object", where)
			return
		}
		for _, id := range sortedKeys(comps) {
			componentIDs = append(componentIDs, id)
			comp, ok := comps[id].(map[string]any)
			if !ok {
				refuse([]string{where + "." + id}, "component %s is not an object", quoteValue(id))
				continue
			}
			platform, _ := coreString(comp["platform"])
			if _, present := comp["platform"]; !present {
				in.doc(KindPlatformMissing, id, SeverityError, []string{"platform"},
					id+": platform is required; Home Assistant refuses the whole document")
				continue
			}
			if !slices.Contains(platforms, platform) {
				in.doc(KindPlatformUnsupported, id, SeverityError, []string{"platform"}, fmt.Sprintf(
					"%s: %s is not a platform Home Assistant admits here; it refuses the whole document", id, quoteValue(comp["platform"])))
				continue
			}
			// check_unique_id (schemas.py:266-271).
			if slices.Contains(m.EntityPlatforms, platform) && len(comp) > 1 {
				if _, ok := coreString(comp["unique_id"]); !ok {
					in.doc(KindUniqueIDMissing, id, SeverityError, []string{"unique_id"},
						id+": unique_id is required; Home Assistant refuses the whole document")
				}
			}
		}
	}
	if hasComps {
		checkComponents("components", doc["components"], m.SupportedComponents)
	}
	var childIDs []string
	if hasChildren {
		children, ok := doc["child_devices"].([]any)
		if !ok {
			refuse([]string{"child_devices"}, "child_devices is not a list")
		}
		childAllowed := map[string]bool{}
		for k := range m.ChildDeviceDiscoverySchema {
			childAllowed[k] = true
		}
		for i, c := range children {
			where := fmt.Sprintf("child_devices[%d]", i)
			child, ok := c.(map[string]any)
			if !ok {
				refuse([]string{where}, "%s is not an object", where)
				continue
			}
			unknown(where, child, childAllowed)
			ids, ok := stringListStrict(child["identifiers"])
			if !ok || len(ids) == 0 {
				refuse([]string{where + ".identifiers"}, "%s needs at least one identifier, each a string", where)
			}
			childIDs = append(childIDs, ids...)
			if v, ok := child["name"]; ok {
				if _, ok := coreString(v); !ok {
					refuse([]string{where + ".name"}, "%s.name %s is not a string", where, quoteValue(v))
				}
			}
			if v, ok := child["components"]; ok {
				checkComponents(where+".components", v, m.EntityPlatforms)
			} else {
				in.doc(KindRequiredKey, "", SeverityError, []string{where + ".components"},
					where+".components is required; Home Assistant refuses the whole document")
			}
		}
	}
	// validate_device_discovery_components (schemas.py:319-350).
	if d := duplicates(componentIDs); len(d) > 0 {
		refuse([]string{"components"}, "component ids %s occur more than once over the device and its child devices", strings.Join(d, ", "))
	}
	if d := duplicates(childIDs); len(d) > 0 {
		refuse([]string{"child_devices"}, "child device identifiers %s occur more than once", strings.Join(d, ", "))
	}
	if dev, ok := doc["device"].(map[string]any); ok {
		own := stringList(dev["identifiers"])
		var shared []string
		for _, id := range dedupe(childIDs) {
			if slices.Contains(own, id) {
				shared = append(shared, id)
			}
		}
		if len(shared) > 0 {
			refuse([]string{"child_devices"}, "child device identifiers %s are also identifiers of the device", strings.Join(shared, ", "))
		}
	}
	for _, f := range in.out[before:] {
		if f.Scope == ScopeDocument && f.Severity == SeverityError {
			return true
		}
	}
	return false
}

// deviceBlock checks the values of a `device` block
// (_MQTT_DEVICE_INFO_SCHEMA_BASE, schemas.py:171-191 at 2026.12.4) and
// reports through refuse.
func (in *inspector) deviceBlock(dev map[string]any, where string, refuse func([]string, string, ...any)) {
	if _, ok := stringListStrict(dev["identifiers"]); !ok {
		refuse([]string{where + ".identifiers"}, "%s.identifiers must be a string or a list of strings", where)
	}
	for i, c := range ensureList(dev["connections"]) {
		pair, ok := c.([]any)
		// probatio.Length(2) is a minimum (schemas.py:177-179); core reads
		// the first two elements (entity.py:1518).
		if !ok || len(pair) < 2 {
			refuse([]string{where + ".connections"}, "%s.connections[%d] is not a [type, value] pair", where, i)
			continue
		}
		for _, v := range pair {
			if _, ok := coreString(v); !ok {
				refuse([]string{where + ".connections"}, "%s.connections[%d] holds %s, not a string", where, i, quoteValue(v))
				break
			}
		}
	}
	for _, k := range []string{"manufacturer", "model", "model_id", "name", "hw_version", "serial_number", "sw_version", "via_device", "suggested_area"} {
		if v, ok := dev[k]; ok {
			if _, ok := coreString(v); !ok {
				refuse([]string{where + "." + k}, "%s.%s %s is not a string", where, k, quoteValue(v))
			}
		}
	}
	if v, ok := dev["configuration_url"]; ok {
		if s, ok := coreString(v); !ok || !coreURL(s, true) {
			refuse([]string{where + ".configuration_url"},
				"%s.configuration_url %s is not a URL Home Assistant accepts (scheme http, https or homeassistant, and a host)", where, quoteValue(v))
		}
	}
}

// originBlock checks the values of an `origin` block
// (MQTT_ORIGIN_INFO_SCHEMA, schemas.py:213-221 at 2026.12.4).
func (in *inspector) originBlock(org map[string]any, where string, refuse func([]string, string, ...any)) {
	if v, ok := org["name"]; !ok {
		refuse([]string{where + ".name"}, "%s.name is required", where)
	} else if _, ok := coreString(v); !ok {
		refuse([]string{where + ".name"}, "%s.name %s is not a string", where, quoteValue(v))
	}
	if v, ok := org["sw_version"]; ok {
		if _, ok := coreString(v); !ok {
			refuse([]string{where + ".sw_version"}, "%s.sw_version %s is not a string", where, quoteValue(v))
		}
	}
	if v, ok := org["support_url"]; ok {
		if s, ok := coreString(v); !ok || !coreURL(s, true) {
			refuse([]string{where + ".support_url"},
				"%s.support_url %s is not a URL Home Assistant accepts (scheme http, https or homeassistant, and a host)", where, quoteValue(v))
		}
	}
}

// sharedValues checks the document's own availability and shared options
// against the validators DEVICE_DISCOVERY_SCHEMA names (schemas.py:88-128,
// :297-311 at 2026.12.4).
func (in *inspector) sharedValues(doc map[string]any, refuse func([]string, string, ...any)) {
	for _, k := range []string{"state_topic", "availability_topic"} {
		if v, ok := doc[k]; ok {
			if msg := subscribeTopicProblem(v); msg != "" {
				refuse([]string{k}, "%s %s: %s", k, quoteValue(v), msg)
			}
		}
	}
	if v, ok := doc["command_topic"]; ok {
		if msg := publishTopicProblem(v); msg != "" {
			refuse([]string{"command_topic"}, "command_topic %s: %s", quoteValue(v), msg)
		}
	}
	if _, a := doc["availability"]; a {
		if _, b := doc["availability_topic"]; b {
			refuse([]string{"availability", "availability_topic"}, "availability and availability_topic are exclusive")
		}
	}
	for i, e := range ensureList(doc["availability"]) {
		entry, ok := e.(map[string]any)
		if !ok {
			refuse([]string{"availability"}, "availability[%d] is not an object", i)
			continue
		}
		for _, k := range sortedKeys(entry) {
			switch k {
			case "topic", "payload_available", "payload_not_available", "value_template":
			default:
				refuse([]string{"availability"}, "availability[%d] carries the unknown key %s", i, quoteValue(k))
			}
		}
		if v, ok := entry["topic"]; !ok {
			refuse([]string{"availability"}, "availability[%d] has no topic", i)
		} else if msg := subscribeTopicProblem(v); msg != "" {
			refuse([]string{"availability"}, "availability[%d].topic %s: %s", i, quoteValue(v), msg)
		}
	}
	for _, k := range []string{"availability_template", "payload_available", "payload_not_available"} {
		if v, ok := doc[k]; ok {
			if _, ok := coreString(v); !ok {
				refuse([]string{k}, "%s %s is not a string", k, quoteValue(v))
			}
		}
	}
	if v, ok := doc["availability_mode"]; ok {
		if s, _ := v.(string); s != "all" && s != "any" && s != "latest" {
			refuse([]string{"availability_mode"}, "availability_mode %s is not one of all, any, latest", quoteValue(v))
		}
	}
	for _, k := range []string{"qos", "encoding", "message_expiry_interval"} {
		if v, ok := doc[k]; ok {
			if msg := coreValueRules[k](v); msg != "" {
				refuse([]string{k}, "%s %s: %s", k, quoteValue(v), msg)
			}
		}
	}
}

// isMigration reports whether body is a migration request core handles
// before any schema (_async_process_discovery_migration,
// components/mqtt/discovery.py:125-139 at 2026.12.4): `migr_discvry` or
// `migrate_discovery` equal to true (1 is, in Python) and nothing else. Any
// other body with the key is then validated as a document, which refuses the
// key.
func isMigration(body map[string]any) bool {
	v, long := body["migrate_discovery"]
	n := len(body)
	if short, hasShort := body["migr_discvry"]; hasShort {
		n-- // popped by core whatever its value
		if truthy(short) {
			if !long {
				n++ // and put back under the long key
			}
			v, long = short, true
		}
	}
	return long && n == 1 && pyEqualsTrue(v)
}

// pyEqualsTrue is Python's `v == True` for a JSON value: true, and the
// number 1.
func pyEqualsTrue(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case float64:
		return x == 1
	}
	return false
}

// expandDocumentKeys returns a copy of a document with core's abbreviations
// expanded (_replace_all_abbreviations) and no topic base applied yet: core
// applies `~` per component after it merged the shared options.
func expandDocumentKeys(body map[string]any, m hacatalog.MQTT) map[string]any {
	out := copyExpandable(body, m)
	expandAll(out, m, false)
	if short, ok := out["migr_discvry"]; ok {
		delete(out, "migr_discvry")
		if truthy(short) {
			out["migrate_discovery"] = short
		}
	}
	return out
}

// stringList is probatio.EnsureList over strings: the string elements of a
// list, or a lone string; other values are skipped.
func stringList(v any) []string {
	var out []string
	for _, e := range ensureList(v) {
		if s, ok := coreString(e); ok {
			out = append(out, s)
		}
	}
	return out
}

// stringListStrict is [ensureList] with core's cv.string on each element: ok
// is false when one is null, a list or an object.
func stringListStrict(v any) ([]string, bool) {
	var out []string
	for _, e := range ensureList(v) {
		s, ok := coreString(e)
		if !ok {
			return out, false
		}
		out = append(out, s)
	}
	return out, true
}

func anyList(ss []string) []any {
	out := make([]any, len(ss))
	for i, s := range ss {
		out[i] = s
	}
	return out
}

// duplicates is core's _duplicates (schemas.py:314-316 at 2026.12.4): each
// repeated value once, sorted, here quoted for the message.
func duplicates(values []string) []string {
	count := map[string]int{}
	for _, v := range values {
		count[v]++
	}
	var out []string
	for v, n := range count {
		if n > 1 {
			out = append(out, quoteValue(v))
		}
	}
	sort.Strings(out)
	return out
}

func dedupe(values []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, v := range values {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	sort.Strings(out)
	return out
}
