// SPDX-License-Identifier: MIT
// Copyright (C) 2026 go-hamqtt authors.

package publisher

import (
	"go/ast"
	"go/parser"
	"go/token"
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

// Standing guard: in the inbound files, a Debug or Warn record that carries
// a peer's string (built with peerAttr) sits inside an `if` whose condition
// or init ticks a limiter — a peer can repeat it at line rate.
func TestPeerDrivenDiagnosticsSitUnderALimiter(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	for _, name := range []string{"command.go", "set.go", "instance.go"} {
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
			if !ok || (sel.Sel.Name != "Debug" && sel.Sel.Name != "Warn") || !carriesPeerAttr(call) {
				return true
			}
			if limited(stack) {
				return true
			}
			msg := ""
			if lit, ok := call.Args[0].(*ast.BasicLit); ok {
				msg = lit.Value[1 : len(lit.Value)-1]
			}
			if sel.Sel.Name == "Debug" && debugUnlimited[msg] {
				t.Logf("%s: %s is a known unlimited residual", fset.Position(call.Pos()), msg)
				return true
			}
			if sel.Sel.Name == "Warn" && warnBounded[msg] {
				return true
			}
			t.Errorf("%s: %s %s carries a peer string and is not under a limiter's tick",
				fset.Position(call.Pos()), sel.Sel.Name, msg)
			return true
		})
	}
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
	found := false
	for _, a := range call.Args[1:] {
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

// limited reports whether an enclosing if statement ticks a limiter in its
// init or condition.
func limited(stack []ast.Node) bool {
	for i := len(stack) - 1; i >= 0; i-- {
		ifs, ok := stack[i].(*ast.IfStmt)
		if !ok {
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
