// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/format/marker"
	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/internal/rules"
	"github.com/sineferro/roost/internal/scan"
	"github.com/sineferro/roost/program/exit"
)

// Output is a sanitized output and what it is verified with, each path but In's empty for none.
type Output struct {
	// In is a capture directory or directory of IPMI dumps or of in-band output.
	In string
	// Roost is the roost whose sanitizer directory holds the rule files the output was made with.
	Roost string
	// Rules name the rule files past base; none are those the report beside the output lists.
	Rules []string
	// Denylist and Waivers are a file of words to report and one of findings to pass.
	Denylist, Waivers string
	// MaxInput and MaxBody are ceilings as Settings has them.
	MaxInput, MaxBody int64
}

// Finding is one unwaived finding of a residual scan: the file, relative to the output's directory, the place in it as
// a report shows one, and what found it.
type Finding struct {
	File, Pointer, Matcher string
	// Unlisted says that no report lists the pseudonyms written, and that it is a GUID, or a MAC address in the form of one in a
	// schema or a registry.
	Unlisted bool
}

func (f Finding) String() string {
	s := fmt.Sprintf("finding in %q at %q", f.File, f.Pointer)
	switch {
	case f.Unlisted && f.Matcher == scan.Hex:
		s += ": a GUID, which the report would tell from an original"
	case f.Unlisted:
		s += ": an address in a pseudonym's form, which the report would tell from an original"
	}
	return s
}

// Verdict is what a verify found, as far as it came.
type Verdict struct {
	// Unreported says that no report stands beside the output, so no rule file was held to its digest. It is set only for
	// an output that verify could scan.
	Unreported bool
	Findings   []Finding
	// Unproved are the MAC addresses in the form of a pseudonym that nothing beside the output says are ones, as no report lists
	// those the run wrote. They are no findings, and an original with the same fourth octet is among them if one is left. One in
	// a schema or a registry is a finding, and so is a GUID anywhere, as no form of its own makes it likely to be a pseudonym.
	Unproved []Finding
	// Unstamped says that the output is a capture with neither the marker nor the sanitizer's stamp.
	Unstamped bool
	// Set are the variables, by name, that hold a value which is no stand-in of a run's: a fill gave them. The map beside the
	// output says so, and they are no findings.
	Set []string
	// Base is the version of the built-in rule file that the report says the output was made with, 0 without a report, and
	// BuildBase that of this build. No output is refused for their difference.
	Base, BuildBase int
}

