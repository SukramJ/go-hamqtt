// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package main

import (
	"fmt"
	"sort"
	"strings"

	"sukramj.dev/go-hamqtt/internal/dump"
)

// This file holds the checks the runtime layer made possible.
//
// Before it, hadoctor could ask one question of a whole capture: does every
// topic an entity depends on carry something? That is the reading half. The
// runtime layer adds three planes that write — state, commands, availability —
// and each one makes a new class of defect visible in a retained snapshot:
//
//   - Availability is now published by something other than the bridge LWT,
//     so a retained marker can outlive the device it describes. The discovery
//     config that named it is gone; the marker is not, and a later config
//     that names its topic again starts out available.
//   - Commands are now subscribed from the document rather than hardcoded, so
//     a topic can be advertised as a command and published as state by the
//     same process.
//   - Discovery now has two forms and a mandatory migration order between
//     them, so both can be retained for the same entity at once — which Home
//     Assistant refuses with a log line and nothing else.
//
// All three are cross-payload. hacheck, which sees one config at a time, finds
// an echo within one config and nothing else of them, and none is visible to
// any single plane's unit tests.

// availabilityPayloads are the payload bodies that identify a retained
// message as an availability marker.
//
// Matching on the payload rather than on the topic name is what makes the
// orphan check work at all: the topic is the consumer's to shape — per
// channel, per site — so there is no string pattern to look for. The four
// tokens are the ones this module's discovery pipeline writes into
// `payload_available`/`payload_not_available`: the bare words for a bridge or
// device level, and the lower-cased booleans for a [model.LevelSelf]
// datapoint.
var availabilityPayloads = map[string]bool{
	"online": true, "offline": true, "true": true, "false": true,
}

// maxMarkerPayload bounds what the capture keeps a body for.
//
// The orphan check needs to compare a payload against four short tokens, and
// nothing else here reads a non-discovery payload at all. Keeping every body
// of a full `#` capture — which on a busy broker is the entire retained state
// of every integration on it — to answer a question about seven bytes is the
// kind of cost that makes an operator stop running the tool.
const maxMarkerPayload = 16

// commandTopicKeys are the discovery keys naming a topic Home Assistant
// publishes TO that the suffix rule does not find: the bare `command_topic`
// and two names of another form.
//
// The two names are the reason this is a table plus a suffix rule rather
// than a suffix rule alone: `cover.set_position_topic` and
// `vacuum.set_fan_speed_topic` are command topics with a different naming
// convention, and a check deriving them from the suffix alone would report a
// cover's position slider as a state topic.
var commandTopicKeys = map[string]bool{
	"command_topic":       true,
	"set_position_topic":  true,
	"set_fan_speed_topic": true,
}

