// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package publisher

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// The usual wiring hands the router the process's context. A command accepted
// before the signal still gets a context it can work with, until the drain
// is over.
func TestDrainedCommandsRunOnALiveContext(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		b := newCmdBroker()
		life, cancel := context.WithCancel(context.Background())
		r := NewCommandRouter(b, CommandConfig{Lifecycle: life, Workers: 1, Logger: discardLogger()})
		var done int
		if err := r.Handle("dev/+/set", func(ctx context.Context, _ Command) {
			select {
			case <-time.After(time.Second):
				done++
			case <-ctx.Done():
			}
		}); err != nil {
			t.Fatal(err)
		}
		if err := r.Start(context.Background()); err != nil {
			t.Fatal(err)
		}
		b.fanout("dev/x/set", []byte("on"), false)
		b.fanout("dev/x/set", []byte("off"), false)
		cancel()
		if err := r.Stop(life); err != nil {
			t.Errorf("Stop = %v", err)
		}
		if done != 2 {
			t.Errorf("%d of 2 accepted commands finished", done)
		}
	})
}

// Without a Stop the end of the lifecycle still reaches a handler, once the
// drain time is over.
func TestEndedLifecycleCancelsHandlersAfterTheDrain(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		b := newCmdBroker()
		life, cancel := context.WithCancel(context.Background())
		r := NewCommandRouter(b, CommandConfig{Lifecycle: life, StopDrain: 2 * time.Second, Logger: discardLogger()})
		var took time.Duration
		if err := r.Handle("dev/+/set", func(ctx context.Context, _ Command) {
			start := time.Now()
			<-ctx.Done()
			took = time.Since(start)
		}); err != nil {
			t.Fatal(err)
		}
		if err := r.Start(context.Background()); err != nil {
			t.Fatal(err)
		}
		cancel()
		b.fanout("dev/x/set", []byte("on"), false)
		r.WaitIdle()
		if took != 2*time.Second {
			t.Errorf("handler cancelled after %v, want 2s", took)
		}
		_ = r.Stop(context.Background())
	})
}

func TestStopDoesNotWaitForAHangingHandler(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		b := newCmdBroker()
		var logged bytes.Buffer
		r := NewCommandRouter(b, CommandConfig{Workers: 1, Logger: slog.New(slog.NewTextHandler(&logged, nil))})
		release := make(chan struct{})
		if err := r.Handle("dev/+/set", func(context.Context, Command) { <-release }); err != nil {
			t.Fatal(err)
		}
		if err := r.Start(context.Background()); err != nil {
			t.Fatal(err)
		}
		b.fanout("dev/stuck/set", []byte("on"), false)
		b.fanout("dev/waiting/set", []byte("on"), false)
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		if n := strings.Count(logged.String(), "publisher.command.handler_slow"); n != 1 {
			t.Errorf("slow handler logged %d times, want once", n)
		}
		start := time.Now()
		err := r.Stop(context.Background())
		if took := time.Since(start); took > DefaultCommandStopDrain+2*time.Second {
			t.Errorf("Stop took %v", took)
		}
		if !errors.Is(err, ErrHandlerRunning) || !strings.Contains(err.Error(), "dev/stuck/set") {
			t.Errorf("Stop = %v, want ErrHandlerRunning with the topic", err)
		}
		if n := r.Dropped(); n != 1 {
			t.Errorf("Dropped = %d, want the waiting command", n)
		}
		close(release)
		synctest.Wait()
	})
}

// slowUnsubscribe blocks every UNSUBSCRIBE until its context ends.
type slowUnsubscribe struct{ *cmdBroker }

func (slowUnsubscribe) Unsubscribe(ctx context.Context, _ string) error {
	<-ctx.Done()
	return ctx.Err()
}

func TestStopKeepsTheDeadlineOfItsCaller(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		deadline, want time.Duration
	}{
		"shorter than the budget": {time.Second, time.Second},
		"longer than the budget":  {time.Minute, DefaultCommandStopDrain},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				b := slowUnsubscribe{newCmdBroker()}
				r := NewCommandRouter(b, CommandConfig{Workers: 1, Logger: discardLogger()})
				if err := r.Handle("dev/+/set", func(ctx context.Context, _ Command) { <-ctx.Done() }); err != nil {
					t.Fatal(err)
				}
				if err := r.Start(context.Background()); err != nil {
					t.Fatal(err)
				}
				b.fanout("dev/x/set", []byte("on"), false)
				ctx, cancel := context.WithTimeout(context.Background(), tc.deadline)
				defer cancel()
				start := time.Now()
				_ = r.Stop(ctx)
				if took := time.Since(start); took != tc.want {
					t.Errorf("Stop took %v, want %v", took, tc.want)
				}
			})
		})
	}
}

