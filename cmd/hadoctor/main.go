// SPDX-License-Identifier: MIT
// Copyright (C) 2026 go-hamqtt authors.

// Command hadoctor inspects a whole MQTT capture and reports what a single
// payload cannot show.
//
// hacheck reads one discovery config at a time and asks whether it satisfies
// its platform's schema. That catches a key Home Assistant drops, and it is
// blind by construction to every defect that only exists between payloads:
// a topic an entity points at that nobody publishes, an availability list
// that no producer feeds, an entity that will therefore sit unavailable
// forever with nothing anywhere to say why. Those are the defects operators
// actually report, and they need the whole capture at once.
//
// Input is the same NDJSON as hacheck, but of EVERY topic rather than only
// the discovery ones:
//
//	mosquitto_sub -h broker -t '#' -v -W 5 | <to-ndjson> | hadoctor
//
// Feeding it only `homeassistant/#` is the one way to get a wrong answer
// from it — every state topic would look unpublished — so it refuses to
// report when the capture contains nothing but discovery topics.
//
// What it reports, in the order the report leads with:
//
//	form-conflict         one unique_id retained in BOTH discovery forms
//	malformed-config      a config payload that is not a JSON object
//	ignored-config        a config on a topic Home Assistant never reads
//	command-echo          a command topic something also publishes
//	dead-availability     an availability topic that carries nothing
//	dead-state            a state topic that carries nothing
//	no-availability       an entity that declares none at all
//	orphan-availability   a retained availability marker no config names
//
// Everything but the last sets exit 1. `orphan-availability` is the one
// verdict a capture cannot reach on its own — a shared broker legitimately
// carries other integrations' unreferenced markers — so it is reported and
// left to the operator. See runtime.go for what each of the first two costs
// when it ships.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"

	"sukramj.dev/go-hamqtt/discovery"
	"sukramj.dev/go-hamqtt/internal/dump"
)

func main() { os.Exit(cli(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) }

func cli(args []string, in io.Reader, out, errOut io.Writer) int {
	fs := flag.NewFlagSet("hadoctor", flag.ContinueOnError)
	fs.SetOutput(errOut)
	prefix := fs.String("prefix", "homeassistant", "discovery prefix")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		// The capture is read from stdin only; a file name here used to be
		// ignored.
		fprintf(errOut, "hadoctor: unexpected argument %q\nusage: hadoctor [-prefix p] < capture.ndjson\n",
			fs.Arg(0))
		return 2
	}

	snap, err := load(in, *prefix)
	if err != nil {
		fprintf(errOut, "hadoctor: %v\n", err)
		return 2
	}
	if snap.entities == 0 && len(snap.malformed) == 0 {
		fprintf(errOut, "hadoctor: the capture holds no discovery configs\n")
		return 2
	}
	if snap.nonDiscovery == 0 {
		// Refusing beats answering wrongly: with only `homeassistant/#` in
		// hand every state topic looks unpublished and every entity looks
		// broken, which is a report an operator would act on.
		fprintf(errOut, "hadoctor: the capture holds only discovery topics — "+
			"subscribe to '#', not '%s/#', or every entity will look broken\n", *prefix)
		return 2
	}
	return report(out, diagnose(snap))
}

// capture is a whole broker snapshot: which topics carry something, and what
// entities were declared.
type capture struct {
	// published names every topic the capture saw with a non-empty payload.
	published map[string]bool
	// entities is how many discovery configs were read.
	entities int
	// nonDiscovery counts topics outside the discovery prefix, which is what
	// tells a full capture from a discovery-only one.
	nonDiscovery int
	declared     []entity
	// malformed are the config topics whose payload is not a JSON object,
	// or that Home Assistant never reads, each already phrased as a finding. Reported rather than returned as
	// an error: one such record must not end the run and hide every config
	// after it.
	malformed []diagnosis

	// markers holds the retained topics outside the discovery tree whose
	// payload is an availability token, keyed by topic. It is what the
	// orphan check reads; see [maxMarkerPayload] for why only these bodies
	// are kept.
	markers map[string]string
	// byUniqueID records which discovery forms each unique id was retained
	// in, which is the only way to see the migration conflict Home
	// Assistant reports with a log line and nothing else.
	byUniqueID map[string]*formsSeen
}

// formsSeen is the config topics one unique id was found on, per discovery
// form. Both lists rather than two booleans because the report has to name
// the topics an operator must retract, and "you have a conflict somewhere"
// is not an actionable sentence.
type formsSeen struct {
	entity []string
	bundle []string
}

