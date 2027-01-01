// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.
// core citations: 2026.12.3 (Home Assistant; TestCoreCitationsArePinned)

package publisher

import (
	"bytes"
	"context"
	"encoding"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"sukramj.dev/go-hamqtt/discovery"
	"sukramj.dev/go-hamqtt/model"
)

// Envelope is the state payload [discovery.EnvelopeEncoding] points Home
// Assistant at, and the only shape [discovery.ValueTemplate] and
// [discovery.AvailabilityTemplate] can read.
//
// Those two templates already ship in this module; nothing here produced the
// payload they parse, and every consumer would write the two-key struct
// again. It is two keys because that is what the templates address —
// `value_json.value` and `value_json.available` — and a third would be read
// by nothing.
//
// Deliberately without a timestamp. openccu-loom's per-datapoint envelope
// carried `modified_at` and `refreshed_at`, and the second changes on every
// emission; a publisher that writes every value it receives can afford that.
// Here it would make every payload unique and turn [StatePublisher]'s dedup
// gate into a no-op: a sensor re-reporting 21.5 °C every ten seconds
// would write to the broker every ten seconds forever. A consumer that needs
// the timestamp on the wire should marshal its own struct and hand the bytes
// to [StatePublisher.Publish], having chosen to opt out of dedup by doing
// so.
type Envelope struct {
	// Value is the datapoint's value. Present even when nil: the
	// [discovery.ValueTemplate] guard reads `value_json.value is not none`,
	// so a null here renders as the empty state rather than the text
	// `None`, which is how an observed-but-unset datapoint is expressed.
	Value any `json:"value"`
	// Available reports whether this datapoint itself is reachable. It is
	// what [model.LevelSelf] availability resolves against, and the reason
	// the envelope exists rather than a bare value: the alternative is a
	// second topic per datapoint.
	Available bool `json:"available"`
}

// JSON renders the envelope. A method rather than leaving every call site to
// reach for [encoding/json], because the bytes are compared against the dedup
// cache and two call sites marshalling the same value differently would each
// think the other's payload was a change.
//
// A non-finite float (NaN, ±Inf — a Modbus float register reading
// 0x7FC00000, say) is "no value": it renders as `null`, the empty state,
// rather than failing the marshal and leaving the previous value retained.
// The raw encoding renders it as `None` ([RenderRawValue]) and the status
// object refuses it ([ErrNonFiniteValue]): one rule, three spellings. Inside
// a composite value the same rule holds where the slot can be `null` (an
// element of a map or slice of interfaces, as a `payload.For` harvest is);
// one in a typed slot refuses the marshal with [ErrNonFiniteValue].
func (e Envelope) JSON() ([]byte, error) {
	if nonFinite(e.Value) {
		e.Value = nil
	}
	b, err := json.Marshal(&e)
	var unsupported *json.UnsupportedValueError
	if errors.As(err, &unsupported) {
		// Only after a failed marshal: a finite value pays nothing.
		if e.Value, err = noValueInside(e.Value); err == nil {
			b, err = json.Marshal(&e)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("publisher: marshal state envelope: %w", err)
	}
	return b, nil
}

// payloadNone is Home Assistant's "no value" payload on a raw state topic.
const payloadNone = "None"

// nonFinite reports a float NaN or infinity — of any float kind, named
// types (`type Celsius float64`) and pointers to them included.
func nonFinite(v any) bool {
	rv := reflect.ValueOf(v)
	for rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return false
		}
		rv = rv.Elem()
	}
	if k := rv.Kind(); k != reflect.Float32 && k != reflect.Float64 {
		return false
	}
	f := rv.Float()
	return math.IsNaN(f) || math.IsInf(f, 0)
}

// DefaultLatencyWindow is how many recent acknowledged state publishes
// [StatePublisher.Latency] summarises.
//
// The window bounds memory on a bridge that publishes continuously and keeps
// the summary describing the recent past: a median over the whole uptime of a
// daemon running for weeks takes days to react to a broker that went slow an
// hour ago.
const DefaultLatencyWindow = 128

var (
	// ErrEmptyStatePayload is returned when a retained state publish is
	// handed no bytes.
	//
	// An empty retained payload is MQTT's retraction, not a state: it deletes
	// the value instead of writing one, and the entity goes absent. A raw
	// value renderer that maps a nil value to zero bytes reaches that outcome
	// by accident, so arriving there has to be explicit.
	// [StatePublisher.Evict] is the way to say it on purpose.
	ErrEmptyStatePayload = errors.New("publisher: empty state payload is a retraction, use Evict")

	// ErrNoComponentStateTopic is returned when a rendered component
	// declares no `state_topic`, so there is no topic a plain state publish
	// could go to.
	//
	// Ten of the catalog's 32 platforms are in that position — climate,
	// water_heater, lawn_mower, camera, tag, button, device_automation,
	// image, notify and scene — because Home Assistant names a topic per role
	// there (`current_temperature_topic`, `temperature_state_topic`, …), or
	// names the key differently (`topic`, `image_topic`), or the platform is
	// write-only. [topic.Layout.State] happily returns a topic for all 32,
	// which is the trap: a climate entity published there writes into a topic
	// no config references, the card shows nothing, the entity stays
	// "unknown" forever and the publish succeeded, so nothing logs anything.
	// Such an entity publishes to the topics in its platform's Fields struct
	// — see [discovery.ClimateFields] — which are the only strings its own
	// config named.
	ErrNoComponentStateTopic = errors.New("publisher: component declares no state_topic")

	// ErrRawNilValue is returned when a nil value is published under
	// [discovery.RawEncoding], for the same reason: the bare rendering of
	// nil is zero bytes, which retracts. Under [discovery.EnvelopeEncoding]
	// a nil value is normal and renders as `{"value":null,…}`.
	ErrRawNilValue = errors.New("publisher: nil value has no raw rendering, use Evict or the envelope encoding")
)