// VerifyOutput runs the residual scan alone on o, as a run scans what it writes, and writes nothing. Its error's kind is
// exit.Findings for a finding and exit.Usage for input it cannot use or a scan that ctx stopped, whose error it wraps.
func VerifyOutput(ctx context.Context, o Output) (v Verdict, err error) {
	// A panic says no more than that the run failed.
	defer func() {
		if recover() != nil {
			err = refusal(exit.Internal, "internal error")
		}
	}()
	step("verify", o.In)
	if o.In == "" {
		return v, ErrNoInput
	}
	deny, waivers, err := lists(o.Denylist, o.Waivers)
	if err != nil {
		return v, err
	}
	lim, err := ceilings(o.MaxInput, o.MaxBody)
	if err != nil {
		return v, err
	}
	given, set, err := givenBeside(o.In)
	if err != nil {
		return v, err
	}
	v.Set = set
	rec, found, err := recordedBeside(o.In, given)
	if errors.Is(err, ErrReportVersion) || errors.Is(err, ErrScheme) {
		return v, &exit.Error{Kind: exit.Usage, Err: err}
	}
	if err != nil {
		return v, exit.Usagef("the report beside --in is not usable")
	}
	names := o.Rules
	if len(names) == 0 && found {
		for _, f := range rec.rules[1:] {
			names = append(names, f.Name)
		}
	}
	rs, err := ruleSet(names, o.Roost)
	if err != nil {
		return v, err
	}
	if found {
		if err := heldTo(rs, rec.rules); err != nil {
			return v, err
		}
	}
	v.BuildBase = rs.Files()[0].Version
	if found {
		v.Base = rec.rules[0].Version
	}
	inR, err := resolve(o.In)
	if err != nil {
		return v, exit.Usagef("--in is not usable")
	}
	frm, err := detect(inR)
	if err != nil {
		return v, exit.Usagef("--in is no capture directory, IPMI directory or directory of in-band output")
	}
	unstamped := false
	if frm == formCapture {
		z, read := stampOf(inR)
		if z != nil && z.Pseudonyms.Scheme > identity.Scheme {
			return v, &exit.Error{Kind: exit.Usage, Err: laterScheme("capture")}
		}
		unstamped = read && z == nil && !holdsMarker(inR)
	}
	v.Unreported = !found
	guids := listedPseudonyms(rec.guids)
	if guids == nil && found {
		guids = map[string]bool{} // a run of before they were listed wrote none that the scan would report
	}
	res, err := verifyScan(ctx, frm, inR, lim, rs, scanOptions{deny: deny, waivers: waivers, given: given,
		macs: listedPseudonyms(rec.macs), guids: guids, logins: writtenLogins(rec.urls)})
	if err := stopped(ctx); err != nil {
		return v, err
	}
	if errors.Is(err, errTooFindings) {
		return v, exit.Usagef("the input holds too many residual findings")
	}
	if errors.Is(err, capdir.ErrLimit) {
		return v, exit.Usagef("the input passes a limit")
	}
	var e *exit.Error
	if errors.As(err, &e) {
		return v, err
	}
	if words := marker.LaterWords(err); words != "" {
		return v, exit.Usagef("the input is not an output it can scan%s", words)
	}
	if err != nil {
		return v, exit.Usagef("the input is not an output it can scan; a later release may have written it")
	}
	v.Findings, v.Unproved = res.open()
	for _, f := range v.Unproved {
		if f.Matcher == scan.Hex {
			f.Unlisted = true
			v.Findings = append(v.Findings, f)
		}
	}
	v.Unproved = slices.DeleteFunc(v.Unproved, func(f Finding) bool { return f.Matcher == scan.Hex })
	v.Unstamped = unstamped
	if n := len(v.Findings); n > 0 {
		return v, &exit.Error{Kind: exit.Findings, Err: fmt.Errorf("%d residual findings", n)}
	}
	return v, nil
}

// stampOf is the sanitizer's stamp of the capture directory at dir, nil for none, and whether its capture.json could be read.
func stampOf(dir string) (z *capdir.Sanitized, read bool) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, false
	}
	defer root.Close()
	c, err := capdir.ReadCapture(root)
	return c.Sanitized, err == nil
}

// holdsMarker says whether the directory at dir has the marker, or may have it.
func holdsMarker(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, marker.Name))
	return !errors.Is(err, fs.ErrNotExist)
}

// open are the findings that no waiver waives, and apart from them the addresses that may be pseudonyms.
func (r *scanResult) open() (found, unproved []Finding) {
	for _, f := range r.findings {
		out := Finding{File: f.File, Pointer: f.Pointer, Matcher: f.Matcher, Unlisted: f.Kind == kindUnlisted}
		switch {
		case f.Waived:
		case f.Kind == kindUnproved:
			unproved = append(unproved, out)
		default:
			found = append(found, out)
		}
	}
	return found, unproved
}

// verifyScan scans an output of form frm as sanitize scans what it writes.
func verifyScan(ctx context.Context, frm form, inR string, lim limits, set *rules.Set,
	opts scanOptions) (*scanResult, error) {
	if frm == formCapture {
		return scanTree(ctx, inR, lim, "output", set, opts)
	}
	if frm == formInband {
		if err := onlyInband(inR); err != nil {
			return nil, err
		}
		files, _, err := readInband(inR, nil)
		if err != nil {
			return nil, err
		}
		return scanInband(ctx, files, set, opts)
	}
	files, _, err := readIPMI(inR)
	if err != nil {
		return nil, err
	}
	return scanIPMI(files, opts)
}
