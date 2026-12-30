// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

// Command hacheck validates retained Home Assistant discovery payloads
// against the platform schemas extracted from Home Assistant itself.
//
// It exists because of the one property that makes discovery defects so
// expensive: a key a platform does not declare has no effect in Home
// Assistant's MQTT integration (the platform schemas are
// `extra=REMOVE_EXTRA`; vacuum's keeps the key and nothing reads it) — no
// error on the wire, no line in any log, and an entity that works except for
// the one thing that key was for. Nobody notices until someone reads the
// payload and the schema side by side, which is what this does.
//
// Input is NDJSON on stdin, one record per line:
//
//	{"topic": "homeassistant/sensor/node/obj/config", "payload": {…}}
//	{"topic": "homeassistant/device/node/config",     "payload": {…}}
//
// `payload` may be the object itself or a string containing it, because both
// are what the sources produce: a broker dump gives strings, Home Assistant's
// own MQTT diagnostics give objects.
//
// Reading a dump rather than a broker is deliberate. Subscribing needs
// credentials, a network path and a transport dependency this module does not
// have and should not grow; a dump is something an operator can produce with
// mosquitto_sub, export from Home Assistant's diagnostics, or capture in a
// test. hadoctor reads the same dump, of every topic.
//
// Exit status is 1 when any payload carries a blocking finding — something
// Home Assistant would reject or silently strip, or a state class impossible
// for its device class, which it only logs — and 0 when the only
// findings are advisories, which are values Home Assistant accepts and then
// rewrites, or wires to do the wrong thing. The two runtime-layer wiring
// checks are in runtime.go; the cross-payload half of the runtime layer
// cannot be seen from one record and is hadoctor's.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	hacatalog "sukramj.dev/go-ha-catalog"

	"sukramj.dev/go-hamqtt/discovery"
	"sukramj.dev/go-hamqtt/internal/dump"
)

// finding is one problem with one entity.
type finding struct {
	topic    string
	entity   string
	blocking bool
	text     string
}

func main() { os.Exit(cli(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) }

// cli is main with its process coupling passed in, so the exit codes and the
// output are testable. Exit 2 is reserved for a dump this tool could not
// read: an operator has to be able to tell "your input is broken" from "your
// payloads are", and a single non-zero code cannot say which.
func cli(args []string, in io.Reader, out, errOut io.Writer) int {
	fs := flag.NewFlagSet("hacheck", flag.ContinueOnError)
	fs.SetOutput(errOut)
	prefix := fs.String("prefix", discovery.DefaultPrefix, "discovery prefix to strip from topics")
	quiet := fs.Bool("quiet", false, "print only the summary")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		// The capture is read from stdin only. A file name here used to be
		// ignored, and with stdin from /dev/null the run passed green
		// having read nothing.
		fprintf(errOut, "hacheck: unexpected argument %q\nusage: hacheck [-prefix p] [-quiet] < capture.ndjson\n",
			fs.Arg(0))
		return 2
	}

	rep := &reporter{w: out, quiet: *quiet}
	scanned, err := scan(in, *prefix, rep.record)
	if err != nil {
		// The findings of the records before it are already printed; the
		// summary is not, so a broken capture cannot read as a clean run.
		fprintf(errOut, "hacheck: %v\n", err)
		return 2
	}
	return rep.finish(scanned)
}

// scan reads the capture and hands each config record's findings to emit as
// soon as the record is checked, so nothing accumulates across the capture.
// It returns how many config records it read.
func scan(in io.Reader, prefix string, emit func([]finding)) (int, error) {
	scanned := 0
	err := dump.Read(in, func(rec dump.Record) error {
		// Decide on the topic before touching the payload. An operator
		// dumping `homeassistant/#` catches the integration's own status
		// topic, whose payload is the bare word `online` — refusing to
		// parse that as a discovery config would turn a correct capture
		// into an error about a topic this tool has no opinion on.
		topic, ok := dump.ParseTopic(rec.Topic, prefix)
		if !ok {
			return nil
		}
		scanned++
		body, err := dump.Object(rec.Payload)
		if err != nil {
			// A config payload that is not a JSON object is the payload's
			// problem, not the capture's: it is reported for its topic and
			// the run goes on, so one such record cannot hide every config
			// after it. A line that is not a record at all is still an
			// error (dump.Read).
			emit([]finding{{
				topic: rec.Topic, entity: topic.Label(), blocking: true,
				text: dump.Reason(err),
			}})
			return nil
		}
		if body == nil {
			// An empty retained payload is a retraction, not a config. It
			// counts as read — a capture full of them is a fleet being torn
			// down, which the summary should not hide.
			return nil
		}
		if !topic.CoreReads() {
			// Home Assistant ignores a config on this topic, so the entity
			// does not exist and judging its body would only distract.
			emit([]finding{{
				topic: rec.Topic, entity: topic.Label(), blocking: true,
				text: "Home Assistant ignores this topic: its platform is not a discovery " +
					"component or an id is outside [a-zA-Z0-9_-]",
			}})
			return nil
		}
		if dump.IsMigrationRequest(body) {
			// Not an entity config, so there is nothing to validate; said
			// rather than skipped so a request left retained is visible.
			emit([]finding{{
				topic: rec.Topic, entity: topic.Label(),
				text: "retained discovery migration request (migrate_discovery), not an entity config",
			}})
			return nil
		}
		// Abbreviated keys and the `~` topic base are legal on the wire and
		// expanded before Home Assistant reads a key; check expands them in
		// the order core does for the topic's form.
		emit(check(rec.Topic, topic, body, prefix))
		return nil
	})
	return scanned, err
}

