// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors. Portions derived from Home Assistant Core, Copyright The Home Assistant Authors, Apache-2.0.

// core citations: 2026.12.4 (Home Assistant; TestCoreCitationsArePinned)

package publisher

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// queueRig is a started router over the in-package broker with a blocking
// handler on `dev/+/set`, for the queue guards below.
type queueRig struct {
	broker  *cmdBroker
	router  *CommandRouter
	log     *syncLog
	release chan struct{}
	started chan struct{}
	once    sync.Once
	ran     atomic.Int64
}

func newQueueRig(t *testing.T, cfg CommandConfig) *queueRig {
	t.Helper()
	rig := &queueRig{broker: newCmdBroker(), log: &syncLog{}, release: make(chan struct{}), started: make(chan struct{})}
	cfg.Logger = rig.log.logger()
	cfg.Workers = 1
	rig.router = NewCommandRouter(rig.broker, cfg)
	if err := rig.router.Handle("dev/+/set", func(context.Context, Command) {
		rig.once.Do(func() { close(rig.started) })
		<-rig.release
		rig.ran.Add(1)
	}); err != nil {
		t.Fatal(err)
	}
	if err := rig.router.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		select {
		case <-rig.release:
		default:
			close(rig.release)
		}
		_ = rig.router.Stop(context.Background())
	})
	return rig
}

// TestCommandQueueIsBoundedAndCounts: a publisher on a routed topic cannot
// grow a worker's queue past MaxQueued while its handler is busy. The
// excess is refused, counted, and reported once per overflow — not once per
// message, or the warning would itself be the volume — and everything
// accepted still runs when Stop drains.
func TestCommandQueueIsBoundedAndCounts(t *testing.T) {
	t.Parallel()
	rig := newQueueRig(t, CommandConfig{MaxQueued: 8, QueueDepth: 4})

	const sent = 1000
	rig.broker.deliver("dev/a/set", []byte("1"), false)
	<-rig.started // the worker is busy from here on
	for range sent - 1 {
		rig.broker.deliver("dev/a/set", []byte("1"), false)
	}
	// One running, MaxQueued waiting, the rest refused.
	dropped := rig.router.Dropped()
	if dropped != sent-9 {
		t.Fatalf("Dropped() = %d, want %d", dropped, sent-9)
	}
	logged := rig.log.String()
	if n := strings.Count(logged, "msg=publisher.command.overflow "); n != 1 {
		t.Errorf("overflow warned %d times, want once:\n%s", n, logged)
	}
	if n := strings.Count(logged, "msg=publisher.command.backlog "); n != 1 {
		t.Errorf("backlog warned %d times, want once per episode", n)
	}

	close(rig.release)
	if err := rig.router.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := uint64(rig.ran.Load()) + dropped; got != sent {
		t.Errorf("ran %d + dropped %d = %d, want %d: an accepted command must still run", rig.ran.Load(), dropped, got, sent)
	}
}

// TestCommandQueueByteBound: the byte bound refuses by payload size, and an
// empty queue still takes one command larger than the bound.
func TestCommandQueueByteBound(t *testing.T) {
	t.Parallel()
	rig := newQueueRig(t, CommandConfig{MaxQueued: -1, MaxQueuedBytes: 1024})
	big := []byte(strings.Repeat("x", 4096))
	rig.broker.deliver("dev/a/set", big, false) // taken by the worker or queued alone
	rig.broker.deliver("dev/a/set", big, false)
	rig.broker.deliver("dev/a/set", big, false)
	if d := rig.router.Dropped(); d < 1 {
		t.Fatalf("Dropped() = %d, want the byte bound to refuse", d)
	}
}

