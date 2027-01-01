// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.
// core citations: 2026.12.4 (Home Assistant; TestCoreCitationsArePinned)

package publisher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"sukramj.dev/go-hamqtt/discovery"
)

// Errors reported by the command router. They are sentinels rather than
// strings because most of them name a wiring mistake a consumer fixes at its
// composition root, and a composition root that wants to tolerate one — a
// plugin registering a route twice, say — needs [errors.Is] to tell which.
var (
	// ErrRouterStarted is returned by [CommandRouter.Handle] after
	// [CommandRouter.Start].
	//
	// Registration is closed once the filters are on the wire because the
	// two invariants this type enforces — no two routes ambiguous with each
	// other, no route overlapping the state plane — are checked across the
	// whole route set. A route added afterwards would be checked against a
	// set the caller has already validated and acted on, which is how a
	// guard becomes advisory.
	ErrRouterStarted = errors.New("publisher: command router already started")

	// ErrDuplicateRoute is returned when the same filter is registered twice.
	// Silently replacing the first handler is the worse outcome: a consumer
	// that wires its routes from several optional sinks would have two
	// subsystems that both believe they own a shape.
	ErrDuplicateRoute = errors.New("publisher: duplicate command route")

	// ErrAmbiguousRoutes is returned when two registered filters can both
	// match some topic and the router cannot tell the resulting deliveries
	// apart.
	//
	// An overlap is dangerous because by the time a message reaches the router
	// it has already been multiplied twice over. The broker sends one copy per
	// matching subscription (MQTT 3.1.1 §3.3.5 and 5.0 §3.3.4 permit it, and
	// Mosquitto does it), and a client that decides delivery by re-matching
	// each arriving copy against its whole local filter list then calls every
	// matching handler for every copy. N overlapping routes turn one message
	// into N x N dispatches, of which N reach each handler.
	//
	// Measured against Mosquitto 2.1.2, on 3.1.1 and 5.0 alike and with
	// two separate clients so No-Local is not in play: the routes
	// `ccu/+/+/set` and `ccu/+/PRESS_SHORT/set` — exactly the "one
	// wildcard per command shape" granularity — turned one published
	// message into two handler runs. A toggle toggles twice, a relay pulse
	// fires twice, a dimmer step doubles, and nothing logs anything.
	//
	// Two overlaps are refused, and they are refused for different
	// reasons:
	//
	//   - Any overlap at all, when the transport cannot attribute a delivery
	//     to the subscription it arrived for. On an MQTT 3.1.1 link that is
	//     always so. The error additionally wraps [ErrAttributionUnavailable]
	//     so a composition root can tell the two apart.
	//   - An overlap no specificity rule can order, even on an attributing
	//     transport: `a/+/c` against `a/b/+` both claim `a/b/c`, one by a
	//     literal in the second level and the other by a literal in the
	//     third, and there is no principled winner. Attribution says which
	//     subscription a copy arrived for; it does not say which of two
	//     equally-strong claims the consumer meant.
	//
	// See [AttributingSubscriber] for what the first refusal buys back and
	// [CommandRouter.Handle] for what to do instead when it stands.
	ErrAmbiguousRoutes = errors.New("publisher: ambiguous command routes")

	// ErrAttributionUnavailable is returned when overlapping routes need
	// the transport to say which subscription a delivery arrived for and
	// it cannot.
	//
	// It appears in two places, and the second is the one that matters.
	// [CommandRouter.Handle] wraps it alongside [ErrAmbiguousRoutes] when
	// the transport offers no attribution at all, which is a composition
	// mistake. [CommandRouter.Start] returns it when a transport that
	// offers attribution could not actually deliver it — the case being a
	// v5-capable adapter that turns out to be talking MQTT 3.1.1, where
	// there is no property block to carry a Subscription Identifier.
	//
	// Start fails rather than subscribing without identifiers, because the
	// fallback is the multiplication [ErrAmbiguousRoutes] describes: the
	// routes were accepted on the promise of attribution, and unattributed
	// delivery of an accepted overlap runs a handler twice per published
	// message with nothing in any log. A refused Start is visible; a doubled
	// write is not.
	ErrAttributionUnavailable = errors.New("publisher: transport cannot attribute deliveries to subscriptions")

	// ErrInvalidFilter is returned for a filter MQTT does not permit —
	// empty, or with a wildcard that is not a whole level.
	ErrInvalidFilter = errors.New("publisher: invalid topic filter")

	// ErrStateCommandCollision is returned by [CommandRouter.CheckDisjoint],
	// and by [StatePublisher.Publish] for a topic matching one of
	// [StateConfig.CommandFilters].
	//
	// The invariant behind it: a broker delivers a client's own publishes back
	// to it unless the subscription sets MQTT 5's No Local, so a state topic
	// that matches a command filter is a write the process performs on itself.
	// A program's state mirrored onto its own trigger topic would run the
	// program on every boot and every republish, with nothing in the logs
	// saying so. It is an error on both sides rather than a lint because the
	// two planes are declared in different places and only their intersection
	// is wrong.
	ErrStateCommandCollision = errors.New("publisher: state topic matches a command filter")

	// ErrHandlerRunning is returned by [CommandRouter.Stop] when a handler
	// did not return although its context was cancelled. Its goroutine is
	// still there; a process that is ending can end regardless.
	ErrHandlerRunning = errors.New("publisher: command handler still running")
)

// DefaultCommandWorkers is how many command handlers the router runs
// concurrently.
//
// Eight: high enough that one device stalled behind a retry stack does not
// stall unrelated devices, low enough to bound the goroutine and
// downstream-request fan-out a single command burst can produce. Order within
// one topic is preserved regardless of the count — see [CommandRouter].
const DefaultCommandWorkers = 8

// DefaultCommandQueueDepth is the per-worker backlog beyond which the router
// logs backpressure.
//
// A soft limit, never a blocking one. The producer is the transport's read
// loop, and blocking it fails totally: the read loop is also the goroutine
// that delivers the acknowledgement a busy worker is waiting on, so the
// queue can only drain once the producer returns.
const DefaultCommandQueueDepth = 32

// DefaultCommandMaxQueued is the per-worker job bound beyond which the
// router refuses a command: see [CommandConfig.MaxQueued].
const DefaultCommandMaxQueued = 1024

// DefaultCommandMaxQueuedBytes is the per-worker bound on the payload and
// topic bytes of queued commands: see [CommandConfig.MaxQueuedBytes].
const DefaultCommandMaxQueuedBytes = 4 << 20

// DefaultCommandStopDrain is how long [CommandRouter.Stop] keeps running
// accepted commands before it discards the rest: see
// [CommandConfig.StopDrain].
const DefaultCommandStopDrain = 5 * time.Second

// Command is one inbound message the router has routed to a handler.
//
// A struct rather than the flat [Handler] triple, because a command handler
// needs what the route matched — the device address, the parameter name, the
// zone id — and recovering those from the topic by position goes wrong in
// two ways: absolute indices break as soon as the topic base carries a
// slash, and a literal segment of a sibling route reads as a parameter name.
//
// Every field but Filter is peer data: whoever may publish on a topic the
// route matches chooses the topic levels, and with them Wildcards and
// Remainder, and the payload, up to the transport's packet limit (go-mqtt:
// its configured maximum, 1 MiB by default). Treat them as input to
// validate, not as identifiers to trust; log them cut.
type Command struct {
	// Topic is the topic the message arrived on, complete.
	Topic string
	// Payload is the message body, owned by the handler: the router clones
	// it before handing it over, because the handler runs after the
	// transport's read loop has moved on and may reuse its buffer.
	Payload []byte
	// Retained reports the broker's retain flag. It is false on every
	// command the router delivers by default — see
	// [CommandConfig.DeliverRetained].
	Retained bool
	// Filter is the registered route that claimed this topic, verbatim.
	// A handler wired to several routes reads it to tell them apart.
	Filter string
	// Wildcards holds what the route's `+` levels matched, in order. They
	// spare the handler the topic arithmetic.
	Wildcards []string
	// Remainder holds what a trailing `#` matched, as an unsplit topic
	// suffix, or "" for a route without one.
	Remainder string
	// Received is when the router accepted the message. A command waits its
	// turn without an age limit — behind the commands of every topic on its
	// worker, and through a disconnect — so a handler for which an old command
	// is worse than none (an unlock, say) compares it with [time.Since] first.
	Received time.Time
}

// CommandHandler is a consumer callback for one routed command.
//
// # Which goroutine this runs on
//
// A router worker, never the transport's read loop — the one deliberate
// difference between this type and [Handler], and the reason the router owns
// goroutines at all.
//
// [Handler] documents the inherited contract: go-mqtt delivers inline on the
// goroutine that also decodes PUBACK and PINGRESP, so a handler that blocks
// stalls acknowledgement processing and eventually trips the keep-alive
// watchdog into a spurious reconnect. That contract is survivable for the
// runtime's own handlers, which parse and return in microseconds. It is not
// survivable for a command handler: a command is by definition a write to
// something outside this process — a CCU behind a retry stack, an appliance
// API, a serial bus — and may block for seconds. Worse, a handler that
// answers by publishing waits for an acknowledgement only the goroutine it
// is occupying could deliver, which is a self-deadlock on the first command
// rather than a slow path.
//
// The cost of moving off the read loop is paid in three places, and a
// consumer should know all three:
//
//   - Delivery is no longer synchronous with the broker's acknowledgement.
//     The router acknowledges by returning; a QoS 1 command is acked before
//     the handler has run, so a process that dies in between loses it. A
//     command that must survive that needs the consumer's own durable queue,
//     which the router deliberately does not try to be.
//   - Order is preserved per topic and nowhere else. Two commands on the
//     same topic run in arrival order on the same worker; commands on
//     different topics may run concurrently. A consumer whose device cannot
//     take two concurrent writes must serialise them itself.
//   - Shutdown has to be waited for. [CommandRouter.Stop] drains, which
//     means it blocks on whatever a handler is currently doing — and a
//     handler must therefore never call [CommandRouter.Stop] or
//     [CommandRouter.WaitIdle] itself: each waits for the calling handler
//     to return, and blocks forever. Start a goroutine for it instead, as
//     [Instance] does for [InstanceConfig.Shutdown].
//
// ctx carries the values of [CommandConfig.Lifecycle]. It is cancelled when
// the handler returns, so a handler must not retain it, and when the drain of
// a shutdown is over ([CommandConfig.StopDrain]), so a handler must pass it on
// to whatever it waits for.
type CommandHandler func(ctx context.Context, cmd Command)

