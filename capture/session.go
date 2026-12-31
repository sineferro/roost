// SPDX-License-Identifier: BSD-3-Clause

package capture

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/sineferro/libhootl/files/bounded"
	"github.com/sineferro/libhootl/net/wire"
	"github.com/sineferro/libhootl/redfish"
	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/internal/journal"
)

// login creates the session and makes it the run's. A login that never went out ends the run as
// whatever kept it, and one with no answer, or a 2xx cut short, leaves the target unreachable. A session the head names,
// whole or cut short, is taken whatever ended the exchange, so the logout deletes it; a 2xx answer
// with none the run can take, one that cannot be read, none before a signal, or none at all to a
// login written whole, may have left one, which is reported.
func (s *state) login(ctx context.Context) *stop {
	// Before there is a session: without the key no resume could know its token
	s.secrets.key.Make()
	body, _ := json.Marshal(map[string]string{"UserName": s.r.Auth.User, "Password": s.r.Auth.Password}) // strings always encode
	before := s.j.UnnamedLogins
	rep, st := s.do(ctx, call{phase: capdir.PhaseSession, method: "POST", target: s.collection, body: body, keep: true})
	defer func() {
		if s.lost == nil {
			s.known(s.j.UnnamedLogins - before)
		}
	}()
	refused := stopped(capdir.StopAuth)
	if rep.resp == nil && !errors.Is(rep.err, wire.ErrMalformed) && !errors.Is(rep.err, wire.ErrInvalid) {
		refused = stopped(capdir.StopUnreachable) // a 2xx cut short refused nothing, so a resume may ask again
	}
	head := cmp.Or(rep.resp, rep.partial)
	switch {
	case !rep.sent:
		return cmp.Or(st, stopped(capdir.StopUnreachable))
	case head == nil && st != nil:
		return s.left(rep, st, "no answer came before the run stopped")
	case !rep.answered && rep.written:
		return s.left(rep, stopped(capdir.StopUnreachable), "no answer came")
	case !rep.answered:
		return stopped(capdir.StopUnreachable)
	case head == nil:
		return s.left(rep, refused, "its answer could not be read")
	case head.Status == http.StatusUnauthorized || head.Status == http.StatusForbidden:
		return cmp.Or(st, stopped(capdir.StopAuth)) // however its answer ended: a resume would send the password again
	case head.Status < 200 || head.Status > 299:
		return cmp.Or(st, stopped(capdir.StopUnreachable)) // a busy or failing BMC, which a resume can wait out
	}
	token, _ := wire.Get(rep.fields, "X-Auth-Token")
	location, _ := wire.Get(rep.fields, "Location")
	path := s.sessionPath(location)
	if path == "" && rep.resp != nil {
		path = s.namedSession(rep.resp.Body)
	}
	switch {
	case token == "":
		return s.left(rep, cmp.Or(st, refused), "its answer carries no token")
	case s.tc.Guard.Created(path) != nil:
		return s.left(rep, cmp.Or(st, refused), "its answer names no session in the collection")
	}
	s.token, s.session, s.served = token, path, false
	s.took(path)
	s.tc.Guard.SetToken(token)
	if rep.resp == nil {
		return cmp.Or(st, refused)
	}
	return cmp.Or(st, s.keyed())
}

// keyed refuses, as a policy stop, a secret within a path the run keys on: written scrubbed, the service root,
// the session collection or the session would be another path in the capture than on the BMC. It refuses a token
// too short to be a secret, which the scrub would wreck every body with, or too long, which it would pay for in
// every byte.
func (s *state) keyed() *stop {
	if s.token != "" && !tokenLength(s.token) {
		s.held.drop = true
		return stopped(capdir.StopPolicy)
	}
	for _, p := range []string{serviceRoot, s.collection, s.session} {
		if s.secrets.within(p) {
			return stopped(capdir.StopPolicy)
		}
	}
	if s.secrets.guessable(s.token) {
		return stopped(capdir.StopPolicy) // a token holding the password is never known to a resume
	}
	return nil
}

// left records why a session a login may have made was not taken, so is reported as left on the BMC,
// and returns st. With no whole answer in rep, the login's line tells nothing of it.
func (s *state) left(rep reply, st *stop, why string) *stop {
	s.lost = fmt.Errorf("a session the login made may be left: %s", why) // the collection is the BMC's to name
	if rep.resp == nil {
		s.lost = fmt.Errorf("%w, and %w", s.lost, ErrUnnamed)
	}
	return st
}

// ErrUnnamed is in a Summary's Logout when a session may be left that no line of the capture names, as its login's answer
// never came.
var ErrUnnamed = errors.New("the capture cannot name it")

