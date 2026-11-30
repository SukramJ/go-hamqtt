// SPDX-License-Identifier: MIT
// Copyright (C) 2026 go-hamqtt authors.

package publisher

import (
	"context"
	"log/slog"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// subHookTransport is the fake broker with a hook that runs after each
// successful Subscribe (its retained replay already delivered); the hook's
// error is Subscribe's.
type subHookTransport struct {
	*fakeTransport
	subscribes  atomic.Int64
	onSubscribe func(ctx context.Context, filter string, h Handler) error
}

func (t *subHookTransport) Subscribe(ctx context.Context, filter string, qos byte, h Handler) error {
	t.subscribes.Add(1)
	if err := t.fakeTransport.Subscribe(ctx, filter, qos, h); err != nil {
		return err
	}
	if t.onSubscribe != nil {
		return t.onSubscribe(ctx, filter, h)
	}
	return nil
}

func (t *subHookTransport) live() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]string, 0, len(t.subs))
	for f := range t.subs {
		out = append(out, f)
	}
	return out
}

func ownsAll(ConfigTopic) bool { return true }

// The snapshot windows subscribe the config shapes only, so a retained birth
// on <prefix>/status is not handed to WatchBirth by every Sweep's replay:
// go-mqtt gives an identifier-less PUBLISH to every unstamped subscription
// that matches it (HQ-P1-peer-04).
func TestSweepDoesNotReplayTheRetainedBirthIntoWatchBirth(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		ctx := context.Background()
		f := newFake()
		f.seed(BirthTopic(""), []byte(BirthPayload))
		f.seed("homeassistant/sensor/n/o/config", []byte(`{"a":1}`))
		var resyncs atomic.Int64
		r := New(f, Config{
			SweepWindow:   time.Second,
			BirthCooldown: -1,
			Logger:        slog.New(slog.DiscardHandler),
			OnResync:      func(int, error) { resyncs.Add(1) },
		})
		defer r.Close()
		if err := r.WatchBirth(ctx); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if got := resyncs.Load(); got != 1 {
			t.Fatalf("resyncs after WatchBirth = %d, want 1 (the retained birth)", got)
		}
		for range 3 {
			if _, err := r.Sweep(ctx, SweepRequest{Owns: ownsAll, ReportOnly: true}); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
		}
		if got := resyncs.Load(); got != 1 {
			t.Fatalf("resyncs after three report-only sweeps = %d, want 1", got)
		}
	})
}

// Every runtime subscription pair is disjoint, so no subscription's replay
// reaches another's handler on the same client.
func TestRuntimeSubscriptionsAreDisjoint(t *testing.T) {
	t.Parallel()
	for _, prefix := range []string{"", "homeassistant", "ha/disc"} {
		filters := append(configFilters(prefix), BirthTopic(prefix))
		for i := range filters {
			for j := i + 1; j < len(filters); j++ {
				if filtersOverlap(filterParts(filters[i]), filterParts(filters[j])) {
					t.Errorf("prefix %q: %q and %q overlap", prefix, filters[i], filters[j])
				}
			}
		}
		// And the config filters still cover every form ParseConfigTopic
		// accepts.
		p := topicPrefix(prefix)
		for _, topic := range []string{
			p + "sensor/n/o/config", p + "sensor/o/config",
			p + "device/n/config", p + "device/n/o/config",
		} {
			if _, ok := ParseConfigTopic(prefix, topic); !ok {
				t.Fatalf("fixture: %q does not parse", topic)
			}
			n := 0
			for _, f := range configFilters(prefix) {
				if MatchFilter(f, topic) {
					n++
				}
			}
			if n != 1 {
				t.Errorf("%q matches %d config filters, want exactly 1", topic, n)
			}
		}
	}
}

// A retained config delivered twice in one window — a reconnect inside it,
// an overlapping subscription — is inspected, listed and retracted once
// (HQ-P1-peer-06).
func TestSweepCountsAReplayedConfigOnce(t *testing.T) {
	t.Parallel()
	topic := "homeassistant/sensor/n/o/config"
	tr := &subHookTransport{fakeTransport: newFake()}
	tr.seed(topic, []byte(`{"a":1}`))
	tr.onSubscribe = func(_ context.Context, filter string, h Handler) error {
		if MatchFilter(filter, topic) {
			h(topic, []byte(`{"a":1}`), true)
		}
		return nil
	}
	r := New(tr, Config{SweepWindow: time.Millisecond, Logger: slog.New(slog.DiscardHandler)})
	inspects := 0
	res, err := r.Sweep(context.Background(), SweepRequest{Owns: ownsAll, Inspect: func(ConfigTopic, []byte) { inspects++ }})
	if err != nil {
		t.Fatal(err)
	}
	if res.Inspected != 1 || len(res.Owned) != 1 || len(res.Unclaimed) != 1 || len(res.Retracted) != 1 || inspects != 1 {
		t.Fatalf("inspected=%d owned=%v unclaimed=%v retracted=%v inspect calls=%d, want each once",
			res.Inspected, res.Owned, res.Unclaimed, res.Retracted, inspects)
	}
	if got := len(tr.retractions()); got != 1 {
		t.Fatalf("retractions on the wire = %d, want 1", got)
	}
}

// A snapshot SUBSCRIBE that failed by timeout may be live at the broker; the
// window takes it down anyway (HQ-P1-err-11).
func TestSnapshotUnsubscribesAFailedSubscribe(t *testing.T) {
	t.Parallel()
	tr := &subHookTransport{fakeTransport: newFake()}
	tr.onSubscribe = func(context.Context, string, Handler) error { return context.DeadlineExceeded }
	r := New(tr, Config{SweepWindow: time.Millisecond, Logger: slog.New(slog.DiscardHandler)})
	if _, err := r.Sweep(context.Background(), SweepRequest{Owns: ownsAll}); err == nil {
		t.Fatal("fixture: the sweep must fail")
	}
	if live := tr.live(); len(live) != 0 {
		t.Fatalf("still subscribed after a failed snapshot: %v", live)
	}
}

// The window's teardown runs whether or not the caller's context has ended
// (HQ-P1-err-01's guard for the snapshot; the router's are in
// command_start_test.go).
func TestSnapshotUnsubscribesUnderAnEndedContext(t *testing.T) {
	t.Parallel()
	b := newDoneCtxBroker()
	ctx, cancel := context.WithCancel(context.Background())
	b.subscribeHook = func(context.Context, string, Handler) error { cancel(); return nil }
	r := New(b, Config{SweepWindow: time.Hour, Logger: slog.New(slog.DiscardHandler)})
	_, _ = r.Sweep(ctx, SweepRequest{Owns: ownsAll, ReportOnly: true})
	if live := b.live(); len(live) != 0 {
		t.Fatalf("still subscribed after the window: %v", live)
	}
}
