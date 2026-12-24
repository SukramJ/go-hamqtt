// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package publisher

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
)

// doneCtxBroker models go-mqtt's Unsubscribe on a context that has already
// ended: it returns ctx.Err() and changes nothing, so the registration stays
// and is re-subscribed on every reconnect (go-mqtt v1.9.1 publish.go:466-472).
// It also applies a SUBSCRIBE before it fails one, which is what a SUBSCRIBE
// that ran into its context or ack timeout may have done at the broker.
type doneCtxBroker struct {
	mu   sync.Mutex
	subs map[string]Handler
	// subscribeHook runs inside Subscribe after the filter is registered,
	// and its error is Subscribe's.
	subscribeHook func(ctx context.Context, filter string, h Handler) error
}

func newDoneCtxBroker() *doneCtxBroker { return &doneCtxBroker{subs: map[string]Handler{}} }

func (b *doneCtxBroker) Publish(context.Context, string, []byte, byte, bool) error { return nil }

func (b *doneCtxBroker) Subscribe(ctx context.Context, filter string, _ byte, h Handler) error {
	b.mu.Lock()
	b.subs[filter] = h
	hook := b.subscribeHook
	b.mu.Unlock()
	if hook != nil {
		return hook(ctx, filter, h)
	}
	return nil
}

func (b *doneCtxBroker) Unsubscribe(ctx context.Context, filter string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	b.mu.Lock()
	delete(b.subs, filter)
	b.mu.Unlock()
	return nil
}

func (b *doneCtxBroker) live() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]string, 0, len(b.subs))
	for f := range b.subs {
		out = append(out, f)
	}
	slices.Sort(out)
	return out
}

// A Start that failed because its context ended must still be able to take
// its subscriptions down: the context's end is the likeliest reason the
// subscribe failed, and rolling back under it turned a retryable failure
// into a router closed for good.
func TestCommandRouterStartRollsBackAfterItsContextEnded(t *testing.T) {
	t.Parallel()
	b := newDoneCtxBroker()
	ctx, cancel := context.WithCancel(context.Background())
	b.subscribeHook = func(ctx context.Context, filter string, _ Handler) error {
		if filter == "b/+/set" {
			cancel()
			return ctx.Err()
		}
		return nil
	}
	r := quietRouter(t, b, CommandConfig{})
	for _, f := range []string{"a/+/set", "b/+/set"} {
		if err := r.Handle(f, (&recorder{}).handle); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Start(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("start = %v, want the context's error", err)
	}
	if live := b.live(); len(live) != 0 {
		t.Fatalf("still subscribed after the failed Start: %v", live)
	}
	b.mu.Lock()
	b.subscribeHook = nil
	b.mu.Unlock()
	if err := r.Start(context.Background()); err != nil {
		t.Fatalf("retry after a rolled-back Start = %v, want nil", err)
	}
	t.Cleanup(func() { _ = r.Stop(context.Background()) })
}

// Stop is called from shutdown paths whose context has usually ended
// already; the filters must come off the client anyway, or the client
// re-subscribes them on every reconnect.
func TestCommandRouterStopUnsubscribesUnderAnEndedContext(t *testing.T) {
	t.Parallel()
	b := newDoneCtxBroker()
	r := quietRouter(t, b, CommandConfig{})
	if err := r.Handle("a/+/set", (&recorder{}).handle); err != nil {
		t.Fatal(err)
	}
	if err := r.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := r.Stop(ctx); err != nil {
		t.Fatalf("stop = %v, want nil", err)
	}
	if live := b.live(); len(live) != 0 {
		t.Fatalf("still subscribed after Stop: %v", live)
	}
}

// A command accepted inside a Start that then fails must not run: the
// consumer is told the start failed and has not finished wiring itself.
func TestCommandRouterFailedStartRunsNoCommandOfItsWindow(t *testing.T) {
	t.Parallel()
	b := newDoneCtxBroker()
	boom := errors.New("broker said no")
	b.subscribeHook = func(_ context.Context, filter string, h Handler) error {
		switch filter {
		case "a/+/set":
			h("a/x/set", []byte("on"), false)
		case "b/+/set":
			return boom
		}
		return nil
	}
	rc := &recorder{}
	r := quietRouter(t, b, CommandConfig{})
	for _, f := range []string{"a/+/set", "b/+/set"} {
		if err := r.Handle(f, rc.handle); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Start(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("start = %v, want the broker's error", err)
	}
	// Start closed the pool before returning, so every worker has exited.
	if got := rc.count(); got != 0 {
		t.Fatalf("a failed Start ran %d handlers of its subscribe window, want 0", got)
	}
	if got := r.Dropped(); got != 1 {
		t.Errorf("Dropped = %d, want the discarded command counted", got)
	}
}

// A SUBSCRIBE that failed by timeout may still be live at the broker; the
// rollback takes the failed filter down too.
func TestCommandRouterFailedStartUnsubscribesTheFailedFilter(t *testing.T) {
	t.Parallel()
	b := newDoneCtxBroker()
	b.subscribeHook = func(_ context.Context, filter string, _ Handler) error {
		if filter == "b/+/set" {
			return context.DeadlineExceeded
		}
		return nil
	}
	r := quietRouter(t, b, CommandConfig{})
	for _, f := range []string{"a/+/set", "b/+/set"} {
		if err := r.Handle(f, (&recorder{}).handle); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Start(context.Background()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("start = %v", err)
	}
	if live := b.live(); len(live) != 0 {
		t.Fatalf("still subscribed after the failed Start: %v", live)
	}
}

// Stop from inside a handler blocks forever (it waits for that handler); the
// documented way out — a goroutine that calls Stop — must work.
func TestCommandRouterHandlerStopsTheRouterFromAGoroutine(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		b := newDoneCtxBroker()
		r := quietRouter(t, b, CommandConfig{})
		stopped := make(chan error, 1)
		if err := r.Handle("a/+/set", func(context.Context, Command) {
			go func() { stopped <- r.Stop(context.Background()) }()
		}); err != nil {
			t.Fatal(err)
		}
		if err := r.Start(context.Background()); err != nil {
			t.Fatal(err)
		}
		b.mu.Lock()
		h := b.subs["a/+/set"]
		b.mu.Unlock()
		h("a/x/set", []byte("stop"), false)
		if err := <-stopped; err != nil {
			t.Fatalf("stop from the handler's goroutine = %v", err)
		}
		if live := b.live(); len(live) != 0 {
			t.Fatalf("still subscribed: %v", live)
		}
	})
}
