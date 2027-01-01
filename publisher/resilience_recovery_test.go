// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package publisher

import (
	"context"
	"errors"
	"testing"
	"time"
)

var errBrokerSlow = errors.New("no PUBACK")

func (f *fakeTransport) setFailPublish(fn func(string) error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failPublish = fn
}

func (f *fakeTransport) subscriptions() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.subs)
}

// failOnly fails the publishes of one topic.
func failOnly(topic string) func(string) error {
	return func(t string) error {
		if t == topic {
			return errBrokerSlow
		}
		return nil
	}
}

// A device whose document could not be renewed still exists: the sweep must
// not take its valid old document, and with it every entity, away.
func TestSweepSparesADocumentWhoseRenewalFailed(t *testing.T) {
	t.Parallel()
	const doc = "homeassistant/device/ccu_abc/config"
	for name, prepare := range map[string]func(*testing.T, *fakeTransport, *Runtime){
		"write fails": func(t *testing.T, f *fakeTransport, r *Runtime) {
			t.Helper()
			f.setFailPublish(failOnly(doc))
			if _, err := r.PublishBundle(context.Background(), testBundle()); !errors.Is(err, errBrokerSlow) {
				t.Fatalf("PublishBundle = %v", err)
			}
			f.setFailPublish(nil)
		},
		"refused as a collision": func(t *testing.T, _ *fakeTransport, r *Runtime) {
			t.Helper()
			other := testBundle()
			other.NodeID = "ccu_other"
			if _, err := r.PublishBundle(context.Background(), other); err != nil {
				t.Fatal(err)
			}
			if _, err := r.PublishBundle(context.Background(), testBundle()); !errors.Is(err, ErrDeviceCollision) {
				t.Fatalf("PublishBundle = %v", err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFake()
			f.seed(doc, []byte(`{"old":1}`))
			r := New(f, Config{Logger: discardLogger()})
			prepare(t, f, r)
			res, err := r.Sweep(context.Background(), SweepRequest{Owns: ownsNode("ccu_"), Window: testWindow})
			if err != nil {
				t.Fatal(err)
			}
			if got, _ := f.retainedText(doc); got != `{"old":1}` {
				t.Fatalf("document = %q after the sweep (retracted %v), want the old one", got, res.Retracted)
			}
		})
	}
}

// A topic the replay could not write is lost at the broker: the same value
// must go out when it is published again.
func TestAFailedReplayOpensTheGate(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("state", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		p := NewStatePublisher(f, StateConfig{})
		for _, topic := range []string{"b/1/state", "b/2/state", "b/3/state"} {
			if _, err := p.Publish(ctx, topic, []byte("v")); err != nil {
				t.Fatal(err)
			}
		}
		f.setFailPublish(failOnly("b/2/state"))
		if _, err := p.Republish(ctx); err == nil {
			t.Fatal("no error")
		}
		f.setFailPublish(nil)
		if sent, err := p.Publish(ctx, "b/2/state", []byte("v")); !sent || err != nil {
			t.Errorf("after a failed replay: sent=%v err=%v", sent, err)
		}
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		_, _ = p.Republish(cancelled)
		if sent, err := p.Publish(ctx, "b/3/state", []byte("v")); !sent || err != nil {
			t.Errorf("after a replay cut short: sent=%v err=%v", sent, err)
		}
	})
	t.Run("config", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		r := New(f, Config{Logger: discardLogger()})
		const topic = "homeassistant/sensor/n/o/config"
		if _, err := r.Publish(ctx, topic, []byte(`{"a":1}`)); err != nil {
			t.Fatal(err)
		}
		f.setFailPublish(failOnly(topic))
		if _, err := r.Republish(ctx); err == nil {
			t.Fatal("no error")
		}
		f.setFailPublish(nil)
		if sent, err := r.Publish(ctx, topic, []byte(`{"a":1}`)); !sent || err != nil {
			t.Errorf("sent=%v err=%v", sent, err)
		}
	})
}

