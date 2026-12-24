// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.
// core citations: 2026.12.2 (Home Assistant; TestCoreCitationsArePinned)

package discovery_test

import (
	"encoding/json"
	"strings"
	"testing"

	hacatalog "sukramj.dev/go-ha-catalog"

	"sukramj.dev/go-hamqtt/discovery"
)

func decodeDoc(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatalf("bad fixture %s: %v", s, err)
	}
	return m
}

// refusedWhole reports a document-scope error: for a raw document read off
// the wire nothing can be withheld, so any of them drops every entity.
func refusedWhole(fs discovery.Findings) bool {
	for _, f := range fs {
		if f.Scope == discovery.ScopeDocument && f.Severity == discovery.SeverityError {
			return true
		}
	}
	return false
}

// controlDocument is a device document Home Assistant 2026.12.2 accepts,
// abbreviated as third-party publishers send it.
const controlDocument = `{"dev":{"ids":["d1"],"name":"Dev"},"o":{"name":"pub"},
 "cmps":{"t":{"p":"sensor","uniq_id":"d1_t","stat_t":"dev/t"}}}`

// Each of these documents is refused WHOLE by Home Assistant core 2026.12.2
// — DEVICE_DISCOVERY_SCHEMA and validate_device_discovery_components
// (components/mqtt/schemas.py:88-345), run with core's own code by the
// phase-2 verifier (HQ-P2-tool-50) — and InspectDocument must say so with
// a document-scope error. Before the fix the tools ran the per-component
// validator only and passed all of them.
func TestInspectDocumentRefusesWhatCoreRefusesWhole(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"no origin":            `{"dev":{"ids":["d1"]},"cmps":{"t":{"p":"sensor","uniq_id":"u","stat_t":"s"}}}`,
		"no device":            `{"o":{"name":"p"},"cmps":{"t":{"p":"sensor","uniq_id":"u","stat_t":"s"}}}`,
		"device unknown key":   `{"dev":{"ids":["d1"],"foo":1},"o":{"name":"p"},"cmps":{"t":{"p":"sensor","uniq_id":"u","stat_t":"s"}}}`,
		"document unknown key": `{"foo":1,"dev":{"ids":["d1"]},"o":{"name":"p"},"cmps":{"t":{"p":"sensor","uniq_id":"u","stat_t":"s"}}}`,
		"document tilde":       `{"~":"x","dev":{"ids":["d1"]},"o":{"name":"p"},"cmps":{"t":{"p":"sensor","uniq_id":"u","stat_t":"s"}}}`,
		"origin without name":  `{"dev":{"ids":["d1"]},"o":{"sw":"1"},"cmps":{"t":{"p":"sensor","uniq_id":"u","stat_t":"s"}}}`,
		"duplicate component id in a child": `{"dev":{"ids":["d1"]},"o":{"name":"p"},"cmps":{"t":{"p":"sensor","uniq_id":"u","stat_t":"s"}},
			"child_devices":[{"ids":["c1"],"cmps":{"t":{"p":"sensor","uniq_id":"v","stat_t":"s"}}}]}`,
		"child identifier is the device's": `{"dev":{"ids":["d1"]},"o":{"name":"p"},
			"child_devices":[{"ids":["d1"],"cmps":{"t":{"p":"sensor","uniq_id":"v","stat_t":"s"}}}]}`,
		"document qos 3":                  `{"qos":3,"dev":{"ids":["d1"]},"o":{"name":"p"},"cmps":{"t":{"p":"sensor","uniq_id":"u","stat_t":"s"}}}`,
		"configuration_url ftp":           `{"dev":{"ids":["d1"],"cu":"ftp://x/"},"o":{"name":"p"},"cmps":{"t":{"p":"sensor","uniq_id":"u","stat_t":"s"}}}`,
		"document command_topic wildcard": `{"cmd_t":"a/+/set","dev":{"ids":["d1"]},"o":{"name":"p"},"cmps":{"t":{"p":"switch","uniq_id":"u"}}}`,
		"child unknown key": `{"dev":{"ids":["d1"]},"o":{"name":"p"},
			"child_devices":[{"ids":["c1"],"foo":1,"cmps":{"t":{"p":"sensor","uniq_id":"v","stat_t":"s"}}}]}`,
		"no components and no children": `{"dev":{"ids":["d1"]},"o":{"name":"p"}}`,
		"entity without unique_id":      `{"dev":{"ids":["d1"]},"o":{"name":"p"},"cmps":{"t":{"p":"sensor","stat_t":"s"}}}`,
		"unsupported platform":          `{"dev":{"ids":["d1"]},"o":{"name":"p"},"cmps":{"t":{"p":"toaster","uniq_id":"u"}}}`,
		"tag on a child device": `{"dev":{"ids":["d1"]},"o":{"name":"p"},
			"child_devices":[{"ids":["c1"],"cmps":{"t":{"p":"tag","topic":"x"}}}]}`,
		"document availability_mode": `{"avty_mode":"some","dev":{"ids":["d1"]},"o":{"name":"p"},"cmps":{"t":{"p":"sensor","uniq_id":"u","stat_t":"s"}}}`,
	}
	for name, doc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			fs := discovery.InspectDocument(decodeDoc(t, doc), discovery.InspectOptions{})
			if !refusedWhole(fs) {
				t.Fatalf("no document error for a document core refuses whole; findings:\n%s", dumpFindings(fs))
			}
		})
	}

	if fs := discovery.InspectDocument(decodeDoc(t, controlDocument), discovery.InspectOptions{}); len(fs.Errors()) != 0 {
		t.Fatalf("the control document is refused:\n%s", dumpFindings(fs))
	}
}

