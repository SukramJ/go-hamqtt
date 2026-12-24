// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package publisher

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"sukramj.dev/go-hamqtt/discovery"
)

// writeHookTransport runs a hook before and after each Publish, outside the
// fake's lock, so a test can put a second runtime call at an exact point of
// a first one's write.
type writeHookTransport struct {
	*fakeTransport
	before func(topic string, payload []byte) error
	after  func(topic string, payload []byte)
}

func (h *writeHookTransport) Publish(ctx context.Context, topic string, payload []byte, qos byte, retain bool) error {
	if h.before != nil {
		if err := h.before(topic, payload); err != nil {
			return err
		}
	}
	err := h.fakeTransport.Publish(ctx, topic, payload, qos, retain)
	if h.after != nil {
		h.after(topic, payload)
	}
	return err
}

// publishBeside starts a PublishBundle from inside a transport hook and
// returns once it has either finished or is waiting for the write the hook
// sits in. Synchronous on both sides, so the interleaving does not depend
// on the scheduler: without the wait the bundle completes before the hook
// returns; with it, the bundle is parked on the retraction.
func publishBeside(r *Runtime, b *discovery.Bundle) <-chan error {
	done := make(chan error, 1)
	waiting := make(chan struct{})
	var once sync.Once
	r.mu.Lock()
	r.retractWait = func(string) { once.Do(func() { close(waiting) }) }
	r.mu.Unlock()
	go func() {
		_, err := r.PublishBundle(context.Background(), b)
		done <- err
	}()
	select {
	case err := <-done:
		done <- err
	case <-waiting:
	}
	return done
}

// collidingWith returns another device's bundle carrying one of b's unique
// ids: decision 69's check must refuse it while b is declared.
func collidingWith(b *discovery.Bundle) *discovery.Bundle {
	other := testBundleFor("dev_other")
	c := other.Components["temperature"]
	c.UniqueID = b.Components["temperature"].UniqueID
	other.Components["temperature"] = c
	return other
}

// checkClaimIndex asserts the claim index at rest: every indexed key is
// held by the document it points at, and every declared document's keys
// are indexed to it.
func checkClaimIndex(t *testing.T, r *Runtime) {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	for key, topic := range r.uniques {
		if o := r.owners[topic]; !o.uniques[key] || o.sharesIdentity(key) {
			t.Errorf("index holds %q for %s, which does not claim it there", key, topic)
		}
		if _, both := r.shared[key]; both {
			t.Errorf("%q is in both the exclusive and the shared index", key)
		}
	}
	for key, n := range r.uniqueRefs {
		if _, indexed := r.uniques[key]; !indexed || n != 1 {
			t.Errorf("at rest %q has %d holders (indexed %v), want exactly its owner", key, n, indexed)
		}
	}
	for key, holds := range r.shared {
		for h, n := range holds {
			if o := r.owners[h.topic]; !o.sharesIdentity(key) || o.sig != h.sig || n != 1 {
				t.Errorf("at rest shared %q has %d holds by %s, which does not share it under that identity", key, n, h.topic)
			}
		}
	}
	for topic, o := range r.owners {
		for key := range o.uniques {
			if o.sharesIdentity(key) {
				if r.shared[key][sharedHold{topic, o.sig}] != 1 {
					t.Errorf("%s shares %q, the shared index does not hold it", topic, key)
				}
				continue
			}
			if r.uniques[key] != topic {
				t.Errorf("%s claims %q, the index says %q", topic, key, r.uniques[key])
			}
		}
	}
}

