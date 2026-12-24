// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors. Portions derived from Home Assistant Core, Copyright The Home Assistant Authors, Apache-2.0.

// core citations: 2026.12.3 (Home Assistant; TestCoreCitationsArePinned)

package publisher

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"sukramj.dev/go-hamqtt/discovery"
	"sukramj.dev/go-hamqtt/model"
)

// A conversion error carries the peer's value, and a
// consumer logs err.Error(); a packet-sized value must not become a
// packet-sized (or, %q-escaped, four times that) error string.
func TestSetValueErrorsCutPeerText(t *testing.T) {
	t.Parallel()
	big := strings.Repeat("\x01", 1<<20)
	enum := &model.Enum{Codes: []string{"a"}}
	for name, err := range map[string]error{
		"Bool":   func() error { _, err := SetValue{Text: big}.Bool(); return err }(),
		"Number": func() error { _, err := SetValue{Text: big}.Number(0, 1, 0); return err }(),
		"Enum":   func() error { _, err := SetValue{Text: big}.Enum(enum, true); return err }(),
	} {
		if !errors.Is(err, ErrSetConversion) {
			t.Fatalf("%s: err = %v, want ErrSetConversion", name, err)
		}
		if n := len(err.Error()); n > 4*maxPeerLogBytes+128 {
			t.Errorf("%s: error of %d bytes; the peer's value must be cut", name, n)
		}
	}
}

// Standing guard, the sibling of
// TestInboundDiagnosticsCutPeerStrings for errors: in the inbound files, a
// fmt.Errorf argument that reads a Text, Topic or Payload field, or a topic
// or payload parameter, goes through peerText.
func TestInboundErrorsCutPeerStrings(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	for _, name := range []string{"command.go", "set.go", "instance.go", "sweep.go", "birth.go"} {
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) < 2 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Errorf" {
				return true
			}
			if pkg, ok := sel.X.(*ast.Ident); !ok || pkg.Name != "fmt" {
				return true
			}
			for _, arg := range call.Args[1:] {
				switch e := arg.(type) {
				case *ast.SelectorExpr:
					if e.Sel.Name == "Text" || e.Sel.Name == "Topic" || e.Sel.Name == "Payload" {
						t.Errorf("%s: fmt.Errorf over .%s — use peerText", fset.Position(call.Pos()), e.Sel.Name)
					}
				case *ast.Ident:
					if e.Name == "topic" || e.Name == "payload" {
						t.Errorf("%s: fmt.Errorf over %s — use peerText", fset.Position(call.Pos()), e.Name)
					}
				}
			}
			return true
		})
	}
}

// The runtime names the topic it watches, and it is Home Assistant's default
// whatever the discovery prefix (components/mqtt/const.py:287, :367-372 at
// 2026.12.3), so a consumer subscribing on its own need not derive it from
// the prefix.
func TestRuntimeBirthTopicIsTheWatchedOne(t *testing.T) {
	t.Parallel()
	if got := New(newFake(), Config{Prefix: "x"}).BirthTopic(); got != DefaultBirthTopic {
		t.Errorf("BirthTopic() under prefix x = %q, want %q", got, DefaultBirthTopic)
	}
	if got := New(newFake(), Config{BirthTopic: "ha/status"}).BirthTopic(); got != "ha/status" {
		t.Errorf("BirthTopic() with Config.BirthTopic = %q, want ha/status", got)
	}
}

// A value that contains itself (twice, so the walk would branch), unrolled to
// the depth bound, is 2^64 visits — a hang — where json.Marshal returns its
// cycle error. Every entry point of the
// non-finite rule must answer at once, and not with ErrNonFiniteValue: the
// value's trouble is its shape, not a float.
func TestCyclicValueIsRefusedNotWalked(t *testing.T) {
	t.Parallel()
	cyclic := func(withNaN bool) any {
		m := map[string]any{}
		m["a"], m["b"] = m, m
		if withNaN {
			m["c"] = math.NaN()
		}
		return m
	}
	st := NewStatePublisher(newFake(), StateConfig{Encoding: discovery.StatusObjectEncoding})
	for _, withNaN := range []bool{false, true} {
		for name, call := range map[string]func() error{
			"marshalNoValue": func() error { _, err := marshalNoValue(cyclic(withNaN)); return err },
			"RenderRawValue": func() error { _, err := RenderRawValue(cyclic(withNaN)); return err },
			"Envelope.JSON":  func() error { _, err := (Envelope{Value: cyclic(withNaN)}).JSON(); return err },
			"PublishStatus": func() error {
				_, err := st.PublishStatus(context.Background(), "a/status", Observation{Value: cyclic(withNaN)})
				return err
			},
		} {
			done := make(chan error, 1)
			go func() { done <- call() }()
			select {
			case err := <-done:
				if err == nil {
					t.Errorf("%s (NaN %v): a cyclic value was accepted", name, withNaN)
				}
				if !withNaN && errors.Is(err, ErrNonFiniteValue) {
					t.Errorf("%s: a cycle without a float reported as ErrNonFiniteValue: %v", name, err)
				}
			case <-time.After(2 * time.Second):
				t.Fatalf("%s (NaN %v): still walking a cyclic value after 2 s", name, withNaN)
			}
		}
	}
}

