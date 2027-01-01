// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors. Portions derived from Home Assistant Core, Copyright The Home Assistant Authors, Apache-2.0.
// core citations: 2026.12.4 (Home Assistant; TestCoreCitationsArePinned)

// Package publisher is the publish loop the consuming projects would
// otherwise each write again: the deduplicated retained publish (compared
// with the bytes last written to the topic), the retraction
// ordering Home Assistant enforces, the orphan sweep over retained discovery
// configs, and the birth/LWT availability policy.
//
// It exists because several projects carried near-identical copies of this
// loop (openccu-loom ADR 0070), and what goes wrong in such a copy
// shows only in a broker capture: a daemon's Last Will that no entity
// references leaves a retained "online" standing after a crash, and an
// availability topic inside Home Assistant's own birth tree is read by
// nobody. The policy belongs in one place, with its reason beside it.
//
// The transport is an interface declared here rather than
// [sukramj.dev/go-mqtt] itself, and it speaks in plain bytes and a plain QoS
// byte. Two reasons: consumers wrap their client differently — one may
// publish through a circuit breaker and subscribe around it — so a
// concrete client type would not fit them all; and the whole runtime has to
// be exercisable without a broker, which is what the fake in this package's
// own tests does. A go-mqtt client is adapted in one call, see
// [sukramj.dev/go-hamqtt/publisher/gomqtt].
//
// # mqtt-smarthome 2.0
//
// Under a [hatopic.SmartHomeLayout] the same types speak the convention
// (openccu-loom ADR 0083): [Runtime]'s will and announcements write
// `<name>/connected` as 0/1/2 and [Runtime.SetConnected] moves it;
// [StatePublisher] under [discovery.StatusObjectEncoding] writes
// `{"val","ts","lc"}` status objects deduplicated on the value;
// [CommandRouter.HandleSet] and [CommandConfig.NormalizeSet] normalise `set`
// payloads; and [Instance] publishes `<name>/info` and serves the maintenance
// topics. Nothing changes for a consumer that uses none of them.
package publisher

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/maphash"
	"log/slog"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"sukramj.dev/go-hamqtt/discovery"
	hatopic "sukramj.dev/go-hamqtt/topic"
)

// Handler receives one delivered message.
//
// Deliberately the flat three-argument shape rather than a message struct: the
// runtime reads a retained discovery config and needs the topic, the bytes and
// nothing else, and a struct here would have to grow a field every time a
// transport gains one.
//
// Contract, inherited from the transport and not negotiable: a handler runs
// synchronously inline in the client's read loop — the same goroutine that
// decodes PUBACK and PINGRESP — so it must return promptly. Anything that
// publishes, and therefore waits on an acknowledgement that only that same
// goroutine can deliver, self-deadlocks. [Runtime.WatchBirth] is the case in
// this package: it parses inline and hands the republish to a worker.
type Handler func(topic string, payload []byte, retained bool)

// Transport is the narrow slice of an MQTT client this runtime needs.
//
// Three methods, because that is what the four jobs cost: a retained publish
// for configs and availability, a subscribe for the orphan snapshot and the
// birth topic, and the unsubscribe that takes the snapshot down again. A
// runtime that could do more than this would be able to reach past the
// consumer's own client policy — its QoS defaults, its breaker, its
// reconnect loop.
type Transport interface {
	// Publish sends payload to topic. An empty payload with retain set is a
	// retraction: it clears the broker's retained message.
	Publish(ctx context.Context, topic string, payload []byte, qos byte, retain bool) error
	// Subscribe registers handler for filter and blocks until the broker has
	// acknowledged it. The runtime relies on that: a snapshot window that
	// starts before the subscription exists sees none of the retained
	// messages it was opened for.
	Subscribe(ctx context.Context, filter string, qos byte, handler Handler) error
	// Unsubscribe removes the subscription for filter.
	Unsubscribe(ctx context.Context, filter string) error
}

// Generational is a [Transport] that can name the connection it is currently
// on, so a [Runtime] need not be told when to forget.
//
// Implementing it is optional and additive: a transport that does not is
// exactly as it was, and a [Runtime] over it keeps its memos for the life of
// the process — which is wrong across a reconnect, for the reason set out on
// [Runtime].
//
// The contract is narrow on purpose. The value must change on every
// (re)connect and must not change otherwise; it need not be sequential, only
// different, and it is read on the publish path, so it must be cheap and must
// take no lock a publish could be holding. A consumer wrapping
// [sukramj.dev/go-mqtt] has the number already: its lifecycle calls
// OnConnect once per connection, so an atomic counter incremented there is
// the whole implementation.
//
//	type transport struct {
//		*hagomqtt.Client
//		gen atomic.Uint64 // bumped in the lifecycle's OnConnect
//	}
//
//	func (t *transport) ConnectionGeneration() uint64 { return t.gen.Load() }
//
// What a [Runtime] then does with it is [Runtime.Reset], automatically, on
// the first call after the number changes: the retraction memo is dropped so
// every superseded per-entity config is retracted again on the new
// connection, and the dedup gate is opened so a config the broker may never
// have received is written again. Nothing is forgotten that a replay would
// need — the payloads stay, and so does [Runtime.Claimed]. A
// [StatePublisher] over the same transport ([StateFor] or
// [NewStatePublisher]) does the same with [StatePublisher.Reset].
type Generational interface {
	Transport
	// ConnectionGeneration identifies the connection the transport is on.
	ConnectionGeneration() uint64
}

// Config parameterises a [Runtime]. The zero value is usable except for the
// availability half, which needs a [Config.StatusTopic].
type Config struct {
	// Prefix is the discovery prefix. Empty means [discovery.DefaultPrefix].
	Prefix string

	// StatusTopic is the consumer's own availability topic — the one its
	// Last Will clears and [Runtime.AnnounceOnline] sets.
	//
	// It must be a topic the published entities actually reference in their
	// `availability` list, and it must sit in the consumer's own tree rather
	// than under the discovery prefix. A topic such as
	// `<discovery_prefix>/status/lwt` lies inside Home Assistant's own birth
	// tree, and a topic no entity references leaves every entity looking
	// available after a hard crash. [topic.Layout.Bridge] renders the right
	// one, and [discovery.StdContext] already points [model.LevelBridge] at
	// it.
	StatusTopic string

	// Layout, when set, is the same [topic.Layout] the consumer hands
	// [discovery.StdContext]. It makes StatusTopic checkable instead of
	// free-form.
	//
	// This is the string the bridge level of an availability list references,
	// and under `availability_mode: "all"`, this module's default, a single
	// typo greys out every entity that has the level, with nothing on the
	// wire naming the cause. The declaring side renders it from
	// [topic.Layout.Bridge] and the publishing side used to take a literal,
	// so the module structurally could not compare them — and a mismatch is
	// invisible until an operator asks why every entity is unavailable.
	//
	// With Layout set, an empty StatusTopic is filled from it, and a
	// StatusTopic that disagrees with it is a programming error [New]
	// refuses rather than a fleet that comes up dark.
	Layout hatopic.Layout

	// QoS applies to every publish and subscribe the runtime performs.
	// [QoSUnset] — the zero value — is QoS 1, which is what a retained
	// config wants: at most once loses the config a consumer may never
	// publish again.
	//
	// [QoSAtMostOnce] states QoS 0 and is honoured; see [QoS] for why the zero
	// value cannot say it.
	QoS QoS

	// SweepWindow is how long [Runtime.Sweep] listens before judging. Zero
	// means [DefaultSweepWindow].
	SweepWindow time.Duration

	// LegacyEntityTopics states which per-entity config topics this
	// consumer's installed fleet is on, so [Runtime.PublishBundle] retracts
	// the topics that actually exist rather than the ones this module would
	// have rendered.
	//
	// Nil — the zero value — means [LegacyTopicWithNodeID] alone, which is
	// what every release before v0.27.0 did, so a consumer that says
	// nothing behaves exactly as before. Naming any form replaces that
	// default rather than adding to it: a stated list is a statement about
	// a fleet, and quietly retracting an extra shape on top of it would
	// reach into a discovery tree the consumer shares with other writers.
	// A fleet on two forms names both.
	//
	// The case it exists for is a fleet whose retained configs are in the
	// node-id-less four-segment form. The five-segment default retracts none
	// of them, so the device bundle is published while the per-entity configs
	// are still retained; Home Assistant refuses its components with one
	// `WARNING` line each, and the entities keep their old configs. See
	// [LegacyTopicFunc].
	LegacyEntityTopics []LegacyTopicFunc

	// SupersedeObserved makes [Runtime.PublishBundle] retract a superseded
	// per-entity config only where the broker still retains one, instead
	// of on every topic the legacy forms name.
	//
	// The blind round is not free: Home Assistant checks the discovery topic
	// before it looks at the payload (core 2026.12.4
	// components/mqtt/entity.py:1371-1406, the entity update path; the
	// empty-payload branch follows at :1408), so every empty retraction that
	// reaches an entity already owned by a device document is logged as a
	// conflicting discovery message (:1386-1396) — and the round repeats on
	// every connection, long after the migration has completed: 79 such
	// WARNING lines per restart for a bridge with three appliances, measured
	// on 2026-10-12.
	//
	// With it set, the first supersede step on a connection opens one
	// snapshot window over the discovery prefix ([Config.SweepWindow]) and
	// remembers which config topics hold a retained payload; a topic this
	// process published on the connection counts as held too. Topics
	// outside the prefix are retracted as before, and so is every topic
	// when the snapshot cannot be taken — for the rest of the connection,
	// so a broker that refuses the window costs one warning, not one per
	// bundle.
	//
	// Off by default because the window is a trade: the first bundle on a
	// connection waits for it, and a window that ends before the broker
	// has delivered a retained config leaves that one in place until the
	// next connection — the per-entity entity keeps working, but Home
	// Assistant refuses its component in the document until then.
	SupersedeObserved bool

	// OnResync is called after a birth-triggered republish, with the number
	// of configs replayed and whatever error the replay produced.
	//
	// A hook rather than a log line: the runtime cannot know whether a
	// consumer counts this as a metric, logs it, or ignores it, and consumers
	// do either. Nil is fine.
	//
	// It runs on the birth dispatcher's goroutine, which [Runtime.Close] waits
	// for: calling Close from OnResync never returns. A consumer that shuts
	// down on a failed replay starts that shutdown in a goroutine of its own.
	OnResync func(replayed int, err error)

	// BirthCooldown is the least time between the end of one
	// birth-triggered replay and the start of the next. A birth inside it is not dropped: the births that arrive
	// while a replay runs or inside the cooldown fold into one trailing
	// replay at its end. Zero means [DefaultBirthCooldown]; a negative
	// value means none.
	BirthCooldown time.Duration

	// BirthTopic is where [Runtime.WatchBirth] listens for Home Assistant's
	// birth message. Empty means [DefaultBirthTopic], `homeassistant/status`:
	// core builds its default birth topic from the constant default prefix,
	// not from the configured discovery prefix
	// (components/mqtt/const.py:286-287, :367-372 at 2026.12.4), so a runtime
	// with another [Config.Prefix] still hears the default birth. Set it to
	// what the operator configured as the birth topic in the MQTT
	// integration's options, when that differs.
	BirthTopic string

	// BirthPayload is the birth message's payload, compared trimmed on both
	// sides. Empty or blank means [BirthPayload], `online` — core's
	// default, also operator-configurable.
	BirthPayload string

	// Contain, when set, makes [Runtime.PublishBundle] publish
	// [discovery.Contain]'s result instead of the bundle it was handed: a
	// component Home Assistant would refuse is withheld and reported, the
	// rest of the device is published, and only a document Home Assistant
	// refuses whatever it contains is not published at all — PublishBundle
	// then returns an error matching [discovery.ErrUnpublishable] and
	// writes nothing, not even the supersede retractions.
	//
	// Nil — the zero value — publishes exactly the bytes it is given, as
	// every release before v0.37.0 did. It is opt-in because it changes
	// what reaches the broker for a bundle that has findings.
	Contain *discovery.ContainOptions

	// OnContained receives every containment that found anything, before
	// the publish, with the device's node id. It is where a consumer logs
	// or counts what was withheld; the runtime itself logs one warning per
	// withheld component and per dropped URL of the document. Nil is fine. Called only when Contain is set.
	OnContained func(nodeID string, c *discovery.Containment)

	// Logger receives the runtime's own diagnostics. Nil means
	// [slog.Default].
	Logger *slog.Logger
}

