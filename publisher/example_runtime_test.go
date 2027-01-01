// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors. Portions derived from Home Assistant Core, Copyright The Home Assistant Authors, Apache-2.0.

package publisher_test

import (
	"context"
	"log/slog"

	hacatalog "sukramj.dev/go-ha-catalog"
	mqtt "sukramj.dev/go-mqtt"

	"sukramj.dev/go-hamqtt/discovery"
	"sukramj.dev/go-hamqtt/model"
	"sukramj.dev/go-hamqtt/publisher"
	"sukramj.dev/go-hamqtt/publisher/gomqtt"
	"sukramj.dev/go-hamqtt/topic"
)

// Example_runtime is the README's runtime section, compiled.
//
// It has no `// Output:` comment on purpose: every call in it needs a broker,
// so `go test` builds it and does not run it. That is the point — the README
// snippet it mirrors is the one place a reader copies from verbatim, and a
// signature that has moved should break the build here rather than in the
// consumer that copied it.
//
// The shape is a consumer's composition root, and the order of its sections
// matters. Read the comments as the reasons, not the narration: each says
// what goes wrong when its step is left out.
func Example_runtime() {
	ctx := context.Background()

	// The layout is the consumer's topic schema, and it is named ONCE.
	// Everything downstream that has to agree about a topic — the discovery
	// context that writes `state_topic` into every config, the state plane
	// that publishes there, the availability plane, the bridge status topic
	// and the will — derives it from this value. Two layouts in one process,
	// or an operator-configured root read twice, is how an entity ends up
	// permanently `unknown` with a valid config and a valid value on the
	// broker and nothing on the wire naming the mismatch.
	layout := topic.Default{Root: "daikin"}

	dctx := discovery.StdContext{
		Layout:    layout,
		Namespace: "daikin", // a constant of the bridge, never a configurable
		Lang:      "en",
	}

	// ── transport ──────────────────────────────────────────────────────────
	//
	// The runtime never dials. The consumer owns the client, the reconnect
	// loop and the breaker, which is what lets it publish through the breaker
	// and subscribe around it: breaking the subscribe path would only delay
	// resubscription after a reconnect without preventing anything.
	conn := mqtt.TCPConfig{
		BrokerURL: "tcp://broker.local:1883",
		ClientID:  "go-daikin2mqtt",
	}
	config := publisher.Config{
		// The same string the layout wrote into every config's bridge-level
		// availability entry. Anything else and the will is inert: the broker
		// writes `offline` on a hard crash and every entity stays available
		// forever, showing the last value it ever saw.
		StatusTopic: layout.Bridge(),
	}

	// The will belongs to CONNECT, so it is returned as data rather than
	// applied. Handing it over as a value is what makes the two halves agree
	// by construction — same topic, same payloads as AnnounceOnline.
	//
	// It has to be known before the client is built, and the runtime that
	// publishes needs the client, so a first runtime that never publishes
	// answers the question. There is one client: a runtime over another one
	// than the lifecycle below connects would publish into nothing.
	will, err := publisher.New(gomqtt.Transport(mqtt.NewTCPClient(conn)), config).Will()
	if err != nil {
		slog.Error("no status topic", slog.String("err", err.Error()))
		return
	}
	conn.Will = &mqtt.Will{
		Topic:   will.Topic,
		Payload: will.Payload,
		QoS:     mqtt.QoS(will.QoS),
		Retain:  will.Retain,
	}
	client := mqtt.NewTCPClient(conn)
	breaker := mqtt.NewBreaker(client, mqtt.BreakerConfig{})

	run := publisher.New(gomqtt.Split(breaker, client), config)
	defer run.Close()

	// ── the three publishing planes ────────────────────────────────────────
	//
	// Separate types because they own different trees and must be able to
	// fail apart. The runtime writes under the discovery prefix, which is
	// Home Assistant's; the other two write in the consumer's own tree.
	state := publisher.StateFor(run, publisher.StateConfig{
		Encoding: dctx.Encoding(), // so the templates read the shape published
	})
	// Device availability is a second retained state plane: `online` and
	// `offline` on the topic the layout renders for the device slot — the
	// same layout again, because the availability topic is the one string
	// that has to be identical on both sides of a discovery config. Its own
	// publisher, so a state replay and an availability flip never share a
	// gate.
	avail := publisher.NewStatePublisher(gomqtt.Transport(client), publisher.StateConfig{})
	router := publisher.NewCommandRouter(gomqtt.Transport(client), publisher.CommandConfig{
		// Process-lifetime, NOT Start's ctx. Where Start is reachable from a
		// config reload, its context ends when the reload returns, and
		// handlers derived from it would have their downstream writes
		// cancelled at that moment.
		Lifecycle: ctx,
	})
	// One wildcard, not one filter per writable datapoint. Handlers run on a
	// router worker rather than the transport's read loop, because a command
	// is by definition a write to something outside this process and a
	// handler that answers by publishing would wait on an acknowledgement
	// only the goroutine it is occupying could deliver.
	if err := router.Handle(layout.Root+"/+/+/+/set",
		func(_ context.Context, cmd publisher.Command) {
			_ = cmd.Wildcards // the coordinate, rather than topic arithmetic
		}); err != nil {
		return
	}

	// ── one device ─────────────────────────────────────────────────────────
	dev := &model.Device{
		Identity: model.Identity{IDs: []model.Identifier{{Namespace: "serial", Value: "AC-1"}}},
		Name:     model.L("Living room AC"),
		Model:    "FTXM35",
	}
	power := &model.Basic{
		EntityKey:      "power",
		EntityPlatform: hacatalog.PlatformSensor,
		Description: model.Description{
			Name:        model.L("Power"),
			DeviceClass: model.DeviceClass(hacatalog.SensorDeviceClassPower),
			StateClass:  hacatalog.StateClassMeasurement,
			Unit:        "W",
		},
		Binds: []model.Binding{{
			Role: model.RoleState,
			Slot: model.S(dev.UID(), "", model.BucketValues, "power"),
			Mode: model.Read,
		}},
	}
	entities := []model.Entity{power}

	bundle, err := discovery.Render(dctx, dev, entities,
		discovery.Origin{Name: "go-daikin2mqtt", SW: "1.0.0"})
	if err != nil {
		return
	}
	// Not optional. Home Assistant refuses a malformed discovery config in
	// its own log only, so an invalid payload is indistinguishable from a
	// bridge that never spoke. Contain rather than Validate: Home Assistant
	// refuses most of these one component at a time, so withholding the
	// whole device on one would cost every entity for one entity's fault.
	contained := discovery.Contain(bundle, discovery.ContainOptions{})
	if !contained.Publishable() {
		return
	}
	bundle = contained.Bundle

	// ── connect ────────────────────────────────────────────────────────────
	//
	// Before the first publish. Start's ctx governs the whole reconnect loop,
	// not just the first connect. A bridge whose broker may come up after it
	// keeps trying here, with mqtt.ConnectWithRetry.
	lc := mqtt.NewLifecycle(mqtt.DefaultLifecycle(), client)
	if err := lc.Start(ctx); err != nil {
		return
	}

	// ── boot, in this order ────────────────────────────────────────────────
	//
	// Availability before discovery, so no entity is briefly claimed
	// available on stale data. Discovery before state, so the topics a value
	// lands on are already described. The sweep LAST — see below.
	if err := run.AnnounceOnline(ctx); err != nil {
		return
	}
	// The device level is what greys an entity out when its device goes
	// off-bus. The coordinate comes from DeviceSlot rather than the device
	// identity, because the slot inherits the scope and channel of what the
	// entity binds; rebuilding it by hand yields the device root and writes a
	// topic no config names.
	deviceAvailability := layout.Availability(publisher.DeviceSlot(dev, power))
	if _, err := avail.Publish(ctx, deviceAvailability, []byte("online")); err != nil {
		return
	}
	if _, err := run.PublishBundle(ctx, bundle); err != nil {
		return
	}
	b, _ := model.Bind(power, model.RoleState)
	if _, err := state.PublishValue(ctx, layout.State(b.Slot), 420, true); err != nil {
		return
	}

	if err := router.Start(ctx); err != nil {
		return
	}
	// Run every topic this process publishes past the router once, at boot,
	// and fail the boot. A broker fans a client's own publishes back to it,
	// so a topic this process writes that a command filter matches is the
	// process commanding itself on every report.
	readable, err := publisher.BundleStateTopics(bundle)
	if err != nil {
		return
	}
	if err := router.CheckDisjoint(append(readable, layout.Bridge())...); err != nil {
		slog.Error("a topic this process publishes is routed back into its own handlers",
			slog.String("err", err.Error()))
		return
	}

	// Replay every config when Home Assistant comes back, so that one the
	// broker lost is there again; the birth message is the one signal that
	// Home Assistant is ready.
	if err := run.WatchBirth(ctx); err != nil {
		return
	}

	// AFTER the boot snapshot, never before it. The sweep compares against
	// what this process has declared, so a pass that runs while a plane has
	// not published yet judges that plane's entire fleet to be orphans and
	// deletes it — once per boot, with nothing left to re-declare it.
	//
	// Owns is required and has no default: a discovery prefix is shared, and
	// a sweep that judged everything it saw would clear every entity of every
	// other integration on the broker.
	if _, err := run.Sweep(ctx, publisher.SweepRequest{
		Owns: func(t publisher.ConfigTopic) bool {
			return t.NodeID == bundle.NodeID
		},
	}); err != nil {
		return
	}

	// ── reconnect ──────────────────────────────────────────────────────────
	//
	// Registered after the boot, so it runs on every connect but the first.
	lc.OnConnect(func(ctx context.Context) {
		// The drop may have opened the breaker; "online" would be refused and
		// the will's "offline" would stay until the next reconnect.
		breaker.Reset()
		// All three planes, and they are not interchangeable. The discovery
		// plane publishes its documents again rather than replaying them: a
		// move to device documents that the drop cut off is only finished
		// that way, because a replay sends the document without clearing
		// the old configs. Its Republish stays, for a removal that failed
		// meanwhile. The state plane replays its cache; the availability plane's gate
		// has to be CLEARED first, because it still believes every device is
		// online and would otherwise suppress the republish — after which
		// every entity sits unavailable until the daemon restarts.
		if err := run.AnnounceOnline(ctx); err != nil {
			slog.Warn("announce", slog.String("err", err.Error()))
		}
		run.Reset()
		_, _ = run.PublishBundle(ctx, bundle) // every device
		_, _ = run.Republish(ctx)
		avail.Reset()
		_, _ = avail.Publish(ctx, deviceAvailability, []byte("online"))
		_, _ = state.Republish(ctx)
		_ = router.Resubscribe(ctx)
	})

	// ── removing a device ──────────────────────────────────────────────────
	//
	// The config first: it is what removes the entity. Clearing availability
	// first only makes the entity unavailable for the moment in between,
	// which an operator watching a restart reads as a fault. And all three
	// trees, because a retained `online` or a retained value outlives the
	// config, and a later config on its topic shows the old state at once.
	_ = run.Retract(ctx, bundle.Topic(run.Prefix()))
	_ = avail.Evict(ctx, deviceAvailability)
	//
	// The prefix is built from the same slot as the availability topic, so it
	// carries the scope where the consumer has one.
	slot := publisher.DeviceSlot(dev, power)
	_, _ = state.EvictPrefix(ctx, layout.State(model.Slot{Address: slot.Address, Scope: slot.Scope}))

	// Stop drains: no command is accepted after it is entered, but those
	// accepted before still run, for StopDrain at most, because abandoning a
	// queued write is how a consumer loses the last command of a session with
	// nothing to say so.
	_ = router.Stop(ctx)
}
