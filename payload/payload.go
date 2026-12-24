// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

// Package payload partitions a struct into the three payload kinds a device
// publishes: identity that never changes, capabilities that change rarely, and
// state that changes constantly.
//
// The partition is declared once, on the struct, instead of in three
// hand-written DTOs that drift apart:
//
//	type Device struct {
//		Address      string   `payload:"info,alt=serial_number"`
//		Manufacturer string   `payload:"info"`
//		Modes        []string `payload:"config,alt=operation_modes"`
//		Temperature  float64  `payload:"state"`
//	}
//
//	payload.For(dev, payload.Info) // {"address": …, "manufacturer": …}
//
// The `alt=` spelling is opt-in through [Options.UseAltNames], because one
// struct serves two audiences — see that field.
//
// The package knows nothing about MQTT or Home Assistant. It is reflection over
// struct tags and nothing else, which is why it sits at the bottom of the
// dependency graph and why a consumer can use it for its own topics without
// adopting anything else in this module.
package payload

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"
)

// Kind is one of the three payload partitions.
type Kind uint8

const (
	// Info is identity: what the thing is. Stable for the device's lifetime.
	Info Kind = iota + 1
	// Config is capability: what it can do — ranges, modes, units. Changes
	// only when the device itself is reconfigured.
	Config
	// State is the live value. Changes constantly.
	State
)

// String returns the tag spelling of the kind.
func (k Kind) String() string {
	switch k {
	case Info:
		return "info"
	case Config:
		return "config"
	case State:
		return "state"
	default:
		return "unknown"
	}
}

// valid reports whether k is one of the three declared kinds. Any other
// value — the zero Kind included — stringifies as "unknown" and matches no
// field, even one tagged `payload:"unknown"`.
func (k Kind) valid() bool { return k >= Info && k <= State }

// Extra is the escape hatch for fields reflection cannot see: values behind a
// mutex, computed properties, anything not a plain struct field. Whatever it
// returns is merged over the tagged fields, so it can also override one.
//
// It receives the same [Options] the harvest runs under, and is expected to
// honour them — an implementation that ignores IncludeZero emits a key the
// rest of the payload would have dropped. That is not hypothetical: a field
// moved behind a mutex to fix a data race becomes unreflectable in the same
// stroke, and contributing it here is how it comes back. Losing it is silent —
// the harvest simply returns one key fewer.
type Extra interface {
	ExtraPayload(k Kind, opts Options) map[string]any
}

// Naming is the policy that turns a Go field name into a payload key.
//
// It is a choice rather than a constant because two published surfaces
// disagree, and both are already on the wire: a key renamed is a break for
// whoever reads it. Pick one per surface and stay on it.
type Naming uint8

const (
	// NamingSnake gives sw_version and interface_id. The default, and what a
	// new consumer should use — it is what Home Assistant's own payloads look
	// like.
	NamingSnake Naming = iota
	// NamingLower gives swversion and interfaceid: the field name lower-cased
	// and nothing else. Exists for a consumer whose topics already publish
	// that shape and cannot rename them.
	NamingLower
)

// Options tune the harvest.
type Options struct {
	// IncludeZero keeps fields at their zero value. Off by default: a device
	// that reports 40 capabilities of which 3 are set should publish 3 keys,
	// not 37 nulls. Turn it on where the absence of a key is itself
	// meaningful — a consumer diffing two payloads, say.
	IncludeZero bool

	// Naming selects how an untagged field name becomes a payload key.
	// The zero value is [NamingSnake].
	Naming Naming

	// UseAltNames prefers a tag's `alt=` spelling over the field's
	// derived name.
	//
	// Opt-in rather than always-on, because one struct serves two audiences: a
	// device's own MQTT info topic wants the model's vocabulary ("address"),
	// while Home Assistant's device block wants its own ("serial_number").
	// A tag carries both and the caller picks — which is exactly why `alt=`
	// exists rather than the field simply being renamed.
	UseAltNames bool
}