// NoLocalSubscriber is the optional [Transport] capability that stops a
// broker from delivering the consumer's own publishes back to it.
//
// It exists because of the echo: a consumer subscribes to its command topics
// on the same connection it publishes state on, the broker has no reason to
// treat those two as different, and any overlap between the two topic sets
// turns a state publish into a command the consumer issues to itself.
//
// MQTT 5.0 §3.8.3.1 has an option for exactly this, and go-mqtt exposes it
// as WithNoLocal. A transport that can pass it implements this interface and
// the router uses it; one that cannot — a consumer's own hand-rolled
// transport, or a test fake — is subscribed to normally. The shipped go-mqtt
// adapter does implement it: publisher/gomqtt compile-asserts the interface
// and passes mqtt.WithNoLocal, so a consumer on the shipped adapter takes
// the safe path without asking for it.
//
// Either way [CommandRouter.CheckDisjoint] remains the load-bearing guard,
// and on two counts. No Local is v5-only: on a v3.1.1 link go-mqtt does not
// send the option, logs `mqtt.tcp.subscribe_options_ignored` on the first
// such subscribe, and the echo class is wide open. And it says nothing about
// a second process in the same deployment publishing the same tree.
type NoLocalSubscriber interface {
	// SubscribeNoLocal is [Transport.Subscribe] with the MQTT 5.0 No Local
	// option set.
	SubscribeNoLocal(ctx context.Context, filter string, qos byte, handler Handler) error
}

// MaxSubscriptionID is the largest MQTT 5.0 Subscription Identifier
// (§3.8.2.1.2): a four-byte variable-length integer's range, with zero
// reserved for "no identifier".
//
// Exported because a consumer that stamps subscriptions of its own on the
// same client has to stay out of the router's way, and cannot do that
// without knowing the space. The router allocates upward from 1 (see
// [CommandRouter.SubscriptionID]), so a consumer with its own identifiers
// should allocate downward from here.
const MaxSubscriptionID = 268435455

// nextSubscriptionID hands out Subscription Identifiers for every router in
// the process, not per router.
//
// Per-router numbering would be the obvious choice and it is wrong. The
// identifier space belongs to the MQTT *session*, not to the router: two
// routers sharing one client — two consumers of this library in one binary,
// or one consumer that reloads its config and builds a second router over
// the same connection — would both number their routes from 1, and the
// client would then deliver a message stamped for the first router's route
// to the second router's route of the same number. A process-wide counter
// makes that collision unreachable without either router knowing the other
// exists.
//
// It is never reset. 268 million identifiers at eight routes per router is
// 33 million routers, which no process reaches; exhaustion is nevertheless
// an error rather than a wrap, because a wrapped identifier is the
// collision this counter exists to prevent.
var nextSubscriptionID atomic.Uint32

// allocateSubscriptionID hands out the next identifier from c, or reports
// exhaustion.
//
// It stops the counter at [MaxSubscriptionID] instead of letting it run past
// and reporting the range error each time. The unbounded version was
// unreachable in practice and wrong anyway: after 2^32 allocations the
// counter wraps to small values that pass the range check again, and the
// router would hand out identifiers it has already used — the collision the
// process-wide counter exists to prevent, arriving by the one route the
// range guard does not cover.
//
// Taking the counter as an argument is what makes that testable without a
// test reaching into a process-wide variable every parallel test in this
// package allocates from.
func allocateSubscriptionID(c *atomic.Uint32) (uint32, bool) {
	for {
		cur := c.Load()
		if cur >= MaxSubscriptionID {
			return 0, false
		}
		if c.CompareAndSwap(cur, cur+1) {
			return cur + 1, true
		}
	}
}

// AttributingSubscriber is the optional [Transport] capability that makes
// overlapping command routes safe: it subscribes with an MQTT 5.0
// Subscription Identifier (§3.8.2.1.2), so the broker stamps every message
// it forwards for that subscription and the client can deliver it to that
// subscription's handler alone.
//
// It exists because the refusal it lifts had a real price. A broker sends
// one copy of a PUBLISH per matching subscription, and a client that
// re-matches each copy against its whole filter list runs every matching
// handler per copy — so `ccu/+/+/set` together with `ccu/+/PRESS_SHORT/set`
// ran one message's handler twice against Mosquitto 2.1.2 on both dialects.
// [ErrAmbiguousRoutes] refuses that pair outright, which leaves a consumer
// with a special case for one parameter name unable to register it, and with
// a hand-maintained list of reserved segments inside its general handler
// instead. An identifier is the missing information, and go-mqtt v1.5.0 is
// the first release that lets a caller set one.
//
// # A claimed capability is not a demonstrated one
//
// Implementing this interface is a claim about the transport, and the claim
// can be false at exactly the moment it matters: MQTT 3.1.1 has no property
// block, so an adapter over a client that *can* stamp is still unable to
// stamp on a v3.1.1 link. The router therefore treats the interface as
// permission to accept an overlap and [CommandRouter.Start] as the proof:
// every route goes out through SubscribeAttributed, and a transport that
// cannot honour the identifier must return an error, which fails Start with
// [ErrAttributionUnavailable]. The router never retries without the
// identifier. A silent downgrade would leave the consumer with accepted
// overlapping routes and unattributed delivery, which is strictly worse
// than the refusal it replaced — the refusal is visible at the composition
// root, the doubled write is visible nowhere.
//
// The shipped adapter behaves that way because go-mqtt does: it refuses
// WithSubscriptionID on a v3.1.1 link rather than dropping it, and a broker
// that answers the SUBSCRIBE with "Subscription Identifiers not supported"
// surfaces as a SUBACK failure. publisher/gomqtt compile-asserts this
// interface. One residual hazard cannot be closed from here: a transport
// that implements this, returns nil, and does not actually stamp reproduces
// the multiplication. Do not implement it unless the identifier reaches the
// wire and the delivery it comes back on reaches that subscription's
// handler only.
//
// An implementation should also set MQTT 5.0's No Local — see
// [NoLocalSubscriber] — because a transport that can stamp is on a v5 link
// by construction, and a router in attributing mode calls this method
// instead of SubscribeNoLocal rather than as well.
type AttributingSubscriber interface {
	// SubscribeAttributed is [Transport.Subscribe] with the MQTT 5.0
	// Subscription Identifier id attached.
	//
	// id is in 1..[MaxSubscriptionID] and is allocated by the router.
	// handler must be called for a message the broker forwarded for THIS
	// subscription and for no other — that is the whole contract, and an
	// implementation that cannot keep it must return an error instead.
	SubscribeAttributed(ctx context.Context, filter string, qos byte, id uint32, handler Handler) error
}

// CommandConfig parameterises a [CommandRouter]. The zero value is usable.
type CommandConfig struct {
	// QoS applies to every subscription the router registers. [QoSUnset] —
	// the zero value — means QoS 1: a command dropped in transit is a
	// button press that did nothing, with no error anywhere to explain it.
	//
	// A default, not a floor: [QoSAtMostOnce] states QoS 0 and is honoured,
	// for the consumer whose whole installed base subscribes at QoS 0. See
	// [QoS].
	QoS QoS

	// Workers bounds how many handlers run concurrently. Zero means
	// [DefaultCommandWorkers]; a negative value means one.
	Workers int

	// QueueDepth is the per-worker backlog the router logs beyond, once
	// per episode: a warning when the depth crosses it, an info line when
	// the backlog is down to half of it again. Zero means
	// [DefaultCommandQueueDepth]. It never blocks and never drops; the
	// bounds below do the dropping.
	QueueDepth int

	// MaxQueued bounds how many accepted commands may wait on one worker.
	// A command that finds its worker's queue full is refused and counted
	// ([CommandRouter.Dropped]); the first refusal of an overflow logs a
	// warning, and the first command accepted with the queue back at or
	// below half its bounds ends it and logs how many were refused. Zero means [DefaultCommandMaxQueued]; a negative value
	// means no bound.
	//
	// Refusing is the only safe answer of a full queue. Blocking would
	// park the transport's read loop, which also delivers the
	// acknowledgement a busy handler waits for; queueing without bound
	// hands memory to whoever can publish on a routed topic while a
	// handler is slow. The bound is per worker, so a full queue refuses
	// the commands of every topic hashed to that worker, not only those of
	// the topic that filled it.
	MaxQueued int

	// MaxQueuedBytes bounds the payload and topic bytes of the commands
	// waiting on one worker, with the same refusal as [CommandConfig.MaxQueued]. A queue
	// that is empty accepts one command of any size. Zero means
	// [DefaultCommandMaxQueuedBytes]; a negative value means no bound.
	MaxQueuedBytes int

	// StopDrain bounds how long [CommandRouter.Stop] keeps running the
	// commands it accepted before it was called. Within it, an ordinary
	// shutdown still finishes what the router accepted; past it, the commands
	// not yet started are discarded and counted into [CommandRouter.Dropped],
	// and the context of those running is cancelled. An earlier deadline of
	// a caller's context that is still live shortens it. A context that has
	// ended does not: a shutdown context usually has by the time Stop runs,
	// and accepted commands would otherwise be dropped on every ordinary stop.
	// Without it, Stop takes as long as a full queue takes —
	// [CommandConfig.MaxQueued] commands per worker, each as slow as its
	// handler. Zero means [DefaultCommandStopDrain]; a negative value means no
	// bound, neither for the queue nor for a handler.
	StopDrain time.Duration

	// DeliverRetained lets retained messages through to handlers.
	//
	// Off by default. Home Assistant publishes a command retained only for an
	// entity whose config sets `retain` (components/mqtt/config.py:48,
	// entity.py:2104-2117 at 2026.12.4); any other retained command is a
	// manual publish left behind, and the broker replays it to the router on
	// every single (re)subscribe. Delivering it re-issues that write on every
	// daemon restart and every reconnect, which reads from the outside like a
	// device turning itself on.
	DeliverRetained bool

	// Lifecycle is the context every handler's context derives from. Nil
	// means [context.Background].
	//
	// Its end does not reach the handlers at once but StopDrain later: it is
	// the signal to shut down, and the commands accepted before it would
	// otherwise start with a context that has ended and fail. With a negative
	// StopDrain it does not reach them at all.
	//
	// Separate from the context passed to [CommandRouter.Start] on purpose.
	// Start may be reached from a config reload, whose context ends when the
	// reload returns; handlers derived from it would have their downstream
	// writes cancelled at that moment, on a router that is otherwise alive.
	// Pass the process-lifetime context here and whatever you like to Start.
	Lifecycle context.Context

	// OnUnroutable is called for a delivered message no route claims,
	// before the router logs it.
	//
	// A hook because consumers do different things with it: one counts it as a
	// metric to catch a discovery payload advertising a command topic nobody
	// subscribed, another ignores it because a shared broker carries traffic
	// that is not its business. Nil is fine.
	//
	// It runs on the transport's read loop, so it must be cheap and must
	// not block. topic and payload are the peer's and are valid only for
	// the duration of the call: payload is the transport's buffer, not a
	// copy, so clone what is kept.
	OnUnroutable func(topic string, payload []byte)

	// Logger receives the router's diagnostics. Nil means [slog.Default].
	Logger *slog.Logger

	// NormalizeSet applies mqtt-smarthome 2.0 §5.3 to every route registered
	// with [CommandRouter.Handle]: a handler receives `{"val": x}` as the
	// plain value x — a string without its quotes — and any other JSON object
	// or array unchanged, as structured parameters. An empty payload, or
	// `{"val": null}`, is dropped at debug; malformed JSON is dropped and
	// logged at warn, naming topic and payload (spec §3.3).
	//
	// Off by default, so a handler that parses its own payloads sees
	// exactly the bytes it always did. It is the router-wide switch for a
	// consumer whose handlers already parse plain values;
	// [CommandRouter.HandleSet] is the per-route form, and hands the
	// handler a [SetValue] with the conversions spec §5.3 asks for.
	NormalizeSet bool
}

