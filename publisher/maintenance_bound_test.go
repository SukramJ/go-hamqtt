// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package publisher

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"log/slog"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Maintenance warnings are limited per kind; topics in the diagnostics are
// cut.

const floodN = 2000

// floodLimit is the most records a limited kind may write for n events.
const floodLimit = noiseBurst + floodN/noiseEvery

func countMsg(log, msg string) int {
	return strings.Count(log, "msg="+msg+" ")
}

func TestMaintenanceWarningsAreLimitedPerKind(t *testing.T) {
	t.Parallel()
	var level slog.LevelVar
	setter := LevelVarSetter(&level)
	for _, tc := range []struct {
		name     string
		cfg      InstanceConfig
		topic    string
		payload  func(i int) string
		msg      string
		maxCount int
	}{
		{
			name: "rejected level", cfg: InstanceConfig{SetLogLevel: setter},
			topic: "loglevel", payload: func(int) string { return "verbose" },
			msg: "publisher.maintenance.loglevel_rejected", maxCount: floodLimit,
		},
		{
			name: "no setter", cfg: InstanceConfig{},
			topic: "loglevel", payload: func(int) string { return "debug" },
			msg: "publisher.maintenance.loglevel_unsupported", maxCount: floodLimit,
		},
		{
			name: "the same level again", cfg: InstanceConfig{SetLogLevel: setter},
			topic: "loglevel", payload: func(int) string { return "warn" },
			msg: "publisher.maintenance.loglevel", maxCount: 1,
		},
		{
			name: "alternating levels", cfg: InstanceConfig{SetLogLevel: func(slog.Level) {}},
			topic: "loglevel", payload: func(i int) string { return []string{"warn", "error"}[i%2] },
			msg: "publisher.maintenance.loglevel", maxCount: floodLimit,
		},
		{
			name: "restart unsupervised", cfg: InstanceConfig{Shutdown: func() {}, Supervised: func() bool { return false }},
			topic: "restart", payload: func(int) string { return "1" },
			msg: "publisher.maintenance.restart_refused", maxCount: floodLimit,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rig := newMaintenanceRig(t, tc.cfg, CommandConfig{})
			for i := range floodN {
				rig.broker.fanout("zendure/maintenance/set/"+tc.topic, []byte(tc.payload(i)), false)
			}
			rig.router.WaitIdle()
			got := countMsg(rig.log.String(), tc.msg)
			if got == 0 || got > tc.maxCount {
				t.Fatalf("%d messages wrote %d %s records, want 1..%d", floodN, got, tc.msg, tc.maxCount)
			}
		})
	}
}

// maxCutAttr is the longest attribute a cut value can produce: the kept
// bytes plus the length suffix.
const maxCutAttr = maxPeerLogBytes + len("…(65535 bytes)")

func longestLogLine(log string) int {
	n := 0
	for line := range strings.SplitSeq(log, "\n") {
		n = max(n, len(line))
	}
	return n
}

func TestMaintenanceRetainedDropCutsTheTopic(t *testing.T) {
	t.Parallel()
	rig := newMaintenanceRig(t, InstanceConfig{}, CommandConfig{DeliverRetained: true})
	rig.send("zendure/maintenance/set/"+strings.Repeat("x", 60000), "1", true)
	log := rig.log.String()
	if !strings.Contains(log, "publisher.maintenance.retained_drop") {
		t.Fatalf("fixture: no retained_drop record:\n%.300s", log)
	}
	if n := longestLogLine(log); n > 2*maxCutAttr+200 {
		t.Fatalf("a log line of %d bytes; the topic must be cut", n)
	}
}

func TestSweepRetractFailedCutsTheTopic(t *testing.T) {
	t.Parallel()
	f := newFake()
	topic := "homeassistant/sensor/n/" + strings.Repeat("o", 60000) + "/config"
	f.seed(topic, []byte(`{"a":1}`))
	f.failPublish = func(string) error { return errors.New("refused") }
	l := &syncLog{}
	r := New(f, Config{SweepWindow: time.Millisecond, Logger: l.logger()})
	if _, err := r.Sweep(context.Background(), SweepRequest{Owns: ownsAll}); err != nil {
		t.Fatal(err)
	}
	log := l.String()
	if !strings.Contains(log, "publisher.sweep.retract_failed") {
		t.Fatalf("fixture: no retract_failed record:\n%.300s", log)
	}
	if n := longestLogLine(log); n > 2*maxCutAttr+200 {
		t.Fatalf("a log line of %d bytes; the retained topic must be cut", n)
	}
}

// Standing guard: in the inbound files, an attribute keyed "topic" or
// "payload", or one whose value reads a Topic or Payload field or a topic or
// payload parameter, is built with peerAttr, not slog.String.
func TestInboundDiagnosticsCutPeerStrings(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	for _, name := range []string{"command.go", "set.go", "instance.go", "sweep.go", "birth.go"} {
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) != 2 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "String" {
				return true
			}
			if pkg, ok := sel.X.(*ast.Ident); !ok || pkg.Name != "slog" {
				return true
			}
			if key, ok := call.Args[0].(*ast.BasicLit); ok {
				if k, _ := strconv.Unquote(key.Value); k == "topic" || k == "payload" {
					t.Errorf("%s: slog.String(%s, …) — use peerAttr", fset.Position(call.Pos()), key.Value)
					return true
				}
			}
			ast.Inspect(call.Args[1], func(v ast.Node) bool {
				switch e := v.(type) {
				case *ast.SelectorExpr:
					if e.Sel.Name == "Topic" || e.Sel.Name == "Payload" {
						t.Errorf("%s: slog.String over .%s — use peerAttr", fset.Position(call.Pos()), e.Sel.Name)
					}
				case *ast.Ident:
					if e.Name == "topic" || e.Name == "payload" {
						t.Errorf("%s: slog.String over %s — use peerAttr", fset.Position(call.Pos()), e.Name)
					}
				}
				return true
			})
			return true
		})
	}
}

// A level set over MQTT that hides warnings is still on record in the log it
// silences: the line that says so is written while warnings pass.
func TestALogLevelAboveWarnIsLoggedBeforeItApplies(t *testing.T) {
	t.Parallel()
	for _, start := range []slog.Level{slog.LevelInfo, slog.LevelError} {
		var level slog.LevelVar
		level.Set(start)
		var out syncLog
		log := slog.New(slog.NewTextHandler(&out, &slog.HandlerOptions{Level: &level}))
		rig := maintenanceRig{broker: newCmdBroker()}
		rig.router = NewCommandRouter(rig.broker, CommandConfig{Logger: log})
		i := testInstance(t, newFake(), InstanceConfig{SetLogLevel: LevelVarSetter(&level), Logger: log})
		if err := i.Register(rig.router); err != nil {
			t.Fatal(err)
		}
		if err := rig.router.Start(context.Background()); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = rig.router.Stop(context.Background()) })

		if start == slog.LevelError {
			// The way back down is logged once the lower level applies.
			rig.send("zendure/maintenance/set/loglevel", "info", false)
			if !strings.Contains(out.String(), "msg=publisher.maintenance.loglevel level=info") {
				t.Errorf("lowering from error left no line: %q", out.String())
			}
		}
		rig.send("zendure/maintenance/set/loglevel", "error", false)
		if level.Level() != slog.LevelError {
			t.Fatalf("level = %v, want error", level.Level())
		}
		if !strings.Contains(out.String(), "msg=publisher.maintenance.loglevel level=error") {
			t.Errorf("start %v: raising to error left no line: %q", start, out.String())
		}
	}
}
