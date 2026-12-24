// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package discovery

import (
	"bufio"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strings"
	"testing"

	hacatalog "sukramj.dev/go-ha-catalog"
)

var (
	// A Home Assistant core citation: `<file>.py:<line>`, the form every
	// reference in this module takes.
	coreCitation = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_/.]*\.py:\d+`)
	// A follow-on range of the file named just before it, on the same line
	// or the previous one: "schemas.py:300-302, :325-328", or a comment line
	// that starts with ":604-611 at …".
	coreFollowOn = regexp.MustCompile(`(?:^|[\s(,])(?://\s*)?:\d+(?:-\d+)?\b`)
	// A file's pin note: "core citations: 2026.12.2", in whatever comment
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
	// In a consumer that selects a newer go-ha-catalog than this module
	// requires, the snapshot moved under citations this module has not
	// re-read yet; that is this module's next re-read, not the consumer's
	// failure (HQ-P3 pre-merge PM-10).
	if sel, req := r3cSelectedCatalog(), r3cRequiredCatalog(t); sel != "" && req != "" && sel != req {
		t.Skipf("go-ha-catalog %s selected, this module requires %s", sel, req)
	}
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
			if coreCitation.MatchString(line) {
				cites++
			} else if !coreFollowOn.MatchString(line) {
				continue
			}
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

// r3cSelectedCatalog is the go-ha-catalog version the test binary was
// built with, "" when the build carries no module information.
func r3cSelectedCatalog() string {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	for _, d := range bi.Deps {
		if d.Path == "sukramj.dev/go-ha-catalog" {
			if d.Replace != nil {
				return d.Replace.Version
			}
			return d.Version
		}
	}
	return ""
}

// r3cRequiredCatalog is the go-ha-catalog version this module's go.mod
// requires, "" when go.mod is not beside the package (a module cache copy
// carries it; a vendored tree may not).
func r3cRequiredCatalog(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "go.mod"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 && f[len(f)-2] == "sukramj.dev/go-ha-catalog" {
			return f[len(f)-1]
		}
	}
	return ""
}