// DefaultSweepWindow is how long a snapshot subscription listens before it
// decides what is an orphan.
//
// Two seconds: meant to be long enough for a broker to flush a retained QoS 1
// queue of a few thousand configs to a fresh subscriber, and short enough to
// sit in a boot path. A window that ends early does not mis-delete — the
// sweep retracts strictly what it saw — it only leaves orphans for the next
// boot.
const DefaultSweepWindow = 2 * time.Second

// DefaultBirthCooldown is the [Config.BirthCooldown] a zero value means.
// Ten seconds: shorter than the interval between two Home Assistant restarts,
// long enough to collapse a burst of births into one replay.
const DefaultBirthCooldown = 10 * time.Second

// ErrNoStatusTopic is returned by the availability calls when
// [Config.StatusTopic] is empty. Refusing is deliberate: publishing an
// availability marker to a topic nobody named is the inert-LWT defect this
// package exists to stop reproducing.
var ErrNoStatusTopic = errors.New("publisher: no status topic configured")

// Runtime owns the retained discovery state of one consumer process: what it
// has published, what it has superseded, and what it must replay when Home
// Assistant comes back.
//
// # A Runtime is a statement about one connection
//
// This is the contract. What a Runtime remembers in `superseded`, `declared`
// and `announced` is a statement about what A BROKER holds, while the memo
// itself is per PROCESS. At QoS 0 those are not the same statement:
// [Transport.Publish] returns when the bytes have been written and flushed to
// a socket, which may then die before the broker ever applied them.
//
// The consequence, as measured on a connection cut during a migration: a
// round of retractions was flushed to the dying connection and memoised as
// done, so the retry after the reconnect re-sent none of them, published the
// document, and one per-entity config was still retained. Home Assistant
// answers that with one `WARNING` about a conflicting discovery message in
// its own log: the entity keeps its old config, and nothing on the wire or
// in the consumer's log says so.
//
// There are two ways to honour the contract and both are supported:
//
//   - Rebuild the Runtime on every (re)connect. A `func()
//     *publisher.Runtime` factory called from the connect hook, rather than
//     a long-lived instance, is the recommended shape, because it covers
//     every field this type may grow later without anyone having to
//     enumerate them. Retire the old Runtime before the new one watches:
//     [Runtime.Close] takes the birth subscription down by its filter, and a
//     transport keys subscriptions by filter, so closing the old one after
//     the new one's [Runtime.WatchBirth] unsubscribes the new one's. Cancel
//     the old Runtime's [Runtime.Sweep] the same way: each Runtime has its
//     own sweep slot, so an old window still open would not be serialised
//     against the new one's.
//   - Implement [Generational] on the transport, and the Runtime drops the
//     per-connection half of its memory itself, on the first call after the
//     connection changed. [Runtime.Reset] is the same thing by hand, for a
//     consumer whose transport cannot say.
//
// What must NOT be done is the thing that looks like the fix:
// [Runtime.Republish] re-sends cached bytes and skips the supersede step
// entirely, and per-connection completeness of that step is the whole point.
//
// # Locking
//
// Two locks, and the order between them is fixed:
//
//	sweepSlot  →  mu
//
// sweepSlot serialises snapshot windows end-to-end; there must never be two,
// because a transport keys its subscriptions by filter and the second window's
// teardown would unsubscribe the filter out from under the first. mu guards
// the maps below and is never held across a [Transport] call — a
// publish blocks on a broker acknowledgement, and holding the claim lock
// across it would stall every other publisher and the sweep behind one slow
// PUBACK.
//
// One further contract, and it is the caller's, as on [StatePublisher]: a
// given config topic must be published by one goroutine at a time. Two
// concurrent publishes of different payloads to one retained topic already
// leave the broker's retained value undefined — the transport applies one
// and acknowledges the other first — and the dedup cache cannot be more
// definite than the wire: it may end up holding the payload the broker did
// not keep, and then skip that payload the next time it is offered. The
// runtime's own replay ([Runtime.Republish], and the birth resync that calls
// it) is not a second caller in this sense; it stamps its writes so that a
// publish racing it keeps its dedup gate open.
type Runtime struct {
	tr  Transport
	cfg Config
	log *slog.Logger
	// qos is [Config.QoS] resolved once, at construction, to the wire byte
	// a [Transport] takes. Resolved once rather than per call so an
	// unrecognised level is a panic at the composition root instead of a
	// publish at a level nobody chose.
	qos byte

	// sweepSlot is the snapshot slot: a one-place channel, held while
	// it carries a value. See the lock order above.
	sweepSlot chan struct{}

	mu sync.Mutex
	// declared maps a retained config topic to the exact bytes the broker
	// accepted. The bytes rather than a digest of them: the birth resync
	// replays this map, and a digest would force the consumer to re-render
	// its whole fleet to answer a question the runtime already knows the
	// answer to.
	declared map[string]cachedWrite
	// writes and clock stamp the writes on a config topic as
	// [StatePublisher]'s do: a publish, a retraction, a supersede, a reset and
	// a replay's send each stamp before the transport call, and a write closes
	// the dedup gate only while its stamp is still the latest. A retraction
	// keeps its stamp, so a replay can tell a config retracted beside it and
	// retract it once more.
	writes map[string]uint64
	clock  uint64
	// announced counts the writes in flight on a topic: a Publish, and a
	// PublishBundle for the whole of its call (reservation, supersede step
	// and document). The broker fans a message out to its subscribers — the
	// sweep's own snapshot subscription included — before Publish returns,
	// so a claim taken only afterwards arrives too late to keep the sweep
	// off a config being written right now. Each write takes its count
	// back when it returns, either way: on success declared carries the
	// claim. A retraction never touches another write's count.
	announced map[string]int
	// attempted holds the config topics a publish or a document failed for:
	// what the broker retains there is the last good config of something
	// that still exists, so the sweep spares it. A success or a retraction
	// takes the topic out.
	attempted map[string]bool
	// owed holds the topics whose retraction failed. The entry stays in
	// declared, since the broker may still hold the config, but it is no
	// longer wanted: [Runtime.Republish] clears it instead of sending it, and
	// the sweep does not spare it. A publish of the topic takes it out.
	owed map[string]bool
	// retracting marks a topic the sweep is retracting right now; the channel
	// is closed once the retraction has settled. A publish of the topic waits
	// for it, so the sweep's empty retained message and a document published
	// beside it reach the broker in that order and the sweep's settle cannot
	// drop what the publish records.
	retracting map[string]chan struct{}
	// retractFailed limits the sweep's per-topic failure warning: the
	// topics are the broker's retained tree and the failures its answers,
	// so a peer can make every retraction of a pass fail.
	retractFailed noise
	// superseded records the topics retracted to clear the way for the
	// other discovery form. See [Runtime.PublishBundle].
	superseded map[string]bool
	// observed is the set of config topics the broker retained when this
	// connection's snapshot was taken, and observedTaken whether one has
	// been. Taken with a nil set means the snapshot failed, or saw more
	// than maxObservedConfigs, and this connection retracts blindly. Only
	// consulted with [Config.SupersedeObserved].
	//
	// The set holds a 64-bit hash of each topic under observedSeed, not
	// the topic: it lives for the connection and answers one question, and
	// a retained topic may be up to 64 KiB long whoever retained it. A
	// collision answers "retained" for a topic that is not, which costs
	// one retraction of nothing — the blind round's answer for that topic.
	observed      map[uint64]struct{}
	observedTaken bool
	observedSeed  maphash.Seed
	// epoch counts resets, so a snapshot whose window spanned one is not
	// stored as the new connection's.
	epoch uint64
	// claimed is every config topic this Runtime has published since it
	// was built, and it only ever grows — a topic retracted afterwards stays
	// in it. It is not a dedup structure; it is the ownership evidence
	// [SweepRequest.SelfClaimed] reads. See [Runtime.Claimed].
	claimed map[string]bool
	// kept maps a device document's topic to the per-entity config topics
	// of the components containment withheld from it, and keptCount
	// counts how many documents keep each. A kept topic is one the sweep
	// must not clear: its retained per-entity config is what still
	// describes a component the current document deliberately leaves out.
	// See [WithheldTopics].
	kept      map[string][]string
	keptCount map[string]int
	// owners maps a published device document's topic to the identity it
	// carries — the device's first identifier and the (platform, unique id)
	// pairs of its components — so a second device's document that collides
	// with it is refused. Guarded by mu; released when the document is
	// retracted.
	owners map[string]bundleOwner
	// uniques indexes every (platform, unique id) a published or a
	// reserved document holds to that document's topic. A PublishBundle
	// reserves its claims before it publishes, so two concurrent calls for
	// colliding devices cannot both pass the check. Guarded by mu.
	uniques map[string]string
	// uniqueRefs counts, per key of uniques, the holders of that key on its
	// topic: the topic's owner and every reservation still open. A key leaves
	// the index only when its last holder lets go, so a failed publish or a
	// retraction settling beside a successful PublishBundle of the same topic
	// cannot take the latter's claims with it.
	uniqueRefs map[string]int
	// shared indexes the identity claims of documents that share their
	// device on purpose ([discovery.Bundle.SharedDevice]): per claim, each
	// holder — a topic with the identity signature it holds the claim
	// under — and how many times it holds it (its owner and its open
	// reservations, as uniqueRefs counts them). A key is in uniques or in
	// shared, never in both for two different topics. Guarded by mu.
	shared map[string]map[sharedHold]int
	// commands maps a command topic to the device document that declared it
	// first, and documentCommands a document to the command topics it
	// declares, for [Runtime.reportSharedCommands]. Guarded by mu.
	commands         map[string]string
	documentCommands map[string]map[string]bool
	// sharedCommand limits that report: a consumer whose devices share a
	// topic on purpose publishes it once per document.
	sharedCommand noise
	// gen is the connection generation the memos above describe, and
	// genSeen whether one has ever been read. Both are meaningless unless
	// the transport implements [Generational].
	gen     uint64
	genSeen bool

	// smartHome is set when [Config.Layout] is a
	// [hatopic.SmartHomeLayout]: the status topic is `<name>/connected` and
	// carries 0/1/2. connected is the level [Runtime.AnnounceOnline]
	// publishes, guarded by mu. See [Runtime.SetConnected].
	smartHome bool
	connected int
	// connectedUnsent is set while the broker has not accepted the current
	// level, so that setting it again sends it. Guarded by mu.
	connectedUnsent bool

	birth *dispatcher
	// birthWatched records that WatchBirth subscribed, so Close takes the
	// subscription down; closed makes Close final. Both guarded by mu.
	birthWatched bool
	// birthFailed is set while the last WatchBirth did not subscribe, for
	// [Runtime.AnnounceOnline] to make up for. Guarded by mu.
	birthFailed bool
	closed      bool

	// retractWait is a test seam: called, when set, just before a publish
	// waits for the sweep's retraction of the same topic to finish.
	retractWait func(topic string)
}

