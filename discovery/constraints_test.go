// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors. Portions derived from Home Assistant Core, Copyright The Home Assistant Authors, Apache-2.0. Portions derived from probatio, Copyright 2026 Franck Nijhof, MIT.
// core citations: 2026.12.3 (Home Assistant; TestCoreCitationsArePinned)

package discovery_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	hacatalog "sukramj.dev/go-ha-catalog"

	"sukramj.dev/go-hamqtt/discovery"
	"sukramj.dev/go-hamqtt/model"
	"sukramj.dev/go-hamqtt/topic"
)

// constraintCases are bodies that one constraint of Home Assistant core
// 2026.12.3 decides, with the verdict Inspect must give.
var constraintCases = []struct {
	name string
	edit func(b *discovery.Bundle)
	want []want
}{
	{
		name: "availability and availability_topic are exclusive (schemas.py:91-111)",
		edit: func(b *discovery.Bundle) {
			set(b, "door", func(c *discovery.Component) {
				c.Availability = []discovery.AvailabilityEntry{{Topic: "hc/dishwasher-1/online"}}
				c.AvailabilityTopic = "hc/bridge"
			})
		},
		want: []want{{"door", discovery.KindKeyGroup, discovery.ScopeComponent, discovery.SeverityError, false}},
	},
	{
		name: "preset_modes without preset_mode_command_topic (climate.py, Inclusive)",
		edit: func(b *discovery.Bundle) {
			b.Components["ac"] = discovery.Component{
				Platform: hacatalog.PlatformClimate, UniqueID: "hc_ac",
				Extra: map[string]any{"preset_modes": []any{"eco"}},
			}
		},
		want: []want{{"ac", discovery.KindKeyGroup, discovery.ScopeComponent, discovery.SeverityError, false}},
	},
	{
		name: "availability_mode outside its In list (schemas.py:108)",
		edit: func(b *discovery.Bundle) {
			set(b, "door", func(c *discovery.Component) { c.AvailabilityMode = "ALL" })
		},
		want: []want{{"door", discovery.KindKeyValue, discovery.ScopeComponent, discovery.SeverityError, false}},
	},
	{
		name: "JSON light qos 5 (light/schema_json.py:106-108)",
		edit: func(b *discovery.Bundle) {
			b.Components["lamp"] = discovery.Component{
				Platform: hacatalog.PlatformLight, UniqueID: "hc_lamp", CommandTopic: "hc/set/lamp",
				Extra: map[string]any{"schema": "json", "qos": 5},
			}
		},
		want: []want{{"lamp", discovery.KindKeyValue, discovery.ScopeComponent, discovery.SeverityError, false}},
	},
	{
		name: "JSON light supported_color_modes element outside the list",
		edit: func(b *discovery.Bundle) {
			b.Components["lamp"] = discovery.Component{
				Platform: hacatalog.PlatformLight, UniqueID: "hc_lamp", CommandTopic: "hc/set/lamp",
				Extra: map[string]any{"schema": "json", "supported_color_modes": []any{"rgb", "sparkle"}},
			}
		},
		want: []want{{"lamp", discovery.KindKeyValue, discovery.ScopeComponent, discovery.SeverityError, false}},
	},
	{
		name: "icon without prefix (config_validation.py:479-486)",
		edit: func(b *discovery.Bundle) {
			set(b, "door", func(c *discovery.Component) { c.Icon = "thermometer" })
		},
		want: []want{{"door", discovery.KindKeyValue, discovery.ScopeComponent, discovery.SeverityError, false}},
	},
	{
		name: "entity_picture that is not a URL (config_validation.py:862-883)",
		edit: func(b *discovery.Bundle) {
			set(b, "door", func(c *discovery.Component) { c.EntityPicture = "/local/x.png" })
		},
		want: []want{{"door", discovery.KindKeyValue, discovery.ScopeComponent, discovery.SeverityError, false}},
	},
	{
		name: "device_class in capitals is lowercased by core (sensor/const.py:568-570)",
		edit: func(b *discovery.Bundle) {
			set(b, "power", func(c *discovery.Component) {
				c.DeviceClass = "Power"
				c.StateClass = "MEASUREMENT"
			})
		},
	},
	{
		name: "a binary_sensor device_class in capitals is lowercased too",
		edit: func(b *discovery.Bundle) {
			set(b, "door", func(c *discovery.Component) { c.DeviceClass = "DOOR" })
		},
	},
	{
		name: "a numeric unique_id is coerced by cv.string (schemas.py:243, :262)",
		edit: func(b *discovery.Bundle) {
			set(b, "door", func(c *discovery.Component) {
				c.UniqueID = ""
				c.Extra = map[string]any{"unique_id": 42}
			})
		},
	},
	{
		name: "an invalid state class refuses the entity (sensor/const.py:600-602)",
		edit: func(b *discovery.Bundle) {
			set(b, "power", func(c *discovery.Component) { c.StateClass = "totalincreasing" })
		},
		want: []want{{"power", discovery.KindStateClass, discovery.ScopeComponent, discovery.SeverityError, false}},
	},
	{
		name: "a light without schema is basic and needs command_topic (light/schema.py:7-13)",
		edit: func(b *discovery.Bundle) {
			b.Components["lamp"] = discovery.Component{Platform: hacatalog.PlatformLight, UniqueID: "hc_lamp"}
		},
		want: []want{{"lamp", discovery.KindRequiredKey, discovery.ScopeComponent, discovery.SeverityError, false}},
	},
	{
		name: "a light without schema strips json-only keys",
		edit: func(b *discovery.Bundle) {
			b.Components["lamp"] = discovery.Component{
				Platform: hacatalog.PlatformLight, UniqueID: "hc_lamp", CommandTopic: "hc/set/lamp",
				Extra: map[string]any{"brightness": true},
			}
		},
		want: []want{{"lamp", discovery.KindUnknownKey, discovery.ScopeComponent, discovery.SeverityWarning, true}},
	},
	{
		name: "a light's schema is lowercased: JSON is json",
		edit: func(b *discovery.Bundle) {
			b.Components["lamp"] = discovery.Component{
				Platform: hacatalog.PlatformLight, UniqueID: "hc_lamp", CommandTopic: "hc/set/lamp",
				Extra: map[string]any{"schema": "JSON", "brightness": true},
			}
		},
	},
	{
		name: "a light schema naming no variant",
		edit: func(b *discovery.Bundle) {
			b.Components["lamp"] = discovery.Component{
				Platform: hacatalog.PlatformLight, UniqueID: "hc_lamp", CommandTopic: "hc/set/lamp",
				Extra: map[string]any{"schema": "fancy"},
			}
		},
		want: []want{{"lamp", discovery.KindKeyValue, discovery.ScopeComponent, discovery.SeverityError, false}},
	},
	{
		name: "an infrared entity without schema is refused (infrared.py:67-93)",
		edit: func(b *discovery.Bundle) {
			b.Components["ir"] = discovery.Component{
				Platform: hacatalog.PlatformInfrared, UniqueID: "hc_ir", CommandTopic: "hc/set/ir",
			}
		},
		want: []want{{"ir", discovery.KindRequiredKey, discovery.ScopeComponent, discovery.SeverityError, false}},
	},
	{
		name: "a component id with a space (discovery.py:317-320)",
		edit: func(b *discovery.Bundle) {
			b.Components["rack door"] = b.Components["door"]
			delete(b.Components, "door")
		},
		want: []want{{"rack door", discovery.KindComponentID, discovery.ScopeComponent, discovery.SeverityWarning, false}},
	},
	{
		name: "a via_device naming the device itself (schemas.py:143-160)",
		edit: func(b *discovery.Bundle) { b.Device.ViaDevice = "hc:dishwasher-1" },
		want: []want{{"", discovery.KindViaDevice, discovery.ScopeDocument, discovery.SeverityWarning, false}},
	},
	{
		name: "a default_entity_id of another domain (entity.py:1882-1897)",
		edit: func(b *discovery.Bundle) {
			set(b, "door", func(c *discovery.Component) { c.DefaultEntityID = "sensor.door" })
		},
		want: []want{{"door", discovery.KindDefaultEntityID, discovery.ScopeComponent, discovery.SeverityWarning, false}},
	},
	{
		name: "a default_entity_id without a dot",
		edit: func(b *discovery.Bundle) {
			set(b, "door", func(c *discovery.Component) { c.DefaultEntityID = "door" })
		},
		want: []want{{"door", discovery.KindDefaultEntityID, discovery.ScopeComponent, discovery.SeverityWarning, false}},
	},
	{
		name: "a number step of NaN is not a number (number.py:98-100)",
		edit: func(b *discovery.Bundle) {
			set(b, "delay", func(c *discovery.Component) {
				c.Step = nil
				c.Extra = map[string]any{"step": "nan"}
			})
		},
		want: []want{{"delay", discovery.KindNumberBounds, discovery.ScopeComponent, discovery.SeverityError, false}},
	},
}

