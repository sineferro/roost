// SPDX-License-Identifier: BSD-3-Clause

package capture

import (
	"encoding/hex"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"time"

	"github.com/sineferro/libhootl/files/bounded"
	"github.com/sineferro/libhootl/files/dirlock"
	"github.com/sineferro/libhootl/net/wire"
	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/format/marker"
	"github.com/sineferro/roost/internal/journal"
	"github.com/sineferro/roost/program/exit"
	"github.com/sineferro/roost/program/version"
)

// maxRuns is the most runs a capture may have: the first and 100 resumes.
const maxRuns = 101

// unresumable are the stops that end a capture for good, but for a resume's pin.
var unresumable = []capdir.Stop{capdir.StopComplete, capdir.StopAuth, capdir.StopPolicy, capdir.StopMaxLog,
	capdir.StopMaxBodies, capdir.StopMaxLine, capdir.StopPin}

// ends says whether stop, the stop of the capture's nth run, ends it for good: a resume's pin stop does
// not, so the new leaf can be named on the next resume.
func ends(stop capdir.Stop, nth int) bool {
	return slices.Contains(unresumable, stop) && (stop != capdir.StopPin || nth == 1)
}

// anotherBuild is the refusal of a capture whose tool text is not this build's, naming the build where the text is one that
// a tool writes.
func anotherBuild(text string) error {
	const refusal = "the capture was made by another build%s: resume it with that build, or capture again"
	if marker.Ours(text) {
		return exit.Usagef(refusal, ", "+text)
	}
	return exit.Usagef(refusal, "")
}

// opened is the capture a resume goes on with: the journal its settings came from, and the directory as
// Do reads it under the lock.
type opened struct {
	j  journal.Journal
	re *capdir.Resumed
}

// Resume is the run that goes on with the capture directory at dir: every setting its first run's, as
// its journal records them. Do takes the directory's lock and reads it, refusing a journal that changed
// since. The caller names the target, which must be the recorded one, gives the credentials, the clock and
// the network, and may raise the request and runtime caps and name the leaf to pin.
func Resume(dir string) (*Run, error) {
	const unresumable = "--resume names no capture that can be resumed: its %s cannot be read"
	if capdir.Unbegun(dir) {
		return nil, exit.Usagef("--resume names a directory whose run was stopped before it sent anything: it holds nothing " +
			"to resume, so capture again; it can be removed")
	}
	line, err := capdir.ReadMarker(dir)
	if err != nil {
		return nil, exit.Usagef(unresumable, "marker")
	}
	if text := marker.Text(line); !marker.Capture.Here(text) {
		return nil, anotherBuild(text)
	}
	j, err := journal.Read(dir)
	if err != nil {
		return nil, exit.Usagef(unresumable, "journal")
	}
	r, err := journaled(j.Settings)
	if err != nil {
		return nil, err
	}
	r.Out = Dir{Path: dir}
	r.resume = &opened{j: j}
	return r, nil
}

// Check makes every check a resume makes before it sends anything, under the lock, and lets the lock go, so that a
// capture that cannot be resumed is refused before credentials are asked for. Do checks it all again.
func (r *Run) Check() error {
	if err := r.anchored(); err != nil {
		return err
	}
	s := r.started()
	err := s.reopen()
	if s.lockF != nil {
		err = errors.Join(err, s.lockF.Close())
	}
	return err
}

// locked takes the lock on the capture a resume goes on with and reads it, refusing a journal other than
// the one the run's settings came from.
func (s *state) locked() error {
	dir := s.r.Out.Path
	f, err := dirlock.Lock(dir)
	if err != nil {
		return exit.Usagef("the capture is locked by another run, or cannot be opened")
	}
	s.lockF = f
	if j, err := journal.Read(dir); err != nil || !reflect.DeepEqual(j, s.r.resume.j) {
		return exit.Usagef("the capture's journal changed since the resume read it")
	}
	if s.r.resume.re, err = capdir.Check(dir, s.r.resume.j.Seq+1, s.r.Limits.MaxBody); err != nil {
		return exit.Usagef("the capture's lines and bodies cannot be read back as written")
	}
	return nil
}

// anchored refuses a resume whose target is not the one its capture records.
func (r *Run) anchored() error {
	if r.Target == nil || r.Target.String() != r.resume.j.Settings["target"] {
		return exit.Usagef("--target with --resume must be the capture's own target")
	}
	return nil
}

// begun starts a first run: the lock, the directory and its first journal.
func (s *state) begun() error {
	f, err := dirlock.Lock(s.r.Out.Path)
	if err != nil {
		return err
	}
	s.lockF = f
	if err := capdir.Clear(s.r.Out.Path); err != nil {
		return err
	}
	if s.w, err = capdir.Create(s.r.Out.Path, marker.Capture, s.c); err != nil {
		return err
	}
	s.w.LimitBodies(maxBodies)
	s.j = journal.Journal{Settings: s.r.journalKeys(), Sessions: []string{}, Probes: []journal.SentProbe{},
		Runs: []capdir.Run{{Start: s.start.UTC()}}}
	s.pin = s.r.Pin
	if err := journal.Write(s.r.Out.Path, s.journal()); err != nil {
		return err
	}
	killHook("journal", 0)
	return nil
}

