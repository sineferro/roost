# Local targets that mirror CI (.github/workflows). Plain `make` only builds, as CodeQL's autobuild runs it; `make check`
# runs the full check.

SHELL       := bash
GO          ?= go
GOLANGCI    ?= github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0
GATES       := testing/gates.txt
FUZZTIME    ?= 30s
# The container engine: docker or nerdctl.
ENGINE      ?= docker
SHA256SUM   ?= sha256sum
PUBDOCS     := internal/rules/files/public-documents.txt
# The packages race leaves out, since the concurrency they exercise does not matter. testing/fixtures: its goroutines are
# the stub BMC's, which testing/stubbmc keeps under the detector. platform and platform/profile start none of their own;
# what they hold is internal/dirlock's wait for a lock and internal/clone's memo, which run under it. capture/e2e: the
# capture's goroutines only hand off by channel or cancel, and capture's own tests abandon a run in flight under the
# detector. sanitize/e2e: the sanitizer is single-threaded but for the trace writer, which internal/trace keeps under it.
# characterize, characterize/e2e and characterize/importer start none; program/commands races the interrupt that ends a
# scaffold.
RACESKIP    := testing/fixtures platform platform/profile capture/e2e sanitize/e2e characterize characterize/e2e \
	characterize/importer
# The untagged pass runs the tests that only the build without the testhooks tag has, and these besides: with them, the
# files only that build compiles are exercised, as scripts/release-mutants.sh proves. TestEphemeralKey builds its capture
# and trace through capture's and record's release hooks, and sanitizes them under the release bounds; TestTraceLogsDropped
# meets sanitize's release decode budget; TestVersion reads the version a release binary reports.
RELEASEALSO := TestEphemeralKey|TestTraceLogsDropped|TestVersion
# COUNT=1 runs every test again; without it a test whose package and inputs are unchanged keeps Go's cached result.
COUNT       ?=
TESTFLAGS    = $(if $(COUNT),-count=$(COUNT))
PKG         ?= ./...
# The version stamp, read from git when a target uses it; empty outside a work tree, which leaves the version to Go's
# build information.
VERSION      = $(shell scripts/version.sh 2>/dev/null)
GATECHECK    = $(GO) run ./internal/dev/gatecheck $(if $(SUITE),-suite $(SUITE))
# JSONDIR=<dir> keeps the events of a gate, test-release or race run there, as go test -json, one file for each; the run prints
# what go test does.
KEEP         = $(if $(JSONDIR),tee '$(JSONDIR)/$(1).json' |)
KEPT         = $(if $(JSONDIR),| tee '$(JSONDIR)/$(1).json' | $(GO) run ./internal/dev/gatecheck -print)
# The unix systems make cross builds and vets for, and the tag sets it vets: both, or testhooks alone, as CI's build jobs
# do, since lint vets the untagged set on linux and it differs from the tagged one only in the release files.
CROSS_OS    ?= linux darwin freebsd netbsd openbsd
CROSSVET    ?= both

.PHONY: all build check test test-release race fuzz fmt lint cross spdx gate public-documents container clean help

all: build

## check: lint, spdx, test and race
check: lint spdx test race

## build: the roost binary, ./roost, stamped with its version (plain go build falls back to Go's VCS stamp)
build:
	$(GO) build -ldflags '-X main.stamped=$(VERSION)' -o roost ./cmd/roost

## test: run all tests with the testhooks build tag, then test-release. It trusts Go's test cache, which cannot see files
## outside the module, subprocesses or the network: COUNT=1 bypasses it, as make gate does. PKG=./capture/... narrows it
test:
	$(GO) test -tags testhooks -timeout 20m $(TESTFLAGS) $(PKG)
	@$(MAKE) --no-print-directory test-release

## test-release: the tests that only the build without the testhooks tag has, and those RELEASEALSO names, as the release
## build is compiled; PKG narrows it
test-release:
	$(if $(JSONDIR),@mkdir -p '$(JSONDIR)')
	@set -o pipefail; tests() { $(GO) test "$$@" -list '^(Test|Fuzz)' $(PKG) | \
		awk '/^(Test|Fuzz)/ { t[++n] = $$1 } /^ok/ { for (i = 1; i <= n; i++) print $$2, t[i]; n = 0 }' | sort; }; \
	hooks=$$(tests -tags testhooks) && release=$$(tests) || { echo 'test-release: cannot list the tests'; exit 1; }; \
	if [ '$(PKG)' = ./... ]; then for t in $(subst |, ,$(RELEASEALSO)); do grep -q " $$t$$" <<<"$$release" || \
		{ echo "test-release: RELEASEALSO names $$t, which is no test"; exit 1; }; done; fi; \
	only=$$(comm -13 <(echo "$$hooks") <(echo "$$release") | cut -d' ' -f2 | sort -u | paste -sd'|'); \
	set -x; $(GO) test $(if $(JSONDIR),-json) -timeout 20m $(TESTFLAGS) -run "^($$only$${only:+|}$(RELEASEALSO))\$$" $(PKG) \
		$(call KEPT,release)

