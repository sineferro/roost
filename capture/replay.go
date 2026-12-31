// SPDX-License-Identifier: BSD-3-Clause

package capture

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/sineferro/libhootl/net/wire"
	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/internal/journal"
	"github.com/sineferro/roost/program/exit"
)

// rehearse rebuilds the start of the run from the earlier runs' lines before anything is sent: the
// start snapshot and host state, once, and the crawl, refusing lines that do not replay as a run wrote
// them. A stop the rebuild meets under the first run's bounds is the resume's.
func (s *state) rehearse() error {
	p := s.prior
	if p.startSnap != nil {
		s.c.Sessions.Start = s.snapshotOf(*p.startSnap, p.sessions)
	}
	if p.members != nil {
		// Read back alone, these send nothing.
		ids, _ := s.members(context.Background(), p.members)
		if !slices.ContainsFunc(ids, func(id string) bool { return plainPath(id) && p.startHost[id] == nil }) {
			s.ids = ids
			s.c.HostState.Start, s.relays, _ = s.powerStates(context.Background(), ids, p.startHost)
		}
	}
	if p.root == nil || len(p.crawl) == 0 {
		return nil
	}
	if s.rebuilt = s.rooted(reply{}); s.rebuilt == nil {
		s.rebuilt = s.begin(reply{})
	}
	if s.rebuilt != nil {
		return nil
	}
	if s.c.HostState.Start == nil {
		return exit.Usagef("crawl lines with a system unread before them")
	}
	s.cr.picks.relays = s.relays
	st, err := s.replay(p.crawl, p.unanswered)
	if err != nil || st != nil && st.reason != capdir.StopMaxLinks {
		return exit.Usagef("the crawl lines do not replay as a run wrote them")
	}
	s.rebuilt = st
	return nil
}

// lastProbe is the place in probes of the last attempt at the probe id, or -1: a probe whose attempt
// never went out is sent again, its line the last attempt's.
func lastProbe(probes []journal.SentProbe, id capdir.ProbeID) int {
	for i := len(probes) - 1; i >= 0; i-- {
		if probes[i].ID == id {
			return i
		}
	}
	return -1
}

// loginPath is the session a login line made: the path its 2xx answer's Location names, or its body, if any.
func (s *state) loginPath(l *capdir.Request) string {
	if l.Method != "POST" || l.Status/100 != 2 {
		return ""
	}
	i := slices.IndexFunc(l.RespHeaders, func(h [2]string) bool { return strings.EqualFold(h[0], "Location") })
	if i >= 0 {
		if path := s.sessionPath(l.RespHeaders[i][1]); path != "" {
			return path
		}
	}
	rep, err := s.replyOf(l)
	if err != nil || rep.resp == nil {
		return ""
	}
	return s.namedSession(rep.resp.Body)
}

// staleAt says whether line i of lines is a resume's DELETE of an earlier run's session: one of the
// DELETEs right after the login that right follows a run's root GET, of another session than the one that
// login's line records. A session taken from a head cut short has no line naming it, and is the run's own.
// The run decides it as it sends; the lines alone decide it the same way.
func (s *state) staleAt(lines []capdir.Request, i int) bool {
	if lines[i].Method != "DELETE" {
		return false
	}
	k := i - 1
	for k >= 0 && lines[k].Method == "DELETE" {
		k--
	}
	if k < 1 || lines[k].Method != "POST" {
		return false
	}
	root, own := lines[k-1], s.loginPath(&lines[k])
	return root.Phase == capdir.PhaseSession && root.Method == "GET" && root.URL == serviceRoot && own != "" &&
		lines[i].URL != own
}

