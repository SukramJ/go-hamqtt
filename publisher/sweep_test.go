// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package publisher

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

const testWindow = 20 * time.Millisecond

func ownsNode(prefix string) func(ConfigTopic) bool {
	return func(t ConfigTopic) bool { return strings.HasPrefix(t.NodeID, prefix) }
}

// TestSweepRecognisesBothFormsAndSparesWhatWasPublished is the sweep's whole
// contract in one pass: a leftover per-entity config and a leftover device
// document both go, an entity this process just published stays, and another
// integration's tree is never touched.
//
// Matching only the per-entity form is the measured defect this pins against:
// it made every device document invisible — never inspected, never cleared,
// retained forever by a broker no consumer would ever claim it from again.
func TestSweepRecognisesBothFormsAndSparesWhatWasPublished(t *testing.T) {
	t.Parallel()
	f := newFake()
	// The broker's retained tree at boot: two leftovers of ours in the two
	// forms, one config we are about to re-publish, and one belonging to a
	// parallel deployment.
	f.seed("homeassistant/sensor/ccu_old/temperature/config", []byte(`{"old":1}`))
	f.seed("homeassistant/device/ccu_gone/config", []byte(`{"old":2}`))
	f.seed("homeassistant/sensor/ccu_live/temperature/config", []byte(`{"live":0}`))
	f.seed("homeassistant/sensor/zigbee_thing/x/config", []byte(`{"theirs":1}`))
	// An already-cleared topic: the broker holds nothing there and replays
	// nothing, so retracting it again would be a message for nothing.
	f.seed("homeassistant/sensor/ccu_empty/x/config", nil)

	r := New(f, Config{})
	ctx := context.Background()
	if _, err := r.Publish(ctx, "homeassistant/sensor/ccu_live/temperature/config", []byte(`{"live":1}`)); err != nil {
		t.Fatal(err)
	}

	res, err := r.Sweep(ctx, SweepRequest{Owns: ownsNode("ccu_"), Window: testWindow})
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	slices.Sort(res.Retracted)
	want := []string{
		"homeassistant/device/ccu_gone/config",
		"homeassistant/sensor/ccu_old/temperature/config",
	}
	if !reflect.DeepEqual(res.Retracted, want) {
		t.Fatalf("retracted %v want %v", res.Retracted, want)
	}
	// Inspected counts every owned config the window delivered, including
	// the live one. The pair is what tells "the window saw nothing" apart
	// from "the window saw everything and nothing was orphaned".
	if res.Inspected != 3 {
		t.Fatalf("inspected %d want 3", res.Inspected)
	}
	if !slices.Contains(r.Declared(), "homeassistant/sensor/ccu_live/temperature/config") {
		t.Fatal("the live config must survive the sweep")
	}
	f.mu.Lock()
	_, theirs := f.retained["homeassistant/sensor/zigbee_thing/x/config"]
	f.mu.Unlock()
	if !theirs {
		t.Fatal("another integration's retained config must not be touched")
	}
}

// TestSweepRefusesWithoutAnOwnershipPredicate pins the safety property: a
// discovery prefix is shared, and a sweep that guessed at ownership would
// clear every other integration's entities on the broker.
func TestSweepRefusesWithoutAnOwnershipPredicate(t *testing.T) {
	t.Parallel()
	f := newFake()
	r := New(f, Config{})
	if _, err := r.Sweep(context.Background(), SweepRequest{}); !errors.Is(err, ErrSweepUnscoped) {
		t.Fatalf("want ErrSweepUnscoped, got %v", err)
	}
	if f.count("subscribe") != 0 {
		t.Fatal("an unscoped sweep must not even subscribe")
	}
}

// TestSweepTakesItsSubscriptionDown pins the teardown. A one-shot boot pass
// over `<prefix>/#` whose handler closes over a worklist keeps running on
// the consumer's own publishes for the rest of the process if the
// subscription is left installed — and a client that replays subscriptions
// on reconnect carries it across the very broker restart that stranded it.
func TestSweepTakesItsSubscriptionDown(t *testing.T) {
	t.Parallel()
	f := newFake()
	r := New(f, Config{})
	if _, err := r.Sweep(context.Background(), SweepRequest{Owns: func(ConfigTopic) bool { return true }, Window: testWindow}); err != nil {
		t.Fatal(err)
	}
	// One unsubscribe per filter of the one window.
	if want := len(configFilters("")); f.count("unsubscribe") != want {
		t.Fatalf("want exactly %d unsubscribes, got %d", want, f.count("unsubscribe"))
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.subs) != 0 {
		t.Fatalf("subscription left installed: %v", f.subs)
	}
}

