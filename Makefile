# What CI runs (.github/workflows), and more. Plain `make` only builds, as CodeQL's autobuild runs it; `make check` runs all
# that CI does but what needs a container.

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
# what they hold is internal/clone's memo, which runs under it. capture/e2e: the capture's goroutines only hand off by
# channel or cancel, and capture's own tests abandon a run in flight under the detector. sanitize/e2e: the sanitizer is single-threaded but for the trace writer, which internal/trace keeps under it.
# characterize, characterize/e2e and start/importer start none; program/commands races the interrupt that ends a
# scaffold.
RACESKIP    := testing/fixtures platform platform/profile capture/e2e sanitize/e2e characterize characterize/e2e \
	start/importer
# The packages whose tests take longest. gate and race give them first, as go test starts packages in the order it is given:
# one that starts last runs on alone, with processors idle beside it.
LONGEST     := sanitize/e2e capture/e2e internal/record/e2e sanitize characterize cmd/roost testing/fixtures
ALLPKGS     := $(addprefix ./,$(LONGEST)) ./...
# The untagged pass runs the tests that only the build without the testhooks tag has, and these besides, so that each file only
# that build compiles is used by a test. scripts/release-mutants.sh, run by hand, breaks each in a way or more and sees that the
# pass fails; what it does not try, the pass may miss. TestEphemeralKey builds its capture and trace through capture's and
# record's release hooks, and sanitizes them under the release bounds; TestTraceLogsDropped meets sanitize's release decode
# budget; TestVersion reads the version a release binary reports; TestRootLinksUnderTheCapturesCaps imports captures under the
# release limits; TestStated reads stated rows under theirs; TestSkewInDurations reads a machine file;
# TestRowsByKey shows a document by SNMP.
RELEASEALSO := TestEphemeralKey|TestTraceLogsDropped|TestVersion|TestRootLinksUnderTheCapturesCaps|TestStated|TestSkewInDurations|TestRowsByKey
# For go list: the files of a package's tests.
TESTFILES   := {{range .TestGoFiles}}{{$$.Dir}}/{{.}} {{end}}{{range .XTestGoFiles}}{{$$.Dir}}/{{.}} {{end}}
# COUNT=1 runs every test again; without it a test whose package and inputs are unchanged keeps Go's cached result.
COUNT       ?=
TESTFLAGS    = $(if $(COUNT),-count=$(COUNT))
PKG         ?= ./...
# The version stamp, read from git when a target uses it; empty where neither git nor the archive says it, which leaves the
# version to Go's build information.
VERSION      = $(shell scripts/version.sh 2>/dev/null)
GATECHECK    = $(GO) run ./internal/dev/gatecheck $(if $(SUITE),-suite $(SUITE))
# JSONDIR=<dir> keeps the events of a gate, test, test-release or race run there, as go test -json, one file for each; the
# run prints what go test does.
KEEP         = $(if $(JSONDIR),tee '$(JSONDIR)/$(1).json' |)
KEPT         = $(if $(JSONDIR),| tee '$(JSONDIR)/$(1).json' | $(GO) run ./internal/dev/gatecheck -print)
# The unix systems make cross builds and vets for, and the tag sets it vets: both, or testhooks alone, as CI
# does, since lint vets the untagged set on linux and it differs from the tagged one only in the release files.
CROSS_OS    ?= linux darwin freebsd netbsd openbsd
CROSSVET    ?= both
# What a release has a binary for, and CI builds.
PLATFORMS   ?= linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 freebsd/amd64 netbsd/amd64 openbsd/amd64
# What make profile runs, and where it puts the CPU profiles. PROFILE_BENCH=<packages> also profiles the benchmarks of those.
PROFILE       ?= ./...
PROFILE_BENCH ?=
PROFILEDIR    ?= local/profile

.PHONY: all build check test test-release race fuzz fmt lint lint-config cross gate dist release-tag licenses test-container \
	test-image-names verdict public-documents container clean help

all: build

## check: all that CI runs but what needs a container, with no test result from the cache
check: COUNT := 1
# So that dist takes a work tree with changes, whose version ends in -dirty.
check: export STAMP = $(VERSION)
check: lint lint-config test-image-names gate test-release race cross dist licenses
	@echo 'check: passed. CI also runs, and this did not:'
	@echo '  make test-container  needs docker, or nerdctl by ENGINE=nerdctl. CI runs it on arm64 too'
	@echo '  make release-tag     only the commit of a release passes it, so release.yml runs it'
	@echo '  make profile         measures where the CPU time of the tests goes, and judges nothing'
	@echo '  integration.yml      needs checkouts: scripts/check-tyto.sh, check-parliament.sh, check-updraft.sh'

