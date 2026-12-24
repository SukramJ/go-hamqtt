// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors. Portions derived from Home Assistant Core, Copyright The Home Assistant Authors, Apache-2.0.

// core citations: 2026.12.2 (Home Assistant; TestCoreCitationsArePinned)

package publisher

import (
	"context"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// TestWillResolvesTheConfiguredQoS pins the one line of [Runtime.Will] a test
// using a configured level that equals its own wire byte cannot reach: with
// QoS 2, `byte(r.cfg.QoS)` in place of `r.qos` gives the same answer.
//
// QoSAtMostOnce is 0x80 precisely so a deliberate QoS 0 cannot be spelled by
// omission, so the raw cast would hand a consumer's client a will at QoS
// 128, which is not a QoS at all.
func TestWillResolvesTheConfiguredQoS(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		cfg  QoS
		want byte
	}{
		"deliberate at most once":   {QoSAtMostOnce, 0},
		"unset means at least once": {QoSUnset, 1},
		"exactly once":              {QoSExactlyOnce, 2},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := New(newFake(), Config{StatusTopic: "bridge/status", QoS: tc.cfg})
			will, err := r.Will()
			if err != nil {
				t.Fatal(err)
			}
			if will.QoS != tc.want {
				t.Fatalf("Will().QoS = %d, want the wire byte %d — a client takes a byte",
					will.QoS, tc.want)
			}
		})
	}
}

// TestWillMatchesTheAnnouncements pins the agreement the whole availability
// policy rests on: the will the consumer configures on CONNECT, the marker
// the runtime sets on connect, and the marker it sets on a clean shutdown
// must name the same topic and the same two payloads.
//
// With a will on a topic no published entity references, a hard crash writes
// "offline" where nothing reads it and every entity stays available forever,
// showing the last value it saw.
func TestWillMatchesTheAnnouncements(t *testing.T) {
	t.Parallel()
	f := newFake()
	r := New(f, Config{StatusTopic: "bridge/status", QoS: 2})

	will, err := r.Will()
	if err != nil {
		t.Fatal(err)
	}
	want := Will{Topic: "bridge/status", Payload: []byte(DeathPayload), QoS: 2, Retain: true}
	if !reflect.DeepEqual(will, want) {
		t.Fatalf("will %+v want %+v", will, want)
	}

	ctx := context.Background()
	if err := r.AnnounceOnline(ctx); err != nil {
		t.Fatal(err)
	}
	if err := r.AnnounceOffline(ctx); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.ops) != 2 {
		t.Fatalf("want two announcements, got %d", len(f.ops))
	}
	for i, want := range []string{BirthPayload, DeathPayload} {
		o := f.ops[i]
		if o.topic != will.Topic || string(o.payload) != want || !o.retain || o.qos != will.QoS {
			t.Fatalf("announcement %d is %+v, want %q on the will topic, retained", i, o, want)
		}
	}
}

// TestAvailabilityRefusesWithoutAStatusTopic pins that the runtime will not
// publish an availability marker to a topic nobody named, where no entity
// would read it.
func TestAvailabilityRefusesWithoutAStatusTopic(t *testing.T) {
	t.Parallel()
	f := newFake()
	r := New(f, Config{})
	if _, err := r.Will(); !errors.Is(err, ErrNoStatusTopic) {
		t.Fatalf("Will: %v", err)
	}
	if err := r.AnnounceOnline(context.Background()); !errors.Is(err, ErrNoStatusTopic) {
		t.Fatalf("AnnounceOnline: %v", err)
	}
	if err := r.AnnounceOffline(context.Background()); !errors.Is(err, ErrNoStatusTopic) {
		t.Fatalf("AnnounceOffline: %v", err)
	}
	if f.count("publish") != 0 {
		t.Fatal("nothing may reach the broker without a status topic")
	}
}

