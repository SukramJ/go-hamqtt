// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package publisher

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
)

// op is one transport call, recorded in order.
//
// Order is the point of the whole fixture: the single most expensive fact
// this package encodes — retract first, publish second — is invisible to a
// test that only checks which topics were written.
type op struct {
	kind    string // "publish", "subscribe", "unsubscribe"
	topic   string
	payload []byte
	qos     byte
	retain  bool
}

// fakeTransport is a broker that remembers. Retained holds what a real one
// would replay to a fresh subscriber, which is what the orphan sweep reads.
type fakeTransport struct {
	mu       sync.Mutex
	ops      []op
	retained map[string][]byte
	subs     map[string]Handler

	// failPublish, when set, decides an error per topic.
	failPublish func(topic string) error
	// failSubscribe fails every Subscribe when set.
	failSubscribe error
	// onUnsubscribe runs when the snapshot window is torn down, which is
	// the one moment between the window closing and the retractions
	// starting — where a late claim has to be injected to exercise the
	// second claim check.
	onUnsubscribe func()
	// failUnsubscribe decides an error per filter.
	//
	// It exists because an unconditional `return nil` here made every
	// tear-down error branch in the package unreachable from a test — a
	// broker that refuses an UNSUBSCRIBE, or a connection lost between the
	// snapshot and the retractions, is exactly when a sweep must not report
	// a clean run. A fixture that cannot fail is a fixture that certifies
	// nothing about the failure paths, which is how the sweep's own
	// tear-down handling reached review untested.
	failUnsubscribe func(filter string) error

	// hold queues every delivery instead of running it inside the call
	// that caused it; flush runs the queue. A broker answers on its own
	// schedule: go-mqtt's Subscribe returns on the SUBACK and the retained
	// copies arrive on the read loop afterwards, and a live echo may come
	// before or after the PUBACK. Synchronous delivery is one of those
	// orders; asyncDelivery is the other (HQ-P3-test-05).
	hold    bool
	pending []func()
}

// asyncDelivery switches the fake to deliver after the call returns: every
// delivery is queued and a goroutine flushes the queue until the test ends.
func (f *fakeTransport) asyncDelivery(t *testing.T) {
	t.Helper()
	f.mu.Lock()
	f.hold = true
	f.mu.Unlock()
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(200 * time.Microsecond)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tick.C:
				f.flush()
			}
		}
	}()
	t.Cleanup(func() { close(stop); <-done })
}

// flush runs the queued deliveries in the order they were made.
func (f *fakeTransport) flush() {
	f.mu.Lock()
	q := f.pending
	f.pending = nil
	f.mu.Unlock()
	for _, d := range q {
		d()
	}
}

// r3iFanout is the live delivery go-mqtt and a broker produce, shared by
// both fakes of this package — of a transport without No Local: the
// runtime's own publishes are echoed to its subscriptions, which
// publisher/gomqtt suppresses on every non-shared filter: the broker sends one copy per matching
// subscription, and go-mqtt hands every identifier-less copy to every
// matching handler (go-mqtt v1.9.0 pump.go:863-960, measured there against
// Mosquitto 2.1.2). So n overlapping subscriptions mean n×n handler calls.
// It returns the matching handlers and the deliveries to run.
func r3iFanout(subs map[string]Handler, topic string, payload []byte, retained bool) (targets []Handler, run func()) {
	for filter, h := range subs {
		if MatchFilter(filter, topic) {
			targets = append(targets, h)
		}
	}
	return targets, func() {
		for range targets {
			for _, h := range targets {
				h(topic, payload, retained)
			}
		}
	}
}

func newFake() *fakeTransport {
	return &fakeTransport{retained: map[string][]byte{}, subs: map[string]Handler{}}
}

