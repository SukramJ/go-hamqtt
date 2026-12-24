// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package publisher

import (
	"bytes"
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"log/slog"
	"strings"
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

// Live (non-retained) configs inside the supersede window are not evidence
// that the broker retains anything, as in the sweep (HQ-P1-peer-50).
func TestSupersedeSnapshotCountsOnlyRetainedConfigs(t *testing.T) {
	t.Parallel()
	valve := "homeassistant/number/ccu_abc/valve/config"
	tr := &subHookTransport{fakeTransport: newFake()}
	tr.onSubscribe = func(ctx context.Context, filter string, _ Handler) error {
		if !MatchFilter(filter, valve) {
			return nil
		}
		for i := range 50 {
			_ = tr.Publish(ctx, fmt.Sprintf("homeassistant/number/x/o%d/config", i), []byte("{}"), 0, false)
		}
		return tr.Publish(ctx, valve, []byte("{}"), 0, false)
	}
	r := New(tr, Config{SupersedeObserved: true, SweepWindow: time.Millisecond, Logger: slog.New(slog.DiscardHandler)})
	if _, err := r.PublishBundle(context.Background(), testBundle()); err != nil {
		t.Fatal(err)
	}
	r.mu.Lock()
	n := len(r.observed)
	r.mu.Unlock()
	if n != 0 {
		t.Fatalf("observed holds %d topics from live publishes, want 0", n)
	}
	if got := tr.retractions(); len(got) != 0 {
		t.Fatalf("retracted %v, which the broker never retained", got)
	}
}

// A snapshot that fails without the caller's context ending is not retried
// on every following bundle of the connection: the blind round stands until
// the next reset, and the warning is said once (HQ-P1-err-52).
func TestSupersedeSnapshotFailureIsRememberedForTheConnection(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	var buf bytes.Buffer
	tr := &subHookTransport{fakeTransport: newFake()}
	tr.failSubscribe = fmt.Errorf("not authorised")
	r := New(tr, Config{
		SupersedeObserved: true, SweepWindow: time.Millisecond,
		Logger: slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})),
	})
	for _, node := range []string{"ccu_abc", "ccu_def", "ccu_ghi"} {
		b := testBundleFor(node)
		if _, err := r.PublishBundle(ctx, b); err != nil {
			t.Fatal(err)
		}
	}
	if n := tr.subscribes.Load(); n != 1 {
		t.Fatalf("snapshot subscribes on one connection = %d, want 1", n)
	}
	if n := strings.Count(buf.String(), "publisher.supersede.snapshot_failed"); n != 1 {
		t.Fatalf("snapshot_failed warnings = %d, want 1", n)
	}
	if n := len(tr.retractions()); n != 6 {
		t.Fatalf("retractions = %d, want the blind round over 3×2 components", n)
	}
	r.Reset()
	// A device of its own: testBundle's device under another node id
	// would be the same device in Home Assistant's registry (decision 75).
	if _, err := r.PublishBundle(ctx, testBundleFor("ccu_jkl")); err != nil {
		t.Fatal(err)
	}
	if n := tr.subscribes.Load(); n != 2 {
		t.Fatalf("a new connection tries the snapshot again: subscribes = %d, want 2", n)
	}
}

// Every snapshot collector reads the retain flag: a collector that ignores
// it counts live publishes as the broker's retained state. Pinned on the
// source so a third collector cannot be added without it.
func TestEverySnapshotCollectorReadsTheRetainFlag(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	found := 0
	for _, name := range []string{"sweep.go", "publisher.go"} {
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			as, ok := n.(*ast.AssignStmt)
			if !ok || len(as.Lhs) != 1 || len(as.Rhs) != 1 {
				return true
			}
			id, ok := as.Lhs[0].(*ast.Ident)
			lit, isLit := as.Rhs[0].(*ast.FuncLit)
			if !ok || !isLit || id.Name != "collect" {
				return true
			}
			found++
			params := lit.Type.Params.List
			last := params[len(params)-1]
			if len(last.Names) == 0 || last.Names[len(last.Names)-1].Name == "_" {
				t.Errorf("%s: a snapshot collector ignores its retained parameter", fset.Position(lit.Pos()))
				return true
			}
			flag := last.Names[len(last.Names)-1].Name
			used := false
			ast.Inspect(lit.Body, func(n ast.Node) bool {
				if i, ok := n.(*ast.Ident); ok && i.Name == flag {
					used = true
				}
				return !used
			})
			if !used {
				t.Errorf("%s: a snapshot collector never reads %q", fset.Position(lit.Pos()), flag)
			}
			return true
		})
	}
	if found != 2 {
		t.Fatalf("found %d snapshot collectors, want 2 (Sweep and the supersede snapshot)", found)
	}
}

// The birth handler runs on the transport's read loop for every payload on
// the birth topic, up to the packet limit; comparing it with six bytes must
// not copy it (HQ-P1-bound-13). Not parallel: an allocation count.
func TestBirthHandlerDoesNotCopyThePayload(t *testing.T) {
	tr := &subHookTransport{fakeTransport: newFake()}
	var h Handler
	tr.onSubscribe = func(_ context.Context, _ string, got Handler) error { h = got; return nil }
	r := New(tr, Config{Logger: slog.New(slog.DiscardHandler)})
	defer r.Close()
	if err := r.WatchBirth(context.Background()); err != nil {
		t.Fatal(err)
	}
	topic, payload := BirthTopic(""), []byte(" offline "+strings.Repeat("x", 4096))
	if n := testing.AllocsPerRun(100, func() { h(topic, payload, false) }); n != 0 {
		t.Fatalf("birth handler allocates %.0f times per non-birth payload, want 0", n)
	}
}