// New builds a runtime over tr. A nil transport is a programming error and
// panics here rather than on the first publish, where the stack no longer
// names the composition root that got it wrong.
func New(tr Transport, cfg Config) *Runtime {
	if tr == nil {
		panic("publisher: nil transport")
	}
	if cfg.Prefix == "" {
		cfg.Prefix = discovery.DefaultPrefix
	}
	switch {
	case cfg.BirthCooldown == 0:
		cfg.BirthCooldown = DefaultBirthCooldown
	case cfg.BirthCooldown < 0:
		cfg.BirthCooldown = 0
	}
	if cfg.BirthTopic == "" {
		cfg.BirthTopic = DefaultBirthTopic
	}
	// Trimmed as the received payload is: " online" from a YAML block would
	// otherwise never match. A blank one is the default, not a birth an empty
	// retained clear would trigger.
	if cfg.BirthPayload = strings.TrimSpace(cfg.BirthPayload); cfg.BirthPayload == "" {
		cfg.BirthPayload = BirthPayload
	}
	if cfg.SweepWindow <= 0 {
		cfg.SweepWindow = DefaultSweepWindow
	}
	if cfg.Layout != nil {
		// The declaring side's answer for LevelBridge. Deriving it is the
		// only way the two sides cannot drift; refusing a disagreement is
		// the only way a typo surfaces at the composition root rather than
		// as a silently dark fleet.
		declared := cfg.Layout.Bridge()
		switch {
		case cfg.StatusTopic == "":
			cfg.StatusTopic = declared
		case declared != "" && cfg.StatusTopic != declared:
			panic("publisher: Config.StatusTopic " + cfg.StatusTopic +
				" disagrees with Layout.Bridge() " + declared +
				"; every entity's availability list references the latter")
		}
	}
	smartHome := false
	if sh, ok := cfg.Layout.(hatopic.SmartHomeLayout); ok {
		// A wrapper that forwards Connected and Bridge to two different
		// places would put the will on one topic and the discovery
		// template on the other.
		if sh.Connected() != sh.Bridge() {
			panic("publisher: SmartHomeLayout.Connected() " + sh.Connected() +
				" disagrees with Bridge() " + sh.Bridge())
		}
		smartHome = true
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	// Said once, at boot, because nothing else says it. LegacyEntityTopics
	// REPLACES the default rather than adding to it, so a consumer that states
	// one form silently stops retracting the other — and the symptom of
	// retracting the wrong form is a migration that looks clean and changes
	// nothing: the bundle publishes, the log is quiet, and Home Assistant
	// refuses its components with a WARNING of its own. For a fleet spanning
	// releases this line is the cheapest evidence there is.
	logger.Info("publisher.legacy_forms",
		slog.Any("forms", legacyFormNames(cfg.LegacyEntityTopics)),
		slog.Bool("stated", len(cfg.LegacyEntityTopics) > 0))

	return &Runtime{
		tr:           tr,
		sweepSlot:    make(chan struct{}, 1),
		cfg:          cfg,
		qos:          resolveQoS("publisher.Config.QoS", cfg.QoS, QoSAtLeastOnce),
		log:          logger,
		declared:     map[string]cachedWrite{},
		writes:       map[string]uint64{},
		announced:    map[string]int{},
		attempted:    map[string]bool{},
		retracting:   map[string]chan struct{}{},
		owed:         map[string]bool{},
		uniqueRefs:   map[string]int{},
		observedSeed: maphash.MakeSeed(),
		superseded:   map[string]bool{},
		claimed:      map[string]bool{},
		kept:         map[string][]string{},
		keptCount:    map[string]int{},
		owners:       map[string]bundleOwner{},
		uniques:      map[string]string{},
		shared:       map[string]map[sharedHold]int{},
		commands:     map[string]string{},

		documentCommands: map[string]map[string]bool{},
		smartHome:        smartHome,
		connected:        discovery.ConnectedBroker,
	}
}

// LegacyForms names the per-entity topic forms [Runtime.PublishBundle]
// retracts under, in the order they were stated.
//
// Exported for the boot log and for a consumer's own assertion, and it
// answers a question that had no answer: [Config.LegacyEntityTopics]
// replaces the default rather than extending it, so naming one form silently
// stops retracting the other, and the failure that follows is a migration
// that looks clean: the bundle publishes, this module logs nothing, and Home
// Assistant logs a WARNING for each entity that kept its old config.
//
// A consumer that stated nothing sees the default named explicitly, because
// "unset" and "the five-segment form" are one behaviour and only one of the
// two spellings helps an operator.
func (r *Runtime) LegacyForms() []string {
	return legacyFormNames(r.cfg.LegacyEntityTopics)
}

// BridgeTopic is the consumer's own availability topic, after
// [Config.Layout] has been consulted.
//
// Exported so a consumer can assert the string its configs reference and
// the string its Last Will clears are one string — see [Config.Layout] for
// why that assertion is worth making.
func (r *Runtime) BridgeTopic() string { return r.cfg.StatusTopic }

// Prefix is the discovery prefix this runtime publishes under, after the
// default has been applied.
func (r *Runtime) Prefix() string { return r.cfg.Prefix }

// Publish writes one retained discovery config, and reports whether it
// reached the broker.
//
// The dedup gate compares the payload with what this Runtime wrote last on
// the topic, on this connection: a consumer that renders its whole fleet
// again writes only the payloads that differ, and the false return value
// lets it count the rest. A new Runtime starts without that record, so the
// first snapshot after a process start writes every config once.
//
// The gate records what was sent, not what Home Assistant applied. Core
// handles a discovery message whose entity is still being added by
// queueing it. Up to 2026.12.1, for a device document it queued the first
// such component and returned, dropping the components after it; 2026.12.4
// queues it and continues with the rest
// (homeassistant/components/mqtt/discovery.py:749-757 at 2026.12.4, core
// #197663). Against an older core, a document changed while Home Assistant
// is still adding its previous version's entities — most likely during
// Home Assistant's own startup — can therefore be applied only in part,
// and publishing the same bytes again sends nothing.
// [Runtime.Republish], which a birth replay runs, bypasses the gate and
// cures it; so does the next document that differs.
//
// An empty payload is a retraction and leaves the topic out of the declared
// set rather than recording it, so that set keeps naming exactly the topics
// this Runtime drives — which is the set the sweep and the birth resync both
// read. Prefer [Runtime.Retract], which says so at the call site.
//
// The topic is claimed before the publish, not after: see the note on
// Runtime.announced. A publish of a topic [Runtime.Sweep] is retracting at
// that moment waits for the retraction and lands after it, so the sweep
// neither clears nor forgets a config published beside it.
func (r *Runtime) Publish(ctx context.Context, topic string, payload []byte) (bool, error) {
	if topic == "" {
		return false, errors.New("publisher: empty topic")
	}
	r.checkGeneration()
	retraction := len(payload) == 0

	r.mu.Lock()
	if !retraction {
		if err := r.awaitRetractionLocked(ctx, topic); err != nil {
			r.mu.Unlock()
			return false, fmt.Errorf("publisher: publish %s: %w", topic, err)
		}
		delete(r.owed, topic) // wanted again
	}
	previous, declared := r.declared[topic]
	if declared && previous.gated && bytes.Equal(previous.payload, payload) {
		r.mu.Unlock()
		return false, nil
	}
	if retraction && !declared {
		// Nothing this process declared, nothing to clear. A retraction of
		// a topic the broker may still hold is [Runtime.Retract]'s job, and
		// it says so explicitly rather than arriving here by accident.
		r.mu.Unlock()
		return false, nil
	}
	stamp, epoch := r.stampLocked(topic), r.epoch
	if !retraction {
		r.announced[topic]++
	}
	r.mu.Unlock()

	if err := r.tr.Publish(ctx, topic, payload, r.qos, true); err != nil {
		r.mu.Lock()
		if !retraction {
			r.unannounceLocked(topic)
			// An older build's config is the best one there is for an entity
			// this process has just tried to describe: not an orphan.
			r.attempted[topic] = true
			// The topic may be retained now, so the other form's publish must
			// clear it again: neither an earlier retraction nor a snapshot that
			// did not see it says anything about it any more.
			delete(r.superseded, topic)
			if r.observed != nil {
				r.observed[maphash.String(r.observedSeed, topic)] = struct{}{}
			}
		} else {
			r.oweLocked(topic, stamp)
		}
		// What the broker holds is unknown after a failed write, and a retraction
		// beside it may have cleared the topic: the next publish of the remembered
		// bytes must not be deduped.
		r.openGateLocked(topic)
		r.mu.Unlock()
		return false, fmt.Errorf("publisher: publish %s: %w", topic, err)
	}

	// Record what the broker accepted, never what was merely attempted. A
	// consumer publishing through a circuit breaker fails every config of a
	// boot that hits an outage; caching the payload anyway would make the
	// next identical one hit the dedup gate and publish nothing, leaving the
	// entity absent until the operator restarts the daemon.
	//
	// A memo write carries the epoch it was decided in: a reset while the
	// publish was in flight means the bytes may have gone to the dying
	// connection, so the gate stays open and the next publish resends them.
	r.mu.Lock()
	if retraction {
		// A retracted document withholds nothing any more, and claims no device or
		// unique id — unless a write started beside this one, which then owns what
		// it records.
		r.settleRetractionLocked(topic, stamp)
	} else {
		r.declared[topic] = cachedWrite{
			payload: bytes.Clone(payload),
			gated:   r.writes[topic] == stamp && r.epoch == epoch,
		}
		// The topic is retained again: a later publish of the other form must
		// retract it again rather than trust the memo of an earlier retraction.
		delete(r.superseded, topic)
		// The in-flight claim has done its work: declared carries the
		// claim from here on, and an entry left behind would keep one per
		// config topic ever written.
		r.unannounceLocked(topic)
		delete(r.attempted, topic)
		// Grow-only, and deliberately not cleared by the retraction branch
		// above: having published a topic is a fact about this process that
		// a later retraction does not undo, and a retraction that did not
		// stick is exactly what [SweepRequest.SelfClaimed] exists to retry.
		r.claimed[topic] = true
	}
	r.mu.Unlock()
	return true, nil
}

// PublishBundle writes one device's discovery document, retracting the
// per-entity configs it supersedes first.
//
// The order is not a preference. Home Assistant refuses a component of a
// device bundle while the per-entity config with the same discovery id is
// still retained, and the only signal is one line in its own log, `Received
// a conflicting MQTT discovery message for entity …`, which goes on to name
// the two topics (components/mqtt/entity.py:1371-1406 at 2026.12.4; measured
// with Home Assistant 2026.9, openccu-loom ADR 0070).
//
// The bundle sits retained on the broker, the entity keeps its old config,
// and nothing anywhere reports that the migration did not happen. The
// refusal is symmetric — a per-entity config published while the device
// document is still retained is refused the same way, with the topics the
// other way round — so [Runtime.PublishComponent] retracts in the opposite
// direction for exactly the same reason. Setting `migrate_discovery: true`
// on the per-entity config did not lift the conflict in the same
// measurement, so nothing here relies on it.
//
// The two publishes belong together. Between the retraction and the bundle
// the entity does not exist — absent, not merely unavailable — which is why
// a failed retraction aborts before the bundle rather than pressing on:
// having lost the old config and then failed to write the new one is the one
// outcome worse than not having started. What the user set on the entity
// survives the round trip: Home Assistant keeps the removed registry entry
// under its `unique_id`, not under the discovery topic, and restores it when
// the entity comes back (helpers/entity_registry.py:1689-1710, :1841 at
// 2026.12.4); a renamed entity_id, a custom name and the device_id were kept
// in the measurement.
//
// One case leaves the device without a config: the old configs are cleared
// and the document can never be sent, because it exceeds the broker's maximum
// packet size. Where that is possible, measure the document first.
//
// A superseded topic is retracted once per connection (see [Runtime]) rather
// than on every change of the document. After the first retraction the
// broker holds nothing there, so a second is a message for nothing — and a
// boot that rewrites a device forty times would otherwise send forty rounds
// of them.
//
// The dedup gate of [Runtime.Publish] applies, including its note on a
// document Home Assistant applied only in part.
//
// # Containment
//
// With [Config.Contain] set, the document published is
// [discovery.Contain]'s result rather than b, and b is not modified. A bundle
// that is already contained — one whose [discovery.Bundle.Withheld] is set,
// whoever called [discovery.Contain] — has the per-entity config topics of
// its withheld components kept away from [Runtime.Sweep] for as long as this
// document is the one the runtime last published for that node: the old
// per-entity config is what still describes such an entity during a
// migration, and clearing it would delete it. See [WithheldTopics].
func (r *Runtime) PublishBundle(ctx context.Context, b *discovery.Bundle) (sent bool, err error) {
	if b == nil {
		return false, errors.New("publisher: nil bundle")
	}
	rendered := b
	defer func() { r.settleAttempt(rendered, err) }()
	if !coreID(b.NodeID) {
		// Home Assistant ignores <prefix>/device/<id>/config for an id outside its
		// TOPIC_MATCHER (components/mqtt/discovery.py:75-78, :604-614 at
		// 2026.12.4): the document would be published, counted as declared and
		// never read.
		return false, fmt.Errorf("publisher: bundle %q: %w: node id is not a legal discovery topic segment (a-z A-Z 0-9 _ -)",
			b.NodeID, discovery.ErrUnpublishable)
	}
	r.checkGeneration()
	if r.cfg.Contain != nil {
		contained, err := r.contain(b)
		if err != nil {
			return false, err
		}
		b = contained
	}
	payload, err := json.Marshal(b)
	if err != nil {
		return false, fmt.Errorf("publisher: marshal bundle %s: %w", b.NodeID, err)
	}
	// BundleConfigTopic rather than [discovery.Bundle.Topic] so a prefix
	// written with a trailing slash addresses the same tree the parser reads.
	topic := BundleConfigTopic(r.cfg.Prefix, b.NodeID)
	withheld := WithheldTopics(r.cfg.Prefix, b, r.cfg.LegacyEntityTopics...)
	owner := ownerOf(b)
	// The document is in flight from here to the return, supersede step
	// included: the sweep must not retract it, nor the per-entity configs
	// it keeps, while this call runs. A sweep retraction of the topic
	// already under way is waited out first.
	r.mu.Lock()
	if err := r.awaitRetractionLocked(ctx, topic); err != nil {
		r.mu.Unlock()
		return false, fmt.Errorf("publisher: publish %s: %w", topic, err)
	}
	r.announced[topic]++
	delete(r.owed, topic) // wanted again, before a replay beside this clears it
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		r.unannounceLocked(topic)
		r.mu.Unlock()
	}()
	if err := r.reserveOwner(topic, owner); err != nil {
		return false, err
	}
	published := false
	defer func() {
		if !published {
			r.mu.Lock()
			r.settleOwnerLocked(topic, owner, false)
			r.mu.Unlock()
		}
	}()

	// Checked before the retraction, not after: a repeat publish must not
	// tear down the per-entity topics a second time.
	r.mu.Lock()
	previous, declared := r.declared[topic]
	r.mu.Unlock()
	if declared && previous.gated && bytes.Equal(previous.payload, payload) {
		r.keep(topic, withheld)
		published = true
		r.mu.Lock()
		r.settleOwnerLocked(topic, owner, true)
		r.mu.Unlock()
		return false, nil
	}

	// Until the new document is on the broker the old one may still be what
	// Home Assistant reads, so both documents' withheld topics stay spared;
	// the new set alone applies once the publish succeeded.
	r.keepUnion(topic, withheld)
	if err := r.supersede(ctx, SupersededTopics(r.cfg.Prefix, b, r.cfg.LegacyEntityTopics...)); err != nil {
		return false, err
	}
	sent, err = r.Publish(ctx, topic, payload)
	if err == nil {
		r.keep(topic, withheld)
		published = true
		r.mu.Lock()
		r.settleOwnerLocked(topic, owner, true)
		r.mu.Unlock()
		r.reportSharedCommands(topic, owner, b)
	}
	return sent, err
}