// A migration request is handled before any schema
// (components/mqtt/discovery.py:125-139, :361-362 at 2026.12.2): it is not
// a broken document, and one with any other key fails the migration schema
// and is then refused as a document.
func TestInspectDocumentSkipsAMigrationRequest(t *testing.T) {
	t.Parallel()
	for _, doc := range []string{`{"migrate_discovery":true}`, `{"migr_discvry":true}`} {
		if fs := discovery.InspectDocument(decodeDoc(t, doc), discovery.InspectOptions{}); len(fs) != 0 {
			t.Errorf("%s: a migration request has findings:\n%s", doc, dumpFindings(fs))
		}
		if cs := discovery.DocumentComponents(decodeDoc(t, doc)); len(cs) != 0 {
			t.Errorf("%s: a migration request has components", doc)
		}
	}
	fs := discovery.InspectDocument(decodeDoc(t, `{"migrate_discovery":true,"dev":{"ids":["d"]}}`), discovery.InspectOptions{})
	if !refusedWhole(fs) {
		t.Errorf("a migration request with other keys is not refused:\n%s", dumpFindings(fs))
	}
}

// Core copies the document's shared options into every component that does
// not set them, then applies the component's `~`
// (components/mqtt/discovery.py:395-418, :683, :735 at 2026.12.2). A
// sensor that inherits its state_topic is not missing one, and a shared
// topic written relative to a component's base resolves against it
// (HQ-P2-tool-52).
func TestDocumentComponentsInheritSharedOptions(t *testing.T) {
	t.Parallel()
	doc := decodeDoc(t, `{"stat_t":"~/s","cmd_t":"dev/set","avty_t":"dev/a",
		"dev":{"ids":["d1"]},"o":{"name":"p"},
		"cmps":{"t":{"p":"sensor","uniq_id":"d1_t","~":"base"},"w":{"p":"switch","uniq_id":"d1_w","cmd_t":"own/set"}}}`)
	if fs := discovery.InspectDocument(doc, discovery.InspectOptions{}); len(fs.Errors()) != 0 {
		t.Fatalf("inherited options reported missing:\n%s", dumpFindings(fs))
	}
	got := map[string]map[string]any{}
	for _, c := range discovery.DocumentComponents(doc) {
		got[c.ID] = c.Body
	}
	if got["t"]["state_topic"] != "base/s" {
		t.Errorf("t.state_topic = %v, want base/s (shared option, then the component's ~)", got["t"]["state_topic"])
	}
	if got["w"]["command_topic"] != "own/set" {
		t.Errorf("w.command_topic = %v, want its own own/set", got["w"]["command_topic"])
	}
	if got["w"]["availability_topic"] != "dev/a" {
		t.Errorf("w.availability_topic = %v, want the shared dev/a", got["w"]["availability_topic"])
	}
	if dev, _ := got["t"]["device"].(map[string]any); dev == nil {
		t.Error("a component carries no device block; core adds the document's")
	}
	if _, has := doc["cmps"].(map[string]any)["t"].(map[string]any)["state_topic"]; has {
		t.Error("DocumentComponents modified its input")
	}
}

