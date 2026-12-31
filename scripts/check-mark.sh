#!/usr/bin/env bash
# SPDX-License-Identifier: BSD-3-Clause
#
# Checks that a program marks what it writes with the version of the module that Go recorded, which a program built with this
# module has too. One for another computer cannot run here, so of that nothing is checked.
# Usage: scripts/check-mark.sh PROGRAM
set -euo pipefail
bin=$1 go=${GO:-go}
info=$("$go" version -m "$bin")
code=$(awk '$1 == "mod" { print $3 }' <<<"$info")
if [ "$code" = "(devel)" ]; then code=unknown; fi
setting() { awk -v k="$1=" '$1 == "build" && index($2, k) == 1 { print substr($2, length(k) + 1) }' <<<"$info"; }
if [ "$(setting GOOS)/$(setting GOARCH)" != "$("$go" env GOHOSTOS)/$("$go" env GOHOSTARCH)" ]; then exit; fi
# An output with a finding stays marked, and one of a metrics file takes no BMC and no capture to make.
made=$(mktemp -d)
trap 'rm -r "$made"' EXIT
echo 'up{mac="02:00:5e:a1:b2:c3",nic_02005ea1b2c3="1"} 1' >"$made/metrics" # a label keeps its name, and so the address in it
run=0
said=$("$bin" record sanitize --metrics "$made/metrics" --metrics-out "$made/out" 2>&1) || run=$?
if [ $run != 1 ]; then
	echo "$bin made no marked output: exit $run: $said" >&2; exit 1
fi
if ! grep -qF -- "\"tool\":\"roost sanitize $code\"" "$made/out.UNSANITIZED"; then
	echo "$bin marks its output $(cat "$made/out.UNSANITIZED"), want version $code" >&2; exit 1
fi