// settleAttempt keeps the sweep off the configs that still describe b's
// device when b could not be published — its previous document and the
// per-entity configs b would have replaced — and lets go of them once one
// was.
func (r *Runtime) settleAttempt(b *discovery.Bundle, err error) {
	topics := append(SupersededTopics(r.cfg.Prefix, b, r.cfg.LegacyEntityTopics...),
		BundleConfigTopic(r.cfg.Prefix, b.NodeID))
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, t := range topics {
		if err != nil {
			r.attempted[t] = true
		} else {
			delete(r.attempted, t)
		}
	}
}

// reportSharedCommands records the command topics of a published document and
// warns when one of them is new to it and already declared by the document of
// another device: a command for either then reaches both. A warning and not
// [ErrDeviceCollision], because two devices may share a topic on purpose and
// nothing in a document tells the two cases apart.
func (r *Runtime) reportSharedCommands(topic string, o bundleOwner, b *discovery.Bundle) {
	declared, err := BundleCommandTopics(b)
	if err != nil {
		// Cannot happen: the document has been encoded and published.
		return
	}
	commandTopic, other, shared := "", "", 0
	r.mu.Lock()
	before := r.documentCommands[topic]
	r.dropCommandsLocked(topic)
	now := make(map[string]bool, len(declared))
	for _, t := range declared {
		now[t] = true
		holder, held := r.commands[t]
		if !held {
			r.commands[t] = topic
			continue
		}
		if before[t] || sameDevice(r.owners[holder], o) {
			continue
		}
		shared++
		if shared == 1 {
			commandTopic, other = t, holder
		}
	}
	if len(now) > 0 {
		r.documentCommands[topic] = now
	}
	r.mu.Unlock()
	if shared == 0 {
		return
	}
	if n, ok := r.sharedCommand.tick(); ok {
		r.log.Warn("publisher.bundle.command_topic_shared",
			peerAttr("topic", topic), peerAttr("other", other),
			peerAttr("command_topic", commandTopic),
			slog.Int("shared", shared), slog.Uint64("count", n))
	}
}

// dropCommandsLocked forgets the command topics of one document. mu is held.
func (r *Runtime) dropCommandsLocked(topic string) {
	for t := range r.documentCommands[topic] {
		if r.commands[t] == topic {
			delete(r.commands, t)
		}
	}
	delete(r.documentCommands, topic)
}

// ErrDeviceCollision is returned by [Runtime.PublishBundle] when the
// document would collide with another device's document this runtime
// published: the same node id for a device that shares no identifier and no
// connection with the document already there; an identifier or a connection
// another document's device (or child device) already holds; or a (platform,
// unique_id) pair another device's document already carries. A document with
// [discovery.Bundle.SharedDevice] set may share its device's identifiers and
// connections with other documents that set it too, when both devices carry
// the identical set of them — stricter than the registry's any-overlap rule
// below, which is what merges them, so that two devices that merely overlap
// stay refused — and a document already sharing may move to a superset or
// subset of that set; every other claim stays one document's. Identity
// follows Home Assistant's device registry: two device blocks are the same
// device when any identifier or any connection — a MAC compared in its
// normalised form — is the same (helpers/device_registry.py:570-597,
// :1608-1635 at 2026.12.4), so a republish with the identifiers reordered or
// the MAC written in another case is the same device. Home Assistant would
// overwrite the first device's document, merge two devices into one, or
// ignore the second entity as a duplicate — the first two without a word,
// the last with an error in its own log only — and nothing in a single
// bundle can show it. The usual cause is two device ids that slug to the
// same string ([topic.Slug] is not injective, and UniqueID joins its parts
// with `_`); [topic.SlugID] or an override of the naming is the cure for the
// ids. It is no cure for the topics: a layout folds other names together than
// a slug does ([topic.Safe]), so two devices with distinct ids can still render
// one command topic. That is not refused, since devices may share one on
// purpose, but warned about (`publisher.bundle.command_topic_shared`); a
// consumer whose names can meet this way makes them distinct first. An
// entity that legitimately moves from one device to another is refused too
// while the first device's document still carries it: republish or retract
// that document first.
var ErrDeviceCollision = errors.New("publisher: device document collides with another device")