// A sweep that re-checked a retained document as unclaimed and is about to
// retract it, while the device comes back and its document is published:
// the publish waits for the retraction and lands after it, so the broker
// keeps the live document and the runtime keeps declaring and claiming it.
func TestADocumentPublishedBesideTheSweepsRetractionSurvives(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := &writeHookTransport{fakeTransport: newFake()}
	r := New(f, Config{})
	doc := BundleConfigTopic("", "dev_a")
	f.seed(doc, []byte(`{"previous":"build"}`))
	var done <-chan error
	var fired atomic.Bool
	f.before = func(topic string, payload []byte) error {
		if topic == doc && len(payload) == 0 {
			if fired.CompareAndSwap(false, true) {
				done = publishBeside(r, testBundleFor("dev_a"))
			}
		}
		return nil
	}
	if _, err := r.Sweep(ctx, SweepRequest{Owns: ownsAll, Window: testWindow}); err != nil {
		t.Fatal(err)
	}
	if done == nil {
		t.Fatal("fixture: the sweep did not retract the previous document")
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	f.before = nil
	if !f.holds(doc) {
		t.Error("the document published beside the sweep was retracted on the broker")
	}
	if got := r.Declared(); !slices.Contains(got, doc) {
		t.Errorf("Declared = %v: the runtime forgot the live document", got)
	}
	if _, err := r.PublishBundle(ctx, collidingWith(testBundleFor("dev_a"))); !errors.Is(err, ErrDeviceCollision) {
		t.Errorf("a colliding device passed: %v", err)
	}
	checkClaimIndex(t, r)
}

// The other order: the device comes back while the sweep's retraction is
// on its way back. The memos the sweep settles must not drop what the
// publish beside it recorded.
func TestADocumentPublishedAfterTheSweepsRetractionStaysDeclared(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := &writeHookTransport{fakeTransport: newFake()}
	r := New(f, Config{})
	doc := BundleConfigTopic("", "dev_a")
	f.seed(doc, []byte(`{"previous":"build"}`))
	var done <-chan error
	var fired atomic.Bool
	f.after = func(topic string, payload []byte) {
		if topic == doc && len(payload) == 0 {
			if fired.CompareAndSwap(false, true) {
				done = publishBeside(r, testBundleFor("dev_a"))
			}
		}
	}
	if _, err := r.Sweep(ctx, SweepRequest{Owns: ownsAll, Window: testWindow}); err != nil {
		t.Fatal(err)
	}
	if done == nil {
		t.Fatal("fixture: the sweep did not retract the previous document")
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	f.after = nil
	if !f.holds(doc) {
		t.Error("the broker lost the document")
	}
	if got := r.Declared(); !slices.Contains(got, doc) {
		t.Errorf("Declared = %v: the broker holds the document, the runtime forgot it", got)
	}
	if _, err := r.PublishBundle(ctx, collidingWith(testBundleFor("dev_a"))); !errors.Is(err, ErrDeviceCollision) {
		t.Errorf("a colliding device passed: %v", err)
	}
	checkClaimIndex(t, r)
}

// A sweep that runs while a PublishBundle is in its supersede step must
// leave that document alone, and with it the per-entity config of the
// component containment withheld: that config is what still describes the
// entity.
func TestTheSweepLeavesADocumentBeingPublishedAlone(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := &writeHookTransport{fakeTransport: newFake()}
	r := New(f, Config{Contain: &discovery.ContainOptions{}})
	doc := BundleConfigTopic("", "ccu_dev1")
	oldBad := EntityConfigTopic("", "sensor", "ccu_dev1", "bad")
	oldTemp := EntityConfigTopic("", "sensor", "ccu_dev1", "temp")
	f.seed(doc, []byte(`{"previous":"build"}`))
	f.seed(oldBad, []byte(`{"old":"bad"}`))
	f.seed(oldTemp, []byte(`{"old":"temp"}`))
	var res SweepResult
	var fired atomic.Bool
	f.before = func(topic string, payload []byte) error {
		if topic == oldTemp && len(payload) == 0 {
			if fired.CompareAndSwap(false, true) {
				var err error
				res, err = r.Sweep(ctx, SweepRequest{Owns: ownsAll, Window: testWindow})
				if err != nil {
					t.Error(err)
				}
			}
		}
		return nil
	}
	if _, err := r.PublishBundle(ctx, containBundle()); err != nil {
		t.Fatal(err)
	}
	f.before = nil
	if slices.Contains(res.Retracted, doc) {
		t.Errorf("the sweep retracted the document being published: %v", res.Retracted)
	}
	if !f.holds(oldBad) {
		t.Errorf("the sweep retracted the withheld component's config: %v", res.Retracted)
	}
	if got := r.Kept(); !slices.Equal(got, []string{oldBad}) {
		t.Errorf("Kept = %v, want [%s]", got, oldBad)
	}
}

// A Retract of a document while its PublishBundle is in flight releases
// what the previous publish claimed, not the reservation of the one in
// flight: the document that ends up on the broker keeps its unique ids.
func TestARetractBesidePublishBundleKeepsTheNewDocumentsClaims(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := &writeHookTransport{fakeTransport: newFake()}
	r := New(f, Config{})
	doc := BundleConfigTopic("", "dev_a")
	if _, err := r.PublishBundle(ctx, testBundleFor("dev_a")); err != nil {
		t.Fatal(err)
	}
	var fired atomic.Bool
	f.before = func(topic string, payload []byte) error {
		if topic == doc && len(payload) > 0 {
			if fired.CompareAndSwap(false, true) {
				if err := r.Retract(ctx, doc); err != nil {
					t.Errorf("retract: %v", err)
				}
			}
		}
		return nil
	}
	update := testBundleFor("dev_a")
	update.Device.Name = "renamed"
	if _, err := r.PublishBundle(ctx, update); err != nil {
		t.Fatal(err)
	}
	f.before = nil
	if !f.holds(doc) {
		t.Fatal("fixture: the update is not on the broker")
	}
	if _, err := r.PublishBundle(ctx, collidingWith(update)); !errors.Is(err, ErrDeviceCollision) {
		t.Errorf("the document on the broker lost its unique ids: a colliding device passed: %v", err)
	}
	checkClaimIndex(t, r)
}

// Two PublishBundle calls for one document, the first failing while the
// second is in flight: the failure releases only its own reservation.
func TestAFailedPublishBesideASuccessfulOneKeepsTheClaims(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := &writeHookTransport{fakeTransport: newFake()}
	r := New(f, Config{})
	doc := BundleConfigTopic("", "dev_a")
	var calls atomic.Int32
	firstIn, secondIn, releaseSecond := make(chan struct{}), make(chan struct{}), make(chan struct{})
	f.before = func(topic string, payload []byte) error {
		if topic != doc || len(payload) == 0 {
			return nil
		}
		switch calls.Add(1) {
		case 1:
			close(firstIn)
			<-secondIn
			return errors.New("breaker open")
		case 2:
			close(secondIn)
			<-releaseSecond
		}
		return nil
	}
	first := make(chan error, 1)
	go func() {
		_, err := r.PublishBundle(ctx, testBundleFor("dev_a"))
		first <- err
	}()
	<-firstIn
	second := testBundleFor("dev_a")
	second.Device.Name = "renamed"
	done := make(chan error, 1)
	go func() { _, err := r.PublishBundle(ctx, second); done <- err }()
	if err := <-first; err == nil {
		t.Fatal("fixture: the first publish did not fail")
	}
	close(releaseSecond)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	f.before = nil
	if _, err := r.PublishBundle(ctx, collidingWith(second)); !errors.Is(err, ErrDeviceCollision) {
		t.Errorf("the live document lost its unique ids: a colliding device passed: %v", err)
	}
	checkClaimIndex(t, r)
}

// A retraction that settles after a newer write of the same topic started
// leaves that write's memos alone: the document published beside a Retract
// is on the broker, so the runtime keeps declaring and claiming it.
func TestARetractSettlingAfterANewerPublishKeepsItDeclared(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := &writeHookTransport{fakeTransport: newFake()}
	r := New(f, Config{})
	doc := BundleConfigTopic("", "dev_a")
	if _, err := r.PublishBundle(ctx, testBundleFor("dev_a")); err != nil {
		t.Fatal(err)
	}
	update := testBundleFor("dev_a")
	update.Device.Name = "renamed"
	var fired atomic.Bool
	f.after = func(topic string, payload []byte) {
		if topic == doc && len(payload) == 0 && fired.CompareAndSwap(false, true) {
			if _, err := r.PublishBundle(ctx, update); err != nil {
				t.Errorf("publish: %v", err)
			}
		}
	}
	if err := r.Retract(ctx, doc); err != nil {
		t.Fatal(err)
	}
	f.after = nil
	if !f.holds(doc) {
		t.Fatal("fixture: the update is not on the broker")
	}
	if got := r.Declared(); !slices.Contains(got, doc) {
		t.Errorf("Declared = %v: the retraction's settle forgot the newer document", got)
	}
	if _, err := r.PublishBundle(ctx, collidingWith(update)); !errors.Is(err, ErrDeviceCollision) {
		t.Errorf("a colliding device passed: %v", err)
	}
	checkClaimIndex(t, r)
}