// advance takes the last of lines, which a kill left the journal one behind, as the run would have, by the
// same path the run takes its own lines.
func (s *state) advance(lines []capdir.Request) error {
	l := &lines[len(lines)-1]
	rep, err := s.replyOf(l)
	if err != nil {
		return exit.Usagef("the line the journal lacks cannot be read back")
	}
	s.taken(l, s.staleAt(lines, len(lines)-1))
	s.lastLine = l.Seq
	ok := rep.resp != nil && rep.resp.Status/100 == 2
	switch {
	case l.Method == "POST":
		p := s.loginPath(l)
		if p != "" {
			s.took(p)
		}
		if p != "" || l.Status != 0 && l.Status/100 != 2 {
			s.known(min(1, s.j.UnnamedLogins))
		}
	case l.Method == "DELETE", l.Phase == capdir.PhaseSession && l.URL == serviceRoot:
	case l.Phase == capdir.PhaseHealth && l.URL == serviceRoot:
		if !ok || failure(rep) {
			s.backoff()
			s.c.Guards.Backoff++
		}
	default:
		if failure(rep) || s.settle(rep) {
			s.backoff()
			s.c.Guards.Backoff++
		}
	}
	return nil
}

// replyOf is the reply a line records, its body read back from its file and its error as the words the
// run wrote it in. A partial head is not in a line, so none is rebuilt.
func (s *state) replyOf(l *capdir.Request) (reply, error) {
	rep := reply{sent: true, answered: l.Status != 0 || l.Error == "", written: true, seq: l.Seq, file: l.Body,
		err: errorOf(l.Error, s.r.Limits.MaxBody)}
	if l.Status == 0 {
		return rep, nil
	}
	resp := &wire.Response{Status: l.Status, Reason: l.Reason}
	for _, h := range l.RespHeaders {
		resp.Headers = append(resp.Headers, wire.Header{Name: h[0], Value: h[1]})
	}
	if l.Body != nil {
		body, err := s.w.ReadBody(*l.Body)
		if err != nil {
			return reply{}, err
		}
		resp.Body = withoutBOM(body)
	}
	rep.resp = resp
	return rep, nil
}

// prior is what the lines of the runs before this one did, by the step of the run each belongs to. The
// replies of the steps before the crawl are read back once.
type prior struct {
	root      *reply
	startSnap *reply
	members   *reply
	startHost map[string]*reply
	crawl     []capdir.Request
	probes    map[int]*capdir.Request
	pass2     map[string]*capdir.Request
	endHost   map[string]*reply
	endSnap   *reply
	sessions  []string // the sessions earlier logins took
	// unanswered are the lines, by seq, that a run was stopped at before it had their answer.
	unanswered map[int]bool
}

// unanswered are the GETs of what a run was stopped at before it had its answer, by seq: the last cut by the run's own
// cancel, or answered a 401 that the run had yet to settle, and its tries before. Such lines tell nothing of the
// BMC, so a resume asks again. A run that asked for another resource had its answer. A probe is never sent again.
func unanswered(lines []capdir.Request) map[int]bool {
	out := map[int]bool{}
	var tries []*capdir.Request // of the resource last asked for
	stopped := func() {
		if n := len(tries); n > 0 && (tries[n-1].Error == cancelled || tries[n-1].Status == http.StatusUnauthorized) {
			for _, l := range tries {
				out[l.Seq] = true
			}
		}
		tries = nil
	}
	for i := range lines {
		l := &lines[i]
		if l.Phase == capdir.PhaseHealth && l.URL != serviceRoot && l.Status/100 == 2 && l.Error == "" {
			tries = nil // the credentials were still taken, so a 401 before it is the resource's own
		}
		if l.Method != "GET" || l.Phase == capdir.PhaseHealth {
			continue
		}
		if l.Phase == capdir.PhaseSession && l.URL == serviceRoot { // a run's first request
			stopped()
		}
		if len(tries) > 0 && (tries[0].Phase != l.Phase || tries[0].URL != l.URL) {
			tries = nil
		}
		if l.Phase != capdir.PhaseProbe {
			tries = append(tries, l)
		}
	}
	stopped()
	return out
}