// route is one registered filter, pre-split so matching never re-splits.
type route struct {
	filter  string
	parts   []string
	handler CommandHandler
	// subID is the Subscription Identifier this route's subscription
	// carries, or 0 for an unattributed one. Assigned by Start and kept
	// across a Resubscribe, because a broker holds the identifier as part
	// of the subscription and a replay under a different one would leave
	// the router attributing to a subscription that no longer exists.
	subID uint32
}

// CommandRouter subscribes the command topics a consumer's discovery configs
// advertise and routes each inbound message to exactly one handler.
//
// It is the half of the runtime that reads. [Runtime] owns what this process
// publishes; this owns what it is told to do about it, and the two meet at
// [CommandRouter.CheckDisjoint], which is what keeps them from being the
// same topic.
//
// Three properties are worth stating before the lock order, because they are
// what the type is for:
//
//   - Exactly one handler runs per message, and how the router buys that
//     depends on the transport. A broker fans a message out to every
//     matching subscription and a client that re-matches each copy against
//     its whole filter list then calls every matching handler per copy, so a
//     profile selection would reach both the profile handler and, as a
//     parameter write named `week_profile`, the data-point handler. On a
//     plain transport this type makes the route pair unregisterable instead
//     — see [ErrAmbiguousRoutes]. On one implementing
//     [AttributingSubscriber] it accepts the pair, subscribes with a
//     Subscription Identifier per route, and drops the copies that arrived
//     for a route a more specific one outranks — so the profile route wins
//     `week_profile` and the data-point route never sees it.
//
//     One overlap remains outside the router's reach and is worth naming:
//     the local fan-out is the whole go-mqtt client's, so a SECOND
//     subscription on the same client whose filter also matches a command
//     topic reintroduces the multiplication — on go-mqtt through v1.5.0,
//     which matched an identifier-less delivery by topic against stamped
//     subscriptions as well and so handed that subscription's copies to
//     every stamped route. go-mqtt v1.5.1 fails closed there, per MQTT 5.0
//     §3.3.4: a copy carrying no identifier was forwarded for no stamped
//     subscription, so it reaches none. This module's own other
//     subscriptions (the discovery-tree snapshot and the birth topic) live
//     in Home Assistant's trees, not in the consumer's command tree, so
//     they do not; a consumer that adds a broad subscription of its own
//     should still keep it off the command tree, which is the
//     subscription-side twin of [CommandRouter.CheckDisjoint]. This module
//     requires a later release than that, so this is guidance rather than
//     the only guard against a doubled physical action.
//
//   - Handlers run off the read loop. See [CommandHandler].
//
//   - Unroutable is a diagnostic, never a failure. A shared broker delivers
//     things that are none of this consumer's business.
//
// # Locking
//
// Three locks, and the order between them is fixed:
//
//	lifeMu  →  mu  →  pool queue
//
// lifeMu serialises [CommandRouter.Start], [CommandRouter.Resubscribe] and
// [CommandRouter.Stop] end-to-end; there must never be two of those in
// flight, because each is a sequence of transport calls whose interleaving
// would leave the broker's subscription set disagreeing with the router's.
// mu guards the route set, the started/stopped flags and the pool pointer,
// and is never held across a [Transport] call or a handler call — a
// subscribe blocks on a SUBACK, and holding the route lock across one would
// stall every inbound message behind it.
//
// It IS held across the enqueue, deliberately, and that is what makes the
// shutdown promise on [CommandRouter.Stop] true rather than probable: the
// stopped check and the enqueue have to be one step, or a command whose check
// passed can still land on a queue Stop closed in between and be discarded
// with a `dropped_after_close` warning. Measured at roughly one in four
// thousand deliveries racing a Stop. The enqueue can be held under a lock
// because it never blocks: the queue is a slice that refuses a job past its
// bound, not a buffered channel, for the separate reason [commandQueue]
// documents.
type CommandRouter struct {
	tr  Transport
	cfg CommandConfig
	log *slog.Logger
	// qos is [CommandConfig.QoS] resolved once, at construction, to the
	// wire byte a [Transport] takes — so an unrecognised level is a panic
	// at the composition root rather than a subscribe at a level nobody
	// chose.
	qos byte
	// attributor is tr's [AttributingSubscriber] face, or nil. Resolved
	// once, at construction, because [CommandRouter.Handle] decides whether
	// an overlap may be accepted and a capability that appeared or vanished
	// between two registrations would make that decision depend on call
	// order.
	attributor AttributingSubscriber

	lifeMu sync.Mutex

	mu      sync.Mutex
	routes  []route
	started bool
	stopped bool
	// startFailed records that the last start failed, for Resubscribe to
	// make up for; startMadeUp that it did, so a Start the consumer still
	// retries reports success once. leftover lists the filters that start
	// could not take down again.
	startFailed bool
	startMadeUp bool
	leftover    []string
	// attributed records that at least one overlapping pair was accepted,
	// so every route must go out with an identifier. Every route, not only
	// the overlapping ones: a copy forwarded for an UNSTAMPED subscription
	// carries no identifier, so the client falls back to re-matching it
	// against every filter it holds — which hands it to the stamped
	// overlapping routes as well and restores the multiplication the
	// identifiers were taken out for.
	attributed bool
	// pool is nil until Start and nil again after Stop, so a router that
	// is built and abandoned owns no goroutines. See
	// [NewCommandRouter].
	pool *commandPool
	// jobCtx is what every handler's context derives from while the router
	// runs, and endJobs cancels it. See [CommandConfig.Lifecycle].
	jobCtx  context.Context //nolint:containedctx // the lifetime of the handlers, not of a call
	endJobs context.CancelFunc
	// dropped counts the commands a full queue refused and those a failed
	// Start or a Stop discarded, over the router's whole life: see
	// [CommandRouter.Dropped].
	dropped atomic.Uint64
	// unroutable limits the unroutable warning, which a peer can repeat at
	// line rate on a shared broker.
	unroutable noise
	// rejected limits the warning for a `set` payload that does not parse.
	rejected noise
	// emptySets limits the debug line for a `set` without a payload.
	emptySets noise
	// afterStop, superseded and retainedDrop limit the debug lines for a
	// delivery dropped after Stop, to an overlapping route, and for being
	// retained: a peer repeats each at line rate, and one `loglevel`
	// message makes debug visible.
	afterStop, superseded, retainedDrop noise
}