// commandTopicsOf pulls the topics one config tells Home Assistant to publish
// to.
//
// Read off the body's keys rather than a fixed field list because the set
// grows with the catalog: a climate and a light can name ten command topics
// each, and a check that knew three of them would silently pass the others.
func commandTopicsOf(body map[string]any) []string {
	var out []string
	seen := map[string]bool{}
	for key, v := range body {
		if !commandTopicKeys[key] && !strings.HasSuffix(key, "_command_topic") {
			continue
		}
		s, ok := v.(string)
		if !ok || s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// readTopicsOf pulls the topics one config tells Home Assistant to read.
//
// Every `*_topic` key that is not a command topic, which is wider than
// `state_topic` on purpose: a climate names one topic per role, a cover names
// its position separately, a light names ten. An echo check that knew only
// `state_topic` would pass a cover whose position slider writes to the topic
// it reads position from — the exact shape of the measured defect, one
// platform over.
func readTopicsOf(body map[string]any) []string {
	var out []string
	seen := map[string]bool{}
	for key, v := range body {
		if !strings.HasSuffix(key, "_topic") || commandTopicKeys[key] ||
			strings.HasSuffix(key, "_command_topic") {
			continue
		}
		s, ok := v.(string)
		if !ok || s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// diagnoseRuntime adds the three cross-payload checks to a report.
func diagnoseRuntime(c *capture) []diagnosis {
	out := make([]diagnosis, 0, 4)
	out = append(out, diagnoseFormConflicts(c)...)
	out = append(out, diagnoseCommandEchoes(c)...)
	out = append(out, diagnoseOrphanAvailability(c)...)
	return out
}

// diagnoseFormConflicts reports a unique id retained in both discovery forms
// at once.
//
// The defect openccu-loom ADR 0070 measured against a live
// Home Assistant 2026.9 instance. While a per-entity config is retained, a
// device document's component with the same platform and discovery id is
// refused: the document sits retained on the broker, the entity keeps its old
// config, and the entire signal is one WARNING in Home Assistant's log. The
// refusal is symmetric, so a rollback produces it the other way round.
// `migrate_discovery: true` was tried and did not lift it. Under different
// discovery ids the later entity is refused for its duplicate unique id
// instead, with an ERROR.
//
// Outside Home Assistant's log only a capture shows it. Neither payload is
// invalid — hacheck passes both — and the consumer's own logs say the publish
// succeeded, because it did. What went wrong is that two of them are
// retained.
func diagnoseFormConflicts(c *capture) []diagnosis {
	keys := make([]registryKey, 0, len(c.byUniqueID))
	for k := range c.byUniqueID {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].uniqueID != keys[j].uniqueID {
			return keys[i].uniqueID < keys[j].uniqueID
		}
		return keys[i].platform < keys[j].platform
	})

	var out []diagnosis
	for _, k := range keys {
		forms := c.byUniqueID[k]
		if forms.bundle.n == 0 || forms.entity.n == 0 {
			continue
		}
		out = append(out, diagnosis{
			entity: k.uniqueID,
			kind:   "form-conflict",
			text: fmt.Sprintf("unique_id is retained in both discovery forms at once "+
				"(per-entity: %s; device document: %s) — Home Assistant refuses the second one with a log line and "+
				"nothing else, so the entity silently keeps its old config; retract one "+
				"before publishing the other",
				forms.entity.names(), forms.bundle.names()),
		})
	}
	return out
}

// diagnoseCommandEchoes reports a command topic that something in the same
// capture publishes as state or availability.
//
// A broker has no notion of "my own message": it fans every publish out to
// every matching subscription, the publisher's own included unless it set No
// Local. So a consumer that advertises a command topic and publishes the same
// topic as state is commanding itself on every state change. In the measured
// case a program entity's state was mirrored onto its trigger topic, and
// every state publish ran the program — on every boot, on every rediscovery,
// for every program in the house including the deliberately deactivated ones.
// The only signal was the programs running.
//
// Reported blocking, unlike the orphan check, because it needs no
// ownership judgement: both topics are named by configs in the same capture,
// and no reading of them is correct.
func diagnoseCommandEchoes(c *capture) []diagnosis {
	reads := map[string]string{}
	walked := map[*availList]bool{}
	for _, e := range c.declared {
		for _, rt := range e.reads {
			if _, taken := reads[rt]; !taken {
				reads[rt] = e.label
			}
		}
		// A shared list is walked once, for the first entity it gates.
		if e.avail == nil || walked[e.avail] {
			continue
		}
		walked[e.avail] = true
		for _, at := range e.avail.topics {
			if _, taken := reads[at]; !taken {
				reads[at] = e.label
			}
		}
	}

	var out []diagnosis
	for _, e := range c.declared {
		for _, ct := range e.commands {
			victim, clash := reads[ct]
			if !clash {
				continue
			}
			out = append(out, diagnosis{
				entity: e.label,
				kind:   "command-echo",
				text: fmt.Sprintf("command topic %q is also read by %q — the broker delivers "+
					"the consumer's own publishes back to it, so every report on that topic "+
					"issues the command again", ct, dump.Clip(victim, maxLabel)),
			})
		}
	}
	return out
}

// diagnoseOrphanAvailability reports a retained availability marker that no
// live config references.
//
// This is the ghost, and it is the defect the runtime layer's own orphan sweep
// cannot reach. The sweep reads the broker and clears a retained config no
// running process claims — that is what makes it able to find a leftover at
// all. Availability topics sit in the consumer's own tree, whose shape is the
// consumer's secret, so nothing sweeps them: the publishing side clears only
// what it wrote itself, and after a restart it wrote nothing. Worse, the
// config body was the only thing that named the marker, and retracting the
// config destroys it.
//
// What survives is a retained `online` describing a device that no longer
// exists. Home Assistant reads only the availability topics its configs name,
// so it shows once a config names this one again: that entity is available at
// once, whether or not the device is there.
//
// Reported advisory rather than blocking, and the restriction is the reason.
// A capture cannot decide ownership: a shared broker carries zigbee2mqtt's
// `bridge/state` and ESPHome's status topics, which are correct and
// unreferenced by anything this operator publishes. So the check only
// considers a marker whose first topic segment is a segment some referenced
// availability topic already uses — "unreferenced marker inside a tree your
// own configs point into" — and still leaves the verdict to the operator.
func diagnoseOrphanAvailability(c *capture) []diagnosis {
	referenced := map[string]bool{}
	roots := map[string]bool{}
	for _, l := range c.lists {
		if l.gates == 0 {
			continue
		}
		for _, at := range l.topics {
			referenced[at] = true
			roots[firstSegment(at)] = true
		}
	}
	if len(roots) == 0 {
		return nil
	}

	topics := make([]string, 0, len(c.markers))
	for t := range c.markers {
		topics = append(topics, t)
	}
	sort.Strings(topics)

	var out []diagnosis
	for _, t := range topics {
		if referenced[t] || !roots[firstSegment(t)] {
			continue
		}
		out = append(out, diagnosis{
			entity: t,
			kind:   "orphan-availability",
			text: fmt.Sprintf("retains %q and no config references it — if this is a removed "+
				"device's marker, an entity whose config names this topic again is shown "+
				"available at once, whether or not the device is there",
				c.markers[t]),
		})
	}
	return out
}

// firstSegment is the topic's tree root, which is the coarsest ownership
// signal a capture offers.
func firstSegment(topic string) string {
	if before, _, ok := strings.Cut(topic, "/"); ok {
		return before
	}
	return topic
}
