// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors. Portions derived from Home Assistant Core, Copyright The Home Assistant Authors, Apache-2.0.

package publisher

import (
	"bytes"
	"context"
	"sync"
	"testing"
)

// hookTransport runs before ahead of the fake's apply and after behind it,
// so a test can interleave a second writer at an exact point of a replay.
type hookTransport struct {
	*fakeTransport
	before, after func(topic string, payload []byte)
}

func (h *hookTransport) Publish(ctx context.Context, topic string, payload []byte, qos byte, retain bool) error {
	if h.before != nil {
		h.before(topic, payload)
	}
	err := h.fakeTransport.Publish(ctx, topic, payload, qos, retain)
	if h.after != nil {
		h.after(topic, payload)
	}
	return err
}

func (f *fakeTransport) retainedText(topic string) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, ok := f.retained[topic]
	return string(b), ok
}

// A replay must never leave a closed gate over
// bytes the broker does not hold. A live write that completes while the
// replay sends the older value used to leave the broker on the old value
// and the gate claiming the new one, so Home Assistant showed the old state
// until the value changed again.
func TestStateRepublishNeverGatesBytesTheBrokerLacks(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	const name = "bridge/dev1/temp"
	oldP, newP := []byte("21.5"), []byte("22.0")

	t.Run("live write lands before the replay's send", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		h := &hookTransport{fakeTransport: f}
		p := NewStatePublisher(h, StateConfig{})
		if _, err := p.Publish(ctx, name, oldP); err != nil {
			t.Fatal(err)
		}
		var once sync.Once
		h.before = func(tp string, payload []byte) {
			if tp == name && bytes.Equal(payload, oldP) {
				once.Do(func() {
					if _, err := p.Publish(ctx, name, newP); err != nil {
						t.Error(err)
					}
				})
			}
		}
		if _, err := p.Republish(ctx); err != nil {
			t.Fatal(err)
		}
		h.before = nil
		assertConverges(t, f, name, newP, func() (bool, error) { return p.Publish(ctx, name, newP) })
	})

	t.Run("live write in flight when the replay reads", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		h := &hookTransport{fakeTransport: f}
		p := NewStatePublisher(h, StateConfig{})
		if _, err := p.Publish(ctx, name, oldP); err != nil {
			t.Fatal(err)
		}
		// The live write of newP reaches the broker, and before it records
		// its result the whole replay runs: the broker ends on the replay's
		// older bytes while the live write then records the newer ones.
		var once sync.Once
		h.after = func(tp string, payload []byte) {
			if tp == name && bytes.Equal(payload, newP) {
				once.Do(func() {
					if _, err := p.Republish(ctx); err != nil {
						t.Error(err)
					}
				})
			}
		}
		if _, err := p.Publish(ctx, name, newP); err != nil {
			t.Fatal(err)
		}
		h.after = nil
		assertConverges(t, f, name, newP, func() (bool, error) { return p.Publish(ctx, name, newP) })
	})

	t.Run("eviction during the replay stays evicted", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		h := &hookTransport{fakeTransport: f}
		p := NewStatePublisher(h, StateConfig{})
		if _, err := p.Publish(ctx, name, oldP); err != nil {
			t.Fatal(err)
		}
		var once sync.Once
		h.before = func(tp string, payload []byte) {
			if tp == name && bytes.Equal(payload, oldP) {
				once.Do(func() {
					if err := p.Evict(ctx, name); err != nil {
						t.Error(err)
					}
				})
			}
		}
		if _, err := p.Republish(ctx); err != nil {
			t.Fatal(err)
		}
		if got, ok := f.retainedText(name); ok && got != "" {
			t.Fatalf("the replay restored an evicted value: broker holds %q", got)
		}
	})

	t.Run("forget during the replay is not an eviction", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		h := &hookTransport{fakeTransport: f}
		p := NewStatePublisher(h, StateConfig{})
		if _, err := p.Publish(ctx, name, oldP); err != nil {
			t.Fatal(err)
		}
		h.before = func(tp string, payload []byte) {
			if tp == name && bytes.Equal(payload, oldP) {
				p.Forget(name)
			}
		}
		if _, err := p.Republish(ctx); err != nil {
			t.Fatal(err)
		}
		if got, _ := f.retainedText(name); got != string(oldP) {
			t.Fatalf("Forget during a replay retracted the value: broker holds %q", got)
		}
	})
}

// assertConverges checks the class invariant: either the broker already
// holds want, or the gate is open so the next publish of want goes out.
func assertConverges(t *testing.T, f *fakeTransport, topic string, want []byte, publish func() (bool, error)) {
	t.Helper()
	if got, _ := f.retainedText(topic); got == string(want) {
		return
	}
	sent, err := publish()
	if err != nil || !sent {
		t.Fatalf("broker holds a stale value and the gate suppresses the current one: sent=%v err=%v", sent, err)
	}
	if got, _ := f.retainedText(topic); got != string(want) {
		t.Fatalf("broker holds %q after the re-publish, want %q", got, want)
	}
}

// The same class on the config plane: Runtime.Republish on Home Assistant's
// birth must not leave the gate closed over a config the broker lacks, and
// must not restore a config retracted beside it.
func TestRuntimeRepublishNeverGatesBytesTheBrokerLacks(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	const name = "homeassistant/sensor/n/o/config"
	oldP, newP := []byte(`{"v":1}`), []byte(`{"v":2}`)

	setup := func(t *testing.T) (*fakeTransport, *hookTransport, *Runtime) {
		t.Helper()
		f := newFake()
		h := &hookTransport{fakeTransport: f}
		r := New(h, Config{})
		if _, err := r.Publish(ctx, name, oldP); err != nil {
			t.Fatal(err)
		}
		return f, h, r
	}

	t.Run("live write lands before the replay's send", func(t *testing.T) {
		t.Parallel()
		f, h, r := setup(t)
		var once sync.Once
		h.before = func(tp string, payload []byte) {
			if tp == name && bytes.Equal(payload, oldP) {
				once.Do(func() {
					if _, err := r.Publish(ctx, name, newP); err != nil {
						t.Error(err)
					}
				})
			}
		}
		if _, err := r.Republish(ctx); err != nil {
			t.Fatal(err)
		}
		h.before = nil
		assertConverges(t, f, name, newP, func() (bool, error) { return r.Publish(ctx, name, newP) })
	})

	t.Run("live write in flight when the replay reads", func(t *testing.T) {
		t.Parallel()
		f, h, r := setup(t)
		var once sync.Once
		h.after = func(tp string, payload []byte) {
			if tp == name && bytes.Equal(payload, newP) {
				once.Do(func() {
					if _, err := r.Republish(ctx); err != nil {
						t.Error(err)
					}
				})
			}
		}
		if _, err := r.Publish(ctx, name, newP); err != nil {
			t.Fatal(err)
		}
		h.after = nil
		assertConverges(t, f, name, newP, func() (bool, error) { return r.Publish(ctx, name, newP) })
	})

	t.Run("retraction during the replay stays retracted", func(t *testing.T) {
		t.Parallel()
		f, h, r := setup(t)
		var once sync.Once
		h.before = func(tp string, payload []byte) {
			if tp == name && bytes.Equal(payload, oldP) {
				once.Do(func() {
					if err := r.Retract(ctx, name); err != nil {
						t.Error(err)
					}
				})
			}
		}
		if _, err := r.Republish(ctx); err != nil {
			t.Fatal(err)
		}
		if got, ok := f.retainedText(name); ok && got != "" {
			t.Fatalf("the replay restored a retracted config: broker holds %q", got)
		}
	})
}
