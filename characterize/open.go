// SPDX-License-Identifier: BSD-3-Clause

package characterize

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/format/roostdir"
	"github.com/sineferro/roost/platform"
	"github.com/sineferro/roost/platform/profile"
	"github.com/sineferro/roost/program/config"
	"github.com/sineferro/roost/program/exit"
	"github.com/sineferro/roost/sanitize"
	"github.com/sineferro/roost/start/importer"
	"github.com/sineferro/roost/start/quantity"
)

// The refusals of the aids, in fixed words that quote nothing of a capture. A roost that is not a directory is the
// roost package's own, and a capture the importer refuses is the importer's.
var (
	ErrCapture = errors.New("characterize: the capture is not one of the roost's sanitized captures")
	ErrReport  = errors.New("characterize: the capture's sanitize report is missing or does not verify")
	ErrFamily  = errors.New("characterize: the capture is of a family that is neither the roost's nor built in")
	// ErrNoFamily is of a capture that records none, as one does that was taken without --family.
	ErrNoFamily = errors.New("characterize: the capture records no family: capture tag gives it one")
	// ErrUntaggable is ErrFamily of a capture that did not complete, which capture tag refuses.
	ErrUntaggable = fmt.Errorf("%w, and it did not complete, so capture tag cannot give it one", ErrFamily)
	ErrKey        = errors.New("characterize: the capture gives no image, or relayed controller's level, that its family's " +
		"key reads")
	ErrRelays = errors.New("characterize: the capture relays a controller its image's profile does not")
	ErrTree   = errors.New("characterize: the platform tree or machine is not named as an id")
	ErrExists = errors.New("characterize: a file to write is there already")
	ErrBounds = errors.New("characterize: the files to write pass the bounds on a scaffold")
	// ErrMany is a run over every capture of a roost that holds too many for one.
	ErrMany  = errors.New("characterize: the roost holds more captures than a run over them all reads: name one with --capture")
	ErrWrite = errors.New("characterize: a file cannot be written")
	// ErrFinding is ErrReport where the verify finds a value in the capture: a leak, which refuses a run over every
	// capture as the marker does.
	ErrFinding = fmt.Errorf("%w: its verify finds a value the sanitizer should have taken out", ErrReport)
	// ErrReportVersion is ErrReport where the report is of a version past those this build reads.
	ErrReportVersion = fmt.Errorf("%w: it is of a version that this build does not read; a later release may", ErrReport)
	// ErrReportScheme is ErrReport where the report, or the capture's stamp, is of a scheme of pseudonyms past this build's.
	ErrReportScheme = fmt.Errorf("%w: its %w", ErrReport, sanitize.ErrScheme)
	ErrMarker       = errors.New("characterize: whether the capture carries the UNSANITIZED marker cannot be known")
	ErrVerify       = errors.New("characterize: the capture could not be verified")
	ErrLists        = errors.New("characterize: the denylist or waivers file is not there")
	// ErrInterrupted is a scaffold whose context ended before it wrote every file; it removed those it wrote.
	ErrInterrupted = errors.New("characterize: the scaffold was interrupted before it wrote every file")
	// ErrLeft is a scaffold that could not remove all it wrote once it failed or was interrupted; it wraps why.
	ErrLeft = errors.New("characterize: what the scaffold wrote could not all be removed")
)

// Request is what the aids are asked of: the roost, the sanitized capture of it, and for a scaffold the name of the
// platform tree to write and, optionally, of the machine.
type Request struct {
	// Roost is the roost's directory.
	Roost string
	// Capture is a sanitized capture of the roost: its name in captures/sanitized, or its directory there.
	Capture string
	// Platform and Machine name what a scaffold writes; a Machine left empty writes none.
	Platform, Machine string
	// Verified, where not nil, is told of each capture whose report verifies, and what the verify found of it.
	Verified func(capture string, v sanitize.Verdict)
	// Denylist and Waivers are the files capture verify takes as --denylist and --waivers, which the capture's report
	// is verified with; empty is none.
	Denylist, Waivers string
	// Program is the program the aids are commands of, whose commands a judgement names, and Starts says whether a start
	// would be refused, Bound where it is nil.
	Program config.Program
	Starts  Starter
}

// verifyReport is the verify of the sanitizer, which a test replaces to reach what a capture it would refuse holds.
var verifyReport = func(o sanitize.Output) (sanitize.Verdict, error) {
	return sanitize.VerifyOutput(context.Background(), o)
}

// importLimits bound the import of a capture; the importer's own where zero, which a test lowers.
var importLimits importer.Limits

// opened is a capture read: the roost it is of, its families, and what the importer made of it.
type opened struct {
	req     Request // what the capture was opened by, whose roost and denylist the captures trees list are opened by too
	roost   *roostdir.Roost
	name    string
	table   profile.Table
	store   *importer.Store
	rep     importer.Report
	sets    bound  // the sets of the roost's trees that name the capture
	misses  []miss // what the family's key cannot read of the capture, once keyRead
	keyRead bool
	shows   *shows // what the capture shows of identities, once a row names a part
	// identified are the rows that would bind the identities it shows, by tree and by place as a gap shows it, once listed.
	identified map[string]map[string]platform.StatedRow
}

func (o *opened) close() { o.roost.Close() }

// rules are the rules the capture's family states for reading its captures.
func (o *opened) rules() profile.CaptureRules { return o.table.Rules[o.store.Family()] }

// selected is the profile the capture's family gives the image the capture shows.
func (o *opened) selected() profile.Profile {
	img, _ := o.store.Image()
	p, _ := o.table.Select(profile.Key{Family: o.store.Family(), Line: img.Line, Channel: img.Channel, Version: img.Version})
	return p
}

