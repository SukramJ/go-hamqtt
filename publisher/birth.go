// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.
// core citations: 2026.12.3 (Home Assistant; TestCoreCitationsArePinned)

package publisher

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"sukramj.dev/go-hamqtt/discovery"
)

// BirthPayload and DeathPayload are what Home Assistant publishes on its own
// lifecycle topic: "online" once the MQTT integration has booted, "offline"
// before it disconnects. A consumer's own availability topic carries the
// same two words, which is why [discovery.PayloadOnline] and
// [discovery.PayloadOffline] are reused rather than spelled again here.
const (
	BirthPayload = discovery.PayloadOnline
	DeathPayload = discovery.PayloadOffline
)

// DefaultBirthTopic is where Home Assistant announces its own lifecycle
// unless its operator configured otherwise: `homeassistant/status`, whatever
// the discovery prefix (core components/mqtt/const.py:286-287 at
// 2026.12.3). [Config.BirthTopic] defaults to it.
const DefaultBirthTopic = "homeassistant/status"

// ErrRuntimeClosed is returned by [Runtime.WatchBirth] after
// [Runtime.Close]: the birth worker is gone, and a watch that subscribed
// anyway would drop every birth.
var ErrRuntimeClosed = errors.New("publisher: runtime closed")

// BirthTopic is `<prefix>/status`: Home Assistant's birth topic when its
// discovery prefix is the default, and only then — core derives its
// default birth topic from the constant default prefix, not from the
// configured one (see [DefaultBirthTopic]). [Runtime.WatchBirth] listens on
// [Config.BirthTopic] instead.
//
// It shares the discovery root with the config topics but not their grammar:
// this is Home Assistant's topic, not a `.../config` entry, so it is built
// from the prefix directly and [ParseConfigTopic] deliberately does not
// match it. A consumer's OWN availability topic does not belong here, at
// `<prefix>/status/lwt` say: that is Home Assistant's tree.
//
// Deprecated: under a non-default discovery prefix this is not where Home
// Assistant announces itself. A consumer that subscribes to the birth
// message itself takes the topic the runtime watches from
// [Runtime.BirthTopic].
func BirthTopic(prefix string) string { return topicPrefix(prefix) + "status" }

// BirthTopic is the topic [Runtime.WatchBirth] listens on: the resolved
// [Config.BirthTopic], [DefaultBirthTopic] unless the consumer set one,
// whatever the discovery prefix. A consumer that subscribes to Home
// Assistant's birth message on its own subscribes here, so the two agree.
func (r *Runtime) BirthTopic() string { return r.cfg.BirthTopic }

// Will is the Last Will a consumer must configure on its MQTT connection for
// its availability policy to mean anything.
//
// Returned as data rather than applied, because the will is part of CONNECT
// and therefore belongs to the client the consumer builds, which this runtime
// deliberately cannot reach. Handing it over as a value is what lets the two
// halves agree by construction: the same topic and the same two payloads that
// [Runtime.AnnounceOnline] and [Runtime.AnnounceOffline] use.
//
// That agreement is the point. With a will whose topic no published entity
// references, the broker writes "offline" on a hard crash and every entity
// in Home Assistant stays available, showing the last value it saw. A will
// nobody reads is indistinguishable from no will at all.
type Will struct {
	// Topic is [Config.StatusTopic].
	Topic string
	// Payload is [DeathPayload]. The broker publishes it when the
	// connection drops without a clean DISCONNECT.
	Payload []byte
	// QoS is [Config.QoS], resolved to the wire byte an MQTT client takes.
	QoS byte
	// Retain is always true: an availability marker that is not retained
	// tells nothing to a Home Assistant that subscribes after the crash,
	// which is exactly when it needs to be told.
	Retain bool
}

// Will returns the Last Will this runtime's availability policy assumes.
// An empty [Config.StatusTopic] yields the zero Will and
// [ErrNoStatusTopic], so a consumer cannot silently connect without one.
//
// Under a [topic.SmartHomeLayout] the payload is [ConnectedPayloadDown],
// `0` on `<name>/connected` (spec §3.1).
func (r *Runtime) Will() (Will, error) {
	if r.cfg.StatusTopic == "" {
		return Will{}, ErrNoStatusTopic
	}
	return Will{
		Topic:   r.cfg.StatusTopic,
		Payload: []byte(r.deathPayload()),
		QoS:     r.qos,
		Retain:  true,
	}, nil
}

