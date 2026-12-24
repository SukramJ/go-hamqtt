// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.
// core citations: 2026.12.3 (Home Assistant; TestCoreCitationsArePinned)

// Command citecheck checks this module's Home Assistant core citations
// against an export of the core version they are pinned at.
//
// The CI guard (discovery's TestCoreCitationsArePinned) can only say that a
// re-read is due: CI has no core. This command does the mechanical half of
// the re-read. Given a core export (`git archive <tag> homeassistant` of
// home-assistant/core, unpacked), it refuses a core whose version is not
// go-ha-catalog's snapshot, resolves every `<file>.py:<a>[-<b>]` citation
// in the tracked sources to one core file, checks the lines exist, and
// fingerprints them. The fingerprints are committed
// (script/citecheck/citations.tsv): a line that exists but now holds
// another construct changes its fingerprint, which a file-and-line check
// cannot see.
//
// Usage:
//
//	go run ./script/citecheck -core <dir containing homeassistant/>          # compare
//	go run ./script/citecheck -core <dir containing homeassistant/> -update  # rewrite the table
//
// A difference is not automatically a wrong citation: it is a line to read
// again. After the re-read, fix the citation or accept the new lines with
// -update, in the same change as the pin notes.
//
// Scope: it reads the tracked *.go and *.md files outside testdata and notes,
// of CHANGELOG.md the part before the first release, takes `<file>.py:<line>`
// citations only, and indexes only the `.py` files of the export. A citation
// of another core file — such as `package_constraints.txt` — is invisible to
// it and is checked by hand in the same re-read.
package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	hacatalog "sukramj.dev/go-ha-catalog"
)

const table = "script/citecheck/citations.tsv"

var (
	// A citation names its file, or follows one on the same or the previous
	// line: "schemas.py:300-302, :325-328", or a comment line that starts
	// ":604-611 at …".
	citation = regexp.MustCompile(`(?:([A-Za-z_][A-Za-z0-9_/.]*\.py)|(?:^|[\s(,])(?://\s*)?):(\d+)(?:-(\d+))?\b`)
	version  = regexp.MustCompile(`(?m)^(MAJOR_VERSION|MINOR_VERSION)(?::\s*Final)?\s*=\s*([0-9]+)\s*$|^PATCH_VERSION(?::\s*Final)?\s*=\s*"([^"]+)"\s*$`)
)

func main() {
	core := flag.String("core", "", "directory holding homeassistant/ of the pinned core")
	update := flag.Bool("update", false, "rewrite "+table+" instead of comparing")
	flag.Parse()
	if *core == "" {
		fmt.Fprintln(os.Stderr, "citecheck: -core is required")
		os.Exit(2)
	}
	if err := run(*core, *update); err != nil {
		fmt.Fprintln(os.Stderr, "citecheck:", err)
		os.Exit(1)
	}
}

func run(core string, update bool) error {
	ha := filepath.Join(core, "homeassistant")
	got, err := coreVersion(ha)
	if err != nil {
		return err
	}
	if got != hacatalog.SnapshotVersion {
		return fmt.Errorf("core export is %s, the catalog's snapshot is %s", got, hacatalog.SnapshotVersion)
	}
	index, err := indexCore(ha)
	if err != nil {
		return err
	}
	rows, problems, err := collect(index, ha)
	if err != nil {
		return err
	}
	if update {
		if len(problems) > 0 {
			return fmt.Errorf("%d citations do not resolve, fix them first:\n%s", len(problems), strings.Join(problems, "\n"))
		}
		return os.WriteFile(table, []byte(render(rows)), 0o600)
	}
	want, err := os.ReadFile(table)
	if err != nil {
		return err
	}
	diff := compare(string(want), render(rows))
	problems = append(problems, diff...)
	if len(problems) > 0 {
		return fmt.Errorf("%d citations to read again at core %s:\n%s", len(problems), got, strings.Join(problems, "\n"))
	}
	fmt.Printf("citecheck: %d citations at core %s match %s\n", len(rows), got, table)
	return nil
}

// coreVersion reads MAJOR.MINOR.PATCH from homeassistant/const.py.
func coreVersion(ha string) (string, error) {
	b, err := os.ReadFile(filepath.Join(ha, "const.py")) //nolint:gosec // the caller names the core export
	if err != nil {
		return "", err
	}
	var major, minor, patch string
	for _, m := range version.FindAllSubmatch(b, -1) {
		switch {
		case string(m[1]) == "MAJOR_VERSION":
			major = string(m[2])
		case string(m[1]) == "MINOR_VERSION":
			minor = string(m[2])
		case len(m[3]) > 0:
			patch = string(m[3])
		}
	}
	if major == "" || minor == "" || patch == "" {
		return "", errors.New("no version in homeassistant/const.py")
	}
	return major + "." + minor + "." + patch, nil
}

// indexCore maps a file's base name to its paths below homeassistant/.
func indexCore(ha string) (map[string][]string, error) {
	index := map[string][]string{}
	err := filepath.WalkDir(ha, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".py") {
			return err
		}
		rel, _ := filepath.Rel(ha, p)
		rel = filepath.ToSlash(rel)
		index[filepath.Base(rel)] = append(index[filepath.Base(rel)], rel)
		return nil
	})
	return index, err
}

