// SPDX-License-Identifier: MIT
// Copyright (C) 2026 go-hamqtt authors.

package publisher

import (
	"context"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"math"
	"strings"
	"testing"
	"time"

	"sukramj.dev/go-hamqtt/discovery"
	"sukramj.dev/go-hamqtt/model"
)

// HQ-P4-data-102: a conversion error carries the peer's value, and a
// consumer logs err.Error(); a packet-sized value must not become a
// packet-sized (or, %q-escaped, four times that) error string.
func TestP4SetValueErrorsCutPeerText(t *testing.T) {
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

// Standing guard (HQ-P4-data-102), the sibling of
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

// HQ-P4-api-145: the runtime names the topic it watches, and it is Home
// Assistant's default whatever the discovery prefix (decision 72), so a
// consumer subscribing on its own no longer derives it from the prefix.
func TestP4RuntimeBirthTopicIsTheWatchedOne(t *testing.T) {
	t.Parallel()
	if got := New(newFake(), Config{Prefix: "x"}).BirthTopic(); got != DefaultBirthTopic {
		t.Errorf("BirthTopic() under prefix x = %q, want %q", got, DefaultBirthTopic)
	}
	if got := New(newFake(), Config{BirthTopic: "ha/status"}).BirthTopic(); got != "ha/status" {
		t.Errorf("BirthTopic() with Config.BirthTopic = %q, want ha/status", got)
	}
}

// HQ-P4-data-141: a value that contains itself (twice, so the walk would
// branch) was unrolled to the depth bound — 2^64 visits, a hang — where
// json.Marshal returns its cycle error. Every entry point of the
// non-finite rule must answer at once, and not with ErrNonFiniteValue: the
// value's trouble is its shape, not a float.
func TestP4CyclicValueIsRefusedNotWalked(t *testing.T) {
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

// HQ-P4-err-149: a non-finite float in the status extension is decision
// 70's error, named as it is in the value.
func TestP4NonFiniteExtensionIsNamed(t *testing.T) {
	t.Parallel()
	st := NewStatePublisher(newFake(), StateConfig{Encoding: discovery.StatusObjectEncoding, ExtensionKey: "ext"})
	_, err := st.PublishStatus(context.Background(), "a/status", Observation{Value: 1, Ext: map[string]any{"x": math.Inf(1)}})
	if !errors.Is(err, ErrNonFiniteValue) {
		t.Errorf("err = %v, want ErrNonFiniteValue", err)
	}
}

type p4Mode string

type p4Celsius float64

type p4Quoted string

func (q p4Quoted) MarshalJSON() ([]byte, error) { return []byte(`"q:` + string(q) + `"`), nil }

// HQ-P4-data-142: a named scalar renders on a raw topic as its underlying
// kind does — a named string was JSON-quoted, a named float came out in
// exponent form — while a type with its own encoding keeps it.
func TestP4RawNamedScalarsRenderAsTheirKind(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		v    any
		want string
	}{
		{p4Mode("heat"), "heat"},
		{p4Celsius(1e21), "1000000000000000000000"},
		{p4Celsius(21.5), "21.5"},
		{int8(-3), "-3"},
		{p4Quoted("x"), `"q:x"`},
		{json.Number("1.50"), "1.50"},
	} {
		got, err := RenderRawValue(c.v)
		if err != nil || string(got) != c.want {
			t.Errorf("RenderRawValue(%T %v) = %q, %v; want %q", c.v, c.v, got, err, c.want)
		}
	}
}

// HQ-P4-disc-143: PublishComponent's ids and platform are topic segments.
// A `/` in the node id published a five-level topic core never subscribes
// and made the supersede step retract another document's
// <prefix>/device/a/b/config; ids outside core's TOPIC_MATCHER, or a
// platform core does not subscribe, published a config nobody reads.
// Refused before anything is sent, as PublishBundle refuses its node id.
func TestP4PublishComponentRefusesIllegalSegments(t *testing.T) {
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
