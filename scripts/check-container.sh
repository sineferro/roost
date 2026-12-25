#!/usr/bin/env bash
# SPDX-License-Identifier: BSD-3-Clause
#
# Checks that an image runs, offline and as any user: it prints a version that starts with VERSION, and writes into a
# git work tree, which it needs the image's git for. ENGINE=nerdctl replaces docker.
set -euo pipefail
if [ $# -ne 2 ]; then
	echo "usage: check-container.sh IMAGE VERSION" >&2
	exit 2
fi
image=$1 want=$2 engine=${ENGINE:-docker}
got=$("$engine" run --rm --network none "$image" version)
if [[ $got != "$want"* ]]; then
	echo "$image prints version ${got%%$'\n'*}, want $want"; exit 1
fi
"$engine" run --rm --network none --user 65534:65534 --entrypoint sh "$image" -euc '
	cd "$(mktemp -d)" && git init -q . && echo "/out*" >.gitignore && mkdir in && echo "IP Address : 192.0.2.7" >in/lan-print
	roost capture sanitize --in in --out out 2>said || { cat said; exit 1; }'