// Per-entity refusals core makes by value that Inspect did not model
// (HQ-P2-disc-57, -disc-62): topic validators (components/mqtt/util.py:253-338),
// qos, cv.string on a list, expire_after, text sizes (text.py:61-69), and
// in the per-entity form the device and origin blocks (schemas.py:171-221,
// discovery.py:378-392). Each must be an error on the entity; the self
// via_device a warning.
func TestInspectBodyAppliesCoreValueValidators(t *testing.T) {
	t.Parallel()
	type tc struct {
		platform hacatalog.Platform
		body     string
		kind     discovery.FindingKind
	}
	sensor := func(extra string) string { return `{"state_topic":"s/x","unique_id":"u"` + extra + `}` }
	cases := map[string]tc{
		"state_topic multi-level mid": {hacatalog.PlatformSensor, `{"state_topic":"s/#/x","unique_id":"u"}`, discovery.KindTopic},
		"state_topic plus inside":     {hacatalog.PlatformSensor, `{"state_topic":"s/a+/x","unique_id":"u"}`, discovery.KindTopic},
		"state_topic empty":           {hacatalog.PlatformSensor, `{"state_topic":"","unique_id":"u"}`, discovery.KindTopic},
		"state_topic NUL":             {hacatalog.PlatformSensor, `{"state_topic":"s/\u0000","unique_id":"u"}`, discovery.KindTopic},
		"command_topic wildcard":      {hacatalog.PlatformSwitch, `{"command_topic":"c/+","unique_id":"u"}`, discovery.KindTopic},
		"json attributes wildcard":    {hacatalog.PlatformSensor, sensor(`,"json_attributes_topic":"a#"`), discovery.KindTopic},
		"availability entry wildcard": {hacatalog.PlatformSensor, sensor(`,"availability":[{"topic":"a/#/b"}]`), discovery.KindTopic},
		"qos 7":                       {hacatalog.PlatformSensor, sensor(`,"qos":7`), discovery.KindKeyValue},
		"expire_after negative":       {hacatalog.PlatformSensor, sensor(`,"expire_after":-1`), discovery.KindKeyValue},
		"name a list":                 {hacatalog.PlatformSensor, sensor(`,"name":["a"]`), discovery.KindKeyValue},
		"unit a list":                 {hacatalog.PlatformSensor, sensor(`,"unit_of_measurement":["W"]`), discovery.KindKeyValue},
		"text max 300":                {hacatalog.PlatformText, `{"command_topic":"c","unique_id":"u","max":300}`, discovery.KindKeyValue},
		"text min over max":           {hacatalog.PlatformText, `{"command_topic":"c","unique_id":"u","min":10,"max":5}`, discovery.KindKeyValue},
		"origin without name":         {hacatalog.PlatformSensor, sensor(`,"origin":{"sw":"1"}`), discovery.KindDocumentValue},
		"device nested identifier":    {hacatalog.PlatformSensor, sensor(`,"device":{"identifiers":[["a"]]}`), discovery.KindDocumentValue},
		"device unknown key":          {hacatalog.PlatformSensor, sensor(`,"device":{"identifiers":["a"],"foo":1}`), discovery.KindDocumentValue},
		"device without identity":     {hacatalog.PlatformSensor, sensor(`,"device":{"name":"x"}`), discovery.KindDocumentValue},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			body := discovery.ExpandBody(decodeDoc(t, c.body), false)
			errs := discovery.InspectBody(c.platform, body, discovery.InspectOptions{}).Errors()
			for _, f := range errs {
				if f.Kind == c.kind {
					return
				}
			}
			t.Fatalf("want a %s error; got:\n%s", c.kind, dumpFindings(errs))
		})
	}

	ok := map[string]string{
		"topic a number":   `{"state_topic":5,"unique_id":"u"}`,
		"plus whole level": `{"state_topic":"s/+/x","unique_id":"u"}`,
		"hash at the end":  `{"state_topic":"s/#","unique_id":"u"}`,
		"qos as string":    `{"state_topic":"s","unique_id":"u","qos":"1"}`,
	}
	for name, body := range ok {
		if errs := discovery.InspectBody(hacatalog.PlatformSensor, decodeDoc(t, body), discovery.InspectOptions{}).Errors(); len(errs) != 0 {
			t.Errorf("%s: refused, core accepts it:\n%s", name, dumpFindings(errs))
		}
	}

	via := decodeDoc(t, sensor(`,"device":{"identifiers":"d1","via_device":"d1"}`))
	var warned bool
	for _, f := range discovery.InspectBody(hacatalog.PlatformSensor, via, discovery.InspectOptions{}) {
		warned = warned || f.Kind == discovery.KindViaDevice
	}
	if !warned {
		t.Error("a per-entity device naming itself as via_device is not reported")
	}
}

