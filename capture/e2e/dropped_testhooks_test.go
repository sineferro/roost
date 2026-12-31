// SPDX-License-Identifier: BSD-3-Clause

//go:build testhooks

package e2e_test

import (
	"testing"

	"github.com/sineferro/roost/format/capdir"
)

// TestSessionDroppedTwice pins that a session the BMC took and then dropped, within the window of the login before it, stops
// the run for a reason that a resume goes on from: the password was taken each time.
func TestSessionDroppedTwice(t *testing.T) {
	const first, second = "/redfish/v1/A", "/redfish/v1/B"
	inBubble(func(t *testing.T) {
		b := serveTree(t, at("/redfish/v1/", rootLinking(first, second)), answer("GET", first, 1, 401, nil, ""), at(first, "{}"),
			answer("GET", second, 1, 401, nil, ""), at(second, "{}"),
			answer("GET", coll, 2, 401, nil, "")) // what the run read first, asked for again after the second 401
		r := killable(t, b)
		res := driven(t, r, b)
		wantEnded(t, res, r.Out.Path, 10, "session-dropped")
		if n := countRequests(b.Log(), "POST", coll); n != 2 || res.sum.Ended {
			t.Fatalf("%d logins, ended %v; want 2, and a capture to resume", n, res.sum.Ended)
		}
		wantClean(t, resumeIn(t, b, r.Out.Path, nil))
		var statuses []int
		for _, l := range readOut(t, r.Out).Requests {
			if l.Phase == capdir.PhaseCrawl && l.URL == second {
				statuses = append(statuses, l.Status)
			}
		}
		if len(statuses) != 2 || statuses[0] != 401 || statuses[1] != 200 {
			t.Errorf("%s answered %v, want its 401 and, to the resume, a 200", second, statuses)
		}
		stopsAre(t, captureOf(t, r.Out.Path).Runs, "session-dropped", "complete")
	})(t)
}
