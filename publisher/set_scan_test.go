// SPDX-License-Identifier: MIT
// Copyright (C) 2026 go-hamqtt authors.

package publisher

import (
	"bytes"
	"encoding/json"
	"strconv"
	"testing"
)

// topLevelMember must find what a decode into a map finds — the last `val`
// of the top level, keys compared after unescaping — for every valid
// object: it replaced that decode (HQ-P2-bound-04).
func FuzzTopLevelMemberMatchesAMapDecode(f *testing.F) {
	for _, s := range []string{
		`{"val":1}`, `{"a":{"val":2},"val":"x"}`, `{"val":1,"val":2}`, `{"val":true}`,
		`{"a":"\"}","val":[1,{"b":"]"}]}`, `{ "val" : null }`, `{}`, `{"x":"\\","val":3}`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, doc []byte) {
		doc = bytes.TrimSpace(doc)
		if len(doc) == 0 || doc[0] != '{' || !json.Valid(doc) {
			return
		}
		var m map[string]json.RawMessage
		if err := json.Unmarshal(doc, &m); err != nil {
			return
		}
		want, wantOK := m["val"]
		got, ok := topLevelMember(doc, "val")
		if ok != wantOK || (ok && !bytes.Equal(bytes.TrimSpace(got), bytes.TrimSpace(want))) {
			t.Fatalf("%s: got %q %v, a map decode says %q %v", doc, got, ok, want, wantOK)
		}
	})
}

// ParseSet's work on an object of many keys is bounded by the input, not
// by a map of every key: before the fix a 1 MiB object of distinct keys
// allocated about 14 MiB per call.
func TestParseSetDoesNotDecodeEveryKey(t *testing.T) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i := range 60000 {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(`"k` + strconv.Itoa(i) + `":1`)
	}
	b.WriteString(`,"val":"on"}`)
	payload := b.Bytes()
	res := testing.Benchmark(func(tb *testing.B) {
		tb.ReportAllocs()
		for range tb.N {
			if v, err := ParseSet(payload); err != nil || v.Text != "on" {
				tb.Fatalf("ParseSet = %+v, %v", v, err)
			}
		}
	})
	if per := res.AllocedBytesPerOp(); per > int64(len(payload))/4 {
		t.Errorf("ParseSet allocated %d bytes for a %d-byte object; the scan should not copy the keys", per, len(payload))
	}
}