// unnamedBefore is the error that tells of the logins of earlier runs whose answer the capture does not hold, nil with
// none. Every run tells of them again: a BMC ends such a session in its own time, which no run can see.
func (s *state) unnamedBefore() error {
	n := s.j.UnnamedLogins
	if s.lost != nil {
		n-- // this run's own, which logout tells of
	}
	if n <= 0 {
		return nil
	}
	return fmt.Errorf("%d logins of earlier runs have no answer on record, so each may have left a session, and %w", n,
		ErrUnnamed)
}

// sessionPath is the path that a login's Location names, whatever scheme, host and port it gives before it: a BMC behind a
// forwarded port gives its own, and the DELETE goes to the target anyway. A path may lack its first slash. A Location with
// a user, a query or a fragment names none, nor does one that is no path or URL, and none is empty.
func (s *state) sessionPath(location string) string {
	if strings.ContainsAny(location, "?#") {
		return ""
	}
	if strings.HasPrefix(location, "/") {
		return location
	}
	if strings.HasPrefix(location, strings.TrimPrefix(serviceRoot, "/")) {
		return "/" + location
	}
	u, err := url.Parse(location)
	if err != nil || u.User != nil || u.Host == "" {
		return ""
	}
	return u.EscapedPath()
}

// namedSession is the path that the body of a login's answer gives the session, for an answer whose Location names none.
func (s *state) namedSession(body []byte) string {
	doc := readStrict[struct {
		ID string `json:"@odata.id"`
	}](body)
	return s.sessionPath(doc.ID)
}

// relogin replaces the session. Once another is taken the old one is deleted, whatever stopped the
// login, on the context the logout uses.
func (s *state) relogin(ctx context.Context) *stop {
	old := s.session
	st := s.login(ctx)
	s.reloginAt = s.r.Clock.Now()
	if s.session == old {
		return st
	}
	_, deleted := s.do(s.final, call{phase: capdir.PhaseSession, method: "DELETE", target: old, creds: true, exempt: true})
	return cmp.Or(st, deleted)
}

// logout deletes the session, whatever ended the run, on a context the first signal does not end, and
// says how it went: ok, failed, timeout, or none when no session was made. A failure comes with why,
// and the stop of a DELETE the run could not send.
func (s *state) logout() (string, *stop, error) {
	if s.session == "" {
		if s.lost != nil {
			return "failed", nil, s.lost
		}
		return "none", nil, nil
	}
	if s.recovery > 0 {
		// The BMC was failing its checks when the run stopped: give it the next back-off before the DELETE.
		if s.r.Log != nil {
			s.r.Log.Info("waiting before logging out", "wait_ms", millis(s.recovery))
		}
		s.c.Guards.Backoff++
		if st := s.pause(s.final, s.recovery, false); st != nil {
			err := errors.New("the session was not deleted: the logout was abandoned")
			return "failed", nil, errors.Join(s.lost, err)
		}
	}
	rep, st := s.do(s.final, call{phase: capdir.PhaseSession, method: "DELETE", target: s.session, creds: true, exempt: true,
		unpaced: s.recovery > 0})
	outcome, why := s.deleted(rep)
	var err error
	if why != "" {
		err = fmt.Errorf("the session was not deleted: %s", why) // its path is the BMC's to name
	}
	if s.lost != nil {
		outcome, err = "failed", errors.Join(s.lost, err)
	}
	return outcome, st, err
}

// deleteStale sends one DELETE of each session earlier runs left, as a resume does once logged in, and
// records how each went. A path the BMC gave the run's own new session names no earlier one now, so it is
// gone. A stop ends it, and the rest wait for the next resume.
func (s *state) deleteStale() *stop {
	outcomes := []string{}
	defer func() { s.j.Runs[len(s.j.Runs)-1].StaleLogout = outcomes }()
	found, cut, st := s.unhide()
	if st != nil {
		return st
	}
	if n := len(s.secrets.hidden) - len(found); n > 0 {
		// Unseen is not gone: the listing may be paged, cut, or no collection at all.
		where := "the session listing"
		if cut {
			where = "what the link limits leave of the session listing"
		}
		for range n {
			outcomes = append(outcomes, "failed")
		}
		s.staleErr = errors.Join(s.staleErr, fmt.Errorf("%d sessions of earlier runs possibly left: known by digest, "+
			"not found in %s", n, where))
	}
	for _, path := range append(slices.Clone(s.stale), slices.Sorted(maps.Keys(found))...) {
		if path == s.session {
			outcomes = append(outcomes, "gone")
			continue
		}
		guarded := s.tc.Guard.Stale(path)
		outcome, why := "failed", "it is no session of the collection"
		var st *stop
		if guarded == nil {
			outcome, why, st = s.deleteOne(path)
		}
		if outcome == "ok" || outcome == "gone" || guarded != nil {
			s.undeleted = slices.DeleteFunc(s.undeleted, func(p string) bool { return p == path })
			if d, ok := found[path]; ok {
				s.secrets.forget(d)
			}
		}
		if why != "" {
			s.staleErr = errors.Join(s.staleErr, fmt.Errorf("a session of an earlier run was not deleted: %s", why))
		}
		if outcomes = append(outcomes, outcome); st != nil {
			return st
		}
	}
	return nil
}