// StateConfig parameterises a [StatePublisher]. The zero value is usable and
// gives QoS 1 retained state in the envelope encoding, which is what a
// consumer with no opinion wants. Under [discovery.StatusObjectEncoding]
// the state default is QoS 0 instead, as that convention specifies.
type StateConfig struct {
	// QoS applies to every retained state publish and to eviction.
	// [QoSUnset] — the zero value — is QoS 1 (QoS 0 under
	// [discovery.StatusObjectEncoding]), matching [Config.QoS]: at
	// most once loses a value, and the broker then retains the previous one
	// until the datapoint next changes, which on a sensor that reports on
	// change alone is forever.
	//
	// QoS 0 would also leave [StatePublisher.Latency] without a reading, since
	// only an acknowledged publish can be timed.
	//
	// A default, though, and not a floor. [QoSAtMostOnce] states QoS 0 and is
	// honoured, for the consumer whose installed base publishes its state
	// plane at QoS 0. See [QoS].
	QoS QoS

	// PulseQoS applies to [StatePublisher.Pulse]. [QoSUnset] — the zero value
	// — is QoS 0: a keypress that arrives late is worse than one that does
	// not arrive, and the acknowledgement round trip is on the event path.
	//
	// A separate knob rather than reusing QoS because the two answer different
	// questions.
	//
	// The default is [QoSAtMostOnce] under every encoding, so here [QoSUnset]
	// and [QoSAtMostOnce] resolve to the same wire byte.
	//
	// That equality is exactly why stating it anyway is worth the line. A
	// plane that states [StateConfig.QoS] and leaves this one alone
	// publishes its pulses at QoS 0 whatever the operator configured, and
	// the two only differ when the operator did not choose 0 — so a
	// single-configuration test never sees it. Leaving them unequal is a
	// warning at construction, `publisher.state.pulse_qos_unstated`, and
	// [QoSFromWire] is how an operator's byte reaches either field without
	// a deliberate 0 becoming an accidental 1.
	PulseQoS QoS

	// Encoding selects the payload shape [StatePublisher.PublishValue]
	// renders. The zero value is [discovery.EnvelopeEncoding], the same
	// default [discovery.Context] carries, so a consumer that never sets
	// either cannot end up with templates reading a shape it does not
	// publish.
	Encoding discovery.Encoding

	// CommandFilters are the topic filters the consumer subscribes for
	// commands. When non-empty, every publish is checked against them and a
	// match is refused with [ErrStateCommandCollision] rather than echoed
	// back into the process's own command handler.
	//
	// Opt-in because the runtime cannot discover them — the consumer owns
	// its subscriptions — and off by default because an empty list must not
	// silently mean "nothing collides".
	CommandFilters []string

	// LatencyWindow is how many recent samples [StatePublisher.Latency]
	// keeps. Zero means [DefaultLatencyWindow]; negative disables the
	// measurement entirely for a consumer that does not read it.
	LatencyWindow int

	// Logger receives the publisher's own diagnostics. Nil means
	// [slog.Default].
	Logger *slog.Logger

	// ExtensionKey names the one project-extension key a status object
	// carries under [discovery.StatusObjectEncoding], such as `"hm"`. Spec
	// §5.2 asks for one key per adapter so a consumer can tell project fields
	// from future spec fields. Empty means status objects carry no extension;
	// `val`, `ts` and `lc` are refused at construction, because the spec
	// forbids redefining them.
	ExtensionKey string

	// Clock supplies the observation time of a status object whose caller
	// gave none. Nil means [time.Now]; tests inject a fixed one.
	Clock func() time.Time
}

// cachedWrite is one payload a broker accepted, and whether the dedup gate is
// still entitled to act on it.
//
// The two halves are separate because the reconnect case needs exactly one
// of them dropped. A broker that came back without a persistent retained
// store holds nothing, so the gate must stop suppressing — but the payload
// is still the one thing that says what the topic should carry, and the
// topic's presence in the map is what puts it on a republish worklist, in a
// topic listing and inside a sweep's ownership set. Clearing the whole map
// to open the gate would make a Reset followed by a Republish — the two
// calls a reader pairs on a reconnect — send nothing at all.
type cachedWrite struct {
	// payload is the exact bytes of the write the entry describes, for the
	// byte comparison and for a republish. A config's entry holds what the
	// broker accepted; a state's holds what the caller offered last, ungated
	// while no acknowledgement has come for it.
	payload []byte
	// stamp is that write's, so an older write that returns late does not
	// replace what a newer one left. Only the state publisher sets it.
	stamp uint64
	// gated says the comparison may suppress a repeat. A Reset clears it
	// and keeps the payload, so the next write of the same value goes out
	// once and the entry is gated again afterwards.
	gated bool
}

// StatePublisher writes entity state, as distinct from the retained discovery
// configs [Runtime] owns.
//
// The two are separate types because they have opposite economics. A config
// is written once per boot and must survive on the broker; a state topic is
// written at device speed, and that rate is what makes a slow broker
// visible. Folding state into [Runtime.Publish] would put the fleet's
// discovery bookkeeping — the claim map the orphan sweep reads — on the hot
// path of every temperature reading.
//
// What it adds over a bare [Transport.Publish] is the four things every
// consumer would write again: the dedup gate, the index that lets a removed
// device's retained values be cleared without its datapoint list still
// existing, the distinction between a retained state and a pulse, and the
// acknowledgement-latency summary.
//
// # Concurrency
//
// Two locks, and the order between them is fixed:
//
//	mu  →  latMu
//
// mu guards the published index; latMu guards the latency window. Neither is
// ever held across a [Transport] call — a publish blocks on a broker
// acknowledgement, and holding the index lock across it would stall every
// other datapoint behind one slow PUBACK.
//
// One further contract, and it is the caller's: a given topic must be
// published by one goroutine at a time. Two concurrent publishes of different
// payloads to one retained topic already leave the broker's retained value
// undefined, and the dedup cache cannot be more definite than the wire — it
// may end up holding the payload the broker did not keep, and then skip that
// payload the next time it is offered.
//
// Note also that a [Transport] delivers inbound messages synchronously inline
// in its read loop. A handler that publishes state waits on an
// acknowledgement only that same goroutine can deliver, and deadlocks; hand
// the publish to a worker, the way [Runtime.WatchBirth] does.
type StatePublisher struct {
	tr  Transport
	cfg StateConfig
	log *slog.Logger
	// qos and pulseQoS are [StateConfig.QoS] and [StateConfig.PulseQoS]
	// resolved once, at construction, to the wire bytes a [Transport]
	// takes — so an unrecognised level is a panic at the composition root
	// rather than a publish at a level nobody chose.
	qos      byte
	pulseQoS byte

	mu sync.Mutex
	// published maps a retained state topic to the bytes the caller offered
	// last, gated once the broker accepted them. It is both halves of the job: the dedup comparison, and the
	// index [StatePublisher.EvictPrefix] walks to clear a removed device
	// whose datapoints no longer exist anywhere to be enumerated from.
	published map[string]cachedWrite
	// status is the value memory of the topics written as status objects:
	// what the dedup gate compares and where `lc` comes from. Guarded by mu
	// and kept in step with published. See [StatePublisher.PublishStatus].
	status map[string]statusMemo
	// writes stamps each topic with the clock value of the last write that
	// started on it — a publish, an eviction, a reset or a replay's send,
	// stamped before the transport call. A writer that records its result
	// closes the dedup gate only while its own stamp is still the latest:
	// otherwise another write ran beside it, the two may have reached the
	// broker in either order, and the cache cannot prove what the broker
	// holds, so the entry stays ungated and the next publish of the current
	// value goes out. clock only grows, so a stamp removed and taken again
	// never repeats an old value. An eviction keeps its stamp (a replay must
	// tell it from a Forget), so the map holds one counter per topic the
	// caller ever wrote, as the runtime's claimed set does.
	writes map[string]uint64
	clock  uint64
	// reEvicting marks a topic whose replay re-eviction is in flight; the
	// channel is closed once it has settled. A publish of the topic waits for
	// it, so the empty retained message and a value published beside it reach
	// the broker in that order, as [Runtime]'s retracting mark orders the
	// sweep's retraction.
	reEvicting map[string]chan struct{}
	// owed holds the topics whose eviction failed: [StatePublisher.Republish]
	// clears them instead of sending the value of something that is gone. A
	// publish or a Forget of the topic takes it out.
	owed map[string]bool
	// reEvictWait is a test seam: called, when set, just before a publish
	// waits for a re-eviction's mark (as [Runtime]'s retractWait).
	reEvictWait func(topic string)
	// epoch counts resets: a write in flight across a [StatePublisher.Reset]
	// may have gone to the connection the reset is about, so it settles
	// ungated, as the runtime's memo writes do.
	epoch uint64
	// gen is the [Generational] transport's connection generation last seen;
	// genSeen says gen holds one.
	gen     uint64
	genSeen bool

	latMu   sync.Mutex
	samples []time.Duration
	total   uint64
}

