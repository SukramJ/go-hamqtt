// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package main

import (
	"go/parser"
	"go/token"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The exit code is what a pipeline gates on, and two texts state which kinds
// set it. This holds the package doc's kind list, the README's table
// and the advisory sentence in each to blockingKinds.
func TestExitCodeDocsMatchBlockingKinds(t *testing.T) {
	t.Parallel()
	f, err := parser.ParseFile(token.NewFileSet(), "main.go", nil, parser.ParseComments|parser.PackageClauseOnly)
	if err != nil {
		t.Fatal(err)
	}
	doc := f.Doc.Text()
	readme, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	section := string(readme)
	start := strings.Index(section, "`hadoctor` answers")
	if start < 0 {
		t.Fatal("README: the hadoctor section is gone")
	}
	section = section[start:]
	if end := strings.Index(section, "\n## "); end >= 0 {
		section = section[:end]
	}

	// The package doc lists one kind per indented line; the README one per
	// table row.
	docKinds := matches(t, doc, `(?m)^\t([a-z]+(?:-[a-z]+)+) `)
	readmeKinds := matches(t, section, "(?m)^\\| `([a-z]+(?:-[a-z]+)+)` \\|")
	if !slices.Equal(docKinds, readmeKinds) {
		t.Errorf("package doc kinds %v, README kinds %v", docKinds, readmeKinds)
	}
	var advisory []string
	for _, k := range docKinds {
		if !blockingKinds[k] {
			advisory = append(advisory, k)
		}
	}
	for k := range blockingKinds {
		if !slices.Contains(docKinds, k) {
			t.Errorf("blocking kind %s is not documented", k)
		}
	}
	for name, text := range map[string]string{"package doc": doc, "README": section} {
		sentence := advisorySentence(text)
		if sentence == "" {
			t.Errorf("%s: no sentence naming the advisory kinds", name)
			continue
		}
		named := matches(t, sentence, "`([a-z]+(?:-[a-z]+)+)`")
		if !slices.Equal(named, advisory) {
			t.Errorf("%s calls %v advisory; the code's advisory set is %v", name, named, advisory)
		}
	}
}

// matches returns the first group of every match, sorted and unique.
func matches(t *testing.T, s, re string) []string {
	t.Helper()
	set := map[string]bool{}
	for _, m := range regexp.MustCompile(re).FindAllStringSubmatch(s, -1) {
		set[m[1]] = true
	}
	return slices.Sorted(maps.Keys(set))
}

// advisorySentence is the text from the paragraph start up to "are
// advisory".
func advisorySentence(text string) string {
	i := strings.Index(text, "are\nadvisory")
	if i < 0 {
		i = strings.Index(text, "are advisory")
	}
	if i < 0 {
		return ""
	}
	start := strings.LastIndex(text[:i], "\n\n") + 1
	return text[start:i]
}