// TestSweepReportsASubscribeFailure pins that a sweep which could not look
// says so, rather than reporting an empty result that reads like a clean
// broker.
func TestSweepReportsASubscribeFailure(t *testing.T) {
	t.Parallel()
	f := newFake()
	boom := errors.New("refused")
	f.failSubscribe = boom
	r := New(f, Config{})
	if _, err := r.Sweep(context.Background(), SweepRequest{Owns: func(ConfigTopic) bool { return true }, Window: testWindow}); !errors.Is(err, boom) {
		t.Fatalf("want the subscribe error, got %v", err)
	}
}

// TestSweepHonoursACancelledContext pins that a shutdown during a boot pass
// stops it instead of running out the window.
func TestSweepHonoursACancelledContext(t *testing.T) {
	t.Parallel()
	f := newFake()
	r := New(f, Config{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.Sweep(ctx, SweepRequest{Owns: func(ConfigTopic) bool { return true }, Window: time.Hour}); err == nil {
		t.Fatal("want an error for a cancelled sweep")
	}
}

// TestSweepKeepsWhatTheWindowSawWhenTheContextEnds is the loss the
// v0.27.0–v0.29.0 review measured: the snapshot reports the caller's context
// ending as an error even after the window has run in full, and the pass used
// to map any error to a zero result. For a report-only pass, whose only
// output IS the result, a boot context expiring on the window boundary threw
// away everything the pass was for.
//
// The body runs in a synctest bubble: the cancel fires at virtual 10 ms, when
// every goroutine of the pass is blocked on the window, so it always lands
// after the replay and never races the slot or the subscribe on a loaded
// runner.
func TestSweepKeepsWhatTheWindowSawWhenTheContextEnds(t *testing.T) {
	t.Parallel()
	synctest.Test(t, implSweepKeepsWhatTheWindowSaw)
}

func implSweepKeepsWhatTheWindowSaw(t *testing.T) {
	f := newFake()
	f.seed("homeassistant/device/ccu_gone/config", []byte(`{"old":1}`))
	r := New(f, Config{})

	// Cancelled during the window, after the retained replay has been
	// delivered: the window's verdict exists, the caller's budget does not.
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(testWindow / 2)
		cancel()
	}()

	res, err := r.Sweep(ctx, SweepRequest{
		Owns:       ownsNode("ccu_"),
		Window:     time.Hour,
		ReportOnly: true,
	})
	if err == nil {
		t.Fatal("want the context error reported — the caller decides what a partial pass is worth")
	}
	want := []string{"homeassistant/device/ccu_gone/config"}
	if !reflect.DeepEqual(res.Owned, want) || !reflect.DeepEqual(res.Unclaimed, want) {
		t.Fatalf("owned %v / unclaimed %v, want %v in both — the window's whole output was discarded",
			res.Owned, res.Unclaimed, want)
	}
	if res.Inspected != 1 {
		t.Fatalf("inspected %d, want 1", res.Inspected)
	}
}

// TestSweepTrimsTheWindowToTheBudget pins that a caller whose deadline is
// the window plus a small margin gets a shorter window rather than a pass
// that ends in DeadlineExceeded having cleared nothing.
//
// The body runs in a synctest bubble, on virtual time. On wall time the 50 ms
// left after a 150 ms window was the whole margin for the timer's wake-up,
// the unsubscribe and the retraction, and a descheduled goroutine on a
// loaded runner spent it (a Windows CI run failed with the bare context
// error). Virtual time also makes the trim itself observable: the window
// must end at exactly 200 ms - min(1 s, 200 ms / 4) = 150 ms.
func TestSweepTrimsTheWindowToTheBudget(t *testing.T) {
	t.Parallel()
	synctest.Test(t, implSweepTrimsTheWindow)
}

func implSweepTrimsTheWindow(t *testing.T) {
	f := newFake()
	f.seed("homeassistant/device/ccu_gone/config", []byte(`{"old":1}`))
	r := New(f, Config{})
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	start := time.Now()
	res, err := r.Sweep(ctx, SweepRequest{Owns: ownsNode("ccu_"), Window: time.Hour})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if len(res.Retracted) != 1 {
		t.Fatalf("want the orphan cleared inside the budget, got %v", res.Retracted)
	}
	if want := 150 * time.Millisecond; elapsed != want {
		t.Fatalf("pass took %v of virtual time, want the window trimmed to exactly %v", elapsed, want)
	}
}

// TestSweepSerialisesWindows pins the lock the snapshot slot exists for: two
// windows on the same filter leave the second handler installed over the
// first and the first teardown unsubscribes for both, after which neither
// sees anything.
func TestSweepSerialisesWindows(t *testing.T) {
	t.Parallel()
	f := newFake()
	f.seed("homeassistant/device/ccu_gone/config", []byte(`{"old":1}`))
	r := New(f, Config{})

	type outcome struct {
		res SweepResult
		err error
	}
	results := make(chan outcome, 2)
	for range 2 {
		go func() {
			res, err := r.Sweep(context.Background(), SweepRequest{Owns: ownsNode("ccu_"), Window: testWindow})
			results <- outcome{res, err}
		}()
	}
	cleared := 0
	for range 2 {
		got := <-results
		if got.err != nil {
			t.Errorf("sweep: %v", got.err)
		}
		cleared += len(got.res.Retracted)
	}
	// Exactly one of the two clears it: the second window finds it already
	// gone, because the fake honours the retraction.
	if cleared != 1 {
		t.Fatalf("want the orphan cleared once, got %d", cleared)
	}
	if want := 2 * len(configFilters("")); f.count("subscribe") != want || f.count("unsubscribe") != want {
		t.Fatalf("want two complete windows, got %d/%d", f.count("subscribe"), f.count("unsubscribe"))
	}
}

// TestSweepRecheckesClaimsBeforeRetracting pins the second claim check.
// Clearing thousands of topics takes seconds, and a publisher that claimed
// one of them in the meantime has made it live again — retracting it would
// delete an entity that exists. The claim is injected at the teardown, which
// is exactly the moment between the window closing and the retractions
// starting.
func TestSweepRecheckesClaimsBeforeRetracting(t *testing.T) {
	t.Parallel()
	f := newFake()
	orphan := "homeassistant/sensor/ccu_x/late/config"
	f.seed(orphan, []byte(`{"old":1}`))
	r := New(f, Config{})
	f.onUnsubscribe = func() {
		if _, err := r.Publish(context.Background(), orphan, []byte(`{"new":1}`)); err != nil {
			t.Errorf("late publish: %v", err)
		}
	}

	res, err := r.Sweep(context.Background(), SweepRequest{Owns: ownsNode("ccu_"), Window: testWindow})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Retracted) != 0 {
		t.Fatalf("a topic claimed mid-sweep must be spared, got %v", res.Retracted)
	}
	if !slices.Contains(r.Declared(), orphan) {
		t.Fatal("the late publish must still be declared after the sweep")
	}
}