// NewStatePublisher builds a state publisher over tr. A nil transport is a
// programming error and panics here rather than on the first publish, where
// the stack no longer names the composition root that got it wrong.
func NewStatePublisher(tr Transport, cfg StateConfig) *StatePublisher {
	return newStatePublisher(tr, cfg, false)
}

// newStatePublisher is [NewStatePublisher]; inherited says that cfg.QoS was
// not stated by the caller but copied from a [Runtime] by [StateFor], which
// the pulse-QoS warning names rather than telling the caller it stated a
// field it left alone.
func newStatePublisher(tr Transport, cfg StateConfig, inherited bool) *StatePublisher {
	if tr == nil {
		panic("publisher: nil transport")
	}
	if cfg.LatencyWindow == 0 {
		cfg.LatencyWindow = DefaultLatencyWindow
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	switch cfg.ExtensionKey {
	case "val", "ts", "lc":
		panic("publisher: StateConfig.ExtensionKey " + cfg.ExtensionKey +
			" redefines a status object field; spec §5.2 forbids it")
	}
	if cfg.Clock == nil {
		cfg.Clock = time.Now
	}
	// Status items are QoS 0 by the convention (mqtt-smarthome 2.0 §4); every other
	// encoding keeps the package default of QoS 1.
	stateDefault := QoSAtLeastOnce
	if cfg.Encoding == discovery.StatusObjectEncoding {
		stateDefault = QoSAtMostOnce
	}
	if cfg.QoS != QoSUnset && cfg.PulseQoS == QoSUnset {
		// Said out loud rather than refused, because a consumer that
		// publishes no pulses at all is entitled to leave the field alone and
		// a refusal would break it. It is worth a line at boot all the same:
		// PulseQoS is the only field of the two whose default is QoS 0 under
		// every encoding (the status-object state default is QoS 0 as well),
		// so a plane that stated its state QoS and forgot this one publishes
		// its pulses at a level nobody chose — and only when the two differ,
		// which is why a single-configuration test never sees it. A consumer
		// that publishes a whole non-retained fleet through
		// [StatePublisher.Pulse] shows it at a configured QoS 1 only.
		effect := "StateConfig.QoS is stated and StateConfig.PulseQoS is not, so pulses publish at QoS 0; " +
			"state it with QoSAtMostOnce to say so deliberately"
		if inherited {
			effect = "StateConfig.QoS is inherited from the Runtime's Config.QoS and StateConfig.PulseQoS " +
				"is not stated, so pulses publish at QoS 0; state it with QoSAtMostOnce to say so deliberately"
		}
		logger.Warn("publisher.state.pulse_qos_unstated",
			slog.String("state_qos", cfg.QoS.String()),
			slog.String("pulse_qos", QoSAtMostOnce.String()),
			slog.String("effect", effect))
	}
	return &StatePublisher{
		tr:        tr,
		cfg:       cfg,
		qos:       resolveQoS("publisher.StateConfig.QoS", cfg.QoS, stateDefault),
		pulseQoS:  resolveQoS("publisher.StateConfig.PulseQoS", cfg.PulseQoS, QoSAtMostOnce),
		log:       logger,
		published: map[string]cachedWrite{},
		status:    map[string]statusMemo{},
		writes:    map[string]uint64{},

		reEvicting: map[string]chan struct{}{},
		owed:       map[string]bool{},
	}
}

// StateFor builds a state publisher sharing r's transport, QoS and logger.
// Over a [Generational] transport it resets itself on a reconnect, as r
// does.
//
// The composition root that already has a [Runtime] has also already decided
// which client, which QoS and which logger this process publishes with, and
// a second set of answers is how the discovery plane and the state plane end
// up on different brokers. Whatever cfg sets explicitly still wins; the zero
// fields inherit.
//
// QoS is the one exception, and only under
// [discovery.StatusObjectEncoding]: the convention publishes status at QoS 0
// while a retained discovery config wants QoS 1, so a status-object plane
// does not inherit the runtime's level and states its own if it wants one.
//
// An inherited QoS beside an unstated [StateConfig.PulseQoS] warns as a
// stated one does (`publisher.state.pulse_qos_unstated`), since the pulses
// still publish at QoS 0 while the state does not; the warning says the
// level came from the runtime.
func StateFor(r *Runtime, cfg StateConfig) *StatePublisher {
	if r == nil {
		panic("publisher: nil runtime")
	}
	inherited := false
	if cfg.Encoding != discovery.StatusObjectEncoding {
		inherited = cfg.QoS == QoSUnset && r.cfg.QoS != QoSUnset
		cfg.QoS = cfg.QoS.Or(r.cfg.QoS)
	}
	if cfg.Logger == nil {
		cfg.Logger = r.log
	}
	return newStatePublisher(r.tr, cfg, inherited)
}

// Publish writes one retained state payload and reports whether it reached
// the broker.
//
// Retained, because that is what makes an entity show a value to a Home
// Assistant that subscribes after the fact — on its own restart, on a reload,
// on first pairing. A non-retained state leaves the entity blank until the
// device next reports, which on a door sensor is whenever somebody next opens
// the door. Use [StatePublisher.Pulse] for the topics that genuinely must not
// be replayed.
//
// The dedup gate is the difference from a bare transport call. A device that
// re-reports an unchanged value — a polled datapoint does, on every poll —
// costs one broker write and one Home Assistant state evaluation per
// emission, forever. Comparing the bytes turns that into nothing, and the
// false return value is what lets a consumer count the difference.
//
// What the gate must not swallow is the case where the broker has forgotten.
// A broker restarted without persistence drops every retained state while
// this process stays connected or reconnects underneath; the cache would then
// answer "already published" for values the broker no longer holds, and every
// entity would sit blank until each device happened to change. That is what
// [StatePublisher.Republish] is for, and why it does not consult the gate.
//
// An empty payload is refused with [ErrEmptyStatePayload] rather than quietly
// retracting.
//
// The topic is the caller's, and there is one wrong way to produce it that is
// worth naming here because it looks right: `layout.State(slot)`. The
// renderer projects `state_topic` into a config only on the 22 platforms that
// accept the key, while a [topic.Layout] returns a topic for all 32 — so on
// climate, water_heater, lawn_mower, camera, tag, button, device_automation,
// image, notify and scene the derived topic is one no config references, and
// the entity stays "unknown" with nothing logged anywhere.
// [StatePublisher.PublishComponent] and [ComponentStateTopic] are the routes
// that cannot disagree with the config.
func (p *StatePublisher) Publish(ctx context.Context, topic string, payload []byte) (bool, error) {
	if topic == "" {
		return false, errors.New("publisher: empty state topic")
	}
	if len(payload) == 0 {
		return false, ErrEmptyStatePayload
	}
	if err := p.guard(topic); err != nil {
		return false, err
	}
	p.checkGeneration()

	p.mu.Lock()
	if err := p.awaitReEvictLocked(ctx, topic); err != nil {
		p.mu.Unlock()
		return false, fmt.Errorf("publisher: publish state %s: %w", topic, err)
	}
	delete(p.owed, topic) // wanted again
	previous := p.published[topic]
	if previous.gated && bytes.Equal(previous.payload, payload) {
		p.mu.Unlock()
		return false, nil
	}
	stamp, epoch := p.stampLocked(topic), p.epoch
	p.mu.Unlock()

	// Bytes written past the status-object path describe nothing the value
	// memory could compare against, hence no memo.
	if err := p.send(ctx, topic, payload, p.qos, true); err != nil {
		p.settleFailed(topic, bytes.Clone(payload), stamp, nil)
		return false, fmt.Errorf("publisher: publish state %s: %w", topic, err)
	}
	p.settleSent(topic, bytes.Clone(payload), stamp, epoch, nil)
	return true, nil
}

// settleSent records a write the broker accepted. The gate closes only when
// no other write started since. One that did and has settled already keeps
// its bytes, which are the newer ones; the order the two reached the broker
// in is unknown, so its gate opens.
func (p *StatePublisher) settleSent(topic string, payload []byte, stamp, epoch uint64, memo *statusMemo) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if e, ok := p.published[topic]; ok && e.stamp > stamp {
		e.gated = false
		p.published[topic] = e
		return
	}
	p.recordLocked(topic, cachedWrite{
		payload: payload, stamp: stamp, gated: p.writes[topic] == stamp && p.epoch == epoch,
	}, memo)
}