// ExpandBody copies only the maps it rewrites (HQ-P2-bound-55 part 3): a
// subtree core never expands is shared with the input, not deep-copied,
// and the input is still not modified.
func TestExpandBodySharesWhatItDoesNotRewrite(t *testing.T) {
	t.Parallel()
	big := map[string]any{"k": strings.Repeat("v", 16)}
	body := map[string]any{"stat_t": "~/s", "~": "b", "json_attr_tpl": big, "avty": []any{map[string]any{"t": "a"}}}
	out := discovery.ExpandBody(body, false)
	if got, _ := out["json_attributes_template"].(map[string]any); got == nil {
		t.Fatalf("not expanded: %v", out)
	} else {
		got["probe"] = 1
		if _, shared := big["probe"]; !shared {
			t.Error("an unexpanded subtree was copied")
		}
		delete(big, "probe")
	}
	if _, ok := body["stat_t"]; !ok || body["~"] != "b" {
		t.Errorf("ExpandBody modified its input: %v", body)
	}
	if e := body["avty"].([]any)[0].(map[string]any); e["t"] != "a" || len(e) != 1 {
		t.Errorf("ExpandBody modified an availability entry of its input: %v", e)
	}
}

// A numeric `~` is rendered as core's f-string renders it where a decoded
// JSON value can tell (HQ-P2-disc-61): Python prints 1e+20 and 1.5e-05,
// where Go's plain formatting gave every digit.
func TestNumericTopicBaseFollowsPython(t *testing.T) {
	t.Parallel()
	for base, want := range map[float64]string{1e20: "1e+20/s", 1.5e-05: "1.5e-05/s", 2.5: "2.5/s", 7: "7/s"} {
		out := discovery.ExpandBody(map[string]any{"~": base, "state_topic": "~/s"}, false)
		if out["state_topic"] != want {
			t.Errorf("~ %v: state_topic %v, want %s", base, out["state_topic"], want)
		}
	}
}

// Values core's coercions accept are not refused (pre-merge P2-L1, N1, N5):
// a connection with more than two elements (probatio.Length(2) is a
// minimum), qos "01" / "+1" (Coerce(int)), message_expiry_interval true
// (isinstance(True, int)), expire_after -0.5 (truncated to 0), both
// migration keys at once, and a shared option the platform does not know
// (stripped silently). And vacuum's state_topic is a publish topic
// (components/mqtt/vacuum.py:180 at 2026.12.2).
func TestCoreCoercionsAreNotRefused(t *testing.T) {
	t.Parallel()
	docs := map[string]string{
		"connection triple": `{"dev":{"cns":[["mac","aa:bb:cc:dd:ee:ff","x"]]},"o":{"name":"p"},` +
			`"cmps":{"t":{"p":"sensor","uniq_id":"u","stat_t":"s"}}}`,
		"qos 01":      `{"qos":"01","dev":{"ids":["d"]},"o":{"name":"p"},"cmps":{"t":{"p":"sensor","uniq_id":"u","stat_t":"s"}}}`,
		"qos +1":      `{"qos":"+1","dev":{"ids":["d"]},"o":{"name":"p"},"cmps":{"t":{"p":"sensor","uniq_id":"u","stat_t":"s"}}}`,
		"expiry true": `{"message_expiry_interval":true,"dev":{"ids":["d"]},"o":{"name":"p"},"cmps":{"t":{"p":"sensor","uniq_id":"u","stat_t":"s"}}}`,
	}
	for name, doc := range docs {
		if fs := discovery.InspectDocument(decodeDoc(t, doc), discovery.InspectOptions{}); len(fs.Errors()) != 0 {
			t.Errorf("%s: refused, core accepts it:\n%s", name, dumpFindings(fs))
		}
	}
	if fs := discovery.InspectDocument(decodeDoc(t, `{"migr_discvry":true,"migrate_discovery":true}`), discovery.InspectOptions{}); len(fs) != 0 {
		t.Errorf("both migration keys: findings:\n%s", dumpFindings(fs))
	}
	inherited := decodeDoc(t, `{"cmd_t":"dev/set","dev":{"ids":["d"]},"o":{"name":"p"},"cmps":{"t":{"p":"sensor","uniq_id":"u","stat_t":"s"}}}`)
	if fs := discovery.InspectDocument(inherited, discovery.InspectOptions{}); len(fs) != 0 {
		t.Errorf("an inherited shared option is blamed on the component:\n%s", dumpFindings(fs))
	}
	if errs := discovery.InspectBody(hacatalog.PlatformSensor,
		decodeDoc(t, `{"state_topic":"s","unique_id":"u","expire_after":-0.5}`), discovery.InspectOptions{}).Errors(); len(errs) != 0 {
		t.Errorf("expire_after -0.5 refused, core truncates it to 0:\n%s", dumpFindings(errs))
	}
	if errs := discovery.InspectBody(hacatalog.PlatformVacuum,
		decodeDoc(t, `{"state_topic":"s/+","command_topic":"c","unique_id":"u"}`), discovery.InspectOptions{}).Errors(); len(errs) == 0 {
		t.Error("vacuum state_topic with a wildcard passes; core validates it as a publish topic")
	}
}