// TestSweepReportsOnlyWhatItCleared covers the branch a review found wholly
// untested: a retraction the broker refuses.
//
// The distinction matters because the result is what a consumer acts on. A
// sweep that reports a topic as retracted when the broker still holds it
// tells the consumer the ghost is gone, so nothing retries and nothing
// escalates — and the entity stays in Home Assistant, permanently available,
// showing the last value it ever saw. The pass must therefore continue past
// the refusal (one unreachable topic must not abandon the rest) while
// reporting only the topics it actually cleared, and must keep claiming the
// refused one so a later publish is not dedup-suppressed against a payload
// that was never written.
func TestSweepReportsOnlyWhatItCleared(t *testing.T) {
	t.Parallel()
	f := newFake()
	stubborn := "homeassistant/sensor/ccu_x/stubborn/config"
	willing := "homeassistant/sensor/ccu_x/willing/config"
	f.seed(stubborn, []byte(`{"old":1}`))
	f.seed(willing, []byte(`{"old":2}`))
	f.failPublish = func(topic string) error {
		if topic == stubborn {
			return errors.New("broker refused")
		}
		return nil
	}
	r := New(f, Config{})

	res, err := r.Sweep(context.Background(), SweepRequest{
		Owns: ownsNode("ccu_"), Window: testWindow,
	})
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if res.Inspected != 2 {
		t.Errorf("inspected = %d, want both configs seen", res.Inspected)
	}
	if slices.Contains(res.Retracted, stubborn) {
		t.Error("the sweep reported a topic the broker refused to clear")
	}
	if !slices.Contains(res.Retracted, willing) {
		t.Error("one refusal abandoned the rest of the pass")
	}
	if !f.holds(stubborn) {
		t.Error("the refused topic is no longer retained, so the refusal was not real")
	}
}