// TestCommandOverflowEndIsReported: the accepted command that ends an
// overflow logs how many were refused, so the operator sees the gap's size.
func TestCommandOverflowEndIsReported(t *testing.T) {
	t.Parallel()
	var dropped atomic.Uint64
	p := newCommandPool(1, 1, 1, 0, &dropped, slog.New(slog.DiscardHandler))
	release := make(chan struct{})
	started := make(chan struct{})
	p.enqueue("k", 0, func() { close(started); <-release })
	<-started
	if res := p.enqueue("k", 0, func() {}); !res.accepted {
		t.Fatal("the first queued job must be accepted")
	}
	first := p.enqueue("k", 0, func() {})
	second := p.enqueue("k", 0, func() {})
	if !first.overflow || second.overflow || first.accepted || second.accepted {
		t.Fatalf("overflow flags: first %+v second %+v, want overflow on the first refusal only", first, second)
	}
	close(release)
	p.flush()
	end := p.enqueue("k", 0, func() {})
	if end.overflowEnded != 2 {
		t.Errorf("overflowEnded = %d, want 2", end.overflowEnded)
	}
	p.close()
}

// reentrantHandler is a slog.Handler that calls back into the router, as a
// consumer's logging middleware that looks routes up might.
type reentrantHandler struct {
	r     *atomic.Pointer[CommandRouter]
	calls *atomic.Int64
}

func (h reentrantHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h reentrantHandler) Handle(context.Context, slog.Record) error {
	if r := h.r.Load(); r != nil {
		r.Claims("dev/x/set")
		h.calls.Add(1)
	}
	return nil
}
func (h reentrantHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h reentrantHandler) WithGroup(string) slog.Handler      { return h }

// TestCommandRouterLogsOutsideItsLock: the diagnostics of a delivery —
// backlog, overflow, unroutable — run after the route lock is released, so
// a logger that calls back into the router completes instead of
// deadlocking the read loop.
func TestCommandRouterLogsOutsideItsLock(t *testing.T) {
	t.Parallel()
	var (
		ptr   atomic.Pointer[CommandRouter]
		calls atomic.Int64
	)
	b := newCmdBroker()
	release := make(chan struct{})
	r := NewCommandRouter(b, CommandConfig{
		Workers: 1, QueueDepth: 1, MaxQueued: 2,
		Logger: slog.New(reentrantHandler{r: &ptr, calls: &calls}),
	})
	if err := r.Handle("dev/+/set", func(context.Context, Command) { <-release }); err != nil {
		t.Fatal(err)
	}
	if err := r.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	ptr.Store(r)
	done := make(chan struct{})
	go func() {
		for range 10 {
			b.deliver("dev/a/set", []byte("1"), false)
		}
		b.deliver("other/topic", []byte("1"), false)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("delivery deadlocked on a logger that calls back into the router")
	}
	close(release)
	_ = r.Stop(context.Background())
	if calls.Load() == 0 {
		t.Error("the logger was never called; the guard proves nothing")
	}
}

// TestCommandHandlerPanicIsContained: a handler that panics on one payload
// does not take the worker down; the next command on the same topic — so
// the same worker — still runs, and the panic is logged without the value.
func TestCommandHandlerPanicIsContained(t *testing.T) {
	t.Parallel()
	b := newCmdBroker()
	log := &syncLog{}
	r := NewCommandRouter(b, CommandConfig{Workers: 1, Logger: log.logger()})
	var ok atomic.Int64
	if err := r.Handle("dev/+/set", func(_ context.Context, cmd Command) {
		if string(cmd.Payload) == "boom" {
			panic("secret-payload-boom")
		}
		ok.Add(1)
	}); err != nil {
		t.Fatal(err)
	}
	if err := r.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	b.deliver("dev/a/set", []byte("boom"), false)
	b.deliver("dev/a/set", []byte("fine"), false)
	r.WaitIdle()
	if err := r.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if ok.Load() != 1 {
		t.Errorf("the command after the panic ran %d times, want 1", ok.Load())
	}
	logged := log.String()
	if !strings.Contains(logged, "publisher.command.handler_panic") {
		t.Errorf("panic not logged:\n%s", logged)
	}
	if strings.Contains(logged, "secret-payload-boom") {
		t.Error("the panic value reached the log; it may carry the peer's payload")
	}
}

