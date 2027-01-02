#!/usr/bin/env bash
# SPDX-License-Identifier: BSD-3-Clause
# Proves that the untagged pass, make test-release, catches a release build that misbehaves where only a release build
# can: each mutant below changes one file that only the build without the testhooks tag compiles, in a copy of the
# work tree, and the pass must fail on every one. Run it when a !testhooks file, or the pass's selection, changes.
# A mutant that no longer applies, or no longer builds, fails the script too: it must be kept in step with its file.
set -euo pipefail
root=$(git rev-parse --show-toplevel)
# The copy is of no workspace, and the release is built without one.
export GOWORK=off
tmp=$(mktemp -d "${TMPDIR:-/tmp}/release-mutants.XXXXXX")
trap 'rm -rf -- "$tmp"' EXIT
tree=$tmp/tree
mkdir "$tree"
# Only what git tracks or would track: an ignored path may hold raw output.
(cd "$root" && git ls-files -z --cached --others --exclude-standard | while IFS= read -r -d '' f; do
  [[ -e "$f" ]] && printf '%s\0' "$f"
done | tar --null -T - -cf -) | tar -C "$tree" -xf -
# The tests list the test roost through git.
git -C "$tree" init -q && git -C "$tree" add -A

# Uncached: go test's cache keys on the test binary, which a mutant reached only through a build the test makes leaves
# unchanged.
pass() { make -C "$tree" --no-print-directory test-release COUNT=1 > "$tmp/log" 2>&1; }

if ! pass; then
  cat "$tmp/log"; echo "release-mutants: the untagged pass fails with no mutant"; exit 1
fi
survived=0
# mutant NAME FILE PERL: PERL rewrites FILE, whole, and must change it.
mutant() {
  local name=$1 file=$tree/$2 prog=$3
  cp "$file" "$tmp/orig"
  perl -0777 -pi -e "$prog" "$file"
  if cmp -s "$file" "$tmp/orig"; then
    echo "release-mutants: $name: no longer applies to $2"; exit 1
  fi
  if ! (cd "$tree" && go vet "./$(dirname "$2")" > "$tmp/log" 2>&1); then
    cat "$tmp/log"; echo "release-mutants: $name: does not build"; exit 1
  fi
  if pass; then
    echo "survived: $name"; survived=1
  else
    echo "killed:   $name"
  fi
  cp "$tmp/orig" "$file"
}

mutant 'a config file sets the fixed settings' program/config/defaults.go \
  's/fileSetsDefaults = false/fileSetsDefaults = true/'
mutant 'the test rule files ship' internal/rules/testfiles_off.go \
  's/import "errors"\n.*\z/import "embed"\n\n\/\/go:embed testfiles\/*.yaml\nvar testFiles embed.FS\n/s and '\
'$_ .= "\nfunc testFile(name string) ([]byte, error) { return testFiles.ReadFile(\"testfiles\/\" + name + \".yaml\") }\n"'
mutant 'capture asks for another target' capture/hook.go \
  's/\{ return method, target \}/{ return method, target + "\/" }/'
mutant 'capture refuses every link' capture/hook.go \
  's/import \(\n/import (\n\t"net"\n\n/ and '\
's/func linkHook\(capdir.Link\) error \{ return nil \}/func linkHook(capdir.Link) error { return net.ErrClosed }/'
mutant 'capture asks without its headers' capture/hook.go \
  's/\{ return headers \}/{ return nil }/'
mutant 'sanitize decodes far less than its budget' sanitize/hook.go \
  's/\{ return maxInput \}/{ return maxInput \/ 4096 }/'
mutant 'sanitize bounds a capture far lower' sanitize/hook.go \
  's/capdir.Bounds \{ return b \}/capdir.Bounds { b.Lines \/= 4096; return b }/'
mutant 'sanitize bounds a trace far lower' sanitize/hook.go \
  's/\{ return trace.RunLimits.Cost \}/{ return trace.RunLimits.Cost \/ 4096 }/'
mutant 'record accepts no client' internal/record/hook.go \
  's/\{ return ln.Accept\(\) \}/{ return nil, net.ErrClosed }/'
mutant 'a trace write is cut short' internal/trace/hook.go \
  's/package trace\n/package trace\n\nimport "io"\n/ and '\
's/\{ return n, nil \}/{ return n \/ 2, io.ErrShortWrite }/'
mutant 'a scaffold binds one signal fewer' characterize/hook.go \
  's/\{ return maxSignals \}/{ return maxSignals - 1 }/'
mutant 'the importer refuses every capture' start/importer/hook.go \
  's/\{ return stated\(\) \}/{ return Limits{} }/'
mutant 'no stated row is read' start/quantity/hook.go \
  's/\{ return maxRows \}/{ return 0 }/'
mutant 'a journal is not written to the disk' internal/strictjson/hook.go \
  's/\{ return f.Sync\(\) \}/{ return nil }/'
mutant 'a machine file reads as empty' format/machinefile/hook.go \
  's/return parseFile\(data\)/_ = data\n\treturn reading{}, nil/'
mutant 'the capture command reaches no BMC' program/commands/capturehook.go \
  's/return tcp\n/return func(context.Context, string, string) (net.Conn, error) { return nil, net.ErrClosed }\n/'
mutant 'the version is reported wrong' program/version/hook.go \
  's/\{ return v \}/{ return v + "-x" }/'
mutant 'an SNMP view is shown by a build that fails at each read' platform/snmpview/hook.go \
  's/func readHook\(\) \{\}/func readHook() { panic(0) }/'
exit $survived