func (s *state) byStep(lines []capdir.Request) (*prior, error) {
	p := &prior{startHost: map[string]*reply{}, probes: map[int]*capdir.Request{},
		pass2: map[string]*capdir.Request{}, endHost: map[string]*reply{}, unanswered: unanswered(lines)}
	var errs []error
	read := func(l *capdir.Request) *reply {
		rep, err := s.replyOf(l)
		errs = append(errs, err)
		return &rep
	}
	// Each system's body is cut as it is read, so no more than one is held at once.
	host := func(l *capdir.Request) *reply {
		rep := read(l)
		if rep.resp != nil {
			rep.resp.Body = hostFacts(rep.resp.Body)
		}
		return rep
	}
	for i := range lines {
		if l := &lines[i]; l.Phase == capdir.PhaseSession && l.Method == "GET" && l.URL == serviceRoot && l.Status != 0 &&
			!p.unanswered[l.Seq] {
			p.root = read(l)
			break
		}
	}
	collection, systems := defaultCollection, defaultSystems
	if p.root != nil && p.root.resp != nil {
		if c, sys, err := rootLinks(p.root.resp.Body); err == nil { // a refused root ended its run, which anchor sees
			collection, systems = c, sys
		}
	}
	after := false
	for i := range lines {
		l := &lines[i]
		switch {
		case l.Phase == capdir.PhaseCrawl:
			after = true
			p.crawl = append(p.crawl, *l) // an unanswered one too: replay holds its place
		case l.Phase == capdir.PhaseProbe:
			after = true
			p.probes[l.Seq] = l
		case p.unanswered[l.Seq]:
			after = after || l.Phase == capdir.PhasePass2
		case l.Phase == capdir.PhasePass2:
			after = true
			p.pass2[l.URL] = l
		case l.Phase == capdir.PhaseHost && !after && l.URL == systems: // the last answer, as the run takes after a retry
			p.members = read(l)
		case l.Phase == capdir.PhaseHost && !after:
			p.startHost[l.URL] = host(l)
		case l.Phase == capdir.PhaseHost:
			p.endHost[l.URL] = host(l)
		case l.Method == "POST":
			if path := s.loginPath(l); path != "" {
				p.sessions = append(p.sessions, path)
			}
		case l.Phase == capdir.PhaseSession && l.Method == "GET" && l.URL == collection && !after:
			p.startSnap = read(l)
		case l.Phase == capdir.PhaseSession && l.Method == "GET" && l.URL == collection && after:
			p.endSnap = read(l)
		}
	}
	if errors.Join(errs...) != nil {
		return nil, exit.Usagef("a line before the crawl cannot be read back")
	}
	return p, nil
}

// snapshotOf is the snapshot a read of the session collection records, own if it lists one of sessions, none of them
// the empty path of a run with no session.
func (s *state) snapshotOf(rep reply, sessions []string) *capdir.SessionCount {
	if !readBack(rep) {
		return &capdir.SessionCount{}
	}
	l := collection(rep.resp.Body, s.r.Limits)
	n := l.members
	if l.count != nil {
		n = *l.count
	}
	own := slices.ContainsFunc(l.ids, func(id string) bool { return id != "" && slices.Contains(sessions, id) })
	if l.cut && !own && s.r.Log != nil {
		s.r.Log.Warn("the BMC lists more sessions than the link limits allow, and the run's own is not among those read",
			"read", len(l.ids), "listed", l.members)
	}
	return &capdir.SessionCount{Count: n, Own: own}
}

// replay takes the crawl lines of the runs before this one as drain took their answers, so the queue,
// the taint, the caps and the picks stand as they did, and returns the stop the crawl met. A failed line
// is kept, not sent again, but for the last when its run was stopped before it had its answer, which drain sends next.
// Lines the crawl would not have sent, or that cannot be read back, are an error.
func (s *state) replay(lines []capdir.Request, unanswered map[int]bool) (*stop, error) {
	c := s.cr
	for i := 0; i < len(lines); {
		it := c.pop()
		if it == nil || it.url != lines[i].URL {
			return nil, errors.New("capture: a crawl line the crawl would not have sent")
		}
		j := i + 1
		for j < len(lines) && lines[j].URL == it.url {
			j++
		}
		if j == len(lines) && unanswered[lines[j-1].Seq] {
			c.next--
			return nil, nil
		}
		it.sent = true
		c.count(it)
		rep, err := s.replyOf(&lines[j-1])
		if err != nil {
			return nil, err
		}
		s.keep(it, rep)
		if body, ok := linkBody(rep); ok {
			if err := c.intake(s.r.Limits, it, body); err != nil {
				return limitStop(err), nil
			}
		}
		i = j
	}
	return nil, nil
}
