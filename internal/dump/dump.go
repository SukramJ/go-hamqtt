// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.
// core citations: 2026.12.3 (Home Assistant; TestCoreCitationsArePinned)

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

// ErrUnparseable marks a config payload Home Assistant cannot parse.
//
// Home Assistant decodes a payload as UTF-8 and parses it with orjson, which
// refuses invalid UTF-8, a `\uD800`–`\uDFFF` escape that is not half of a
// pair, and nesting deeper than [MaxDepth]. encoding/json replaces the first
// two with U+FFFD and nests far deeper, so without this check the tools
// would call clean a config Home Assistant drops.
var ErrUnparseable = errors.New("not JSON Home Assistant can parse")

// ErrTooLarge marks a config payload over what the tools decode: more than
// [MaxConfigPayload] bytes, [MaxConfigValues] values or [MaxConfigExpanded]
// bytes once its components are built.
var ErrTooLarge = errors.New("over what the tools decode")

const (
	// MaxDepth is the deepest nesting of objects and arrays orjson parses
	// (measured with orjson 3.13.0: 1 024 levels parse, 1 025 do not).
	MaxDepth = 1024

	// MaxConfigPayload bounds the bytes of one config payload. A capture
	// line may be longer — a full capture carries whatever payloads the
	// broker holds, and the tools never decode a non-config one — but a
	// config is decoded into a tree that costs many times its bytes. A
	// forty-entity device document is well under 100 KiB.
	MaxConfigPayload = 1 << 20

	// MaxConfigValues bounds the values in one config payload: objects,
	// arrays and the members and elements in them. Decoded, a small value
	// costs a few hundred bytes of heap, so this — not the byte size —
	// is what bounds the memory one config line can take. A forty-entity
	// device document holds a few thousand.
	MaxConfigValues = 100_000

	// MaxConfigExpanded bounds what the components of one config repeat of
	// it, in bytes as [expandedSize] estimates them. Home Assistant builds
	// every component with the document's device, origin and shared options
	// in it and writes the `~` topic base out in each topic, so this grows
	// with the product of two parts of the payload, which the other two
	// bounds do not see. Forty entities under a 2 KiB frame of device, origin
	// and shared options repeat about 80 KiB.
	MaxConfigExpanded = 16 << 20
)

// valueCost is the estimate, in bytes, for one value a component repeats,
// beside the text in it.
const valueCost = 32

// expandedSize estimates the bytes the components of a decoded config repeat:
// for each component what the document hands down to it, its id once per key
// (a finding on a key names it), and the topic base once per topic that uses
// it.
func expandedSize(body map[string]any) int {
	total := baseCost(body, 0)
	add := func(parent map[string]any, shared, sharedRefs int) {
		for _, key := range []string{"components", "cmps"} {
			comps, _ := parent[key].(map[string]any)
			for id, c := range comps {
				if comp, ok := c.(map[string]any); ok {
					total += shared + len(id)*len(comp) + baseCost(comp, sharedRefs)
				}
			}
		}
	}
	// frame is what a level hands down: all of it but the components.
	frame := func(level map[string]any) int {
		n := 0
		for k, v := range level {
			switch k {
			case "components", "cmps", "child_devices", "cdevs":
			default:
				n += len(k) + weight(v)
			}
		}
		return n
	}
	shared, refs := frame(body), baseRefs(body)
	add(body, shared, refs)
	for _, key := range []string{"child_devices", "cdevs"} {
		children, isList := body[key].([]any)
		if !isList {
			children = []any{body[key]}
		}
		for _, c := range children {
			if child, ok := c.(map[string]any); ok {
				add(child, shared+frame(child), refs)
			}
		}
	}
	return total
}

// weight estimates the bytes of one decoded value.
func weight(v any) int {
	n := valueCost
	switch x := v.(type) {
	case string:
		n += len(x)
	case []any:
		for _, e := range x {
			n += weight(e)
		}
	case map[string]any:
		for k, e := range x {
			n += len(k) + weight(e)
		}
	}
	return n
}

// baseCost is the text a component's `~` writes into its own topics and into
// the inherited ones.
func baseCost(comp map[string]any, inherited int) int {
	base, _ := comp["~"].(string)
	if base == "" {
		return 0
	}
	return len(base) * (baseRefs(comp) + inherited)
}

// baseRefs counts the values of one level, its availability entries included,
// that the topic base is written into: those that start or end with `~`.
func baseRefs(level map[string]any) int {
	n := 0
	count := func(m map[string]any) {
		for _, v := range m {
			if s, ok := v.(string); ok && (strings.HasPrefix(s, "~") || strings.HasSuffix(s, "~")) {
				n++
			}
		}
	}
	count(level)
	for _, key := range []string{"availability", "avty"} {
		switch v := level[key].(type) {
		case map[string]any:
			count(v)
		case []any:
			for _, e := range v {
				if m, ok := e.(map[string]any); ok {
					count(m)
				}
			}
		}
	}
	return n
}

