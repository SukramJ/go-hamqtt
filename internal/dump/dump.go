// SPDX-License-Identifier: MIT
// Copyright (C) 2026 go-hamqtt authors.

// Package dump reads a capture of retained MQTT messages.
//
// It is the shared front end of the command-line tools, and it is internal
// because the capture format is a convenience between them rather than an
// interface this module offers anyone. A consumer wanting to inspect a live
// broker should use its own transport and this module's [discovery] package
// directly.
package dump

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"sukramj.dev/go-hamqtt/discovery"
)

// Record is one retained message: a topic and whatever was on it.
type Record struct {
	Topic   string          `json:"topic"`
	Payload json.RawMessage `json:"payload"`
}

// Read parses an NDJSON capture, one [Record] per line.
//
// Blank lines are skipped so a capture can be concatenated or hand-edited
// without ceremony. A line that does not parse is an error rather than a
// finding: the operator's capture being malformed and Home Assistant's
// schema being violated are different problems, and conflating them sends
// them looking in the wrong place.
func Read(r io.Reader, visit func(Record) error) error {
	sc := bufio.NewScanner(r)
	// A device bundle for a forty-entity device is well past the default
	// 64 KiB token, and truncating one reports the tail as a parse error on
	// a line that is perfectly valid.
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)

	line := 1
	for ; sc.Scan(); line++ {
		text := strings.TrimSpace(sc.Text())
		if text == "" {
			continue
		}
		var rec Record
		if err := json.Unmarshal([]byte(text), &rec); err != nil {
			return fmt.Errorf("line %d: %w", line, err)
		}
		if err := visit(rec); err != nil {
			return fmt.Errorf("line %d (%s): %w", line, Printable(rec.Topic), err)
		}
	}
	if err := sc.Err(); err != nil {
		// The line the scanner stopped on, so an over-long record in a
		// capture of thousands of lines can be found.
		return fmt.Errorf("line %d: %w", line, err)
	}
	return nil
}

// Printable returns s with every rune that is not printable escaped in Go
// syntax (`\x1b`, `\u2028`, an invalid byte as `\xff`), and everything else
// unchanged.
//
// The tools print what a capture carries — topics, labels taken from them,
// validator texts that quote keys and values — to an operator's terminal,
// and a capture is written by whoever could publish to the broker. A control
// sequence in a topic would otherwise reach the terminal as one: clear the
// screen, retitle the window, or hide the lines before it. Printable text,
// including non-ASCII letters, is left alone so a report stays readable.
func Printable(s string) string {
	clean := true
	for i, r := range s {
		if !printableRune(s, i, r) {
			clean = false
			break
		}
	}
	if clean {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 8)
	for i, r := range s {
		switch {
		case printableRune(s, i, r):
			b.WriteRune(r)
		case r == utf8.RuneError:
			// An invalid byte: name the byte, not the replacement rune.
			fmt.Fprintf(&b, `\x%02x`, s[i])
		default:
			q := strconv.QuoteRuneToASCII(r)
			b.WriteString(q[1 : len(q)-1])
		}
	}
	return b.String()
}

// Clip shortens s to at most n bytes, cut at a rune boundary and marked with
// a trailing "…". A report repeats an entity's label on every line about
// it, and a label is taken from the capture: unclipped, one long node id
// repeated over many findings makes the report grow with the product of
// the two rather than with the capture.
func Clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}

// printableRune reports whether the rune r at byte offset i of s may be
// written as is. A literal U+FFFD in the input is printable; the same rune
// produced by an invalid byte is not.
func printableRune(s string, i int, r rune) bool {
	if r == utf8.RuneError {
		_, size := utf8.DecodeRuneInString(s[i:])
		return size == 3
	}
	return strconv.IsPrint(r)
}

// Object decodes a payload that should be a JSON object, returning nil for
// an empty one — exactly the payloads [IsEmpty] calls a retraction — and an
// error for everything else that is not an object, a blank string and the
// text `null` inside a string included: only an empty payload retracts a
// config, and such a payload is one Home Assistant cannot read as one.
//
// It accepts the object itself or a string containing it, because both are
// what the sources produce: a broker capture gives strings, Home Assistant's
// own MQTT diagnostics give objects, and an operator should not have to know
// which they have.
func Object(raw json.RawMessage) (map[string]any, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" || trimmed == `""` {
		return nil, nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, err
		}
		if s == "" {
			return nil, nil
		}
		if strings.TrimSpace(s) == "" {
			return nil, errors.New("config payload is blank, not empty")
		}
		raw = json.RawMessage(s)
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, err
	}
	if body == nil {
		// The text `null` inside a string: decodes without error to no
		// map, and is not a retraction.
		return nil, errors.New("config payload is null, not an object")
	}
	return body, nil
}