// bundleOwner is what a published document claims.
type bundleOwner struct {
	// device names the device in an error: its first identifier, else its
	// first connection.
	device string
	// ids holds the device's own identity claims (identityClaim), the
	// node-id check of the same topic compares them.
	ids map[string]bool
	// uniques holds every claim the runtime-wide index keeps: the
	// (platform, unique_id) pairs, and the identity claims of the device
	// and of each child device the document encodes.
	uniques map[string]bool
	// shared is the document's [discovery.Bundle.SharedDevice], and sig
	// its device's identity set in one string (the sorted, quoted claims
	// of ids):
	// two shared documents may hold the same identity claims only under
	// the same sig.
	shared bool
	sig    string
}

// sigSep separates the claims of a [bundleOwner.sig]. Each claim is
// quoted there (strconv.Quote escapes a control character), so none
// contains it and the split is exact.
const sigSep = "\x02"

// sharedHold is one holder of a shared identity claim.
type sharedHold struct{ topic, sig string }

// sharesIdentity reports whether key is one of o's own identity claims and
// o shares them: such a key lives in [Runtime.shared], every other one in
// [Runtime.uniques].
func (o bundleOwner) sharesIdentity(key string) bool { return o.shared && o.ids[key] }

// identityClaim prefixes the identity entries of [bundleOwner.uniques]; a
// unique-id entry starts with its platform, which never starts with it.
const identityClaim = "\x01"

func identifierClaim(id string) string { return identityClaim + "i\x00" + id }

// connectionClaim normalises a MAC connection, and no other kind, as Home
// Assistant's registry does (helpers/device_registry.py:590-597 at
// 2026.12.4).
func connectionClaim(kind, value string) string {
	if kind == "mac" {
		value = formatMAC(value)
	}
	return identityClaim + "c\x00" + kind + "\x00" + value
}

// formatMAC is derived from Home Assistant's format_mac
// (helpers/device_registry.py:570-587 at 2026.12.4): the spellings of a MAC
// it knows — colons, dashes, dots, bare digits — become lower case with
// colons, anything else stays as it is.
func formatMAC(mac string) string {
	s := mac
	switch {
	case len(s) == 17 && strings.Count(s, ":") == 5:
		return strings.ToLower(s)
	case len(s) == 17 && strings.Count(s, "-") == 5:
		s = strings.ReplaceAll(s, "-", "")
	case len(s) == 14 && strings.Count(s, ".") == 2:
		s = strings.ReplaceAll(s, ".", "")
	}
	if len(s) == 12 {
		s = strings.ToLower(s)
		return s[0:2] + ":" + s[2:4] + ":" + s[4:6] + ":" + s[6:8] + ":" + s[8:10] + ":" + s[10:12]
	}
	return mac
}

func ownerOf(b *discovery.Bundle) bundleOwner {
	o := bundleOwner{ids: map[string]bool{}, uniques: map[string]bool{}}
	if len(b.Device.Identifiers) > 0 {
		o.device = b.Device.Identifiers[0]
	} else if len(b.Device.Connections) > 0 {
		o.device = b.Device.Connections[0][0] + ":" + b.Device.Connections[0][1]
	}
	for _, id := range b.Device.Identifiers {
		o.ids[identifierClaim(id)] = true
	}
	for _, c := range b.Device.Connections {
		o.ids[connectionClaim(c[0], c[1])] = true
	}
	for k := range o.ids {
		o.uniques[k] = true
	}
	if b.SharedDevice && len(o.ids) > 0 {
		o.shared = true
		quoted := make([]string, 0, len(o.ids))
		for _, k := range slices.Sorted(maps.Keys(o.ids)) {
			quoted = append(quoted, strconv.Quote(k))
		}
		o.sig = strings.Join(quoted, sigSep)
	}
	// A child device is a device of its own in the registry; only the
	// children the document encodes (those carrying a component) reach it.
	carried := map[string]bool{}
	for _, id := range b.ChildOf {
		carried[id] = true
	}
	for _, child := range b.ChildDevices {
		if len(child.Identifiers) == 0 || !carried[child.Identifiers[0]] {
			continue
		}
		for _, id := range child.Identifiers {
			o.uniques[identifierClaim(id)] = true
		}
	}
	for key := range b.Components {
		if c := b.Components[key]; c.UniqueID != "" {
			o.uniques[string(c.Platform)+"\x00"+c.UniqueID] = true
		}
	}
	return o
}

// sameDevice reports whether two owners' devices share an identifier or a
// connection; with no identity on either side there is nothing to compare.
func sameDevice(a, b bundleOwner) bool {
	if len(a.ids) == 0 || len(b.ids) == 0 {
		return true
	}
	for k := range a.ids {
		if b.ids[k] {
			return true
		}
	}
	return false
}

// reserveOwner refuses a document whose node id or unique ids another
// device's published or reserved document already holds, and otherwise
// reserves its unique ids under mu, so a concurrent PublishBundle for a
// colliding device is refused rather than racing this one to the broker.
func (r *Runtime) reserveOwner(topic string, o bundleOwner) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if prev, ok := r.owners[topic]; ok && !sameDevice(prev, o) {
		return fmt.Errorf("%w: %s is already the document of device %q, which shares no identifier or connection with %q",
			ErrDeviceCollision, topic, prev.device, o.device)
	}
	if o.shared {
		if key, other, split := r.sharedSplitLocked(topic, o); split {
			return fmt.Errorf("%w: %s would split the documents of device %q: %s holds its %s under an identity set that neither contains nor is contained in the new one",
				ErrDeviceCollision, topic, o.device, other, claimLabel(key))
		}
	}
	for _, key := range slices.Sorted(maps.Keys(o.uniques)) {
		other, held := r.uniques[key]
		if !held || other == topic {
			other, held = r.sharedConflictLocked(topic, o, key)
		}
		if !held {
			continue
		}
		if claim, ok := strings.CutPrefix(key, identityClaim); ok {
			kind, value, _ := strings.Cut(claim, "\x00")
			what := "identifier"
			if kind == "c" {
				what = "connection"
				value = strings.Replace(value, "\x00", " ", 1)
			}
			return fmt.Errorf("%w: device %s %q is already a device of %s", ErrDeviceCollision, what, value, other)
		}
		platform, uid, _ := strings.Cut(key, "\x00")
		return fmt.Errorf("%w: %s unique_id %q is already in %s", ErrDeviceCollision, platform, uid, other)
	}
	for key := range o.uniques {
		if o.sharesIdentity(key) {
			holds := r.shared[key]
			if holds == nil {
				holds = map[sharedHold]int{}
				r.shared[key] = holds
			}
			holds[sharedHold{topic, o.sig}]++
			continue
		}
		r.uniques[key] = topic
		r.uniqueRefs[key]++
	}
	return nil
}

// sharedConflictLocked returns a topic other than topic that holds key as a
// shared identity claim o may not join: o does not share key, or shares it
// under another identity set than that holder. Holds of topic itself are
// o's own earlier document or reservations and never conflict.
//
// One exception lets a shared device's identity set change: topic already
// holds key as shared (it is republished, not joining), and o's set is a
// superset or a subset of the holder's. Every document of the device can
// then move one at a time — Home Assistant merges the superset into the
// device and finds the same device by the subset
// (helpers/device_registry.py:2902-2906, :3673-3699 at 2026.12.4). A key
// topic does not hold yet still needs the identical set, so the exception
// never reaches the claims of another device: an identifier or connection
// another document holds for a different device is refused as before. The
// keys a move drops are checked by [Runtime.sharedSplitLocked], which keeps
// the device's documents from splitting into two groups.
func (r *Runtime) sharedConflictLocked(topic string, o bundleOwner, key string) (string, bool) {
	holds := r.shared[key]
	republished := false
	for h := range holds {
		if h.topic == topic {
			republished = true
			break
		}
	}
	var other string
	for h := range holds {
		if h.topic == topic || (other != "" && h.topic >= other) {
			continue
		}
		joins := o.sharesIdentity(key) && (h.sig == o.sig || republished && nestedSigs(h.sig, o.sig))
		if !joins {
			other = h.topic
		}
	}
	return other, other != ""
}

// sharedSplitLocked returns the first holder that would leave the group
// when topic, which already shares a device, is republished as o: another
// document holding any key topic holds as shared now, or any key of o's
// set, whose set is neither a superset nor a subset of o's. Checking the
// keys topic drops as well as the ones it keeps is what keeps the group's
// sets a chain, each contained in the next: with {X,Y} on two documents,
// one moving to {X} and the other to {Y} would otherwise leave two groups
// with no key in common for one Home Assistant device, and neither could
// rejoin the other. A document that shares nothing yet is a newcomer and
// is left to [Runtime.sharedConflictLocked], which wants the identical set
// of every holder.
func (r *Runtime) sharedSplitLocked(topic string, o bundleOwner) (key, other string, split bool) {
	keys := map[string]bool{}
	for k, holds := range r.shared {
		for h := range holds {
			if h.topic == topic {
				keys[k] = true
				break
			}
		}
	}
	if len(keys) == 0 {
		return "", "", false
	}
	for k := range o.ids {
		keys[k] = true
	}
	for _, k := range slices.Sorted(maps.Keys(keys)) {
		for _, h := range slices.SortedFunc(maps.Keys(r.shared[k]), func(a, b sharedHold) int {
			return strings.Compare(a.topic, b.topic)
		}) {
			if h.topic != topic && !nestedSigs(h.sig, o.sig) {
				return k, h.topic, true
			}
		}
	}
	return "", "", false
}

// claimLabel spells an identity claim for an error.
func claimLabel(key string) string {
	claim, _ := strings.CutPrefix(key, identityClaim)
	kind, value, _ := strings.Cut(claim, "\x00")
	if kind == "c" {
		return "connection " + strconv.Quote(strings.Replace(value, "\x00", " ", 1))
	}
	return "identifier " + strconv.Quote(value)
}

// nestedSigs reports whether one identity set (a [bundleOwner.sig]) contains
// the other.
func nestedSigs(a, b string) bool {
	as, bs := strings.Split(a, sigSep), strings.Split(b, sigSep)
	if len(as) > len(bs) {
		as, bs = bs, as
	}
	for _, k := range as {
		if !slices.Contains(bs, k) {
			return false
		}
	}
	return true
}

// settleOwnerLocked ends a reservation: on success o becomes the topic's
// owner and the previous owner lets go of its claims; on failure the
// reservation lets go of its own. A key stays indexed while any holder —
// the owner or another reservation of the same topic — still has it.
func (r *Runtime) settleOwnerLocked(topic string, o bundleOwner, ok bool) {
	if !ok {
		r.dropClaimsLocked(topic, o)
		return
	}
	if prev, had := r.owners[topic]; had {
		r.dropClaimsLocked(topic, prev)
	}
	r.owners[topic] = o
}

