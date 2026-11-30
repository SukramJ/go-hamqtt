// SPDX-License-Identifier: MIT
// Copyright (C) 2026 go-hamqtt authors.

package publisher

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"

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
