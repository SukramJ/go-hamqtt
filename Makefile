# SPDX-License-Identifier: MIT
# go-hamqtt — developer Makefile
#
# Tabs are required by GNU make. The whitespace rules below pin sane
# shell behaviour so a failing recipe step actually aborts the target
# instead of silently moving on.

SHELL := /usr/bin/env bash
.SHELLFLAGS := -euo pipefail -c
.DEFAULT_GOAL := help

GO            ?= go
# Runs the pinned version (GOFUMPT_VERSION below, the one CI installs)
# whatever gofumpt is on PATH; override with GOFUMPT=gofumpt.
GOFUMPT       ?= $(GO) run mvdan.cc/gofumpt@$(GOFUMPT_VERSION)
GOLANGCI_LINT ?= golangci-lint
COVER_MIN     ?= 80
MODULE        := sukramj.dev/go-hamqtt

export CGO_ENABLED := 0

.PHONY: help
help: ## show this help
	@awk 'BEGIN {FS = ":.*## "} /^[a-zA-Z0-9_-]+:.*## / {printf "  \033[36m%-18s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)

# Tool versions, pinned to match .github/workflows/ci.yml. A local gate is
# only usable if it reports what CI reports, so the two lists must be bumped
# together — raise both, run `make check`, and fix or justify whatever the
# new release finds in the same change.
#
# gofumpt is the sharpest case, twice over. It is a formatter, so an upstream
# release rewraps untouched code; and `make generate` runs it over
# discovery/gen_fields.go, which CI then diffs — so a developer on a
# different gofumpt regenerates a file CI rejects.
GOFUMPT_VERSION       ?= v0.11.0
GOLANGCI_LINT_VERSION ?= v2.14.0
# govulncheck is pinned for the same reason (CI's vuln job installs this
# version and runs `make vuln`). Pinning the binary does not freeze the
# answer: the vulnerability database is read at run time.
GOVULNCHECK_VERSION   ?= v1.8.0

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
# gen_fields.go removed from it would pass the diff (HQ-P1-gen-111).
.PHONY: generate-check
generate-check: ## fail when the generated file is stale (CI gate)
	git ls-files --error-unmatch discovery/gen_fields.go >/dev/null
	$(GO) run ./script/genfields
	$(GOFUMPT) -w discovery/gen_fields.go
	git diff --exit-code -- discovery/gen_fields.go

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

.PHONY: check
check: vet fmt-check lint test ## the pre-commit / pre-push gate

.PHONY: cover-check
cover-check: ## fail when a package drops below COVER_MIN (script/ is build tooling, not library code, and is exempt)
	@CGO_ENABLED=1 $(GO) test -count=1 -covermode=atomic -coverprofile=coverage.out ./... >/dev/null
	@$(GO) tool cover -func=coverage.out | awk -v min=$(COVER_MIN) '\
	  /^total:/ { next } \
	  /\/script\// { next } \
	  { pkg=$$1; sub(/\/[^\/]*$$/, "", pkg); cov[pkg]+=$$3+0; n[pkg]++ } \
	  END { bad=0; for (p in cov) { avg=cov[p]/n[p]; \
	    if (avg < min) { printf "FAIL %s (%.1f%% < %d%%)\n", p, avg, min; bad=1 } \
	    else printf "ok   %s (%.1f%% >= %d%%)\n", p, avg, min } exit bad }'

# Every Fuzz target of every package, FUZZTIME each, one after another (the
# fuzz engine takes one package and one target per run). Discovered rather
# than listed, so a new target is covered the day it lands; finding none is
# a failure, because a smoke run that silently finds nothing reads exactly
# like a pass (go-modbus MB-P1-sup-50). FUZZPROCS pins the workers on a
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
	govulncheck ./...

.PHONY: clean
clean: ## remove build artefacts
	rm -f coverage.out
	rm -rf bin
