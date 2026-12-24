// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.
// core citations: 2026.12.2 (Home Assistant; TestCoreCitationsArePinned)

// Package topic is the only place that turns a [model.Slot] into a string.
//
// Keeping it a package of its own, below discovery, is what mechanically
// enforces the rule the whole model rests on: the model addresses datapoints
// by coordinate and never formats a topic. A model that could format one would
// fix the topic schema for every consumer, and the consuming projects have
// different schemas for reasons that are theirs to keep.
//
// Two normalisers live here and they are deliberately different strengths.
// [Safe] only removes characters MQTT itself forbids in a topic segment, so a
// device name survives recognisably. [Slug] is aggressive, producing the
// [a-z0-9_-] Home Assistant accepts for an object id — including expanding
// German umlauts to ae/oe/ue/ss, so "Größe" becomes "groesse" rather than
// "gr_e". The expansion is this module's convention, the family's
// (openccu-loom's), not Home Assistant's: core's own slugify
// (homeassistant/util/__init__.py:39-44 at 2026.12.2) calls python-slugify
// 9.2.0 (package_constraints.txt:67), which folds the umlauts and writes
// "grosse".
//
// [SmartHome] is the one layout this package ships with a topic schema of its
// own: mqtt-smarthome 2.0's `<name>/<function>/<item...>`, which openccu-loom
// ADR 0083 adopts for all six consumers. It implements [SmartHomeLayout], the
// capability the discovery context and the publisher read to switch their
// vocabulary — `<name>/connected` as 0/1/2, a device's `online` status item —
// so a consumer that wraps it keeps that switch by forwarding three methods.
package topic

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"unicode"

	"sukramj.dev/go-hamqtt/model"
)

// MaxTopicLen is the longest topic name MQTT can carry, in bytes: the name
// is a length-prefixed string with a two-byte length (MQTT 3.1.1 §1.5.3,
// 5.0 §1.5.4). [Join] and [SmartHome] render "" rather than a longer topic,
// which a client refuses at publish.
const MaxTopicLen = 65535

// Layout renders the topics a consumer publishes. It is an interface because
// the topic schema is the consumer's, not the model's; [Default] is a usable
// implementation for a consumer that has no opinion yet.
//
// "" from any method means "no topic, do not publish": a slot that addresses
// nothing, or a topic past [MaxTopicLen].
//
// A layout is not required to be injective, and the two this package ships
// are not: distinct slots can render the same topic. [Safe] folds the
// characters it replaces (`a/b` = `a_b`), empty segments are dropped (a
// slot with an empty channel and one whose channel is spelled like a
// bucket meet), scope and address are levels of the same tree (scope `[a]`
// with address `b` = address `a` with channel `b`), and each layout has
// reserved leaves a path segment can spell — see [Default] and
// [SmartHome]. A consumer whose coordinates can meet this way must keep
// them apart before rendering; nothing in this package reports a
// collision.
type Layout interface {
	// State is where a datapoint's value is published.
	State(s model.Slot) string
	// Command is where a writable datapoint listens.
	Command(s model.Slot) string
	// Availability is a device's own reachability topic.
	//
	// It takes a [model.Slot] rather than a [model.Identity] because an
	// identity carries no scope, and a consumer whose devices sit inside
	// containers — a controller, a wire interface, a site — needs those
	// segments to render the topic at all. A measured consumer's device
	// availability lives at <root>/<central>/<interface>/<address>/…, which
	// no Layout could produce from an identity: [model.Identity] has no
	// Scope field, and `model` cannot import `topic` to acquire one without
	// breaking the rule the layout enforces.
	//
	// The slot's Address and Scope are what matter here; Bucket and Path are
	// not part of a device-level topic and a Layout should ignore them.
	Availability(s model.Slot) string
	// Bridge is the daemon's own status topic, carrying its LWT.
	Bridge() string
}

// Default renders
//
//	<root>[/<scope...>]/<uid>[/<channel>]/<bucket>/<path...>      state
//	<root>[/<scope...>]/<uid>[/<channel>]/<bucket>/<path...>/set  command
//	<root>[/<scope...>]/<uid>/availability                device
//	<root>/bridge/status                                 daemon LWT
//
// Every segment goes through [Safe], so a device identifier containing a
// slash or a wildcard cannot inject a topic level. A slot without an
// address renders "" from State, Command and Availability, as from
// [Default.Pulse].
//
// Default is not injective (see [Layout]). Its reserved leaves are `set`
// (the command of path `[a]` is the state of path `[a, set]`),
// `availability` (a state with an unset bucket and path `[availability]`
// is the device's availability topic) and the pulse leaves `event`,
// `impulse` and `device_error` under an unset bucket.
type Default struct {
	// Root prefixes every topic. Conventionally the bridge name.
	Root string
}

