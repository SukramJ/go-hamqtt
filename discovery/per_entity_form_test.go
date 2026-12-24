// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors. Portions derived from Home Assistant Core, Copyright The Home Assistant Authors, Apache-2.0.
// core citations: 2026.12.2 (Home Assistant; TestCoreCitationsArePinned)

package discovery_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	hacatalog "sukramj.dev/go-ha-catalog"

	"sukramj.dev/go-hamqtt/discovery"
	"sukramj.dev/go-hamqtt/model"
	"sukramj.dev/go-hamqtt/topic"
)

// loomContext is a consumer whose fleet is already published: its node id and
// its device identifier are deliberately different strings, and it publishes no
// entity-id seed at all. Both are measured properties of openccu-loom.
type loomContext struct {
	discovery.StdContext
}

func (loomContext) NodeID(dev *model.Device) string { return "ccu1_" + strings.ToLower(dev.UID()) }

func (loomContext) ObjectID(*model.Device, model.Entity) string { return "" }

func publishedDevice() *model.Device {
	return &model.Device{
		Identity: model.Identity{IDs: []model.Identifier{{Value: "openccu-loom_0001abc"}}},
		Name:     model.L("Thermostat"),
		Model:    "HmIP-eTRV-2",
	}
}

func publishedEntity() *model.Basic {
	return &model.Basic{
		EntityKey:      "1_temperature",
		EntityPlatform: hacatalog.PlatformSensor,
		Description:    model.Description{Name: model.L("Temperature")},
		Binds: []model.Binding{{
			Role: model.RoleState,
			Slot: model.S("openccu-loom_0001abc", "1", model.BucketValues, "ACTUAL_TEMPERATURE").In("ccu-01", "HmIP-RF"),
			Mode: model.Read,
		}},
	}
}

func publishedContext() loomContext {
	return loomContext{discovery.StdContext{
		Layout:    topic.Default{Root: "loom"},
		Namespace: "",
		Enc:       discovery.RawEncoding,
	}}
}

// TestAnEmptyObjectIDSuppressesTheSeed. The key decides the entity id. A
// consumer whose fleet never carried one cannot accept one now: Home
// Assistant would seed an id where it currently derives its own, and it does
// not rename an entity back.
func TestAnEmptyObjectIDSuppressesTheSeed(t *testing.T) {
	t.Parallel()

	dev := publishedDevice()
	bundle, err := discovery.Render(publishedContext(), dev, []model.Entity{publishedEntity()},
		discovery.Origin{Name: "openccu-loom"})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	body := entityBody(t, bundle.Components["1_temperature"])
	if _, has := body["default_entity_id"]; has {
		t.Errorf("the seed was published although the consumer declined it: %v", body["default_entity_id"])
	}

	// The default is unchanged: a consumer with no opinion still gets one.
	std := discovery.StdContext{Layout: topic.Default{Root: "loom"}, Namespace: "x"}
	plain, err := discovery.Render(std, publishedDevice(), []model.Entity{publishedEntity()},
		discovery.Origin{Name: "x"})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if got := plain.Components["1_temperature"].DefaultEntityID; got == "" {
		t.Error("StdContext stopped seeding the entity id")
	}
}

// TestNodeIDAndIdentifierCanDiffer covers a consumer whose two ids differ: one
// measured consumer publishes under node id `ccu1_<addr>` while its device
// block says `openccu-loom_<addr>`. Deriving both from Identity.UID makes one
// of them wrong whichever way it is filled.
func TestNodeIDAndIdentifierCanDiffer(t *testing.T) {
	t.Parallel()

	dev := publishedDevice()
	bundle, err := discovery.Render(publishedContext(), dev, []model.Entity{publishedEntity()},
		discovery.Origin{Name: "openccu-loom"})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if got, want := bundle.NodeID, "ccu1_openccu-loom_0001abc"; got != want {
		t.Errorf("NodeID = %q, want the consumer's own %q", got, want)
	}
	if got := bundle.Device.Identifiers[0]; got != "openccu-loom_0001abc" {
		t.Errorf("device identifier = %q, want it independent of the node id", got)
	}
	if got := bundle.Topic(""); got != "homeassistant/device/ccu1_openccu-loom_0001abc/config" {
		t.Errorf("topic = %q", got)
	}
}