// NewCommandRouter builds a router over tr. A nil transport panics here
// rather than on the first subscribe, where the stack no longer names the
// composition root that got it wrong — the same bargain [New] makes.
//
// Construction starts no goroutines: the worker pool belongs to
// [CommandRouter.Start] and is reclaimed by [CommandRouter.Stop]. Started
// here, a router that never reached Start would leak [CommandConfig.Workers]
// goroutines parked on a condition variable with nothing left to reclaim
// them — eight per router at the default. Three ordinary paths get there: a
// [CommandRouter.Handle] that reports an error at a composition root, a
// config reload replacing the router (see [CommandConfig.Lifecycle]), and a
// failed Start the consumer gives up on.
func NewCommandRouter(tr Transport, cfg CommandConfig) *CommandRouter {
	if tr == nil {
		panic("publisher: nil transport")
	}
	if cfg.Workers == 0 {
		cfg.Workers = DefaultCommandWorkers
	}
	if cfg.QueueDepth <= 0 {
		cfg.QueueDepth = DefaultCommandQueueDepth
	}
	if cfg.MaxQueued == 0 {
		cfg.MaxQueued = DefaultCommandMaxQueued
	}
	if cfg.StopDrain == 0 {
		cfg.StopDrain = DefaultCommandStopDrain
	}
	if cfg.MaxQueuedBytes == 0 {
		cfg.MaxQueuedBytes = DefaultCommandMaxQueuedBytes
	}
	if cfg.Lifecycle == nil {
		cfg.Lifecycle = context.Background()
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	r := &CommandRouter{
		tr:  tr,
		cfg: cfg,
		log: logger,
		qos: resolveQoS("publisher.CommandConfig.QoS", cfg.QoS, QoSAtLeastOnce),
	}
	if as, ok := tr.(AttributingSubscriber); ok {
		r.attributor = as
	}
	return r
}

// Handle registers handler for filter. Call it for every route before
// [CommandRouter.Start]; afterwards it reports [ErrRouterStarted].
//
// # Choosing the granularity
//
// filter may be an exact topic or carry MQTT wildcards, and the choice is
// the one real decision a consumer makes here. Three granularities are
// possible:
//
//   - One exact topic per entity, straight out of [CommandTopics]. Correct
//     by construction — nothing can overlap, nothing unroutable can arrive,
//     and a topic that is not advertised is not subscribed. It costs one
//     SUBSCRIBE per writable entity and a resubscribe of the same size on
//     every reconnect, which for a few thousand entities is a real but
//     survivable boot cost.
//   - One wildcard per command shape: a handful of filters covering every
//     device the consumer will ever see. One SUBSCRIBE each and no per-entity
//     bookkeeping, at a price that depends on the transport. On one that
//     cannot attribute a delivery the shapes must be pairwise disjoint:
//     `ccu/+/+/set` together with `ccu/+/PRESS_SHORT/set` is refused with
//     [ErrAmbiguousRoutes], because that exact pair ran one message's handler
//     twice against Mosquitto 2.1.2, and a consumer that wants a special case
//     for one parameter name registers the general shape only and branches
//     inside the handler on [Command.Wildcards]. On a transport implementing
//     [AttributingSubscriber] that same pair is accepted and the more
//     specific route wins the topics it claims, which is the special case the
//     refusal cost — see below.
//   - A single `<base>/#`. Never correct here: it subscribes the consumer
//     to its own state plane, so without No Local every state publish
//     comes back as a command.
//
// The router takes no position between the first two and supports both. It
// takes a firm one against the third, by refusing nothing but making it
// impossible to miss: [CommandRouter.CheckDisjoint] fails loudly the first
// time a state topic is run past it.
//
// # Overlapping routes
//
// Registration is rejected when filter is malformed or already registered.
// An overlap with an existing route is rejected too, unless BOTH of the
// following hold:
//
//   - The transport implements [AttributingSubscriber], so a delivered
//     message can be tied to the subscription it arrived for. Without that
//     the router cannot tell one message's N copies from N genuine
//     publishes, which is [ErrAmbiguousRoutes] in full.
//   - One of the two filters is strictly more specific than the other, so
//     the topics they both claim have a winner. `ccu/+/+/set` against
//     `ccu/+/PRESS_SHORT/set` does; `a/+/c` against `a/b/+` does not, and
//     stays refused on any transport.
//
// An accepted overlap changes nothing about the promise on [CommandRouter]:
// each message still runs exactly one handler, the one registered on the
// most specific route that matches it. The broker still sends one copy per
// matching subscription, but each copy is now attributable, so the router
// drops the copies that arrived for a route a more specific one outranks
// rather than running their handlers. Accepting one overlap makes every
// route carry an identifier — see [CommandRouter.SubscriptionID].
//
// The overlap test is structural rather than a comparison of the topics seen
// so far, because a collision (a seven-level all-wildcard filter against a
// seven-level filter with one literal, say) is invisible to any check that
// waits for traffic to demonstrate it.
//
// With [CommandConfig.NormalizeSet] the handler receives normalised payloads;
// see there.
func (r *CommandRouter) Handle(filter string, handler CommandHandler) error {
	if handler == nil {
		return fmt.Errorf("%w: nil handler for %q", ErrInvalidFilter, filter)
	}
	if r.cfg.NormalizeSet {
		handler = r.normalizing(handler)
	}
	return r.handle(filter, handler)
}

// handle registers a route; the registration rules are [CommandRouter.Handle]'s.
func (r *CommandRouter) handle(filter string, handler CommandHandler) error {
	if err := ValidateFilter(filter); err != nil {
		return err
	}
	parts := filterParts(filter)

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.started {
		return fmt.Errorf("%w: cannot register %q", ErrRouterStarted, filter)
	}
	overlaps := false
	for i := range r.routes {
		existing := r.routes[i]
		if existing.filter == filter {
			return fmt.Errorf("%w: %q", ErrDuplicateRoute, filter)
		}
		if !filtersOverlap(existing.parts, parts) {
			continue
		}
		if r.attributor == nil {
			return fmt.Errorf("%w: %q and %q both match some topic, so one message would run a handler twice; "+
				"register the general shape only and branch inside the handler, or supply a transport "+
				"that can attribute a delivery to its subscription (%w)",
				ErrAmbiguousRoutes, existing.filter, filter, ErrAttributionUnavailable)
		}
		if cmp, ok := compareSpecificity(existing.parts, parts); !ok || cmp == 0 {
			return fmt.Errorf("%w: %q and %q both match some topic and neither is more specific, "+
				"so attribution cannot say which one a shared topic belongs to; make one of them narrower",
				ErrAmbiguousRoutes, existing.filter, filter)
		}
		overlaps = true
	}
	r.routes = append(r.routes, route{filter: filter, parts: parts, handler: handler})
	if overlaps {
		r.attributed = true
	}
	return nil
}

// Attributed reports whether the router accepted an overlapping route pair
// and therefore subscribes with MQTT 5.0 Subscription Identifiers.
//
// Exported for the boot log and the conformance test, because the mode is
// otherwise invisible and it is the difference between two failure modes a
// consumer must be able to tell apart: an attributing router refuses to
// [CommandRouter.Start] at all when the identifiers do not reach the wire
// (see [ErrAttributionUnavailable]), while a non-attributing one starts on
// any transport and any dialect. A consumer whose routes are disjoint reads
// false here and subscribes without identifiers.
func (r *CommandRouter) Attributed() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.attributed
}

// SubscriptionID reports the MQTT 5.0 Subscription Identifier filter's
// subscription carries, or 0 when it carries none — which is every route of
// a router that accepted no overlap, and every route before
// [CommandRouter.Start] assigns them.
//
// It is exported for one reason, and it is the caveat on the allocation
// rule rather than curiosity. The router allocates identifiers from a
// process-wide counter starting at 1, which keeps two routers in one binary
// from colliding even when they share a client, but it cannot know about a
// consumer that stamps subscriptions of its own on that same client: the
// client delivers a message to every subscription whose identifier the
// message carries, so a consumer that picks 1 for its own subscription
// receives the first route's commands. A consumer with its own identifiers
// should allocate downward from [MaxSubscriptionID] and can check its work
// here.
func (r *CommandRouter) SubscriptionID(filter string) uint32 {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range r.routes {
		if r.routes[i].filter == filter {
			return r.routes[i].subID
		}
	}
	return 0
}

// Filters lists the registered routes, sorted.
//
// Sorted rather than registration order because the two callers — an
// operator's diagnostic dump and the disjointness check in a test — both
// compare one run against another.
func (r *CommandRouter) Filters() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, 0, len(r.routes))
	for i := range r.routes {
		out = append(out, r.routes[i].filter)
	}
	sort.Strings(out)
	return out
}

// Start subscribes every registered route and closes registration.
//
// A failure on any one subscription aborts the whole start and unsubscribes
// the ones already registered. Coming up with a partial filter set is the
// outcome to avoid: the consumer accepts some commands and silently ignores
// the rest, which from the outside is indistinguishable from a broken device
// rather than a broken subscribe. So the partial set is rolled back rather
// than left live.
//
// The rollback itself can fail — a broker may refuse an UNSUBSCRIBE, and a
// broker that just refused a SUBSCRIBE is in exactly the state where it
// might; a connection lost between two SUBACKs fails it too. The returned
// error then names each filter that may still be on the broker. Nothing it
// delivers runs: a router that is not started has no worker and drops every
// command, so a consumer that has been told its start failed is not
// commanded while it has not finished wiring itself.
//
// After a failure the router is un-started, and Start can be retried once
// the broker recovers: a subscription that was still live is replaced by the
// repeated SUBSCRIBE. [CommandRouter.Resubscribe] retries it as well, and a
// Start called after that succeeded returns nil. [CommandRouter.Stop]
// unsubscribes what a rollback left behind. The
// rollback runs on a context of its own (the caller's values, its
// cancellation dropped, bounded to a few seconds), because the end of ctx is
// the likeliest reason the subscribe failed, and an unsubscribe on an ended
// context changes nothing on the client. The filter whose subscribe failed
// is unsubscribed as well: a SUBSCRIBE that ran out of time may still have
// been applied by the broker.
//
// A command delivered inside the subscribe window is accepted and held, and
// runs only once every subscription is in place, after Start has returned
// nil. A Start that fails drops what it held, counts it in
// [CommandRouter.Dropped] and logs one warning: none of it runs in a
// consumer that is told its start failed.
//
// Routes go out most specific first, which matters only when an overlapping
// pair was accepted and then matters a great deal: it is what keeps a command
// delivered inside the subscribe window from being dropped. See
// [CommandRouter.routeSubsLocked].
//
// Starting a router with no routes is not an error — a consumer whose
// entities are all read-only has nothing to subscribe, and making that the
// caller's special case buys nothing.
func (r *CommandRouter) Start(ctx context.Context) error {
	r.lifeMu.Lock()
	defer r.lifeMu.Unlock()

	r.mu.Lock()
	if r.stopped {
		r.mu.Unlock()
		return fmt.Errorf("%w: cannot restart a stopped router", ErrRouterStarted)
	}
	if r.started {
		made := r.startMadeUp
		r.startMadeUp = false
		r.mu.Unlock()
		if made {
			return nil
		}
		return ErrRouterStarted
	}
	r.mu.Unlock()
	return r.start(ctx)
}

// start is [CommandRouter.Start] for a router that is neither started nor
// stopped. lifeMu is held.
func (r *CommandRouter) start(ctx context.Context) error {
	r.mu.Lock()
	// Before anything is on the wire and before the router counts as
	// started, so an exhausted identifier space is a Start that can be
	// retried rather than a router stuck half-open.
	subs, err := r.assignSubscriptionIDsLocked()
	if err != nil {
		r.mu.Unlock()
		return err
	}
	r.started = true
	// The pool must exist before the first subscribe: a broker may
	// deliver on a subscription the moment it acknowledges it. It is held
	// until the last subscribe succeeded, so what it accepts meanwhile
	// runs only once Start has, and a failed Start discards it.
	pool := newCommandPool(r.cfg.Workers, r.cfg.QueueDepth, r.cfg.MaxQueued, r.cfg.MaxQueuedBytes, &r.dropped, r.log)
	pool.hold()
	r.pool = pool
	r.jobCtx, r.endJobs = r.jobContext()
	r.mu.Unlock()

	done := make([]string, 0, len(subs))
	for _, s := range subs {
		f := s.filter
		if err := r.subscribe(ctx, s); err != nil {
			// The caller's context may be what ended the subscribe; the
			// teardown must not depend on it.
			tctx, cancel := teardownContext(ctx)
			live := r.rollback(tctx, done)
			// A SUBSCRIBE that failed by timeout or context was written
			// and may be live at the broker, while the client has dropped
			// its registration; take it down too. Best effort: for a
			// SUBSCRIBE the broker refused there is nothing to take down,
			// so a failure here is not a live filter.
			if uerr := r.tr.Unsubscribe(tctx, f); uerr != nil {
				r.log.Debug("publisher.command.rollback_failed_filter",
					slog.String("filter", f), slog.String("err", uerr.Error()))
			}
			cancel()
			r.mu.Lock()
			r.started = false
			r.startFailed = true
			// A subscription still on the broker delivers into a router
			// without a pool, which drops it; Stop takes it down.
			r.leftover = live
			r.pool = nil
			endJobs := r.endJobs
			r.mu.Unlock()
			endJobs()
			// Nothing will be enqueued now, so the workers this Start
			// spun up are reclaimed here rather than waiting for a
			// Stop the consumer has no reason to call. The commands the
			// window accepted are dropped and counted, not run.
			if n := pool.discard(); n > 0 {
				r.log.Warn("publisher.command.start_discarded",
					slog.Int("commands", n), slog.String("filter", f))
			}
			if len(live) > 0 {
				return fmt.Errorf("publisher: subscribe %s: %w (rollback failed, still subscribed: %s)",
					f, err, strings.Join(live, ", "))
			}
			return fmt.Errorf("publisher: subscribe %s: %w", f, err)
		}
		done = append(done, f)
	}
	r.mu.Lock()
	r.startFailed, r.leftover = false, nil
	r.mu.Unlock()
	pool.release()
	return nil
}

