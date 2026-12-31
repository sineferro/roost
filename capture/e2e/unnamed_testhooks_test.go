// SPDX-License-Identifier: BSD-3-Clause

//go:build testhooks

package e2e_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sineferro/libhootl/net/wire"
	"github.com/sineferro/roost/capture"
	"github.com/sineferro/roost/testing/stubbmc"
)

// logins is a condition on the stub's log: n logins have reached it.
func logins(n int) func([]stubbmc.Entry) bool {
	return func(log []stubbmc.Entry) bool { return countRequests(log, "POST", coll) == n }
}

// saysUnnamed holds when res, how the capture at dir ended, reports sessions that the capture cannot name.
func saysUnnamed(t *testing.T, res result, dir string, code int) {
	t.Helper()
	if c := captureOf(t, dir); res.sum.Exit != code || res.sum.Logout == nil || c.Exit != code || c.Logout != "failed" {
		t.Errorf("the run = %v, logout %v; capture.json has exit %d, logout %q; want exit %d and a session reported",
			res, res.sum.Logout, c.Exit, c.Logout, code)
	}
}

// TestLoginWithoutAnswer pins that a login whose answer never reached a line is told of by every run after it: the session
// it may have made has no name in the capture, so none can delete it.
func TestLoginWithoutAnswer(t *testing.T) {
	t.Run("killed while the BMC holds the login, twice", func(t *testing.T) {
		withCredentials(t)
		b := serve(t, addRules(fault("POST", coll, 1, stubbmc.FaultHang), fault("POST", coll, 2, stubbmc.FaultHang)))
		out := filepath.Join(t.TempDir(), "out")
		target := "https://" + b.Addr()
		inFlight(t, b, "the first login", logins(1), cliArgs(t, target, "plat", "--out", out)...)
		inFlight(t, b, "the resume's login", logins(2), "--resume", out, "--target", target, "--insecure")
		got := asGiven(t, "--resume", out, "--target", target, "--insecure")
		c := captureOf(t, out)
		if got.code != 12 || c.Exit != 12 || c.Logout != "failed" || c.Stop != "complete" {
			t.Fatalf("the resume exited %d, capture.json has stop %q, exit %d, logout %q; want complete, 12, failed", got.code,
				c.Stop, c.Exit, c.Logout)
		}
		if !strings.Contains(got.stderr, "2 logins of earlier runs") || strings.Contains(got.stderr, "request log names it") {
			t.Errorf("stderr %q; want 2 logins told of, and no word that the request log names their sessions", got.stderr)
		}
		lastIs(t, b, "DELETE", session1) // its own session is logged out all the same
	})
	t.Run("killed while the BMC holds a re-login", func(t *testing.T) {
		withCredentials(t)
		b := serve(t, addRules(answer("GET", "/redfish/v1/Systems", 1, 401, nil, ""),
			fault("POST", coll, 2, stubbmc.FaultHang)))
		out := filepath.Join(t.TempDir(), "out")
		target := "https://" + b.Addr()
		inFlight(t, b, "the re-login", logins(2), cliArgs(t, target, "plat", "--out", out)...)
		if got := asGiven(t, "--resume", out, "--target", target); got.code != 12 {
			t.Errorf("the resume exited %d, want 12", got.code)
		}
		noneLive(t, b)
	})
	t.Run("killed with the login answered and only the root's line written", inBubble(func(t *testing.T) {
		b := serve(t, nil)
		dir := killRun(t, killable(t, b), "journal", 1)
		saysUnnamed(t, resumeIn(t, b, dir, nil), dir, 12)
	}))
	t.Run("noted before it goes out, with nothing of the credentials", inBubble(func(t *testing.T) {
		b := serve(t, nil)
		r := killable(t, b)
		dir := killRun(t, r, "login", 0)
		if j := journalOf(t, dir); j.UnnamedLogins != 1 || len(j.Secrets) != 0 || logins(1)(b.Log()) {
			t.Errorf("the journal counts %d logins and %d secrets, or the login went out before it", j.UnnamedLogins,
				len(j.Secrets))
		}
		noSecrets(t, dir, []string{user, password})
	}))
	t.Run("a re-login lost, killed at its line", inBubble(func(t *testing.T) {
		b := serve(t, addRules(answer("GET", "/redfish/v1/Systems", 1, 401, nil, ""), fault("POST", coll, 2, stubbmc.FaultReset)))
		dir := killRun(t, killable(t, b), "line", 5)
		saysUnnamed(t, resumeIn(t, b, dir, nil), dir, 12)
	}))
	t.Run("lost, and told again by each resume", inBubble(func(t *testing.T) {
		b := serve(t, addRules(fault("POST", coll, 1, stubbmc.FaultReset)))
		r := killable(t, b)
		r.Limits.MaxRequests = 7
		res := driven(t, r, b)
		wantEnded(t, res, r.Out.Path, 3, "unreachable")
		saysUnnamed(t, res, r.Out.Path, 3)
		if n := strings.Count(res.sum.Logout.Error(), "may "); n != 1 {
			t.Errorf("the run tells of its one login %d times: %v", n, res.sum.Logout)
		}
		saysUnnamed(t, resumeIn(t, b, r.Out.Path, nil), r.Out.Path, 10)
		saysUnnamed(t, resumeIn(t, b, r.Out.Path, func(r *capture.Run) { r.Limits.MaxRequests = 1000 }), r.Out.Path, 12)
	}))
	t.Run("a login refused for now made no session, so a resume tells of none", inBubble(func(t *testing.T) {
		b := serve(t, addRules(answer("POST", coll, 1, http.StatusServiceUnavailable,
			[]wire.Header{{Name: "Content-Length", Value: "0"}}, "")))
		r := killable(t, b)
		wantEnded(t, driven(t, r, b), r.Out.Path, 3, "unreachable")
		wantClean(t, resumeIn(t, b, r.Out.Path, nil))
	}))
	t.Run("a login refused for now, killed at its line", inBubble(func(t *testing.T) {
		b := serve(t, addRules(answer("POST", coll, 1, http.StatusServiceUnavailable,
			[]wire.Header{{Name: "Content-Length", Value: "0"}}, "")))
		wantClean(t, resumeIn(t, b, killRun(t, killable(t, b), "line", 2), nil))
	}))
}

// TestLoginNotNoted pins that no login goes out whose journal could not be written.
func TestLoginNotNoted(t *testing.T) {
	b := serve(t, nil)
	r := killable(t, b)
	res := watchRun(t, r, func(event string, seq int) {
		if event == "journal" && seq == 0 { // the run has begun: no journal can be written from here on
			if err := os.Mkdir(filepath.Join(r.Out.Path, ".journal.tmp"), 0o700); err != nil {
				t.Error(err)
			}
		}
	})
	if n := countRequests(b.Log(), "POST", coll); n != 0 || res.sum.Stop != "write-error" {
		t.Errorf("the run = %v with %d logins sent, want write-error and none", res, n)
	}
}