// The replay after an outage brings the value the host offered last, not the
// one from before the outage.
func TestReplaySendsTheValueOfferedDuringTheOutage(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("refused", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		p := NewStatePublisher(f, StateConfig{})
		_, _ = p.Publish(ctx, "door", []byte("CLOSED"))
		f.setFailPublish(failOnly("door"))
		if _, err := p.Publish(ctx, "door", []byte("OPEN")); err == nil {
			t.Fatal("no error")
		}
		f.setFailPublish(nil)
		if _, err := p.Republish(ctx); err != nil {
			t.Fatal(err)
		}
		if got, _ := f.retainedText("door"); got != "OPEN" {
			t.Errorf("door = %q, want OPEN", got)
		}
	})
	t.Run("applied, acknowledgement lost", func(t *testing.T) {
		t.Parallel()
		l := &lostAckTransport{fakeTransport: newFake()}
		p := NewStatePublisher(l, StateConfig{})
		_, _ = p.Publish(ctx, "door", []byte("CLOSED"))
		l.lose = true
		if _, err := p.Publish(ctx, "door", []byte("OPEN")); err == nil {
			t.Fatal("no error")
		}
		l.lose = false
		if _, err := p.Republish(ctx); err != nil {
			t.Fatal(err)
		}
		if got := l.retainedText("door"); got != "OPEN" {
			t.Errorf("door = %q, want OPEN", got)
		}
	})
}