// jobContext returns the context the handlers' contexts derive from: the
// values of [CommandConfig.Lifecycle], ending [CommandConfig.StopDrain] after
// it does, or with the returned function.
func (r *CommandRouter) jobContext() (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.WithoutCancel(r.cfg.Lifecycle))
	if r.cfg.StopDrain < 0 {
		return ctx, cancel
	}
	unwatch := context.AfterFunc(r.cfg.Lifecycle, func() {
		drain := time.NewTimer(r.cfg.StopDrain)
		defer drain.Stop()
		select {
		case <-drain.C:
			cancel()
		case <-ctx.Done():
		}
	})
	return ctx, func() {
		unwatch()
		cancel()
	}
}

// teardownTimeout bounds an unsubscribe this package runs on its own behalf:
// a rollback, [CommandRouter.Stop], the end of a snapshot window.
const teardownTimeout = 5 * time.Second

// teardownContext is the context such an unsubscribe runs on: the caller's
// values without its cancellation, bounded by [teardownTimeout].
//
// The caller's context is the wrong one twice over. Its end is the likeliest
// reason a subscribe just failed, and a shutdown context has usually ended
// before Stop runs. go-mqtt's Unsubscribe on a context that is already done
// changes nothing — the registration stays on the client and is subscribed
// again on every reconnect.
func teardownContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), teardownTimeout)
}

// rollback unsubscribes what a failed Start had already registered and
// reports the filters the broker would not let go of.
func (r *CommandRouter) rollback(ctx context.Context, done []string) (live []string) {
	for _, prev := range done {
		if err := r.tr.Unsubscribe(ctx, prev); err != nil {
			r.log.Warn("publisher.command.rollback",
				slog.String("filter", prev), slog.String("err", err.Error()))
			live = append(live, prev)
		}
	}
	return live
}

// Resubscribe re-registers every route on the current connection.
//
// It exists for the transport that does not replay subscriptions itself. A
// go-mqtt client does — it replays its whole subscription set after a
// reconnect, options and all — so a consumer on the shipped adapter never
// needs this, and calling it anyway is harmless: a repeat SUBSCRIBE on the
// same filter is a legal request the broker answers by replacing the
// subscription, not by adding one.
//
// It is not harmless in one respect worth naming, and it is the same respect
// a transport's own replay is not: a fresh subscription makes the broker
// replay retained messages on the matching topics. That is precisely why
// retained commands are dropped by default — see
// [CommandConfig.DeliverRetained] — and why turning them on makes every
// reconnect re-issue them.
//
// A router whose [CommandRouter.Start] failed is started now: the client
// replays only what the broker once acknowledged, so nothing else would
// bring the commands back.
//
// A router that was never started, or has been stopped, subscribes nothing
// and reports no error: a reconnect callback firing during boot or shutdown
// is ordinary, not a fault.
func (r *CommandRouter) Resubscribe(ctx context.Context) error {
	r.lifeMu.Lock()
	defer r.lifeMu.Unlock()

	r.mu.Lock()
	if !r.started || r.stopped {
		retry := r.startFailed && !r.stopped
		r.mu.Unlock()
		if !retry {
			return nil
		}
		if err := r.start(ctx); err != nil {
			return err
		}
		r.mu.Lock()
		r.startMadeUp = true
		r.mu.Unlock()
		return nil
	}
	subs := r.routeSubsLocked()
	r.mu.Unlock()

	var errs []error
	for _, s := range subs {
		if err := r.subscribe(ctx, s); err != nil {
			errs = append(errs, fmt.Errorf("publisher: resubscribe %s: %w", s.filter, err))
		}
	}
	return errors.Join(errs...)
}

// Stop unsubscribes every route and drains the handlers already accepted.
//
// The two halves answer different questions. No delivery is accepted after
// Stop is entered — the gate is set before the first unsubscribe, because a
// broker delivers whatever was already in flight and a command arriving
// during shutdown would run against half-torn-down dependencies. And the
// boundary is exact in both directions: a delivery whose gate check passed
// before Stop entered is accepted rather than discarded, because the check
// and the enqueue happen under one lock Stop must take. Without that,
// roughly one in four thousand deliveries racing a Stop was dropped with a
// `dropped_after_close` warning.
//
// Accepted commands are drained on a budget, [CommandConfig.StopDrain]
// (default [DefaultCommandStopDrain]), measured on its own clock and not
// on ctx: queued commands keep starting until the budget runs out, so an
// ordinary shutdown still runs the last command of a session. What has not
// started by then is discarded, counted in [CommandRouter.Dropped] and
// logged once as `publisher.command.stop_discarded`, because a backlog a
// peer built must not hold a shutdown for as long as its handlers take. The
// context of a handler still running is cancelled then, and one that does
// not return within another second is left behind: Stop names its topic in
// an [ErrHandlerRunning]. A negative StopDrain drains without a budget and
// waits for every handler.
//
// The unsubscribes run beside the drain and do not run on ctx itself but on
// its values with the cancellation dropped, bounded to a few seconds: a
// shutdown context has usually ended by the time Stop runs, and an
// unsubscribe on an ended context leaves the filter registered on the client,
// which subscribes it again on every reconnect.
//
// A deadline of ctx that has not passed yet bounds both, if it is the
// earlier one.
//
// Never call Stop from a [CommandHandler]: it waits for the handlers to
// return, the calling one included, and blocks forever. A handler that
// decides to stop the router starts a goroutine that calls Stop.
//
// Safe on a router that was never started, and safe to call twice: a
// shutdown path reached from two places is the normal case, not a bug to
// punish with a panic.
func (r *CommandRouter) Stop(ctx context.Context) error {
	r.lifeMu.Lock()
	defer r.lifeMu.Unlock()

	r.mu.Lock()
	if r.stopped {
		r.mu.Unlock()
		return nil
	}
	// Set before the first unsubscribe: an in-flight delivery must not
	// find an open gate.
	r.stopped = true
	filters := r.leftover
	if r.started {
		filters = r.routeFiltersLocked()
	}
	pool, endJobs := r.pool, r.endJobs
	r.pool = nil
	r.mu.Unlock()
	if endJobs == nil { // never started
		endJobs = func() {}
	}
	defer endJobs()

	// Not on ctx: a shutdown context has usually ended by now, and the
	// filters must come off the client all the same.
	tctx, cancel := teardownContext(ctx)
	defer cancel()
	drain := r.cfg.StopDrain
	if deadline, ok := ctx.Deadline(); ok && ctx.Err() == nil {
		left := time.Until(deadline)
		if drain < 0 || left < drain {
			drain = max(left, 0)
		}
		if left < teardownTimeout {
			var cut context.CancelFunc
			tctx, cut = context.WithDeadline(tctx, deadline)
			defer cut()
		}
	}
	// Beside the drain rather than before it: the gate is closed already,
	// and a broker that stalls must not use up the time the commands have.
	unsubscribed := make(chan []error, 1)
	go func() {
		var errs []error
		for _, f := range filters {
			if err := r.tr.Unsubscribe(tctx, f); err != nil {
				errs = append(errs, fmt.Errorf("publisher: unsubscribe %s: %w", f, err))
			}
		}
		unsubscribed <- errs
	}()
	// Outside r.mu: a handler may call the router's non-blocking methods
	// (Route, Claims, Filters, Dropped) while this waits for it.
	n, running := pool.closeWithin(drain, endJobs)
	if n > 0 {
		r.log.Warn("publisher.command.stop_discarded",
			slog.Int("commands", n), slog.Duration("drain", drain))
	}
	errs := <-unsubscribed
	for _, t := range running {
		errs = append(errs, fmt.Errorf("%w: %s", ErrHandlerRunning, peerText(t)))
	}
	return errors.Join(errs...)
}

// WaitIdle blocks until every command accepted before this call has run.
//
// A test barrier, and it is exported because the barrier is not reachable
// from outside the package any other way: handlers run off the caller's
// goroutine, so a consumer's own test that delivers a message and then
// asserts on its fake sink is racing the router. Production code does not
// need it — commands are fire-and-forget by design, and shutdown is
// [CommandRouter.Stop]'s job.
//
// A no-op on a router that has not started or has stopped: there is
// nothing accepted to wait for.
//
// Never call it from a [CommandHandler]: the barrier queues behind the
// calling handler on its own worker and waits for it, so it blocks forever.
func (r *CommandRouter) WaitIdle() {
	r.mu.Lock()
	pool := r.pool
	r.mu.Unlock()
	pool.flush()
}

// Route reports which registered filter claims topic, and what its wildcards
// matched.
//
// The router's own decision, exposed: a consumer building a conformance
// check, or an operator diagnosing why a button does nothing, needs to ask
// "who would get this?" without publishing anything. ok is false for a topic
// no route claims.
//
// With an accepted overlapping pair (see [CommandRouter.Handle]) several
// routes can match, and this reports the one that would actually run — the
// most specific. It is therefore still the question worth asking: who would
// get this, not who matches.
func (r *CommandRouter) Route(topic string) (cmd Command, ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	cmd, _, ok = r.resolveLocked(topic)
	return cmd, ok
}

// Claims reports whether any registered route matches topic — the one-bit
// form of [CommandRouter.Route], and what [CommandRouter.CheckDisjoint] is
// built from.
func (r *CommandRouter) Claims(topic string) bool {
	_, ok := r.Route(topic)
	return ok
}