// TestRenderComponentCarriesTheFrame. Five of the six consuming projects
// publish the per-entity form, and the first full consumer cannot switch:
// its retained configs are on brokers and Home Assistant refuses a bundle
// while a per-entity config for the same entity is still retained.
//
// The platform stays on the struct and leaves the bytes. Both are needed: a
// per-entity consumer reads it to name the topic segment, and Home Assistant
// declares the key on no platform.
func TestRenderComponentCarriesTheFrame(t *testing.T) {
	t.Parallel()

	dev := publishedDevice()
	comp, err := discovery.RenderComponent(publishedContext(), dev, publishedEntity(),
		discovery.Origin{Name: "openccu-loom", SW: "0.77.0"})
	if err != nil {
		t.Fatalf("RenderComponent: %v", err)
	}
	if comp.Platform != hacatalog.PlatformSensor {
		t.Errorf("platform = %q, want it kept for the caller's topic", comp.Platform)
	}

	raw, err := comp.EntityJSON()
	if err != nil {
		t.Fatalf("EntityJSON: %v", err)
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if _, has := body["platform"]; has {
		t.Error("the per-entity bytes carry a platform the topic already states")
	}
	devBlock, _ := body["device"].(map[string]any)
	if devBlock == nil || devBlock["name"] != "Thermostat" {
		t.Errorf("device block = %v, want it on the component", body["device"])
	}
	origin, _ := body["origin"].(map[string]any)
	if origin == nil || origin["name"] != "openccu-loom" {
		t.Errorf("origin = %v", body["origin"])
	}
	if body["unique_id"] == nil || body["state_topic"] == nil {
		t.Errorf("the component lost its own keys: %v", body)
	}
}

// TestRenderComponentRefusesADeviceWithNoIdentity, because Home Assistant
// registers such a device under nothing and every entity under it collides.
func TestRenderComponentRefusesADeviceWithNoIdentity(t *testing.T) {
	t.Parallel()

	if _, err := discovery.RenderComponent(publishedContext(), &model.Device{}, publishedEntity(),
		discovery.Origin{Name: "x"}); err == nil {
		t.Error("a device with no identity was rendered")
	}
}

// TestAvailabilityCarriesTheChannelToo: a consumer whose availability is per
// channel rather than per device — one measured plane publishes it per alarm
// zone — could not otherwise reach its own topic from LevelDevice.
func TestAvailabilityCarriesTheChannelToo(t *testing.T) {
	t.Parallel()

	e := publishedEntity()
	e.Description.Availability = model.Availability{
		Levels: []model.AvailabilityLevel{model.LevelDevice},
	}
	entries := discovery.StdContext{
		Layout: channelLayout{}, Namespace: "",
	}.Availability(publishedDevice(), e)
	if len(entries) != 1 || entries[0].Topic != "openccu-loom_0001abc/1" {
		t.Errorf("entries = %+v, want the channel carried through", entries)
	}
}

// channelLayout reports the segments a device-level availability call
// received, so the test can see what reached it.
type channelLayout struct{ topic.Default }

func (channelLayout) Availability(s model.Slot) string { return s.Address + "/" + s.Channel }

// TestAvailabilityCarriesTheEntitysScope. A device availability topic inside a
// controller and an interface cannot be rendered from a model.Identity, because
// an identity has no scope and `model` may not import `topic`.
func TestAvailabilityCarriesTheEntitysScope(t *testing.T) {
	t.Parallel()

	e := publishedEntity()
	e.Description.Availability = model.Availability{
		Levels: []model.AvailabilityLevel{model.LevelDevice},
	}
	entries := publishedContext().Availability(publishedDevice(), e)
	if len(entries) != 1 {
		t.Fatalf("entries = %+v", entries)
	}
	want := "loom/ccu-01/HmIP-RF/openccu-loom_0001abc/availability"
	if entries[0].Topic != want {
		t.Errorf("availability topic = %q, want %q", entries[0].Topic, want)
	}
}

// TestParentAvailabilityKeepsTheScopeAndSwapsTheAddress: LevelParent resolves
// through Via, which gives the right identity; the scope comes from the entity.
func TestParentAvailabilityKeepsTheScopeAndSwapsTheAddress(t *testing.T) {
	t.Parallel()

	dev := publishedDevice()
	dev.Via = &model.Identity{IDs: []model.Identifier{{Value: "openccu-loom_central"}}}
	e := publishedEntity()
	e.Description.Availability = model.Availability{
		Levels: []model.AvailabilityLevel{model.LevelParent},
	}
	entries := publishedContext().Availability(dev, e)
	if len(entries) != 1 {
		t.Fatalf("entries = %+v", entries)
	}
	want := "loom/ccu-01/HmIP-RF/openccu-loom_central/availability"
	if entries[0].Topic != want {
		t.Errorf("parent availability = %q, want %q", entries[0].Topic, want)
	}
}

// TestValueTemplateIsPerEntity. Context.Encoding is one answer for a whole
// consumer, and a consumer is rarely uniform: bare datapoint topics, composites
// assembled by a hand-written template, and event entities that must carry
// none.
func TestValueTemplateIsPerEntity(t *testing.T) {
	t.Parallel()

	envelope := discovery.StdContext{Layout: topic.Default{Root: "loom"}, Namespace: "x"}

	// No opinion: the encoding decides, as before.
	derived := publishedEntity()
	if got := renderPublished(t, envelope, derived).ValueTemplate; got != discovery.ValueTemplate {
		t.Errorf("derived template = %q, want the envelope default", got)
	}

	// An explicit template wins over the encoding.
	custom := publishedEntity()
	custom.Description.ValueTemplate = "{{ value_json.level | float * 100 }}"
	if got := renderPublished(t, envelope, custom).ValueTemplate; got != custom.Description.ValueTemplate {
		t.Errorf("custom template = %q", got)
	}

	// And an entity can decline one even under envelope encoding, which an
	// empty string cannot express because that is also "no opinion".
	none := publishedEntity()
	none.Description.ValueTemplate = model.NoValueTemplate
	if got := renderPublished(t, envelope, none).ValueTemplate; got != "" {
		t.Errorf("declined template = %q, want none", got)
	}
}

func renderPublished(t *testing.T, ctx discovery.Context, e model.Entity) discovery.Component {
	t.Helper()
	bundle, err := discovery.Render(ctx, publishedDevice(), []model.Entity{e}, discovery.Origin{Name: "x"})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	return bundle.Components[e.Key()]
}

func entityBody(t *testing.T, c discovery.Component) map[string]any {
	t.Helper()
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return body
}

// TestDeviceFromInfoRoundTrips. A consumer in the middle of a migration
// harvests its device block the old way and renders the new way, so the pair
// has to be lossless in both directions or the fleet's identifiers move --
// and Home Assistant keys the device registry on exactly those.
func TestDeviceFromInfoRoundTrips(t *testing.T) {
	t.Parallel()

	want := discovery.DeviceInfo{
		Identifiers:      []string{"ccu1_0001abc"},
		Connections:      [][2]string{{"mac", "00:11:22:33:44:55"}},
		Name:             "Living room thermostat",
		Manufacturer:     "eQ-3",
		Model:            "HmIP-eTRV-2",
		ModelID:          "HmIP-eTRV-2",
		SWVersion:        "1.4.2",
		HWVersion:        "A",
		SerialNumber:     "0001ABC",
		SuggestedArea:    "Living room",
		ConfigurationURL: "http://ccu/addons/loom",
		ViaDevice:        "ccu1",
	}

	got := discovery.NewDeviceInfo(discovery.DeviceFromInfo(want), "en")
	if !reflect.DeepEqual(got, want) {
		t.Errorf("round trip\n got %+v\nwant %+v", got, want)
	}
}

// TestDeviceFromInfoRoundTripsAChildDevice: the child block is part of the
// same lossless pair. A consumer that harvests a block with a child device
// and renders it through the model must publish the identifiers it harvested,
// because Home Assistant converts an existing device into a child device in
// place only when they match.
func TestDeviceFromInfoRoundTripsAChildDevice(t *testing.T) {
	t.Parallel()

	want := discovery.DeviceInfo{
		Identifiers:  []string{"ccu1_0001abc"},
		Name:         "Flush-mount actuator",
		Manufacturer: "eQ-3",
		ViaDevice:    "ccu1",
		ChildDevice: &discovery.ChildDeviceInfo{
			Identifiers: []string{"ccu1_0001abc-2"},
			Name:        "Group 2",
		},
	}

	got := discovery.NewDeviceInfo(discovery.DeviceFromInfo(want), "en")
	if !reflect.DeepEqual(got, want) {
		t.Errorf("round trip\n got %+v\nwant %+v", got, want)
	}
}

// TestRenderComponentCarriesTheChildDevice pins the wire shape of the
// per-entity form: the device block keeps describing the parent, and
// `child_device` carries the part's identifiers and name and nothing else
// (MQTT_ENTITY_CHILD_DEVICE_INFO_SCHEMA, components/mqtt/schemas.py:163-170
// at core 2026.12.2).
func TestRenderComponentCarriesTheChildDevice(t *testing.T) {
	t.Parallel()

	dev := publishedDevice()
	parentIDs := discovery.NewDeviceInfo(dev, "en").Identifiers
	dev.Child = &model.ChildDevice{
		IDs:  []model.Identifier{{Value: "openccu-loom_0001abc-2"}},
		Name: model.Localized{Default: "Group 2", Lang: map[string]string{"de": "Gruppe 2"}},
	}
	comp, err := discovery.RenderComponent(publishedContext(), dev, publishedEntity(), discovery.Origin{Name: "x"})
	if err != nil {
		t.Fatalf("RenderComponent: %v", err)
	}
	raw, err := comp.EntityJSON()
	if err != nil {
		t.Fatalf("EntityJSON: %v", err)
	}
	var body struct {
		Device struct {
			Identifiers []string       `json:"identifiers"`
			Name        string         `json:"name"`
			Child       map[string]any `json:"child_device"`
		} `json:"device"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if !reflect.DeepEqual(body.Device.Identifiers, parentIDs) || body.Device.Name != "Thermostat" {
		t.Errorf("device block = %+v, want it to stay the parent", body.Device)
	}
	wantChild := map[string]any{"identifiers": []any{"openccu-loom_0001abc-2"}, "name": "Group 2"}
	if !reflect.DeepEqual(body.Device.Child, wantChild) {
		t.Errorf("child_device = %v, want %v", body.Device.Child, wantChild)
	}
}

// TestRenderComponentRefusesAChildDeviceWithNoIdentifier: Home Assistant
// requires at least one, and the identifier is what a child device is
// converted and found again by.
func TestRenderComponentRefusesAChildDeviceWithNoIdentifier(t *testing.T) {
	t.Parallel()

	dev := publishedDevice()
	dev.Child = &model.ChildDevice{Name: model.L("Group 2")}
	if _, err := discovery.RenderComponent(publishedContext(), dev, publishedEntity(),
		discovery.Origin{Name: "x"}); err == nil {
		t.Error("a child device with no identifier was rendered")
	}
}

// TestRenderRefusesAChildDevice: a device document's device block has no
// `child_device`, so a bundle rendered with one would be refused whole.
func TestRenderRefusesAChildDevice(t *testing.T) {
	t.Parallel()

	dev := publishedDevice()
	dev.Child = &model.ChildDevice{IDs: []model.Identifier{{Value: "openccu-loom_0001abc-2"}}}
	if _, err := discovery.Render(publishedContext(), dev, []model.Entity{publishedEntity()},
		discovery.Origin{Name: "x"}); err == nil {
		t.Error("a bundle was rendered for a device with a child device")
	}
}