// A non-finite float in the status extension is refused with the same named
// error as one in the value.
func TestNonFiniteExtensionIsNamed(t *testing.T) {
	t.Parallel()
	st := NewStatePublisher(newFake(), StateConfig{Encoding: discovery.StatusObjectEncoding, ExtensionKey: "ext"})
	_, err := st.PublishStatus(context.Background(), "a/status", Observation{Value: 1, Ext: map[string]any{"x": math.Inf(1)}})
	if !errors.Is(err, ErrNonFiniteValue) {
		t.Errorf("err = %v, want ErrNonFiniteValue", err)
	}
}

type namedMode string

type namedFloat float64

type quotedName string

func (q quotedName) MarshalJSON() ([]byte, error) { return []byte(`"q:` + string(q) + `"`), nil }

// A named scalar renders on a raw topic as its underlying kind does — a named
// string is not JSON-quoted, a named float has no exponent form — while a
// type with its own encoding keeps it.
func TestRawNamedScalarsRenderAsTheirKind(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		v    any
		want string
	}{
		{namedMode("heat"), "heat"},
		{namedFloat(1e21), "1000000000000000000000"},
		{namedFloat(21.5), "21.5"},
		{int8(-3), "-3"},
		{quotedName("x"), `"q:x"`},
		{json.Number("1.50"), "1.50"},
	} {
		got, err := RenderRawValue(c.v)
		if err != nil || string(got) != c.want {
			t.Errorf("RenderRawValue(%T %v) = %q, %v; want %q", c.v, c.v, got, err, c.want)
		}
	}
}

// PublishComponent's ids and platform are topic segments. A `/` in the node
// id gives a five-level topic core never subscribes and has the supersede
// step retract another document's <prefix>/device/a/b/config; ids outside
// core's TOPIC_MATCHER, or a platform core does not subscribe, give a config
// nobody reads (components/mqtt/discovery.py:75-78, :843-856 at 2026.12.3).
// Refused before anything is sent, as PublishBundle refuses its node id.
func TestPublishComponentRefusesIllegalSegments(t *testing.T) {
	t.Parallel()
	ok := discovery.Component{Platform: "sensor"}
	for _, c := range []struct {
		node, object string
		comp         discovery.Component
	}{
		{"a/b", "o", ok},
		{"a b", "o", ok},
		{"+", "o", ok},
		{"n", "o/p", ok},
		{"n", "#", ok},
		{"n", "o", discovery.Component{Platform: "not_a_platform"}},
	} {
		f := newFake()
		foreign := "homeassistant/device/a/b/config"
		f.seed(foreign, []byte(`{"dev":{"ids":["x"]}}`))
		f.reset()
		sent, err := New(f, Config{}).PublishComponent(context.Background(), c.node, c.object, c.comp)
		if sent || !errors.Is(err, discovery.ErrUnpublishable) {
			t.Errorf("PublishComponent(%q, %q, %s) = %v, %v; want refused with ErrUnpublishable", c.node, c.object, c.comp.Platform, sent, err)
		}
		if ops := f.publishes(); len(ops) != 0 {
			t.Errorf("PublishComponent(%q, %q): sent %v", c.node, c.object, ops)
		}
		if !f.holds(foreign) {
			t.Errorf("PublishComponent(%q, %q) retracted %s", c.node, c.object, foreign)
		}
	}
	// The legal form still publishes.
	f := newFake()
	if sent, err := New(f, Config{}).PublishComponent(context.Background(), "n", "o", ok); !sent || err != nil {
		t.Errorf("legal PublishComponent = %v, %v", sent, err)
	}
}

// gatedPlane is one dedup-gated plane under a hook transport: the config
// runtime or the state publisher.
type gatedPlane struct {
	name               string
	topic              string
	oldP, newP         []byte
	publish            func(context.Context, []byte) (bool, error)
	retract, republish func(context.Context) error
	h                  *hookTransport
	// onWait sets the plane's test seam that runs when a publish waits
	// for a re-retraction's mark.
	onWait func(func(string))
}

