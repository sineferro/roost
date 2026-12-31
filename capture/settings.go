// SPDX-License-Identifier: BSD-3-Clause

package capture

import (
	"encoding/hex"
	"math"
	"net/url"
	"strconv"
	"strings"

	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/platform/profile"
	"github.com/sineferro/roost/program/config"
	"github.com/sineferro/roost/program/exit"
)

var pass2Modes = map[string]Pass2{"default": Pass2Default, "all": Pass2All, "none": Pass2None}

// Load is a first run as the settled settings eff say, its family one of families. A refusal is a usage error, of the first
// setting in the order of Flags. The caller gives the run its credentials, output, clock and network, and how it takes a
// certificate nothing pins; eff's settings of those are not read.
func Load(eff config.Effective, families profile.Table) (*Run, error) {
	for _, rw := range settings {
		if rw.required && eff[rw.Name].Val == "" {
			return nil, exit.Usagef("--%s is required", rw.Name)
		}
	}
	run := &Run{}
	if err := run.load(eff, false); err != nil {
		return nil, err
	}
	if err := run.named(families, run.FamilyName); err != nil {
		return nil, err
	}
	return run, nil
}

// Reopen is Resume with the settled settings eff, its family one of families: the target, the leaf to pin and the caps
// raised, and nothing else given as a flag, whether Flags has it or not. It returns the settings in force too, for a log:
// those the capture's journal records, and those of eff the run takes in their place. The caller gives the run what Load's
// is given, and Check then says whether it can go on.
func Reopen(dir string, eff config.Effective, families profile.Table) (*Run, config.Effective, error) {
	for name, v := range eff {
		if rw, ok := rowOf(name); v.From == "flag" && (!ok || rw.resume == resumeRefused) {
			return nil, nil, exit.Usagef("--%s cannot be given with --resume: the capture's first run set it", name)
		}
	}
	if eff["target"].Val == "" {
		return nil, nil, exit.Usagef("--target is required with --resume: the capture's own target")
	}
	target, err := parseTarget(eff["target"].Val)
	if err != nil {
		return nil, nil, err
	}
	run, err := Resume(dir)
	if err != nil {
		return nil, nil, err
	}
	if eff["ca"].Val != "" && run.resume.j.LeafSHA256 != "" {
		return nil, nil, exit.Usagef("ca cannot be given with --resume of a capture that holds its leaf: the leaf stays pinned")
	}
	if run.FamilyName != "" && eff["roost"].Val == "" {
		return nil, nil, exit.Usagef("--roost is needed with --resume: the capture's first run named a family")
	}
	if err = run.named(families, run.FamilyName); err != nil {
		return nil, nil, err
	}
	run.Target = target
	for _, rw := range settings {
		if v := eff[rw.Name]; rw.resume == resumeRaised && v.From == "flag" && !rw.raise(run, v.Val) {
			return nil, nil, exit.Usagef("--%s with --resume is a %s no lower than the one in force", rw.Name, rw.Type)
		}
	}
	if run.Pin, err = parseFingerprint(eff["tls-fingerprint"].Val); err != nil {
		return nil, nil, err
	}
	if run.Pin == nil && run.resume.j.LeafSHA256 != "" {
		run.Pin, _ = hex.DecodeString(run.resume.j.LeafSHA256) // the reader checked it
	}
	inForce := effective(run.resume.j.Settings)
	for name, v := range eff {
		if rw, ok := rowOf(name); v.From == "flag" || v.From != "default" && ok && rw.resume == resumeTaken {
			inForce[name] = v
		}
	}
	return run, inForce, nil
}

// named makes the run one of the family called name in t: its seeds, and the name of its relay systems. No name is no
// family.
func (r *Run) named(t profile.Table, name string) error {
	r.FamilyName = name
	if name == "" {
		return nil
	}
	if !t.Has(name) {
		return exit.Usagef("--family names no family this build or the roost has")
	}
	r.Family, r.Relay = t.Rules[name].Seeds, t.Rules[name].RelayName()
	return nil
}

// parseTarget takes https://host[:port] and nothing more; the error does not repeat it, since it
// may hold a password.
func parseTarget(s string) (*url.URL, error) {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.Path != "" || u.RawQuery != "" || u.ForceQuery ||
		u.Fragment != "" || u.User != nil || u.Opaque != "" {
		return nil, exit.Usagef("--target is https://host[:port]")
	}
	return u, nil
}

// parseFingerprint reads a SHA-256 in hex, colons allowed; empty pins nothing.
func parseFingerprint(s string) ([]byte, error) {
	if s == "" {
		return nil, nil
	}
	sum, err := hex.DecodeString(strings.ReplaceAll(s, ":", ""))
	if err != nil || len(sum) != 32 {
		return nil, exit.Usagef("--tls-fingerprint is a SHA-256 in hex")
	}
	return sum, nil
}

// maxBodyCeiling bounds --max-body: a body the run reads is held in memory whole.
const maxBodyCeiling = capdir.MaxBody

// parseSize reads a decimal count of bytes, or of KiB or MiB with that suffix.
func parseSize(s string) (int64, bool) {
	unit := int64(1)
	for _, u := range []struct {
		suffix string
		size   int64
	}{{"KiB", 1 << 10}, {"MiB", 1 << 20}} {
		if n, found := strings.CutSuffix(s, u.suffix); found {
			s, unit = n, u.size
			break
		}
	}
	if s == "" || s[0] < '0' || s[0] > '9' {
		return 0, false
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n > math.MaxInt64/unit {
		return 0, false
	}
	return n * unit, true
}
