// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors. Portions derived from Home Assistant Core, Copyright The Home Assistant Authors, Apache-2.0.

package discovery_test

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"

	"sukramj.dev/go-hamqtt/discovery"
)

var updateVerdicts = flag.Bool("update-verdicts", false, "rewrite testdata/validate_verdicts.golden")

// TestValidateVerdictsAreGolden pins what Validate answers for every bundle
// of the equivalence corpus, against the catalog this module is built with.
//
// TestValidateIsUnchanged cannot see a verdict move: the frozen copy reads the
// same go-ha-catalog tables and the same encoder, so it proves the code
// equivalent, not the answer. A catalog bump that adds or drops a platform key,
// or an encoding change in Component, changes this file — and the diff in the
// pull request that makes the bump is the review of what the consumers gating
// on Validate will see. Regenerate with
//
//	go test ./discovery -run TestValidateVerdictsAreGolden -update-verdicts
func TestValidateVerdictsAreGolden(t *testing.T) {
	corpus := equivalenceCorpus()
	names := make([]string, 0, len(corpus))
	for name := range corpus {
		names = append(names, name)
	}
	sort.Strings(names)

	var buf bytes.Buffer
	for _, name := range names {
		err := discovery.Validate(corpus[name])
		var verr *discovery.ValidationError
		switch {
		case err == nil:
			fmt.Fprintf(&buf, "%s: ok\n", name)
		case errors.As(err, &verr):
			fmt.Fprintf(&buf, "%s: %d issues, %d warnings\n", name, len(verr.Issues), len(verr.Warnings))
			for _, s := range verr.Issues {
				fmt.Fprintf(&buf, "\tissue %s\n", strings.ReplaceAll(s, "\n", `\n`))
			}
			for _, s := range verr.Warnings {
				fmt.Fprintf(&buf, "\twarning %s\n", strings.ReplaceAll(s, "\n", `\n`))
			}
		default:
			fmt.Fprintf(&buf, "%s: error %s\n", name, err)
		}
	}

	const path = "testdata/validate_verdicts.golden"
	if *updateVerdicts {
		if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (regenerate with -update-verdicts)", err)
	}
	// A Windows checkout may carry CRLF line ends whatever .gitattributes
	// says (core.autocrlf); the verdict is the text, not the line ends.
	want = bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n"))
	if !bytes.Equal(buf.Bytes(), want) {
		got := strings.Split(buf.String(), "\n")
		exp := strings.Split(string(want), "\n")
		for i := 0; i < len(got) || i < len(exp); i++ {
			var g, w string
			if i < len(got) {
				g = got[i]
			}
			if i < len(exp) {
				w = exp[i]
			}
			if g != w {
				t.Fatalf("Validate's verdict moved at line %d:\n got: %s\nwant: %s\n(review the change; regenerate with -update-verdicts)", i+1, g, w)
			}
		}
	}
}