// resources are the capture's answers as the generator reads them.
func (o *opened) resources() []quantity.Resource { return quantity.Of(o.store.Lent()) }

// open reads the capture of req as a roost holds it, after its report verifies. A capture is read only once it has no
// marker and a report that holds it to the rule files it was swept with, so what is read is what the sanitizer left.
// An aid that lists what the capture holds reads it strictly: the roost's sets must read. A body broken in a way no set
// declares is kept, to be listed or declared. A capture whose verifiedKey verified marks is not verified again.
func open(req Request, strict bool, verified map[string]bool) (o *opened, err error) {
	r, err := roostdir.Open(req.Roost)
	if err != nil {
		return nil, err
	}
	o = &opened{req: req, roost: r, shows: &shows{}, identified: map[string]map[string]platform.StatedRow{}}
	defer func() {
		if err != nil {
			r.Close()
		}
	}()
	if o.name, err = nameOf(req); err != nil {
		return nil, err
	}
	if key := verifiedKey(o.name, req.Waivers); !verified[key] {
		if err = verify(r, req, o.name); err != nil {
			return nil, err
		}
		if verified != nil {
			verified[key] = true
		}
	}
	if o.table, err = profile.Families(r.Families()); err != nil {
		return nil, err
	}
	if o.sets, err = setsNaming(r, o.name); err != nil && strict {
		return nil, err
	}
	opts := importer.Options{Families: o.table, Limits: importLimits, Defects: o.sets.faults(), Undeclared: true}
	if o.store, o.rep, err = importer.ImportRoot(r.Dir(), o.name, opts); err != nil {
		return nil, err
	}
	switch {
	case o.table.Has(o.store.Family()):
	case o.rep.Stop != capdir.StopComplete:
		return nil, ErrUntaggable
	case o.store.Family() == "":
		return nil, ErrNoFamily
	default:
		return nil, ErrFamily
	}
	return o, nil
}

// nameOf is the name of the capture a request gives, which is one of the roost's: a directory is taken for the capture it
// is only where it is one of the roost's.
func nameOf(req Request) (string, error) {
	if naming.Valid(req.Capture) {
		return req.Capture, nil
	}
	dir, err := filepath.Abs(req.Capture)
	if err != nil {
		return "", ErrCapture
	}
	base, err := filepath.Abs(filepath.Join(req.Roost, roostdir.SanitizedDir))
	if err != nil || filepath.Dir(dir) != base || !naming.Valid(filepath.Base(dir)) {
		return "", ErrCapture
	}
	return filepath.Base(dir), nil
}

// verifiedKey names a capture as it verified: by its name and the waivers file it was given, a run's denylist being one.
func verifiedKey(name, waivers string) string { return name + "\x00" + waivers }

// verify refuses a capture that carries the marker, or whose report is not beside it or does not verify.
func verify(r *roostdir.Roost, req Request, name string) error {
	at := roostdir.SanitizedDir + "/" + name
	if _, err := r.Dir().Lstat(at + "/UNSANITIZED"); err == nil {
		return importer.ErrUnsanitized
	} else if !errors.Is(err, fs.ErrNotExist) {
		return ErrMarker
	}
	switch fi, err := r.Dir().Lstat(at); {
	case errors.Is(err, fs.ErrNotExist), err == nil && !fi.IsDir():
		return ErrCapture
	case err != nil:
		return ErrCapture
	}
	if fi, err := r.Dir().Lstat(at + ".sanitize-report.json"); err != nil || !fi.Mode().IsRegular() {
		return ErrReport
	}
	abs, err := filepath.Abs(req.Roost)
	if err != nil {
		return ErrCapture
	}
	waivers := req.Waivers
	if waivers == "" {
		// Each capture was sanitized with its own waivers, so one file given for them all cannot verify them all.
		own := roostdir.WaiversDir + "/" + name + ".jsonl"
		switch fi, err := r.Dir().Lstat(own); {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil || !fi.Mode().IsRegular():
			return ErrLists
		default:
			waivers = filepath.Join(abs, filepath.FromSlash(own))
		}
	}
	return verifyAt(req, name, sanitize.Output{In: filepath.Join(abs, roostdir.SanitizedDir, name), Roost: abs,
		Denylist: req.Denylist, Waivers: waivers})
}

// verifyAt verifies the capture name, which out finds with the lists it is held to.
func verifyAt(req Request, name string, out sanitize.Output) error {
	for _, file := range []string{out.Denylist, out.Waivers} {
		if file == "" {
			continue
		}
		if fi, err := os.Stat(file); err != nil || !fi.Mode().IsRegular() {
			return ErrLists
		}
	}
	v, err := verifyReport(out)
	if err == nil && req.Verified != nil {
		req.Verified(name, v)
	}
	return verdict(err)
}

// verdict is the refusal a verify that failed is: a finding is a value the capture holds that it should not, input it
// cannot use is the capture's report refused, and anything else is a failure of the check itself.
func verdict(err error) error {
	if err == nil {
		return nil
	}
	var typed *exit.Error
	switch {
	case errors.Is(err, sanitize.ErrReportVersion):
		return ErrReportVersion
	case errors.Is(err, sanitize.ErrScheme):
		return ErrReportScheme
	case errors.As(err, &typed) && typed.Kind == exit.Findings:
		return ErrFinding
	case errors.As(err, &typed) && typed.Kind == exit.Usage:
		return ErrReport
	}
	return ErrVerify
}
