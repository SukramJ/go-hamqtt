// SPDX-License-Identifier: MIT
// Copyright (C) 2026 go-hamqtt authors.

package discovery

import (
	"encoding/json"
	"testing"

	hacatalog "sukramj.dev/go-ha-catalog"
)

// r3iValueCases holds, per key of coreValueRules, values the rule must
// refuse and values it must accept (JSON literals, decoded as a discovery
// payload is). The refusals were reached by no test before HQ-P3-test-03:
// encodingProblem refusing every value and expiryProblem accepting a
// negative one both left the whole package green.
var r3iValueCases = map[string]struct{ refuse, accept []string }{
	"qos": {
		refuse: []string{`3`, `-1`, `"x"`, `"1__0"`, `[1]`, `null`},
		accept: []string{`0`, `2`, `1.5`, `true`, `"1"`, `" 2 "`, `"0_1"`},
	},
	"encoding": {
		refuse: []string{`null`, `["utf-8"]`, `{"a":1}`},
		accept: []string{`"utf-8"`, `""`},
	},
	"message_expiry_interval": {
		refuse: []string{`-1`, `1.5`, `"5"`, `[1]`, `null`},
		accept: []string{`0`, `5`, `true`, `{"seconds":5}`},
	},
	"expire_after": {
		refuse: []string{`-1`, `-1.5`, `"x"`, `"-3"`, `[1]`, `null`},
		accept: []string{`0`, `5`, `-0.5`, `true`, `"7"`},
	},
}

func r3iDecode(t *testing.T, s string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatalf("bad literal %s: %v", s, err)
	}
	return v
}

// Every rule in the table has at least one refusing and one accepting
// case, and each case gets the verdict it names. A rule added to the table
// without both is the class of HQ-P3-test-03: a refusal no test sees.
func TestEveryCoreValueRuleHasARefusingAndAnAcceptingCase(t *testing.T) {
	t.Parallel()
	for key, rule := range coreValueRules {
		c, ok := r3iValueCases[key]
		if !ok || len(c.refuse) == 0 || len(c.accept) == 0 {
			t.Errorf("rule %q: needs at least one refusing and one accepting case in r3iValueCases", key)
			continue
		}
		for _, lit := range c.refuse {
			if rule(r3iDecode(t, lit)) == "" {
				t.Errorf("rule %q accepts %s; core refuses it", key, lit)
			}
		}
		for _, lit := range c.accept {
			if msg := rule(r3iDecode(t, lit)); msg != "" {
				t.Errorf("rule %q refuses %s (%s); core accepts it", key, lit, msg)
			}
		}
	}
	for key := range r3iValueCases {
		if coreValueRules[key] == nil {
			t.Errorf("r3iValueCases names %q, which is not a rule of coreValueRules", key)
		}
	}
}

// The same cases through the public entry points: the component path
// (InspectBody on a sensor, which carries qos, encoding and expire_after)
// and the device-document path (InspectDocument's shared options qos,
// encoding and message_expiry_interval). A rule wired to the wrong key, or
// not wired at all, is red here even when the rule itself is right.
func TestCoreValueRulesRefuseThroughInspect(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"qos", "encoding", "expire_after"} {
		c := r3iValueCases[key]
		verdict := func(lit string) Findings {
			body := map[string]any{"state_topic": "s", "unique_id": "u", key: r3iDecode(t, lit)}
			return InspectBody(hacatalog.PlatformSensor, body, InspectOptions{}).Errors()
		}
		for _, lit := range c.refuse {
			if !r3iHasKind(verdict(lit), KindKeyValue) {
				t.Errorf("sensor %s %s: no key-value error; core refuses the entity", key, lit)
			}
		}
		for _, lit := range c.accept {
			if errs := verdict(lit); len(errs) != 0 {
				t.Errorf("sensor %s %s: refused, core accepts it: %v", key, lit, errs)
			}
		}
	}
	for _, key := range []string{"qos", "encoding", "message_expiry_interval"} {
		c := r3iValueCases[key]
		verdict := func(lit string) Findings {
			doc := map[string]any{
				key:    r3iDecode(t, lit),
				"dev":  map[string]any{"ids": []any{"d"}},
				"o":    map[string]any{"name": "p"},
				"cmps": map[string]any{"t": map[string]any{"p": "sensor", "uniq_id": "u", "stat_t": "s"}},
			}
			return InspectDocument(doc, InspectOptions{}).Errors()
		}
		for _, lit := range c.refuse {
			if !r3iHasKind(verdict(lit), KindDocumentValue) {
				t.Errorf("document %s %s: no document-value error; core refuses the document", key, lit)
			}
		}
		for _, lit := range c.accept {
			if errs := verdict(lit); len(errs) != 0 {
				t.Errorf("document %s %s: refused, core accepts it: %v", key, lit, errs)
			}
		}
	}
}

func r3iHasKind(fs Findings, k FindingKind) bool {
	for _, f := range fs {
		if f.Kind == k {
			return true
		}
	}
	return false
}