// settleFailed records a write that ended with an error, ungated: the next
// publish goes out whatever it carries, and a [StatePublisher.Republish]
// sends the value offered during an outage and not the one from before it,
// which the broker may even hold already when only the acknowledgement was
// lost. Gating it instead would suppress the next identical value as already
// published.
//
// A write, an eviction or a Forget that started since decides about the
// topic; then only the gate opens.
func (p *StatePublisher) settleFailed(topic string, payload []byte, stamp uint64, memo *statusMemo) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.writes[topic] != stamp {
		if e, ok := p.published[topic]; ok {
			e.gated = false
			p.published[topic] = e
		}
		return
	}
	p.recordLocked(topic, cachedWrite{payload: payload, stamp: stamp}, memo)
}

// recordLocked stores an entry and its value memory together. p.mu is held.
func (p *StatePublisher) recordLocked(topic string, e cachedWrite, memo *statusMemo) {
	p.published[topic] = e
	if memo != nil {
		p.status[topic] = *memo
	} else {
		delete(p.status, topic)
	}
}

// ComponentStateTopic is the topic a rendered discovery component actually
// told Home Assistant to read, and the only string provably equal to it.
//
// It exists because the obvious derivation is wrong on a third of the
// catalog. [topic.Layout.State] returns a topic for every platform, but the
// renderer projects `state_topic` only where the platform accepts the key —
// 22 of 32 — so on the other ten the config carries no such key while the
// layout still hands out a plausible-looking topic. Publishing there is
// silent in every direction: the broker accepts it, no config references it,
// and the entity stays "unknown" for the life of the fleet. Reading the field
// off the component that was published is the route that cannot disagree with
// the config, because it is the same value.
//
// A component with no `state_topic` reports [ErrNoComponentStateTopic] rather
// than an empty string, so a consumer that wired a plain state publish to a
// climate entity finds out at the first publish instead of never.
func ComponentStateTopic(comp discovery.Component) (string, error) {
	if comp.StateTopic == "" {
		return "", fmt.Errorf("%w: platform %q", ErrNoComponentStateTopic, comp.Platform)
	}
	return comp.StateTopic, nil
}

// StateTopicFor is the entity-shaped form of [ComponentStateTopic], for a
// consumer that has the device and the entity at hand rather than the
// rendered component.
//
// It renders the component with the same [discovery.Context] the config was
// rendered from and reads the topic off it, so the answer is equal to the
// config's by construction rather than by a second derivation that has to be
// kept in step. This is the call to reach for when a consumer is tempted to
// write `layout.State(slot)` on the publishing side: that expression is the
// defect, not a shortcut.
//
// The rendering is cheap — no broker, no allocation beyond the component —
// but it is not free, so a consumer publishing at device speed should
// resolve the topic once per entity and keep it, exactly as it keeps the
// config it published.
func StateTopicFor(ctx discovery.Context, dev *model.Device, e model.Entity) (string, error) {
	comp, err := discovery.RenderComponent(ctx, dev, e, discovery.Origin{})
	if err != nil {
		return "", fmt.Errorf("publisher: resolve state topic: %w", err)
	}
	return ComponentStateTopic(comp)
}

// PublishComponent writes one retained state payload to the topic comp's own
// config declared, and is the call a consumer should reach for instead of
// deriving the topic from a [topic.Layout].
//
// [StatePublisher.Publish] takes a caller-supplied topic, which is what the
// state plane needs — a consumer's own batching, a topic it renders itself —
// but it left the module with no slot- or entity-shaped state call at all.
// The gap was filled by consumers with `layout.State(slot)`, which is right
// on 22 platforms and silently wrong on ten. See [ComponentStateTopic].
func (p *StatePublisher) PublishComponent(
	ctx context.Context,
	comp discovery.Component,
	payload []byte,
) (bool, error) {
	t, err := ComponentStateTopic(comp)
	if err != nil {
		return false, err
	}
	return p.Publish(ctx, t, payload)
}

// PublishComponentValue renders value in the configured
// [StateConfig.Encoding] and publishes it to the topic comp declared.
//
// The pairing of [StatePublisher.PublishValue] and
// [StatePublisher.PublishComponent]: one call that cannot get either half
// wrong, which is the shape a consumer holding a rendered component wants for
// every ordinary sensor.
func (p *StatePublisher) PublishComponentValue(
	ctx context.Context,
	comp discovery.Component,
	value any,
	available bool,
) (bool, error) {
	t, err := ComponentStateTopic(comp)
	if err != nil {
		return false, err
	}
	return p.PublishValue(ctx, t, value, available)
}