// ConnectedPayloadDown is the `<name>/connected` payload of an instance that
// is not running: the Last Will, and the explicit marker on graceful stop.
const ConnectedPayloadDown = "0"

// ErrNotSmartHome is returned by [Runtime.SetConnected] on a runtime whose
// [Config.Layout] is not a [topic.SmartHomeLayout]: its status topic carries
// online/offline, which has no level between the two.
var ErrNotSmartHome = errors.New("publisher: Config.Layout is not a topic.SmartHomeLayout")

// ErrConnectedLevel is returned by [Runtime.SetConnected] for a level other
// than [discovery.ConnectedBroker] or [discovery.ConnectedOperational].
// Level 0 is the will's and [Runtime.AnnounceOffline]'s.
var ErrConnectedLevel = errors.New("publisher: connected level must be 1 or 2")

func (r *Runtime) deathPayload() string {
	if r.smartHome {
		return ConnectedPayloadDown
	}
	return DeathPayload
}

// SetConnected moves `<name>/connected` between [discovery.ConnectedBroker]
// — the broker is reachable, the hardware or upstream service is not — and
// [discovery.ConnectedOperational], and reports whether that was a
// transition. A transition is published retained and logged (spec §3.1 and
// §11); a repeat of the current level publishes nothing.
//
// The level is remembered, so [Runtime.AnnounceOnline] republishes it on
// every (re)connect as the spec requires. Only this Runtime remembers it: a
// consumer that builds a new one per connection sets the level again on each.
// It starts at [discovery.ConnectedBroker]: until the consumer says its upstream is
// usable, nothing claims it is, and entities stay unavailable rather than
// showing values nobody is refreshing.
//
// A failed publish keeps the new level: the next announce sends it, and so
// does the next SetConnected of the same level, which then reports true.
func (r *Runtime) SetConnected(ctx context.Context, level int) (bool, error) {
	if !r.smartHome {
		return false, ErrNotSmartHome
	}
	if level != discovery.ConnectedBroker && level != discovery.ConnectedOperational {
		return false, fmt.Errorf("%w, got %d", ErrConnectedLevel, level)
	}
	r.mu.Lock()
	previous := r.connected
	r.connected = level
	unsent := r.connectedUnsent
	r.mu.Unlock()
	if previous == level && !unsent {
		return false, nil
	}
	if previous != level {
		r.log.Info("publisher.connected",
			slog.Int("from", previous), slog.Int("to", level))
	}
	return true, r.announceLevel(ctx)
}

// announceLevel publishes the current level, and again when it changed
// meanwhile: two callers may reach the broker in either order, and the last
// write has to carry the current level.
func (r *Runtime) announceLevel(ctx context.Context) error {
	for {
		level := r.Connected()
		err := r.announce(ctx, strconv.Itoa(level))
		r.mu.Lock()
		current := r.connected == level
		if err != nil || current {
			r.connectedUnsent = err != nil
			r.mu.Unlock()
			return err
		}
		r.mu.Unlock()
	}
}

// Connected is the level [Runtime.AnnounceOnline] publishes under a
// [topic.SmartHomeLayout]. It is meaningless on any other runtime.
func (r *Runtime) Connected() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.connected
}

// AnnounceOnline publishes the retained "online" marker on
// [Config.StatusTopic] — the counterpart the Last Will clears.
//
// Call it after every (re)connect, not only at boot: the broker publishes the
// will on the drop, so a reconnected consumer that does not re-announce stays
// offline in Home Assistant while happily publishing state nobody displays.
//
// Under a [topic.SmartHomeLayout] it publishes the current
// [Runtime.Connected] level instead.
//
// On a transport that publishes through a circuit breaker, reset the breaker
// first: the drop may have opened it, the marker would be refused, and the
// will's "offline" would stay until the next reconnect.
//
// It also makes up for a [Runtime.WatchBirth] that failed, which a client
// does not repeat on its own after a reconnect; a further failure is logged
// and tried again at the next call.
func (r *Runtime) AnnounceOnline(ctx context.Context) error {
	var err error
	if r.smartHome {
		err = r.announceLevel(ctx)
	} else {
		err = r.announce(ctx, BirthPayload)
	}
	r.mu.Lock()
	watch := r.birthFailed && !r.closed
	r.mu.Unlock()
	if watch {
		if werr := r.WatchBirth(ctx); werr != nil {
			r.log.Warn("publisher.birth.subscribe", slog.String("err", werr.Error()))
		}
	}
	return err
}