// A level the broker did not take is sent when the host says it again.
func TestConnectedIsSentAgainAfterAFailure(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFake()
	r := New(f, Config{Layout: smartHomeLayout(t, "z"), Logger: discardLogger()})
	if err := r.AnnounceOnline(ctx); err != nil {
		t.Fatal(err)
	}
	f.setFailPublish(func(string) error { return errBrokerSlow })
	if _, err := r.SetConnected(ctx, 2); err == nil {
		t.Fatal("no error")
	}
	f.setFailPublish(nil)
	if _, err := r.SetConnected(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if got := string(lastPublish(t, f).payload); got != "2" {
		t.Errorf("connected = %q, want 2", got)
	}
}

// The link is lost between two SUBACKs, so the rollback fails as well: Start
// must work once the broker is back.
func TestCommandRouterStartsAfterALinkLostDuringStart(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	b := newCmdBroker()
	b.failSubscribe = failOnly("gh/b/set")
	b.failUnsubscribe = func(string) error { return errBrokerSlow }
	rc := &recorder{}
	r := quietRouter(t, b, CommandConfig{})
	for _, filter := range []string{"gh/a/set", "gh/b/set"} {
		if err := r.Handle(filter, rc.handle); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Start(ctx); err == nil {
		t.Fatal("no error")
	}
	b.failSubscribe, b.failUnsubscribe = nil, nil
	if err := r.Start(ctx); err != nil {
		t.Fatalf("second Start = %v", err)
	}
	defer func() { _ = r.Stop(ctx) }()
	b.deliver("gh/a/set", []byte("on"), false)
	b.deliver("gh/b/set", []byte("on"), false)
	r.WaitIdle()
	if n := rc.count(); n != 2 {
		t.Errorf("%d commands ran, want 2", n)
	}
}

// Resubscribe, the step of the connect hook, makes up for a Start that failed
// because the broker was away.
func TestResubscribeMakesUpForAFailedStart(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	b := newCmdBroker()
	b.failSubscribe = func(string) error { return errBrokerSlow }
	rc := &recorder{}
	r := quietRouter(t, b, CommandConfig{})
	if err := r.Handle("gh/a/set", rc.handle); err != nil {
		t.Fatal(err)
	}
	if err := r.Start(ctx); err == nil {
		t.Fatal("no error")
	}
	b.failSubscribe = nil
	if err := r.Resubscribe(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Stop(ctx) }()
	b.deliver("gh/a/set", []byte("on"), false)
	r.WaitIdle()
	if n := rc.count(); n != 1 {
		t.Errorf("%d commands ran, want 1", n)
	}
	// A consumer still retrying Start learns once that it is started.
	if err := r.Start(ctx); err != nil {
		t.Errorf("the retried Start = %v", err)
	}
	if err := r.Start(ctx); !errors.Is(err, ErrRouterStarted) {
		t.Errorf("one more Start = %v, want ErrRouterStarted", err)
	}
}

// AnnounceOnline, the first step of the connect hook, makes up for a
// WatchBirth that failed.
func TestAnnounceOnlineMakesUpForAFailedWatchBirth(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFake()
	resynced := make(chan int, 1)
	r := New(f, Config{StatusTopic: "b/status", Logger: discardLogger(), OnResync: func(n int, _ error) { resynced <- n }})
	defer r.Close()
	if _, err := r.Publish(ctx, "homeassistant/sensor/n/o/config", []byte(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	if err := r.AnnounceOnline(ctx); err != nil {
		t.Fatal(err)
	}
	if n := f.subscriptions(); n != 0 {
		t.Fatalf("%d subscriptions before WatchBirth was called", n)
	}
	f.failSubscribe = errBrokerSlow
	if err := r.WatchBirth(ctx); err == nil {
		t.Fatal("no error")
	}
	if err := r.AnnounceOnline(ctx); err != nil {
		t.Fatalf("a birth subscribe that fails again is not the marker's failure: %v", err)
	}
	f.failSubscribe = nil
	if err := r.AnnounceOnline(ctx); err != nil {
		t.Fatal(err)
	}
	if err := f.Publish(ctx, r.BirthTopic(), []byte(BirthPayload), 1, false); err != nil {
		t.Fatal(err)
	}
	select {
	case n := <-resynced:
		if n != 1 {
			t.Errorf("replayed %d configs, want 1", n)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the birth message replayed nothing")
	}
}

// A status object offered during an outage is what the replay sends, and the
// next observation of the same value is a repeat.
func TestReplaySendsTheStatusObjectOfferedDuringTheOutage(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFake()
	p := NewStatePublisher(f, StateConfig{})
	at := time.UnixMilli(1000)
	_, _ = p.PublishStatus(ctx, "door", Observation{Value: false, At: at})
	f.setFailPublish(failOnly("door"))
	if _, err := p.PublishStatus(ctx, "door", Observation{Value: true, At: at.Add(time.Second)}); err == nil {
		t.Fatal("no error")
	}
	f.setFailPublish(nil)
	if _, err := p.Republish(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.retainedText("door"); got != `{"val":true,"ts":2000,"lc":2000}` {
		t.Errorf("door = %s", got)
	}
	if sent, err := p.PublishStatus(ctx, "door", Observation{Value: true, At: at.Add(2 * time.Second)}); sent || err != nil {
		t.Errorf("repeat: sent=%v err=%v", sent, err)
	}
}

// An older write that fails late does not replace the newer value.
func TestALateFailureKeepsTheNewerValue(t *testing.T) {
	t.Parallel()
	p := NewStatePublisher(newFake(), StateConfig{})
	p.mu.Lock()
	older, newer := p.stampLocked("t"), p.stampLocked("t")
	p.mu.Unlock()
	p.settleSent("t", []byte("new"), newer, 0, nil)
	p.settleFailed("t", []byte("old"), older, nil)
	if e := p.published["t"]; string(e.payload) != "new" || e.gated {
		t.Errorf("after a late failure: %q gated=%v", e.payload, e.gated)
	}
	p.settleSent("t", []byte("old"), older, 0, nil)
	if e := p.published["t"]; string(e.payload) != "new" || e.gated {
		t.Errorf("after a late success: %q gated=%v", e.payload, e.gated)
	}
}