// check validates one retained config, in whichever of the two discovery
// forms its topic said it is. raw is the body as decoded off the wire; the
// document form reads it raw (core runs the migration check and the document
// schema before it builds a component), the per-entity form expanded.
func check(topic string, t dump.Topic, raw map[string]any, prefix string) []finding {
	if t.Form == dump.FormBundle {
		return checkBundle(topic, t.Node, raw, prefix)
	}
	body := discovery.ExpandBody(raw, false)
	platform := hacatalog.Platform(t.Platform)
	out := collect(topic, t.Label(), discovery.ValidateBody(platform, body))
	out = append(out, inspected(topic, t.Label(),
		discovery.InspectBody(platform, body, discovery.InspectOptions{}))...)
	return append(out, checkRuntime(topic, t.Label(), body, prefix)...)
}

// checkBundle validates a device document as Home Assistant processes it:
// first the document itself ([discovery.InspectDocument]: keys, device,
// origin, child devices, shared options — any failure drops every entity),
// then each component as core builds it from the document, the document's
// shared options merged and the topic base applied
// ([discovery.DocumentComponents]).
func checkBundle(topic, node string, raw map[string]any, prefix string) []finding {
	fs := discovery.InspectDocument(raw, discovery.InspectOptions{})
	// The node id is the topic's and stands in every label below.
	node = dump.Clip(node, maxLabel)
	var out []finding
	for _, f := range fs {
		if f.Scope != discovery.ScopeDocument || f.Severity != discovery.SeverityError {
			continue
		}
		entity := node
		if f.Component != "" {
			entity = node + "/" + f.Component
		}
		out = append(out, finding{
			topic: topic, entity: entity, blocking: true,
			text: f.Message,
		})
	}
	if len(out) > 0 {
		return out
	}

	// The document's own frame may carry an availability list that applies to
	// every component without its own, so it is checked once here rather than
	// missed entirely — a wrongly-treed topic there affects the whole device.
	out = checkAvailabilityTree(topic, node, discovery.ExpandBody(raw, true), prefix)
	for _, c := range discovery.DocumentComponents(raw) {
		label := node + "/" + c.ID
		if c.Child != "" {
			label = node + "/" + c.Child + "/" + c.ID
		}
		if len(c.Body) == 1 {
			// Platform and nothing else is a deletion, not a broken entity.
			continue
		}
		platform, _ := c.Body["platform"].(string)
		// A shared option the platform does not know is stripped by core
		// without a word; it is the document's choice, not the component's.
		ignore := make(map[string]bool, len(c.Inherited))
		for _, k := range c.Inherited {
			ignore[k] = true
		}
		out = append(out, collect(topic, label,
			discovery.ValidateBodyIgnoring(hacatalog.Platform(platform), c.Body, ignore))...)
		out = append(out, inspected(topic, label, fs.ForComponent(c.ID))...)
		out = append(out, checkRuntime(topic, label, c.Body, prefix)...)
	}
	return out
}

// inspectedKinds are the [discovery.Inspect] errors the frozen
// [discovery.ValidateBody] does not report: the rules added after it was
// frozen, each read off Home Assistant core. Unknown and required
// keys, the device class, the platform and a missing unique id ValidateBody
// reports in its own words, so they are not printed twice. A unique id two
// components of one document share is not reported.
var inspectedKinds = map[discovery.FindingKind]bool{
	discovery.KindTopic:              true,
	discovery.KindKeyValue:           true,
	discovery.KindKeyGroup:           true,
	discovery.KindNumberBounds:       true,
	discovery.KindUnitDeviceClass:    true,
	discovery.KindUnitStateClass:     true,
	discovery.KindStateClass:         true,
	discovery.KindEntityCategory:     true,
	discovery.KindLastReset:          true,
	discovery.KindOptions:            true,
	discovery.KindNumericExpectation: true,
	discovery.KindAvailabilityTopic:  true,
	discovery.KindDocumentValue:      true,
}

