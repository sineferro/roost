// SPDX-License-Identifier: BSD-3-Clause

package e2e_test

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/sineferro/roost/capture"
	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/format/marker"
	"github.com/sineferro/roost/testing/stubbmc"
	"github.com/sineferro/roost/wire"
)

func TestSafety(t *testing.T) {
	t.Run("T-CAP-001", func(t *testing.T) {
		const settings = "/redfish/v1/Systems/437XR1138R2/Bios/Settings"
		b := serveMockup(t, nil)
		r, _ := newRun(t, b)
		wantClean(t, complete(t, r))
		posts, deletes := 0, 0
		for _, e := range b.Log() {
			switch {
			case strings.Contains(e.Target, "/Actions/") || e.Target == "/FWUpdate":
				t.Errorf("the stub saw %s %s, a target never fetched", e.Method, e.Target)
			case e.Method == "GET":
			case e.Method == "POST" && e.Target == coll:
				posts++
			case e.Method == "DELETE" && e.Target == session1:
				deletes++
			default:
				t.Errorf("the stub saw %s %s", e.Method, e.Target)
			}
		}
		if posts != 1 || deletes != 1 {
			t.Fatalf("%d session POSTs and %d DELETEs of the session, want one of each", posts, deletes)
		}
		if !sent("GET", settings)(b.Log()) {
			t.Fatalf("the crawl never reached the settings object %s", settings)
		}
		links := readOut(t, r.Out).Links
		for _, want := range []capdir.Link{
			{From: "/redfish/v1/UpdateService", Pointer: "/HttpPushUri", Raw: "/FWUpdate", Key: "/FWUpdate", Action: "skipped",
				Rule: "upload"},
			{From: system, Pointer: "/Actions/#ComputerSystem.Reset/target",
				Raw: system + "/Actions/ComputerSystem.Reset", Key: system + "/Actions/ComputerSystem.Reset",
				Action: "skipped", Rule: "action"},
		} {
			if !slices.Contains(links, want) {
				t.Errorf("links.jsonl has no %+v", want)
			}
		}
	})

	t.Run("T-CAP-005", func(t *testing.T) {
		// The stub's session service compares the login's JSON with Go's quoting, which a valid encoder
		// of <, & and > need not match, so only the runs that do not send it there use them.
		const (
			cookie   = "BMCSESSION=cookie-7f3a9c; Secure; HttpOnly"
			hostile  = "p\"w\\<&>:%\u00e9-9f2c"
			loginPW  = "p\"w\\:%\u00e9-9f2c"
			token    = "tok\"\\<&>:%\u00e9-7f3a"
			hdrValue = "hdr-5b1e"
			bodyMark = "body-5b1e"
		)
		seen := answer("GET", "/redfish/v1/Registries", 0, 200, []wire.Header{{Name: "Set-Cookie", Value: cookie},
			{Name: "X-Probe", Value: hdrValue}, {Name: "Content-Type", Value: "application/json"},
			{Name: "Content-Length", Value: strconv.Itoa(len(bodyMark) + 2)}}, `"`+bodyMark+`"`)
		withPassword := func(pw string) func(*stubbmc.Script) {
			return func(sc *stubbmc.Script) { sc.Auth.Password = pw; sc.Rules = append(sc.Rules, seen) }
		}
		scriptedLogin := func(sc *stubbmc.Script) {
			sc.Auth, sc.Sessions = nil, nil
			sc.Rules = append(sc.Rules, seen,
				answer("POST", coll, 0, 201, []wire.Header{{Name: "X-Auth-Token", Value: token},
					{Name: "Location", Value: session1}, {Name: "Content-Length", Value: "2"}}, "{}"),
				jsonAnswer("GET", coll, 0, `{"@odata.id":"`+coll+`","Members":[{"@odata.id":"`+session1+`"}]}`),
				answer("DELETE", session1, 0, 204, nil, ""))
		}
		type redaction struct {
			method, target, header, value string
			response                      bool
		}
		basic := "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+hostile))
		for name, c := range map[string]struct {
			script   func(*stubbmc.Script)
			password string
			extra    []string
			secrets  []string
			redacted []redaction
		}{
			"a session run": {withPassword(loginPW), loginPW, nil, []string{loginPW, "stub-session-token-1"}, []redaction{
				{"POST", coll, "X-Auth-Token", "stub-session-token-1", true},
				{"GET", "/redfish/v1/Systems", "X-Auth-Token", "stub-session-token-1", false},
				{"GET", "/redfish/v1/Registries", "Set-Cookie", cookie, true},
			}},
			"a session token that needs escaping": {scriptedLogin, hostile, nil, []string{hostile, token}, []redaction{
				{"POST", coll, "X-Auth-Token", token, true},
				{"GET", "/redfish/v1/Systems", "X-Auth-Token", token, false},
			}},
			"a Basic run": {withPassword(hostile), hostile, []string{"--auth", "basic"}, []string{hostile, user + ":" + hostile},
				[]redaction{{"GET", "/redfish/v1/Systems", "Authorization", basic, false}}},
		} {
			t.Run(name, func(t *testing.T) {
				withCredentials(t)
				t.Setenv("TYTO_PASSWORD", c.password)
				b := serve(t, c.script)
				out := filepath.Join(t.TempDir(), "out")
				got := command(t, cliArgs(t, "https://"+b.Addr(), "plat", append([]string{"--out", out}, c.extra...)...)...)
				if got.code != 0 {
					t.Fatalf("command exited %d, want 0 (stderr %q)", got.code, got.stderr)
				}
				secrets := append([]string{"cookie-7f3a9c"}, c.secrets...)
				noSecrets(t, out, secrets)
				noSecretsIn(t, "stderr", []byte(got.stderr), append([]string{hdrValue, bodyMark}, secrets...))
				logLines(t, got.stderr)
				d, err := capdir.Open(out)
				if err != nil {
					t.Fatal(err)
				}
				defer d.Close()
				for _, w := range c.redacted {
					l := lineFor(t, d, w.method, w.target)
					headers := l.ReqHeaders
					if w.response {
						headers = l.RespHeaders
					}
					if !hasPair(headers, w.header, fmt.Sprintf("<redacted:%d>", len(w.value))) {
						t.Errorf("%s %s: headers %q, want %s as <redacted:%d>", w.method, w.target, headers, w.header,
							len(w.value))
					}
				}
			})
		}
	})
}