// TestRouteResolutionSplitsOncePerDelivery: a topic of tens of thousands
// of levels costs one bounded split per delivery, not one full split per
// route.
func TestRouteResolutionSplitsOncePerDelivery(t *testing.T) {
	r := NewCommandRouter(newCmdBroker(), CommandConfig{Logger: slog.New(slog.DiscardHandler)})
	for i := range 50 {
		if err := r.Handle("r"+string(rune('a'+i%26))+string(rune('a'+i/26))+"/#", func(context.Context, Command) {}); err != nil {
			t.Fatal(err)
		}
	}
	deep := "raa/" + strings.Repeat("x/", 32768) + "x"
	allocs := testing.AllocsPerRun(20, func() {
		r.mu.Lock()
		_, _, _ = r.resolveLocked(deep)
		r.mu.Unlock()
	})
	if allocs > 10 {
		t.Errorf("resolveLocked allocates %.0f times for one deep topic over 50 routes, want a bounded split", allocs)
	}
	// Still a correct match: `#` takes the whole rest.
	r.mu.Lock()
	cmd, _, ok := r.resolveLocked(deep)
	r.mu.Unlock()
	if !ok || cmd.Remainder != deep[len("raa/"):] {
		t.Fatalf("deep topic resolved ok=%v remainder len %d", ok, len(cmd.Remainder))
	}
}

// TestPeerTextIsBounded: peer text reaches a log attribute cut to a
// constant, at a rune boundary, with its length.
func TestPeerTextIsBounded(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("ä", 1<<19) // 1 MiB of two-byte runes
	got := peerText(long)
	if len(got) > maxPeerLogBytes+32 {
		t.Fatalf("peerText kept %d bytes", len(got))
	}
	if !strings.HasSuffix(got, "(1048576 bytes)") || strings.ContainsRune(got, '�') {
		t.Errorf("peerText = …%q", got[len(got)-24:])
	}
	if peerText("short") != "short" {
		t.Error("a short value must pass unchanged")
	}
}

// TestRejectedSetLogIsLimited: a stream of malformed `set` payloads logs
// the burst, then one in noiseEvery, each cut.
func TestRejectedSetLogIsLimited(t *testing.T) {
	t.Parallel()
	b := newCmdBroker()
	log := &syncLog{}
	r := NewCommandRouter(b, CommandConfig{Logger: log.logger()})
	if err := r.HandleSet("dev/+/set", func(context.Context, Command, SetValue) {}); err != nil {
		t.Fatal(err)
	}
	if err := r.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	payload := []byte("{" + strings.Repeat("x", 1<<16))
	for range 200 {
		b.deliver("dev/a/set", payload, false)
	}
	r.WaitIdle()
	_ = r.Stop(context.Background())
	logged := log.String()
	if n := strings.Count(logged, "publisher.command.rejected"); n != noiseBurst {
		t.Errorf("rejected logged %d times, want %d", n, noiseBurst)
	}
	if len(logged) > noiseBurst*(maxPeerLogBytes+512) {
		t.Errorf("log grew to %d bytes for %d-byte payloads", len(logged), len(payload))
	}
}

// TestParseSetTrimsTheWrappedValue: `{"val": …}` and the plain form arrive
// as the same Text — trimmed — and a blank wrapped string is as empty as a
// blank payload.
func TestParseSetTrimsTheWrappedValue(t *testing.T) {
	t.Parallel()
	for _, p := range []string{`{"val":""}`, `{"val":"   "}`, `{"val":"\t\n"}`} {
		if _, err := ParseSet([]byte(p)); !errors.Is(err, ErrEmptySet) {
			t.Errorf("ParseSet(%s) err = %v, want ErrEmptySet", p, err)
		}
	}
	wrapped, err := ParseSet([]byte(`{"val":" on "}`))
	if err != nil {
		t.Fatal(err)
	}
	plain, _ := ParseSet([]byte(" on "))
	if wrapped.Text != plain.Text || wrapped.Text != "on" {
		t.Errorf("wrapped %q, plain %q, want both \"on\"", wrapped.Text, plain.Text)
	}
	if b, err := wrapped.Bool(); err != nil || !b {
		t.Errorf("Bool() = %v, %v", b, err)
	}
}

