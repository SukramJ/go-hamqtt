// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.
// core citations: 2026.12.3 (Home Assistant; TestCoreCitationsArePinned)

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
// Feeding it only `homeassistant/#` would give a wrong answer — every state
// topic would look unpublished — so it refuses to report when the capture
// contains nothing but discovery topics.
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
//	migration-request     a retained discovery migration request
//
// `no-availability`, `orphan-availability` and `migration-request` are
// advisory; everything else sets exit 1. A missing availability declaration
// breaks nothing yet — the entity works until the bridge dies.
// `orphan-availability` is the one verdict a capture cannot reach on its
// own — a shared broker legitimately carries other integrations'
// unreferenced markers — so it is reported and left to the operator; a
// migration request is not a defect, only worth knowing about.
//
// The capture is replayed: a later payload on a topic replaces an earlier
// one and an empty payload clears it, as on the broker, so a capture of
// live traffic is judged by what is retained at its end. See
// runtime.go for what form-conflict and command-echo cost when they ship.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"sort"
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
	if snap.configRecords == 0 {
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
	// configRecords is how many records on a discovery config topic were
	// read, retractions included: what tells a capture that holds none
	// from one whose configs were all retracted.
	configRecords int
	// configs is the last config retained on each config topic; a later
	// record replaces it and a retraction removes it. Everything below
	// that is about entities is derived from it once the capture is read.
	configs map[string]*config
	// order is the config topics in the order first seen, so the report
	// does not depend on map order.
	order []string
	// nonDiscovery counts topics outside the discovery prefix, which is what
	// tells a full capture from a discovery-only one.
	nonDiscovery int
	declared     []entity
	// entities is how many entities the retained configs declare.
	entities int
	// lists are the distinct availability lists the entities point at. A
	// document's frame list is one entry however many components inherit
	// it, which is what keeps every pass over availability linear in the
	// capture rather than in entities times topics.
	lists []*availList
	// malformed are the config topics whose payload is not a JSON object,
	// that Home Assistant never reads, or that hold a migration request,
	// each already phrased as a finding. Reported rather than returned as
	// an error: one such record must not end the run and hide every config
	// after it.
	malformed []diagnosis

	// markers holds the retained topics outside the discovery tree whose
	// payload is an availability token, keyed by topic. It is what the
	// orphan check reads; see [maxMarkerPayload] for why only these bodies
	// are kept.
	markers map[string]string
	// byUniqueID records which discovery forms each entity — platform and
	// unique id, the key of Home Assistant's entity registry — was retained
	// in, which is the only way to see the migration conflict Home
	// Assistant reports with a log line and nothing else.
	byUniqueID map[registryKey]*formsSeen
	// seen is the config topics already in order, while reading.
	seen map[string]bool
}

// registryKey is how Home Assistant's entity registry names an entity of
// this integration: its platform and its unique id
// (components/mqtt/entity.py:1904-1907). The same unique id on two
// platforms is two entities.
type registryKey struct {
	platform, uniqueID string
}

// config is what one retained config declares: a problem in place of an
// entity, or the entities of a per-entity config or a device document.
type config struct {
	problem *diagnosis
	form    dump.Form
	// frame is a document's own availability list, which a component
	// without one inherits.
	frame []string
	decls []declaration
}

// declaration is one entity of a config, as read off its expanded body.
type declaration struct {
	label    string
	platform string
	uniqueID string
	state    string
	commands []string
	reads    []string
	avail    []string
}

// formsSeen is the config topics one unique id was found on, per discovery
// form. Topics rather than two booleans because the report has to name the
// topics an operator must retract, and "you have a conflict somewhere" is
// not an actionable sentence — but only the first [maxLabels] of each, with
// how many there are, so the text does not grow with the capture.
type formsSeen struct {
	entity, bundle topicList
}

// topicList is the first [maxLabels] distinct topics added and how many
// were added. Topics arrive grouped (one config at a time), so a topic
// equal to the last one added is the same config again.
type topicList struct {
	first []string
	last  string
	n     int
}

func (l *topicList) add(topic string) {
	if l.n > 0 && l.last == topic {
		return
	}
	l.last = topic
	l.n++
	if len(l.first) < maxLabels {
		l.first = append(l.first, topic)
	}
}