// entity is one declared thing and the topics it depends on.
type entity struct {
	label string
	// availability are the topics that gate it. Empty means it declared none.
	availability []string
	// state is the topic it reads its value from, empty for a write-only
	// platform.
	state string
	// commands are the topics Home Assistant publishes to for this entity.
	// Empty for a read-only entity, which is most of them.
	commands []string
	// reads are every topic this entity tells Home Assistant to read, not
	// just `state_topic`: a climate names one per role, a cover names its
	// position separately. The echo check needs all of them, because an
	// overlap with any one of them is the same self-inflicted write.
	reads []string
}

func load(in io.Reader, prefix string) (*capture, error) {
	c := &capture{
		published:  map[string]bool{},
		markers:    map[string]string{},
		byUniqueID: map[string]*formsSeen{},
	}
	err := dump.Read(in, func(rec dump.Record) error {
		if dump.IsEmpty(rec.Payload) {
			// A capture of live traffic can carry a value and then the
			// retraction; the retraction is what is left on the broker.
			delete(c.published, rec.Topic)
		} else {
			c.published[rec.Topic] = true
		}
		topic, ok := dump.ParseTopic(rec.Topic, prefix)
		if !ok {
			if !strings.HasPrefix(rec.Topic, strings.TrimSuffix(prefix, "/")+"/") {
				c.nonDiscovery++
				c.noteMarker(rec)
			}
			return nil
		}
		body, err := dump.Object(rec.Payload)
		if err != nil {
			c.malformed = append(c.malformed, diagnosis{
				topic.Label(), "malformed-config",
				fmt.Sprintf("config payload on %q is not a JSON object: %v", rec.Topic, err),
			})
			return nil
		}
		if body == nil {
			return nil
		}
		if !topic.CoreReads() {
			// No entity exists for it, so its topics gate nothing.
			c.malformed = append(c.malformed, diagnosis{
				topic.Label(), "ignored-config",
				fmt.Sprintf("Home Assistant ignores this topic (%q): its platform is not a "+
					"discovery component or an id is outside [a-zA-Z0-9_-]", rec.Topic),
			})
			return nil
		}
		// Abbreviated keys and the `~` topic base are expanded before Home
		// Assistant reads a topic; everything below reads keys literally.
		body = discovery.ExpandBody(body, topic.Form == dump.FormBundle)
		if topic.Form == dump.FormBundle {
			for _, bc := range bundleComponents(topic.Node, body) {
				comp, ok := bc.value.(map[string]any)
				if !ok || len(comp) <= 1 {
					// Not an object, or a platform-only tombstone.
					continue
				}
				c.entities++
				c.noteUniqueID(comp, rec.Topic, dump.FormBundle)
				c.declared = append(c.declared, read(bc.label, comp, body))
			}
			return nil
		}
		c.entities++
		c.noteUniqueID(body, rec.Topic, dump.FormEntity)
		c.declared = append(c.declared, read(topic.Label(), body, nil))
		return nil
	})
	if err != nil {
		return nil, err
	}
	return c, nil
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

// read pulls the topics one entity depends on out of its body.
//
// `frame` is the bundle's top level, where a document may put an
// availability list that applies to every component — a component inheriting
// one is not an entity without availability.
func read(label string, body, frame map[string]any) entity {
	e := entity{label: label}
	e.state, _ = body["state_topic"].(string)
	e.commands = commandTopicsOf(body)
	e.reads = readTopicsOf(body)
	e.availability = availabilityTopics(body)
	if len(e.availability) == 0 && frame != nil {
		e.availability = availabilityTopics(frame)
	}
	return e
}

func availabilityTopics(body map[string]any) []string {
	var out []string
	if t, ok := body["availability_topic"].(string); ok && t != "" {
		out = append(out, t)
	}
	list, _ := body["availability"].([]any)
	for _, item := range list {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if t, ok := entry["topic"].(string); ok && t != "" {
			out = append(out, t)
		}
	}
	return out
}

// diagnosis is one problem with one entity, in the operator's terms.
type diagnosis struct {
	entity string
	kind   string
	text   string
}

func diagnose(c *capture) []diagnosis {
	out := append([]diagnosis(nil), c.malformed...)
	for _, e := range c.declared {
		switch {
		case len(e.availability) == 0:
			// Not fatal, and that is exactly why it survives: everything
			// works until the bridge dies, and then Home Assistant keeps
			// showing the last value as if it were current.
			out = append(out, diagnosis{
				e.label, "no-availability",
				"declares no availability, so it never goes unavailable — if the bridge stops, " +
					"Home Assistant keeps showing its last value as current",
			})
		default:
			for _, topic := range e.availability {
				if !c.published[topic] {
					out = append(out, diagnosis{
						e.label, "dead-availability",
						fmt.Sprintf("availability topic %q carries nothing, so the entity is "+
							"unavailable forever and nothing says why", topic),
					})
				}
			}
		}
		if e.state != "" && !c.published[e.state] {
			out = append(out, diagnosis{
				e.label, "dead-state",
				fmt.Sprintf("state topic %q carries nothing", e.state),
			})
		}
	}
	out = append(out, diagnoseRuntime(c)...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].kind != out[j].kind {
			return rank(out[i].kind) < rank(out[j].kind)
		}
		return out[i].entity < out[j].entity
	})
	return out
}

