// SPDX-License-Identifier: MIT
// Copyright (C) 2026 go-hamqtt authors.

package publisher

import (
	"context"
	"sync"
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
	handlers := make([]Handler, 0, len(f.subs))
	for filter, h := range f.subs {
		if matches(filter, topic) {
			handlers = append(handlers, h)
		}
	}
	f.mu.Unlock()
	// Fanned out before Publish returns, exactly as a broker does — which
	// is what makes the in-flight claim in Runtime.announced necessary.
	//
	// A live publish reaches a subscriber with RETAIN 0 whatever flag it
	// was sent with: a broker forwards it so unless the subscription asked
	// for Retain As Published, which nothing in this module does (MQTT 5.0
	// §3.3.1.3). A fake that forwarded the sender's flag would make a live
	// publish look like the broker's replay of a retained one, and every
	// "only retained configs count" rule untestable.
	for _, h := range handlers {
		h(topic, payload, false)
	}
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
		if !matches(filter, t) {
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
	f.mu.Unlock()
	for _, d := range replay {
		for _, oh := range d.handlers {
			oh(d.topic, d.payload, true)
		}
	}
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

func (f *fakeTransport) seed(topic string, payload []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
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