func TestSessions(t *testing.T) {
	t.Run("T-CAP-030", func(t *testing.T) {
		b := serve(t, nil)
		r, _ := newRun(t, b)
		wantClean(t, complete(t, r))
		log := b.Log()
		if err := stubbmc.Exactly(log, reqs(wholeRun(session1))); err != nil {
			t.Fatal(err)
		}
		for i, e := range log {
			token, hasToken := header(e, "X-Auth-Token")
			_, hasBasic := header(e, "Authorization")
			switch {
			case hasBasic:
				t.Errorf("request %d, %s %s, carries Authorization", i+1, e.Method, e.Target)
			case i < 2 && hasToken:
				t.Errorf("request %d, %s %s, carries a token before the login answered", i+1, e.Method, e.Target)
			case i >= 2 && token != "stub-session-token-1":
				t.Errorf("request %d, %s %s, carries token %q, want the session's", i+1, e.Method, e.Target, token)
			}
			if host, _ := header(e, "Host"); host != b.Addr() {
				t.Errorf("request %d, %s %s, carries Host %q, want %s", i+1, e.Method, e.Target, host, b.Addr())
			}
			if want := min(i+1, 2); e.Method != "POST" && len(e.Headers) != want {
				t.Errorf("request %d, %s %s, carries %q; want Host and its credential alone", i+1, e.Method, e.Target, e.Headers)
			}
		}
		noneLive(t, b)
	})

	t.Run("T-CAP-031", func(t *testing.T) {
		t.Run("the request cap", func(t *testing.T) {
			b := serve(t, nil)
			r, _ := newRun(t, b)
			r.Limits.MaxRequests = 6
			wantEnded(t, complete(t, r), r.Out.Path, 10, "max-requests")
			lastIs(t, b, "DELETE", session1)
			if n := len(b.Log()); n != 7 {
				t.Fatalf("the stub saw %d requests, want the 6 the cap allows, the login among them, then the logout", n)
			}
			loggedOut(t, b, r.Out.Path)
		})
		t.Run("the runtime cap, passed by a hung request", inBubble(func(t *testing.T) {
			b := serve(t, addRules(fault("GET", "/redfish/v1/odata", 0, stubbmc.FaultHang)))
			r, _ := newRun(t, b)
			// The hung request times out as the cap passes, so the cap holds whether the run checks it
			// mid-request or between requests.
			r.Limits.MaxRuntime, r.Limits.Timeout = 10*time.Minute, 10*time.Minute
			r.Limits.BackoffBase, r.Limits.BackoffCap = 0, 0
			w := launchWatched(t, t.Context(), r, b)
			w.reach(t, sent("GET", "/redfish/v1/odata"))
			wantEnded(t, w.finish(t), r.Out.Path, 10, "max-runtime")
			if sent("GET", "/redfish/v1/Registries")(b.Log()) {
				t.Error("the run went on to the next seed after its runtime cap")
			}
			lastIs(t, b, "DELETE", session1)
			if end := readOut(t, r.Out).Capture.End; !end.Equal(epoch.Add(10 * time.Minute)) {
				t.Errorf("capture.json end %v, want %v", end, epoch.Add(10*time.Minute))
			}
			loggedOut(t, b, r.Out.Path)
		}))
		t.Run("the runtime cap, passed while an answer is held back", inBubble(func(t *testing.T) {
			const runtime = 10 * time.Minute
			b := serve(t, addRules(delayed(jsonAnswer("GET", "/redfish/v1/odata", 1, "{}"), runtime)))
			r, _ := newRun(t, b)
			r.Limits.MaxRuntime, r.Limits.Timeout = runtime, 2*runtime
			w := launchWatched(t, t.Context(), r, b)
			held(t, b, w.done, runtime)
			wantEnded(t, w.finish(t), r.Out.Path, 10, "max-runtime")
			if sent("GET", "/redfish/v1/Registries")(b.Log()) {
				t.Error("the run went on to the next seed after its runtime cap")
			}
			lastIs(t, b, "DELETE", session1)
			loggedOut(t, b, r.Out.Path)
		}))
		t.Run("a cancelled context", func(t *testing.T) {
			b := serve(t, addRules(fault("GET", "/redfish/v1/odata", 0, stubbmc.FaultHang)))
			r, _ := newRun(t, b)
			ctx, cancel := context.WithCancel(t.Context())
			done := launch(ctx, r)
			until(t, b, done, "the hung request", sent("GET", "/redfish/v1/odata"))
			cancel()
			wantEnded(t, finish(t, done), r.Out.Path, 10, "signal")
			lastIs(t, b, "DELETE", session1)
			loggedOut(t, b, r.Out.Path)
		})
		for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
			t.Run(sig.String(), func(t *testing.T) {
				b := serve(t, addRules(fault("GET", "/redfish/v1/odata", 0, stubbmc.FaultHang)))
				code, out := signalled(t, b, sig)
				if code != 10 {
					t.Errorf("the command exited %d after %v, want 10", code, sig)
				}
				recordedStop(t, out, 10, "signal")
				lastIs(t, b, "DELETE", session1)
				loggedOut(t, b, out)
			})
		}
		t.Run("a write error on the output disk", inBubble(func(t *testing.T) {
			b := serve(t, addRules(delayed(jsonAnswer("GET", "/redfish/v1/odata", 1, "{}"), time.Second)))
			r, _ := newRun(t, b)
			res := bodiesUnwritable(t, r, b)
			wantEnded(t, res, r.Out.Path, 10, "write-error")
			lastIs(t, b, "DELETE", session1)
			loggedOut(t, b, r.Out.Path)
			if lines := readOut(t, r.Out).Requests; lines[len(lines)-1].URL != "/redfish/v1/$metadata" {
				t.Errorf("the last line is %s %s; want none after the write failed", lines[len(lines)-1].Method,
					lines[len(lines)-1].URL)
			}
		}))
	})

	t.Run("after a failed line, every body file has its line", inBubble(func(t *testing.T) {
		b := serve(t, addRules(delayed(jsonAnswer("GET", "/redfish/v1/odata", 1, "{}"), time.Second)))
		r, _ := newRun(t, b)
		w := launchWatched(t, t.Context(), r, b)
		held(t, b, w.done, time.Second)
		restore := unappendable(t, r.Out.Path, "requests.jsonl")
		res := w.finish(t)
		restore()
		wantEnded(t, res, r.Out.Path, 10, "write-error")
		lastIs(t, b, "DELETE", session1)
		d := readOut(t, r.Out)
		entries, err := os.ReadDir(filepath.Join(r.Out.Path, "bodies"))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if !slices.ContainsFunc(d.Requests, func(l capdir.Request) bool {
				return l.Body != nil && l.Body.File == "bodies/"+e.Name()
			}) {
				t.Errorf("bodies/%s has no line", e.Name())
			}
		}
	}))

	t.Run("T-CAP-032", func(t *testing.T) {
		failedLogout := func(t *testing.T, r *capture.Run, res result, logout string) {
			t.Helper()
			if res.sum.Exit != 12 || res.sum.Stop != "complete" || res.sum.Logout == nil {
				t.Fatalf("run = %v; want exit 12, complete, the logout's failure", res)
			}
			if c := readOut(t, r.Out).Capture; c.Exit != 12 || c.Stop != "complete" || c.Logout != logout {
				t.Fatalf("capture.json has exit %d, stop %q, logout %q; want 12, complete, %s", c.Exit, c.Stop, c.Logout, logout)
			}
		}
		t.Run("the DELETE fails", func(t *testing.T) {
			b := serve(t, func(sc *stubbmc.Script) { sc.Sessions.Delete = stubbmc.DeleteFail })
			r, _ := newRun(t, b)
			failedLogout(t, r, complete(t, r), "failed")
		})
		t.Run("the DELETE's connection is reset", func(t *testing.T) {
			b := serve(t, addRules(fault("DELETE", session1, 0, stubbmc.FaultReset)))
			r, _ := newRun(t, b)
			failedLogout(t, r, complete(t, r), "failed")
		})
		t.Run("the DELETE hangs past the timeout", inBubble(func(t *testing.T) {
			b := serve(t, func(sc *stubbmc.Script) { sc.Sessions.Delete = stubbmc.DeleteHang })
			r, _ := newRun(t, b)
			w := launchWatched(t, t.Context(), r, b)
			w.reach(t, sent("DELETE", session1))
			failedLogout(t, r, w.finish(t), "timeout")
		}))
		t.Run("reported on stderr", func(t *testing.T) {
			withCredentials(t)
			b := serve(t, func(sc *stubbmc.Script) { sc.Sessions.Delete = stubbmc.DeleteFail })
			got := command(t, cliArgs(t, "https://"+b.Addr(), "plat", "--out", filepath.Join(t.TempDir(), "out"))...)
			if got.code != 12 {
				t.Fatalf("command exited %d, want 12 (stderr %q)", got.code, got.stderr)
			}
			lines := logLines(t, got.stderr)
			if !slices.ContainsFunc(lines, func(l map[string]any) bool {
				return l["msg"] == "logout failed" && mentions(l, "500") && mentions(l, "the capture's request log names it")
			}) || strings.Contains(got.stderr, session1) {
				t.Fatalf("stderr %q; want a line telling of the 500 its DELETE got and where the session is named, and the "+
					"session itself unquoted", got.stderr)
			}
			if !slices.ContainsFunc(lines, func(l map[string]any) bool {
				return l["msg"] == "run ended" && l["stop"] == "complete" && l["exit"] == float64(12)
			}) {
				t.Fatalf("stderr %q; want the run's end, with its stop and exit code", got.stderr)
			}
		})
	})

	t.Run("T-CAP-033", func(t *testing.T) {
		b := serve(t, nil)
		r, _ := newRun(t, b)
		r.Auth.Basic = true
		wantClean(t, complete(t, r))
		log := b.Log()
		if err := stubbmc.Exactly(log, reqs(basicRun())); err != nil {
			t.Error(err)
		}
		if logout := readOut(t, r.Out).Capture.Logout; logout != "none" {
			t.Errorf("capture.json logout %q, want none: no session was made", logout)
		}
		want := "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+password))
		for i, e := range log {
			authz, _ := header(e, "Authorization")
			if _, token := header(e, "X-Auth-Token"); token {
				t.Errorf("request %d, %s %s, carries a session token", i+1, e.Method, e.Target)
			}
			if i == 0 && authz != "" {
				t.Errorf("request 1, %s %s, carries Authorization to the unauthenticated service root", e.Method, e.Target)
			}
			if i > 0 && authz != want {
				t.Errorf("request %d, %s %s, carries Authorization %q, want Basic", i+1, e.Method, e.Target, authz)
			}
		}
	})

	t.Run("T-CAP-035", func(t *testing.T) {
		unauthorised := []wire.Header{{Name: "WWW-Authenticate", Value: `Basic realm="bmc"`},
			{Name: "Content-Length", Value: "0"}}
		const window = time.Minute
		session2, session3 := coll+"/2", coll+"/3"
		t.Run("a 401 again after the re-login, and to what the run had read, stops the run", func(t *testing.T) {
			b := serve(t, addRules(answer("GET", "/redfish/v1/Systems", 0, 401, unauthorised, ""),
				answer("GET", coll, 2, 401, unauthorised, "")))
			r, _ := newRun(t, b)
			wantEnded(t, complete(t, r), r.Out.Path, 11, "auth")
			lastIs(t, b, "DELETE", session2)
			noneLive(t, b)
		})
		t.Run("one 401 does not stop it", func(t *testing.T) {
			b := serve(t, addRules(answer("GET", "/redfish/v1/Systems", 1, 401, unauthorised, "")))
			r, _ := newRun(t, b)
			wantClean(t, complete(t, r))
			if !sent("DELETE", session1)(b.Log()) {
				t.Errorf("the old session %s was not deleted", session1)
			}
			lastIs(t, b, "DELETE", session2)
			noneLive(t, b)
		})
		// Each 401 below is on its own resource, so only the window can keep the run from a login. The clock passes
		// the window before the first, so a window counted from the run's start would not.
		t.Run("a 401 on another resource, the clock unmoved since the re-login, sets off no login", inBubble(func(t *testing.T) {
			b := serve(t, addRules(delayed(answer("GET", "/redfish/v1/Systems", 1, 401, unauthorised, ""), 2*window),
				answer("GET", "/redfish/v1/odata", 1, 401, unauthorised, "")))
			r, _ := newRun(t, b)
			r.Limits.Timeout = 10 * window
			w := launchWatched(t, t.Context(), r, b)
			w.reach(t, sent("GET", "/redfish/v1/Systems"))
			held(t, b, w.done, 2*window)
			wantClean(t, w.finish(t))
			if n := countRequests(b.Log(), "POST", coll); n != 2 {
				t.Errorf("%d logins, want the first and one re-login", n)
			}
			lastIs(t, b, "DELETE", session2)
		}))
		for name, after := range map[string]time.Duration{
			"a 401 past the window after the re-login logs in again":    2 * window,
			"a 401 exactly the window after the re-login logs in again": window,
		} {
			t.Run(name, inBubble(func(t *testing.T) {
				b := serve(t, addRules(answer("GET", "/redfish/v1/Systems", 1, 401, unauthorised, ""),
					delayed(answer("GET", "/redfish/v1/odata", 1, 401, unauthorised, ""), after)))
				r, _ := newRun(t, b)
				r.Limits.Timeout = 10 * window
				w := launchWatched(t, t.Context(), r, b)
				w.reach(t, sent("GET", "/redfish/v1/odata"))
				held(t, b, w.done, after)
				wantClean(t, w.finish(t))
				if n := countRequests(b.Log(), "POST", coll); n != 3 {
					t.Errorf("%d logins, want the first and two re-logins", n)
				}
				lastIs(t, b, "DELETE", session3)
				noneLive(t, b)
			}))
		}
		t.Run("a 401 under Basic auth to the first request with credentials ends the run", func(t *testing.T) {
			b := serve(t, addRules(answer("GET", coll, 1, 401, unauthorised, "")))
			r, _ := newRun(t, b)
			r.Auth.Basic = true
			wantEnded(t, complete(t, r), r.Out.Path, 11, "auth")
			if err := stubbmc.NoneMatched(b.Log(), stubbmc.Match{Method: "POST"}); err != nil {
				t.Fatal(err)
			}
		})
	})

	t.Run("T-CAP-036", func(t *testing.T) {
		for name, c := range map[string]struct {
			listing string
			basic   bool
			want    capdir.SessionCount
		}{
			"the count the collection reports, over the members it lists": {`{"@odata.id":"` + coll +
				`","Members@odata.count":7,"Members":[{"@odata.id":"` + session1 + `"}]}`, false,
				capdir.SessionCount{Count: 7, Own: true}},
			"under Basic auth a member without an id is not the run's": {`{"Members":[{}]}`, true, capdir.SessionCount{Count: 1}},
			"the members listed when no count is reported, none of them the run's": {`{"@odata.id":"` + coll +
				`","Members":[{"@odata.id":"` + coll + `/7"},{"@odata.id":"` + coll + `/8"}]}`, false,
				capdir.SessionCount{Count: 2}},
		} {
			t.Run(name, func(t *testing.T) {
				b := serve(t, addRules(jsonAnswer("GET", coll, 0, c.listing)))
				r, _ := newRun(t, b)
				r.Auth.Basic = c.basic
				wantClean(t, complete(t, r))
				want := capdir.Sessions{Start: &c.want, End: &c.want}
				if got := readOut(t, r.Out).Capture.Sessions; !reflect.DeepEqual(got, want) {
					t.Fatalf("capture.json sessions = %+v, want %+v at both ends", got, want)
				}
			})
		}
		t.Run("a member the crawl meets, there at the start or not, is skipped by rule session", inBubble(func(t *testing.T) {
			// The root links the session collection, so the crawl reads it and meets every member.
			b := serve(t, addRules(delayed(jsonAnswer("GET", "/redfish/v1/odata", 1, "{}"), time.Second),
				jsonAnswer("GET", "/redfish/v1/", 0,
					`{"@odata.id":"/redfish/v1/","Links":{"Sessions":{"@odata.id":"`+coll+`"}}}`)))
			for range 3 {
				foreignSession(t, b)
			}
			r, _ := newRun(t, b)
			w := launchWatched(t, t.Context(), r, b)
			held(t, b, w.done, time.Second)
			foreignSession(t, b)
			wantClean(t, w.finish(t))
			want := capdir.Sessions{Start: &capdir.SessionCount{Count: 4, Own: true},
				End: &capdir.SessionCount{Count: 5, Own: true}}
			if got := readOut(t, r.Out).Capture.Sessions; !reflect.DeepEqual(got, want) {
				t.Fatalf("capture.json sessions = %+v, want %+v", got, want)
			}
			if err := stubbmc.NoneMatched(b.Log(), stubbmc.Match{Method: "GET", Path: coll + "/*"}); err != nil {
				t.Fatal(err)
			}
			members := 0
			for _, l := range readOut(t, r.Out).Links {
				if l.From != coll {
					continue
				}
				if l.Action == "skipped" && l.Rule == "session" && strings.HasPrefix(l.Key, coll+"/") {
					members++
				} else if l.Key != coll {
					t.Errorf("link %+v from the session collection, want each member skipped by rule session", l)
				}
			}
			if members != 5 {
				t.Errorf("%d members of the session collection skipped by rule session, want the 5 the crawl read", members)
			}
		}))
	})

	t.Run("T-CAP-037", func(t *testing.T) {
		for _, loc := range []stubbmc.SessionLocation{stubbmc.LocationAbsolute, stubbmc.LocationPath} {
			t.Run(string(loc), func(t *testing.T) {
				b := serve(t, func(sc *stubbmc.Script) { sc.Sessions.Location = loc })
				r, _ := newRun(t, b)
				wantClean(t, complete(t, r))
				if !sent("DELETE", session1)(b.Log()) {
					t.Fatalf("no DELETE of %s in %+v", session1, b.Log())
				}
				noneLive(t, b)
			})
		}
	})

	t.Run("logs in to the session collection the service root names", func(t *testing.T) {
		const logins = "/redfish/v1/AccountService/Logins"
		b := serve(t, func(sc *stubbmc.Script) {
			sc.Auth, sc.Sessions = nil, nil
			sc.Rules = append(sc.Rules,
				jsonAnswer("GET", "/redfish/v1/", 0,
					`{"@odata.id":"/redfish/v1/","Links":{"Sessions":{"@odata.id":"`+logins+`"}}}`),
				loggedIn(logins, logins+"/1"),
				jsonAnswer("GET", logins, 0, `{"@odata.id":"`+logins+`","Members":[{"@odata.id":"`+logins+`/1"}]}`),
				answer("DELETE", logins+"/1", 0, 204, nil, ""))
		})
		r, _ := newRun(t, b)
		wantClean(t, complete(t, r))
		if countRequests(b.Log(), "POST", logins) != 1 || sent("POST", coll)(b.Log()) {
			t.Fatalf("want one login, to %s: %+v", logins, b.Log())
		}
		lastIs(t, b, "DELETE", logins+"/1")
	})

	// A login answered 2xx made a session, so one the run cannot take is reported as left behind.
	t.Run("a refused login ends the run: exit 11, stop auth, nothing deleted", func(t *testing.T) {
		for name, c := range map[string]struct {
			script   func(*stubbmc.Script)
			password string
			logout   string
		}{
			"a wrong password": {nil, "wrong", "none"},
			"no token": {addRules(answer("POST", coll, 0, 201, []wire.Header{{Name: "Location", Value: session1},
				{Name: "Content-Length", Value: "2"}}, "{}")), password, "failed"},
			"no Location": {addRules(answer("POST", coll, 0, 201, []wire.Header{
				{Name: "X-Auth-Token", Value: "stub-session-token-x"}, {Name: "Content-Length", Value: "2"}}, "{}")),
				password, "failed"},
			"a 403 naming a session": {addRules(answer("POST", coll, 0, 403, []wire.Header{
				{Name: "X-Auth-Token", Value: "stub-session-token-x"}, {Name: "Location", Value: session1},
				{Name: "Content-Length", Value: "2"}}, "{}")), password, "none"},
		} {
			t.Run(name, func(t *testing.T) {
				b := serve(t, c.script)
				r, _ := newRun(t, b)
				r.Auth.Password = c.password
				res := complete(t, r)
				wantEnded(t, res, r.Out.Path, 11, "auth")
				if err := stubbmc.NoneMatched(b.Log(), stubbmc.Match{Method: "DELETE"}); err != nil {
					t.Fatal(err)
				}
				logout := readOut(t, r.Out).Capture.Logout
				if logout != c.logout || (res.sum.Logout != nil) != (c.logout == "failed") {
					t.Errorf("capture.json logout %q, summary %v; want %s, reported when failed", logout, res.sum.Logout,
						c.logout)
				}
			})
		}
	})

	t.Run("a session Location on another host ends the run, exit 11, nothing deleted there or here", func(t *testing.T) {
		b := serve(t, addRules(loggedIn(coll, "https://bmc.example"+session1)))
		r, d := newRun(t, b)
		res := complete(t, r)
		wantEnded(t, res, r.Out.Path, 11, "auth")
		if logout := captureOf(t, r.Out.Path).Logout; logout != "failed" || res.sum.Logout == nil {
			t.Errorf("capture.json logout %q, summary %v; want the session left behind reported", logout, res.sum.Logout)
		}
		if err := stubbmc.NoneMatched(b.Log(), stubbmc.Match{Method: "DELETE"}); err != nil {
			t.Fatal(err)
		}
		if addrs := d.addrs(); slices.ContainsFunc(addrs, func(a string) bool { return a != b.Addr() }) {
			t.Fatalf("dialled %v, want the target %s alone", addrs, b.Addr())
		}
	})

}