// AnnounceOffline publishes the retained "offline" marker — the same payload
// the broker would have published as the will, sent deliberately on a clean
// shutdown where no will fires.
//
// Under a [topic.SmartHomeLayout] that is [ConnectedPayloadDown]. The level
// [Runtime.SetConnected] last set is kept for the next announce.
func (r *Runtime) AnnounceOffline(ctx context.Context) error {
	return r.announce(ctx, r.deathPayload())
}

func (r *Runtime) announce(ctx context.Context, payload string) error {
	if r.cfg.StatusTopic == "" {
		return ErrNoStatusTopic
	}
	return r.tr.Publish(ctx, r.cfg.StatusTopic, []byte(payload), r.qos, true)
}

// WatchBirth subscribes to [Config.BirthTopic] and replays every declared
// config when Home Assistant comes back, on [Config.BirthPayload]. After
// [Runtime.Close] it returns [ErrRuntimeClosed].
//
// The birth message is the one signal that Home Assistant is ready again,
// and [Runtime.Republish] on it brings back what the retained configs alone
// do not: an entity whose config the broker lost, or that Home Assistant
// applied only in part, would otherwise be missing until the consumer
// happens to restart.
//
// Home Assistant publishes its birth message without the retain flag by
// default (core `components/mqtt/const.py:317`, `:367-372` at 2026.12.3); an
// operator may configure it retained. A retained `online` delivered at
// subscribe time is therefore treated as a real event rather than filtered
// out: under a retained birth it is the only signal a consumer that connects
// after Home Assistant gets. Under the default, a retained `online` on the
// birth topic was left there by someone else, and replays the configs on
// every subscribe all the same.
//
// The republish does not run on the read loop. The handler parses inline —
// microseconds — and hands the work to a single worker goroutine, because a
// replay is one blocking retained publish per declared topic, each waiting on
// an acknowledgement only that same read loop could deliver. Doing it inline
// is a self-deadlock on the first birth message, and it is the reason this
// package owns a worker at all. Call [Runtime.Close] to stop it.
//
// One worker and no queue: the replay is idempotent, so two concurrent ones
// buy nothing. Births that arrive while a replay runs, or within
// [Config.BirthCooldown] of the last one's end, collapse onto one trailing
// replay that runs when the cooldown ends.
//
// A WatchBirth that failed can be called again, and the next
// [Runtime.AnnounceOnline] does so.
func (r *Runtime) WatchBirth(ctx context.Context) error {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return ErrRuntimeClosed
	}
	if r.birth == nil {
		r.birth = newDispatcher(r.cfg.BirthCooldown, r.log)
	}
	d := r.birth
	r.birthWatched = true
	r.mu.Unlock()
	want := []byte(r.cfg.BirthPayload)

	handler := func(_ string, payload []byte, _ bool) {
		// Compared in place: the payload may be as large as the
		// transport's packet limit, and this runs on the read loop.
		if !bytes.Equal(bytes.TrimSpace(payload), want) {
			// Home Assistant emits "offline" before its own restart.
			// Nothing to do: the configs it will re-read are already
			// retained, and the replay belongs on the way back up.
			return
		}
		d.enqueue(func(jobCtx context.Context) {
			// The dispatcher's context rather than the handler's: the
			// delivery's context ends with the delivery, and the replay
			// outlives it by design — until [Runtime.Close] cancels it.
			// The watch's own values ride along.
			replayCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
			defer cancel()
			stop := context.AfterFunc(jobCtx, cancel)
			defer stop()
			n, err := r.Republish(replayCtx)
			if err != nil {
				r.log.Warn("publisher.birth.resync",
					slog.Int("replayed", n),
					slog.String("err", err.Error()))
			} else {
				r.log.Info("publisher.birth.resync", slog.Int("replayed", n))
			}
			if r.cfg.OnResync != nil {
				r.cfg.OnResync(n, err)
			}
		})
	}
	err := r.tr.Subscribe(ctx, r.cfg.BirthTopic, r.qos, handler)
	r.mu.Lock()
	r.birthFailed = err != nil
	r.mu.Unlock()
	if err != nil {
		return err
	}
	// A Close that ran while the subscribe was in flight unsubscribed
	// before it existed; take it down here, or it would outlive Close.
	r.mu.Lock()
	closed := r.closed
	r.mu.Unlock()
	if closed {
		tctx, cancel := teardownContext(ctx)
		defer cancel()
		_ = r.tr.Unsubscribe(tctx, r.cfg.BirthTopic)
		return ErrRuntimeClosed
	}
	return nil
}