// names lists the first topics, clipped, and how many it left out.
func (l *topicList) names() string {
	names := make([]string, len(l.first))
	for i, t := range l.first {
		names[i] = dump.Clip(t, maxLabel)
	}
	list := strings.Join(names, ", ")
	if l.n > len(l.first) {
		list += fmt.Sprintf(" and %d more", l.n-len(l.first))
	}
	return list
}

// entity is one declared thing and the topics it depends on.
type entity struct {
	label string
	// avail is the availability list that gates it, shared with every other
	// entity that inherits the same frame list. Nil means it declared none.
	avail *availList
	// state is the topic it reads its value from, empty for a write-only
	// platform.
	state string
	// commands are the topics Home Assistant publishes to for this entity.
	// Empty for a read-only entity.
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
		configs:    map[string]*config{},
		seen:       map[string]bool{},
		byUniqueID: map[registryKey]*formsSeen{},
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
		c.configRecords++
		body, err := dump.Object(rec.Payload)
		if err != nil {
			c.retain(rec.Topic, &config{problem: &diagnosis{
				topic.Label(), "malformed-config",
				fmt.Sprintf("%s (on %q)", dump.Reason(err), rec.Topic),
			}})
			return nil
		}
		if body == nil {
			// The retraction removes whatever the topic declared.
			delete(c.configs, rec.Topic)
			return nil
		}
		if !topic.CoreReads() {
			// No entity exists for it, so its topics gate nothing.
			c.retain(rec.Topic, &config{problem: &diagnosis{
				topic.Label(), "ignored-config",
				fmt.Sprintf("Home Assistant ignores this topic (%q): its platform is not a "+
					"discovery component or an id is outside [a-zA-Z0-9_-]", rec.Topic),
			}})
			return nil
		}
		if dump.IsMigrationRequest(body) {
			c.retain(rec.Topic, &config{problem: &diagnosis{
				topic.Label(), "migration-request",
				fmt.Sprintf("retained discovery migration request (migrate_discovery) on %q, "+
					"not an entity config", rec.Topic),
			}})
			return nil
		}
		// Abbreviated keys and the `~` topic base are expanded before Home
		// Assistant reads a topic; everything below reads keys literally.
		raw := body
		body = discovery.ExpandBody(body, topic.Form == dump.FormBundle)
		cfg := &config{form: topic.Form}
		if topic.Form == dump.FormBundle {
			// A document core refuses whole creates no entity, so none of
			// its components is judged.
			for _, f := range discovery.InspectDocument(raw, discovery.InspectOptions{}) {
				if f.Scope == discovery.ScopeDocument && f.Severity == discovery.SeverityError {
					c.retain(rec.Topic, &config{problem: &diagnosis{
						topic.Label(), "malformed-config",
						f.Message,
					}})
					return nil
				}
			}
			cfg.frame = availabilityTopics(body)
			// Each component as core builds it: the document's shared
			// options (state and command topics among them) merged where
			// the component sets none, then its topic base applied.
			// The node id is the topic's and stands in every label.
			node := dump.Clip(topic.Node, maxLabel)
			for _, dc := range discovery.DocumentComponents(raw) {
				if len(dc.Body) <= 1 {
					// A platform-only tombstone.
					continue
				}
				label := node + "/" + dc.ID
				if dc.Child != "" {
					label = node + "/" + dc.Child + "/" + dc.ID
				}
				platform, _ := dc.Body["platform"].(string)
				d := declare(label, platform, dc.Body)
				if slices.Contains(dc.Inherited, "availability") || slices.Contains(dc.Inherited, "availability_topic") {
					// The frame's list, built once per document (settle).
					d.avail = nil
				}
				cfg.decls = append(cfg.decls, d)
			}
		} else {
			cfg.decls = append(cfg.decls, declare(topic.Label(), topic.Platform, body))
		}
		c.retain(rec.Topic, cfg)
		return nil
	})
	if err != nil {
		return nil, err
	}
	c.settle()
	return c, nil
}

// retain makes cfg what the config topic holds, replacing what it held.
func (c *capture) retain(topic string, cfg *config) {
	if !c.seen[topic] {
		c.seen[topic] = true
		c.order = append(c.order, topic)
	}
	c.configs[topic] = cfg
}