// verifiedRun is a run against b, given as 127.0.0.1, that verifies its certificate by the CAs given in PEM.
func verifiedRun(t *testing.T, b *bmc, cas ...[]byte) *capture.Run {
	t.Helper()
	r, d := newRun(t, b)
	_, port, err := net.SplitHostPort(b.Addr())
	if err != nil {
		t.Fatal(err)
	}
	r.Insecure, r.RootCAs, r.Target.Host = false, x509.NewCertPool(), net.JoinHostPort("127.0.0.1", port)
	for _, ca := range cas {
		r.RootCAs.AppendCertsFromPEM(ca)
	}
	r.Dial = func(ctx context.Context, network, _ string) (net.Conn, error) { return d.dial(ctx, network, b.Addr()) }
	return r
}

func TestRecording(t *testing.T) {
	t.Run("T-CAP-070", func(t *testing.T) {
		headers := []wire.Header{{Name: "Allow", Value: "GET"}, {Name: "allow", Value: "PATCH"},
			{Name: "ETag", Value: `"x"`}, {Name: "Server", Value: "y"}}
		b := serve(t, addRules(answer("GET", "/redfish/v1/Registries", 0, 200, headers, "")))
		r, _ := newRun(t, b)
		wantClean(t, complete(t, r))
		want := [][2]string{{"Allow", "GET"}, {"allow", "PATCH"}, {"ETag", `"x"`}, {"Server", "y"}}
		if got := lineFor(t, readOut(t, r.Out), "GET", "/redfish/v1/Registries").RespHeaders; !reflect.DeepEqual(got, want) {
			t.Fatalf("respHeaders = %q, want %q", got, want)
		}
	})

	t.Run("T-CAP-071", inBubble(func(t *testing.T) {
		const wait = 1500 * time.Millisecond
		b := serve(t, addRules(delayed(jsonAnswer("GET", "/redfish/v1/Registries", 1, "{}"), wait)))
		r, dialled := newRun(t, b)
		w := launchWatched(t, t.Context(), r, b)
		held(t, b, w.done, wait)
		wantClean(t, w.finish(t))
		steps := wholeRun(session1)
		d := readOut(t, r.Out)
		if len(d.Requests) != len(steps) {
			t.Fatalf("requests.jsonl has %d lines, want %d", len(d.Requests), len(steps))
		}
		if d.Requests[0].Seq != 1 {
			t.Errorf("requests.jsonl starts at seq %d, want 1", d.Requests[0].Seq)
		}
		if n := len(dialled.addrs()); n != 1 {
			t.Fatalf("%d connections, want the one the stub keeps open", n)
		}
		from := map[string]string{"/redfish/v1/": "", "/redfish": "", "/redfish/v1/$metadata": "", "/redfish/v1/odata": "",
			"/redfish/v1/Registries": "", "/redfish/v1/JsonSchemas": "", system: "/redfish/v1/Systems"}
		for i, req := range d.Requests {
			if req.Reason != http.StatusText(req.Status) || req.Reused != (i > 0) {
				t.Errorf("line %d: status %d, reason %q, reused %v; want the stub's reason, reused after the first",
					i+1, req.Status, req.Reason, req.Reused)
			}
			if req.Method != steps[i].Method || req.URL != steps[i].Target || req.Phase != steps[i].phase {
				t.Errorf("line %d: %s %s in phase %q, want %s %s in %q", i+1, req.Method, req.URL, req.Phase,
					steps[i].Method, steps[i].Target, steps[i].phase)
			}
			if want, ok := from[req.URL]; ok && req.From != want {
				t.Errorf("line %d, %s %s: from %q, want %q", i+1, req.Method, req.URL, req.From, want)
			}
			ms := 0
			if req.URL == "/redfish/v1/Registries" {
				ms = int(wait.Milliseconds())
			}
			if tm := req.Timing; tm != (capdir.Timing{TTFB: ms, Total: ms}) {
				t.Errorf("line %d, %s %s: timing %+v, want ttfb and total %d ms, the clock moved by nothing else",
					i+1, req.Method, req.URL, tm, ms)
			}
			if i > 0 && req.Seq != d.Requests[i-1].Seq+1 {
				t.Errorf("line %d: seq %d after %d", i+1, req.Seq, d.Requests[i-1].Seq)
			}
			if req.Body == nil {
				t.Errorf("line %d, %s %s: no body recorded for status %d", i+1, req.Method, req.URL, req.Status)
				continue
			}
			body, err := d.Body(req)
			sum := sha256.Sum256(body)
			if err != nil || len(body) != req.Body.Len || hex.EncodeToString(sum[:]) != req.Body.SHA256 {
				t.Errorf("line %d: body file of %d bytes (%v) does not match len %d and its hash",
					i+1, len(body), err, req.Body.Len)
			}
		}
	}))

	t.Run("T-CAP-072", func(t *testing.T) {
		// The closing answer before it puts the reset on a new connection, which is never replaced.
		b := serve(t, addRules(answerThenClose("/redfish/v1/$metadata"), fault("GET", "/redfish/v1/odata", 0,
			stubbmc.FaultReset)))
		r, _ := newRun(t, b)
		r.Limits.Retries, r.Limits.BackoffBase, r.Limits.BackoffCap = 0, 0, 0
		finish(t, launch(t.Context(), r))
		reset := lineFor(t, readOut(t, r.Out), "GET", "/redfish/v1/odata")
		if reset.Status != 0 || reset.Reason != "" || reset.Body != nil || reset.Error == "" {
			t.Fatalf("the reset request's line = %+v; want status 0, no reason, no body and the transport error", reset)
		}
		if n := countRequests(b.Log(), "GET", "/redfish/v1/odata"); n != 1 {
			t.Fatalf("the stub saw GET /redfish/v1/odata %d times, want once: no retries were allowed", n)
		}
	})

	t.Run("a redirect is recorded, not followed", func(t *testing.T) {
		for name, location := range map[string]string{
			"to another path": "/redfish/v1/Elsewhere",
			"to another host": "https://bmc.example/redfish/v1/Registries",
		} {
			t.Run(name, func(t *testing.T) {
				b := serve(t, addRules(answer("GET", "/redfish/v1/Registries", 0, 302,
					[]wire.Header{{Name: "Location", Value: location}, {Name: "Content-Length", Value: "0"}}, "")))
				r, d := newRun(t, b)
				wantClean(t, complete(t, r))
				if err := stubbmc.Exactly(b.Log(), reqs(wholeRun(session1))); err != nil {
					t.Fatal(err)
				}
				if addrs := d.addrs(); slices.ContainsFunc(addrs, func(a string) bool { return a != b.Addr() }) {
					t.Fatalf("dialled %v, want the target %s alone", addrs, b.Addr())
				}
				l := lineFor(t, readOut(t, r.Out), "GET", "/redfish/v1/Registries")
				if l.Status != 302 || !hasPair(l.RespHeaders, "Location", location) {
					t.Fatalf("the redirect's line has status %d, headers %q; want 302 and its Location", l.Status, l.RespHeaders)
				}
			})
		}
	})

	t.Run("a chunked body, decoded, its trailers after the headers", func(t *testing.T) {
		b := serve(t, addRules(answer("GET", "/redfish/v1/Registries", 0, 200, []wire.Header{
			{Name: "Content-Type", Value: "application/json"}, {Name: "Transfer-Encoding", Value: "chunked"}},
			"3;ext=1\r\n{\"a\r\n4\r\n\":1}\r\n0\r\nX-Trailer: t\r\n\r\n")))
		r, _ := newRun(t, b)
		wantClean(t, complete(t, r))
		d := readOut(t, r.Out)
		l := lineFor(t, d, "GET", "/redfish/v1/Registries")
		want := [][2]string{{"Content-Type", "application/json"}, {"Transfer-Encoding", "chunked"}, {"X-Trailer", "t"}}
		if !reflect.DeepEqual(l.RespHeaders, want) {
			t.Errorf("respHeaders = %q, want %q", l.RespHeaders, want)
		}
		body, err := d.Body(l)
		if err != nil || string(body) != `{"a":1}` || l.Body.File != "bodies/"+strconv.Itoa(l.Seq)+".json" {
			t.Errorf("body %q (%v) in %+v, want the decoded JSON", body, err, l.Body)
		}
	})

	t.Run("a header value that is not UTF-8, escaped and listed", func(t *testing.T) {
		b := serve(t, addRules(answer("GET", "/redfish/v1/Registries", 0, 200, []wire.Header{
			{Name: "X-Raw", Value: "caf\x80 \\"}, {Name: "X-Path", Value: `C:\temp`}, {Name: "Content-Length", Value: "2"}},
			"{}")))
		r, _ := newRun(t, b)
		wantClean(t, complete(t, r))
		l := lineFor(t, readOut(t, r.Out), "GET", "/redfish/v1/Registries")
		want := [][2]string{{"X-Raw", `caf\x80 \\`}, {"X-Path", `C:\temp`}, {"Content-Length", "2"}}
		if !reflect.DeepEqual(l.RespHeaders, want) || !reflect.DeepEqual(l.RawHeaders, []int{0}) {
			t.Fatalf("respHeaders = %q with rawHeaders %v, want %q with [0]", l.RespHeaders, l.RawHeaders, want)
		}
	})

	t.Run("T-CAP-074", func(t *testing.T) {
		cert, leaf := testCertificate(t)
		b := serve(t, withCertificate(cert))
		r, _ := newRun(t, b)
		wantClean(t, complete(t, r))
		events := b.Events()
		i := slices.IndexFunc(events, func(e stubbmc.ConnEvent) bool { return e.Kind == stubbmc.EventHandshake })
		sum := sha256.Sum256(leaf.Raw)
		if i < 0 || events[i].Fingerprint != hex.EncodeToString(sum[:]) {
			t.Fatalf("the stub presented no handshake with the test leaf: %+v", events)
		}
		c, err := tls.Dial("tcp", b.Addr(), insecure)
		if err != nil {
			t.Fatal(err)
		}
		state := c.ConnectionState()
		c.Close()
		want := capdir.TLSFacts{Version: tls.VersionName(state.Version), Cipher: tls.CipherSuiteName(state.CipherSuite),
			LeafSHA256: events[i].Fingerprint, Subject: leaf.Subject.String(), Issuer: leaf.Issuer.String()}
		if got := readOut(t, r.Out).Capture.TLS; got != want {
			t.Fatalf("capture.json tls = %+v, want %+v", got, want)
		}
	})

	t.Run("T-CAP-075", func(t *testing.T) {
		b := serve(t, addRules(
			jsonAnswer("GET", "/redfish/v1/Systems", 0, `{"@odata.id":"/redfish/v1/Systems","Members@odata.count":2,`+
				`"Members":[{"@odata.id":"/redfish/v1/Systems/A"},{"@odata.id":"/redfish/v1/Systems/B"}]}`),
			jsonAnswer("GET", "/redfish/v1/Systems/A", 0, `{"@odata.id":"/redfish/v1/Systems/A","Id":"A","PowerState":"On"}`),
			jsonAnswer("GET", "/redfish/v1/Systems/B", 1, `{"@odata.id":"/redfish/v1/Systems/B","Id":"B","PowerState":"Off"}`),
			jsonAnswer("GET", "/redfish/v1/Systems/B", 0, `{"@odata.id":"/redfish/v1/Systems/B","Id":"B","PowerState":"On"}`),
		))
		r, _ := newRun(t, b)
		wantClean(t, complete(t, r))
		want := capdir.HostState{
			Start:   map[string]string{"/redfish/v1/Systems/A": "On", "/redfish/v1/Systems/B": "Off"},
			End:     map[string]string{"/redfish/v1/Systems/A": "On", "/redfish/v1/Systems/B": "On"},
			Changed: new(true),
		}
		if got := readOut(t, r.Out).Capture.HostState; !reflect.DeepEqual(got, want) {
			t.Fatalf("capture.json hostState = %+v, want %+v", got, want)
		}
	})

	t.Run("a system that does not answer 200 with a PowerState is recorded empty, and the run goes on", func(t *testing.T) {
		member := func(id string) string { return "/redfish/v1/Systems/" + id }
		noBody := []wire.Header{{Name: "Content-Length", Value: "0"}}
		on := func(id string, ordinal int) stubbmc.Rule {
			return jsonAnswer("GET", member(id), ordinal, `{"@odata.id":"`+member(id)+`","Id":"`+id+`","PowerState":"On"}`)
		}
		bare := func(id string, ordinal int) stubbmc.Rule {
			return jsonAnswer("GET", member(id), ordinal, `{"@odata.id":"`+member(id)+`","Id":"`+id+`"}`)
		}
		status := func(id string, ordinal, code int) stubbmc.Rule {
			return answer("GET", member(id), ordinal, code, noBody, "")
		}
		for name, c := range map[string]struct {
			rules      []stubbmc.Rule
			start, end map[string]string
			changed    bool
		}{
			"unknown at both ends, unchanged": {
				[]stubbmc.Rule{status("A", 0, 404), status("B", 0, 500), bare("C", 0)},
				map[string]string{member("A"): "", member("B"): "", member("C"): ""},
				map[string]string{member("A"): "", member("B"): "", member("C"): ""},
				false,
			},
			"known at the start, unknown at the end, changed": {
				[]stubbmc.Rule{status("A", 0, 404), on("B", 1), status("B", 0, 500), on("C", 0)},
				map[string]string{member("A"): "", member("B"): "On", member("C"): "On"},
				map[string]string{member("A"): "", member("B"): "", member("C"): "On"},
				true,
			},
			"unknown at the start, known at the end, changed": {
				[]stubbmc.Rule{status("A", 0, 404), on("B", 0), bare("C", 1), on("C", 0)},
				map[string]string{member("A"): "", member("B"): "On", member("C"): ""},
				map[string]string{member("A"): "", member("B"): "On", member("C"): "On"},
				true,
			},
		} {
			t.Run(name, func(t *testing.T) {
				b := serve(t, addRules(append([]stubbmc.Rule{jsonAnswer("GET", "/redfish/v1/Systems", 0,
					`{"@odata.id":"/redfish/v1/Systems","Members@odata.count":3,"Members":[{"@odata.id":"`+member("A")+
						`"},{"@odata.id":"`+member("B")+`"},{"@odata.id":"`+member("C")+`"}]}`)}, c.rules...)...))
				r, _ := newRun(t, b)
				wantClean(t, complete(t, r))
				for _, id := range []string{"A", "B", "C"} {
					if n := countRequests(b.Log(), "GET", member(id)); n != 2 {
						t.Errorf("%s was read %d times, want 2: at the start and at the end", member(id), n)
					}
				}
				want := capdir.HostState{Start: c.start, End: c.end, Changed: new(c.changed)}
				if got := readOut(t, r.Out).Capture.HostState; !reflect.DeepEqual(got, want) {
					t.Fatalf("capture.json hostState = %+v, want %+v", got, want)
				}
			})
		}
	})

	t.Run("T-CAP-078", func(t *testing.T) {
		b := serve(t, nil)
		r, _ := newRun(t, b)
		r.Platform, r.Role, r.Note = "relay-bundle7", "relay", "rack 7, host on"
		r.Limits.Timeout = 7*time.Second + 5*time.Millisecond
		r.Limits.BackoffBase, r.Limits.BackoffCap = 3*time.Second, 90*time.Second
		r.Limits.Retries = 2
		wantClean(t, complete(t, r))
		c := readOut(t, r.Out).Capture
		if !strings.HasPrefix(c.Tool, "roost capture ") || c.TLS.LeafSHA256 == "" {
			t.Errorf("capture.json tool %q and tls %+v; want roost capture with its version, and the leaf", c.Tool, c.TLS)
		}
		if !c.Start.Equal(epoch) || !c.End.Equal(epoch) {
			t.Errorf("capture.json start %v and end %v, want both %v: the driven clock never moved", c.Start, c.End, epoch)
		}
		c.Tool, c.TLS, c.Start, c.End = "", capdir.TLSFacts{}, time.Time{}, time.Time{}
		state := map[string]string{system: "On"}
		own1 := &capdir.SessionCount{Count: 1, Own: true}
		want := capdir.Capture{Format: 1, Target: "https://" + b.Addr(),
			PlatformID: "relay-bundle7", Role: "relay", Note: "rack 7, host on",
			HostState: capdir.HostState{Start: state, End: state, Changed: new(false)},
			Logout:    "ok",
			Sessions:  capdir.Sessions{Start: own1, End: own1},
			Limits: capdir.Limits{IntervalMS: 0, TimeoutMS: 7005, BackoffBaseMS: 3000, BackoffCapMS: 90000, Retries: 2,
				ErrorRun: 1001, MaxRequests: 1000, MaxRuntimeMS: 3600000, ReloginWindowMS: 60000, MaxBody: 1 << 20, LogPages: 2,
				LogEntries: 20, MaxMembers: new(200), MaxLinks: 100000, MaxLinkBytes: 64 << 20, LatencyFactor: 0,
				HealthFails: 3, MaxUnhealthyMS: 3600000, ProbeTimeoutMS: 90000},
			Caps: []capdir.Cap{}, Stop: "complete", Exit: 0, Probes: capdir.Probes{Catalogue: 1}, Pass2: "none"}
		// The run's --auth and --family are recorded too.
		got, wanted := captureFields(t, c), captureFields(t, want)
		wanted["auth"], wanted["family"] = "session", ""
		if !reflect.DeepEqual(got, wanted) {
			t.Fatalf("capture.json =\n%v\nwant\n%v", got, wanted)
		}
	})

	t.Run("T-CAP-079", func(t *testing.T) {
		b := serve(t, nil)
		r, d := newRun(t, b)
		wantClean(t, complete(t, r))
		addrs := d.addrs()
		if len(addrs) == 0 || slices.ContainsFunc(addrs, func(a string) bool { return a != b.Addr() }) {
			t.Fatalf("dialled %v, want the target %s alone", addrs, b.Addr())
		}
		if info, err := os.Lstat(filepath.Join(r.Out.Path, marker.Name)); err != nil || !info.Mode().IsRegular() {
			t.Fatalf("no marker file at the root (%v)", err)
		}
		err := filepath.WalkDir(r.Out.Path, func(p string, e fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			info, err := e.Info()
			if err != nil {
				return err
			}
			want := fs.FileMode(0o600)
			if e.IsDir() {
				want = fs.ModeDir | 0o700
			}
			if info.Mode() != want {
				t.Errorf("%s has mode %v, want %v", p, info.Mode(), want)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})
}

func TestOutput(t *testing.T) {
	t.Run("T-CAP-080", func(t *testing.T) {
		b := serve(t, nil)
		r, _ := newRun(t, b)
		wantClean(t, complete(t, r))
		entries, err := os.ReadDir(r.Out.Path)
		if err != nil {
			t.Fatal(err)
		}
		names := map[string]bool{}
		for _, e := range entries {
			names[e.Name()] = e.IsDir()
		}
		for name, dir := range map[string]bool{marker.Name: false, "capture.json": false, "requests.jsonl": false,
			"links.jsonl": false, "bodies": true} {
			if isDir, ok := names[name]; !ok || isDir != dir {
				t.Errorf("%s missing, or a directory %v, want %v", name, isDir, dir)
			}
		}
		allowed := []string{marker.Name, "capture.json", "requests.jsonl", "links.jsonl", "bodies", "probes.jsonl",
			"volatile.json", "journal"}
		for name := range names {
			if !slices.Contains(allowed, name) {
				t.Errorf("%s is not in the layout", name)
			}
		}
		d := readOut(t, r.Out)
		if d.Capture.Format != capdir.Format {
			t.Errorf("format %d, want %d", d.Capture.Format, capdir.Format)
		}
		bodies, err := os.ReadDir(filepath.Join(r.Out.Path, "bodies"))
		if err != nil {
			t.Fatal(err)
		}
		bodyName := regexp.MustCompile(`^([0-9]+)\.(json|xml|html|txt|bin)$`)
		for _, e := range bodies {
			m := bodyName.FindStringSubmatch(e.Name())
			if m == nil || !slices.ContainsFunc(d.Requests, func(req capdir.Request) bool {
				return req.Body != nil && req.Body.File == "bodies/"+e.Name() && strconv.Itoa(req.Seq) == m[1]
			}) {
				t.Errorf("bodies/%s is not <seq>.<ext> of a recorded request", e.Name())
			}
		}
	})

	t.Run("T-CAP-081", func(t *testing.T) {
		t.Run("a bad flag", func(t *testing.T) {
			withCredentials(t)
			b := serve(t, nil)
			out := filepath.Join(t.TempDir(), "out")
			got := command(t, cliArgs(t, "https://"+b.Addr(), "plat", "--out", out, "--no-such-flag-HUNTER2")...)
			if got.code != 2 || !strings.Contains(got.stderr, errWordsFlag) || strings.Contains(got.stderr, "HUNTER2") {
				t.Fatalf("command exited %d, stderr %q; want 2, the fixed words and no flag name", got.code, got.stderr)
			}
			nothingReached(t, b, out)
		})
		t.Run("a target that refuses every connection", func(t *testing.T) {
			b := serve(t, nil)
			r, d := newRun(t, b)
			addr := refusingAddr(t)
			r.Target.Host, d.target = addr, addr
			r.Limits.BackoffBase, r.Limits.BackoffCap = 0, 0
			wantEnded(t, complete(t, r), r.Out.Path, 3, "unreachable")
		})
		t.Run("a partial run whose logout failed", func(t *testing.T) {
			b := serve(t, func(sc *stubbmc.Script) { sc.Sessions.Delete = stubbmc.DeleteFail })
			r, _ := newRun(t, b)
			r.Limits.MaxRequests = 6
			wantEnded(t, complete(t, r), r.Out.Path, 10, "max-requests")
			if logout := captureOf(t, r.Out.Path).Logout; logout != "failed" {
				t.Errorf("capture.json logout %q, want failed", logout)
			}
		})
		t.Run("a write error at the first write, after the login", inBubble(func(t *testing.T) {
			b := serve(t, addRules(delayed(jsonAnswer("GET", "/redfish/v1/", 1, "{}"), time.Second)))
			r, _ := newRun(t, b)
			res := bodiesUnwritable(t, r, b)
			if res.sum.Exit != 5 {
				t.Errorf("run = %v; want exit 5", res)
			}
			if c := captureOf(t, r.Out.Path); c.Exit != 5 {
				t.Errorf("capture.json exit %d, want 5", c.Exit)
			}
			// The first write comes once the login's token is known: the session is made, and deleted.
			if log := b.Log(); len(log) != 3 || log[1].Method != "POST" || log[2].Method != "DELETE" {
				t.Fatalf("the stub saw %+v, want the service root, the login and its DELETE", log)
			}
			noneLive(t, b)
		}))
		for _, trip := range guardTrips {
			t.Run(trip.name, trip.run)
		}
		if len(guardTrips) == 0 {
			t.Run("guard trips", func(t *testing.T) { t.Skip("only a build with -tags testhooks can trip the guard") })
		}
	})

	t.Run("capture.json from the start of the run until it ends", func(t *testing.T) {
		b := serve(t, addRules(fault("GET", "/redfish/v1/odata", 0, stubbmc.FaultHang)))
		r, _ := newRun(t, b)
		ctx, cancel := context.WithCancel(t.Context())
		done := launch(ctx, r)
		until(t, b, done, "the hung request", sent("GET", "/redfish/v1/odata"))
		data, err := os.ReadFile(filepath.Join(r.Out.Path, "capture.json"))
		if err != nil {
			t.Fatal(err)
		}
		var c capdir.Capture
		if err := json.Unmarshal(data, &c); err != nil {
			t.Fatal(err)
		}
		if c.Stop != "" || c.Exit != 0 || c.Logout != "none" || c.Limits.MaxRequests != r.Limits.MaxRequests {
			t.Errorf("capture.json mid-run has stop %q, exit %d, logout %q, limits %+v; want no stop, exit 0, none, the limits",
				c.Stop, c.Exit, c.Logout, c.Limits)
		}
		cancel()
		wantEnded(t, finish(t, done), r.Out.Path, 10, "signal")
	})
}

// guardTrips are set by the testhooks build, which alone can make the run try what its guard refuses.
var guardTrips []trip

func TestTLSPin(t *testing.T) {
	cert, leaf := testCertificate(t)
	sum := sha256.Sum256(leaf.Raw)
	t.Run("by default a leaf no trusted CA issued ends the run before a request, exit 3, naming the leaf, its output gone",
		func(t *testing.T) {
			b := serve(t, withCertificate(cert))
			r, _ := newRun(t, b)
			r.Insecure = false
			res := complete(t, r)
			if res.err != nil || res.sum.Exit != 3 || res.sum.Stop != "pin" || res.sum.Leaf != hex.EncodeToString(sum[:]) {
				t.Errorf("run = %v, naming the leaf %q; want exit 3, stop pin, naming %x", res, res.sum.Leaf, sum)
			}
			untilQuiet(t, b)
			if log := b.Log(); len(log) != 0 {
				t.Fatalf("the stub received %d requests over the unverified connection", len(log))
			}
			if _, err := os.Lstat(r.Out.Path); !errors.Is(err, fs.ErrNotExist) || !res.sum.Removed {
				t.Errorf("the output of a run refused at its first connection is left (%v), or not told removed", err)
			}
		})
	t.Run("a leaf no trusted CA issued on a later connection ends the run, exit 3, keeping what it read", func(t *testing.T) {
		loop, ca := loopbackCertificate(t, epoch.Add(24*time.Hour))
		other, otherLeaf := testCertificate(t)
		b := serve(t, func(sc *stubbmc.Script) {
			withCertificate(loop)(sc)
			sc.TLS.Swap = &stubbmc.Swap{Ordinal: 7, Cert: &other}
			sc.Rules = append(sc.Rules, answerThenClose("/redfish"))
		})
		r := verifiedRun(t, b, ca)
		res := complete(t, r)
		wantEnded(t, res, r.Out.Path, 3, "pin")
		if presented := sha256.Sum256(otherLeaf.Raw); res.sum.Leaf != hex.EncodeToString(presented[:]) || res.sum.Removed {
			t.Errorf("summary names the leaf %q, removed %v; want the later one, %x, kept", res.sum.Leaf, res.sum.Removed,
				presented)
		}
		out := readOut(t, r.Out)
		last := out.Requests[len(out.Requests)-1]
		if last.Error != "untrusted" || lineFor(t, out, "GET", "/redfish").Error != "" {
			t.Errorf("the last line has error %q, want untrusted, after the answers read", last.Error)
		}
	})
	t.Run("by default a leaf a CA of RootCAs issued for the target is taken, valid by the run's clock", func(t *testing.T) {
		loop, ca := loopbackCertificate(t, epoch.Add(24*time.Hour))
		b := serve(t, withCertificate(loop))
		r := verifiedRun(t, b, ca)
		wantClean(t, complete(t, r))
	})
	t.Run("a pin alone takes the leaf it names, which no CA verifies", func(t *testing.T) {
		b := serve(t, withCertificate(cert))
		r, _ := newRun(t, b)
		r.Insecure, r.Pin = false, sum[:]
		wantClean(t, complete(t, r))
	})
	t.Run("the leaf's own with its last byte flipped ends the run before a request, exit 3", func(t *testing.T) {
		b := serve(t, withCertificate(cert))
		r, _ := newRun(t, b)
		flipped := sum
		flipped[len(flipped)-1] ^= 1
		r.Pin = flipped[:]
		res := complete(t, r)
		if res.sum.Exit != 3 || res.sum.Stop != "pin" || res.sum.Leaf != hex.EncodeToString(sum[:]) {
			t.Fatalf("run = %v, naming the leaf %q; want exit 3, stop pin, naming %x", res, res.sum.Leaf, sum)
		}
		untilQuiet(t, b)
		if log := b.Log(); len(log) != 0 {
			t.Fatalf("the stub received %d requests over the unpinned connection", len(log))
		}
		if _, err := os.Lstat(r.Out.Path); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("the output of a run refused at its first connection is left: %v", err)
		}
	})
	// The stub closes the connection after /redfish, the sixth request, and presents another leaf to
	// the next.
	other, otherLeaf := testCertificate(t)
	swapped := func(sc *stubbmc.Script) {
		withCertificate(cert)(sc)
		sc.TLS.Swap = &stubbmc.Swap{Ordinal: 7, Cert: &other}
		sc.Rules = append(sc.Rules, answerThenClose("/redfish"))
	}
	t.Run("unpinned, --insecure holds the run to its first leaf: another later ends it, exit 3, naming that leaf",
		func(t *testing.T) {
			b := serve(t, swapped)
			r, _ := newRun(t, b)
			res := complete(t, r)
			wantEnded(t, res, r.Out.Path, 3, "pin")
			if presented := sha256.Sum256(otherLeaf.Raw); res.sum.Leaf != hex.EncodeToString(presented[:]) {
				t.Errorf("summary names the leaf %q, want the later one, %x", res.sum.Leaf, presented)
			}
			untilQuiet(t, b)
			if n := len(b.Log()); n != 6 {
				t.Fatalf("the stub received %d requests, want the 6 before the new connection", n)
			}
		})
	t.Run("another leaf on a later connection ends the run, exit 3, stop pin, naming that leaf", func(t *testing.T) {
		b := serve(t, swapped)
		r, _ := newRun(t, b)
		r.Pin = sum[:]
		res := complete(t, r)
		wantEnded(t, res, r.Out.Path, 3, "pin")
		if presented := sha256.Sum256(otherLeaf.Raw); res.sum.Leaf != hex.EncodeToString(presented[:]) {
			t.Errorf("summary names the leaf %q, want the later one, %x", res.sum.Leaf, presented)
		}
		untilQuiet(t, b)
		if n := len(b.Log()); n != 6 {
			t.Fatalf("the stub received %d requests, want the 6 before the new connection", n)
		}
	})
	t.Run("a target given by name is sent as the server name", func(t *testing.T) {
		b := serve(t, nil)
		r, d := newRun(t, b)
		_, port, err := net.SplitHostPort(b.Addr())
		if err != nil {
			t.Fatal(err)
		}
		r.Target.Host = net.JoinHostPort("localhost", port)
		r.Dial = func(ctx context.Context, network, _ string) (net.Conn, error) { return d.dial(ctx, network, b.Addr()) }
		wantClean(t, complete(t, r))
		for _, e := range b.Events() {
			if e.Kind == stubbmc.EventHandshake && e.SNI != "localhost" {
				t.Fatalf("a handshake carried server name %q, want localhost", e.SNI)
			}
		}
	})
	t.Run("the run closes its connection when it ends", func(t *testing.T) {
		b := serve(t, nil)
		r, _ := newRun(t, b)
		r.Auth.Basic = true
		wantClean(t, complete(t, r))
		if err := b.WaitEvents(func(events []stubbmc.ConnEvent) bool {
			return slices.ContainsFunc(events, func(e stubbmc.ConnEvent) bool {
				return e.Kind == stubbmc.EventClose && e.By == stubbmc.SideClient
			})
		}, wallLimit(t)); err != nil {
			t.Fatalf("the run left its connection open: %v", err)
		}
	})
	t.Run("a write error in the last request, then a pin failure on the logout, ends as write-error",
		inBubble(func(t *testing.T) {
			// The end snapshot closes the connection; the logout's new one meets another leaf.
			b := serve(t, func(sc *stubbmc.Script) {
				withCertificate(cert)(sc)
				sc.TLS.Swap = &stubbmc.Swap{Ordinal: len(wholeRun(session1))}
				last := []wire.Header{{Name: "Connection", Value: "close"}, {Name: "Content-Length", Value: "2"}}
				sc.Rules = append(sc.Rules, delayed(answer("GET", coll, 2, 200, last, "{}"), time.Second))
			})
			r, _ := newRun(t, b)
			r.Pin = sum[:]
			res := bodiesUnwritable(t, r, b)
			wantEnded(t, res, r.Out.Path, 3, "write-error")
		}))
	t.Run("the TLS facts are the first handshake's", func(t *testing.T) {
		first, firstCA := loopbackCertificate(t, epoch.Add(24*time.Hour))
		second, secondCA := loopbackCertificate(t, epoch.Add(24*time.Hour))
		b := serve(t, func(sc *stubbmc.Script) {
			withCertificate(first)(sc)
			sc.TLS.Swap = &stubbmc.Swap{Ordinal: 7, Cert: &second}
			sc.Rules = append(sc.Rules, answerThenClose("/redfish"))
		})
		r := verifiedRun(t, b, firstCA, secondCA)
		wantClean(t, complete(t, r))
		firstSum := sha256.Sum256(first.Certificate[0])
		if !slices.ContainsFunc(b.Events(), func(e stubbmc.ConnEvent) bool {
			return e.Kind == stubbmc.EventHandshake && e.Fingerprint != hex.EncodeToString(firstSum[:])
		}) {
			t.Fatal("the stub never presented the second leaf")
		}
		if got := readOut(t, r.Out).Capture.TLS.LeafSHA256; got != hex.EncodeToString(firstSum[:]) {
			t.Fatalf("capture.json leafSha256 %s, want the first leaf's", got)
		}
	})
}