// releaseOwnerLocked drops what a retracted document claimed. A
// reservation of a publish still in flight keeps its own claims, and so
// does every other document sharing the device: a shared identity claim
// leaves the index only with its last holder.
func (r *Runtime) releaseOwnerLocked(topic string) {
	r.dropCommandsLocked(topic)
	if prev, had := r.owners[topic]; had {
		r.dropClaimsLocked(topic, prev)
		delete(r.owners, topic)
	}
}

// dropClaimsLocked lets one holder of topic, o, go of its claims.
func (r *Runtime) dropClaimsLocked(topic string, o bundleOwner) {
	for key := range o.uniques {
		if o.sharesIdentity(key) {
			h := sharedHold{topic, o.sig}
			holds := r.shared[key]
			if _, held := holds[h]; !held {
				continue
			}
			holds[h]--
			if holds[h] <= 0 {
				delete(holds, h)
			}
			if len(holds) == 0 {
				delete(r.shared, key)
			}
			continue
		}
		if r.uniques[key] != topic {
			continue
		}
		r.uniqueRefs[key]--
		if r.uniqueRefs[key] <= 0 {
			delete(r.uniques, key)
			delete(r.uniqueRefs, key)
		}
	}
}

// settleRetractionLocked drops what this runtime remembers of topic after a
// retraction stamped stamp reached the broker, and reports whether it did.
// Only while that retraction is still the topic's latest write: a write that
// started since owns the memos from then on, and dropping them would forget
// a document the broker may hold — with its claims and the per-entity
// configs it keeps.
func (r *Runtime) settleRetractionLocked(topic string, stamp uint64) bool {
	if r.writes[topic] != stamp {
		// A newer write started beside this retraction and keeps what it records,
		// but the order the two reached the broker in is unknown: the empty
		// retained may have landed last. The gate opens, so the next publish of
		// the same bytes goes out.
		r.openGateLocked(topic)
		return false
	}
	delete(r.declared, topic)
	delete(r.attempted, topic)
	delete(r.owed, topic)
	r.keepLocked(topic, nil)
	r.releaseOwnerLocked(topic)
	return true
}

// oweLocked records that topic's retraction, stamped stamp, did not get
// through. A write that started since decides about the topic instead. mu is
// held.
func (r *Runtime) oweLocked(topic string, stamp uint64) {
	if r.writes[topic] == stamp {
		r.owed[topic] = true
	}
}

// openGateLocked lets the next publish of topic through whatever it carries
// and keeps what the runtime remembers of it: for a write that failed, or
// one whose order at the broker is unknown. mu is held.
func (r *Runtime) openGateLocked(topic string) {
	if d, ok := r.declared[topic]; ok {
		d.gated = false
		r.declared[topic] = d
	}
}

// awaitRetractionLocked waits, with mu held on entry and on return, until no
// sweep retraction of topic is in flight. See Runtime.retracting.
func (r *Runtime) awaitRetractionLocked(ctx context.Context, topic string) error {
	for {
		done, busy := r.retracting[topic]
		if !busy {
			return nil
		}
		hook := r.retractWait
		r.mu.Unlock()
		if hook != nil {
			hook(topic)
		}
		select {
		case <-done:
		case <-ctx.Done():
			r.mu.Lock()
			return ctx.Err()
		}
		r.mu.Lock()
	}
}

// unannounceLocked takes back one in-flight count of topic.
func (r *Runtime) unannounceLocked(topic string) {
	r.announced[topic]--
	if r.announced[topic] <= 0 {
		delete(r.announced, topic)
	}
}

// contain applies [Config.Contain] to b and reports what it did.
func (r *Runtime) contain(b *discovery.Bundle) (*discovery.Bundle, error) {
	c := discovery.Contain(b, *r.cfg.Contain)
	if len(c.Findings) > 0 && r.cfg.OnContained != nil {
		r.cfg.OnContained(b.NodeID, c)
	}
	for _, s := range c.Stripped {
		if s.Component == "" {
			r.log.Warn("publisher.bundle.document_key_dropped",
				slog.String("node_id", b.NodeID),
				slog.String("key", s.Key),
				slog.String("reason", "not usable as a URL; Home Assistant would refuse the whole document"))
		}
	}
	for _, key := range sortedComponentKeys(c.Withheld) {
		errs := c.Findings.ForComponent(key).Errors()
		reasons := make([]string, 0, len(errs))
		for _, f := range errs {
			reasons = append(reasons, f.Message)
		}
		r.log.Warn("publisher.bundle.component_withheld",
			slog.String("node_id", b.NodeID),
			slog.String("component", key),
			slog.String("reason", strings.Join(reasons, "; ")),
			slog.String("consequence", "the entity is unavailable, or removed from Home Assistant 2027.1 on, until a valid config is published"))
	}
	if err := c.Err(); err != nil {
		return nil, fmt.Errorf("publisher: bundle %s: %w", b.NodeID, err)
	}
	return c.Bundle, nil
}

// keep records the per-entity topics a document's withheld components still
// own, replacing what the previous publish of that document kept.
func (r *Runtime) keep(bundleTopic string, topics []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.keepLocked(bundleTopic, topics)
}

// keepUnion adds topics to what bundleTopic keeps, without dropping what the
// previous publish kept.
func (r *Runtime) keepUnion(bundleTopic string, topics []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	union := append([]string(nil), r.kept[bundleTopic]...)
	for _, t := range topics {
		if !slices.Contains(union, t) {
			union = append(union, t)
		}
	}
	r.keepLocked(bundleTopic, union)
}

// keepLocked is [Runtime.keep] for a caller that holds mu.
func (r *Runtime) keepLocked(bundleTopic string, topics []string) {
	for _, t := range r.kept[bundleTopic] {
		r.keptCount[t]--
		if r.keptCount[t] <= 0 {
			delete(r.keptCount, t)
		}
	}
	if len(topics) == 0 {
		delete(r.kept, bundleTopic)
		return
	}
	r.kept[bundleTopic] = topics
	for _, t := range topics {
		r.keptCount[t]++
	}
}