var _ Layout = Default{}

// State implements [Layout].
func (d Default) State(s model.Slot) string {
	if s.Address == "" {
		return ""
	}
	return Join(d.slotParts(s)...)
}

// Command implements [Layout].
func (d Default) Command(s model.Slot) string {
	if s.Address == "" {
		return ""
	}
	return Join(append(d.slotParts(s), "set")...)
}

// Availability implements [Layout].
func (d Default) Availability(s model.Slot) string {
	if s.Address == "" {
		return ""
	}
	parts := make([]string, 0, len(s.Scope)+3)
	parts = append(parts, d.Root)
	parts = append(parts, s.Scope...)
	parts = append(parts, s.Address, "availability")
	return Join(parts...)
}

// Bridge implements [Layout].
func (d Default) Bridge() string { return Join(d.Root, "bridge", "status") }

func (d Default) slotParts(s model.Slot) []string {
	parts := make([]string, 0, len(s.Path)+len(s.Scope)+4)
	parts = append(parts, d.Root)
	parts = append(parts, s.Scope...)
	parts = append(parts, s.Address)
	if s.Channel != "" {
		parts = append(parts, s.Channel)
	}
	parts = append(parts, s.Bucket.String())
	parts = append(parts, s.Path...)
	return parts
}

// Join builds a topic from segments, sanitising each with [Safe] and dropping
// empty ones.
//
// Dropping empties rather than emitting "//" is what makes an optional segment
// — a device-level slot with no channel — expressible without every caller
// branching on it.
//
// A `$` that would open the topic becomes `_`: a topic whose first level
// starts with `$` is the broker's own namespace (`$SYS/…`, MQTT 3.1.1
// §4.7.2, 5.0 §4.7.2), which a `#` subscriber never receives. The rule is
// here and not in [Safe] because only the first level is affected — `$`
// anywhere else is an ordinary character, and Safe does not know which
// level it is sanitising. It applies to the first non-empty segment, which
// is the topic's first level whenever the result is a whole topic, as every
// layout in this package uses it. A caller that appends Join's result below
// a level of its own gets the same rule on that suffix's first segment.
//
// A result longer than [MaxTopicLen] is returned as "", no topic: [Safe]
// can triple a segment's length (an invalid byte becomes U+FFFD), and a
// longer name is refused by the client at every publish.
func Join(parts ...string) string {
	out := joinLevels(parts)
	if len(out) > MaxTopicLen {
		return ""
	}
	if strings.HasPrefix(out, "$") {
		out = "_" + out[1:]
	}
	return out
}

// joinLevels is [Join] without the first-level rule, for a path that is
// placed below levels of its own (the item path of [SmartHome]).
func joinLevels(parts []string) string {
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = Safe(p); p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, "/")
}