// TestBirthTriggersAResync pins the reason the birth listener exists: the
// birth is the one signal that Home Assistant is ready again, and the replay
// brings back a config the broker lost in between.
//
// It also pins that the replay does not run on the delivering goroutine. The
// fake fans a publish out to its subscribers inline, before Publish returns,
// as a broker may deliver the echo before the PUBACK, so a replay running inline here would
// re-enter the handler — which is the shape of the self-deadlock a real read
// loop suffers.
func TestBirthTriggersAResync(t *testing.T) {
	t.Parallel()
	f := newFake()
	done := make(chan int, 4)
	r := New(f, Config{OnResync: func(n int, err error) {
		if err != nil {
			t.Errorf("resync: %v", err)
		}
		done <- n
	}})
	defer r.Close()

	ctx := context.Background()
	if _, err := r.Publish(ctx, "homeassistant/sensor/n/o/config", []byte(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	if err := r.WatchBirth(ctx); err != nil {
		t.Fatal(err)
	}

	// Home Assistant announces itself. The fake delivers it to the
	// subscription synchronously, as a broker does.
	if err := f.Publish(ctx, BirthTopic(""), []byte("online"), 1, true); err != nil {
		t.Fatal(err)
	}
	select {
	case n := <-done:
		if n != 1 {
			t.Fatalf("replayed %d configs, want 1", n)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no resync after the birth message")
	}
}

// TestBirthIgnoresTheDeathMessage pins that "offline" is not a trigger.
// Home Assistant emits it before its own restart; the configs it will
// re-read are already retained and the replay belongs on the way back up.
func TestBirthIgnoresTheDeathMessage(t *testing.T) {
	t.Parallel()
	f := newFake()
	var resyncs int
	var mu sync.Mutex
	r := New(f, Config{OnResync: func(int, error) {
		mu.Lock()
		resyncs++
		mu.Unlock()
	}})
	defer r.Close()

	ctx := context.Background()
	if err := r.WatchBirth(ctx); err != nil {
		t.Fatal(err)
	}
	if err := f.Publish(ctx, BirthTopic(""), []byte("offline"), 1, true); err != nil {
		t.Fatal(err)
	}
	r.Close()
	mu.Lock()
	defer mu.Unlock()
	if resyncs != 0 {
		t.Fatalf("want no resync on the death message, got %d", resyncs)
	}
}

// TestBirthRetainedReplayCounts pins that the retained delivery at subscribe
// time is treated as a real event. Home Assistant's birth message is not
// retained by default (components/mqtt/const.py:317, :367-372 at 2026.12.2)
// but can be configured so, and then the replay is the only signal a consumer
// that connects after Home Assistant gets.
func TestBirthRetainedReplayCounts(t *testing.T) {
	t.Parallel()
	f := newFake()
	f.seed(BirthTopic(""), []byte("online"))
	done := make(chan int, 1)
	r := New(f, Config{OnResync: func(n int, _ error) { done <- n }})
	defer r.Close()

	if err := r.WatchBirth(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the retained birth replay must trigger a resync")
	}
}

// TestWatchBirthReportsASubscribeFailure pins that a consumer learns its
// resync will never happen rather than assuming it is armed.
func TestWatchBirthReportsASubscribeFailure(t *testing.T) {
	t.Parallel()
	f := newFake()
	boom := errors.New("refused")
	f.failSubscribe = boom
	r := New(f, Config{})
	if err := r.WatchBirth(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("want the subscribe error, got %v", err)
	}
}

// TestCloseIsSafeTwiceAndWithoutAWatch pins that a shutdown path reached
// from two places is the normal case, not a panic on a closed channel.
func TestCloseIsSafeTwiceAndWithoutAWatch(t *testing.T) {
	t.Parallel()
	r := New(newFake(), Config{})
	r.Close()
	if err := r.WatchBirth(context.Background()); !errors.Is(err, ErrRuntimeClosed) {
		t.Fatalf("WatchBirth after Close = %v, want ErrRuntimeClosed", err)
	}
	r.Close()
	r.Close()
}

// TestCloseTakesTheBirthSubscriptionDown: Close is final and leaves no
// handler registered on the client that a reconnect would resubscribe.
func TestCloseTakesTheBirthSubscriptionDown(t *testing.T) {
	t.Parallel()
	f := newFake()
	r := New(f, Config{})
	if err := r.WatchBirth(context.Background()); err != nil {
		t.Fatal(err)
	}
	r.Close()
	r.Close()
	if n := f.count("unsubscribe"); n != 1 {
		t.Fatalf("Close unsubscribed %d times, want once", n)
	}
}

// TestBirthTopicIsHomeAssistantsNotThePrefix: core's default birth topic is
// homeassistant/status whatever the discovery prefix
// (components/mqtt/const.py:287, :367-372 at 2026.12.2), and both topic and
// payload are configurable.
func TestBirthTopicIsHomeAssistantsNotThePrefix(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name           string
		cfg            Config
		topic, payload string
	}{
		{"non-default prefix hears the default birth", Config{Prefix: "ha"}, "homeassistant/status", "online"},
		{"configured birth", Config{Prefix: "ha", BirthTopic: "hass/up", BirthPayload: "ready"}, "hass/up", "ready"},
	} {
		// In a synctest bubble: synctest.Wait returns once every goroutine
		// a publish started is idle, so "no resync" is checked after
		// everything that could run has run. On wall time a 50 ms wait
		// stood for that and passed vacuously on a slow runner.
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				f := newFake()
				done := make(chan int, 4)
				tc.cfg.OnResync = func(n int, _ error) { done <- n }
				tc.cfg.BirthCooldown = -1 // a second replay would show at once
				r := New(f, tc.cfg)
				defer r.Close()
				ctx := context.Background()
				if err := r.WatchBirth(ctx); err != nil {
					t.Fatal(err)
				}
				// One at a time: two births before the worker starts
				// collapse onto one replay, which would hide a replay the
				// prefix's status topic triggered.
				if err := f.Publish(ctx, "ha/status", []byte("online"), 1, false); err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				if n := len(done); n != 0 {
					t.Fatalf("%d resyncs: the prefix's status topic triggered one", n)
				}
				if err := f.Publish(ctx, tc.topic, []byte(tc.payload), 1, false); err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				if n := len(done); n != 1 {
					t.Fatalf("%d resyncs after %s on %s, want exactly one", n, tc.payload, tc.topic)
				}
			})
		})
	}
}

