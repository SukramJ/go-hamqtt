// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package publisher

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	hacatalog "sukramj.dev/go-ha-catalog"

	"sukramj.dev/go-hamqtt/discovery"
)

// TestARetractionInFlightAcrossAResetIsSentAgain: a call whose retraction
// is in flight while another call notices the new connection and resets
// must not record that retraction as done for the new connection — it may
// have gone to the dying socket (HQ-P1-conc-51).
func TestARetractionInFlightAcrossAResetIsSentAgain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newGenerationalFake()
	r := New(f, Config{})
	legacy := EntityConfigTopic("", "sensor", "ccu_abc", "temperature")
	f.seed(legacy, []byte(`{"old":1}`))

	var once sync.Once
	f.failPublish = func(topic string) error {
		if topic == legacy {
			once.Do(func() {
				// The connection drops with the retraction unapplied, and
				// another call sees the new generation and resets.
				// checkGeneration takes only r.mu, which the publishing
				// call does not hold across the transport call.
				f.reconnect()
				r.checkGeneration()
			})
		}
		return nil
	}
	if _, err := r.PublishBundle(ctx, testBundle()); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.failPublish = nil
	f.retained[legacy] = []byte(`{"old":1}`) // the retraction never applied
	f.mu.Unlock()

	b := testBundle()
	b.Device.Name = "Thermostat 2"
	if _, err := r.PublishBundle(ctx, b); err != nil {
		t.Fatal(err)
	}
	if f.holds(legacy) {
		t.Fatal("the new connection trusted a retraction sent on the old one; the per-entity config is still retained")
	}
}

// TestAComponentRepublishedBetweenTwoDocumentsIsRetractedAgain: bundle →
// component → bundle on one connection; the per-entity config the component
// call wrote must be retracted before the second document (HQ-P1-conc-52).
func TestAComponentRepublishedBetweenTwoDocumentsIsRetractedAgain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFake()
	r := New(f, Config{})
	b := testBundle()
	if _, err := r.PublishBundle(ctx, b); err != nil {
		t.Fatal(err)
	}
	entity := EntityConfigTopic("", "sensor", "ccu_abc", "temperature")
	if _, err := r.PublishComponent(ctx, "ccu_abc", "temperature", b.Components["temperature"]); err != nil {
		t.Fatal(err)
	}
	if !f.holds(entity) {
		t.Fatal("PublishComponent did not write the per-entity config")
	}
	b2 := testBundle()
	b2.Device.Name = "Thermostat 2"
	if _, err := r.PublishBundle(ctx, b2); err != nil {
		t.Fatal(err)
	}
	if f.holds(entity) {
		t.Fatal("the second document was published beside the per-entity config; Home Assistant refuses it")
	}
}

// keptFixture publishes containBundle with its withheld component's old
// per-entity config retained, and returns that topic.
func keptFixture(t *testing.T, f *fakeTransport, r *Runtime) string {
	t.Helper()
	oldBad := EntityConfigTopic("", "sensor", "ccu_dev1", "bad")
	f.seed(oldBad, []byte(`{"old":"bad"}`))
	if _, err := r.PublishBundle(context.Background(), containBundle()); err != nil {
		t.Fatal(err)
	}
	if got := r.Kept(); !slices.Equal(got, []string{oldBad}) {
		t.Fatalf("Kept = %v", got)
	}
	return oldBad
}

// TestAFailedDocumentKeepsWhatTheRetainedOneWithholds: until the new
// document is on the broker, the old one is what Home Assistant reads, and
// the per-entity config it withholds must survive a sweep (HQ-P1-err-50).
func TestAFailedDocumentKeepsWhatTheRetainedOneWithholds(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFake()
	r := New(f, Config{Contain: &discovery.ContainOptions{}})
	oldBad := keptFixture(t, f, r)

	b := containBundle()
	b.Components["bad"] = discovery.Component{
		Platform: hacatalog.PlatformSensor, UniqueID: "ccu_dev1_bad", StateTopic: "ccu/dev1/bad",
	}
	doc := BundleConfigTopic("", "ccu_dev1")
	f.mu.Lock()
	f.failPublish = func(topic string) error {
		if topic == doc {
			return errBrokerGone
		}
		return nil
	}
	f.mu.Unlock()
	// The supersede step retracts the newly published component's old
	// config; seed it back so the sweep has the case the row measured.
	if _, err := r.PublishBundle(ctx, b); !errors.Is(err, errBrokerGone) {
		t.Fatalf("PublishBundle = %v, want the document failure", err)
	}
	f.mu.Lock()
	f.failPublish = nil
	f.mu.Unlock()
	f.seed(oldBad, []byte(`{"old":"bad"}`))
	if _, err := r.Sweep(ctx, SweepRequest{Owns: ownsNode("ccu_"), Window: testWindow}); err != nil {
		t.Fatal(err)
	}
	if !f.holds(oldBad) {
		t.Fatal("the sweep deleted the per-entity config the retained document still withholds")
	}
}