// Kept lists the per-entity config topics the runtime currently keeps away
// from the sweep because containment withheld their component, sorted.
//
// A diagnostic: an operator's dump, or a test, asking why a sweep spared a
// config. It is the union of what the documents last published withhold
// (both the old and the new set while a document publish is in flight),
// and a retracted document releases its share.
func (r *Runtime) Kept() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, 0, len(r.keptCount))
	for t := range r.keptCount {
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

// WithheldTopics returns the per-entity config topics of the components
// [discovery.Contain] withheld from b, in the forms given — exactly what
// [SupersededTopics] would have returned for them had they been published.
//
// They are the topics a consumer must treat as still owned. During a
// migration from the per-entity form, a withheld component's old config is
// still retained and is what keeps its entity alive: the document leaves the
// component out, so [Runtime.PublishBundle] does not retract it, and an
// orphan sweep that did would delete the entity with its registry entry.
// [Runtime.PublishBundle] keeps these away from [Runtime.Sweep] itself; a
// consumer running its own sweep excludes them.
func WithheldTopics(prefix string, b *discovery.Bundle, forms ...LegacyTopicFunc) []string {
	if b == nil || len(b.Withheld) == 0 {
		return nil
	}
	return SupersededTopics(prefix, &discovery.Bundle{NodeID: b.NodeID, Components: b.Withheld}, forms...)
}

func sortedComponentKeys(m map[string]discovery.Component) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// PublishComponent writes one entity's standalone discovery config, in the
// per-entity form, retracting the device document it supersedes first.
//
// The rollback direction of [Runtime.PublishBundle], and it needs the same
// care for the same reason: Home Assistant's refusal is symmetric, so
// turning device-bundle mode back off is not "stop publishing bundles".
// Without the document retracted first, every per-entity config of that
// first boot is refused and the only evidence is a log line.
//
// objectID is the topic's object-id segment, conventionally the component key
// the same entity has inside a bundle, so the two forms address the same
// entity from either side. The platform comes from the component: the
// per-entity topic carries it, which is why [discovery.Component.EntityJSON]
// then drops the key from the payload.
func (r *Runtime) PublishComponent(
	ctx context.Context,
	nodeID, objectID string,
	comp discovery.Component,
) (bool, error) {
	if nodeID == "" || objectID == "" {
		return false, errors.New("publisher: component needs a node id and an object id")
	}
	if comp.Platform == "" {
		return false, errors.New("publisher: component has no platform")
	}
	// The ids and the platform are topic segments: as for a bundle's node id,
	// Home Assistant ignores a config whose ids fall outside its TOPIC_MATCHER
	// (components/mqtt/discovery.py:75-78, :604-614 at 2026.12.4) and never
	// receives one under a platform it does not subscribe
	// (SUPPORTED_COMPONENTS only, components/mqtt/discovery.py:833-857), and a
	// `/` in the node id would make the supersede step below retract another
	// document's topic. Refused before anything is sent.
	for _, id := range [...]string{nodeID, objectID} {
		if !coreID(id) {
			return false, fmt.Errorf("publisher: component %q: %w: id is not a legal discovery topic segment (a-z A-Z 0-9 _ -)",
				peerText(id), discovery.ErrUnpublishable)
		}
	}
	if !discovery.IsSupportedComponent(string(comp.Platform)) {
		return false, fmt.Errorf("publisher: component platform %q: %w: not a discovery component Home Assistant subscribes",
			peerText(string(comp.Platform)), discovery.ErrUnpublishable)
	}
	r.checkGeneration()
	payload, err := comp.EntityJSON()
	if err != nil {
		return false, fmt.Errorf("publisher: encode component %s/%s: %w", nodeID, objectID, err)
	}
	topic := EntityConfigTopic(r.cfg.Prefix, string(comp.Platform), nodeID, objectID)

	r.mu.Lock()
	previous, declared := r.declared[topic]
	r.mu.Unlock()
	if declared && previous.gated && bytes.Equal(previous.payload, payload) {
		return false, nil
	}

	if err := r.supersede(ctx, []string{BundleConfigTopic(r.cfg.Prefix, nodeID)}); err != nil {
		return false, err
	}
	return r.Publish(ctx, topic, payload)
}

// supersede clears the topics of the other discovery form, once each.
//
// A topic this process never published is retracted anyway. On the boot that
// performs the migration the declared set is empty and the retained configs
// on the broker are precisely the previous build's — skipping them because
// this process does not know them would leave every one in place, and every
// document refused.
//
// With [Config.SupersedeObserved] a topic the connection's snapshot did not
// see is memoised as done without a message: there is nothing there to clear.
func (r *Runtime) supersede(ctx context.Context, topics []string) error {
	held, err := r.retainedConfigs(ctx, topics)
	if err != nil {
		return err
	}
	prefix := topicPrefix(r.cfg.Prefix)
	for _, t := range topics {
		r.mu.Lock()
		done := r.superseded[t]
		_, mine := r.declared[t]
		if !done && held != nil && !r.observedHolds(held, t) && !mine && strings.HasPrefix(t, prefix) {
			r.superseded[t] = true
			done = true
		}
		var stamp uint64
		if !done {
			stamp = r.stampLocked(t)
		}
		epoch := r.epoch
		r.mu.Unlock()
		if done {
			continue
		}
		if err := r.tr.Publish(ctx, t, nil, r.qos, true); err != nil {
			r.mu.Lock()
			r.openGateLocked(t)
			r.mu.Unlock()
			return fmt.Errorf("publisher: retract superseded %s: %w", t, err)
		}
		r.mu.Lock()
		// An empty payload is a retraction, not a declaration. Leaving the
		// topic declared would keep a cleared entity in the set the sweep
		// treats as live, and the birth resync would replay an empty
		// payload to a topic the broker no longer retains. A document
		// retracted for the other form withholds and claims nothing any
		// more. All of it only while no write of t started since; a
		// publish beside the retraction leaves t retained again.
		//
		// The memo only while the connection it was sent on is still the current
		// one, too: a reset in between means the retraction may have gone to a
		// dying socket, and the new connection must send it again.
		if r.settleRetractionLocked(t, stamp) && r.epoch == epoch {
			r.superseded[t] = true
		}
		r.mu.Unlock()
	}
	return nil
}

// retainedConfigs answers [Config.SupersedeObserved]: the config topics the
// broker retained when this connection's snapshot was taken. Nil means
// "unknown — retract everything", which is the answer with the option off,
// when nothing in topics is still pending, and when the snapshot failed.
//
// The snapshot is taken once per connection, on the first supersede step
// that has work to do, and shares the sweep's slot: two windows on the same
// filter would unsubscribe each other.
func (r *Runtime) retainedConfigs(ctx context.Context, topics []string) (map[uint64]struct{}, error) {
	if !r.cfg.SupersedeObserved {
		return nil, nil
	}
	r.mu.Lock()
	pending := false
	for _, t := range topics {
		if !r.superseded[t] {
			pending = true
			break
		}
	}
	held, taken, epoch := r.observed, r.observedTaken, r.epoch
	r.mu.Unlock()
	if !pending {
		return nil, nil
	}
	if taken {
		return held, nil
	}

	if !r.acquireSweepSlot(ctx) {
		return nil, fmt.Errorf("publisher: waiting for the snapshot slot: %w", ctx.Err())
	}
	defer r.releaseSweepSlot()
	// Another bundle may have taken it while this one waited for the slot.
	r.mu.Lock()
	held, taken = r.observed, r.observedTaken
	r.mu.Unlock()
	if taken {
		return held, nil
	}

	var mu sync.Mutex
	seen := map[uint64]struct{}{}
	overflow := false
	collect := func(topic string, payload []byte, retained bool) {
		// Only the subscribe-time replay says what the broker retains; a
		// live publish inside the window says nothing about it, as in
		// [Runtime.Sweep]'s collector.
		if !retained || len(payload) == 0 {
			return
		}
		if _, ok := ParseConfigTopic(r.cfg.Prefix, topic); !ok {
			return
		}
		h := maphash.String(r.observedSeed, topic)
		mu.Lock()
		if _, dup := seen[h]; !dup && len(seen) >= maxObservedConfigs {
			overflow = true
		} else {
			seen[h] = struct{}{}
		}
		mu.Unlock()
	}
	if err := r.snapshot(ctx, configFilters(r.cfg.Prefix), r.cfg.SweepWindow, collect); err != nil {
		if ctx.Err() != nil {
			return nil, err
		}
		// A snapshot that cannot be taken must not cost the migration:
		// fall back to the blind round. A broker that refused it once
		// (an ACL on the prefix, a SUBACK failure) refuses it again, so
		// the failure is remembered for the connection — a taken
		// snapshot with no set is the blind round — rather than retried,
		// and warned about, on every following bundle.
		r.mu.Lock()
		if r.epoch == epoch {
			r.observed, r.observedTaken = nil, true
		}
		r.mu.Unlock()
		r.log.Warn("publisher.supersede.snapshot_failed", slog.String("err", err.Error()))
		return nil, nil
	}

	mu.Lock()
	// A copy, since the set becomes the runtime's: its writers hold r.mu, and
	// a delivery that passed the window's gate may still write to seen.
	held, over := maps.Clone(seen), overflow
	mu.Unlock()
	retained := len(held)
	if over {
		// More retained configs than the memo keeps: the blind round, as
		// for a failed snapshot, and said once for the connection.
		held = nil
		r.log.Warn("publisher.supersede.snapshot_too_large",
			slog.Int("max_configs", maxObservedConfigs))
	}
	r.mu.Lock()
	// A reconnect during the window reset the memos; this snapshot then
	// describes the old connection and is used for this call only.
	if r.epoch == epoch {
		r.observed, r.observedTaken = held, true
	}
	r.mu.Unlock()
	if !over {
		r.log.Info("publisher.supersede.snapshot",
			slog.Int("retained_configs", retained))
	}
	return held, nil
}

// maxObservedConfigs bounds the supersede snapshot memo. Beyond it the
// connection retracts blindly, which is always correct and only costs
// messages.
const maxObservedConfigs = 1 << 16

// observedHolds reports whether the snapshot held saw topic retained.
func (r *Runtime) observedHolds(held map[uint64]struct{}, topic string) bool {
	_, ok := held[maphash.String(r.observedSeed, topic)]
	return ok
}

// Retract clears retained configs and forgets them.
//
// Separate from a zero-length [Runtime.Publish] because the two answer
// different questions. Publish retracts only what this process declared,
// which is what a dedup gate must do; Retract clears a topic whatever this
// process knows about it, which is what a consumer dropping an entity — or
// migrating away from a form — actually needs.
//
// Best-effort across the list: one topic a broker refuses must not leave the
// rest of a removed device's entities standing in Home Assistant. Every
// failure is joined so the caller sees the whole picture. An empty topic is
// skipped. Retracting a device document also releases the per-entity topics
// its withheld components kept from the sweep ([Runtime.Kept]).
//
// A retraction that fails, or is not reached because ctx has ended, is
// remembered: the next [Runtime.Republish] makes it up, unless the topic is
// published again before. Only this Runtime remembers it. A consumer that
// builds a new one per connection keeps the topics Retract failed for and
// retracts them on the new one.
func (r *Runtime) Retract(ctx context.Context, topics ...string) error {
	var errs []error
	for i, t := range topics {
		if t == "" {
			// Skipped, as [StatePublisher.Evict] skips it: there is no such topic to
			// clear.
			continue
		}
		if err := ctx.Err(); err != nil {
			// A cancelled context is a shutdown, not a per-topic failure.
			errs = append(errs, err)
			r.mu.Lock()
			for _, rest := range topics[i:] {
				if rest != "" {
					delete(r.attempted, rest)
					r.oweLocked(rest, r.stampLocked(rest))
				}
			}
			r.mu.Unlock()
			break
		}
		r.mu.Lock()
		stamp := r.stampLocked(t)
		delete(r.attempted, t) // gone by the caller's word, also when this fails
		r.mu.Unlock()
		if err := r.tr.Publish(ctx, t, nil, r.qos, true); err != nil {
			r.mu.Lock()
			r.openGateLocked(t)
			r.oweLocked(t, stamp)
			r.mu.Unlock()
			errs = append(errs, fmt.Errorf("publisher: retract %s: %w", t, err))
			continue
		}
		r.mu.Lock()
		r.settleRetractionLocked(t, stamp)
		r.mu.Unlock()
	}
	return errors.Join(errs...)
}

// Declared lists the config topics this process currently claims, sorted.
//
// Sorted rather than map order because the two things that read it — an
// operator's diagnostic dump and a test — both compare one run against
// another, and map order makes that comparison meaningless.
func (r *Runtime) Declared() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, 0, len(r.declared))
	for t := range r.declared {
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

// Reset drops the half of this runtime's memory that describes a connection
// rather than a process, and it is what a consumer calls from its connect
// hook when its transport cannot implement [Generational].
//
// Two things happen. The superseded set is emptied, so the per-entity
// configs a device document replaces are retracted again on the new
// connection — a retraction flushed to a dying socket is not a retraction
// the broker applied, whatever the memo says. And the dedup gate is opened
// without dropping the payloads, so the next publish of an unchanged config
// goes out once more and [Runtime.Republish] and [Runtime.Declared] still
// know what this process drives.
//
// What it does not drop is [Runtime.Claimed], which is a statement about this
// process and stays true across any number of connections.
//
// Rebuilding the whole Runtime instead is still the better shape — it covers
// a field added here later, which this method does not — and it is why this
// is a method rather than the only answer. See the contract on [Runtime].
func (r *Runtime) Reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.resetLocked()
}

// resetLocked is [Runtime.Reset]'s body, for the callers that already hold mu.
func (r *Runtime) resetLocked() {
	for t, e := range r.declared {
		e.gated = false
		r.declared[t] = e
		// A replay in flight must not close the gate this opens.
		r.stampLocked(t)
	}
	r.superseded = map[string]bool{}
	// A snapshot describes the broker as one connection saw it.
	r.observed, r.observedTaken = nil, false
	r.epoch++
}