// reopen takes up the capture a resume goes on with, refusing one that cannot be resumed, and rebuilds
// the run it goes on from. It changes nothing in the directory: takeUp does, once the live root agrees.
func (s *state) reopen() error {
	if err := s.locked(); err != nil {
		return err
	}
	j, re := s.r.resume.j, s.r.resume.re
	c := re.Capture
	switch {
	case ends(j.Stop, len(j.Runs)) || ends(c.Stop, max(1, len(c.Runs))):
		return exit.Usagef("the capture has ended, and cannot be resumed")
	case len(j.Runs) >= maxRuns:
		return exit.Usagef("the capture has been resumed %d times", maxRuns-1)
	case !marker.Capture.Here(c.Tool):
		return anotherBuild(c.Tool)
	case !version.Identified():
		return exit.Usagef("this build's version does not identify its code, so it resumes no capture")
	}
	last := len(re.Requests)
	if last != j.Seq && last != j.Seq+1 {
		return exit.Usagef("the journal is out of step with the lines")
	}
	inForce, err := journaled(j.Settings)
	if err != nil {
		return exit.Usagef("the journal's settings cannot be read")
	}
	for _, rw := range settings {
		if rw.resume == resumeRaised && rw.lower(s.r, inForce) {
			return exit.Usagef("a cap with --resume is no lower than the one in force")
		}
	}
	lim := s.r.Limits
	s.w, s.j = re.Writer, j
	s.w.LimitBodies(maxBodies)
	// The run changes its own journal, never the one it was resumed from, which Do reads again to compare.
	s.j.Runs, s.j.Probes = slices.Clone(j.Runs), slices.Clone(j.Probes)
	s.c.Start = c.Start
	s.seq, s.lastLine, s.sent = last, j.Seq, j.Requests
	s.carried = time.Duration(j.RuntimeMS) * time.Millisecond
	s.unhealthy = time.Duration(j.UnhealthyMS) * time.Millisecond
	s.fails, s.errRun, s.c.Guards, s.c.Skew = j.Backoff, j.ErrorRun, j.Guards, j.Skew
	s.undeleted, s.dropped = slices.Clone(j.Sessions), j.SessionsDropped
	// Recalled before anything is written, so the earlier runs' secrets are scrubbed wherever the resume meets them.
	s.secrets.recall(s.r.Auth.Password, j)
	if j.TLS != nil {
		s.tlsSeen, s.c.TLS = true, *j.TLS
	}
	s.pin = s.r.Pin
	if s.pin == nil && j.LeafSHA256 != "" {
		s.pin, _ = hex.DecodeString(j.LeafSHA256)
	}
	if last == j.Seq+1 {
		if err := s.advance(re.Requests); err != nil {
			return err
		}
	}
	switch {
	case s.sent >= lim.MaxRequests:
		return exit.Usagef("no request is left under --max-requests")
	case lim.MaxRuntime-s.carried <= 0:
		return exit.Usagef("no time is left under --max-runtime")
	}
	s.stale = slices.Clone(s.undeleted)
	if s.prior, err = s.byStep(re.Requests); err != nil {
		return err
	}
	for _, l := range re.Requests {
		if l.Method == "GET" && l.Status/100 == 2 && l.Error == "" && !loginless(l.URL) && l.Phase != capdir.PhaseProbe {
			s.witness = l.URL // as the run that read it had it
			break
		}
	}
	s.refusing = s.witness == "" && slices.ContainsFunc(re.Requests, func(l capdir.Request) bool {
		return l.Method == "GET" && l.Status == http.StatusUnauthorized
	})
	if err := s.rehearse(); err != nil {
		return err
	}
	prev := &s.j.Runs[len(s.j.Runs)-1]
	if prev.Stop == "" {
		prev.Stop = capdir.StopKilled
	}
	gap := s.start.Sub(j.Written)
	run := capdir.Run{Start: s.start.UTC(), StaleLogout: []string{}}
	if gap < 0 {
		run.ClockBack = true
	} else {
		run.GapMS = gap.Milliseconds()
	}
	s.j.Runs = append(s.j.Runs, run)
	s.j.Stop = ""
	return nil
}

// takeUp repairs what a kill left and writes the journal with this run in it, before the resume writes
// anything else, so a kill from then on finds the directory in step. It does so once; a first run has
// nothing to take up.
func (s *state) takeUp() error {
	if s.r.resume == nil || s.tookUp {
		return s.takeErr
	}
	s.tookUp = true
	if s.takeErr = s.r.resume.re.Repair(); s.takeErr == nil {
		s.takeErr = journal.Write(s.r.Out.Path, s.journal())
		killHook("journal", s.lastLine)
	}
	return s.takeErr
}

// anchor refuses a resume whose live root names another session collection than the one the capture
// recorded, before anything else is sent or written: the earlier runs' sessions are deleted in it.
func (s *state) anchor(root reply) {
	if s.prior == nil || s.prior.root == nil || root.resp == nil {
		return
	}
	live, _, errLive := rootLinks(root.resp.Body)
	recorded, _, errRecorded := rootLinks(s.prior.root.resp.Body)
	if errLive != nil || errRecorded != nil || live != recorded {
		s.refusal = exit.Usagef("the target's service root names another session collection than the capture's")
	}
}

// rooted reads the plan's root: the first run's root line when there is one, else root. A root past --max-body ends
// the run at the policy stop: a plan from part of it is no plan of the BMC.
func (s *state) rooted(root reply) *stop {
	root = s.planRoot(root)
	var err error
	if errors.Is(root.err, bounded.ErrTooLong) {
		return stopped(capdir.StopPolicy)
	}
	if s.collection, s.systems, err = rootLinks(root.resp.Body); err != nil {
		return stopped(capdir.StopPolicy)
	}
	etag, _ := wire.Get(root.resp.Headers, "ETag")
	s.named = rootNames(root.resp.Body, etag)
	return nil
}

// planRoot is the root the crawl starts at: the first run's root line when there is one, else root.
func (s *state) planRoot(root reply) reply {
	if s.prior != nil && s.prior.root != nil {
		return *s.prior.root
	}
	return root
}