// TestRetractingADocumentReleasesWhatItKept: a removed device's withheld
// per-entity configs are no longer spared by the sweep (HQ-P1-disc-50).
func TestRetractingADocumentReleasesWhatItKept(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, retract := range map[string]func(r *Runtime, doc string) error{
		"Retract": func(r *Runtime, doc string) error { return r.Retract(ctx, doc) },
		"empty Publish": func(r *Runtime, doc string) error {
			_, err := r.Publish(ctx, doc, nil)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFake()
			r := New(f, Config{Contain: &discovery.ContainOptions{}})
			oldBad := keptFixture(t, f, r)
			if err := retract(r, BundleConfigTopic("", "ccu_dev1")); err != nil {
				t.Fatal(err)
			}
			if got := r.Kept(); len(got) != 0 {
				t.Fatalf("Kept = %v after the document was retracted", got)
			}
			if _, err := r.Sweep(ctx, SweepRequest{Owns: ownsNode("ccu_"), Window: testWindow}); err != nil {
				t.Fatal(err)
			}
			if f.holds(oldBad) {
				t.Fatal("the removed device's per-entity config survived the sweep")
			}
		})
	}
}

// TestPublishBundleRefusesANodeIDHomeAssistantIgnores: without Contain too
// (HQ-P1-disc-51).
func TestPublishBundleRefusesANodeIDHomeAssistantIgnores(t *testing.T) {
	t.Parallel()
	for _, id := range []string{"", "a b", "dev/1", "dev+"} {
		f := newFake()
		b := testBundle()
		b.NodeID = id
		if _, err := New(f, Config{}).PublishBundle(context.Background(), b); !errors.Is(err, discovery.ErrUnpublishable) {
			t.Errorf("node id %q: err = %v, want ErrUnpublishable", id, err)
		}
		if n := f.count("publish"); n != 0 {
			t.Errorf("node id %q: %d publishes", id, n)
		}
	}
}

// TestRetractSkipsAnEmptyTopic: one rule with StatePublisher.Evict
// (HQ-P1-err-51).
func TestRetractSkipsAnEmptyTopic(t *testing.T) {
	t.Parallel()
	f := newFake()
	if err := New(f, Config{}).Retract(context.Background(), "", ""); err != nil {
		t.Fatal(err)
	}
	if n := f.count("publish"); n != 0 {
		t.Fatalf("%d publishes for empty topics", n)
	}
}

// TestADocumentCollidingWithAnotherDeviceIsRefused is decision 69's check
// (HQ-P1-data-161): UniqueID joins its parts with `_`, so ("a_b", "c") and
// ("a", "b_c") meet, and two device ids can slug to one node id.
func TestADocumentCollidingWithAnotherDeviceIsRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFake()
	r := New(f, Config{})
	if _, err := r.PublishBundle(ctx, testBundleFor("dev_a")); err != nil {
		t.Fatal(err)
	}

	sameNode := testBundleFor("dev_a")
	sameNode.Device.Identifiers = []string{"another device"}
	if _, err := r.PublishBundle(ctx, sameNode); !errors.Is(err, ErrDeviceCollision) {
		t.Errorf("same node id, other device: err = %v", err)
	}

	sameUnique := testBundleFor("dev_b")
	c := sameUnique.Components["temperature"]
	c.UniqueID = "dev_a_u1"
	sameUnique.Components["temperature"] = c
	if _, err := r.PublishBundle(ctx, sameUnique); !errors.Is(err, ErrDeviceCollision) {
		t.Errorf("same unique id on another device: err = %v", err)
	}

	// The same device again is an update, not a collision; and a retracted
	// document releases what it held.
	again := testBundleFor("dev_a")
	again.Device.Name = "renamed"
	if _, err := r.PublishBundle(ctx, again); err != nil {
		t.Errorf("republish of the same device: %v", err)
	}
	if err := r.Retract(ctx, BundleConfigTopic("", "dev_a")); err != nil {
		t.Fatal(err)
	}
	if _, err := r.PublishBundle(ctx, sameUnique); err != nil {
		t.Errorf("after the first device was retracted: %v", err)
	}
}

// TestConcurrentCollidingDocumentsCannotBothPass: the claims are reserved
// before the publish, so of two concurrent documents sharing a unique id
// exactly one reaches the broker (pre-merge M1).
func TestConcurrentCollidingDocumentsCannotBothPass(t *testing.T) {
	t.Parallel()
	for range 200 {
		f := newFake()
		r := New(f, Config{})
		a, b := testBundleFor("dev_a"), testBundleFor("dev_b")
		c := b.Components["temperature"]
		c.UniqueID = a.Components["temperature"].UniqueID
		b.Components["temperature"] = c
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i, bundle := range []*discovery.Bundle{a, b} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, errs[i] = r.PublishBundle(context.Background(), bundle)
			}()
		}
		wg.Wait()
		refused := 0
		for _, err := range errs {
			if errors.Is(err, ErrDeviceCollision) {
				refused++
			} else if err != nil {
				t.Fatal(err)
			}
		}
		if refused != 1 {
			t.Fatalf("%d of two colliding documents refused, want exactly one", refused)
		}
		checkClaimIndex(t, r)
	}
}

// TestASupersededDocumentReleasesItsClaims: PublishComponent retracts the
// document through the supersede step, which must release what it kept and
// claimed (pre-merge M2).
func TestASupersededDocumentReleasesItsClaims(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFake()
	r := New(f, Config{})
	b := testBundleFor("dev_a")
	if _, err := r.PublishBundle(ctx, b); err != nil {
		t.Fatal(err)
	}
	for key, comp := range b.Components {
		if _, err := r.PublishComponent(ctx, "dev_a", key, comp); err != nil {
			t.Fatal(err)
		}
	}
	moved := testBundleFor("dev_a")
	moved.NodeID = "dev_a2"
	if _, err := r.PublishBundle(ctx, moved); err != nil {
		t.Fatalf("the superseded document still claims its unique ids: %v", err)
	}
}
