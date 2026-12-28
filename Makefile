# SPDX-License-Identifier: MIT
# Copyright (C) 2026 The go-hamqtt Authors.
#
# go-hamqtt — developer Makefile
#
# Tabs are required by GNU make. The whitespace rules below pin sane
# shell behaviour so a failing recipe step actually aborts the target
# instead of silently moving on.

SHELL := /usr/bin/env bash
.SHELLFLAGS := -euo pipefail -c
.DEFAULT_GOAL := help

GO            ?= go
# Runs the pinned version (GOFUMPT_VERSION below) whatever gofumpt is on
# PATH; override with GOFUMPT=gofumpt.
GOFUMPT       ?= $(GO) run mvdan.cc/gofumpt@$(GOFUMPT_VERSION)
# golangci-lint and govulncheck run the pinned versions below the same way,
# so `make lint` and `make vuln` report what CI reports whatever binary is
# on PATH; override with GOLANGCI_LINT=golangci-lint.
GOLANGCI_LINT ?= $(GO) run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)
GOVULNCHECK   ?= $(GO) run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION)
COVER_MIN     ?= 80
MODULE        := sukramj.dev/go-hamqtt

export CGO_ENABLED := 0

.PHONY: help
help: ## show this help
	@awk 'BEGIN {FS = ":.*## "} /^[a-zA-Z0-9_-]+:.*## / {printf "  \033[36m%-18s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)

# Tool versions, pinned here and nowhere else: CI calls these make targets
# (.github/workflows/ci.yml), so a local gate reports what CI reports. Raise
# a version, run `make check`, and fix or justify whatever the new release
# finds in the same change.
#
# gofumpt is the sharpest case, twice over. It is a formatter, so an upstream
# release rewraps untouched code; and `make generate` runs it over
# discovery/gen_fields.go, which CI then diffs — so a developer on a
# different gofumpt regenerates a file CI rejects.
GOFUMPT_VERSION       ?= v0.12.0
GOLANGCI_LINT_VERSION ?= v2.16.0
# govulncheck is pinned for the same reason. Pinning the binary does not
# freeze the answer: the vulnerability database is read at run time.
GOVULNCHECK_VERSION   ?= v1.11.0

.PHONY: setup
setup: ## install developer tooling (gofumpt, golangci-lint, govulncheck)
	$(GO) install mvdan.cc/gofumpt@$(GOFUMPT_VERSION)
	$(GO) install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)
	$(GO) install golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION)

.PHONY: test
test: ## run the full test suite with race detector
	CGO_ENABLED=1 $(GO) test -race -count=1 -timeout=120s ./...

.PHONY: test-cover
test-cover: ## run tests + coverage report
	CGO_ENABLED=1 $(GO) test -race -count=1 -covermode=atomic -coverprofile=coverage.out ./...
	$(GO) tool cover -func=coverage.out | tail -20

.PHONY: generate
generate: ## regenerate discovery/gen_fields.go from the catalog
	$(GO) run ./script/genfields
	$(GOFUMPT) -w discovery/gen_fields.go

# The file must be tracked: git diff compares with the index, so a
# gen_fields.go removed from it would pass the diff.
.PHONY: generate-check
generate-check: ## fail when the generated file is stale (CI gate)
	git ls-files --error-unmatch discovery/gen_fields.go >/dev/null
	$(GO) run ./script/genfields
	$(GOFUMPT) -w discovery/gen_fields.go
	git diff --exit-code -- discovery/gen_fields.go

.PHONY: cite-check
cite-check: ## check core citations against a core export: make cite-check CORE=<dir holding homeassistant/> (not in CI: it needs core)
	@test -n "$(CORE)" || { echo "cite-check: set CORE to an unpacked 'git archive <tag> homeassistant' of home-assistant/core"; exit 2; }
	$(GO) run ./script/citecheck -core "$(CORE)"

.PHONY: vet
vet: ## run go vet
	$(GO) vet ./...

.PHONY: fmt
fmt: ## format with gofumpt (writes in place)
	$(GOFUMPT) -w .