func TestInspectAppliesCoreConstraints(t *testing.T) {
	t.Parallel()
	for _, tc := range constraintCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			b := inspectBundle()
			tc.edit(b)
			findingsMatch(t, discovery.Inspect(b, discovery.InspectOptions{}), tc.want)
		})
	}
}

// TestInspectMessagesQuoteBodyValues: a value from the body reaches
// Finding.Message quoted, its control bytes escaped.
func TestInspectMessagesQuoteBodyValues(t *testing.T) {
	t.Parallel()
	b := inspectBundle()
	set(b, "door", func(c *discovery.Component) {
		c.Extra = map[string]any{"entity_category": "conf\x1b[31mig\nX"}
	})
	set(b, "delay", func(c *discovery.Component) {
		c.Step = nil
		c.Extra = map[string]any{"step": "\x1b]0;x\a"}
	})
	b.Components["lamp"] = discovery.Component{
		Platform: hacatalog.PlatformLight, UniqueID: "hc_lamp", CommandTopic: "hc/set/lamp",
		Extra: map[string]any{"schema": "\x1b[2J"},
	}
	got := discovery.Inspect(b, discovery.InspectOptions{})
	if len(got) < 3 {
		t.Fatalf("want three findings, got:\n%s", dumpFindings(got))
	}
	for _, f := range got {
		if strings.IndexFunc(f.Message, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0 {
			t.Errorf("raw control byte in %q", f.Message)
		}
	}
}

// TestStrippableMeansCoreDropsTheKey guards the strippable flag: a kind Contain
// may strip must be one Home Assistant drops itself, with the core line that
// drops it. A kind a case marks strippable without a row here fails.
func TestStrippableMeansCoreDropsTheKey(t *testing.T) {
	t.Parallel()
	drops := map[discovery.FindingKind]string{
		discovery.KindUnknownKey:      "extra=REMOVE_EXTRA on every platform schema (e.g. components/mqtt/sensor.py)",
		discovery.KindAvailabilityKey: "the availability entry schema inherits REMOVE_EXTRA (components/mqtt/schemas.py:104-126)",
	}
	var all []want
	for _, tc := range inspectCases {
		all = append(all, tc.want...)
	}
	for _, tc := range constraintCases {
		all = append(all, tc.want...)
	}
	for _, w := range all {
		if _, ok := drops[w.kind]; w.strip && !ok {
			t.Errorf("%s is strippable but no core line drops it", w.kind)
		}
		if _, ok := drops[w.kind]; !w.strip && ok && w.severity == discovery.SeverityWarning {
			t.Errorf("%s is listed as dropped by core but not strippable", w.kind)
		}
	}
}

// TestInspectReadsEverySchemaKeyField: a constraint go-ha-catalog adds to
// SchemaKey fails here before Inspect ignores it unnoticed.
func TestInspectReadsEverySchemaKeyField(t *testing.T) {
	t.Parallel()
	read := map[string]string{
		"Required":  "keys: KindRequiredKey; variant: a required discriminator",
		"Default":   "variant: the discriminator default; number: the bounds' defaults",
		"Allowed":   "constraints: KindKeyValue",
		"Type":      "constraints: the coercion an Allowed comparison runs after",
		"Exclusive": "constraints: KindKeyGroup",
		"Inclusive": "constraints: KindKeyGroup",
	}
	typ := reflect.TypeFor[hacatalog.SchemaKey]()
	fields := make([]string, 0, typ.NumField())
	for i := range typ.NumField() {
		fields = append(fields, typ.Field(i).Name)
		if _, ok := read[typ.Field(i).Name]; !ok {
			t.Errorf("hacatalog.SchemaKey.%s is not read by Inspect", typ.Field(i).Name)
		}
	}
	for name := range read {
		if !slices.Contains(fields, name) {
			t.Errorf("hacatalog.SchemaKey has no field %s any more", name)
		}
	}
}

// TestInspectJudgesChildDevicesAsEncoded: a declared child with no component is
// not in the encoded document, so its identifier cannot refuse it; a duplicate
// unique_id split across the device and a child is blamed on the child's, which
// core processes later.
func TestInspectJudgesChildDevicesAsEncoded(t *testing.T) {
	t.Parallel()

	b := inspectBundle()
	b.ChildDevices = []discovery.ChildDeviceInfo{{Name: "orphan"}}
	if c := discovery.Contain(b, discovery.ContainOptions{}); !c.Publishable() {
		t.Errorf("an unused child without identifier made the document unpublishable: %v", c.Err())
	}

	b = inspectBundle()
	b.AssignChild(discovery.ChildDeviceInfo{Identifiers: []string{"hc:c1"}}, "door")
	b.ChildDevices = append(b.ChildDevices, discovery.ChildDeviceInfo{Identifiers: []string{"hc:c2", "hc:c1"}})
	if c := discovery.Contain(b, discovery.ContainOptions{}); !c.Publishable() {
		t.Errorf("an unused child repeating a used identifier made the document unpublishable: %v", c.Err())
	}

	b = inspectBundle()
	b.Components["a_rack"] = discovery.Component{
		Platform: hacatalog.PlatformBinarySensor, UniqueID: "hc_dishwasher_1_door",
		StateTopic: "hc/status/rack/door",
	}
	b.AssignChild(discovery.ChildDeviceInfo{Identifiers: []string{"hc:rack"}}, "a_rack")
	got := discovery.Inspect(b, discovery.InspectOptions{}).Errors()
	if len(got) != 1 || got[0].Kind != discovery.KindUniqueIDDuplicate || got[0].Component != "a_rack" {
		t.Errorf("want the child's a_rack blamed for the duplicate, got:\n%s", dumpFindings(got))
	}
}

// TestInspectBodyJudgesThePerEntityForm: unique_id is optional in the
// per-entity form, so its absence is a warning and the rest of the body is
// still judged; a child_device makes it required.
func TestInspectBodyJudgesThePerEntityForm(t *testing.T) {
	t.Parallel()

	body := map[string]any{"command_topic": "x/set", "icon": "power", "name": "Plug"}
	got := discovery.InspectBody(hacatalog.PlatformSwitch, body, discovery.InspectOptions{})
	kinds := make([]discovery.FindingKind, 0, len(got))
	for _, f := range got {
		kinds = append(kinds, f.Kind)
		if f.Scope != discovery.ScopeComponent || f.Component != "switch" {
			t.Errorf("finding %+v: want component scope on %q", f, "switch")
		}
	}
	if !slices.Contains(kinds, discovery.KindUniqueIDMissing) || !slices.Contains(kinds, discovery.KindKeyValue) {
		t.Fatalf("want a unique_id warning and the icon error, got:\n%s", dumpFindings(got))
	}
	for _, f := range got {
		if f.Kind == discovery.KindUniqueIDMissing && f.Severity != discovery.SeverityWarning {
			t.Errorf("unique_id missing is %s in the per-entity form, want a warning", f.Severity)
		}
	}
	if _, has := body["platform"]; has {
		t.Error("InspectBody modified its input")
	}

	body = map[string]any{"command_topic": "x/set", "device": map[string]any{"child_device": map[string]any{"identifiers": []any{"c1"}}, "identifiers": []any{"d"}}}
	errs := discovery.InspectBody(hacatalog.PlatformSwitch, body, discovery.InspectOptions{}).Errors()
	if len(errs) != 1 || errs[0].Kind != discovery.KindUniqueIDMissing {
		t.Errorf("want unique_id required beside child_device, got:\n%s", dumpFindings(errs))
	}
}

// TestRenderListsNoZeroIdentifier: an identifier without a value names nothing;
// listed it reads "alt:" and keys every such device on one string.
func TestRenderListsNoZeroIdentifier(t *testing.T) {
	t.Parallel()
	dev := &model.Device{
		Identity: model.Identity{IDs: []model.Identifier{{Namespace: "serial", Value: "X1"}, {Namespace: "alt"}}},
		Name:     model.L("Plug"),
	}
	e := &model.Basic{
		EntityKey: "power", EntityPlatform: hacatalog.PlatformSensor,
		Binds: []model.Binding{{Role: model.RoleState, Slot: model.S(dev.UID(), "", model.BucketValues, "power"), Mode: model.Read}},
	}
	b, err := discovery.Render(discovery.StdContext{Layout: topic.Default{Root: "x"}, Namespace: "x"}, dev, []model.Entity{e}, discovery.Origin{Name: "t"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(b.Device.Identifiers, []string{"serial:X1"}) {
		t.Errorf("identifiers = %q", b.Device.Identifiers)
	}
}

// TestInspectJudgesClosedTiltPositionsAsCore pins cover's closed_tilt_positions
// to core (components/mqtt/cover.py:274-280): one value or a list, not empty,
// each 0 or 100, none twice. Each verdict was measured with probatio 0.13.0,
// core's pin: a JSON number or false equal to 0 or 100 passes, a string, true,
// 50, a duplicate (also 0 beside 0.0), [] and null are refused.
func TestInspectJudgesClosedTiltPositionsAsCore(t *testing.T) {
	t.Parallel()
	cases := []struct {
		value   any
		refused bool
	}{
		{[]any{0.0, 100.0}, false},
		{[]any{100.0, 0.0}, false},
		{0.0, false},
		{100.0, false},
		{[]any{false}, false},
		{false, false},
		{[]any{true}, true},
		{[]any{"0"}, true},
		{"100", true},
		{[]any{50.0}, true},
		{[]any{0.0, 0.0}, true},
		{[]any{0.0, false}, true},
		{[]any{}, true},
		{nil, true},
		{[]any{nil}, true},
	}
	for _, tc := range cases {
		b := inspectBundle()
		b.Components["blind"] = discovery.Component{
			Platform: hacatalog.PlatformCover, UniqueID: "hc_blind", CommandTopic: "hc/set/blind",
			// open_tilt_position 50 is none of the closed positions core
			// allows, so validate_options (cover.py:223-228) cannot refuse
			// and the verdict is the schema's alone.
			Extra: map[string]any{"closed_tilt_positions": tc.value, "open_tilt_position": 50.0},
		}
		refused := false
		for _, f := range discovery.Inspect(b, discovery.InspectOptions{}) {
			if f.Component == "blind" && f.Kind == discovery.KindKeyValue {
				refused = true
			}
		}
		if refused != tc.refused {
			t.Errorf("closed_tilt_positions %#v: refused %v, core refuses %v", tc.value, refused, tc.refused)
		}
	}
}

// TestInspectJudgesIconAsCore pins the icon rule of core 2026.12.3
// (helpers/config_validation.py:479-486): the value is stripped, then needs a
// colon and no whitespace. The whitespace and strip cases follow core's commit
// f7daa8f90e2 (#187651); the bare colon, which core accepts, the separators
// U+001C–U+001F and the no-break space, which Python counts as whitespace, and
// a name without a prefix are added here.
func TestInspectJudgesIconAsCore(t *testing.T) {
	t.Parallel()
	cases := []struct {
		icon    string
		refused bool
	}{
		{"mdi:work", false},
		{" mdi:work", false},
		{"mdi:work\n", false},
		{"\tmdi:work  ", false},
		{"\x1cmdi:work\x1f", false},
		{":", false},
		{"mdi:wo rk", true},
		{"mdi:\twork", true},
		{"mdi: work", true},
		{"mdi:wo rk", true},
		{"mdi:wo\x1drk", true},
		{"thermometer", true},
	}
	for _, tc := range cases {
		b := inspectBundle()
		set(b, "door", func(c *discovery.Component) { c.Icon = tc.icon })
		refused := false
		for _, f := range discovery.Inspect(b, discovery.InspectOptions{}) {
			if f.Component == "door" && f.Kind == discovery.KindKeyValue {
				refused = true
			}
		}
		if refused != tc.refused {
			t.Errorf("icon %q: refused %v, core refuses %v", tc.icon, refused, tc.refused)
		}
	}
}

// TestInspectJudgesCoverTiltOptionsAsCore pins the tilt part of cover's
// validate_options and resolve_tilt_positions (components/mqtt/cover.py:134-154,
// :199-228 at 2026.12.3). Each verdict was measured by running those lines of
// core unchanged over the same configs (all values the schema accepts).
func TestInspectJudgesCoverTiltOptionsAsCore(t *testing.T) {
	t.Parallel()
	cases := []struct {
		extra   map[string]any
		refused bool
	}{
		{map[string]any{}, false},
		{map[string]any{"tilt_start_angle": -45.0}, true},
		{map[string]any{"tilt_end_angle": 45.0}, true},
		{map[string]any{"tilt_start_angle": 30.0, "tilt_end_angle": 30.0}, true},
		{map[string]any{"tilt_start_angle": -90.0, "tilt_end_angle": 90.0}, false},
		{map[string]any{"tilt_start_angle": 0.0, "tilt_end_angle": 90.0}, false},
		{map[string]any{"tilt_start_angle": -90.0, "tilt_end_angle": 0.0}, false},
		{map[string]any{"tilt_start_angle": -45.0, "tilt_end_angle": 90.0}, false},
		{map[string]any{"tilt_start_angle": -30.0, "tilt_end_angle": 30.0, "open_tilt_position": 0.0}, true},
		{map[string]any{"tilt_opened_value": 100.0}, false},
		{map[string]any{"tilt_opened_value": 100.0, "open_tilt_position": 50.0}, true},
		{map[string]any{"tilt_closed_value": 0.0, "tilt_start_angle": -90.0, "tilt_end_angle": 90.0}, true},
		{map[string]any{"open_tilt_position": 0.0}, false},
		{map[string]any{"open_tilt_position": 0.0, "closed_tilt_positions": []any{0.0}}, true},
		{map[string]any{"open_tilt_position": 100.0, "closed_tilt_positions": []any{0.0, 100.0}}, true},
		{map[string]any{"open_tilt_position": 50.0, "closed_tilt_positions": []any{0.0, 100.0}}, false},
		{map[string]any{"closed_tilt_positions": []any{100.0}}, true},
		{map[string]any{"closed_tilt_positions": []any{0.0}}, false},
		{map[string]any{"tilt_start_angle": -10.0, "tilt_end_angle": 30.0}, false},
		{map[string]any{"tilt_start_angle": -25.0, "tilt_end_angle": 75.0}, false},
		{map[string]any{"tilt_start_angle": -75.0, "tilt_end_angle": 25.0}, false},
		{map[string]any{"tilt_start_angle": true, "tilt_end_angle": false}, false},
	}
	for _, tc := range cases {
		b := inspectBundle()
		b.Components["blind"] = discovery.Component{
			Platform: hacatalog.PlatformCover, UniqueID: "hc_blind", CommandTopic: "hc/set/blind",
			Extra: tc.extra,
		}
		var got []string
		for _, f := range discovery.Inspect(b, discovery.InspectOptions{}) {
			if f.Component == "blind" && f.Severity == discovery.SeverityError {
				got = append(got, f.Message)
			}
		}
		if (len(got) > 0) != tc.refused {
			t.Errorf("cover %v: refused %v %q, core refuses %v", tc.extra, len(got) > 0, got, tc.refused)
		}
	}
}

// TestInspectJudgesClimateModesAsCore pins climate's `modes`
// (components/mqtt/climate.py:274-284 at 2026.12.3): one mode or a list, each a
// member of HVACMode. The verdicts were measured with probatio 0.13.0.
func TestInspectJudgesClimateModesAsCore(t *testing.T) {
	t.Parallel()
	cases := []struct {
		modes   any
		refused bool
	}{
		{[]any{"off", "heat"}, false},
		{"auto", false},
		{[]any{"off", "heat", "cool", "heat_cool", "auto", "dry", "fan_only"}, false},
		{[]any{}, false},
		{nil, false},
		{[]any{"OFF"}, true},
		{[]any{"off", "sparkle"}, true},
		{[]any{1.0}, true},
		{[]any{nil}, true},
		{[]any{true}, true},
	}
	for _, tc := range cases {
		b := inspectBundle()
		b.Components["hvac"] = discovery.Component{
			Platform: hacatalog.PlatformClimate, UniqueID: "hc_hvac",
			Extra: map[string]any{"modes": tc.modes, "mode_command_topic": "hc/set/hvac"},
		}
		refused := false
		for _, f := range discovery.Inspect(b, discovery.InspectOptions{}) {
			if f.Component == "hvac" && f.Kind == discovery.KindKeyValue && slices.Contains(f.Keys, "modes") {
				refused = true
			}
		}
		if refused != tc.refused {
			t.Errorf("climate modes %#v: refused %v, core refuses %v", tc.modes, refused, tc.refused)
		}
	}
}