// CheckDisjoint fails when any of topics would be delivered back into this
// router's own handlers.
//
// What it costs to skip this guard: a consumer subscribes to its command
// topics and publishes its state topics on the same broker, usually on the
// same connection. The broker has no notion of "my own message": it fans
// every publish out to every matching subscription, including the
// publisher's, with the retain flag clear unless the subscription asked for
// Retain As Published (MQTT 3.1.1 and 5.0 §3.3.1.3). So a state topic that any
// command filter matches is not a cosmetic overlap — it is the consumer
// issuing itself a command every time it reports state.
//
// A "program" entity whose state is mirrored onto the topic its trigger
// command arrives on is the case in full: every state publish runs the
// program, on every boot and every rediscovery, for deactivated programs
// too. The retain-flag check that would normally save a handler does not
// fire, because the echo is live traffic, and nothing but the running
// programs shows it.
//
// Run every topic the consumer publishes past this — state, availability,
// attributes, the birth topic — once, at boot, and fail the boot. The
// returned error wraps [ErrStateCommandCollision] and names each colliding
// pair; all collisions are reported, not just the first, because a
// consumer that has one usually has a family of them.
//
// It does not, and cannot, prove the converse: a command topic no handler
// claims is [CommandRouter.Route]'s question, and an overlap with some other
// process's tree is nobody's.
func (r *CommandRouter) CheckDisjoint(topics ...string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	var errs []error
	for _, t := range topics {
		if t == "" {
			continue
		}
		for i := range r.routes {
			if matchFilter(r.routes[i].parts, t) {
				errs = append(errs, fmt.Errorf("%w: %q matches %q",
					ErrStateCommandCollision, t, r.routes[i].filter))
			}
		}
	}
	return errors.Join(errs...)
}

// routeSub is one route's subscription as the subscribe path needs it: the
// filter to ask for and the identifier to ask for it under.
type routeSub struct {
	filter string
	subID  uint32
}

// assignSubscriptionIDsLocked gives every route an identifier when the
// router is attributing, and none when it is not. Callers hold r.mu.
//
// None when it is not, deliberately: a router with disjoint routes has
// nothing to attribute, and stamping anyway would change what goes on the
// wire for every existing consumer — including onto brokers that answer a
// Subscription Identifier with a SUBACK failure, turning a Start that
// worked in v0.27.0 into one that does not.
//
// Identifiers are assigned once and kept, so a Resubscribe replays the
// subscription the broker forgot under the identifier the router still
// attributes to.
func (r *CommandRouter) assignSubscriptionIDsLocked() ([]routeSub, error) {
	if !r.attributed {
		return r.routeSubsLocked(), nil
	}
	for i := range r.routes {
		if r.routes[i].subID != 0 {
			continue
		}
		id, ok := allocateSubscriptionID(&nextSubscriptionID)
		if !ok {
			return nil, fmt.Errorf("%w: the process has allocated all %d MQTT 5.0 subscription identifiers",
				ErrAttributionUnavailable, MaxSubscriptionID)
		}
		r.routes[i].subID = id
	}
	return r.routeSubsLocked(), nil
}

// subscribe registers one route's subscription.
//
// Three forms, in a fixed order of preference. An attributing router uses
// [AttributingSubscriber] and nothing else — a failure there is not retried
// unattributed, because the routes were accepted on the promise that it
// works. Otherwise the No Local form is preferred when the transport offers
// it (see [NoLocalSubscriber]), and a plain Subscribe is the floor — and
// the only form for a shared subscription (`$share/<group>/<filter>`),
// where MQTT 5.0 forbids No Local [MQTT-3.8.3-4]: such a route relies on
// [CommandRouter.CheckDisjoint] alone against echoes.
func (r *CommandRouter) subscribe(ctx context.Context, s routeSub) error {
	// The subscribe context deliberately does not reach the handler: a
	// command's context derives from [CommandConfig.Lifecycle], because
	// Start's ctx may be a config reload's and die when the reload
	// returns. See the note on that field.
	handler := func(topic string, payload []byte, retained bool) { //nolint:contextcheck // see above
		r.deliver(s.filter, topic, payload, retained)
	}
	if s.subID != 0 {
		err := r.attributor.SubscribeAttributed(ctx, s.filter, r.qos, s.subID, handler)
		if err != nil {
			// Named here rather than at the call site because this is the
			// v5-capable-adapter-on-a-v3.1.1-broker case, and the caller
			// only sees a subscribe that failed.
			return fmt.Errorf("%w: identifier %d refused, and overlapping routes were accepted on the "+
				"promise it would be honoured: %w", ErrAttributionUnavailable, s.subID, err)
		}
		return nil
	}
	if _, shared := splitShared(s.filter); shared {
		// No Local on a shared subscription is a protocol error
		// [MQTT-3.8.3-4], and go-mqtt refuses to encode it; such a route
		// has CheckDisjoint as its only echo guard.
		return r.tr.Subscribe(ctx, s.filter, r.qos, handler)
	}
	if nl, ok := r.tr.(NoLocalSubscriber); ok {
		return nl.SubscribeNoLocal(ctx, s.filter, r.qos, handler)
	}
	return r.tr.Subscribe(ctx, s.filter, r.qos, handler)
}

// deliver is the transport-facing handler for one subscription. It runs on
// the transport's read loop and must return promptly; everything it does
// beyond resolving the route is an enqueue.
//
// The shutdown gate and the enqueue are one atomic step against Stop — see
// the lock-order note on [CommandRouter] — so both run in [deliverLocked]
// under the route lock, released by a defer: go-mqtt contains a handler
// panic on its read loop, and a lock a panic left held would block every
// later delivery. Everything that can reach consumer code — the logger and
// [CommandConfig.OnUnroutable] — runs here, after the lock is released.
func (r *CommandRouter) deliver(filter, topic string, payload []byte, retained bool) {
	out := r.deliverLocked(filter, topic, payload, retained)
	switch out.kind {
	case deliverAfterStop:
		if n, ok := r.afterStop.tick(); ok {
			r.log.Debug("publisher.command.after_stop", peerAttr("topic", topic), slog.Uint64("count", n))
		}
	case deliverSuperseded:
		if n, ok := r.superseded.tick(); ok {
			r.log.Debug("publisher.command.superseded",
				peerAttr("topic", topic), slog.String("filter", filter),
				slog.String("winner", out.winner), slog.Uint64("count", n))
		}
	case deliverUnroutable:
		// Nothing claims it. A shared broker carries traffic that is not
		// this consumer's, so this is a diagnostic rather than a
		// failure — and limited, because a peer can repeat it at line rate.
		if r.cfg.OnUnroutable != nil {
			r.cfg.OnUnroutable(topic, payload)
		}
		if n, ok := r.unroutable.tick(); ok {
			r.log.Warn("publisher.command.unroutable",
				peerAttr("topic", topic), slog.String("filter", filter), slog.Uint64("count", n))
		}
	case deliverRetainedDrop:
		if n, ok := r.retainedDrop.tick(); ok {
			r.log.Debug("publisher.command.retained_drop", peerAttr("topic", topic), slog.Uint64("count", n))
		}
	case deliverQueued:
		r.logPush(topic, out.push)
	}
}

// logPush reports what the pool did with one command.
func (r *CommandRouter) logPush(topic string, res pushResult) {
	switch {
	case res.closed:
		r.log.Warn("publisher.command.dropped_after_close", peerAttr("key", topic))
	case res.overflow:
		r.log.Warn("publisher.command.overflow",
			peerAttr("key", topic), slog.Int("depth", res.depth),
			slog.Uint64("dropped_total", r.dropped.Load()))
	case res.overflowEnded > 0:
		r.log.Warn("publisher.command.overflow_ended",
			peerAttr("key", topic), slog.Uint64("dropped", res.overflowEnded))
	}
	if res.backlog {
		r.log.Warn("publisher.command.backlog",
			peerAttr("key", topic), slog.Int("depth", res.depth))
	}
}

type deliverKind int

const (
	deliverAfterStop deliverKind = iota
	deliverSuperseded
	deliverUnroutable
	deliverRetainedDrop
	deliverQueued
)

type deliverOutcome struct {
	kind   deliverKind
	winner string
	push   pushResult
}

func (r *CommandRouter) deliverLocked(filter, topic string, payload []byte, retained bool) deliverOutcome {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopped || r.pool == nil {
		return deliverOutcome{kind: deliverAfterStop}
	}
	cmd, handler, ok := r.resolveLocked(topic)
	if ok && r.attributed && cmd.Filter != filter {
		// The copy arrived for a route that a more specific one outranks.
		// One published message produces one copy per matching
		// subscription; dropping the outranked copies is what keeps
		// "exactly one handler per message" true while letting the
		// overlap exist at all. Only reachable when the delivery is
		// attributable, which is why accepting the overlap required it.
		//
		// The winner's subscription is known to exist by the time this
		// copy can arrive, because the routes are registered most specific
		// first — see [CommandRouter.routeSubsLocked], which is where the
		// command this used to swallow during the subscribe window is
		// accounted for.
		return deliverOutcome{kind: deliverSuperseded, winner: cmd.Filter}
	}
	if !ok {
		return deliverOutcome{kind: deliverUnroutable}
	}
	if retained && !r.cfg.DeliverRetained {
		return deliverOutcome{kind: deliverRetainedDrop}
	}

	cmd.Payload = append([]byte(nil), payload...)
	cmd.Retained = retained
	cmd.Received = time.Now()
	// Keyed by topic, so two commands on one topic never reorder while
	// topics on other workers proceed in parallel.
	jobCtx := r.jobCtx
	res := r.pool.enqueue(topic, len(topic)+len(payload), func() {
		ctx, cancel := context.WithCancel(jobCtx)
		defer cancel()
		handler(ctx, cmd)
	})
	return deliverOutcome{kind: deliverQueued, push: res}
}

// Dropped reports how many commands the router refused because their
// worker's queue was full ([CommandConfig.MaxQueued],
// [CommandConfig.MaxQueuedBytes]), or discarded when Start failed or Stop's
// time ran out, over the router's whole life.
func (r *CommandRouter) Dropped() uint64 {
	return r.dropped.Load()
}

// resolveLocked finds the route that owns topic — the most specific one
// that matches it. Callers hold r.mu.
//
// Without an accepted overlap at most one route can match and the loop
// finds it. With one, several can, and the winner is the strictest claim;
// registration has already refused every pair with no strict winner, so the
// routes matching one topic form a chain and the maximum is unique.
//
// A winner picked per delivered COPY of a message, whose handler then runs
// for each copy, would run one command's handler N times. This function does
// not decide who gets a copy — [CommandRouter.deliver] does, by comparing
// the winner against the subscription the copy actually arrived for, and
// dropping the copy when they differ. The ordering answers "which route owns
// this topic", once per topic, instead of "which route should get this
// copy", once per copy. `a/b` outranks `a/b/#`, so an exactly-registered
// route fires. See [compareSpecificity].
func (r *CommandRouter) resolveLocked(topic string) (cmd Command, handler CommandHandler, ok bool) {
	best := -1
	var bestWild []string
	var bestRest string
	// Split once per delivery, bounded by the longest route, rather than
	// once per route: see [splitLevels].
	longest := 0
	for i := range r.routes {
		longest = max(longest, len(r.routes[i].parts))
	}
	tp := splitLevels(topic, longest)
	for i := range r.routes {
		wild, rest, matched := captureLevels(r.routes[i].parts, tp)
		if !matched {
			continue
		}
		if best >= 0 {
			if cmp, cmpOK := compareSpecificity(r.routes[i].parts, r.routes[best].parts); !cmpOK || cmp <= 0 {
				continue
			}
		}
		best, bestWild, bestRest = i, wild, rest
	}
	if best < 0 {
		return Command{}, nil, false
	}
	return Command{
		Topic:     topic,
		Filter:    r.routes[best].filter,
		Wildcards: bestWild,
		Remainder: bestRest,
	}, r.routes[best].handler, true
}

