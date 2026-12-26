#!/usr/bin/env bash
# SPDX-License-Identifier: BSD-3-Clause
#
# Builds and vets the parliament whose source is at DIR on the roost this script lies in, by a workspace outside both, and runs
# the tests of its packages that import roost, so that a change here that breaks parliament shows here. Left out are the two that
# ask which release of roost is built in, as one from a workspace has no version. Its tests with real nodes skip, as they need a
# tyto.
set -euo pipefail
shopt -s inherit_errexit
if [ $# -ne 1 ]; then
	echo "usage: check-parliament.sh DIR" >&2
	exit 2
fi
roost=$(cd "$(dirname "$0")/.." && pwd -P)
cd "$1"
if [ "$(GOWORK=off go list -m)" != github.com/sineferro/parliament ]; then
	echo "check-parliament.sh: $1 is not parliament's source" >&2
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
[ -n "$packages" ] || { echo "check-parliament.sh: no package of this parliament imports roost" >&2; exit 1; }
# shellcheck disable=SC2086 # one word for each package
go test -count=1 -timeout 10m -skip '^TestVersion$|^TestRun$/^nodes_of_the_same$' $packages