// PublishValue renders value in the configured [StateConfig.Encoding] and
// publishes it retained.
//
// The rendering belongs here rather than at the call site because the
// encoding is a property of the discovery config already on the broker: an
// entity rendered with [discovery.EnvelopeEncoding] carries
// [discovery.ValueTemplate], and a bare value published to its state topic
// renders empty there: the value is lost. Taking the encoding from one
// [StateConfig] is what keeps the two ends agreeing.
//
// available fills [Envelope.Available] and is ignored under
// [discovery.RawEncoding], which has no room for it — that is the cost of the
// bare shape, and the reason the envelope is the default.
//
// Under [discovery.StatusObjectEncoding] it is [StatePublisher.PublishStatus]
// with the value observed now, and available is ignored there too: a
// project that carries per-item availability puts it in its extension.
func (p *StatePublisher) PublishValue(ctx context.Context, topic string, value any, available bool) (bool, error) {
	if p.cfg.Encoding == discovery.StatusObjectEncoding {
		return p.PublishStatus(ctx, topic, Observation{Value: value})
	}
	payload, err := p.render(value, available)
	if err != nil {
		return false, err
	}
	return p.Publish(ctx, topic, payload)
}

// Pulse writes one non-retained state payload.
//
// A pulse is an occurrence, not a state: a broker replays a retained one to
// every new subscription, where a subscriber that acts on each delivery
// takes it for a new event. Home Assistant's event platform drops such a
// replay (components/mqtt/event.py:118-125 at 2026.12.3); other subscribers
// need not.
//
// No dedup and no memory. Two identical keypresses are two events, not one,
// so the gate that is right for a state would drop the second; and a pulse
// leaves nothing retained on the broker, so there is nothing for
// [StatePublisher.Evict] to clear and nothing for
// [StatePublisher.Republish] to replay.
func (p *StatePublisher) Pulse(ctx context.Context, topic string, payload []byte) error {
	if topic == "" {
		return errors.New("publisher: empty state topic")
	}
	if err := p.guard(topic); err != nil {
		return err
	}
	if err := p.send(ctx, topic, payload, p.pulseQoS, false); err != nil {
		return fmt.Errorf("publisher: pulse %s: %w", topic, err)
	}
	return nil
}

