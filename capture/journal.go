// SPDX-License-Identifier: BSD-3-Clause

package capture

import (
	"encoding/hex"
	"maps"
	"net/http"
	"slices"

	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/internal/journal"
)

// taken is what a line written means for the run's count and the journal: the run's own line as it is
// written, and the line a kill left the journal behind as a resume reads it back.
func (s *state) taken(l *capdir.Request, stale bool) {
	if !stale {
		s.sent++
	}
	switch {
	case l.Phase == capdir.PhaseProbe:
		if n := len(s.j.Probes); n > 0 && s.j.Probes[n-1].Seq == 0 {
			s.j.Probes[n-1].Seq = l.Seq
		}
	case l.Phase == capdir.PhasePass2:
		s.j.Pass2 = true
	case l.Method == "DELETE" && (l.Status/100 == 2 || l.Status == http.StatusNotFound):
		s.undeleted = slices.DeleteFunc(s.undeleted, func(p string) bool { return p == l.URL })
	}
}

// took makes the session at path the run's current one among those not yet deleted.
func (s *state) took(path string) {
	if s.held.on {
		s.held.session = path // no journal names it before its login's line
		return
	}
	s.undeleted = slices.Insert(slices.DeleteFunc(s.undeleted, func(p string) bool { return p == path }), 0, path)
}

// known takes n logins, whose outcomes tell what became of their sessions, off those that may have left one unnamed.
func (s *state) known(n int) {
	if s.held.on {
		s.held.known = n // until its line is written, only the journal's count tells of it
		return
	}
	s.j.UnnamedLogins -= n
}

// journal is the journal as the run stands.
func (s *state) journal() journal.Journal {
	j := s.j
	now := s.r.Clock.Now()
	j.Seq, j.Written, j.Requests = s.lastLine, now.UTC(), s.sent
	j.RuntimeMS = (s.carried + now.Sub(s.start)).Milliseconds()
	unhealthy := s.unhealthy
	if !s.sick.IsZero() {
		unhealthy += now.Sub(s.sick)
	}
	j.UnhealthyMS = max(unhealthy, 0).Milliseconds()
	j.Backoff, j.ErrorRun, j.Guards, j.Skew = s.fails, s.errRun, s.c.Guards, s.c.Skew
	j.SessionsDropped = s.droppedNow() + s.secrets.journaled(&j, s.undeleted)
	j.Probes = slices.Clone(s.j.Probes)
	j.Runs = slices.Clone(s.j.Runs)
	if s.tlsSeen {
		j.TLS = new(s.secrets.scrubbedTLS(s.c.TLS))
		j.LeafSHA256 = s.c.TLS.LeafSHA256
	}
	if s.pin != nil {
		j.LeafSHA256 = hex.EncodeToString(s.pin)
	}
	return j
}

// droppedNow is how many sessions the journal cannot name, nor know by digest, whose DELETE has not come back ok or
// gone.
func (s *state) droppedNow() int {
	return s.dropped + max(0, len(s.undeleted)+len(s.secrets.hidden)-journal.MaxSessions)
}

// flush writes the journal once a line was written since it last was.
func (s *state) flush() {
	if s.pending && s.writeErr == nil {
		s.save("journal")
	}
}

// save writes the journal as the run stands, and is a point, named at, where a test may kill the run.
func (s *state) save(at string) {
	s.pending = false
	if journal.Write(s.r.Out.Path, s.journal()) != nil {
		s.writeFailed()
		return
	}
	killHook(at, s.lastLine)
}

// ended writes the journal as the run ends it, or removes it once the capture cannot be resumed.
func (s *state) ended(reason capdir.Stop) error {
	if ends(reason, len(s.j.Runs)) {
		return journal.Remove(s.r.Out.Path)
	}
	// A raise is the capture's once the run that made it ends, as capture.json records it.
	s.j.Settings = maps.Clone(s.j.Settings)
	for _, rw := range settings {
		if rw.resume == resumeRaised {
			s.j.Settings[rw.key] = rw.save(s.r)
		}
	}
	s.j.Stop = reason
	return journal.Write(s.r.Out.Path, s.journal())
}