func (r *CommandRouter) routeFiltersLocked() []string {
	out := make([]string, 0, len(r.routes))
	for i := range r.routes {
		out = append(out, r.routes[i].filter)
	}
	return out
}

// routeSubsLocked lists the subscriptions to register, MOST SPECIFIC FIRST.
// Callers hold r.mu.
//
// The order is load-bearing. A copy is dropped when it arrived for a route
// that a more specific one outranks (see [CommandRouter.deliver]), and that
// verdict is taken against the REGISTERED route set — which, while the
// subscriptions are still going out one at a time, is not the set that
// exists on the broker. Registering the general shape first therefore opens
// a window in which the only subscription that exists is the one whose
// copies get dropped: a command published inside it runs no handler at all
// and leaves one Debug line. A transport that delivers after the first
// SUBSCRIBE and before the second shows it — the ordinary state of the wire
// during [CommandRouter.Start], and during a sequential
// [CommandRouter.Resubscribe] after a reconnect, which is a second in which
// a button press does nothing.
//
// Subscribing the winner first closes that window without any per-connection
// liveness bookkeeping, and closes it in the direction that cannot double: a
// copy can only arrive for an outranked route once that route's subscription
// exists, and by then the route that outranks it has been subscribed on the
// same connection and in the same order. The reverse window — the winner
// subscribed and the outranked route not yet — loses nothing, because the
// winner is the route that would have run anyway.
//
// It rests on one property of a transport that replays subscriptions of its
// own: the replay must follow the order they were registered in. go-mqtt's
// does — it walks its subscription slice in registration order and writes
// every SUBSCRIBE without waiting for the SUBACKs, so the broker sees them in
// that order on one stream.
//
// The ordering key is the sum of a filter's per-level ranks over a width that
// covers every route, which is a total order consistent with the partial one
// [compareSpecificity] decides: a filter that dominates another is at least
// as strict at every level and stricter at one, so its sum is strictly
// greater. Ties keep registration order; between disjoint routes the order
// does not matter.
func (r *CommandRouter) routeSubsLocked() []routeSub {
	width := 1
	for i := range r.routes {
		if n := len(r.routes[i].parts); n >= width {
			width = n + 1
		}
	}
	order := make([]int, len(r.routes))
	score := make([]int, len(r.routes))
	for i := range r.routes {
		order[i] = i
		score[i] = specificityScore(r.routes[i].parts, width)
	}
	sort.SliceStable(order, func(a, b int) bool { return score[order[a]] > score[order[b]] })

	out := make([]routeSub, 0, len(r.routes))
	for _, i := range order {
		out = append(out, routeSub{filter: r.routes[i].filter, subID: r.routes[i].subID})
	}
	return out
}

// specificityScore totals a pre-split filter's per-level ranks across width
// levels, which must cover the longest filter being compared.
//
// A total order that agrees with [compareSpecificity]'s dominance test, and
// only useful because of that agreement: dominance is what registration
// enforces and what delivery resolves by, while a sort needs a key. Past its
// own last level a filter still has a rank — [rankEnd], or [rankRemainder]
// once a `#` has been seen — so the levels beyond the shorter filter are
// counted rather than skipped, which is exactly where `a/b` beats `a/b/#`.
func specificityScore(parts []string, width int) int {
	total := 0
	for i := range width {
		total += levelRank(parts, i)
	}
	return total
}

// Level ranks, loosest to strictest. They are the whole specificity rule:
// a filter is more specific than another when it is at least as strict at
// every level and strictly stricter at one.
const (
	// rankRemainder is `#`, and every level after it — a filter that has
	// given up on the rest of the topic.
	rankRemainder = 0
	// rankSingle is `+`: one level, any value.
	rankSingle = 1
	// rankLiteral is a named level.
	rankLiteral = 2
	// rankEnd is past the last level of a filter that does NOT end in `#`, and
	// it outranks everything: such a filter matches topics of exactly its own
	// depth and nothing longer. Without this rank the shorter filter would be
	// the weaker one, `a/b` would lose to `a/b/#`, and an exactly-registered
	// route would never fire.
	rankEnd = 3
)

// levelRank ranks position i of a pre-split filter.
func levelRank(parts []string, i int) int {
	for j := 0; j <= i && j < len(parts); j++ {
		if parts[j] == "#" {
			return rankRemainder
		}
	}
	if i >= len(parts) {
		return rankEnd
	}
	if parts[i] == "+" {
		return rankSingle
	}
	return rankLiteral
}

// compareSpecificity orders two pre-split filters by how narrow a claim
// they make: +1 when a is strictly more specific, -1 when b is, 0 when
// their claims are equally strong at every level. ok is false when neither
// outranks the other — each is stricter somewhere the other is looser — and
// such a pair has no winner for the topics it shares.
//
// It is a dominance test over the per-level ranks rather than a score,
// because a score has to weigh a literal in one level against a literal in
// another and there is no defensible exchange rate: `a/+/c` and `a/b/+`
// both claim `a/b/c`, with one literal each, and any total order over them
// is arbitrary. Dominance says so instead, and [CommandRouter.Handle]
// refuses the pair.
//
// Dominance is transitive, which is what lets [CommandRouter.resolveLocked]
// run a tournament: the routes matching one topic are pairwise comparable
// (registration refused the rest), so they form a chain with one maximum.
func compareSpecificity(a, b []string) (int, bool) {
	n := max(len(b), len(a))
	aStricter, bStricter := false, false
	for i := range n {
		ra, rb := levelRank(a, i), levelRank(b, i)
		switch {
		case ra > rb:
			aStricter = true
		case rb > ra:
			bStricter = true
		}
	}
	switch {
	case aStricter && bStricter:
		return 0, false
	case aStricter:
		return 1, true
	case bStricter:
		return -1, true
	default:
		return 0, true
	}
}

// sharedPrefix introduces a shared subscription, MQTT 5.0 §4.8.2.
const sharedPrefix = "$share/"

// splitShared decides whether filter is a well-formed shared subscription
// and, if so, returns the filter that actually takes part in matching.
//
// Well-formed means the three levels §4.8.2 requires: the literal
// `$share`, a non-empty ShareName carrying neither `+` nor `#` (a `/`
// cannot occur in one — it terminates it), and a non-empty topic filter
// after it. Anything else is not a shared subscription and is the ordinary
// literal filter it looks like on the wire, which is what keeps the literal
// filter `$share` matching the literal topic `$share`.
func splitShared(filter string) (wrapped string, ok bool) {
	rest, found := strings.CutPrefix(filter, sharedPrefix)
	if !found {
		return "", false
	}
	shareName, wrapped, found := strings.Cut(rest, "/")
	if !found || shareName == "" || wrapped == "" || strings.ContainsAny(shareName, "+#") {
		return "", false
	}
	return wrapped, true
}

// filterParts splits filter into the levels that take part in matching.
//
// For a shared subscription that is the wrapped filter alone: a PUBLISH
// carries the real topic and never the `$share/{ShareName}/` prefix
// (§4.8.2), so the prefix is structural and matching it would match
// nothing. Registration, matching and the overlap check all go through
// this, which is what keeps a shared route's overlap with a plain one
// visible.
func filterParts(filter string) []string {
	if wrapped, ok := splitShared(filter); ok {
		filter = wrapped
	}
	return strings.Split(filter, "/")
}

// ValidateFilter reports whether filter is a topic filter MQTT permits.
//
// Checked at registration rather than left to the broker, because a broker's
// answer to a malformed filter is a SUBACK failure code and where that
// surfaces is the transport's business, not this package's. The shipped
// go-mqtt adapter does surface it — go-mqtt returns a *ReasonError for a
// rejected SUBACK, and only the GRANTED QoS is dropped, so
// [CommandRouter.Start] fails visibly — but a [Transport] is free to swallow
// it, and then the only symptom is a route that never fires. Checking here
// makes the answer the same on every transport, and makes it an error at the
// composition root rather than at boot. The rules are §4.7: a filter is
// non-empty, no longer than 65535 bytes, valid UTF-8 without U+0000 (MQTT
// 5.0 §1.5.4), `+` occupies a whole level, and `#` occupies a whole level
// and is the last one.
//
// A filter starting with `$share/` is additionally held to §4.8.2's
// structure — `$share/{ShareName}/{filter}` with a non-empty ShareName
// carrying no wildcard — and its wrapped filter is then validated exactly
// like a standalone one.
//
// The rule set is deliberately the same one go-mqtt's
// protocol.ValidateTopicFilter enforces, because a filter this module
// accepts and go-mqtt routes differently is a silent routing failure. A
// malformed `$share` filter accepted here as ordinary literal levels, say,
// would be a route that can never fire, with nothing to show for it but a
// `publisher.command.unroutable` warning per command.
//
// A filter with `#` before its last level is refused here, and
// [MatchFilter], which is reachable with any string, matches nothing with
// it, as go-mqtt's matcher does (v1.9.1, protocol/topic.go:109-113). See
// [captureFilter].
func ValidateFilter(filter string) error {
	if filter == "" {
		return fmt.Errorf("%w: empty", ErrInvalidFilter)
	}
	if len(filter) > 65535 {
		return fmt.Errorf("%w: longer than an MQTT topic may be", ErrInvalidFilter)
	}
	if !utf8.ValidString(filter) {
		return fmt.Errorf("%w: %q is not valid UTF-8", ErrInvalidFilter, filter)
	}
	if strings.ContainsRune(filter, 0) {
		return fmt.Errorf("%w: %q contains U+0000", ErrInvalidFilter, filter)
	}
	if rest, found := strings.CutPrefix(filter, sharedPrefix); found {
		shareName, wrapped, split := strings.Cut(rest, "/")
		switch {
		case !split:
			return fmt.Errorf("%w: %q must be $share/{ShareName}/{filter}", ErrInvalidFilter, filter)
		case shareName == "":
			return fmt.Errorf("%w: %q has an empty ShareName", ErrInvalidFilter, filter)
		case strings.ContainsAny(shareName, "+#"):
			return fmt.Errorf("%w: %q has a wildcard in its ShareName", ErrInvalidFilter, filter)
		case wrapped == "":
			return fmt.Errorf("%w: %q wraps an empty topic filter", ErrInvalidFilter, filter)
		}
		return validateFilterLevels(filter, wrapped)
	}
	return validateFilterLevels(filter, filter)
}