// Evict clears retained state topics and forgets them.
//
// An empty payload with retain set is MQTT's mechanism for deleting a
// retained message. It is what a datapoint that has gone away needs: without
// it the broker keeps replaying the last value the device ever reported, and
// an entity that no longer exists anywhere keeps showing 21.5 °C to everyone
// who subscribes.
//
// A topic this process never published is cleared anyway. On the boot after
// an upgrade that renamed a topic, the retained values on the broker are the
// previous build's and this process knows none of them — skipping them
// because they are unfamiliar is how they become permanent.
//
// What it will not reach is a topic inside the consumer's own command
// subscriptions: those are refused with [ErrStateCommandCollision], for the
// same reason [StatePublisher.Publish] refuses them and with no exemption for
// being unfamiliar. An eviction is a write like any other, and an empty
// retained payload on a command topic is a command — an empty one, echoed
// straight back into this process's own handler, which is the least
// diagnosable shape the collision has. The guard is about what this process
// subscribes to, not about what it has published, so reaching an unpublished
// topic and reaching a subscribed one are independent questions with
// independent answers.
//
// Best-effort across the list: one topic a broker refuses must not leave the
// rest of a removed device's datapoints standing. Every failure is joined so
// the caller sees the whole picture, and a cancelled context stops the walk
// rather than turning every remaining topic into its own error.
//
// An eviction that fails, or is not reached because ctx has ended, is made
// up by the next [StatePublisher.Republish], unless the topic is published or
// forgotten before.
//
// Evict has no gate: every call sends a message, also for a topic it has just
// cleared, because the broker may hold what an earlier process left there. A
// consumer that evicts an item for having no value does so once, not on
// every poll. And it keeps a few bytes per topic, which only
// [StatePublisher.Forget] releases: a consumer whose topics come and go under
// fresh names calls it after an eviction that succeeded.
func (p *StatePublisher) Evict(ctx context.Context, topics ...string) error {
	var errs []error
	for i, t := range topics {
		if t == "" {
			continue
		}
		if err := ctx.Err(); err != nil {
			errs = append(errs, err)
			p.owe(topics[i:])
			break
		}
		if err := p.guard(t); err != nil {
			errs = append(errs, err)
			continue
		}
		if err := p.evict(ctx, t); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// evict clears one topic the guard has let through.
func (p *StatePublisher) evict(ctx context.Context, t string) error {
	p.mu.Lock()
	stamp := p.stampLocked(t)
	p.mu.Unlock()
	err := p.tr.Publish(ctx, t, nil, p.qos, true)
	p.mu.Lock()
	defer p.mu.Unlock()
	if err != nil {
		if e, ok := p.published[t]; ok {
			e.gated = false
			p.published[t] = e
		}
		if p.writes[t] == stamp {
			p.owed[t] = true
		}
		return fmt.Errorf("publisher: evict %s: %w", t, err)
	}
	delete(p.published, t)
	delete(p.status, t)
	delete(p.owed, t)
	return nil
}

// owe records the evictions an ended context kept from being sent.
func (p *StatePublisher) owe(topics []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, t := range topics {
		if t != "" {
			p.stampLocked(t)
			p.owed[t] = true
		}
	}
}

// EvictPrefix clears every remembered state topic under prefix and reports
// how many went out.
//
// This is why the index exists. A device removed from its controller takes
// its channel and parameter list with it, so at the moment its retained
// state has to be cleared there is nothing left to enumerate the topics
// from.
//
// Matching is on segment boundaries: prefix matches a topic equal to it, or
// one continuing after a `/`. Looking for the address anywhere in the topic
// instead would also match a topic of another device that carries the same
// characters between slashes at some depth.
//
// The comparison is case-insensitive. MQTT topics are case-sensitive, so a
// literal comparison is defensible in isolation — but the prefix a consumer
// passes is a device address it read from a controller, and an
// address may arrive in whichever case its source happened to use. A
// mis-cased call would return (0, nil), which is indistinguishable from
// "nothing to clear", and a removed device's whole retained state would stay
// standing with no error anywhere. Over-matching is bounded by the segment
// boundary and by the index: only topics this process itself published can
// be reached at all.
//
// Guarded like [StatePublisher.Evict]: a matched topic that falls inside the
// consumer's own command subscriptions is reported as
// [ErrStateCommandCollision] and left standing. The index cannot normally
// hold one — [StatePublisher.Publish] refused it — but a consumer that
// widened [StateConfig.CommandFilters] after the fact would otherwise have
// the eviction walk echo empty commands to itself.
//
// Best-effort like [StatePublisher.Evict]: a topic the broker refuses stays
// in the index, so a later call retries it rather than declaring it gone, and
// the next [StatePublisher.Republish] does.
func (p *StatePublisher) EvictPrefix(ctx context.Context, prefix string) (int, error) {
	if prefix == "" {
		return 0, errors.New("publisher: empty state topic prefix")
	}
	bounded := strings.TrimSuffix(prefix, "/") + "/"

	p.mu.Lock()
	matched := make([]string, 0, len(p.published))
	for t := range p.published {
		if strings.EqualFold(t, prefix) || hasFoldedPrefix(t, bounded) {
			matched = append(matched, t)
		}
	}
	p.mu.Unlock()
	sort.Strings(matched)

	var errs []error
	cleared := 0
	for i, t := range matched {
		if err := ctx.Err(); err != nil {
			errs = append(errs, err)
			p.owe(matched[i:])
			break
		}
		if err := p.guard(t); err != nil {
			errs = append(errs, err)
			continue
		}
		if err := p.evict(ctx, t); err != nil {
			errs = append(errs, err)
			continue
		}
		cleared++
	}
	return cleared, errors.Join(errs...)
}

// hasFoldedPrefix reports whether t starts with prefix, ignoring ASCII case.
//
// A folded [strings.HasPrefix]: comparing only the leading len(prefix) bytes
// rather than lower-casing both whole strings, so an index of a few thousand
// topics costs no allocation per candidate on a path a device removal walks
// synchronously. [strings.EqualFold] folds Unicode too, which is more than
// needed and never less.
func hasFoldedPrefix(t, prefix string) bool {
	return len(t) >= len(prefix) && strings.EqualFold(t[:len(prefix)], prefix)
}

// Republish re-sends every remembered state value and reports how many went
// out.
//
// It bypasses the dedup gate by construction — it publishes the cached bytes
// directly — because the whole point is to write values the gate believes the
// broker already holds. The case is a broker restarted without persistence:
// every retained state is gone, this process reconnects, and nothing it
// publishes afterwards differs from what it last sent, so the entities stay
// blank until each device next changes. On a temperature sensor that is
// minutes; on a door contact it is however long until somebody opens the
// door.
//
// The counterpart of [Runtime.Republish], and deliberately not wired to the
// same trigger. Home Assistant's birth message says Home Assistant restarted,
// which the retained configs already survive; this one belongs on the
// consumer's own reconnect, where the thing that may have been lost is the
// broker's retained tree. A consumer that wants both calls both.
//
// It does not bypass the collision guard, which is the one check that is not
// part of the dedup gate: replaying a topic the consumer now subscribes for
// commands would echo a state payload into its own handler. Such a topic is
// reported as [ErrStateCommandCollision] and skipped.
//
// A value whose publish failed is sent as well: it is the newest one the
// consumer knew.
//
// Best-effort per topic: a breaker open for one datapoint must not abort the
// replay for the fleet behind it. A cancelled context stops the walk rather
// than turning every remaining topic into an error. A topic the replay did
// not write has its gate open afterwards, so the next publish of the same
// value goes out.
//
// An eviction that failed since is made up here and not counted.
func (p *StatePublisher) Republish(ctx context.Context) (int, error) {
	p.checkGeneration()
	p.mu.Lock()
	topics := make([]string, 0, len(p.published)+len(p.owed))
	for t := range p.published {
		topics = append(topics, t)
	}
	for t := range p.owed {
		if _, ok := p.published[t]; !ok {
			topics = append(topics, t)
		}
	}
	p.mu.Unlock()
	sort.Strings(topics)

	var errs []error
	sent := 0
	for i, t := range topics {
		if err := ctx.Err(); err != nil {
			errs = append(errs, err)
			for _, rest := range topics[i:] {
				p.openGate(rest)
			}
			break
		}
		if err := p.guard(t); err != nil {
			errs = append(errs, err)
			continue
		}
		// The entry is read just before its send, not from a snapshot taken
		// at the start of the walk: a value published or evicted since then
		// is what the broker must end up with.
		if owed, err := p.evictOwed(ctx, t); owed {
			if err != nil {
				errs = append(errs, err)
			}
			continue
		}
		p.mu.Lock()
		entry, ok := p.published[t]
		var stamp uint64
		if ok {
			stamp = p.stampLocked(t)
		}
		p.mu.Unlock()
		if !ok {
			continue
		}
		if err := p.send(ctx, t, entry.payload, p.qos, true); err != nil {
			// The replay runs because the broker may have lost the value, and
			// it may hold it or not now.
			p.openGate(t)
			errs = append(errs, fmt.Errorf("publisher: republish state %s: %w", t, err))
			continue
		}
		if again, evict, done := p.settleReplay(ctx, t, stamp, entry.payload); again {
			// Evicted while the replay was in flight: the replay's write may have
			// landed after the retraction and restored the value, so the retraction
			// goes out once more, stamped and marked so a publish beside it lands
			// after it.
			if err := p.reEvict(ctx, t, evict, done); err != nil {
				errs = append(errs, fmt.Errorf("publisher: republish state %s: re-evict: %w", t, err))
			}
		}
		sent++
	}
	return sent, errors.Join(errs...)
}

// evictOwed sends the eviction of topic again if one is owed, marked as a
// replay's re-eviction is, so a publish beside it waits and lands after it.
func (p *StatePublisher) evictOwed(ctx context.Context, topic string) (owed bool, err error) {
	p.mu.Lock()
	if p.owed[topic] && p.awaitReEvictLocked(ctx, topic) != nil {
		p.mu.Unlock()
		return true, ctx.Err()
	}
	if !p.owed[topic] { // never was, or settled or published while this waited
		p.mu.Unlock()
		return false, nil
	}
	done := make(chan struct{})
	p.reEvicting[topic] = done
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.reEvicting, topic)
		close(done)
		p.mu.Unlock()
	}()
	return true, p.evict(ctx, topic)
}

// settleReplay reconciles one replayed entry with the writes that may have
// run beside it, and reports whether an eviction raced the replay and has to
// be sent again. The gate closes only when no other write started since the
// replay's and the entry still holds the bytes sent: the broker then holds
// exactly the cached bytes. An entry evicted meanwhile is retracted once
// more, since the replay's write may have landed after the retraction; a
// [StatePublisher.Forget] removes the stamp with the entry, and forgetting
// is not evicting.
//
// When it reports a re-eviction it has stamped it and marked the topic
// (reEvicting) under the same lock that decided it, and returns the stamp
// and the mark for [StatePublisher.reEvict]: a publish of the topic waits
// for the mark, and one already in flight sees its stamp superseded and
// settles ungated.
func (p *StatePublisher) settleReplay(ctx context.Context, topic string, stamp uint64, sent []byte) (again bool, retract uint64, done chan struct{}) {
	p.mu.Lock()
	defer p.mu.Unlock()
	entry, ok := p.published[topic]
	if !ok {
		if _, evicted := p.writes[topic]; !evicted {
			return false, 0, nil
		}
		// Another replay's re-eviction of the same topic settles first.
		if p.awaitReEvictLocked(ctx, topic) != nil {
			return false, 0, nil
		}
		if _, ok := p.published[topic]; ok {
			// A publish recorded while this waited owns the topic now.
			return false, 0, nil
		}
		done = make(chan struct{})
		p.reEvicting[topic] = done
		return true, p.stampLocked(topic), done
	}
	entry.gated = p.writes[topic] == stamp && bytes.Equal(entry.payload, sent)
	p.published[topic] = entry
	return false, 0, nil
}