// rank orders the kinds by how much they hurt. A dead availability topic
// means the entity is unusable right now; a missing one means it lies later.
func rank(kind string) int {
	switch kind {
	case "form-conflict":
		// First because it is the only kind where the payload an operator
		// is looking at is not the one Home Assistant is using.
		return 0
	case "malformed-config", "ignored-config":
		// Next: a config that is not an object, or one on a topic Home
		// Assistant never reads, declares no entity at all, so nothing else
		// in the report can describe it.
		return 1
	case "command-echo":
		// Then: the consumer is actively writing to a device it did not
		// mean to write to, which is the only kind that changes the world.
		return 2
	case "dead-availability":
		return 3
	case "dead-state":
		return 4
	case "orphan-availability":
		// Last, because it is the only kind whose verdict is the
		// operator's rather than the tool's.
		return 6
	default:
		// no-availability: the entity works until the bridge dies.
		return 5
	}
}

func report(w io.Writer, found []diagnosis) int {
	byKind := map[string]int{}
	for _, d := range found {
		byKind[d.kind]++
		// Labels and texts come from the capture, which anyone who can
		// publish to the broker writes; see dump.Printable.
		fprintf(w, "- [%s] %s: %s\n", d.kind, dump.Printable(d.entity), dump.Printable(d.text))
	}
	if len(found) > 0 {
		fprintf(w, "\n")
	}
	kinds := make([]string, 0, len(byKind))
	for k := range byKind {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)
	for _, k := range kinds {
		fprintf(w, "%-20s %d\n", k, byKind[k])
	}
	// orphan-availability is deliberately not here. It is the only kind
	// whose verdict needs an ownership judgement a capture cannot make —
	// a shared broker legitimately carries other integrations' unreferenced
	// markers — so it is reported and left to the operator rather than
	// failing a CI run somebody else's zigbee2mqtt would break.
	if byKind["dead-availability"] > 0 || byKind["dead-state"] > 0 ||
		byKind["form-conflict"] > 0 || byKind["command-echo"] > 0 ||
		byKind["malformed-config"] > 0 || byKind["ignored-config"] > 0 {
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

// noteMarker records a retained availability-shaped payload outside the
// discovery tree.
//
// Only the short ones: the orphan check compares against four tokens, and
// keeping every body of a full `#` capture to answer a question about seven
// bytes is what makes an operator stop running the tool. See
// [maxMarkerPayload].
func (c *capture) noteMarker(rec dump.Record) {
	body := strings.TrimSpace(string(rec.Payload))
	if len(body) > maxMarkerPayload {
		return
	}
	// A capture gives a payload either as a JSON string or as a bare token,
	// depending on which source produced it — the same split [dump.Object]
	// exists for — so both are unwrapped before the comparison.
	body = strings.Trim(body, `"`)
	if !availabilityPayloads[strings.ToLower(body)] {
		return
	}
	c.markers[rec.Topic] = body
}

// noteUniqueID records which discovery form a unique id was retained in.
func (c *capture) noteUniqueID(body map[string]any, topic string, form dump.Form) {
	id, _ := body["unique_id"].(string)
	if id == "" {
		return
	}
	seen := c.byUniqueID[id]
	if seen == nil {
		seen = &formsSeen{}
		c.byUniqueID[id] = seen
	}
	if form == dump.FormBundle {
		seen.bundle = append(seen.bundle, topic)
		return
	}
	seen.entity = append(seen.entity, topic)
}
