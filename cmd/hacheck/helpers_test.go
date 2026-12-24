// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package main

import "io"

// run collects every finding of a capture, for tests that look at the
// findings rather than at the printed report.
func run(in io.Reader, prefix string) ([]finding, int, error) {
	var all []finding
	scanned, err := scan(in, prefix, func(f []finding) { all = append(all, f...) })
	if err != nil {
		return nil, scanned, err
	}
	return all, scanned, nil
}

// report prints findings as one record and the summary, as cli does.
func report(w io.Writer, findings []finding, scanned int, quiet bool) int {
	r := &reporter{w: w, quiet: quiet}
	r.record(findings)
	return r.finish(scanned)
}
