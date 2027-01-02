#!/usr/bin/env bash
# SPDX-License-Identifier: BSD-3-Clause
#
# Builds and vets the updraft whose source is at DIR on the roost this script lies in, by a workspace outside both, and runs
# the tests of its packages that import roost, so that a change here that breaks updraft shows here. Those include the ones
# that hold its pages to what its examples print.
set -euo pipefail
shopt -s inherit_errexit
if [ $# -ne 1 ]; then
	echo "usage: check-updraft.sh DIR" >&2
	exit 2
fi
roost=$(cd "$(dirname "$0")/.." && pwd -P)
[[ -z ${JSONDIR:-} ]] || { mkdir -p "$JSONDIR" && JSONDIR=$(cd "$JSONDIR" && pwd); }
# Where JSONDIR is set, the events of the tests go there too, as go test -json, for their times.
tests() {
  if [[ -z ${JSONDIR:-} ]]; then "${GO:-go}" test "$@"; return; fi
  "${GO:-go}" test -json "$@" | tee "$JSONDIR/updraft.json" |
    jq -j '.Output // empty | select(test("^ *(=== |--- PASS)|^PASS\n") | not)'
}
cd "$1"
if [ "$(GOWORK=off go list -m)" != github.com/sineferro/updraft ]; then
	echo "check-updraft.sh: $1 is not updraft's source" >&2
	exit 2
fi

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export GOWORK=$work/go.work
(cd "$work" && go work init "$roost" "$OLDPWD")
go build ./...
go vet ./...
packages=$(go list -f '{{.ImportPath}} {{join .Imports " "}} {{join .TestImports " "}} {{join .XTestImports " "}}' ./... |
	awk '/ github\.com\/sineferro\/roost\// { print $1 }')
[ -n "$packages" ] || { echo "check-updraft.sh: no package of this updraft imports roost" >&2; exit 1; }
# shellcheck disable=SC2086 # one word for each package
tests -count=1 -timeout 20m $packages
