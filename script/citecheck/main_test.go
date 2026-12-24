// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeFiles creates each file under dir, with its parents.
func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// fakeCore is a core export small enough to count lines in: two files of
// one base name (so resolve has to choose), a helper, and a .txt file the
// command does not read.
func fakeCore(t *testing.T) (index map[string][]string, ha string) {
	t.Helper()
	root := t.TempDir()
	ha = filepath.Join(root, "homeassistant")
	writeFiles(t, ha, map[string]string{
		"components/mqtt/schemas.py":   "a\nb\nc\nd\ne",
		"components/other/schemas.py":  "x",
		"helpers/config_validation.py": "one\ntwo\nthree",
		"package_constraints.txt":      strings.Repeat("pin\n", 100),
	})
	index, err := indexCore(ha)
	if err != nil {
		t.Fatal(err)
	}
	return index, ha
}

// TestResolve pins how a written path picks one core file: a bare name
// prefers components/mqtt/, a longer path must match from the right, and a
// name with no file is an error rather than a silent skip.
func TestResolve(t *testing.T) {
	index, _ := fakeCore(t)
	for _, tc := range []struct {
		name, want string
		err        bool
	}{
		{name: "schemas.py", want: "components/mqtt/schemas.py"},
		{name: "mqtt/schemas.py", want: "components/mqtt/schemas.py"},
		{name: "homeassistant/components/other/schemas.py", want: "components/other/schemas.py"},
		{name: "config_validation.py", want: "helpers/config_validation.py"},
		{name: "nosuch.py", err: true},
		// The index holds .py files only: a .txt citation never resolves.
		{name: "package_constraints.txt", err: true},
	} {
		got, err := resolve(index, tc.name)
		if (err != nil) != tc.err || got != tc.want {
			t.Errorf("resolve(%q) = %q, %v; want %q, error %v", tc.name, got, err, tc.want, tc.err)
		}
	}
}

// TestCollect pins what a citation is: a `.py` citation is found and
// fingerprinted, a `:<line>` continuation inherits the file of the line
// before, a range past the file's end is refused as a problem, and other
// forms — a .txt or .go file, a bare `:n` with no file before it — are
// ignored, neither a row nor a problem.
func TestCollect(t *testing.T) {
	index, ha := fakeCore(t)
	// The fixture's citations are spelled in pieces, so this file cites no
	// core line itself (TestCoreCitationsArePinned, make cite-check).
	py := ".py"
	src := t.TempDir()
	writeFiles(t, src, map[string]string{
		"a.go": strings.Join([]string{
			"// core schemas" + py + ":2-3 holds it,",
			"// :5 too",
			"// mqtt/schemas" + py + ":4-9 is past the end",
			"// package_constraints.txt:64 is not read",
			"// main.go:12 is not core",
			"",
			"",
			"// :1 with no file before it",
		}, "\n"),
	})
	t.Chdir(src)

	rows, problems, err := collectFrom([]string{"a.go"}, index, ha)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, r := range rows {
		got[r.key] = r.core
	}
	want := map[string]string{
		"schemas" + py + ":2-3": "components/mqtt/schemas" + py + ":2-3",
		"schemas" + py + ":5":   "components/mqtt/schemas" + py + ":5-5",
	}
	if len(got) != len(want) {
		t.Errorf("rows = %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("row %s = %q, want %q", k, got[k], v)
		}
	}
	if len(problems) != 1 || !strings.Contains(problems[0], "mqtt/schemas"+py+":4-9") || !strings.Contains(problems[0], "beyond") {
		t.Errorf("problems = %q, want the one beyond-end range", problems)
	}
}
