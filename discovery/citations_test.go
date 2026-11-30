// SPDX-License-Identifier: MIT
// Copyright (C) 2026 go-hamqtt authors.

package discovery

import (
	"bufio"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	hacatalog "sukramj.dev/go-ha-catalog"
)

var (
	// A Home Assistant core citation: `<file>.py:<line>`, the form every
	// reference in this module takes.
	coreCitation = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_/.]*\.py:\d+`)
	// A file's pin note: "core citations: 2026.11.3", in whatever comment
	// syntax the file has, with an optional qualifier before the colon.
	citationPin = regexp.MustCompile(`core citations[^:\n]*: (\d{4}\.\d+\.\d+)`)
	// A core version written next to a citation.
	coreVersion = regexp.MustCompile(`\b20\d{2}\.\d+\.\d+(?:b\d+)?\b`)
)

// TestCoreCitationsArePinned is the standing guard against citation rot
// (review decision 59, HQ-P3-cite-106). Every file that cites Home
// Assistant core carries a pin note naming the core version its citations
// were read at, and that version is the snapshot go-ha-catalog carries: the
// tables this module checks against and the lines it cites answer to one
// core. A catalog bump to a new snapshot turns this red until someone has
// re-read the citations and moved the pins. A line that names another
// version beside a citation is the drift the phase-3 cite pass found (78 of
// 278 citations read at older cores).
//
// CI cannot fetch core, so this checks the pin, not the lines; the re-read
// is a person's job, and this test says when it is due.
func TestCoreCitationsArePinned(t *testing.T) {
	t.Parallel()
	want := hacatalog.SnapshotVersion
	root := ".."
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			switch d.Name() {
			case ".git", "notes", "held", "bin", "testdata":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(rel, ".go") && !strings.HasSuffix(rel, ".md") {
			return nil
		}
		lines, err := citationLines(path, rel == "CHANGELOG.md")
		if err != nil {
			return err
		}
		pins, cites := 0, 0
		for i, line := range lines {
			for _, m := range citationPin.FindAllStringSubmatch(line, -1) {
				pins++
				if m[1] != want {
					t.Errorf("%s:%d: core citations pinned at %s, the catalog's snapshot is %s: re-read the citations and move the pin",
						rel, i+1, m[1], want)
				}
			}
			if !coreCitation.MatchString(line) {
				continue
			}
			cites++
			for _, v := range coreVersion.FindAllString(line, -1) {
				if v != want {
					t.Errorf("%s:%d: a core citation beside version %s; this module reads core %s", rel, i+1, v, want)
				}
			}
		}
		if cites > 0 && pins == 0 {
			t.Errorf("%s: %d core citations and no pin note (\"core citations: %s\")", rel, cites, want)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// citationLines returns the lines of path the guard reads. For the
// changelog that is the Unreleased section and the file's preamble (where
// its pin note sits): a released section is history and is not rewritten.
func citationLines(path string, changelog bool) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	released := false
	for sc.Scan() {
		line := sc.Text()
		if changelog && strings.HasPrefix(line, "## [") {
			released = !strings.HasPrefix(line, "## [Unreleased]")
		}
		if released {
			out = append(out, "")
			continue
		}
		out = append(out, line)
	}
	return out, sc.Err()
}