.PHONY: fmt-check
fmt-check: ## fail when sources are not gofumpt-clean
	@diff=$$($(GOFUMPT) -l .); \
	if [ -n "$$diff" ]; then \
	  echo "gofumpt would rewrite:"; echo "$$diff"; exit 1; \
	fi

.PHONY: lint
lint: ## run golangci-lint
	$(GOLANGCI_LINT) run ./...

.PHONY: tools
tools: ## build hacheck + hadoctor into bin/ (never committed)
	$(GO) build -o bin/ ./cmd/...

.PHONY: tidy
tidy: ## sync go.mod
	$(GO) mod tidy

.PHONY: tidy-check
tidy-check: ## fail when go.mod / go.sum are not tidy (CI gate)
	$(GO) mod tidy -diff

.PHONY: check
check: vet fmt-check lint test ## the pre-commit / pre-push gate

.PHONY: cover-check
# The test output goes to cover-test.log and is printed when a test fails:
# discarding it left a red CI job with nothing but make's own error
# line. The floor is statement-weighted per package — covered
# statements over all statements, the figure `go test -cover` prints —
# so a one-line getter does not weigh as much as a long validator.
cover-check: ## fail when a package drops below COVER_MIN statement coverage (script/ is build tooling, not library code, and is exempt)
	@if ! CGO_ENABLED=1 $(GO) test -count=1 -covermode=atomic -coverprofile=coverage.out ./... >cover-test.log 2>&1; then \
	  cat cover-test.log; echo "cover-check: tests failed (log kept in cover-test.log)"; exit 1; \
	fi
	@awk -v min=$(COVER_MIN) '\
	  /^mode:/ { next } \
	  { split($$1, loc, ":"); pkg=loc[1]; sub(/\/[^\/]*$$/, "", pkg); \
	    if (pkg ~ /\/script(\/|$$)/) next; \
	    all[pkg]+=$$2; if ($$3+0 > 0) hit[pkg]+=$$2 } \
	  END { bad=0; for (p in all) { pct=(all[p] ? 100*hit[p]/all[p] : 100); \
	    if (pct < min) { printf "FAIL %s (%.1f%% < %d%%)\n", p, pct, min; bad=1 } \
	    else printf "ok   %s (%.1f%% >= %d%%)\n", p, pct, min } exit bad }' coverage.out

# Every Fuzz target of every package, FUZZTIME each, one after another (the
# fuzz engine takes one package and one target per run). Discovered rather
# than listed, so a new target is covered the day it lands; finding none is
# a failure, because a smoke run that silently finds nothing reads exactly
# like a pass. FUZZPROCS pins the workers on a
# shared host.
FUZZTIME  ?= 10s
FUZZPROCS ?= 2

.PHONY: fuzz-smoke
fuzz-smoke: ## run every Fuzz target for FUZZTIME (default 10s) each
	@total=0; \
	for pkg in $$($(GO) list ./...); do \
	  listed=$$($(GO) test -list '^Fuzz' "$$pkg"); \
	  targets=$$(printf '%s\n' "$$listed" | grep '^Fuzz' || true); \
	  for t in $$targets; do \
	    echo "== $$pkg $$t ($(FUZZTIME))"; \
	    GOMAXPROCS=$(FUZZPROCS) $(GO) test -run '^$$' -fuzz "^$$t\$$" -fuzztime $(FUZZTIME) -parallel $(FUZZPROCS) "$$pkg"; \
	    total=$$((total + 1)); \
	  done; \
	done; \
	if [ "$$total" -eq 0 ]; then echo "fuzz-smoke: no Fuzz targets found"; exit 1; fi; \
	echo "fuzz-smoke: $$total targets ok"

.PHONY: vuln
vuln: ## scan the module and its dependencies for known vulnerabilities
	$(GOVULNCHECK) ./...

.PHONY: clean
clean: ## remove build artefacts
	rm -f coverage.out cover-test.log
	rm -rf bin

.PHONY: spectext-check
spectext-check: ## compare the tracked text with the MQTT standards, whose text files MQTT_SPEC_TEXT names
	@test -n "$$MQTT_SPEC_TEXT" || { echo "spectext-check: MQTT_SPEC_TEXT names no directory with the text of the standards: not compared"; exit 2; }
	$(GO) test -count=1 -v -run TestSpecificationText ./script/headercheck