// reEvict sends a replay's re-eviction of topic, stamped stamp, and ends
// the mark done in a defer, so a transport that panics cannot leave every
// later publish of topic waiting on it. A write that started since —
// only one already in flight when the mark was set can have — keeps its
// entry, with the gate open: the order the two reached the broker in is
// unknown (as [Runtime.settleRetractionLocked]).
func (p *StatePublisher) reEvict(ctx context.Context, topic string, stamp uint64, done chan struct{}) (err error) {
	defer func() {
		p.mu.Lock()
		if e, ok := p.published[topic]; ok && p.writes[topic] != stamp {
			e.gated = false
			p.published[topic] = e
		}
		delete(p.reEvicting, topic)
		close(done)
		p.mu.Unlock()
	}()
	return p.tr.Publish(ctx, topic, nil, p.qos, true)
}

// awaitReEvictLocked waits, with p.mu held on entry and on return, until
// no replay re-eviction of topic is in flight. See reEvicting.
func (p *StatePublisher) awaitReEvictLocked(ctx context.Context, topic string) error {
	for {
		done, busy := p.reEvicting[topic]
		if !busy {
			return nil
		}
		hook := p.reEvictWait
		p.mu.Unlock()
		if hook != nil {
			hook(topic)
		}
		select {
		case <-done:
		case <-ctx.Done():
			p.mu.Lock()
			return ctx.Err()
		}
		p.mu.Lock()
	}
}

// openGate lets the next publish of topic through whatever it carries, and
// keeps the entry. It is what a failed replay or eviction leaves behind: an
// error can also mean that only the acknowledgement was lost, so the broker
// may hold the new bytes, and the remembered ones must go out again when they
// are true again.
func (p *StatePublisher) openGate(topic string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if e, ok := p.published[topic]; ok {
		e.gated = false
		p.published[topic] = e
	}
}

// stampLocked marks the start of a write on topic and returns its stamp.
// p.mu is held.
func (p *StatePublisher) stampLocked(topic string) uint64 {
	p.clock++
	p.writes[topic] = p.clock
	return p.clock
}

// Forget drops topics from the dedup index without publishing anything.
//
// The cheap half of [StatePublisher.Republish], for a consumer that would
// rather let the next natural value through than write the whole fleet at
// once: after forgetting, the next publish of an unchanged value is no longer
// deduped. It is also what a consumer needs when something other than this
// publisher has written the topic — a manual `mosquitto_pub`, a second
// process — and the cache therefore no longer describes the broker.
//
// The topic keeps whatever the broker retains. Forgetting is not evicting,
// and a caller that means "clear it" wants [StatePublisher.Evict].
func (p *StatePublisher) Forget(topics ...string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, t := range topics {
		delete(p.published, t)
		delete(p.status, t)
		delete(p.writes, t)
		delete(p.owed, t)
	}
}

// Reset opens the dedup gate for every remembered topic without forgetting
// what they carry, so the next publish of each goes out once even if its
// value has not changed.
//
// This is the reconnect call for a broker that came back without its
// retained store; a consumer that publishes device availability through a
// second [StatePublisher] resets both with the same idiom.
//
// Pair it with the consumer's own snapshot pass, which re-publishes each
// datapoint's current value: the reset is what stops the gate suppressing
// those writes as unchanged. A consumer with no such pass wants
// [StatePublisher.Republish], which re-sends the cached values itself and
// needs no reset — and the two now compose in either order, because a reset
// keeps the index a republish walks.
func (p *StatePublisher) Reset() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.resetLocked()
}

// resetLocked is [StatePublisher.Reset] for a caller that holds p.mu.
func (p *StatePublisher) resetLocked() {
	p.epoch++
	for t, e := range p.published {
		e.gated = false
		p.published[t] = e
		// A replay in flight must not close the gate this opens.
		p.stampLocked(t)
	}
}

// checkGeneration resets the publisher when its transport is [Generational]
// and has reconnected since the last call, as [Runtime] does: a [StateFor]
// publisher shares the runtime's transport and so its connection, and a
// value the old connection may have lost must not stay deduped. The first
// sighting only records the generation.
func (p *StatePublisher) checkGeneration() {
	g, ok := p.tr.(Generational)
	if !ok {
		return
	}
	current := g.ConnectionGeneration()
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case !p.genSeen:
		p.gen, p.genSeen = current, true
	case p.gen != current:
		p.gen = current
		p.resetLocked()
	}
}