func gatedPlanes() []func() gatedPlane {
	return []func() gatedPlane{
		func() gatedPlane {
			h := &hookTransport{fakeTransport: newFake()}
			r := New(h, Config{})
			const topic = "homeassistant/sensor/n/o/config"
			return gatedPlane{
				name: "config", topic: topic, oldP: []byte(`{"v":1}`), newP: []byte(`{"v":2}`), h: h,
				publish:   func(ctx context.Context, b []byte) (bool, error) { return r.Publish(ctx, topic, b) },
				retract:   func(ctx context.Context) error { return r.Retract(ctx, topic) },
				republish: func(ctx context.Context) error { _, err := r.Republish(ctx); return err },
				onWait:    func(f func(string)) { r.retractWait = f },
			}
		},
		func() gatedPlane {
			h := &hookTransport{fakeTransport: newFake()}
			p := NewStatePublisher(h, StateConfig{})
			const topic = "bridge/dev/temp"
			return gatedPlane{
				name: "state", topic: topic, oldP: []byte("1"), newP: []byte("2"), h: h,
				publish:   func(ctx context.Context, b []byte) (bool, error) { return p.Publish(ctx, topic, b) },
				retract:   func(ctx context.Context) error { return p.Evict(ctx, topic) },
				republish: func(ctx context.Context) error { _, err := p.Republish(ctx); return err },
				onWait:    func(f func(string)) { p.reEvictWait = f },
			}
		},
	}
}

// A birth replay that finds its topic retracted beside it retracts once
// more. Were that re-retraction unstamped, a publish already in flight that
// reached the broker before it would settle with a closed gate over a topic
// the broker no longer holds, and the next identical publish would send
// nothing — the entity would stay deleted until the next birth. The
// re-retraction is stamped, so that publish settles ungated, and marked, so
// a publish started beside it lands after it.
func TestReplayReRetractKeepsALaterPublish(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, mk := range gatedPlanes() {
		// A publish already in flight: stamped before the replay decides
		// the re-retraction, on the wire just before it.
		pl := mk()
		if _, err := pl.publish(ctx, pl.oldP); err != nil {
			t.Fatal(err)
		}
		parked, release, published := make(chan struct{}), make(chan struct{}), make(chan struct{})
		empties := 0
		pl.h.before = func(topic string, payload []byte) {
			if topic != pl.topic {
				return
			}
			if bytes.Equal(payload, pl.oldP) {
				// The replay's write: retract beside it, then start a
				// publish that parks on the wire.
				pl.h.before = nil
				_ = pl.retract(ctx)
				pl.h.before = func(topic string, payload []byte) {
					switch {
					case bytes.Equal(payload, pl.newP):
						close(parked)
						<-release
					case len(payload) == 0:
						empties++
						// The re-retraction: the parked publish reaches the
						// broker first.
						close(release)
						<-published
					}
				}
				go func() {
					_, _ = pl.publish(ctx, pl.newP)
					close(published)
				}()
				<-parked
			}
		}
		if err := pl.republish(ctx); err != nil {
			t.Fatalf("%s: %v", pl.name, err)
		}
		pl.h.before = nil
		if empties != 1 {
			t.Fatalf("%s fixture: %d re-retractions, want 1", pl.name, empties)
		}
		// The in-flight publish keeps its entry: the next
		// birth replay puts it back.
		if err := pl.republish(ctx); err != nil {
			t.Fatal(err)
		}
		if got, _ := pl.h.retainedText(pl.topic); got != string(pl.newP) {
			t.Errorf("%s, publish in flight: the next replay left %q, want %q", pl.name, got, pl.newP)
		}
		if _, err := pl.publish(ctx, pl.newP); err != nil {
			t.Fatal(err)
		}
		if got, _ := pl.h.retainedText(pl.topic); got != string(pl.newP) {
			t.Errorf("%s, publish in flight: broker holds %q after an identical publish, want %q", pl.name, got, pl.newP)
		}

		// A publish started beside the re-retraction waits for it and
		// lands after it; nothing deadlocks.
		pl = mk()
		if _, err := pl.publish(ctx, pl.oldP); err != nil {
			t.Fatal(err)
		}
		beside := make(chan error, 1)
		pl.h.before = func(topic string, payload []byte) {
			if topic != pl.topic {
				return
			}
			if bytes.Equal(payload, pl.oldP) {
				pl.h.before = nil
				_ = pl.retract(ctx)
				// The next empty write on the topic is the replay's
				// re-retraction.
				pl.h.before = func(topic string, payload []byte) {
					if topic == pl.topic && len(payload) == 0 {
						pl.h.before = nil
						// The mark is set: the publish must wait for it
						// which the seam reports.
						waiting := make(chan struct{})
						var once sync.Once
						pl.onWait(func(string) { once.Do(func() { close(waiting) }) })
						go func() { _, err := pl.publish(ctx, pl.newP); beside <- err }()
						select {
						case <-waiting:
						case <-time.After(2 * time.Second):
							t.Errorf("%s: a publish beside the re-retraction did not wait for it", pl.name)
						}
					}
				}
			}
		}
		done := make(chan error, 1)
		go func() { done <- pl.republish(ctx) }()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("%s: %v", pl.name, err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: replay deadlocked against a publish beside its re-retraction", pl.name)
		}
		if err := <-beside; err != nil {
			t.Fatalf("%s: publish beside: %v", pl.name, err)
		}
		if got, _ := pl.h.retainedText(pl.topic); got != string(pl.newP) {
			t.Errorf("%s, publish beside: broker holds %q, want %q", pl.name, got, pl.newP)
		}
	}
}