// A device removed while the broker is away must not come back with the
// replay after the reconnect.
func TestRemovalDuringAnOutageIsMadeUpFor(t *testing.T) {
	t.Parallel()
	const doc = "homeassistant/device/ccu_abc/config"
	ctx := context.Background()
	away := func(string) error { return errBrokerSlow }

	setup := func(t *testing.T) (*fakeTransport, *Runtime, *StatePublisher) {
		t.Helper()
		f := newFake()
		r := New(f, Config{StatusTopic: "gh/bridge/status"})
		p := NewStatePublisher(f, StateConfig{})
		if _, err := r.PublishBundle(ctx, testBundle()); err != nil {
			t.Fatal(err)
		}
		if _, err := p.Publish(ctx, "gh/abc/power", []byte("1")); err != nil {
			t.Fatal(err)
		}
		f.setFailPublish(away)
		if err := r.Retract(ctx, doc); err == nil {
			t.Fatal("Retract reported success")
		}
		if _, err := p.EvictPrefix(ctx, "gh/abc"); err == nil {
			t.Fatal("EvictPrefix reported success")
		}
		f.setFailPublish(nil)
		return f, r, p
	}
	retained := func(f *fakeTransport, topic string) bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return len(f.retained[topic]) > 0
	}

	t.Run("cleared by the replay", func(t *testing.T) {
		t.Parallel()
		f, r, p := setup(t)
		r.Reset()
		p.Reset()
		if _, err := r.Republish(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := p.Republish(ctx); err != nil {
			t.Fatal(err)
		}
		if retained(f, doc) || retained(f, "gh/abc/power") {
			t.Error("the removed device is still retained")
		}
		if len(r.Declared()) != 0 || len(p.Published()) != 0 {
			t.Errorf("still remembered: %v %v", r.Declared(), p.Published())
		}
	})
	t.Run("cleared by the sweep", func(t *testing.T) {
		t.Parallel()
		_, r, _ := setup(t)
		if r.claims(doc) {
			t.Error("the sweep spares a document whose removal is still owed")
		}
	})
	t.Run("a new publish cancels it", func(t *testing.T) {
		t.Parallel()
		f, r, p := setup(t)
		if _, err := r.PublishBundle(ctx, testBundle()); err != nil {
			t.Fatal(err)
		}
		if _, err := p.Publish(ctx, "gh/abc/power", []byte("1")); err != nil {
			t.Fatal(err)
		}
		_, _ = r.Republish(ctx)
		_, _ = p.Republish(ctx)
		if !retained(f, doc) || !retained(f, "gh/abc/power") {
			t.Error("the device that came back was cleared")
		}
	})
	t.Run("a topic of an earlier process, an ended context", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		r := New(f, Config{StatusTopic: "gh/bridge/status"})
		p := NewStatePublisher(f, StateConfig{})
		f.mu.Lock()
		f.retained[doc], f.retained["gh/old"] = []byte("{}"), []byte("1")
		f.mu.Unlock()
		ended, cancel := context.WithCancel(ctx)
		cancel()
		if r.Retract(ended, doc) == nil || p.Evict(ended, "gh/old") == nil {
			t.Fatal("no error on an ended context")
		}
		_, _ = r.Republish(ctx)
		_, _ = p.Republish(ctx)
		if retained(f, doc) || retained(f, "gh/old") {
			t.Error("still retained")
		}
	})
}

// Ten events in the first weeks must not silence the one months later.
func TestLogLimitRecoversAfterAQuietHour(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var c noise
		for range 2 * noiseBurst {
			c.tick()
		}
		if _, ok := c.tick(); ok {
			t.Fatal("the limit does not hold")
		}
		time.Sleep(noiseQuiet)
		if n, ok := c.tick(); !ok || n != 2*noiseBurst+2 {
			t.Errorf("after a quiet hour: count %d, logged %v", n, ok)
		}
	})
}

// Harmless empty payloads do not use up the warnings for malformed ones.
func TestEmptySetsDoNotSilenceRejections(t *testing.T) {
	t.Parallel()
	b := newCmdBroker()
	var (
		mu     sync.Mutex
		logged bytes.Buffer
	)
	r := NewCommandRouter(b, CommandConfig{Logger: slog.New(slog.NewTextHandler(lockedWriter{&mu, &logged}, nil))})
	if err := r.HandleSet("dev/+/set", func(context.Context, Command, SetValue) {}); err != nil {
		t.Fatal(err)
	}
	if err := r.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	for range 2 * noiseBurst {
		b.fanout("dev/x/set", nil, false)
	}
	b.fanout("dev/x/set", []byte(`{"val":`), false)
	_ = r.Stop(context.Background())
	mu.Lock()
	defer mu.Unlock()
	if !strings.Contains(logged.String(), "publisher.command.rejected") {
		t.Errorf("no warning: %s", logged.String())
	}
}

type lockedWriter struct {
	mu *sync.Mutex
	b  *bytes.Buffer
}

func (w lockedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}
