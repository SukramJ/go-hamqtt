// SPDX-License-Identifier: MIT
// Copyright (C) 2026 go-hamqtt authors.

// Command hacheck validates retained Home Assistant discovery payloads
// against the platform schemas extracted from Home Assistant itself.
//
// It exists because of the one property that makes discovery defects so
// expensive: Home Assistant's MQTT schemas are `extra=REMOVE_EXTRA`. A key a
// platform does not declare is dropped on arrival — no error on the wire, no
// line in any log, and an entity that works except for the one thing that
// key was for. Nobody notices until someone reads the payload and the schema
// side by side, which is what this does.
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
// test. The broker-facing tool is hadoctor's job, and it can pipe into this.
//
// Exit status is 1 when any payload carries a blocking finding — something
// Home Assistant would reject or silently strip — and 0 when the only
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
	"sort"
	"strconv"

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
		// expanded before Home Assistant reads a key; everything below reads
		// keys literally.
		body = discovery.ExpandBody(body, topic.Form == dump.FormBundle)
		emit(check(rec.Topic, topic, body, prefix))
		return nil
	})
	return scanned, err
}

// check validates one retained config, in whichever of the two discovery
// forms its topic said it is.
func check(topic string, t dump.Topic, body map[string]any, prefix string) []finding {
	if t.Form == dump.FormBundle {
		return checkBundle(topic, t.Node, body, prefix)
	}
	out := collect(topic, t.Label(), discovery.ValidateBody(hacatalog.Platform(t.Platform), body))
	return append(out, checkRuntime(topic, t.Label(), body, prefix)...)
}

func checkBundle(topic, node string, body map[string]any, prefix string) []finding {
	if _, ok := body["components"].(map[string]any); !ok {
		return []finding{{
			topic: topic, entity: node, blocking: true,
			text: `a device bundle needs a "components" object`,
		}}
	}

	// The document's own frame may carry an availability list that applies
	// to every component, so it is checked once here rather than missed
	// entirely — a wrongly-treed topic there affects the whole device.
	out := checkAvailabilityTree(topic, node, body, prefix)
	for _, c := range bundleComponents(node, body) {
		comp, ok := c.value.(map[string]any)
		if !ok {
			out = append(out, finding{
				topic: topic, entity: c.label, blocking: true,
				text: "component is not an object",
			})
			continue
		}
		platform, _ := comp["platform"].(string)
		if platform == "" {
			out = append(out, finding{
				topic: topic, entity: c.label, blocking: true,
				text: "component carries no platform",
			})
			continue
		}
		if len(comp) == 1 {
			// Platform and nothing else is a deletion, not a broken entity.
			continue
		}
		out = append(out, collect(topic, c.label,
			discovery.ValidateBody(hacatalog.Platform(platform), comp))...)
		out = append(out, checkRuntime(topic, c.label, comp, prefix)...)
	}
	return out
}

// bundleComponent is one entry of a device document's component lists.
type bundleComponent struct {
	label string
	value any
}

// bundleComponents lists a document's components: its own `components`,
// labelled `<node>/<key>`, then those of each `child_devices` entry,
// labelled `<node>/<child>/<key>` — Home Assistant creates both as entities
// of the document. A child is named by its first identifier, or by its
// index when it has none.
func bundleComponents(node string, body map[string]any) []bundleComponent {
	var out []bundleComponent
	add := func(prefix string, comps map[string]any) {
		keys := make([]string, 0, len(comps))
		for k := range comps {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			out = append(out, bundleComponent{label: prefix + "/" + k, value: comps[k]})
		}
	}
	comps, _ := body["components"].(map[string]any)
	add(node, comps)
	children, _ := body["child_devices"].([]any)
	for i, c := range children {
		child, ok := c.(map[string]any)
		if !ok {
			continue
		}
		comps, _ := child["components"].(map[string]any)
		add(node+"/"+childName(child, i), comps)
	}
	return out
}

// childName is a child device's first identifier, or its index.
func childName(child map[string]any, i int) string {
	if ids, ok := child["identifiers"].([]any); ok && len(ids) > 0 {
		if s, ok := ids[0].(string); ok && s != "" {
			return s
		}
	}
	if s, ok := child["identifiers"].(string); ok && s != "" {
		return s
	}
	return strconv.Itoa(i)
}

// collect turns one validation result into findings, keeping the distinction
// the validator draws: an issue is something Home Assistant would reject or
// strip, a warning is something it accepts and rewrites.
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