// For harvests the fields of obj tagged with kind, keyed by their tag name.
//
// obj may be a struct or a pointer to one; a nil pointer — at the top or
// embedded at any depth — contributes nothing rather than panicking, because
// a partially built device is a normal intermediate state, not a programming
// error.
//
// Field names resolve as Go's promotion resolves them: the shallowest field
// of a name wins, whether or not it is tagged for k, and two fields of one
// name at the same depth are ambiguous and neither is harvested. A kind other
// than [Info], [Config] and [State] matches no field. A misspelt kind or a
// tag on an unexported field is skipped without a word; [Check] reports both.
func For(obj any, k Kind) map[string]any {
	return ForWith(obj, k, Options{})
}

// ForWith is [For] with explicit options.
func ForWith(obj any, k Kind, opts Options) map[string]any {
	out := map[string]any{}
	if obj == nil || !k.valid() {
		return out
	}

	v := reflect.ValueOf(obj)
	for v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return out
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return out
	}

	for _, f := range fieldsOf(v.Type(), k) {
		fv, err := v.FieldByIndexErr(f.index)
		if err != nil {
			// A nil embedded pointer on the path: the fields behind it are
			// absent, exactly as a nil pointer at the top is.
			continue
		}
		if !opts.IncludeZero && fv.IsZero() {
			continue
		}
		name := f.snake
		if opts.Naming == NamingLower {
			name = f.lower
		}
		if opts.UseAltNames && f.alt != "" {
			name = f.alt
		}
		out[name] = fv.Interface()
	}

	if extra, ok := obj.(Extra); ok {
		maps.Copy(out, extra.ExtraPayload(k, opts))
	}
	return out
}

// Merge folds src into dst, src winning. It exists so a caller can compose a
// payload from several sources without writing the loop each time; the
// precedence is fixed and one-directional on purpose.
func Merge(dst, src map[string]any) map[string]any {
	if dst == nil {
		dst = make(map[string]any, len(src))
	}
	maps.Copy(dst, src)
	return dst
}

// ---------------------------------------------------------------------------
// reflection cache
// ---------------------------------------------------------------------------

type field struct {
	index []int
	// snake and lower are both precomputed: the naming policy is chosen per
	// call, but the reflection walk is cached per type, so the cache cannot
	// depend on it.
	snake string
	lower string
	alt   string
}

// cache is keyed by (type, kind). Reflection over a struct's tags is pure and
// its result immutable, so it is computed once per type and reused; a bridge
// publishing at device speed would otherwise re-walk the same tags forever.
var cache sync.Map // map[cacheKey][]field

type cacheKey struct {
	typ  reflect.Type
	kind Kind
}

func fieldsOf(t reflect.Type, k Kind) []field {
	key := cacheKey{typ: t, kind: k}
	if cached, ok := cache.Load(key); ok {
		fields, _ := cached.([]field)
		return fields
	}
	fields := collect(t, k)
	cache.Store(key, fields)
	return fields
}

// candidate is one field a type exposes under its Go name, before the
// names are resolved: depth counts the embedding levels above it.
type candidate struct {
	field
	name    string
	depth   int
	matched bool
}

// collect lists the fields of t tagged with k, resolved by name as Go's
// promotion resolves selectors.
func collect(t reflect.Type, k Kind) []field {
	var cands []candidate
	walk(t, k.String(), nil, 0, map[reflect.Type]bool{t: true}, &cands)

	shallowest := map[string]int{}
	count := map[string]int{}
	for _, c := range cands {
		d, seen := shallowest[c.name]
		switch {
		case !seen || c.depth < d:
			shallowest[c.name] = c.depth
			count[c.name] = 1
		case c.depth == d:
			count[c.name]++
		}
	}
	var out []field
	for _, c := range cands {
		if c.matched && c.depth == shallowest[c.name] && count[c.name] == 1 {
			out = append(out, c.field)
		}
	}
	return out
}