// unhide finds the sessions earlier runs left that the journal knows by digest alone, listing the collection: it
// returns the members matched, each with its digest, and whether the link limits cut the listing. A digest no
// member matches is kept, for a later resume.
func (s *state) unhide() (found map[string]journal.Digest, cut bool, st *stop) {
	if len(s.secrets.hidden) == 0 {
		return nil, false, nil
	}
	rep, st := s.get(s.final, call{phase: capdir.PhaseSession, target: s.collection, keep: true})
	if st != nil || rep.resp == nil || rep.resp.Status != http.StatusOK {
		return nil, false, st
	}
	l := collection(rep.resp.Body, s.r.Limits)
	found = map[string]journal.Digest{}
	for _, d := range s.secrets.hidden {
		for _, id := range l.ids {
			if p := s.secrets.hiddenPath(d, id); p != "" {
				found[p] = d
				break
			}
		}
	}
	return found, l.cut, nil
}

// deleteOne sends the DELETE of an earlier run's session, and says how it went and why not well, with the
// stop the DELETE met.
func (s *state) deleteOne(path string) (outcome, why string, st *stop) {
	rep, st := s.do(s.final, call{phase: capdir.PhaseSession, method: "DELETE", target: path, creds: true, exempt: true,
		stale: true})
	outcome, why = s.deleted(rep)
	if outcome == "failed" && rep.resp != nil && rep.resp.Status == http.StatusNotFound {
		return "gone", "", st
	}
	return outcome, why, st
}

// deleted says how the DELETE of a session that rep answers went, and why not well.
func (s *state) deleted(rep reply) (outcome, why string) {
	switch {
	case errors.Is(rep.err, wire.ErrTimeout):
		return "timeout", describe(rep.err, s.r.Limits.MaxBody)
	case rep.resp == nil:
		return "failed", describe(rep.err, s.r.Limits.MaxBody)
	case rep.resp.Status/100 != 2:
		return "failed", fmt.Sprintf("status %d", rep.resp.Status)
	}
	return "ok", ""
}

// listing is what a collection says: the count it reports, if any, how many members it lists, and the ids of those whose
// links it holds, in order. cut says that the link limits left some out.
type listing struct {
	count   *int
	members int
	ids     []string
	cut     bool
}

// collection reads a collection, holding no more links than the crawl does. A member whose id is given twice has the last.
func collection(body []byte, lim Limits) listing {
	doc, err := redfish.ReadResource(body, lim.MaxLinks, lim.MaxLinkBytes)
	if err != nil {
		return listing{} // a body that is not a collection lists none
	}
	out := listing{count: doc.Count, members: doc.Members, cut: doc.Cut}
	last := ""
	for _, l := range doc.Links {
		switch {
		case !redfish.IsMember(l.Pointer):
		case l.Pointer == last:
			out.ids[len(out.ids)-1] = l.Raw
		default:
			out.ids, last = append(out.ids, l.Raw), l.Pointer
		}
	}
	return out
}

// readBack says whether rep is a 200 whose body a resume reads back as the run read it: a body past --max-body is
// kept to it, cut where the run may have read it whole, so neither reads it.
func readBack(rep reply) bool {
	return rep.resp != nil && rep.resp.Status == http.StatusOK && !errors.Is(rep.err, bounded.ErrTooLong)
}

// snapshot reads the session collection: the count it reports, or the members it lists, and
// whether the run's own session is among them. The members are not followed. An answer other than
// 200, or past --max-body, counts nothing; a stop before one reads no snapshot.
func (s *state) snapshot(ctx context.Context) (*capdir.SessionCount, *stop) {
	rep, st := s.get(ctx, call{phase: capdir.PhaseSession, target: s.collection, keep: true})
	if st != nil {
		return nil, st
	}
	return s.snapshotOf(rep, []string{s.session}), nil
}