// inspected turns the component errors of an Inspect run into blocking
// findings, those of [inspectedKinds] only.
func inspected(topic, entity string, fs discovery.Findings) []finding {
	var out []finding
	for _, f := range fs.Errors() {
		if f.Scope == discovery.ScopeComponent && inspectedKinds[f.Kind] {
			out = append(out, finding{topic: topic, entity: entity, blocking: true, text: f.Message})
		}
	}
	return out
}

// collect turns one validation result into findings, keeping the distinction
// the validator draws: an issue is something Home Assistant would reject or
// strip (or, for an impossible state class, log), a warning is something it
// accepts and rewrites.
func collect(topic, entity string, err error) []finding {
	if err == nil {
		return nil
	}
	var ve *discovery.ValidationError
	if !errors.As(err, &ve) {
		return []finding{{topic: topic, entity: entity, blocking: true, text: err.Error()}}
	}
	out := make([]finding, 0, len(ve.Issues)+len(ve.Warnings))
	for _, issue := range ve.Issues {
		out = append(out, finding{topic: topic, entity: entity, blocking: true, text: issue})
	}
	for _, warning := range ve.Warnings {
		out = append(out, finding{topic: topic, entity: entity, text: warning})
	}
	return out
}

// maxPerEntity bounds the findings printed for one entity of one record. A
// single config can carry thousands of findings of one kind (an unknown key
// each, an availability topic each); the first ones say what is wrong, and
// the summary still counts all of them.
const maxPerEntity = 50

// maxPerRecord bounds the findings printed for one record. The per-entity
// cap alone left the number of entities of one document unbounded, and a
// document can carry thousands of components; the summary still counts
// every finding.
const maxPerRecord = 200

// maxText bounds the bytes of one finding's text. A text quotes keys and
// values from the body, and one long value would otherwise be one line of
// that length.
const maxText = 512

// maxLabel bounds the bytes of an entity label printed per line; see
// [dump.Clip].
const maxLabel = 120

// reporter prints findings as they arrive and keeps only the counts, so the
// report costs the same memory for a capture of ten records as for one of a
// million.
type reporter struct {
	w                  io.Writer
	quiet              bool
	blocking, advisory int
}

// record prints one record's findings — at most [maxPerEntity] per entity
// and [maxPerRecord] in all, each followed by how many it left out — and
// counts all of them.
func (r *reporter) record(findings []finding) {
	// shown counts the findings of each entity that got a line; it holds
	// at most maxPerRecord entities, however many the record has.
	shown := map[string]int{}
	var order []string
	printed, hidden := 0, 0
	for _, f := range findings {
		if f.blocking {
			r.blocking++
		} else {
			r.advisory++
		}
		if r.quiet {
			continue
		}
		n, known := shown[f.entity]
		switch {
		case n >= maxPerEntity:
			// Counted in the entity's own "… and N more".
			shown[f.entity] = n + 1
			continue
		case printed >= maxPerRecord:
			hidden++
			continue
		}
		if !known {
			order = append(order, f.entity)
		}
		shown[f.entity] = n + 1
		printed++
		mark := "~"
		if f.blocking {
			mark = "-"
		}
		// Both come from the capture, which anyone who can publish to the
		// broker writes; see dump.Printable.
		fprintf(r.w, "%s %s: %s\n", mark, dump.Printable(dump.Clip(f.entity, maxLabel)),
			dump.Printable(dump.Clip(f.text, maxText)))
	}
	for _, e := range order {
		if n := shown[e]; n > maxPerEntity {
			fprintf(r.w, "  %s: … and %d more\n", dump.Printable(dump.Clip(e, maxLabel)), n-maxPerEntity)
		}
	}
	if hidden > 0 {
		fprintf(r.w, "  … and %d more finding(s) in this record\n", hidden)
	}
}

// finish prints the summary and returns the exit code.
func (r *reporter) finish(scanned int) int {
	if !r.quiet && r.blocking+r.advisory > 0 {
		fprintf(r.w, "\n")
	}
	// Both numbers, always. "0 blocking" alone cannot be told apart from a
	// run that read nothing, which is the failure an operator is most likely
	// to have and least likely to notice.
	fprintf(r.w, "%d payload(s) checked, %d blocking, %d advisory\n",
		scanned, r.blocking, r.advisory)
	if r.blocking > 0 {
		return 1
	}
	return 0
}

// fprintf swallows the write error on purpose. The destination is the
// caller's stdout; a report that cannot be written is a broken pipe, and
// there is nowhere left to report that to.
func fprintf(w io.Writer, format string, a ...any) {
	_, _ = fmt.Fprintf(w, format, a...)
}
