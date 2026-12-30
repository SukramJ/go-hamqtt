// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors. Portions derived from Home Assistant Core, Copyright The Home Assistant Authors, Apache-2.0.
// core citations: 2026.12.3 (Home Assistant; TestCoreCitationsArePinned)

package discovery_test

import (
	"strings"
	"testing"

	hacatalog "sukramj.dev/go-ha-catalog"

	"sukramj.dev/go-hamqtt/discovery"
	"sukramj.dev/go-hamqtt/model"
	"sukramj.dev/go-hamqtt/topic"
)

// runButton is the shape of a CCU program's execute role: a button whose
// instruction runs the program rather than writing any of the parameters
// running it happens to touch.
type runButton struct {
	model.Basic
	methods []string
}

func (r *runButton) Methods() []string { return r.methods }

func newRunButton(methods ...string) *runButton {
	return &runButton{
		EntityKey:      "execute",
		EntityPlatform: hacatalog.PlatformButton,
		Description:    model.Description{Name: model.L("Execute")},
		methods:        methods,
	}
}

// TestOneMethodBecomesTheCommandTopic. Before methods could be declared, such
// an entity rendered with no command_topic at all, which button requires
// (components/mqtt/button.py:37): Home Assistant refuses such a config.
func TestOneMethodBecomesTheCommandTopic(t *testing.T) {
	t.Parallel()

	dev := testDevice()
	e := newRunButton("run")

	bundle, err := discovery.Render(testContext(), dev, []model.Entity{e}, discovery.Origin{Name: "x"})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	comp := bundle.Components["execute"]
	want := "daikin/" + dev.UID() + "/custom/execute/set/run"
	if comp.CommandTopic != want {
		t.Errorf("command_topic = %q, want %q", comp.CommandTopic, want)
	}
	if err := discovery.Validate(bundle); err != nil {
		t.Errorf("a button with a method still failed validation: %v", err)
	}
}

// TestSeveralMethodsAreLeftToTheEntity: Home Assistant names a key per action
// on the platforms that have them, so picking one here would silently make
// the rest unreachable. Those entities fill their own Fields.
func TestSeveralMethodsAreLeftToTheEntity(t *testing.T) {
	t.Parallel()

	dev := testDevice()
	e := newRunButton("run", "cancel")

	bundle, err := discovery.Render(testContext(), dev, []model.Entity{e}, discovery.Origin{Name: "x"})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if got := bundle.Components["execute"].CommandTopic; got != "" {
		t.Errorf("command_topic = %q, want none — the entity has to choose", got)
	}
}

// TestAWritableBindingStillWins: a method is the fallback for an entity that
// has no datapoint to write, never an override of one that has.
func TestAWritableBindingStillWins(t *testing.T) {
	t.Parallel()

	dev := testDevice()
	e := newRunButton("run")
	e.Binds = []model.Binding{{
		Role: model.RoleCommand,
		Slot: model.S(dev.UID(), "", model.BucketValues, "PRESS"),
		Mode: model.Write,
	}}

	bundle, err := discovery.Render(testContext(), dev, []model.Entity{e}, discovery.Origin{Name: "x"})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	want := "daikin/" + dev.UID() + "/values/PRESS/set"
	if got := bundle.Components["execute"].CommandTopic; got != want {
		t.Errorf("command_topic = %q, want the binding's %q", got, want)
	}
}

// "" from a layout means "no topic": a method below it has none either, and
// neither has one whose topic would be longer than MQTT can carry. A bare
// `/run` would be one topic shared by every device it happens to.
func TestMethodTopicHasNoTopicWhereTheLayoutHasNone(t *testing.T) {
	t.Parallel()

	ctx := discovery.StdContext{Layout: topic.Default{Root: "bridge"}}
	e := newRunButton("run")
	device := func(n int) *model.Device {
		return &model.Device{Identity: model.Identity{IDs: []model.Identifier{{Namespace: "serial", Value: strings.Repeat("d", n)}}}}
	}
	room := topic.MaxTopicLen - len(ctx.MethodTopic(device(1), e, "")) + 1

	if got := ctx.MethodTopic(device(room+1), e, "run"); got != "" {
		t.Errorf("without a base topic: %q, want none", got)
	}
	if got := ctx.MethodTopic(device(room), e, "run"); got != "" {
		t.Errorf("past the topic length: %d bytes, want none", len(got))
	}
	if got := ctx.MethodTopic(device(room-len("/run")), e, "run"); len(got) != topic.MaxTopicLen || !strings.HasSuffix(got, "/run") {
		t.Errorf("at the topic length: %d bytes, want %d", len(got), topic.MaxTopicLen)
	}
}