// settle derives the entities, the availability lists, the unique ids and
// the problems from the configs retained at the end of the capture.
func (c *capture) settle() {
	for _, topic := range c.order {
		cfg, ok := c.configs[topic]
		if !ok {
			continue
		}
		if cfg.problem != nil {
			c.malformed = append(c.malformed, *cfg.problem)
			continue
		}
		// The frame's list is built once per document and shared by
		// every component that inherits it.
		var frameList *availList
		frameBuilt := false
		for i := range cfg.decls {
			d := &cfg.decls[i]
			c.entities++
			c.noteUniqueID(d, topic, cfg.form)
			e := entity{label: d.label, state: d.state, commands: d.commands, reads: d.reads}
			e.avail = c.newList(d.avail)
			if e.avail == nil && cfg.form == dump.FormBundle {
				if !frameBuilt {
					frameBuilt = true
					frameList = c.newList(cfg.frame)
				}
				e.avail = frameList
			}
			if e.avail != nil {
				e.avail.gates++
				if len(e.avail.labels) < maxLabels {
					e.avail.labels = append(e.avail.labels, d.label)
				}
			}
			c.declared = append(c.declared, e)
		}
	}
	c.configs, c.seen = nil, nil
}

// maxLabels bounds the entity labels a diagnosis about a shared topic
// names; the count says how many it gates.
const maxLabels = 3

// maxText bounds the bytes of one diagnosis's text. A text quotes topics
// from the capture, and one long topic would otherwise be one line of that
// length.
const maxText = 512

// maxLabel bounds the bytes of one entity label in the report; see
// [dump.Clip].
const maxLabel = 120

// maxReported bounds the diagnoses printed. Whatever fan-out a capture
// holds, the report stays readable and its cost bounded; the counts per
// kind and the exit code still cover every diagnosis.
const maxReported = 10000

// availList is one availability list and the entities it gates.
type availList struct {
	topics []string
	// gates is how many entities point at the list, labels the first
	// [maxLabels] of them.
	gates  int
	labels []string
}

// newList records a distinct availability list, or returns nil for none.
func (c *capture) newList(topics []string) *availList {
	if len(topics) == 0 {
		return nil
	}
	l := &availList{topics: topics}
	c.lists = append(c.lists, l)
	return l
}

// declare pulls the topics one entity depends on out of its body.
func declare(label, platform string, body map[string]any) declaration {
	d := declaration{label: label, platform: platform}
	d.uniqueID, _ = body["unique_id"].(string)
	d.state, _ = body["state_topic"].(string)
	d.commands = commandTopicsOf(body)
	d.reads = readTopicsOf(body)
	d.avail = availabilityTopics(body)
	return d
}

