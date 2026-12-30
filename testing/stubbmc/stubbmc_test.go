// SPDX-License-Identifier: BSD-3-Clause

package stubbmc_test

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/sineferro/libhootl/net/wire"
	"github.com/sineferro/roost/testing/stubbmc"
)

func TestStub(t *testing.T) {
	t.Run("T-STUB-001", func(t *testing.T) {
		s, _ := start(t, headersScript())
		got := rawExchange(t, s.Addr(), get("/redfish/v1/Chassis/1"))
		want := "HTTP/1.1 200 OK\r\n" +
			"ETag: W/\"1\"\r\netag: \"2\"\r\nAllow: GET\r\nAllow: HEAD\r\nContent-Length: 2\r\n" +
			"\r\n{}"
		if string(got) != want {
			t.Fatalf("response =\n%q\nwant\n%q", got, want)
		}
	})

	t.Run("T-STUB-002", func(t *testing.T) {
		s, _ := start(t, bignumScript())
		body := "{ \"Big\" :1152921504606846977 ,\n\t\"Odd\":  [ ]   }\n"
		want := "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 48\r\n\r\n" + body
		for i := 1; i <= 2; i++ {
			if got := rawExchange(t, s.Addr(), get("/redfish/v1/Odd")); string(got) != want {
				t.Fatalf("response %d =\n%q\nwant\n%q", i, got, want)
			}
		}
	})

	t.Run("T-STUB-006", func(t *testing.T) {
		s, d := start(t, mockupScript())
		reqs := []string{
			"GET /redfish/v1 HTTP/1.1\r\nHost: stub\r\n" + auth + "\r\nX-Case: one\r\nx-case: dup\r\n\r\n",
			"GET /redfish/v1/Systems HTTP/1.1\r\nHost: stub\r\n" + auth + "\r\n\r\n",
			"POST /redfish/v1/Chassis?$top=1&x=%2F HTTP/1.1\r\nHost: stub\r\n" + auth +
				"\r\nContent-Length: 3\r\nConnection: close\r\n\r\nabc",
		}
		a := dial(t, s.Addr())
		br := bufio.NewReader(a)
		for i, r := range reqs[:2] {
			if _, err := io.WriteString(a, r); err != nil {
				t.Fatalf("write %d: %v", i, err)
			}
			resp, err := http.ReadResponse(br, nil)
			if err != nil {
				t.Fatalf("read %d: %v", i, err)
			}
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			d.Advance(time.Duration(i+1) * time.Second)
		}
		a.Close()
		rawExchange(t, s.Addr(), reqs[2])

		log := s.Log()
		if len(log) != 3 {
			t.Fatalf("log has %d entries, want 3", len(log))
		}
		sum := sha256.Sum256([]byte("abc"))
		authHeader := wire.Header{Name: "Authorization", Value: basic("admin", "fake-pass"), Raw: auth}
		host := wire.Header{Name: "Host", Value: "stub", Raw: "Host: stub"}
		want := []stubbmc.Entry{
			{ConnID: 1, Method: "GET", Target: "/redfish/v1", Arrived: epoch, BodySHA256: emptySHA256,
				Headers: []wire.Header{host, authHeader,
					{Name: "X-Case", Value: "one", Raw: "X-Case: one"},
					{Name: "x-case", Value: "dup", Raw: "x-case: dup"},
				}},
			{ConnID: 1, Method: "GET", Target: "/redfish/v1/Systems", Arrived: epoch.Add(time.Second), BodySHA256: emptySHA256,
				Headers: []wire.Header{host, authHeader}},
			{ConnID: 2, Method: "POST", Target: "/redfish/v1/Chassis?$top=1&x=%2F", Arrived: epoch.Add(3 * time.Second),
				FirstByte: epoch.Add(3 * time.Second), BodyLen: 3, BodySHA256: hex.EncodeToString(sum[:]),
				Headers: []wire.Header{host, authHeader,
					{Name: "Content-Length", Value: "3", Raw: "Content-Length: 3"},
					{Name: "Connection", Value: "close", Raw: "Connection: close"},
				}},
		}
		for i := range want {
			if !reflect.DeepEqual(log[i], want[i]) {
				t.Errorf("entry %d =\n%+v\nwant\n%+v", i, log[i], want[i])
			}
		}
	})

	t.Run("T-STUB-007", func(t *testing.T) {
		s, _ := start(t, mockupScript())
		c := &http.Client{Timeout: failsafe, Transport: &http.Transport{TLSClientConfig: insecure}}
		fetch := func(p string) []byte {
			t.Helper()
			req, _ := http.NewRequest("GET", "https://"+s.Addr()+p, nil)
			req.Header.Set("Authorization", basic("admin", "fake-pass"))
			resp, err := c.Do(req)
			if err != nil {
				t.Fatalf("GET %s: %v", p, err)
			}
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			if err != nil || resp.StatusCode != 200 {
				t.Fatalf("GET %s = %d, %v; want 200", p, resp.StatusCode, err)
			}
			return body
		}
		check := func(p string, body []byte) {
			t.Helper()
			if err := sameBytes(body, mockupFile(t, p)); err != nil {
				t.Fatalf("GET %s: body and mockup file %v", p, err)
			}
		}
		seen := walk(t, func(p string) []byte { b := fetch(p); check(p, b); return b })
		check("/redfish/v1", fetch("/redfish/v1/")) // the mockup's own link to the root has the slash
		// Action-info resources are linked by @Redfish.ActionInfo, not @odata.id, so the walk misses them.
		for _, p := range allResources(t) {
			if !seen[p] {
				check(p, fetch(p))
			}
		}
	})

	t.Run("T-STUB-203", func(t *testing.T) {
		s, _ := start(t, mockupScript())
		resource := mockupFile(t, "/redfish/v1/Systems")
		refused := map[string]string{
			"no Authorization":   "",
			"wrong password":     "Authorization: " + basic("admin", "wrong"),
			"password too long":  "Authorization: " + basic("admin", "fake-pass2"),
			"password too short": "Authorization: " + basic("admin", "fake-pas"),
			"wrong user":         "Authorization: " + basic("root", "fake-pass"),
			"Bearer scheme":      "Authorization: Bearer YWRtaW46ZmFrZS1wYXNz",
			"malformed base64":   "Authorization: Basic !!!not-base64",
		}
		for name, authz := range refused {
			code, body := exchange(t, s.Addr(), request("GET", "/redfish/v1/Systems", authz))
			if code != 401 {
				t.Fatalf("%s: status %d, want 401", name, code)
			}
			noTree(t, name, body)
		}
		accepted := map[string]string{
			"scripted account":    auth,
			"scheme lower case":   "Authorization: basic YWRtaW46ZmFrZS1wYXNz",
			"scheme upper case":   "Authorization: BASIC YWRtaW46ZmFrZS1wYXNz",
			"scheme mixed case":   "Authorization: bAsIc YWRtaW46ZmFrZS1wYXNz",
			"header name lowered": "authorization: Basic YWRtaW46ZmFrZS1wYXNz",
		}
		for name, authz := range accepted {
			code, body := exchange(t, s.Addr(), request("GET", "/redfish/v1/Systems", authz))
			if code != 200 || !bytes.Equal(body, resource) {
				t.Fatalf("%s: status %d (body equal %v), want 200 with the resource", name, code, bytes.Equal(body, resource))
			}
		}
		if n, want := len(s.Log()), len(refused)+len(accepted); n != want {
			t.Fatalf("log has %d entries, want %d", n, want)
		}
	})

	t.Run("T-STUB-204", func(t *testing.T) {
		s, _ := start(t, rulesScript())
		chassis := string(mockupFile(t, "/redfish/v1/Chassis/1U"))
		systems := string(mockupFile(t, "/redfish/v1/Systems"))
		steps := []struct {
			why            string
			method, target string
			authz          string
			status         int
			body           string // "" checks the status only
		}{
			{"refused before any rule, and not counted", "GET", "/redfish/v1/Chassis/1U", "", 401, ""},
			{"first matching rule answers", "GET", "/redfish/v1/Chassis/1U?$expand=.", auth, 200, "expand"},
			{"ordinal counts what an earlier rule answered", "GET", "/redfish/v1/Chassis/1U", auth, 503, "second"},
			{"past the ordinal, no rule: the tree", "GET", "/redfish/v1/Chassis/1U", auth, 200, chassis},
			{"query matched as raw text", "GET", "/redfish/v1/Chassis/1U?only", auth, 200, "only"},
			{"query is not a prefix match", "GET", "/redfish/v1/Chassis/1U?$expand=.&x=1", auth, 200, chassis},
			{"method mismatch falls through to the tree", "POST", "/redfish/v1/Chassis/1U", auth, 405, ""},
			{"* matches one segment", "DELETE", "/redfish/v1/SessionService/Sessions/abc", auth, 204, ""},
			{"* does not match two", "DELETE", "/redfish/v1/SessionService/Sessions/abc/x", auth, 404, ""},
			{"empty method matches POST", "POST", "/redfish/v1/Any", auth, 200, "any"},
			{"empty method matches GET", "GET", "/redfish/v1/Any", auth, 200, "any"},
			{"noAuth rule needs no credentials", "GET", "/redfish/v1/Open", "", 200, "open"},
			{"noAuth covers only its own match", "POST", "/redfish/v1/Open", "", 401, ""},
			{"* may match an empty segment (path.Match)", "DELETE", "/redfish/v1/SessionService/Sessions/", auth, 204, ""},
			{"methods match with case", "get", "/redfish/v1/Chassis/1U?only", auth, 405, ""},
			{"a request the tree answers counts toward an ordinal", "GET", "/redfish/v1/Systems", auth, 200, systems},
			{"so the next is the 2nd match", "GET", "/redfish/v1/Systems", auth, 200, "systems-second"},
		}
		for i, st := range steps {
			code, body := exchange(t, s.Addr(), request(st.method, st.target, st.authz))
			if code != st.status || (st.body != "" && string(body) != st.body) {
				t.Fatalf("step %d (%s): %s %s = %d %.60q; want %d %.60q", i+1, st.why, st.method, st.target, code, body,
					st.status, st.body)
			}
			if code >= 400 {
				noTree(t, st.why, body)
			}
		}
		// The 204 script sets no Content-Length; the stub must not add one.
		got := rawExchange(t, s.Addr(), request("DELETE", "/redfish/v1/SessionService/Sessions/abc", auth))
		if want := "HTTP/1.1 204 No Content\r\n\r\n"; string(got) != want {
			t.Fatalf("scripted 204 = %q, want %q", got, want)
		}
	})

	t.Run("T-STUB-205", func(t *testing.T) {
		log := []stubbmc.Entry{
			{Method: "GET", Target: "/redfish/v1/a"},
			{Method: "GET", Target: "/redfish/v1/b"},
			{Method: "DELETE", Target: "/redfish/v1/s/1"},
			{Method: "GET", Target: "/redfish/v1/a?x=1"},
		}
		all := []stubbmc.Req{{"GET", "/redfish/v1/a"}, {"GET", "/redfish/v1/b"}, {"DELETE", "/redfish/v1/s/1"},
			{"GET", "/redfish/v1/a?x=1"}}
		mustHold(t, "Exactly all", stubbmc.Exactly(log, all))
		mustBreak(t, "Exactly, one missing", stubbmc.Exactly(log[:3], all), "/redfish/v1/a?x=1")
		mustBreak(t, "Exactly, one extra", stubbmc.Exactly(log, all[:3]), "/redfish/v1/a?x=1")
		mustBreak(t, "Exactly, reordered", stubbmc.Exactly(log, []stubbmc.Req{all[1], all[0], all[2], all[3]}), "/redfish/v1/b")
		mustBreak(t, "Exactly, wrong method",
			stubbmc.Exactly(log, []stubbmc.Req{all[0], all[1], {"GET", "/redfish/v1/s/1"}, all[3]}),
			"DELETE")

		bad := stubbmc.Match{Path: "/redfish/v1/[s"}
		mustBreak(t, "NoneMatched, malformed pattern", stubbmc.NoneMatched(log, bad), "syntax error in pattern")

		mustHold(t, "NoneMatched PATCH", stubbmc.NoneMatched(log, stubbmc.Match{Method: "PATCH"}))
		probed := []stubbmc.Entry{{Method: "GET", Target: "/redfish/v1/a", Headers: []wire.Header{{Name: "x-probe", Value: "a"}}}}
		probe := stubbmc.Match{Path: "/redfish/v1/a", Headers: []wire.Header{{Name: "X-Probe", Value: "a"}}}
		mustHold(t, "NoneMatched with a header the log lacks", stubbmc.NoneMatched(log, probe))
		mustBreak(t, "NoneMatched with a header the log has", stubbmc.NoneMatched(probed, probe), "/redfish/v1/a")
		mustBreak(t, "NoneMatched DELETE /s/*",
			stubbmc.NoneMatched(log, stubbmc.Match{Method: "DELETE", Path: "/redfish/v1/s/*"}),
			"/redfish/v1/s/1")

		s, _ := start(t, mockupScript())
		exchange(t, s.Addr(), get("/redfish/v1"))
		exchange(t, s.Addr(), get("/redfish/v1/Systems"))
		mustHold(t, "Exactly on a live log",
			stubbmc.Exactly(s.Log(), []stubbmc.Req{{"GET", "/redfish/v1"}, {"GET", "/redfish/v1/Systems"}}))
	})

	t.Run("T-STUB-206", func(t *testing.T) {
		s, _ := start(t, mockupScript())
		systems := mockupFile(t, "/redfish/v1/Systems")
		want := treeHead("application/json", systems) + string(systems)
		for _, target := range []string{"/redfish/v1/Systems", "/redfish/v1/Systems", "/redfish/v1/Systems?$top=1"} {
			if err := sameBytes(rawExchange(t, s.Addr(), get(target)), []byte(want)); err != nil {
				t.Fatalf("GET %s: response and tree head plus file %v", target, err)
			}
		}
		if got, want := rawExchange(t, s.Addr(), request("HEAD", "/redfish/v1/Systems", auth)),
			treeHead("application/json", systems); string(got) != want {
			t.Fatalf("HEAD =\n%q\nwant\n%q", got, want)
		}
		meta, err := os.ReadFile(filepath.Join(tree, "$metadata", "index.xml"))
		if err != nil {
			t.Fatal(err)
		}
		if err := sameBytes(rawExchange(t, s.Addr(), get("/redfish/v1/$metadata")),
			[]byte(treeHead("application/xml", meta)+string(meta))); err != nil {
			t.Fatalf("GET $metadata: response and XML head plus index.xml %v", err)
		}
		code, body := exchange(t, s.Addr(), get("/redfish"))
		var version map[string]any
		if code != 200 || json.Unmarshal(body, &version) != nil ||
			!reflect.DeepEqual(version, map[string]any{"v1": "/redfish/v1/"}) {
			t.Fatalf("GET /redfish = %d %q, want 200 with the version object", code, body)
		}
		code, body = exchange(t, s.Addr(), get("/redfish/v1/NoSuchThing"))
		if code != 404 {
			t.Fatalf("GET unknown = %d, want 404", code)
		}
		noTree(t, "404", body)
	})

	t.Run("T-STUB-221", func(t *testing.T) {
		s, _ := start(t, headerRuleScript())
		meta, err := os.ReadFile(filepath.Join(tree, "$metadata", "index.xml"))
		if err != nil {
			t.Fatal(err)
		}
		root := mockupFile(t, "/redfish/v1")
		for target, want := range map[string][]byte{
			"/redfish":              []byte(`{"v1": "/redfish/v1/"}`),
			"/redfish/v1":           root,
			"/redfish/v1/":          root,
			"/redfish/v1/$metadata": meta,
			"/redfish/v1/odata":     mockupFile(t, "/redfish/v1/odata"),
		} {
			if code, body := exchange(t, s.Addr(), request("GET", target, "")); code != 200 || !bytes.Equal(body, want) {
				t.Errorf("GET %s without credentials = %d (body equal %v), want 200 with the tree's answer",
					target, code, bytes.Equal(body, want))
			}
		}
		for _, target := range []string{"/redfish/", "/redfish/v1/$metadata/", "/redfish/v1/odata/"} {
			if code, _ := exchange(t, s.Addr(), request("GET", target, "")); code != 200 {
				t.Errorf("GET %s without credentials = %d, want 200: one trailing slash is the same path", target, code)
			}
		}
		if raw := rawExchange(t, s.Addr(), request("HEAD", "/redfish/v1/", "")); !bytes.HasPrefix(raw, []byte("HTTP/1.1 200 ")) {
			t.Errorf("HEAD /redfish/v1/ without credentials = %q, want 200", raw)
		}
		code, body := exchange(t, s.Addr(), request("GET", "/redfish/v1/Systems", ""))
		if code != 401 {
			t.Errorf("GET /redfish/v1/Systems without credentials = %d, want 401", code)
		}
		noTree(t, "Systems without credentials", body)
		for _, r := range []struct{ method, target string }{
			{"POST", "/redfish/v1/"}, {"PATCH", "/redfish"}, {"DELETE", "/redfish/v1/odata"}, {"PUT", "/redfish/v1/$metadata"},
			{"GET", "/redfish/v1//"}, {"GET", "/redfish//"}, {"GET", "/redfish/v1/?$expand=*"}, {"GET", "/redfish/v1/odata?x"},
			{"GET", "/redfish/v1/odata//"},
		} {
			if code, body := exchange(t, s.Addr(), request(r.method, r.target, "")); code != 401 {
				t.Errorf("%s %s without credentials = %d (%q), want 401", r.method, r.target, code, body)
			}
		}
		code, body = exchange(t, s.Addr(), request("GET", "/redfish/v1/", "X-Case: rule"))
		if code != 200 || string(body) != "rule" {
			t.Errorf("GET /redfish/v1/ with the rule's header = %d %q, want the rule's answer", code, body)
		}
	})
}

