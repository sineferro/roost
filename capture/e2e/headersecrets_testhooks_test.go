// SPDX-License-Identifier: BSD-3-Clause

//go:build testhooks

package e2e_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/sineferro/libhootl/net/wire"
	"github.com/sineferro/roost/testing/stubbmc"
)

// TestHeaderCredentialsEchoed pins that a credential the BMC gives in a header, in the login's answer or in another's, is
// in no body, whether the run that was given it writes the body or a resume does, and that a cookie's plain words are
// left in them.
func TestHeaderCredentialsEchoed(t *testing.T) {
	const (
		echo                    = "/redfish/v1/Echo"
		session                 = coll + "/Sess10n7f3a"
		root, sid, csrf, answer = "rootC00kie7f3a91", "cookieA8dj3kq55xy", "csrfW9t4Kd2pQ7mm", "0wnAnswer55c1e2d"
	)
	with := func(r stubbmc.Rule, names ...string) stubbmc.Rule {
		for i := 0; i < len(names); i += 2 {
			r.Respond.Headers = append(r.Respond.Headers, wire.Header{Name: names[i], Value: names[i+1]})
		}
		return r
	}
	body := `{"@odata.id":"` + echo + `","A":"` + strings.Join([]string{root, sid, csrf, answer}, `","B":"`) +
		`","Lang":"en","Text":"dark-mode is on","Path":"/redfish/v1/Registries"}`
	// A resume meets the second answer to the root and to the login, which hold other credentials.
	first := func(r stubbmc.Rule) stubbmc.Rule {
		r.Match.Ordinal = 1
		return r
	}
	bmcOf := func(t *testing.T) *bmc {
		created := `{"@odata.id":"` + session + `","Note":"` + sid + `"}`
		login := jsonAnswer("POST", coll, 0, created)
		login.Respond.Status = http.StatusCreated
		return serveBare(t, func(sc *stubbmc.Script) {
			sc.Auth, sc.Sessions = nil, nil
			sc.Rules = append(sc.Rules, with(first(at("/redfish/v1/", rootLinking(echo))), "Set-Cookie", "first="+root),
				with(at("/redfish/v1/", rootLinking(echo)), "Set-Cookie", "first=0therC00kie5e1f"),
				with(first(login), "X-Auth-Token", "stub-session-token-x", "Location", session,
					"Set-Cookie", "id="+sid+"; Path=/",
					"Set-Cookie", "lang=en", "Set-Cookie", "theme=dark-mode", "Set-Cookie", "from=/redfish/v1/Registries",
					"Set-Cookie", "session=Sess10n7f3a", "X-CSRF-Token", csrf),
				with(login, "X-Auth-Token", "stub-session-token-y", "Location", session, "Set-Cookie", "id=0therC00kie6a2b"),
				at(coll, listing(coll, session)), stubbmc.Rule{Match: stubbmc.Match{Method: "DELETE", Path: session},
					Respond: stubbmc.Respond{Status: http.StatusNoContent}},
				with(at(echo, body), "Set-Cookie", "own="+answer))
		})
	}
	check := func(t *testing.T, dir string, secrets ...string) {
		t.Helper()
		holdsNone(t, "the raw capture", dir, forms(secrets...))
		for name, data := range treeOf(t, dir) {
			if strings.HasPrefix(name, "bodies/") && strings.Contains(data, `"Lang"`) &&
				strings.Contains(data, `"Lang":"en","Text":"dark-mode is on","Path":"/redfish/v1/Registries"`) {
				return
			}
		}
		t.Error("no body holds the BMC's own words as it sent them")
	}
	t.Run("in one run", func(t *testing.T) {
		r, _ := newRun(t, bmcOf(t))
		wantClean(t, complete(t, r))
		check(t, r.Out.Path, root, sid, csrf, answer)
	})
	t.Run("in a resume, of the run before it", inBubble(func(t *testing.T) {
		b := bmcOf(t)
		dir := killRun(t, killable(t, b), "journal", 3)
		wantClean(t, resumeIn(t, b, dir, nil))
		check(t, dir, root, sid, csrf)
	}))
}