// Close stops accepting birth events, cancels a replay in flight, drops a
// trailing one still waiting out its cooldown, blocks until the worker has
// returned, and takes the birth subscription down (best effort, on a
// teardown context of its own), so the client does not resubscribe it on
// every reconnect. It is final: [Runtime.WatchBirth] afterwards returns
// [ErrRuntimeClosed]. Safe on a runtime that never watched, and safe to
// call twice — a shutdown path that is reached from two places is the
// normal case, not a bug to punish with a panic on a closed channel.
//
// The unsubscribe is by filter, as a transport keys subscriptions: a
// Runtime rebuilt per connection closes the old one before the new one
// calls [Runtime.WatchBirth], or the old Close takes the new subscription
// down.
func (r *Runtime) Close() {
	r.mu.Lock()
	d := r.birth
	watched := r.birthWatched && !r.closed
	r.closed = true
	r.mu.Unlock()
	if d != nil {
		d.close()
	}
	if watched {
		ctx, cancel := teardownContext(context.Background())
		defer cancel()
		if err := r.tr.Unsubscribe(ctx, r.cfg.BirthTopic); err != nil {
			r.log.Debug("publisher.birth.unsubscribe", slog.String("err", err.Error()))
		}
	}
}

// dispatcher runs one job at a time off the caller's goroutine, collapsing a
// burst onto a single pending job and keeping a cooldown between the end of
// one and the start of the next.
//
// Collapsing rather than queueing, because every job this carries is a full
// idempotent replay: running the second one after the first changes nothing,
// and a bounded queue that filled up would push the blocking back onto the
// read loop the dispatcher exists to keep free. The cooldown bounds how
// often a stream of births can start a replay; the pending job is the
// trailing replay that still runs at its end, so the last birth is never
// lost.
type dispatcher struct {
	cooldown time.Duration
	log      *slog.Logger
	// now and after are the clock; a test pins them.
	now   func() time.Time
	after func(time.Duration) <-chan time.Time

	ctx    context.Context
	cancel context.CancelFunc
	panics noise

	mu      sync.Mutex
	pending func(context.Context)
	running bool
	closed  bool
	// lastEnd is when the last replay finished: the cooldown runs from there,
	// so a replay longer than the cooldown is still followed by a full
	// cooldown and the replay's share of the publish path stays at most replay
	// / (replay + cooldown).
	lastEnd time.Time
	idle    sync.WaitGroup
}

func newDispatcher(cooldown time.Duration, log *slog.Logger) *dispatcher {
	ctx, cancel := context.WithCancel(context.Background())
	return &dispatcher{
		cooldown: cooldown, log: log, now: time.Now, after: time.After,
		ctx: ctx, cancel: cancel,
	}
}

func (d *dispatcher) enqueue(job func(context.Context)) {
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return
	}
	d.pending = job
	if d.running {
		// A worker is already up and will pick this one up when it is done.
		d.mu.Unlock()
		return
	}
	d.running = true
	d.idle.Add(1)
	d.mu.Unlock()
	go d.run()
}

func (d *dispatcher) run() {
	defer d.idle.Done()
	for {
		d.mu.Lock()
		if d.pending == nil || d.closed {
			d.pending = nil
			d.running = false
			d.mu.Unlock()
			return
		}
		wait := time.Duration(0)
		if !d.lastEnd.IsZero() {
			wait = d.cooldown - d.now().Sub(d.lastEnd)
		}
		d.mu.Unlock()
		if wait > 0 {
			// Births arriving meanwhile replace the pending job, so the
			// wait ends in one replay however many there were.
			select {
			case <-d.after(wait):
			case <-d.ctx.Done():
			}
			continue
		}
		d.mu.Lock()
		if d.closed {
			// Closed during the wait: the trailing replay is dropped,
			// not run on a cancelled context.
			d.pending = nil
			d.running = false
			d.mu.Unlock()
			return
		}
		job := d.pending
		d.pending = nil
		d.mu.Unlock()
		if job == nil {
			continue
		}
		// The job calls [Config.OnResync], consumer code, on input a peer
		// triggered; a panic there must not end the process.
		runContained(d.log, &d.panics, "publisher.birth.panic", func() { job(d.ctx) })
		d.mu.Lock()
		d.lastEnd = d.now()
		d.mu.Unlock()
	}
}

func (d *dispatcher) close() {
	d.mu.Lock()
	d.closed = true
	d.mu.Unlock()
	d.cancel()
	d.idle.Wait()
}