// IsEmpty reports whether a payload carries nothing — an MQTT retraction.
func IsEmpty(raw json.RawMessage) bool {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" || trimmed == `""` {
		return true
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return false
		}
		return s == ""
	}
	return false
}

// Form is which of the two discovery topic shapes a topic has.
type Form int

const (
	// FormEntity is <prefix>/<platform>/[<node_id>/]<object_id>/config.
	FormEntity Form = iota
	// FormBundle is <prefix>/device/<node_id>/config, or
	// <prefix>/device/<node_id>/<object_id>/config.
	FormBundle
)

// Topic is a parsed discovery config topic.
type Topic struct {
	Platform string
	Node     string
	Object   string
	Form     Form
}

// Label names the entity in a report. Home Assistant lets the per-entity
// form omit the node id, and a bare "/object" reads like a path with a hole
// in it rather than like a name.
func (t Topic) Label() string {
	if t.Node == "" {
		return t.Object
	}
	if t.Object == "" {
		return t.Node
	}
	return t.Node + "/" + t.Object
}

// ParseTopic reads the discovery forms Home Assistant accepts: the
// per-entity form with and without a node id, and the device document with
// and without one. A topic with an empty level where a form has an id is
// not one of them; it parses as publisher.ParseConfigTopic does, which a
// differential test holds it to. Whether Home Assistant reads the config at
// all is [Topic.CoreReads].
//
// `device` is not ambiguous with a platform name — Home Assistant declares 32
// and none is called that — so the first segment separates the two-segment
// bundle from the two-segment per-entity form that omits its node id.
func ParseTopic(topic, prefix string) (Topic, bool) {
	prefix = strings.TrimSuffix(prefix, "/") + "/"
	if !strings.HasPrefix(topic, prefix) || !strings.HasSuffix(topic, "/config") {
		return Topic{}, false
	}
	rest := strings.TrimSuffix(strings.TrimPrefix(topic, prefix), "/config")
	// No form has more than three levels before `config`; counted first so
	// a hostile capture's deep topic costs no split.
	if strings.Count(rest, "/") > 2 {
		return Topic{}, false
	}
	parts := strings.Split(rest, "/")
	switch {
	case len(parts) == 3 && parts[0] == "device":
		// core reads `device/<node_id>/<object_id>/config` as a device
		// document too (components/mqtt/discovery.py:75-78, :854 at
		// 2026.11.3).
		if parts[1] == "" || parts[2] == "" {
			return Topic{}, false
		}
		return Topic{Node: parts[1], Object: parts[2], Form: FormBundle}, true
	case len(parts) == 3:
		if parts[0] == "" || parts[1] == "" || parts[2] == "" {
			return Topic{}, false
		}
		return Topic{Platform: parts[0], Node: parts[1], Object: parts[2], Form: FormEntity}, true
	case len(parts) == 2 && parts[0] == "device":
		if parts[1] == "" {
			return Topic{}, false
		}
		return Topic{Node: parts[1], Form: FormBundle}, true
	case len(parts) == 2:
		if parts[0] == "" || parts[1] == "" {
			return Topic{}, false
		}
		return Topic{Platform: parts[0], Object: parts[1], Form: FormEntity}, true
	default:
		return Topic{}, false
	}
}

// CoreReads reports whether Home Assistant reads a config on this topic at
// all: the platform of the per-entity form must be one it subscribes
// discovery for ([discovery.IsSupportedComponent]), and every node and
// object id must be one of its topic matcher's ids ([discovery.IsCoreID],
// which cites the core lines). The same test as
// publisher.ConfigTopic.CoreReads; a differential test holds the two to
// one answer.
func (t Topic) CoreReads() bool {
	if t.Form == FormEntity && !discovery.IsSupportedComponent(t.Platform) {
		return false
	}
	if t.Node != "" && !discovery.IsCoreID(t.Node) {
		return false
	}
	return t.Object == "" || discovery.IsCoreID(t.Object)
}
