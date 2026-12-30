// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package publisher

import (
	"context"
	"errors"
	"testing"
	"time"

	"sukramj.dev/go-hamqtt/discovery"
)

var errLostAck = errors.New("no acknowledgement")

// lostAckTransport applies every publish and, while lose is set, reports an
// error for it all the same: the broker took the message and its
// acknowledgement did not arrive.
type lostAckTransport struct {
	*fakeTransport
	lose bool
}

func (l *lostAckTransport) Publish(ctx context.Context, topic string, payload []byte, qos byte, retain bool) error {
	if err := l.fakeTransport.Publish(ctx, topic, payload, qos, retain); err != nil {
		return err
	}
	if l.lose {
		return errLostAck
	}
	return nil
}

func (l *lostAckTransport) retainedText(topic string) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return string(l.retained[topic])
}

// After a write that ended with an error the broker may hold the new bytes or
// the old ones. The value the publisher remembers must therefore go out again
// when it is true again, whichever call it was that failed.
func TestAWriteWithoutAcknowledgementOpensTheStateGate(t *testing.T) {
	t.Parallel()
	const topic = "x/door/state"
	ctx := context.Background()
	at := time.UnixMilli(1000)

	publish := func(p *StatePublisher, v string) (bool, error) { return p.Publish(ctx, topic, []byte(v)) }
	status := func(p *StatePublisher, v string) (bool, error) {
		return p.PublishStatus(ctx, topic, Observation{Value: v, At: at})
	}
	cases := map[string]struct {
		send func(*StatePublisher, string) (bool, error)
		lost func(*StatePublisher) error
	}{
		"publish": {publish, func(p *StatePublisher) error { _, err := publish(p, "LOCKED"); return err }},
		"status":  {status, func(p *StatePublisher) error { _, err := status(p, "LOCKED"); return err }},
		"evict":   {publish, func(p *StatePublisher) error { return p.Evict(ctx, topic) }},
		"evict prefix": {publish, func(p *StatePublisher) error {
			_, err := p.EvictPrefix(ctx, "x/door")
			return err
		}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tr := &lostAckTransport{fakeTransport: newFake()}
			p := NewStatePublisher(tr, StateConfig{})
			if _, err := c.send(p, "UNLOCKED"); err != nil {
				t.Fatal(err)
			}
			want := tr.retainedText(topic)
			tr.lose = true
			if err := c.lost(p); !errors.Is(err, errLostAck) {
				t.Fatalf("err = %v, want the transport's", err)
			}
			tr.lose = false
			if tr.retainedText(topic) == want {
				t.Fatal("fixture: the broker should have applied the write")
			}
			sent, err := c.send(p, "UNLOCKED")
			if err != nil || !sent {
				t.Errorf("sent = %v, err = %v: the earlier value was withheld", sent, err)
			}
			if got := tr.retainedText(topic); got != want {
				t.Errorf("broker retains %q, want %q", got, want)
			}
			if sent, _ := c.send(p, "UNLOCKED"); sent {
				t.Error("the gate did not close again after an accepted write")
			}
		})
	}
}

// The same for a config topic cleared by a retraction, or by the step that
// clears the other discovery form.
func TestARetractionWithoutAcknowledgementOpensTheConfigGate(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	b := testBundle()
	topic := EntityConfigTopic("homeassistant", "sensor", b.NodeID, "temperature")
	cases := map[string]func(*Runtime) error{
		"retract":   func(r *Runtime) error { return r.Retract(ctx, topic) },
		"supersede": func(r *Runtime) error { return r.supersede(ctx, []string{topic}) },
	}
	for name, lost := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tr := &lostAckTransport{fakeTransport: newFake()}
			r := New(tr, Config{})
			if _, err := r.Publish(ctx, topic, []byte(`{"a":1}`)); err != nil {
				t.Fatal(err)
			}
			tr.lose = true
			if err := lost(r); !errors.Is(err, errLostAck) {
				t.Fatalf("err = %v, want the transport's", err)
			}
			tr.lose = false
			sent, err := r.Publish(ctx, topic, []byte(`{"a":1}`))
			if err != nil || !sent || !tr.holds(topic) {
				t.Errorf("sent = %v, err = %v, retained = %v: the config was withheld", sent, err, tr.holds(topic))
			}
		})
	}
}

// A per-entity config whose publish ended with an error may be retained, so
// the next device document clears it even though it was cleared, or seen
// absent, before.
func TestAConfigWrittenWithoutAcknowledgementIsSupersededAgain(t *testing.T) {
	t.Parallel()
	for name, observed := range map[string]bool{"cleared before": false, "seen absent before": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			tr := &lostAckTransport{fakeTransport: newFake()}
			r := New(tr, Config{SupersedeObserved: observed, SweepWindow: time.Millisecond})
			b := testBundle()
			if _, err := r.PublishBundle(ctx, b); err != nil {
				t.Fatal(err)
			}
			topic := EntityConfigTopic("homeassistant", "sensor", b.NodeID, "temperature")
			tr.lose = true
			if _, err := r.Publish(ctx, topic, []byte(`{"a":1}`)); !errors.Is(err, errLostAck) {
				t.Fatalf("err = %v, want the transport's", err)
			}
			tr.lose = false
			b.Device = discovery.DeviceInfo{Identifiers: b.Device.Identifiers, Name: "Renamed"}
			if _, err := r.PublishBundle(ctx, b); err != nil {
				t.Fatal(err)
			}
			if tr.holds(topic) {
				t.Error("the per-entity config is still retained beside the device document")
			}
		})
	}
}