// TestSweepReportOnlyLooksWithoutTouching is the measured need of
// [SweepRequest.ReportOnly]: openccu-loom PR #797 had to give up on this pass
// because looking and clearing were one act. Its one-off scrub must run
// before the first snapshot, when the claim set is still empty — so the
// retracting pass would have deleted the entire retained discovery fleet.
//
// The assertion that matters is the negative one: not a single message leaves
// the process, and the broker still holds every topic afterwards.
func TestSweepReportOnlyLooksWithoutTouching(t *testing.T) {
	t.Parallel()
	f := newFake()
	f.seed("homeassistant/sensor/ccu_old/temperature/config", []byte(`{"old":1}`))
	f.seed("homeassistant/device/ccu_gone/config", []byte(`{"old":2}`))
	f.seed("homeassistant/sensor/zigbee_thing/x/config", []byte(`{"theirs":1}`))

	// The claim set is empty, exactly as it is before the first snapshot —
	// which is what makes the retracting pass unusable there.
	r := New(f, Config{})
	res, err := r.Sweep(context.Background(), SweepRequest{
		Owns:       ownsNode("ccu_"),
		Window:     testWindow,
		ReportOnly: true,
	})
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if len(res.Retracted) != 0 {
		t.Fatalf("retracted %v — a report-only pass must clear nothing", res.Retracted)
	}
	if n := f.count("publish"); n != 0 {
		t.Fatalf("%d publishes — a report-only pass must not write at all", n)
	}
	for _, topic := range []string{
		"homeassistant/sensor/ccu_old/temperature/config",
		"homeassistant/device/ccu_gone/config",
		"homeassistant/sensor/zigbee_thing/x/config",
	} {
		if !f.holds(topic) {
			t.Fatalf("%s was cleared — the whole point is that it survives", topic)
		}
	}

	// And it reports what it judged, which is what lets the caller retract
	// a list of its own: the two owned topics, not the third writer's.
	owned := append([]string(nil), res.Owned...)
	slices.Sort(owned)
	want := []string{
		"homeassistant/device/ccu_gone/config",
		"homeassistant/sensor/ccu_old/temperature/config",
	}
	if !reflect.DeepEqual(owned, want) {
		t.Fatalf("owned %v want %v", owned, want)
	}
	if res.Inspected != 2 {
		t.Fatalf("inspected %d want 2", res.Inspected)
	}
	unclaimed := append([]string(nil), res.Unclaimed...)
	slices.Sort(unclaimed)
	if !reflect.DeepEqual(unclaimed, want) {
		t.Fatalf("unclaimed %v want %v — with an empty claim set every owned topic is a candidate",
			unclaimed, want)
	}
}

// TestSweepReportOnlyNamesWhatItWouldRetract is the gap the v0.27.0–v0.29.0
// review measured: the pass computed the owned-and-unclaimed list, logged its
// length at Debug and threw it away, so the only list a caller could act on
// was Owned — which includes the configs this process is publishing right
// now. `Retract(res.Owned...)` is the composition that cleared 29 live
// configs in a sibling repo, and the missing list is what invited it.
func TestSweepReportOnlyNamesWhatItWouldRetract(t *testing.T) {
	t.Parallel()
	f := newFake()
	f.seed("homeassistant/sensor/ccu_old/temperature/config", []byte(`{"old":1}`))

	r := New(f, Config{})
	// One of the two owned topics is this process's own live entity.
	if _, err := r.Publish(context.Background(),
		"homeassistant/sensor/ccu_live/power/config", []byte(`{"live":2}`)); err != nil {
		t.Fatalf("publish: %v", err)
	}

	res, err := r.Sweep(context.Background(), SweepRequest{
		Owns:       ownsNode("ccu_"),
		Window:     testWindow,
		ReportOnly: true,
	})
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if len(res.Owned) != 2 {
		t.Fatalf("owned %v, want both topics — Owned is the judged set, claims included", res.Owned)
	}
	want := []string{"homeassistant/sensor/ccu_old/temperature/config"}
	if !reflect.DeepEqual(res.Unclaimed, want) {
		t.Fatalf("unclaimed %v want %v — the live config must not be on the list a caller retracts",
			res.Unclaimed, want)
	}
}

// TestSweepReportsOwnedOnARetractingPassToo pins that Owned is not a
// report-only field: a result that reported only the retractions could not
// tell a window that saw nothing from one that found nothing to do.
func TestSweepReportsOwnedOnARetractingPassToo(t *testing.T) {
	t.Parallel()
	f := newFake()
	f.seed("homeassistant/sensor/ccu_old/temperature/config", []byte(`{"old":1}`))
	f.seed("homeassistant/sensor/ccu_live/temperature/config", []byte(`{"live":0}`))

	r := New(f, Config{})
	ctx := context.Background()
	if _, err := r.Publish(ctx, "homeassistant/sensor/ccu_live/temperature/config", []byte(`{"live":1}`)); err != nil {
		t.Fatal(err)
	}
	res, err := r.Sweep(ctx, SweepRequest{Owns: ownsNode("ccu_"), Window: testWindow})
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	owned := append([]string(nil), res.Owned...)
	slices.Sort(owned)
	want := []string{
		"homeassistant/sensor/ccu_live/temperature/config",
		"homeassistant/sensor/ccu_old/temperature/config",
	}
	if !reflect.DeepEqual(owned, want) {
		t.Fatalf("owned %v want %v — the claimed config must be reported as seen, not only spared", owned, want)
	}
	if len(res.Retracted) != 1 {
		t.Fatalf("retracted %v want just the orphan", res.Retracted)
	}
}