// walk appends every field of t, recursing into untagged embedded structs.
// onPath holds the struct types on the current embedding path, so a type
// that embeds itself, directly or through another, is entered once and the
// walk ends.
func walk(t reflect.Type, want string, prefix []int, depth int, onPath map[reflect.Type]bool, out *[]candidate) {
	for i := range t.NumField() {
		sf := t.Field(i)
		index := append(append([]int(nil), prefix...), i)
		tag := sf.Tag.Get("payload")

		// An embedded struct with no tag of its own contributes its fields to
		// the outer payload, which is what embedding means everywhere else in
		// Go. An embedded struct that *is* tagged is treated as a value.
		if sf.Anonymous && tag == "" {
			et := sf.Type
			for et.Kind() == reflect.Pointer {
				et = et.Elem()
			}
			if et.Kind() == reflect.Struct {
				// The embedded field's own name takes part in the
				// resolution too: an outer field of the same name hides it.
				*out = append(*out, candidate{name: sf.Name, depth: depth})
				if !onPath[et] {
					onPath[et] = true
					walk(et, want, index, depth+1, onPath, out)
					delete(onPath, et)
				}
				continue
			}
		}

		c := candidate{name: sf.Name, depth: depth}
		if sf.IsExported() && tag != "" && tag != "-" {
			kinds, alt := parseTag(tag)
			if containsString(kinds, want) {
				c.matched = true
				c.field = field{
					index: index,
					snake: snake(sf.Name),
					lower: strings.ToLower(sf.Name),
					alt:   alt,
				}
			}
		}
		*out = append(*out, c)
	}
}

// Check reports the tag mistakes the harvest skips without a word: a kind
// other than `info`, `config` and `state` (a misspelling, or `unknown`), and
// a `payload` tag on an unexported field, which reflection cannot read. It
// walks obj's type the way [For] does, embedded structs included, and joins
// one error per mistake. obj may be a value or a pointer of the type; a
// non-struct has nothing to check.
//
// It is meant for a consumer's own test over the structs it harvests.
func Check(obj any) error {
	t := reflect.TypeOf(obj)
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == nil || t.Kind() != reflect.Struct {
		return nil
	}
	var errs []error
	check(t, map[reflect.Type]bool{t: true}, &errs)
	return errors.Join(errs...)
}

func check(t reflect.Type, onPath map[reflect.Type]bool, errs *[]error) {
	for i := range t.NumField() {
		sf := t.Field(i)
		tag := sf.Tag.Get("payload")
		if sf.Anonymous && tag == "" {
			et := sf.Type
			for et.Kind() == reflect.Pointer {
				et = et.Elem()
			}
			if et.Kind() == reflect.Struct && !onPath[et] {
				onPath[et] = true
				check(et, onPath, errs)
				delete(onPath, et)
			}
			continue
		}
		if tag == "" || tag == "-" {
			continue
		}
		if !sf.IsExported() {
			*errs = append(*errs, fmt.Errorf("payload: %s.%s: tag on an unexported field", t.Name(), sf.Name))
			continue
		}
		kinds, _ := parseTag(tag)
		for _, kind := range kinds {
			switch kind {
			case "info", "config", "state":
			default:
				*errs = append(*errs, fmt.Errorf("payload: %s.%s: unknown kind %q", t.Name(), sf.Name, kind))
			}
		}
	}
}

// parseTag splits `payload:"info,config,alt=serial_number"` into its kinds and
// its rename. Several kinds on one field are allowed and normal: a device's
// name belongs in both info and state payloads.
func parseTag(tag string) (kinds []string, alt string) {
	for part := range strings.SplitSeq(tag, ",") {
		part = strings.TrimSpace(part)
		switch {
		case part == "":
		case strings.HasPrefix(part, "alt="):
			alt = strings.TrimPrefix(part, "alt=")
		default:
			kinds = append(kinds, part)
		}
	}
	return kinds, alt
}

func containsString(haystack []string, needle string) bool {
	return slices.Contains(haystack, needle)
}

// snake converts a Go field name to the snake_case a payload key uses.
// Consecutive capitals are treated as one initialism, so SWVersion becomes
// sw_version rather than s_w_version.
func snake(name string) string {
	var b strings.Builder
	b.Grow(len(name) + 4)
	runes := []rune(name)
	for i, r := range runes {
		if isUpper(r) {
			prevLower := i > 0 && !isUpper(runes[i-1])
			nextLower := i+1 < len(runes) && !isUpper(runes[i+1])
			if i > 0 && (prevLower || nextLower) {
				b.WriteByte('_')
			}
			b.WriteRune(r - 'A' + 'a')
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func isUpper(r rune) bool { return r >= 'A' && r <= 'Z' }