// prescan checks a JSON text before it is decoded: valid UTF-8, no lone
// surrogate escape, nesting no deeper than [MaxDepth], and no more than
// [MaxConfigValues] values. It walks the bytes once without allocating. It
// does not validate the syntax; the decoder after it does.
func prescan(b []byte) error {
	if !utf8.Valid(b) {
		return fmt.Errorf("%w: invalid UTF-8", ErrUnparseable)
	}
	depth, values := 0, 0
	opened := false // the last token opened a container
	for i := 0; i < len(b); i++ {
		c := b[i]
		switch c {
		case ' ', '\t', '\n', '\r':
			continue
		case '{', '[':
			if opened {
				values++
			}
			depth++
			if depth > MaxDepth {
				return fmt.Errorf("%w: nested deeper than %d", ErrUnparseable, MaxDepth)
			}
			values++
			opened = true
		case '}', ']':
			depth--
			opened = false
		case ',':
			values++
			opened = false
		case '"':
			if opened {
				values++
				opened = false
			}
			end, err := scanString(b, i+1)
			if err != nil {
				return err
			}
			i = end
		default:
			if opened {
				values++
				opened = false
			}
		}
		if values > MaxConfigValues {
			return fmt.Errorf("%w: more than %d values", ErrTooLarge, MaxConfigValues)
		}
	}
	return nil
}

// scanString walks a JSON string from the byte after its opening quote and
// returns the offset of its closing quote (or the end of b), refusing a
// surrogate escape that is not a high half followed at once by a low half.
func scanString(b []byte, i int) (int, error) {
	for ; i < len(b); i++ {
		switch b[i] {
		case '"':
			return i, nil
		case '\\':
			if i+1 < len(b) && b[i+1] == 'u' {
				r, ok := hex4(b, i+2)
				if !ok {
					// Not an escape the decoder accepts; it says so.
					i++
					continue
				}
				switch {
				case r >= 0xDC00 && r <= 0xDFFF:
					return 0, fmt.Errorf("%w: lone surrogate escape \\u%04x", ErrUnparseable, r)
				case r >= 0xD800 && r <= 0xDBFF:
					low, ok := rune(0), false
					if i+7 < len(b) && b[i+6] == '\\' && b[i+7] == 'u' {
						low, ok = hex4(b, i+8)
					}
					if !ok || low < 0xDC00 || low > 0xDFFF {
						return 0, fmt.Errorf("%w: lone surrogate escape \\u%04x", ErrUnparseable, r)
					}
					i += 11
				default:
					i += 5
				}
				continue
			}
			i++
		}
	}
	return i, nil
}

// hex4 reads four hex digits at b[i:].
func hex4(b []byte, i int) (rune, bool) {
	if i+4 > len(b) {
		return 0, false
	}
	var r rune
	for _, c := range b[i : i+4] {
		r <<= 4
		switch {
		case c >= '0' && c <= '9':
			r |= rune(c - '0')
		case c >= 'a' && c <= 'f':
			r |= rune(c - 'a' + 10)
		case c >= 'A' && c <= 'F':
			r |= rune(c - 'A' + 10)
		default:
			return 0, false
		}
	}
	return r, true
}

// Reason phrases an [Object] error for a report: what Home Assistant cannot
// parse, what the tools do not decode, and what is not an object.
func Reason(err error) string {
	switch {
	case errors.Is(err, ErrUnparseable):
		return fmt.Sprintf("Home Assistant cannot parse this payload: %v", err)
	case errors.Is(err, ErrTooLarge):
		return fmt.Sprintf("config payload not checked, it is %v", err)
	default:
		return fmt.Sprintf("config payload is not a JSON object: %v", err)
	}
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
	// Checked before anything is decoded: the outer text for invalid
	// UTF-8 and lone surrogates (which unquoting would turn into U+FFFD),
	// then the object itself for those and for the decode budget.
	if trimmed[0] == '"' {
		if err := prescan(raw); err != nil {
			return nil, err
		}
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
	if len(raw) > MaxConfigPayload {
		return nil, fmt.Errorf("%w: %d bytes, more than %d", ErrTooLarge, len(raw), MaxConfigPayload)
	}
	if err := prescan(raw); err != nil {
		return nil, err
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
	if n := expandedSize(body); n > MaxConfigExpanded {
		return nil, fmt.Errorf("%w: its components repeat about %d bytes of it, more than %d",
			ErrTooLarge, n, MaxConfigExpanded)
	}
	return body, nil
}

// IsMigrationRequest reports whether a decoded config is Home Assistant's
// discovery migration request rather than an entity config: nothing but
// `migrate_discovery: true`, the key possibly abbreviated `migr_discvry`.
// Home Assistant takes `migr_discvry` when it is truthy, validates the rest
// against a schema of that one optional key, and on success clears the
// payload and migrates instead of configuring
// (components/mqtt/discovery.py:94-96, :125-139 at 2026.12.3). The schema
// compares the value with Python's `== True`, so the number 1 passes too. A
// payload with any other key fails that schema and is read as a config.
func IsMigrationRequest(body map[string]any) bool {
	v, ok := body["migrate_discovery"]
	n := len(body)
	if a, has := body["migr_discvry"]; has {
		n-- // popped whatever its value
		if truthy(a) {
			if !ok {
				n++
			}
			v, ok = a, true
		}
	}
	return ok && n == 1 && (v == true || v == float64(1))
}

// truthy is Python's truth value of a decoded JSON value.
func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case float64:
		return x != 0
	case string:
		return x != ""
	case []any:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	default:
		return true
	}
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
// one id and with two. A topic with an empty level where a form has an id is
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
		// 2026.12.3).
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