// TestRestartLatchAndOnce: a restart inside RestartLatch of the start is
// refused, and of several accepted ones only the first runs Shutdown — a
// stream of restart commands is one restart, not one per command.
//
// In a synctest bubble: synctest.Wait returns once the Shutdown goroutines
// have run, so a second call is seen whenever it exists. On wall time a
// 20 ms sleep stood for that and passed vacuously on a slow runner.
func TestRestartLatchAndOnce(t *testing.T) {
	t.Parallel()
	synctest.Test(t, implRestartLatchAndOnce)
}

func implRestartLatchAndOnce(t *testing.T) {
	var calls atomic.Int64
	var mu sync.Mutex
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	cfg := InstanceConfig{
		Started:    now,
		Supervised: func() bool { return true },
		Shutdown:   func() { calls.Add(1) },
	}
	log := &syncLog{}
	cfg.Logger = log.logger()
	i := testInstance(t, newFake(), cfg)
	i.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	cmd := Command{Topic: "zendure/maintenance/set/restart", Remainder: "restart"}

	i.restart(cmd)
	if !strings.Contains(log.String(), "restart_refused") {
		t.Fatalf("restart inside the latch not refused:\n%s", log.String())
	}
	mu.Lock()
	now = now.Add(DefaultRestartLatch)
	mu.Unlock()
	for range 5 {
		i.restart(cmd)
	}
	synctest.Wait() // every Shutdown goroutine started has run
	if calls.Load() != 1 {
		t.Errorf("Shutdown ran %d times, want once", calls.Load())
	}
}

// TestSweepIgnoresLivePublishes: a config published live inside the
// window is somebody's current state, not a retained orphan; the pass
// neither counts, inspects nor retracts it.
//
// In a synctest bubble, on virtual time: the live publishes land inside the
// window by construction. On wall time they had to land inside 300 ms, and
// on a descheduled runner they landed after it and were ignored for the
// wrong reason.
func TestSweepIgnoresLivePublishes(t *testing.T) {
	t.Parallel()
	synctest.Test(t, implSweepIgnoresLivePublishes)
}

func implSweepIgnoresLivePublishes(t *testing.T) {
	f := newFake()
	f.seed("homeassistant/sensor/ccu_old/x/config", []byte(`{"old":1}`))
	r := New(f, Config{})
	var inspected atomic.Int64
	type out struct {
		res SweepResult
		err error
	}
	done := make(chan out, 1)
	go func() {
		res, err := r.Sweep(context.Background(), SweepRequest{
			Owns:    ownsNode("ccu_"),
			Window:  300 * time.Millisecond,
			Inspect: func(ConfigTopic, []byte) { inspected.Add(1) },
		})
		done <- out{res, err}
	}()
	synctest.Wait() // the window is open and the retained orphan inspected
	start := time.Now()
	for i := range 50 {
		topic := "homeassistant/sensor/ccu_live" + string(rune('a'+i%26)) + "/x/config"
		if err := f.Publish(context.Background(), topic, []byte(`{"live":1}`), 0, false); err != nil {
			t.Fatal(err)
		}
	}
	if time.Since(start) != 0 {
		t.Fatal("virtual time moved during the live publishes; they may have missed the window")
	}
	o := <-done
	if o.err != nil {
		t.Fatal(o.err)
	}
	if o.res.Inspected != 1 || inspected.Load() != 1 || len(o.res.Retracted) != 1 {
		t.Errorf("inspected %d (callback %d), retracted %v; want only the one retained orphan",
			o.res.Inspected, inspected.Load(), o.res.Retracted)
	}
}

