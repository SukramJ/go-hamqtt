// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package model_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const modulePath = "sukramj.dev/go-hamqtt/"

// allowedImports is the package cut, per directory: the non-standard imports
// each package's non-test files may have. Dependencies point strictly downward,
// `model` imports no other package of this module (so it cannot format a
// topic), and go-mqtt is imported by `publisher/gomqtt` alone — the runtime
// takes a transport interface of its own.
var allowedImports = map[string][]string{
	"model":            {"sukramj.dev/go-ha-catalog"},
	"payload":          {},
	"topic":            {modulePath + "model"},
	"discovery":        {modulePath + "model", modulePath + "topic", "sukramj.dev/go-ha-catalog"},
	"publisher":        {modulePath + "discovery", modulePath + "model", modulePath + "topic"},
	"publisher/gomqtt": {modulePath + "publisher", "sukramj.dev/go-mqtt"},
	"internal/dump":    {modulePath + "discovery"},
	"cmd/hacheck":      {modulePath + "discovery", modulePath + "internal/dump", "sukramj.dev/go-ha-catalog"},
	"cmd/hadoctor":     {modulePath + "discovery", modulePath + "internal/dump"},
	"script/genfields": {"sukramj.dev/go-ha-catalog"},
	"script/citecheck": {"sukramj.dev/go-ha-catalog"},
}

// Go's import-cycle rule holds the cut only as long as `topic` imports `model`.
// This test states it: every package directory of the module has an entry, and
// its non-test files import nothing outside the standard library but what the
// entry allows. A new package without an entry, or a new upward or sideways
// import, is red.
func TestPackageImportsStayInsideTheCut(t *testing.T) {
	t.Parallel()
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("module root not found at %s: %v", root, err)
	}
	fset := token.NewFileSet()
	seen := map[string]bool{}
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if path != root && (strings.HasPrefix(name, ".") || name == "testdata" || name == "notes" || name == "bin") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(root, filepath.Dir(path))
		if err != nil {
			return err
		}
		dir := filepath.ToSlash(rel)
		seen[dir] = true
		allowed, ok := allowedImports[dir]
		if !ok {
			t.Errorf("%s: package directory without an entry in allowedImports", dir)
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range f.Imports {
			p, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				return err
			}
			first, _, _ := strings.Cut(p, "/")
			if !strings.Contains(first, ".") {
				continue // standard library
			}
			if !slices.ContainsFunc(allowed, func(a string) bool { return p == a || strings.HasPrefix(p, a+"/") }) {
				t.Errorf("%s imports %s, outside the cut (allowed: %v)", filepath.ToSlash(path[len(root)+1:]), p, allowed)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for dir := range allowedImports {
		if !seen[dir] {
			t.Errorf("allowedImports names %s, which has no non-test Go file", dir)
		}
	}
}