// TestDispatcherCollapsesABurst pins the queueing policy. Every job is a
// full idempotent replay, so running the second after the first changes
// nothing — and a bounded queue that filled up would push the blocking back
// onto the read loop the dispatcher exists to keep free.
func TestDispatcherCollapsesABurst(t *testing.T) {
	t.Parallel()
	d := newDispatcher(0, slog.New(slog.DiscardHandler))
	release := make(chan struct{})
	var mu sync.Mutex
	ran := 0
	started := make(chan struct{})
	first := func(context.Context) {
		close(started)
		<-release
		mu.Lock()
		ran++
		mu.Unlock()
	}
	later := func(context.Context) {
		mu.Lock()
		ran++
		mu.Unlock()
	}

	d.enqueue(first)
	<-started
	for range 5 {
		d.enqueue(later)
	}
	close(release)
	// Close drops a pending job, so wait for the survivor to have run.
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		mu.Lock()
		n := ran
		mu.Unlock()
		if n >= 2 {
			break
		}
	}
	d.close()

	mu.Lock()
	defer mu.Unlock()
	// The running first job plus exactly one survivor of the five that
	// queued behind it, not six.
	if ran != 2 {
		t.Fatalf("ran %d jobs, want 2", ran)
	}
	// A closed dispatcher accepts nothing more.
	d.enqueue(later)
	if ran != 2 {
		t.Fatalf("ran %d jobs after close, want 2", ran)
	}
}

// TestDispatcherCooldownFoldsBirths: a stream of births inside the
// cooldown starts the replay once at once and once more at the cooldown's
// end — two replays, however many births — and Close neither waits out the
// cooldown nor runs the trailing replay.
func TestDispatcherCooldownFoldsBirths(t *testing.T) {
	t.Parallel()
	d := newDispatcher(time.Hour, slog.New(slog.DiscardHandler))
	var (
		mu   sync.Mutex
		now  = time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
		wake = make(chan time.Time)
		ran  atomic.Int64
	)
	waiting := make(chan time.Duration, 1)
	d.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	d.after = func(w time.Duration) <-chan time.Time { waiting <- w; return wake }
	job := func(context.Context) { ran.Add(1) }

	d.enqueue(job)
	for deadline := time.Now().Add(5 * time.Second); ran.Load() == 0 && time.Now().Before(deadline); time.Sleep(time.Millisecond) {
	}
	for range 100 {
		d.enqueue(job)
	}
	select {
	case w := <-waiting:
		if w <= 0 || w > time.Hour {
			t.Fatalf("waits %v, want the rest of the cooldown", w)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the trailing replay never waited for the cooldown")
	}
	if ran.Load() != 1 {
		t.Fatalf("ran %d replays inside the cooldown, want 1", ran.Load())
	}
	mu.Lock()
	now = now.Add(time.Hour)
	mu.Unlock()
	wake <- now
	for deadline := time.Now().Add(5 * time.Second); ran.Load() < 2 && time.Now().Before(deadline); time.Sleep(time.Millisecond) {
	}
	if ran.Load() != 2 {
		t.Fatalf("ran %d replays for 101 births, want 2", ran.Load())
	}

	// A birth now waits for a fresh cooldown; Close must not wait it out.
	d.enqueue(job)
	<-waiting
	closed := make(chan struct{})
	go func() { d.close(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("Close waited out the cooldown")
	}
	if ran.Load() != 2 {
		t.Errorf("the trailing replay ran after Close")
	}
}

// TestDispatcherContainsAPanic: a panicking job does not end the process,
// and the dispatcher runs the next one.
func TestDispatcherContainsAPanic(t *testing.T) {
	t.Parallel()
	log := &syncLog{}
	d := newDispatcher(0, log.logger())
	done := make(chan struct{})
	d.enqueue(func(context.Context) { panic("boom") })
	for deadline := time.Now().Add(5 * time.Second); !strings.Contains(log.String(), "publisher.birth.panic") && time.Now().Before(deadline); time.Sleep(time.Millisecond) {
	}
	d.enqueue(func(context.Context) { close(done) })
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the dispatcher stopped after a panic")
	}
	d.close()
}

// TestDispatcherCloseCancelsTheReplay: Close cancels the job's context, so
// a replay stalled on the broker does not hold the shutdown.
func TestDispatcherCloseCancelsTheReplay(t *testing.T) {
	t.Parallel()
	d := newDispatcher(0, slog.New(slog.DiscardHandler))
	started := make(chan struct{})
	d.enqueue(func(ctx context.Context) { close(started); <-ctx.Done() })
	<-started
	closed := make(chan struct{})
	go func() { d.close(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("Close waited for a stalled replay")
	}
}
