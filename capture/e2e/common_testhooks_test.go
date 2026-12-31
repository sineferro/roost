// SPDX-License-Identifier: BSD-3-Clause

//go:build testhooks

package e2e_test

import (
	"encoding/base64"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/libhootl/net/wire"
	"github.com/sineferro/libhootl/redact/credential"
	"github.com/sineferro/roost/capture"
	"github.com/sineferro/roost/testing/stubbmc"
)

// TestCommonPassword pins a capture logged in to with a password that is a common word or number: it keeps no copy that
// echoes the password, and the BMC's own data as it was, and a resume follows a link that the word is in.
func TestCommonPassword(t *testing.T) {
	const echo = "/redfish/v1/Echo"
	for _, common := range []string{"admin", "Administrator", "123456"} {
		t.Run(common, inBubble(func(t *testing.T) {
			link := echo + "/" + common
			basic := base64.StdEncoding.EncodeToString([]byte(user + ":" + common))
			body := func(password, basic string) string {
				return `{"@odata.id":"` + echo + `","Role":` + odata(link) + `,"UserName":"` + common + `","Count":123456,"` +
					common + `":true,"Serial":"X` + common + `9","Password":"` + password + `","To":"https://root:` + password +
					`@192.0.2.1/","Dump":"pass=` + password + `\n","Auth":"Basic ` + basic + `"}`
			}
			b := serveBare(t, func(sc *stubbmc.Script) {
				sc.Auth.Password = common
				sc.Rules = append(sc.Rules, at("/redfish/v1/", rootLinking(echo)), at(link, odata(link)),
					answer("GET", echo, 0, http.StatusOK, []wire.Header{{Name: "Content-Type", Value: "application/json"},
						{Name: "X-Echo", Value: "is " + common}, {Name: "X-Count", Value: "123456"}}, body(common, basic)))
			})
			login := func(r *capture.Run) { r.Auth.Password = common }
			whole := killable(t, b)
			login(whole)
			wantClean(t, complete(t, whole))
			read := lineFor(t, readOut(t, whole.Out), "GET", echo)

			r := killable(t, b)
			login(r)
			dir := killRun(t, r, "journal", read.Seq)
			wantClean(t, resumeIn(t, b, dir, login))
			redacted := credential.Redaction(len(common))
			want := body(redacted, credential.Redaction(len(basic)))
			for _, dir := range []string{whole.Out.Path, dir} {
				lines := readOut(t, capture.Dir{Path: dir})
				l := lineFor(t, lines, "GET", echo)
				if got, err := os.ReadFile(filepath.Join(dir, l.Body.File)); err != nil || string(got) != want {
					t.Errorf("the body is\n%s (%v)\nwant\n%s", got, err, want)
				}
				for _, h := range [][2]string{{"X-Echo", "is " + redacted}, {"X-Count", "123456"}} {
					if !slices.Contains(l.RespHeaders, h) {
						t.Errorf("the headers are %q, want %q among them", l.RespHeaders, h)
					}
				}
				if l := lineFor(t, lines, "GET", link); l.Status != http.StatusOK {
					t.Errorf("the link answered %d", l.Status)
				}
			}
		}))
	}
}

// TestCommonPasswordHeld pins that the service root and the login's answer, which are held until the token is known, are
// kept with no copy of a common password that they echo.
func TestCommonPasswordHeld(t *testing.T) {
	t.Parallel()
	const common, token = "admin", "tokHeld6e0b2d0000"
	session := coll + "/7"
	root := func(password string) string { return `{"@odata.id":"/redfish/v1/","Oem":"pass=` + password + `"}` }
	created := func(password string) string {
		return `{"@odata.id":"` + session + `","UserName":"admin","Password":"` + password + `"}`
	}
	rules := issuing("7", token)
	rules[0].Respond.Body = []byte(created(common))
	rules[0].Respond.Headers = slices.DeleteFunc(rules[0].Respond.Headers,
		func(h wire.Header) bool { return h.Name == "Content-Length" })
	b := scriptedRoot(t, root(common), rules...)
	r, _ := newRun(t, b)
	r.Auth.Password = common
	wantClean(t, complete(t, r))
	d, redacted := readOut(t, r.Out), credential.Redaction(len(common))
	for _, c := range []struct{ method, url, want string }{{"GET", "/redfish/v1/", root(redacted)},
		{"POST", coll, created(redacted)}} {
		got, err := os.ReadFile(filepath.Join(r.Out.Path, lineFor(t, d, c.method, c.url).Body.File))
		if err != nil || string(got) != c.want {
			t.Errorf("%s %s kept %s (%v), want %s", c.method, c.url, got, err, c.want)
		}
	}
}

// TestCommonPasswordIsSaid pins that a run warns of a common password before it sends anything, and of no other, nor says
// what it is.
func TestCommonPasswordIsSaid(t *testing.T) {
	t.Parallel()
	for secret, want := range map[string]bool{"calvin": true, password: false} {
		t.Run(secret, inBubble(func(t *testing.T) {
			b := serveBare(t, func(sc *stubbmc.Script) {
				sc.Auth.Password = secret
				sc.Rules = append(sc.Rules, at("/redfish/v1/", rootLinking()))
			})
			r, _ := newRun(t, b)
			r.Auth.Password = secret
			var log strings.Builder
			sent := -1
			r.Log = slog.New(slog.NewTextHandler(writeFunc(func(line []byte) (int, error) {
				if strings.Contains(string(line), "the password is short") {
					sent = len(b.Log())
				}
				return log.Write(line)
			}), nil))
			wantClean(t, complete(t, r))
			if said := sent == 0; said != want || strings.Contains(log.String(), secret) {
				t.Errorf("warned after %d requests, want a warning before any: %v; the log:\n%s", sent, want, log.String())
			}
		}))
	}
}

type writeFunc func([]byte) (int, error)

func (f writeFunc) Write(p []byte) (int, error) { return f(p) }