// TestParseConfigTopicDeviceForms: both device-document forms core reads
// parse as documents, and the ids core's TOPIC_MATCHER refuses — or a
// platform it does not subscribe — are reported by CoreReads
// (components/mqtt/discovery.py:75-78, :843-856 at 2026.12.4).
func TestParseConfigTopicDeviceForms(t *testing.T) {
	// Not parallel: AllocsPerRun reads process-wide counters.
	got, ok := ParseConfigTopic("homeassistant", "homeassistant/device/node/obj/config")
	if !ok || got != (ConfigTopic{NodeID: "node", ObjectID: "obj", Bundle: true}) {
		t.Fatalf("four-level device topic = %+v, %v", got, ok)
	}
	cases := []struct {
		topic string
		reads bool
	}{
		{"homeassistant/device/node/config", true},
		{"homeassistant/device/node/obj/config", true},
		{"homeassistant/sensor/node/obj/config", true},
		{"homeassistant/sensor/obj/config", true},
		{"homeassistant/sensor/no.de/obj/config", false},
		{"homeassistant/sensor/node/ob j/config", false},
		{"homeassistant/device/nöde/config", false},
		{"homeassistant/no_such_platform/node/obj/config", false},
	}
	for _, c := range cases {
		ct, ok := ParseConfigTopic("homeassistant", c.topic)
		if !ok {
			t.Errorf("%s did not parse", c.topic)
			continue
		}
		if ct.CoreReads() != c.reads {
			t.Errorf("%s: CoreReads() = %v, want %v", c.topic, !c.reads, c.reads)
		}
	}
	deep := "homeassistant/sensor/" + strings.Repeat("x/", 32768) + "config"
	if allocs := testing.AllocsPerRun(10, func() { _, _ = ParseConfigTopic("homeassistant", deep) }); allocs > 2 {
		t.Errorf("a deep topic costs %.0f allocations; it must be refused before splitting", allocs)
	}
}

// TestCommandOverflowDoesNotFlap: under a steady flood a full queue gains
// one slot per handled command. Accepting into that slot must not end the
// overflow, or every handled command would log an end and a new start.
func TestCommandOverflowDoesNotFlap(t *testing.T) {
	t.Parallel()
	var dropped atomic.Uint64
	q := newCommandQueue(1, 4, 0, &dropped)
	for range 4 {
		q.push("t", func() {}, 0)
	}
	if res := q.push("t", func() {}, 0); !res.overflow {
		t.Fatal("the first refusal must start the overflow")
	}
	for range 3 {
		q.pop()
		if res := q.push("t", func() {}, 0); !res.accepted || res.overflowEnded != 0 {
			t.Fatalf("accepted at the bound %+v; the overflow must not end above half", res)
		}
		if res := q.push("t", func() {}, 0); res.accepted || res.overflow {
			t.Fatalf("refusal %+v; one overflow must not be reported again", res)
		}
	}
	for range 3 {
		q.pop()
	}
	if res := q.push("t", func() {}, 0); res.overflowEnded != 4 {
		t.Errorf("overflowEnded = %d at half the bound, want 4", res.overflowEnded)
	}
}

// A command waits behind a slow handler for as long as that takes. Received
// says when it arrived, not when its handler started, so a handler can tell
// a command that waited from one that is new.
func TestACommandCarriesItsArrivalTime(t *testing.T) {
	t.Parallel()
	b := newCmdBroker()
	r := NewCommandRouter(b, CommandConfig{Workers: 1, Logger: discardLogger()})
	started, release := make(chan struct{}), make(chan struct{})
	got := make(chan time.Time, 2)
	if err := r.Handle("dev/+/set", func(_ context.Context, cmd Command) {
		got <- cmd.Received
		if cmd.Topic == "dev/a/set" {
			close(started)
			<-release
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := r.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Stop(context.Background()) })

	b.deliver("dev/a/set", []byte("1"), false)
	<-started
	<-got
	before := time.Now()
	b.deliver("dev/b/set", []byte("1"), false)
	queued := time.Now()
	time.Sleep(5 * time.Millisecond)
	close(release)
	if at := <-got; at.Before(before) || at.After(queued) {
		t.Errorf("Received = %v, want between %v and %v", at, before, queued)
	}
}