// resolve names the one core file a citation means: the path written may
// be shortened from the left ("mqtt/schemas.py", "schemas.py"); a bare
// name prefers components/mqtt/, then components/<name>, then helpers/.
func resolve(index map[string][]string, name string) (string, error) {
	name = strings.TrimPrefix(strings.TrimPrefix(name, "./"), "homeassistant/")
	var cands []string
	for _, p := range index[filepath.Base(name)] {
		if p == name || strings.HasSuffix(p, "/"+name) {
			cands = append(cands, p)
		}
	}
	if slices.Contains(cands, name) {
		cands = []string{name}
	}
	for _, pref := range []string{"components/mqtt/", "components/", "helpers/"} {
		if len(cands) <= 1 {
			break
		}
		var narrowed []string
		for _, p := range cands {
			if strings.HasPrefix(p, pref) && (pref != "components/" || p == "components/"+name) {
				narrowed = append(narrowed, p)
			}
		}
		if len(narrowed) > 0 {
			cands = narrowed
		}
	}
	switch len(cands) {
	case 0:
		return "", errors.New("no such file")
	case 1:
		return cands[0], nil
	default:
		return "", fmt.Errorf("ambiguous: %s", strings.Join(cands, ", "))
	}
}

type row struct {
	key, core, fingerprint string
}

// collect reads every citation in the tracked sources the CI guard reads.
func collect(index map[string][]string, ha string) ([]row, []string, error) {
	out, err := exec.CommandContext(context.Background(), "git", "ls-files", "*.go", "*.md").Output()
	if err != nil {
		return nil, nil, err
	}
	return collectFrom(strings.Fields(string(out)), index, ha)
}

// collectFrom is collect over a given list of source paths, relative to the
// working directory.
func collectFrom(srcs []string, index map[string][]string, ha string) ([]row, []string, error) {
	cache := map[string][]string{}
	seen := map[string]bool{}
	var rows []row
	var problems []string
	for _, src := range srcs {
		if strings.HasPrefix(src, "notes/") || strings.Contains(src, "/testdata/") {
			continue
		}
		lines, err := sourceLines(src)
		if err != nil {
			return nil, nil, err
		}
		lastFile, lastAt := "", -2
		for i, line := range lines {
			for _, m := range citation.FindAllStringSubmatch(line, -1) {
				file := m[1]
				switch {
				case file != "":
					lastFile, lastAt = file, i
				case lastFile != "" && lastAt >= i-1:
					file, lastAt = lastFile, i
				default:
					continue
				}
				key := file + ":" + m[2]
				if m[3] != "" {
					key += "-" + m[3]
				}
				if seen[key] {
					continue
				}
				seen[key] = true
				where := fmt.Sprintf("%s:%d: %s", src, i+1, key)
				p, err := resolve(index, file)
				if err != nil {
					problems = append(problems, where+": "+err.Error())
					continue
				}
				if _, ok := cache[p]; !ok {
					b, err := os.ReadFile(filepath.Join(ha, p)) //nolint:gosec // a file of the core export
					if err != nil {
						return nil, nil, err
					}
					cache[p] = strings.Split(string(b), "\n")
				}
				a, _ := strconv.Atoi(m[2])
				b := a
				if m[3] != "" {
					b, _ = strconv.Atoi(m[3])
				}
				body := cache[p]
				if a < 1 || b < a || b > len(body) {
					problems = append(problems, fmt.Sprintf("%s: lines %d-%d beyond %s (%d lines)", where, a, b, p, len(body)))
					continue
				}
				h := sha256.New()
				for _, l := range body[a-1 : b] {
					h.Write([]byte(strings.TrimSpace(l)))
					h.Write([]byte{'\n'})
				}
				rows = append(rows, row{key: key, core: fmt.Sprintf("%s:%d-%d", p, a, b), fingerprint: hex.EncodeToString(h.Sum(nil))[:16]})
			}
		}
	}
	slices.SortFunc(rows, func(x, y row) int { return strings.Compare(x.key, y.key) })
	return rows, problems, nil
}

// sourceLines reads a source file; of CHANGELOG.md only the preamble and
// the Unreleased section, as the CI guard does.
func sourceLines(src string) ([]string, error) {
	b, err := os.ReadFile(src) //nolint:gosec // a tracked file of this repository
	if err != nil {
		return nil, err
	}
	var out []string
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	released := false
	for sc.Scan() {
		line := sc.Text()
		if src == "CHANGELOG.md" && strings.HasPrefix(line, "## [") {
			released = !strings.HasPrefix(line, "## [Unreleased]")
		}
		if released {
			line = ""
		}
		out = append(out, line)
	}
	return out, sc.Err()
}

func render(rows []row) string {
	var b strings.Builder
	b.WriteString("# citation\tcore file:lines\tfingerprint (sha256 of the trimmed lines, 16 hex)\n")
	for _, r := range rows {
		fmt.Fprintf(&b, "%s\t%s\t%s\n", r.key, r.core, r.fingerprint)
	}
	return b.String()
}

// compare lists every citation whose resolution or fingerprint differs, and
// every one added or gone.
func compare(want, got string) []string {
	parse := func(s string) map[string]string {
		m := map[string]string{}
		for _, l := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
			if l == "" || strings.HasPrefix(l, "#") {
				continue
			}
			k, v, _ := strings.Cut(l, "\t")
			m[k] = v
		}
		return m
	}
	w, g := parse(want), parse(got)
	var out []string
	for k, v := range g {
		switch old, ok := w[k]; {
		case !ok:
			out = append(out, k+": new citation, not in the table")
		case old != v:
			out = append(out, k+": was "+old+", now "+v)
		}
	}
	for k := range w {
		if _, ok := g[k]; !ok {
			out = append(out, k+": in the table, no longer cited")
		}
	}
	slices.Sort(out)
	return out
}