// Claimed lists every config topic this Runtime has published since it was
// built, sorted — including the ones it has since retracted.
//
// It is deliberately not [Runtime.Declared]. Declared is what this Runtime
// drives right now; Claimed is what it has ever written, which is the one
// ownership fact about a retained config that no sibling instance can forge
// and no payload can be made to carry. [SweepRequest.SelfClaimed] is what
// reads it, and the note there says what that does and does not buy.
//
// Its size is bounded by the number of distinct config topics the Runtime
// has ever published, not by the fleet it drives now: nothing removes an
// entry before the Runtime is dropped, [Runtime.Reset] included. A consumer
// whose entities come and go under fresh topics (per-client trackers, say)
// grows it for its whole uptime; rebuilding the Runtime per connection, the
// recommended shape, also bounds it per connection.
func (r *Runtime) Claimed() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, 0, len(r.claimed))
	for t := range r.claimed {
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

// checkGeneration forgets the per-connection memos when the transport says
// the connection has changed, and does nothing at all when it cannot say.
//
// Called at the head of every path that consults a memo. The generation is
// read outside mu — the interface's contract is that it is cheap and takes no
// lock a publish could hold — and the comparison plus the invalidation happen
// under it, so two publishes racing a reconnect cannot both decide they are
// the first and re-run the reset between each other's writes.
func (r *Runtime) checkGeneration() {
	g, ok := r.tr.(Generational)
	if !ok {
		return
	}
	current := g.ConnectionGeneration()

	r.mu.Lock()
	if !r.genSeen {
		// The first sighting records the connection and forgets nothing.
		// Resetting here would clear the memo of the very call that is
		// taking it — a PublishBundle's own supersede step runs before its
		// document publish — and the retraction round would then repeat on
		// every boot instead of once.
		r.gen, r.genSeen = current, true
		r.mu.Unlock()
		return
	}
	if r.gen == current {
		r.mu.Unlock()
		return
	}
	superseded := len(r.superseded)
	r.gen = current
	r.resetLocked()
	r.mu.Unlock()

	// Said out loud, because the retractions this un-memoises are the only
	// evidence that the reconnect was handled at all — the failure it
	// prevents produces one WARNING in Home Assistant's log and nothing in
	// this one.
	r.log.Info("publisher.runtime.connection_changed",
		slog.Uint64("generation", current),
		slog.Int("superseded_forgotten", superseded))
}

// Republish re-sends every declared config and reports how many went out.
//
// It bypasses the dedup gate by construction — it publishes the cached bytes
// directly — because the whole point is to write payloads the broker already
// holds. Home Assistant reads the retained configs when its discovery
// subscribes, so a replay on the birth message adds what that read cannot
// give: configs a broker without persistence has lost, and a document Home
// Assistant applied only in part (see [Runtime.Publish]).
//
// Best-effort per topic: a breaker open for one entity must not abort the
// replay for the fleet behind it, which would leave most of it unavailable
// after a broker restart. A cancelled context stops the walk rather than
// turning every remaining topic into an error.
//
// A retraction that failed since ([Runtime.Retract]) is made up here and not
// counted.
func (r *Runtime) Republish(ctx context.Context) (int, error) {
	r.checkGeneration()
	r.mu.Lock()
	topics := make([]string, 0, len(r.declared)+len(r.owed))
	for t := range r.declared {
		topics = append(topics, t)
	}
	for t := range r.owed {
		if _, ok := r.declared[t]; !ok {
			topics = append(topics, t)
		}
	}
	r.mu.Unlock()
	sort.Strings(topics)

	var errs []error
	sent := 0
	for i, t := range topics {
		if err := ctx.Err(); err != nil {
			errs = append(errs, err)
			r.mu.Lock()
			for _, rest := range topics[i:] {
				r.openGateLocked(rest)
			}
			r.mu.Unlock()
			break
		}
		// Read just before the send, not from a snapshot of the walk's
		// start: a config published or retracted since is what the broker
		// must end up with.
		if owed, err := r.retractOwed(ctx, t); owed {
			if err != nil {
				errs = append(errs, fmt.Errorf("publisher: retract %s: %w", t, err))
			}
			continue
		}
		r.mu.Lock()
		entry, ok := r.declared[t]
		var stamp uint64
		if ok {
			stamp = r.stampLocked(t)
		}
		r.mu.Unlock()
		if !ok {
			continue
		}
		if err := r.tr.Publish(ctx, t, entry.payload, r.qos, true); err != nil {
			// The broker may have lost the config and not have it back: the
			// next publish of the same bytes must go out.
			r.mu.Lock()
			r.openGateLocked(t)
			r.mu.Unlock()
			errs = append(errs, fmt.Errorf("publisher: republish %s: %w", t, err))
			continue
		}
		if again, retract, done := r.settleReplay(ctx, t, stamp, entry.payload); again {
			// Stamped and marked as the sweep's retraction is, so a publish beside it
			// waits and lands after it, and one already in flight settles ungated.
			if err := r.replayRetract(ctx, t, retract, done); err != nil {
				errs = append(errs, fmt.Errorf("publisher: republish %s: re-retract: %w", t, err))
			}
		}
		sent++
	}
	return sent, errors.Join(errs...)
}

// retractOwed sends the retraction of topic again if one is owed, marked as
// the sweep's are, so a publish beside it waits and lands after it.
func (r *Runtime) retractOwed(ctx context.Context, topic string) (owed bool, err error) {
	r.mu.Lock()
	if r.owed[topic] && r.awaitRetractionLocked(ctx, topic) != nil {
		r.mu.Unlock()
		return true, ctx.Err()
	}
	if !r.owed[topic] { // never was, or settled or published while this waited
		r.mu.Unlock()
		return false, nil
	}
	done := make(chan struct{})
	r.retracting[topic] = done
	stamp := r.stampLocked(topic)
	r.mu.Unlock()
	return true, r.sweepRetract(ctx, topic, stamp, done)
}

// settleReplay is [StatePublisher.settleReplay] for config topics: the gate
// closes only when no other write started since the replay's and the entry
// still holds the bytes sent; a config retracted beside the replay is
// reported so it is retracted once more.
//
// The re-retraction is stamped and the topic marked in [Runtime.retracting]
// under the lock that decided it; settleReplay returns the stamp and the
// mark for [Runtime.replayRetract], which sends it and ends the mark. A
// publish of the topic waits for the mark and lands after the empty retained
// message; one already in flight sees its stamp superseded and settles
// ungated, so its next identical publish goes out.
func (r *Runtime) settleReplay(ctx context.Context, topic string, stamp uint64, sent []byte) (again bool, retract uint64, done chan struct{}) {
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, ok := r.declared[topic]
	if !ok {
		// Every path that drops a declared topic is a retraction and
		// stamps first, so a missing entry means one ran beside the replay
		// and may have reached the broker before the replay's write.
		if _, retracted := r.writes[topic]; !retracted {
			return false, 0, nil
		}
		// A sweep's (or another replay's) retraction of the topic settles
		// first.
		if r.awaitRetractionLocked(ctx, topic) != nil {
			return false, 0, nil
		}
		if _, ok := r.declared[topic]; ok {
			// A publish recorded while this waited owns the topic now.
			return false, 0, nil
		}
		done = make(chan struct{})
		r.retracting[topic] = done
		return true, r.stampLocked(topic), done
	}
	entry.gated = r.writes[topic] == stamp && bytes.Equal(entry.payload, sent)
	r.declared[topic] = entry
	return false, 0, nil
}

// replayRetract sends a birth replay's re-retraction of topic, stamped
// stamp, and ends its mark done in a defer, as [Runtime.sweepRetract] does
// for the sweep. Its settle differs from the sweep's: the sweep skips a
// topic a publish has announced, the replay cannot, so a write already in
// flight when the mark was set may record the topic — or be about to, with
// its kept set and claims in place — before or after this settles. That
// write keeps everything it records, with the gate open, since the order the
// two reached the broker in is unknown; only a topic nobody is writing is
// dropped.
func (r *Runtime) replayRetract(ctx context.Context, topic string, stamp uint64, done chan struct{}) (err error) {
	defer func() {
		r.mu.Lock()
		if d, ok := r.declared[topic]; ok {
			d.gated = false
			r.declared[topic] = d
		} else if err == nil && r.announced[topic] == 0 {
			r.settleRetractionLocked(topic, stamp)
		}
		delete(r.retracting, topic)
		close(done)
		r.mu.Unlock()
	}()
	return r.tr.Publish(ctx, topic, nil, r.qos, true)
}

// stampLocked marks the start of a write on a config topic and returns its
// stamp. r.mu is held.
func (r *Runtime) stampLocked(topic string) uint64 {
	r.clock++
	r.writes[topic] = r.clock
	return r.clock
}

// SupersededTopics returns the per-entity config topics a bundle replaces, in
// stable order.
//
// Derived from the document's own components rather than read back from the
// broker, so the migration needs no snapshot: a component inside a bundle and
// the per-entity config of the same entity differ only in where they are
// addressed. Tombstoned components — the platform-only entries
// [discovery.Bundle.Remove] writes — are included, because their retained
// per-entity config is exactly what has to go.
//
// A tombstone contributes only what its entry can be keyed on, and its entry
// is a platform and nothing else by Home Assistant's rule. That is enough
// for [LegacyTopicWithNodeID] and [LegacyTopicByObjectID], which key on the
// document's node id and the component key; it is NOT enough for
// [LegacyTopicByUniqueID], whose key was in the payload that was just
// emptied. The identity therefore has to be remembered outside the payload:
// [discovery.Bundle.RemoveComponents] does it, and [discovery.Bundle.Remove]
// does it for a key that was still declared when it was removed. A tombstone
// with neither is skipped by that form, exactly as an undeclared `unique_id`
// always was — and the consequence is that the deleted entity's retained
// per-entity config stays on the broker and re-creates it as a permanently
// unavailable phantom on every MQTT-integration restart. [Runtime.Sweep]
// does not catch it either when the fleet is on the node-id-less form,
// because such a topic parses with an empty [ConfigTopic.NodeID] and a
// node-id-scoped [SweepRequest.Owns] declines it by design.
//
// forms states which per-entity topic shape the consumer's fleet is on.
// Passing none means [LegacyTopicWithNodeID] alone, which is what this
// function did before v0.27.0 — and which retracts nothing for a fleet keyed
// `<prefix>/<platform>/<unique_id>/config`, with no node-id level. Several
// forms are unioned and de-duplicated, for a fleet that spans releases. See
// [LegacyTopicFunc] for why this module will not guess.
//
// Exported because a consumer that publishes its bundles through something
// other than [Runtime.PublishBundle] still needs the list, and deriving it a
// second time is how two call sites end up disagreeing about the object-id
// segment.
func SupersededTopics(prefix string, b *discovery.Bundle, forms ...LegacyTopicFunc) []string {
	if b == nil {
		return nil
	}
	if len(forms) == 0 {
		forms = []LegacyTopicFunc{LegacyTopicWithNodeID}
	}
	// No capacity hint: the product of two caller-sized lengths is what a
	// size hint must not be computed from, and append grows as needed.
	seen := map[string]bool{}
	var out []string
	for _, key := range b.Keys() {
		comp := b.Components[key]
		if comp.Platform == "" {
			continue
		}
		// A tombstone's payload entry is a platform and nothing else, so the
		// identity a form may need is not in it. It is in
		// [discovery.Bundle.Tombstones], which is where the removing call
		// put it — see [discovery.Bundle.RemoveComponents]. Only the missing
		// fields are filled, and only from a record that has them, so a
		// declared component is never overwritten by a stale removal.
		if was, ok := b.Tombstones[key]; ok {
			if comp.UniqueID == "" {
				comp.UniqueID = was.UniqueID
			}
		}
		e := LegacyEntity{
			Prefix:    prefix,
			Platform:  string(comp.Platform),
			NodeID:    b.NodeID,
			ObjectID:  key,
			UniqueID:  comp.UniqueID,
			Component: comp,
		}
		for _, form := range forms {
			if form == nil {
				continue
			}
			topic := form(e)
			if topic == "" || seen[topic] {
				continue
			}
			seen[topic] = true
			out = append(out, topic)
		}
	}
	sort.Strings(out)
	return out
}
