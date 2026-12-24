// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors. Portions derived from Home Assistant Core, Copyright The Home Assistant Authors, Apache-2.0.

package dump_test

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"sukramj.dev/go-hamqtt/internal/dump"
)

// A capture is whatever an operator pipes into hacheck or hadoctor, and a
// capture of a shared broker carries what every other publisher wrote. The
// targets below hold the tools' front end to its contract over any bytes.

// FuzzRead pins dump.Read over any capture.
//
// Invariants: it never panics; it visits records in order and stops at the
// first malformed line; and what it visited survives a round trip — the
// records re-encoded one per line read back as the same records, so a
// capture the tools rewrite (hadoctor's report, an operator's filter) means
// what the original meant.
func FuzzRead(f *testing.F) {
	for _, s := range []string{
		`{"topic":"homeassistant/sensor/n/t/config","payload":{"name":"T"}}`,
		"{\"topic\":\"a\",\"payload\":\"{\\\"x\\\":1}\"}\n\n{\"topic\":\"b\",\"payload\":null}\n",
		`{"topic":"a"}`, `{"payload":1}`, "\n \r\n", `{"topic":`, `[]`, `"x"`,
		"{\"topic\":\"a\",\"payload\":\"\"}\r\n{\"topic\":\"a\",\"payload\":\"\"}",
		`{"topic":1}`, `{"topic":"a","payload":{"a":[1,2,{"b":null}]}}`, "\x00", "\xef\xbb\xbf{}",
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, capture []byte) {
		var first []dump.Record
		err := dump.Read(bytes.NewReader(capture), func(r dump.Record) error {
			first = append(first, r)
			return nil
		})
		if err != nil && !strings.HasPrefix(err.Error(), "line ") && !strings.Contains(err.Error(), "token too long") {
			t.Fatalf("Read error %q names no line", err)
		}
		var buf bytes.Buffer
		for _, r := range first {
			line, merr := json.Marshal(r)
			if merr != nil {
				// A payload json.RawMessage holds verbatim is valid JSON
				// by construction of Unmarshal; re-encoding cannot fail.
				t.Fatalf("re-encode %+v: %v", r, merr)
			}
			buf.Write(line)
			buf.WriteByte('\n')
		}
		var second []dump.Record
		if rerr := dump.Read(&buf, func(r dump.Record) error {
			second = append(second, r)
			return nil
		}); rerr != nil {
			t.Fatalf("re-read of %d visited records: %v", len(first), rerr)
		}
		if len(first) != len(second) {
			t.Fatalf("round trip visited %d records, then %d", len(first), len(second))
		}
		for i := range first {
			if first[i].Topic != second[i].Topic || !fzSameJSON(first[i].Payload, second[i].Payload) {
				t.Fatalf("record %d: %+v became %+v", i, first[i], second[i])
			}
		}
	})
}

// FuzzObject pins dump.Object and dump.IsEmpty over any payload.
//
// Invariants: neither panics; a payload IsEmpty calls a retraction decodes
// to no body (the tools must not inspect a retraction as a config); and an
// object and the same object wrapped in a JSON string decode alike, which is
// Object's whole promise — a broker capture and Home Assistant's
// diagnostics must give one answer.
func FuzzObject(f *testing.F) {
	for _, s := range []string{
		`{"name":"T","unique_id":"u"}`, `"{\"name\":\"T\"}"`, `""`, `null`, ``, `  `, `"  "`,
		`[]`, `1`, `"x"`, `"\"\""`, `{"a":{"b":[1,{"c":null}]}}`, `"null"`, `{`, `"{"`,
		`{"a":1}  `, `"\u0000"`, `{"a":1,"a":2}`, `" null "`, `"\t"`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		body, err := dump.Object(raw)
		if dump.IsEmpty(raw) && (body != nil || err != nil) {
			t.Fatalf("IsEmpty(%q) but Object = %v, %v", raw, body, err)
		}
		// The converse: no body and no error is a retraction and nothing
		// else, or a payload Home Assistant cannot parse passes as one.
		if !dump.IsEmpty(raw) && body == nil && err == nil {
			t.Fatalf("Object(%q) = nil, nil but IsEmpty is false", raw)
		}
		trimmed := bytes.TrimSpace(raw)
		if err != nil || body == nil || trimmed[0] != '{' {
			return
		}
		wrapped, merr := json.Marshal(string(trimmed))
		if merr != nil {
			t.Fatalf("wrap %q: %v", raw, merr)
		}
		again, err := dump.Object(wrapped)
		if err != nil || !reflect.DeepEqual(body, again) {
			t.Fatalf("Object(%q) = %v but its string form %s = %v, %v", raw, body, wrapped, again, err)
		}
	})
}

// fzSameJSON compares two JSON values by meaning, a missing payload and a
// null one included.
func fzSameJSON(a, b json.RawMessage) bool {
	var x, y any
	if len(bytes.TrimSpace(a)) == 0 || len(bytes.TrimSpace(b)) == 0 {
		return len(bytes.TrimSpace(a)) == len(bytes.TrimSpace(b)) || fzIsNull(a) || fzIsNull(b)
	}
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

func fzIsNull(r json.RawMessage) bool {
	s := string(bytes.TrimSpace(r))
	return s == "" || s == "null"
}