## build: the roost binary, ./roost, stamped with its version (plain go build falls back to Go's VCS stamp)
build:
	$(GO) build -ldflags '-X main.stamped=$(VERSION)' -o roost ./cmd/roost

# go test takes the profile of one package at a time. Each is named after its package, with __ for each slash.
## profile: a CPU profile of the tests of each package, and of the benchmarks of PROFILE_BENCH, into local/profile
.PHONY: profile
profile:
	@mkdir -p $(PROFILEDIR)/tests $(PROFILEDIR)/benchmarks; \
	module=$$($(GO) list -m) || exit 1; failed=""; \
	take() { kind=$$1; pkg=$$2; shift 2; name=$${pkg#"$$module"}; name=$${name#/}; name=$${name:-$${module##*/}}; \
		$(GO) test -tags testhooks -timeout 20m -count=1 "$$@" \
			-cpuprofile $(PROFILEDIR)/$$kind/$${name//\//__}.pb.gz -o $(PROFILEDIR)/test.bin $$pkg || \
			failed="$$failed $$pkg"; }; \
	tested=$$($(GO) list -tags testhooks -f '{{if or .TestGoFiles .XTestGoFiles}}{{.ImportPath}}{{end}}' $(PROFILE)) || exit 1; \
	for pkg in $$tested; do take tests $$pkg; done; \
	if [ -n "$(PROFILE_BENCH)" ]; then \
		measured=$$($(GO) list $(PROFILE_BENCH)) || exit 1; \
		for pkg in $$measured; do take benchmarks $$pkg -run '^$$' -bench .; done; \
	fi; \
	if [ -n "$$failed" ]; then echo "profile: failed:$$failed"; exit 1; fi

## test: run all tests with the testhooks build tag, then test-release. It trusts Go's test cache, which cannot see files
## outside the module, subprocesses or the network: COUNT=1 bypasses it, as make gate does. PKG=./capture/... narrows it
test:
	$(if $(JSONDIR),@mkdir -p '$(JSONDIR)')
	@set -o pipefail; set -x; $(GO) test $(if $(JSONDIR),-json) -tags testhooks -timeout 20m $(TESTFLAGS) $(PKG) $(call KEPT,test)
	@$(MAKE) --no-print-directory test-release

## test-release: the tests that only the build without the testhooks tag has, and those RELEASEALSO names, as the release
## build is compiled. It builds the packages that have such a test; lint checks that the others' build. PKG narrows it
test-release:
	$(if $(JSONDIR),@mkdir -p '$(JSONDIR)')
	@set -o pipefail; tests() { local files; files=$$($(GO) list "$$@" -f '$(TESTFILES)' $(PKG)) || return 1; \
		awk 'match($$0, /^func (Test|Fuzz)([^a-z(][A-Za-z0-9_]*)?\(/) && !/^func TestMain\(/ { \
			dir = FILENAME; sub(/\/[^\/]*$$/, "", dir); print dir, substr($$0, 6, RLENGTH - 6) }' /dev/null $$files | sort; }; \
	hooks=$$(tests -tags testhooks) && release=$$(tests) || { echo 'test-release: cannot list the tests'; exit 1; }; \
	if [ '$(PKG)' = ./... ]; then for t in $(subst |, ,$(RELEASEALSO)); do grep -q " $$t$$" <<<"$$release" || \
		{ echo "test-release: RELEASEALSO names $$t, which is no test"; exit 1; }; done; fi; \
	only=$$(comm -13 <(echo "$$hooks") <(echo "$$release") | cut -d' ' -f2 | sort -u | paste -sd'|'); \
	run="$$only$${only:+|}$(RELEASEALSO)"; pkgs=$$(grep -E " ($$run)$$" <<<"$$release" | cut -d' ' -f1 | sort -u); \
	[ -n "$$pkgs" ] || { echo 'test-release: no test to run'; exit 0; }; \
	set -x; $(GO) test $(if $(JSONDIR),-json) -timeout 20m $(TESTFLAGS) -run "^($$run)\$$" $$pkgs $(call KEPT,release)

## race: tests under the race detector, with the testhooks build tag, of every package but those RACESKIP names; PKG
## narrows it
race:
	$(if $(JSONDIR),@mkdir -p '$(JSONDIR)')
	@set -o pipefail; pkgs=$$($(GO) list $(PKG:./...=$(ALLPKGS)) | grep -vxF "$$(printf 'github.com/sineferro/roost/%s\n' $(RACESKIP))") || \
		{ echo 'race: no package to run'; exit 1; }; \
	set -x; $(GO) test $(if $(JSONDIR),-json) -tags testhooks -race -timeout 40m $(TESTFLAGS) $$pkgs $(call KEPT,race)

## gate: the gate before a merge: every test with the testhooks tag, never cached, and every case of testing/gates.txt
## judged from that run. SUITE=<name> runs that suite's packages and judges its cases alone
gate:
	$(if $(JSONDIR),@mkdir -p '$(JSONDIR)')
	@set -o pipefail; pkgs='$(ALLPKGS)'; \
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
# Its cache is kept in Go's own directory, which CI brings back from an earlier run.
lint: export GOLANGCI_LINT_CACHE ?= $(shell $(GO) env GOCACHE)/golangci-lint
lint:
	$(GO) run $(GOLANGCI) run
	$(GO) run $(GOLANGCI) run --build-tags testhooks

## lint-config: the configuration of golangci-lint has only what its schema knows. It needs the network
lint-config:
	$(GO) run $(GOLANGCI) config verify

## cross: every package builds and vets, tests included, on each unix the code targets (CROSS_OS, all of them by
## default; CI leaves out Linux, which the tests and lint build), in both tag sets (CROSSVET=testhooks vets the tagged set
## alone). One architecture serves: no file is constrained by architecture, and the release binary is built for each in CI
cross:
	@set -e; for os in $(CROSS_OS); do for tags in '' testhooks; do \
		echo "cross: $$os $$tags"; export GOOS=$$os GOARCH=amd64; \
		$(GO) build -tags "$$tags" ./...; \
		if [ '$(CROSSVET)' = both ] || [ -n "$$tags" ]; then $(GO) vet -tags "$$tags" ./...; fi; \
	done; done

## dist: the release binary, which has no test hooks, for each of PLATFORMS, into dist, each checked. STAMP is the version that
## the source has to have, as a release says it. Without it the source has to be without changes
dist:
	@set -e; version=$$(scripts/version.sh); want=$${STAMP:-$${version%-dirty}}; \
	[ "$$version" = "$$want" ] || { echo "dist: the source is $$version, and not $$want"; exit 1; }; \
	release=$$($(GO) tool -n release); \
	for p in $(PLATFORMS); do bin=dist/roost-$${p%/*}-$${p#*/}; echo "dist: $$bin $$version"; \
		GOOS=$${p%/*} GOARCH=$${p#*/} CGO_ENABLED=0 GOFLAGS='' GOWORK=off $(GO) build -trimpath \
			-ldflags "-X main.stamped=$$version" -o "$$bin" ./cmd/roost; \
		"$$release" check "$$bin" "$$version"; \
		scripts/check-mark.sh "$$bin"; \
	done

## release-tag: a binary that make dist has built names its module by the tag in STAMP, and so does what it writes
release-tag:
	@set -e; for p in $(PLATFORMS); do bin=dist/roost-$${p%/*}-$${p#*/}; \
		code=$$($(GO) version -m "$$bin" | awk '$$1 == "mod" { print $$3 }'); \
		[ "$$code" = "$${STAMP%-*}" ] || { echo "$$bin names its module $$code, not $${STAMP%-*}"; exit 1; }; \
	done

## licenses: the licenses of what the release binaries hold, into dist
licenses:
	mkdir -p dist
	$(GO) tool release licenses ./cmd/roost > dist/LICENSES.txt

## test-container: the image of a release, built from what make dist licenses left in dist, runs. It is pushed nowhere.
## ENGINE=nerdctl replaces docker
test-container:
	$(ENGINE) build --build-arg VERSION=local -t local:roost .
	@set -e; want=$$(dist/roost-linux-$$($(GO) env GOARCH) version); \
		ENGINE='$(ENGINE)' scripts/check-container.sh local:roost "$${want%%$$'\n'*}"

## test-image-names: the script that says which release the image tag latest is of
test-image-names:
	scripts/test-image-names.sh

## verdict: fail unless each word of RESULTS is success. The job "ci" judges the other jobs so
verdict:
	@[ -n "$$RESULTS" ] || { echo 'verdict: RESULTS is empty'; exit 1; }
	@for r in $$RESULTS; do [ "$$r" = success ] || { echo "a run ended $$r"; exit 1; }; done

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
	$(GO) tool release licenses ./cmd/roost > dist/LICENSES.txt
	$(ENGINE) build --build-arg VERSION='$(VERSION)' -t roost:local .

## clean: remove the built binary and the test cache
clean:
	rm -f roost
	rm -rf dist
	$(GO) clean -testcache

## help: list targets
help:
	@grep -E '^## ' $(MAKEFILE_LIST) | sed 's/^## //'
