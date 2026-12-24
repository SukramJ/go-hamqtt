// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package publisher

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// The diagnostics a peer drives one per message are limited at debug level
// as they are at warn: one `loglevel` message can make debug visible, and
// the same peer can then repeat the message at line rate.
func TestPeerDrivenDebugLinesAreLimited(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		cfg      InstanceConfig
		router   CommandConfig
		topic    string
		retained bool
		payload  string
		msg      string
	}{
		{
			name: "retained command", topic: "zendure/maintenance/set/restart", retained: true,
			msg: "publisher.command.retained_drop",
		},
		{
			name: "retained maintenance", router: CommandConfig{DeliverRetained: true},
			topic: "zendure/maintenance/set/restart", retained: true,
			msg: "publisher.maintenance.retained_drop",
		},
		{
			name:  "restart already under way",
			cfg:   InstanceConfig{Shutdown: func() {}, Supervised: func() bool { return true }},
			topic: "zendure/maintenance/set/restart",
			msg:   "publisher.maintenance.restart_pending",
		},
		{
			name: "empty set", topic: "zendure/maintenance/set/loglevel", payload: " ",
			msg: "publisher.command.empty_set",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rig := newMaintenanceRig(t, tc.cfg, tc.router)
			payload := tc.payload
			if payload == "" {
				payload = "1"
			}
			for range floodN {
				rig.broker.fanout(tc.topic, []byte(payload), tc.retained)
			}
			rig.router.WaitIdle()
			got := countMsg(rig.log.String(), tc.msg)
			if got == 0 || got > floodLimit {
				t.Fatalf("%d messages wrote %d %s records, want 1..%d", floodN, got, tc.msg, floodLimit)
			}
		})
	}
}

// debugUnlimited names the peer-driven debug lines in files outside this
// change's reach that are not limited yet; each entry is a known residual,
// and the guard fails for any other.
var debugUnlimited = map[string]bool{}

// Standing guard: in every non-test file of the package, a log record at
// any level that carries a peer's string (built with peerAttr) sits inside
// an `if` whose condition or init ticks a limiter — a peer can repeat it at
// line rate. It read three files and two levels until HQ-P3-test-04, which
// is how the sweep's per-topic retraction warning stayed outside it.
func TestPeerDrivenDiagnosticsSitUnderALimiter(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	for _, name := range r3iNonTestFiles(t) {
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		var stack []ast.Node
		ast.Inspect(file, func(n ast.Node) bool {
			if n == nil {
				stack = stack[:len(stack)-1]
				return true
			}
			stack = append(stack, n)
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			// A logger derived with a peer attribute logs it on every
			// record without a peerAttr of its own: the derivation is
			// what is flagged (HQ-P3 pre-merge PM-02).
			if (sel.Sel.Name == "With" || sel.Sel.Name == "WithGroup") && r3iAnyPeerAttr(call.Args) {
				t.Errorf("%s: %s binds a peer string to a logger; log it per record under a limiter instead",
					fset.Position(call.Pos()), sel.Sel.Name)
				return true
			}
			at, isLog := r3iLogMsgArg[sel.Sel.Name]
			if !isLog || len(call.Args) <= at || !carriesPeerAttr(call) {
				return true
			}
			if limited(stack) {
				return true
			}
			msg := ""
			if lit, ok := call.Args[at].(*ast.BasicLit); ok {
				msg = lit.Value[1 : len(lit.Value)-1]
			}
			if debugUnlimited[msg] {
				t.Logf("%s: %s is a known unlimited residual", fset.Position(call.Pos()), msg)
				return true
			}
			if warnBounded[msg] {
				return true
			}
			t.Errorf("%s: %s %s carries a peer string and is not under a limiter's tick",
				fset.Position(call.Pos()), sel.Sel.Name, msg)
			return true
		})
	}
}

// r3iLogMsgArg maps each *slog.Logger method that writes a record to the
// index of its message argument: every level, the *Context forms, Log and
// LogAttrs.
var r3iLogMsgArg = map[string]int{
	"Debug": 0, "Info": 0, "Warn": 0, "Error": 0,
	"DebugContext": 1, "InfoContext": 1, "WarnContext": 1, "ErrorContext": 1,
	"Log": 2, "LogAttrs": 2,
}

// r3iNonTestFiles lists the package's non-test Go files, so a new file is
// read the day it lands.
func r3iNonTestFiles(t *testing.T) []string {
	t.Helper()
	all, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, n := range all {
		if !strings.HasSuffix(n, "_test.go") {
			names = append(names, n)
		}
	}
	if len(names) < 10 {
		t.Fatalf("found %d non-test files (%v); the guard reads the wrong directory", len(names), names)
	}
	return names
}

// warnBounded names the warnings bounded by something other than a tick:
// once per process, or once per crossing of a queue bound.
var warnBounded = map[string]bool{
	"publisher.maintenance.restart":         true, // inside shutdown.Do
	"publisher.command.dropped_after_close": true, // once per push to a closed pool
	"publisher.command.overflow":            true, // on the crossing only
	"publisher.command.overflow_ended":      true, // on the crossing only
	"publisher.command.backlog":             true, // on the crossing only
}

func carriesPeerAttr(call *ast.CallExpr) bool {
	return r3iAnyPeerAttr(call.Args[1:])
}

func r3iAnyPeerAttr(args []ast.Expr) bool {
	found := false
	for _, a := range args {
		ast.Inspect(a, func(n ast.Node) bool {
			if c, ok := n.(*ast.CallExpr); ok {
				if id, ok := c.Fun.(*ast.Ident); ok && id.Name == "peerAttr" {
					found = true
				}
			}
			return !found
		})
	}
	return found
}

// limited reports whether the record sits in the body of an if statement
// that ticks a limiter in its init or condition. The else branch is the
// tick's refusal and does not count (HQ-P3 pre-merge PM-02).
func limited(stack []ast.Node) bool {
	for i := len(stack) - 1; i >= 0; i-- {
		ifs, ok := stack[i].(*ast.IfStmt)
		if !ok || i+1 >= len(stack) || stack[i+1] != ast.Node(ifs.Body) {
			continue
		}
		ticks := false
		for _, part := range []ast.Node{ifs.Init, ifs.Cond} {
			if part == nil {
				continue
			}
			ast.Inspect(part, func(n ast.Node) bool {
				if c, ok := n.(*ast.CallExpr); ok {
					if s, ok := c.Fun.(*ast.SelectorExpr); ok && s.Sel.Name == "tick" {
						ticks = true
					}
				}
				return !ticks
			})
		}
		if ticks {
			return true
		}
	}
	return false
}
