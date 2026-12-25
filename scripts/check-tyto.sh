#!/usr/bin/env bash
# SPDX-License-Identifier: BSD-3-Clause
#
# Builds and vets the tyto checked out at DIR on the roost this script lies in, by a workspace outside both, and runs the
# tests of its packages that import roost, so that a change here that breaks tyto shows here. A tyto from before it was built
# on roost has nothing to check, which passes. Left out are the tests that build without the workspace, as a release is
# built: they would try the roost that tyto requires, not this one. So is the one that holds tyto's reference to the help
# of its commands: it quotes roost's, which a release may reword without breaking anything.
set -euo pipefail
if [ $# -ne 1 ]; then
	echo "usage: check-tyto.sh DIR" >&2
	exit 2
fi
roost=$(cd "$(dirname "$0")/.." && pwd -P)
cd "$1"
if [ "$(GOWORK=off go list -m)" != github.com/sineferro/tyto ]; then
	echo "check-tyto.sh: $1 is no checkout of tyto" >&2
	exit 2
fi
used=0
git grep -qF '"github.com/sineferro/roost/' -- '*.go' || used=$?
case $used in
0) ;;
1)
	echo "this tyto does not use roost, so there is nothing to check"
	exit 0
	;;
*) exit "$used" ;;
esac

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export GOWORK=$work/go.work
(cd "$work" && go work init "$roost" "$OLDPWD")
go build ./...
go vet -tags testhooks ./...
packages=$(go list -tags testhooks \
	-f '{{.ImportPath}} {{join .Imports " "}} {{join .TestImports " "}} {{join .XTestImports " "}}' ./... |
	awk '/ github\.com\/sineferro\/roost\// { print $1 }')
# shellcheck disable=SC2086 # one word for each package
go test -tags testhooks -timeout 10m -skip '^(TestRelease|TestGoIPMI|TestReferences$)' $packages