// validateFilterLevels enforces MQTT's wildcard placement on the matchable
// part of a filter, naming the whole filter in the error so an operator
// reading a log sees what they registered.
func validateFilterLevels(filter, matchable string) error {
	parts := strings.Split(matchable, "/")
	for i, p := range parts {
		switch {
		case p == "+" || p == "#":
			if p == "#" && i != len(parts)-1 {
				return fmt.Errorf("%w: %q has `#` before the last level", ErrInvalidFilter, filter)
			}
		case strings.ContainsAny(p, "+#"):
			return fmt.Errorf("%w: %q has a wildcard sharing a level", ErrInvalidFilter, filter)
		}
	}
	return nil
}

// MatchFilter reports whether topic matches the MQTT topic filter filter.
//
// Exported because the disjointness invariant is checkable outside a running
// router — a consumer's own test comparing a rendered discovery config's
// state topics against the filters it intends to subscribe should not have
// to build a router or a matcher of its own.
//
// `+` matches exactly one level, `#` matches the remainder including zero
// levels, so `a/#` matches `a`. Neither wildcard matches a topic beginning
// with `$`, per §4.7.2, which is what keeps a broad filter off `$SYS`.
//
// A shared-subscription filter (`$share/{ShareName}/{filter}`, §4.8.2)
// matches against the topic a PUBLISH actually carries, which is the real
// topic and never carries the prefix: the `$share/{ShareName}/` levels are
// stripped and only the wrapped filter matches, so
// MatchFilter("$share/grp/sensors/+", "sensors/temp") is true. Treated as
// literal levels, a shared subscription would route nothing at all while
// go-mqtt delivers on it. See [ValidateFilter].
func MatchFilter(filter, topic string) bool {
	return matchFilter(filterParts(filter), topic)
}

func matchFilter(parts []string, topic string) bool {
	_, _, ok := captureFilter(parts, topic)
	return ok
}

// captureFilter matches topic against a pre-split filter and returns what
// the wildcards took.
func captureFilter(parts []string, topic string) (wildcards []string, remainder string, ok bool) {
	return captureLevels(parts, splitLevels(topic, len(parts)))
}

// splitLevels splits topic into at most maxParts+1 levels, the last one
// holding whatever follows unsplit. A filter of at most maxParts levels
// matches the result exactly as it matches the full split: a literal or
// `+` level reads one of the first maxParts levels, a filter without `#`
// needs as many levels as it has and so cannot match the longer result,
// and `#` takes the rest joined. The bound is what keeps a topic of tens of
// thousands of levels, which any publisher on a `#` route can send, from
// costing a slice of that many strings per route and message.
func splitLevels(topic string, maxParts int) []string {
	return strings.SplitN(topic, "/", maxParts+1)
}

// captureLevels is [captureFilter] over a topic already split by
// [splitLevels] with a bound at least len(parts).
func captureLevels(parts, tp []string) (wildcards []string, remainder string, ok bool) {
	if len(tp) > 0 && strings.HasPrefix(tp[0], "$") && len(parts) > 0 &&
		(parts[0] == "+" || parts[0] == "#") {
		// §4.7.2: a wildcard at the first level must not reach the
		// broker's own `$SYS` tree.
		return nil, "", false
	}
	for i, f := range parts {
		if f == "#" {
			// §4.7.1.2: `#` must be the last level of the filter. An
			// exported matcher is reachable with any string, including one
			// no [ValidateFilter] ever saw, and "matches nothing" is the
			// only safe answer for a filter a broker would reject outright
			// -- treating `a/#/b` as `a/#` would silently widen a
			// subscription the consumer believes is narrow.
			if i != len(parts)-1 {
				return nil, "", false
			}
			return wildcards, strings.Join(tp[i:], "/"), true
		}
		if i >= len(tp) {
			return nil, "", false
		}
		if f == "+" {
			wildcards = append(wildcards, tp[i])
			continue
		}
		if f != tp[i] {
			return nil, "", false
		}
	}
	if len(parts) != len(tp) {
		return nil, "", false
	}
	return wildcards, "", true
}

// filtersOverlap reports whether some topic matches both pre-split filters.
//
// Decided structurally rather than by enumerating topics, because the point
// is to catch the overlap at registration — before any topic exists that
// would demonstrate it. A collision (a seven-level all-wildcard filter
// against a seven-level filter with one literal) is invisible to any check
// that only looks at the filters it happens to have seen traffic for.
func filtersOverlap(a, b []string) bool {
	for {
		switch {
		case len(a) == 0 && len(b) == 0:
			return true
		case len(a) == 0:
			return len(b) == 1 && b[0] == "#"
		case len(b) == 0:
			return len(a) == 1 && a[0] == "#"
		case a[0] == "#" || b[0] == "#":
			return true
		case a[0] != "+" && b[0] != "+" && a[0] != b[0]:
			return false
		}
		a, b = a[1:], b[1:]
	}
}

// commandTopicKeys are the discovery keys that name a topic Home Assistant
// publishes TO and this consumer must therefore subscribe, but whose name
// does not end in `command_topic`.
//
// Two of them, and they are the reason the extraction is a table plus a
// suffix rule rather than a suffix rule alone: `cover.set_position_topic`
// and `vacuum.set_fan_speed_topic` are command topics with a different
// naming convention, and a consumer deriving its subscriptions from the
// suffix alone ships a cover whose position slider does nothing.
var commandTopicKeys = map[string]bool{
	"command_topic":       true,
	"set_position_topic":  true,
	"set_fan_speed_topic": true,
}

// CommandTopics lists the topics a component tells Home Assistant to publish
// commands to, sorted and deduplicated.
//
// Read out of the component's own rendered JSON rather than off its fields,
// because the fields are the point: a climate entity or a light names around
// ten command topics ([discovery.ClimateFields],
// [discovery.LightBasicFields]), and the set grows with the catalog. A
// consumer subscribing what it thinks it advertises, rather than what it
// actually advertises, is how a `light` gets an effect selector that
// silently does nothing — and that list is regenerated from the catalog, not
// maintained here.
//
// The classification is `command_topic`, any key ending in
// `_command_topic`, and the two exceptions in the paragraph above.
func CommandTopics(comp discovery.Component) ([]string, error) {
	body, err := componentBody(comp)
	if err != nil {
		return nil, err
	}
	return topicsOfKind(body, true), nil
}

// StateTopics lists the topics a component tells Home Assistant to read
// from, sorted and deduplicated — every `*_topic` key that is not a command
// topic, availability and JSON attributes included.
//
// It is the other half of [CommandRouter.CheckDisjoint]'s input, and it is
// deliberately generous: availability and attribute topics are published by
// this consumer just like state is, so a command filter matching one of them
// is the same self-inflicted write, just harder to spot.
func StateTopics(comp discovery.Component) ([]string, error) {
	body, err := componentBody(comp)
	if err != nil {
		return nil, err
	}
	return topicsOfKind(body, false), nil
}

// BundleCommandTopics lists every command topic a device document
// advertises, across all its components, sorted and deduplicated.
//
// The shape a consumer actually has at boot: it renders one bundle per
// device, and wants the subscription set for the fleet. Deduplicated because
// two components of one device legitimately share a command topic — a
// climate entity's mode and a select mirroring it, say.
func BundleCommandTopics(b *discovery.Bundle) ([]string, error) {
	return bundleTopics(b, true)
}

// BundleStateTopics lists every non-command topic a device document
// advertises. Pass it to [CommandRouter.CheckDisjoint] at boot; see there
// for what it buys.
func BundleStateTopics(b *discovery.Bundle) ([]string, error) {
	return bundleTopics(b, false)
}

func bundleTopics(b *discovery.Bundle, command bool) ([]string, error) {
	if b == nil {
		return nil, nil
	}
	seen := map[string]bool{}
	for _, key := range b.Keys() {
		body, err := componentBody(b.Components[key])
		if err != nil {
			return nil, fmt.Errorf("publisher: component %s: %w", key, err)
		}
		for _, t := range topicsOfKind(body, command) {
			seen[t] = true
		}
	}
	out := make([]string, 0, len(seen))
	for t := range seen {
		out = append(out, t)
	}
	sort.Strings(out)
	return out, nil
}

// componentBody renders a component to the generic map the key rules run
// over. It goes through the component's own MarshalJSON so the typed keys,
// the per-platform Fields struct and Extra are all flattened exactly as they
// will be on the wire — the whole point being to read what is advertised,
// not what a second implementation believes is.
func componentBody(comp discovery.Component) (map[string]any, error) {
	raw, err := json.Marshal(comp)
	if err != nil {
		return nil, fmt.Errorf("publisher: encode component: %w", err)
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, fmt.Errorf("publisher: decode component: %w", err)
	}
	return body, nil
}

// topicsOfKind picks the string-valued topic keys of one kind out of a
// rendered component body.
func topicsOfKind(body map[string]any, command bool) []string {
	out := make([]string, 0, 4)
	seen := map[string]bool{}
	add := func(s string) {
		if s == "" || seen[s] {
			return
		}
		seen[s] = true
		out = append(out, s)
	}
	for key, v := range body {
		// `availability` is a LIST of objects, each with its own "topic",
		// and it is the only form this module's discovery pipeline
		// produces. A walk over the top level alone therefore finds every
		// state topic and no availability topic -- so a consumer following
		// [StateTopics]'s documented use, checking its writing surface for
		// collisions, would miss exactly the echo that fires on every
		// availability flip.
		if !command && key == "availability" {
			entries, isList := v.([]any)
			if !isList {
				continue
			}
			for _, e := range entries {
				entry, isMap := e.(map[string]any)
				if !isMap {
					continue
				}
				if t, isString := entry["topic"].(string); isString {
					add(t)
				}
			}
			continue
		}
		if !isTopicKey(key) {
			continue
		}
		if isCommandTopicKey(key) != command {
			continue
		}
		if s, isString := v.(string); isString {
			add(s)
		}
	}
	sort.Strings(out)
	return out
}

func isTopicKey(key string) bool {
	return key == "topic" || strings.HasSuffix(key, "_topic")
}

func isCommandTopicKey(key string) bool {
	return commandTopicKeys[key] || strings.HasSuffix(key, "_command_topic")
}