## race: tests under the race detector, with the testhooks build tag, of every package but those RACESKIP names; PKG
## narrows it
race:
	$(if $(JSONDIR),@mkdir -p '$(JSONDIR)')
	@set -o pipefail; pkgs=$$($(GO) list $(PKG) | grep -vxF "$$(printf 'github.com/sineferro/roost/%s\n' $(RACESKIP))") || \
		{ echo 'race: no package to run'; exit 1; }; \
	set -x; $(GO) test $(if $(JSONDIR),-json) -tags testhooks -race -timeout 40m $(TESTFLAGS) $$pkgs $(call KEPT,race)

## gate: the gate before a merge: every test with the testhooks tag, never cached, and every case of testing/gates.txt
## judged from that run. SUITE=<name> runs that suite's packages and judges its cases alone
gate:
	$(if $(JSONDIR),@mkdir -p '$(JSONDIR)')
	@set -o pipefail; pkgs=./...; \
	$(if $(SUITE),pkgs=$$($(GATECHECK) -packages $(GATES)) || exit 2;) \
	$(GO) test -json -tags testhooks -count=1 -timeout 20m $$pkgs | $(call KEEP,gate) $(GATECHECK) $(GATES)

## fuzz: run each fuzz target, with the testhooks build tag, for FUZZTIME (default 30s); CI runs only their seed
## corpora, as tests. PKG narrows it
fuzz:
	@failed=""; pkgs=$$($(GO) list $(PKG)) || exit 1; for pkg in $$pkgs; do \
		list=$$($(GO) test -tags testhooks -list '^Fuzz' $$pkg) || { echo "fuzz: cannot list $$pkg"; exit 1; }; \
		for target in $$(grep '^Fuzz' <<<"$$list" || true); do \
			echo "$$pkg $$target"; \
			$(GO) test -tags testhooks -run '^$$' -fuzz "^$$target$$" -fuzztime $(FUZZTIME) $$pkg || \
				failed="$$failed $$pkg.$$target"; \
		done; \
	done; \
	if [ -n "$$failed" ]; then echo "fuzz failures:$$failed"; exit 1; fi

## fmt: rewrite files with the configured formatters (gofmt)
fmt:
	$(GO) run $(GOLANGCI) fmt

## lint: golangci-lint (.golangci.yml), over the files of both builds
lint:
	$(GO) run $(GOLANGCI) run
	$(GO) run $(GOLANGCI) run --build-tags testhooks

## cross: every package builds and vets, tests included, on each unix the code targets (CROSS_OS, all of them by default;
## CI's build jobs name one each), in both tag sets (CROSSVET=testhooks vets the tagged set alone). One architecture
## serves: no file is constrained by architecture, and the release binary is built for each in CI
cross:
	@set -e; for os in $(CROSS_OS); do for tags in '' testhooks; do \
		echo "cross: $$os $$tags"; export GOOS=$$os GOARCH=amd64; \
		$(GO) build -tags "$$tags" ./...; \
		if [ '$(CROSSVET)' = both ] || [ -n "$$tags" ]; then $(GO) vet -tags "$$tags" ./...; fi; \
	done; done

## spdx: every .go file carries the BSD-3-Clause SPDX header
spdx:
	scripts/check-spdx.sh

## public-documents: rebuild the pinned public documents from an unpacked DMTF Redfish publication, DSP8010=<dir>,
## keeping the file's header; the checksum the tests pin then changes with it (SHA256SUM='shasum -a 256' on macOS)
public-documents:
	@test -d '$(DSP8010)/json-schema' && test -d '$(DSP8010)/registries' || { echo 'set DSP8010'; exit 1; }
	set -o pipefail; { grep '^#' $(PUBDOCS); $(SHA256SUM) '$(DSP8010)'/json-schema/*.json '$(DSP8010)'/registries/*.json | \
		cut -d' ' -f1 | LC_ALL=C sort -u; } > $(PUBDOCS).new && mv $(PUBDOCS).new $(PUBDOCS)

## container: an image of this work tree for this machine's architecture, as roost:local. ENGINE=nerdctl replaces docker
container:
	GOOS=linux CGO_ENABLED=0 $(GO) build -trimpath -ldflags '-X main.stamped=$(VERSION)' \
		-o dist/roost-linux-$$($(GO) env GOARCH) ./cmd/roost
	scripts/licenses.sh > dist/LICENSES.txt
	$(ENGINE) build --build-arg VERSION='$(VERSION)' -t roost:local .

## clean: remove the built binary and the test cache
clean:
	rm -f roost
	rm -rf dist
	$(GO) clean -testcache

## help: list targets
help:
	@grep -E '^## ' $(MAKEFILE_LIST) | sed 's/^## //'
