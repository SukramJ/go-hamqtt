// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package publisher

import (
	"fmt"
	"log/slog"
	"runtime/debug"
	"strconv"
	"sync/atomic"
	"unicode/utf8"
)

// maxPeerLogBytes bounds how much of a peer-chosen string — an inbound
// topic, a command payload — reaches one log attribute. A publisher on a
// subscribed topic chooses both, up to the transport's packet limit, and a
// diagnostic that copies them whole turns every message into a log line of
// the peer's size.
const maxPeerLogBytes = 256

// peerText returns s cut to [maxPeerLogBytes] at a rune boundary, with the
// full length appended when it was cut, so a reader can tell a truncated
// value from a short one.
func peerText(s string) string {
	if len(s) <= maxPeerLogBytes {
		return s
	}
	cut := maxPeerLogBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…(" + strconv.Itoa(len(s)) + " bytes)"
}

// peerAttr is [slog.String] over [peerText].
func peerAttr(key, s string) slog.Attr {
	return slog.String(key, peerText(s))
}

// Peer noise limits: the first noiseBurst events of one kind are logged,
// then one in every noiseEvery, each with the running count — the shape
// go-mqtt uses for the events a broker can repeat at line rate.
const (
	noiseBurst = 10
	noiseEvery = 1000
)

// noise counts one kind of peer-driven diagnostic. The zero value is ready.
type noise struct{ n atomic.Uint64 }

// tick counts one event and reports whether it is to be logged, with the
// count to log it with.
func (c *noise) tick() (count uint64, log bool) {
	n := c.n.Add(1)
	return n, n <= noiseBurst || n%noiseEvery == 0
}

// runContained runs fn and contains a panic in it, as go-mqtt's handler
// dispatch does. fn is consumer code running on input a peer chose; an
// unrecovered panic on one of this package's own goroutines would end the
// process. The panic is logged with its type and, for the first
// [noiseBurst] panics counted by c, its stack — never its value, which may
// carry the peer's payload. A consumer that wants a panic to be fatal
// recovers and exits in its own handler.
func runContained(log *slog.Logger, c *noise, msg string, fn func()) {
	defer func() {
		r := recover()
		if r == nil {
			return
		}
		n := c.n.Add(1)
		switch {
		case n <= noiseBurst:
			log.Error(msg,
				slog.String("panic_type", fmt.Sprintf("%T", r)),
				slog.String("stack", string(debug.Stack())), slog.Uint64("count", n))
		case n%noiseEvery == 0:
			log.Error(msg,
				slog.String("panic_type", fmt.Sprintf("%T", r)), slog.Uint64("count", n))
		}
	}()
	fn()
}