// availabilityTopics reads both shapes, each topic once.
func availabilityTopics(body map[string]any) []string {
	var out []string
	seen := map[string]bool{}
	add := func(t string) {
		if t != "" && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	if t, ok := body["availability_topic"].(string); ok {
		add(t)
	}
	list, _ := body["availability"].([]any)
	for _, item := range list {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if t, ok := entry["topic"].(string); ok {
			add(t)
		}
	}
	return out
}

// gate collects the entities behind one topic: how many, and the first
// [maxLabels] of their labels.
type gate struct {
	count  int
	labels []string
}

func (g *gate) add(count int, labels ...string) {
	g.count += count
	for _, l := range labels {
		if len(g.labels) == maxLabels {
			break
		}
		g.labels = append(g.labels, l)
	}
}

// names lists the first labels, clipped, with "…" when there are more.
func (g *gate) names() string {
	names := make([]string, len(g.labels))
	for i, l := range g.labels {
		names[i] = dump.Clip(l, maxLabel)
	}
	list := strings.Join(names, ", ")
	if g.count > len(g.labels) {
		list += ", …"
	}
	return list
}

// gatedText is the dead-availability text for one topic.
func gatedText(topic string, g *gate) string {
	if g.count == 1 {
		return fmt.Sprintf("availability topic %q carries nothing, so the entity is "+
			"unavailable forever and nothing says why", topic)
	}
	return fmt.Sprintf("availability topic %q carries nothing, so the %d entities it gates "+
		"(%s) are unavailable forever and nothing says why", topic, g.count, g.names())
}

// gatesByTopic groups gates per topic, in first-seen order.
type gatesByTopic struct {
	byTopic map[string]*gate
	order   []string
}

func (g *gatesByTopic) at(topic string) *gate {
	if g.byTopic == nil {
		g.byTopic = map[string]*gate{}
	}
	x := g.byTopic[topic]
	if x == nil {
		x = &gate{}
		g.byTopic[topic] = x
		g.order = append(g.order, topic)
	}
	return x
}

// diagnosis is one problem with one entity, in the operator's terms.
type diagnosis struct {
	entity string
	kind   string
	text   string
}

func diagnose(c *capture) []diagnosis {
	out := append([]diagnosis(nil), c.malformed...)
	var deadState gatesByTopic
	for _, e := range c.declared {
		if e.avail == nil {
			// Not fatal, and that is exactly why it survives: everything
			// works until the bridge dies, and then Home Assistant keeps
			// showing the last value as if it were current.
			out = append(out, diagnosis{
				e.label, "no-availability",
				"declares no availability, so it never goes unavailable — if the bridge stops, " +
					"Home Assistant keeps showing its last value as current",
			})
		}
		if e.state != "" && !c.published[e.state] {
			deadState.at(e.state).add(1, e.label)
		}
	}
	// One diagnosis per distinct dead topic, walked over the distinct
	// lists: an entity per topic would grow with entities times topics for
	// a document whose components all inherit one frame list.
	var deadAvail gatesByTopic
	for _, l := range c.lists {
		if l.gates == 0 {
			continue
		}
		for _, t := range l.topics {
			if !c.published[t] {
				deadAvail.at(t).add(l.gates, l.labels...)
			}
		}
	}
	for _, t := range deadAvail.order {
		g := deadAvail.byTopic[t]
		out = append(out, diagnosis{
			g.labels[0], "dead-availability",
			gatedText(t, g),
		})
	}
	for _, t := range deadState.order {
		g := deadState.byTopic[t]
		text := fmt.Sprintf("state topic %q carries nothing", t)
		if g.count > 1 {
			text += fmt.Sprintf("; %d entities read it (%s)", g.count, g.names())
		}
		out = append(out, diagnosis{g.labels[0], "dead-state", text})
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
		// After the defects, because it is the only kind whose verdict is
		// the operator's rather than the tool's.
		return 6
	case "migration-request":
		// Last: not a defect, only worth knowing about.
		return 7
	default:
		// no-availability: the entity works until the bridge dies.
		return 5
	}
}

func report(w io.Writer, found []diagnosis) int {
	byKind := map[string]int{}
	for i, d := range found {
		byKind[d.kind]++
		if i >= maxReported {
			continue
		}
		// Labels and texts come from the capture, which anyone who can
		// publish to the broker writes; see dump.Printable.
		fprintf(w, "- [%s] %s: %s\n", d.kind, dump.Printable(dump.Clip(d.entity, maxLabel)),
			dump.Printable(dump.Clip(d.text, maxText)))
	}
	if len(found) > maxReported {
		fprintf(w, "… and %d more\n", len(found)-maxReported)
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
	for k := range byKind {
		if blockingKinds[k] {
			return 1
		}
	}
	return 0
}

// blockingKinds are the kinds that set exit 1; every other kind is
// advisory. The package doc and the README name the advisory set, and
// TestExitCodeDocsMatchBlockingKinds holds them to this map.
//
// orphan-availability is deliberately not here. It is the only kind whose
// verdict needs an ownership judgement a capture cannot make — a shared
// broker legitimately carries other integrations' unreferenced markers — so
// it is reported and left to the operator rather than failing a CI run
// somebody else's zigbee2mqtt would break. no-availability breaks nothing
// yet, and a migration request is not a defect.
var blockingKinds = map[string]bool{
	"form-conflict":     true,
	"malformed-config":  true,
	"ignored-config":    true,
	"command-echo":      true,
	"dead-availability": true,
	"dead-state":        true,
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
	// Whatever the topic held before, this payload replaces it.
	delete(c.markers, rec.Topic)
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

// noteUniqueID records which discovery form an entity was retained in.
func (c *capture) noteUniqueID(d *declaration, topic string, form dump.Form) {
	if d.uniqueID == "" {
		return
	}
	key := registryKey{platform: d.platform, uniqueID: d.uniqueID}
	seen := c.byUniqueID[key]
	if seen == nil {
		seen = &formsSeen{}
		c.byUniqueID[key] = seen
	}
	// Each topic once: a document whose components share one unique id
	// would otherwise list its own topic once per component.
	if form == dump.FormBundle {
		seen.bundle.add(topic)
		return
	}
	seen.entity.add(topic)
}
