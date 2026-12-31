// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"syscall"

	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/internal/rules"
	"github.com/sineferro/roost/program/exit"
)

// maxReport bounds what is read of a report, for the rule files it lists. The list comes after the findings, which
// the read streams past, so the bound is what a run writes: at most maxFindings findings, each well under a KiB as
// the report holds it.
const maxReport = maxFindings << 10

// maxRecorded is base and the most files a run may name.
const maxRecorded = 17

// The versions of the report that a run writes and a verify reads. They differ in no member: the later one has a build of before
// GUIDs were listed say that a later release wrote the report, where it would take a listed pseudonym for an original.
const (
	plainReport   = 2
	reportVersion = 3
)

// ErrReportVersion is the refusal of a report of a version past those this build reads.
var ErrReportVersion = errors.New("the report beside --in is of a version that this build does not read; a later release may")

// ErrScheme is the refusal of a report or a stamp whose pseudonyms were drawn by a scheme past this build's.
var ErrScheme = errors.New("pseudonyms were drawn by a scheme that this build does not have; a later release may")

// laterScheme is ErrScheme for what gives the scheme.
func laterScheme(what string) error { return fmt.Errorf("the %s's %w", what, ErrScheme) }

var (
	errReport = errors.New("the report is not usable")
	hexSum    = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// recorded is what the report beside an output tells a verify of it: the rule files, base first, the digits of the
// pseudonyms written for MAC addresses and for GUIDs, each nil in a report of before they were listed, and how the pseudonyms
// were drawn.
type recorded struct {
	version int
	rules   []rules.Info
	macs    []string
	guids   []string
	urls    []string
	draw    identity.Draw
}

// recordedBeside is what the report beside the output at in tells, where a fill gave the values given, and whether there is one.
// An output made with its report elsewhere has none beside it.
func recordedBeside(in string, given filledValues) (recorded, bool, error) {
	abs, err := filepath.Abs(in)
	if err != nil {
		return recorded{}, false, errReport
	}
	f, err := os.OpenFile(abs+reportSuffix, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return recorded{}, false, nil
	}
	if err != nil {
		return recorded{}, false, errReport
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		return recorded{}, false, errReport
	}
	rec, err := readRecorded(io.LimitReader(f, maxReport), given)
	return rec, err == nil, err
}

// readRecorded is what the report r holds, if it lists it as a run does.
func readRecorded(r io.Reader, given filledValues) (recorded, error) {
	rec, err := listed(json.NewDecoder(r))
	if err == nil && rec.version > reportVersion {
		return recorded{}, ErrReportVersion
	}
	if err == nil && rec.draw.Scheme > identity.Scheme {
		return recorded{}, laterScheme("report")
	}
	if err != nil || rec.version < plainReport || !plausible(rec.rules) ||
		!drawnBy(drawnMAC, rec.macs, given) || !drawnBy(drawnGUID, rec.guids, nil) ||
		len(rec.urls) > maxValues {
		return recorded{}, errReport
	}
	return rec, nil
}

// drawnBy says whether a report's list of pseudonyms is one that a run writes, each of a form or given.
func drawnBy(form *regexp.Regexp, list []string, given filledValues) bool {
	return len(list) <= maxValues &&
		!slices.ContainsFunc(list, func(p string) bool { return !form.MatchString(p) && !given.is(p) })
}

// listed is the values of the report's members that a verify reads, found without holding the members around them.
func listed(dec *json.Decoder) (recorded, error) {
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return recorded{}, errReport
	}
	var rec recorded
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return recorded{}, err
		}
		switch key {
		case "report":
			if err = dec.Decode(&rec.version); err == nil && rec.version > reportVersion {
				return rec, nil // the members of a later one may be of any shape
			}
		case "rules":
			rec.rules = nil
			err = dec.Decode(&rec.rules)
		case "macs":
			rec.macs = nil
			err = dec.Decode(&rec.macs)
		case "guids":
			err = dec.Decode(&rec.guids)
		case "urls":
			err = dec.Decode(&rec.urls)
		case "pseudonyms":
			err = dec.Decode(&rec.draw)
		default:
			err = skipValue(dec)
		}
		if err != nil {
			return recorded{}, err
		}
	}
	return rec, nil
}

// skipValue reads the next value of dec and drops it.
func skipValue(dec *json.Decoder) error {
	for depth := 0; ; {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		if d, ok := tok.(json.Delim); ok {
			if d == '{' || d == '[' {
				depth++
			} else {
				depth--
			}
		}
		if depth == 0 {
			return nil
		}
	}
}

// plausible says whether files are as a run lists them: base first, then files of valid names, each once, with a version
// and the digest of its bytes.
func plausible(files []rules.Info) bool {
	if len(files) == 0 || len(files) > maxRecorded || files[0].Name != "base" {
		return false
	}
	for i, f := range files {
		if !naming.ValidSanitizer(f.Name) || f.Version < 1 || !hexSum.MatchString(f.SHA256) ||
			slices.ContainsFunc(files[:i], func(o rules.Info) bool { return o.Name == f.Name }) {
			return false
		}
	}
	return true
}

// heldTo refuses a set whose named files are not the ones the report lists, in its order, each with the digest listed,
// naming the first file that differs. Base is not held to it: an upgrade changes base, and base cannot be named.
func heldTo(set *rules.Set, recorded []rules.Info) error {
	named, listed := set.Files()[1:], recorded[1:]
	for i := range max(len(named), len(listed)) {
		switch {
		case i >= len(named):
			return exit.Usagef("rule file %s is left out of --rules, though the report lists it", listed[i].Name)
		case i >= len(listed) || listed[i].Name != named[i].Name:
			return exit.Usagef("rule file %s is not the one the report lists there", named[i].Name)
		case listed[i].SHA256 != named[i].SHA256:
			return exit.Usagef("rule file %s differs from the one the report lists", named[i].Name)
		}
	}
	return nil
}