// Safe replaces with `_` what would change a topic segment's shape or make
// the topic one a broker refuses: the level separator and the two wildcards,
// the ASCII space, every control character (C0, DEL and C1, U+0000 included),
// the Unicode non-characters (U+FDD0–U+FDEF and U+xxFFFE/U+xxFFFF in every
// plane) and the line and paragraph separators U+2028/U+2029. Ill-formed
// UTF-8 becomes U+FFFD.
//
// The controls and non-characters are what mosquitto's UTF-8 check refuses
// in a topic (`mosquitto_pub` answers "Malformed UTF-8"), so a segment
// carrying one would make every publish on that topic fail; mapping them
// changes only topics that could not be used before.
//
// It is otherwise deliberately weak. A topic segment may contain almost
// anything, and mangling a device name beyond recognition helps nobody — the
// only job here is that a value cannot change the topic's shape or validity.
//
// Safe is lossy: `a/b`, `a+b` and `a b` all become `a_b`, the same as a
// segment that was `a_b` to begin with. Two inputs that differ only in the
// replaced characters share a topic; a caller that needs distinct topics for
// such inputs must keep them distinct before calling it.
func Safe(s string) string {
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if unsafeRune(r) {
			b.WriteByte('_')
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// unsafeRune reports whether r is replaced by [Safe].
func unsafeRune(r rune) bool {
	switch {
	case r == '/', r == '+', r == '#', r == ' ':
		return true
	case unicode.IsControl(r): // U+0000–U+001F, U+007F–U+009F: tab, CR and LF too
		return true
	case r >= 0xFDD0 && r <= 0xFDEF, r&0xFFFE == 0xFFFE:
		return true
	case r == 0x2028, r == 0x2029:
		return true
	}
	return false
}

// transliterations are the multi-character expansions of this module's
// convention (the family's; Home Assistant's own slugify folds "Größe" to
// "grosse" instead, see the package doc). They must run before the general
// fold, or "ü" would become "_" and "Größe" would slug to "gr_e" — which is
// exactly the defect one of the consuming bridges shipped by omitting this
// step.
var transliterations = strings.NewReplacer(
	"ä", "ae", "ö", "oe", "ü", "ue",
	"Ä", "ae", "Ö", "oe", "Ü", "ue",
	"ß", "ss",
	"å", "a", "æ", "ae", "ø", "oe",
	"é", "e", "è", "e", "ê", "e", "ë", "e",
	"á", "a", "à", "a", "â", "a",
	"í", "i", "ì", "i", "î", "i",
	"ó", "o", "ò", "o", "ô", "o",
	"ú", "u", "ù", "u", "û", "u",
	"ñ", "n", "ç", "c",
)

// Slug produces the [a-z0-9_-] form Home Assistant accepts for a node id or an
// object id: transliterated, lowercased, runs of separators collapsed, ends
// trimmed. The hyphen is preserved — see the case below.
//
// An input that reduces to nothing yields "x" rather than an empty string,
// because an empty segment would produce a malformed discovery topic that
// Home Assistant silently ignores.
//
// Slug is lossy and not injective. Every run of characters outside
// [a-z0-9-] after transliteration folds into one `_`, so `a/b`, `a_b`,
// `a.b` and `a  b` all slug to `a_b`; case is folded (`A` = `a`); and every
// input without a Latin letter, digit or hyphen — `温度`, `Температура`,
// `!!` — becomes the same `x`. Node ids and unique ids derived from
// it (discovery's NodeID and UniqueID) therefore collide for two devices
// or entities whose inputs differ only in what Slug drops, and nothing
// downstream reports that across devices. A caller whose identifiers can
// differ only in such characters, or carry no Latin letter or digit at all,
// must make them distinct before calling it — [SlugID] does that for the
// placeholder case.
//
// Slug's output is frozen byte for byte (owner decision 69): it is a node
// id and part of a unique id in every consumer on the discovery defaults,
// and Home Assistant has no migration for either. TestSlugIsUnchanged pins
// it.
func Slug(s string) string {
	out, _ := slug(s)
	return out
}

// SlugID is [Slug] for an identity: it returns exactly what Slug returns,
// except for a non-empty input Slug keeps nothing of — no Latin letter,
// digit or hyphen after transliteration, such as `温度` or `!!` — where Slug
// answers its placeholder `x` for all of them alike. There SlugID answers
// `x_` and the first 8 hex digits of the SHA-256 of the input bytes, so two
// such names keep distinct ids and the same name always gets the same one.
//
// The empty input stays `x`. An input that slugs to `x` because it keeps an
// `x` (`x`, `X`, `x!!`) stays `x` too: only the placeholder is replaced.
// Adopting SlugID moves no id except those that collided on the
// placeholder; a caller that compared Slug's output with "x" to detect "no
// usable name" must compare against the empty input instead.
//
// The hash is over the raw bytes, and Go's standard library has no Unicode
// normalisation: the NFC and NFD spellings of one name (a precomposed `é`
// and `e` plus a combining accent) hash to different ids.
func SlugID(s string) string {
	out, placeholder := slug(s)
	if !placeholder || s == "" {
		return out
	}
	sum := sha256.Sum256([]byte(s))
	return "x_" + hex.EncodeToString(sum[:4])
}

// slug is [Slug], also reporting whether the result is the placeholder for
// an input it kept nothing of.
func slug(s string) (string, bool) {
	s = transliterations.Replace(strings.ToLower(s))

	var b strings.Builder
	b.Grow(len(s))
	lastSep := true // leading separators are trimmed by never writing them
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-':
			// The hyphen survives. Home Assistant's own topic matcher accepts
			// [a-zA-Z0-9_-] in a node id, and a consumer that composes a
			// sub-device id as "<parent>-<group>" needs the two separators to
			// stay distinguishable — folding it to "_" collides that id with a
			// sibling that legitimately contains an underscore.
			b.WriteRune(r)
			lastSep = false
		case r >= 'A' && r <= 'Z':
			b.WriteRune(r - 'A' + 'a')
			lastSep = false
		default:
			if !lastSep {
				b.WriteByte('_')
				lastSep = true
			}
		}
	}
	out := strings.TrimRight(b.String(), "_")
	if out == "" {
		return "x", true
	}
	return out, false
}