func (f *fakeTransport) Publish(_ context.Context, topic string, payload []byte, qos byte, retain bool) error {
	f.mu.Lock()
	if f.failPublish != nil {
		if err := f.failPublish(topic); err != nil {
			f.mu.Unlock()
			return err
		}
	}
	f.ops = append(f.ops, op{kind: "publish", topic: topic, payload: append([]byte(nil), payload...), qos: qos, retain: retain})
	if retain {
		if len(payload) == 0 {
			delete(f.retained, topic)
		} else {
			f.retained[topic] = append([]byte(nil), payload...)
		}
	}
	_, deliver := r3iFanout(f.subs, topic, append([]byte(nil), payload...), false)
	if f.hold {
		f.pending = append(f.pending, deliver)
		f.mu.Unlock()
		return nil
	}
	f.mu.Unlock()
	// By default fanned out before Publish returns. A broker may deliver
	// the echo before or after the PUBACK; this is the earlier of the two
	// orders, and the one that makes the in-flight claim in
	// Runtime.announced necessary against another publisher (over
	// publisher/gomqtt, No Local keeps the runtime's own echo away).
	// asyncDelivery gives the later one.
	//
	// A live publish reaches a subscriber with RETAIN 0 whatever flag it
	// was sent with: a broker forwards it so unless the subscription asked
	// for Retain As Published, which nothing in this module does (MQTT 5.0
	// §3.3.1.3). A fake that forwarded the sender's flag would make a live
	// publish look like the broker's replay of a retained one, and every
	// "only retained configs count" rule untestable.
	deliver()
	return nil
}

func (f *fakeTransport) Subscribe(_ context.Context, filter string, qos byte, h Handler) error {
	f.mu.Lock()
	if f.failSubscribe != nil {
		err := f.failSubscribe
		f.mu.Unlock()
		return err
	}
	f.ops = append(f.ops, op{kind: "subscribe", topic: filter, qos: qos})
	f.subs[filter] = h
	type delivery struct {
		topic    string
		payload  []byte
		handlers []Handler
	}
	var replay []delivery
	for t, p := range f.retained {
		// MQTT 5.0 §4.8.2: no retained message is sent for a new shared
		// subscription.
		if strings.HasPrefix(filter, "$share/") || !matches(filter, t) {
			continue
		}
		// The broker's replay for the new filter is an ordinary PUBLISH
		// on the client, and go-mqtt hands an identifier-less PUBLISH to
		// every unstamped subscription whose filter matches it, not only
		// to the one just made (go-mqtt v1.9.0 pump.go:906-923). Two
		// overlapping subscriptions on one client therefore each see the
		// other's replay; a fake that delivered to the new handler alone
		// hid that cross-delivery from every test.
		d := delivery{topic: t, payload: p}
		for other, oh := range f.subs {
			if matches(other, t) {
				d.handlers = append(d.handlers, oh)
			}
		}
		replay = append(replay, d)
	}
	run := func() {
		for _, d := range replay {
			for _, oh := range d.handlers {
				oh(d.topic, d.payload, true)
			}
		}
	}
	if f.hold {
		f.pending = append(f.pending, run)
		f.mu.Unlock()
		return nil
	}
	f.mu.Unlock()
	run()
	return nil
}

func (f *fakeTransport) Unsubscribe(_ context.Context, filter string) error {
	f.mu.Lock()
	fail := f.failUnsubscribe
	f.ops = append(f.ops, op{kind: "unsubscribe", topic: filter})
	delete(f.subs, filter)
	hook := f.onUnsubscribe
	f.mu.Unlock()
	if hook != nil {
		hook()
	}
	if fail != nil {
		return fail(filter)
	}
	return nil
}

// matches is MQTT filter matching, `+` and `#` included, so that a test
// subscribing the two config shapes sees what a broker would send it.
func matches(filter, topic string) bool { return MatchFilter(filter, topic) }

// publishes returns the topics published, in order.
func (f *fakeTransport) publishes() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, o := range f.ops {
		if o.kind == "publish" {
			out = append(out, o.topic)
		}
	}
	return out
}

// retractions returns the topics cleared with an empty retained payload.
func (f *fakeTransport) retractions() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, o := range f.ops {
		if o.kind == "publish" && len(o.payload) == 0 {
			out = append(out, o.topic)
		}
	}
	return out
}

func (f *fakeTransport) count(kind string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, o := range f.ops {
		if o.kind == kind {
			n++
		}
	}
	return n
}

// reset forgets the recorded calls without touching what the broker
// retains, which is how a test says "a new connection starts here".
func (f *fakeTransport) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ops = nil
}

// seed sets what the broker retains on topic. An empty payload deletes it,
// as a retained PUBLISH with an empty payload does: a broker never replays
// an empty retained message.
func (f *fakeTransport) seed(topic string, payload []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(payload) == 0 {
		delete(f.retained, topic)
		return
	}
	f.retained[topic] = payload
}

// holds reports whether the broker still retains a non-empty payload on the
// topic, which is the only way to tell a retraction that happened from one
// that was merely reported.
func (f *fakeTransport) holds(topic string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.retained[topic]) > 0
}