func walk(t *testing.T, get func(path string) []byte) map[string]bool {
	t.Helper()
	seen := map[string]bool{}
	queue := []string{"/redfish/v1"}
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		if seen[p] {
			continue
		}
		seen[p] = true
		var doc any
		if err := json.Unmarshal(get(p), &doc); err != nil {
			t.Fatalf("%s: body is not JSON: %v", p, err)
		}
		queue = append(queue, links(doc)...)
	}
	return seen
}

func allResources(t *testing.T) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(tree, func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.Name() != "index.json" {
			return err
		}
		rel, _ := filepath.Rel(tree, filepath.Dir(path))
		p := "/redfish/v1"
		if rel != "." {
			p += "/" + filepath.ToSlash(rel)
		}
		out = append(out, p)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(out)
	return out
}

// links skips absolute URIs: the mockup links one PDU outlet on another host.
func links(doc any) []string {
	var out []string
	var visit func(any)
	visit = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for _, k := range slices.Sorted(maps.Keys(x)) { // stable walk order, so failures repeat
				val := x[k]
				if s, ok := val.(string); ok && k == "@odata.id" {
					s, _, _ = strings.Cut(s, "#")
					if strings.HasPrefix(s, "/redfish/v1") {
						out = append(out, strings.TrimSuffix(s, "/"))
					}
					continue
				}
				visit(val)
			}
		case []any:
			for _, e := range x {
				visit(e)
			}
		}
	}
	visit(doc)
	return out
}