// Published lists the retained state topics this process currently holds a
// value for, sorted. A topic whose only publish failed is one of them: the
// broker may hold the value, and [StatePublisher.Republish] sends it.
//
// Sorted rather than map order because the two things that read it — an
// operator's diagnostic dump and a test — both compare one run against
// another, and map order makes that comparison meaningless.
func (p *StatePublisher) Published() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]string, 0, len(p.published))
	for t := range p.published {
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

// StateLatency summarises the recent acknowledged state publishes.
//
// Its job is to tell a slow broker apart from a slow device, which is the
// question an operator actually asks when a dashboard lags and which nothing
// else in the stack can answer. It leaves out window occupancy and the
// single most recent sample: occupancy saturates within seconds of bring-up
// and then cannot distinguish a live median from a stale one, and one sample
// is noise next to the median beside it.
type StateLatency struct {
	// Total counts every timed publish since start. A total that advances
	// says the median is current, one that stops says it is stale, and zero
	// says nothing has ever been measured — which on a QoS 0 deployment is
	// the permanent and correct answer.
	Total uint64
	// MedianMs is the middle of the window: the latency a typical publish
	// sees, unmoved by a single stalled one.
	MedianMs float64
	// MaxMs is the worst in the window. It is reported beside the median
	// because the two disagreeing is the signal — a broker that is fine on
	// average but occasionally stalls looks healthy on the median alone.
	MaxMs float64
}

// Latency summarises the current window.
//
// Only QoS 1 and 2 publishes are timed. A QoS 0 publish returns as soon as
// the packet reaches the socket — the broker never answers it — so timing one
// measures this process's own buffer and reports near-zero however sick the
// broker is: a reading with no negative control, identical whether the broker
// is healthy or gone. On a QoS 0 deployment this reports Total 0 rather than
// inventing a number.
//
// A failed publish is not timed either. Its duration is the time to a refused
// connection or a tripped breaker, which describes the failure, not the
// distance to a working broker.
//
// What is measured is the full acknowledged publish: the network both ways,
// the broker's own processing, and any time the client's in-flight window
// held the packet back. That last part is the backpressure reading — a
// saturated send quota shows up here as latency, which is what an operator
// wants to see, and why this is acknowledgement time rather than a round
// trip.
func (p *StatePublisher) Latency() StateLatency {
	p.latMu.Lock()
	defer p.latMu.Unlock()
	if len(p.samples) == 0 {
		return StateLatency{Total: p.total}
	}
	sorted := make([]time.Duration, len(p.samples))
	copy(sorted, p.samples)
	slices.Sort(sorted)
	ms := func(d time.Duration) float64 {
		return float64(d.Nanoseconds()) / float64(time.Millisecond)
	}
	mid := len(sorted) / 2
	median := sorted[mid]
	if len(sorted)%2 == 0 {
		median = (sorted[mid-1] + sorted[mid]) / 2
	}
	return StateLatency{Total: p.total, MedianMs: ms(median), MaxMs: ms(sorted[len(sorted)-1])}
}

// send is where a state payload reaches the transport (an eviction's empty
// payload goes there directly), so the timing and the QoS 0 exclusion cannot
// be forgotten by a new call site.
func (p *StatePublisher) send(ctx context.Context, topic string, payload []byte, qos byte, retain bool) error {
	if qos == 0 || p.cfg.LatencyWindow < 0 {
		return p.tr.Publish(ctx, topic, payload, qos, retain)
	}
	started := time.Now()
	err := p.tr.Publish(ctx, topic, payload, qos, retain)
	if err == nil {
		p.record(time.Since(started))
	}
	return err
}

// record files one acknowledgement duration, evicting the oldest sample once
// the window is full.
func (p *StatePublisher) record(d time.Duration) {
	p.latMu.Lock()
	defer p.latMu.Unlock()
	p.total++
	if len(p.samples) < p.cfg.LatencyWindow {
		p.samples = append(p.samples, d)
		return
	}
	copy(p.samples, p.samples[1:])
	p.samples[len(p.samples)-1] = d
}

// guard refuses a topic that matches one of the consumer's own command
// subscriptions. See [ErrStateCommandCollision].
//
// Every write this publisher makes goes through it — publish, pulse,
// republish, evict and prefix eviction alike — because the question it
// answers is "does this process subscribe to this topic", which does not
// depend on which call is doing the writing. A collision refused on Publish
// and Pulse but accepted on Evict would make the one write a consumer
// reaches for when a device is removed the one that echoes to itself.
func (p *StatePublisher) guard(topic string) error {
	for _, f := range p.cfg.CommandFilters {
		if MatchFilter(f, topic) {
			return fmt.Errorf("%w: %s matches %s", ErrStateCommandCollision, topic, f)
		}
	}
	return nil
}

// render turns a value into the bytes the configured encoding calls for.
func (p *StatePublisher) render(value any, available bool) ([]byte, error) {
	if p.cfg.Encoding == discovery.RawEncoding {
		if value == nil {
			return nil, ErrRawNilValue
		}
		return RenderRawValue(value)
	}
	return Envelope{Value: value, Available: available}.JSON()
}

// RenderRawValue renders a value for [discovery.RawEncoding]: the bare bytes
// Home Assistant reads when no value template stands between it and the
// topic.
//
// Exported because a consumer publishing a raw-encoded topic through
// something other than [StatePublisher.PublishValue] — its own batching, its
// own breaker — still needs the identical rendering, and a second one is how
// a bool starts arriving as "1" on one topic and "true" on the next.
//
// Strings pass through unquoted and bools render as `true`/`false`. Floats
// render as the shortest decimal that round-trips: a fixed `%f` stops at six
// decimal places, so 0.0000001 would reach the broker as `0` and a power
// meter reporting in kilowatts would lose its last digits. Anything not a Go
// scalar falls through to JSON.
//
// A string longer than 255 characters is published as it is; Home Assistant
// sets the entity to `unknown` and logs a warning for every such state
// (components/mqtt/util.py:424-443 at 2026.12.3), so a bridge relaying free
// device text shortens it first.
//
// A non-finite float renders as `None`, the payload Home Assistant's MQTT
// sensor reads as "no value" (core components/mqtt/sensor.py:320-322,
// const.py:396 at 2026.12.3); `NaN` or `+Inf` would be rejected by its
// numeric parse on every message.
func RenderRawValue(v any) ([]byte, error) {
	if nonFinite(v) {
		return []byte(payloadNone), nil
	}
	switch x := v.(type) {
	case nil:
		return nil, ErrRawNilValue
	case string:
		return []byte(x), nil
	case []byte:
		return bytes.Clone(x), nil
	case bool:
		return []byte(strconv.FormatBool(x)), nil
	case int:
		return []byte(strconv.FormatInt(int64(x), 10)), nil
	case int32:
		return []byte(strconv.FormatInt(int64(x), 10)), nil
	case int64:
		return []byte(strconv.FormatInt(x, 10)), nil
	case uint:
		return []byte(strconv.FormatUint(uint64(x), 10)), nil
	case uint32:
		return []byte(strconv.FormatUint(uint64(x), 10)), nil
	case uint64:
		return []byte(strconv.FormatUint(x, 10)), nil
	case float32:
		return []byte(strconv.FormatFloat(float64(x), 'f', -1, 32)), nil
	case float64:
		return []byte(strconv.FormatFloat(x, 'f', -1, 64)), nil
	}
	if b, ok := renderNamedScalar(v); ok {
		return b, nil
	}
	b, err := marshalNoValue(v)
	if err != nil {
		return nil, fmt.Errorf("publisher: render raw value: %w", err)
	}
	return b, nil
}

// renderNamedScalar renders a value of a named scalar type (`type Mode
// string`, `type Celsius float64`) as its underlying kind renders in
// [RenderRawValue], so the spelling on a raw topic does not depend on
// whether the bridge declared a type; the marshal would write a named string
// with quotes and a large named float in exponent form. A type that encodes
// itself — json.Marshaler or encoding.TextMarshaler — keeps its own encoding
// and is left to the marshal.
func renderNamedScalar(v any) ([]byte, bool) {
	switch v.(type) {
	case json.Marshaler, encoding.TextMarshaler, json.Number:
		// json.Number is encoding/json's own: the marshal checks it is a number.
		return nil, false
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.String:
		return []byte(rv.String()), true
	case reflect.Bool:
		return []byte(strconv.FormatBool(rv.Bool())), true
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return []byte(strconv.FormatInt(rv.Int(), 10)), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return []byte(strconv.FormatUint(rv.Uint(), 10)), true
	case reflect.Float32:
		return []byte(strconv.FormatFloat(rv.Float(), 'f', -1, 32)), true
	case reflect.Float64:
		return []byte(strconv.FormatFloat(rv.Float(), 'f', -1, 64)), true
	default:
		return nil, false
	}
}
