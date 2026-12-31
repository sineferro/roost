// SPDX-License-Identifier: BSD-3-Clause

package capture

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/libhootl/redfish"
	"github.com/sineferro/roost/crawl"
	"github.com/sineferro/roost/format/capdir"
)

const sessionsPath = "/redfish/v1/SessionService/Sessions"

// linksOfRoot are the links the service root's body gives once the crawl is over and each resource it
// queued was sent, as the crawl records them.
func linksOfRoot(t *testing.T, body string) []capdir.Link {
	t.Helper()
	c, root := newCrawler(sessionsPath, crawl.Seeds, crawl.Scope{})
	if err := c.intake(Limits{MaxLinks: math.MaxInt - 1, MaxLinkBytes: math.MaxInt64}, root, []byte(body)); err != nil {
		t.Fatal(err)
	}
	for it := c.pop(); it != nil; it = c.pop() {
		it.sent = true
	}
	links, _ := c.settle()
	return links
}

// linking is a service root body whose members L0, L1 and on link each raw form, and then the extra members.
func linking(raws []string, extra string) string {
	body := `{"@odata.id":"/redfish/v1/"`
	for i, raw := range raws {
		id, _ := json.Marshal(raw)
		body += fmt.Sprintf(`,"L%d":{"@odata.id":%s}`, i, id)
	}
	return body + extra + "}"
}

func linkAt(i int, raw string, action capdir.Action, rule capdir.Rule) capdir.Link {
	return capdir.Link{From: "/redfish/v1/", Pointer: fmt.Sprintf("/L%d/@odata.id", i), Raw: raw,
		Key: redfish.ParseRef(raw).Key, Action: action, Rule: rule}
}

func TestPathRules(t *testing.T) {
	rules := []struct {
		raw    string
		action capdir.Action
		rule   capdir.Rule
	}{
		{"/redfish/v1/Systems/1/Actions/Oem/x", "skipped", "action"},
		{"/redfish/v1/Chassis/1/Actions", "skipped", "action"},
		{"/redfish/v1/Chassis/ActionsLog", "fetched", ""},
		{"/redfish/v1/Chassis/./1", "skipped", "outside"},
		{"/redfish/v1/Chassis/../Managers", "skipped", "outside"},
		{"/redfish/v1/Chassis/1/..", "skipped", "outside"},
		{"/redfish/v1/Chassis/%2e/1", "skipped", "outside"},
		{"/redfish/v1/Chassis/%2E%2e/1", "skipped", "outside"},
		{"/redfish/v1/Chassis/.%2E/1", "skipped", "outside"},
		{"/redfish/v1/Chassis/...", "fetched", ""},
		{"/redfish/v1/Chassis/.hidden", "fetched", ""},
		{"/redfish/v1/Chassis/%2e%2e%2e", "fetched", ""},
		{"/redfish/v1/Chassis/a b", "skipped", "outside"},
		{"/redfish/v1/Chassis/tab\tx", "skipped", "outside"},
		{"/redfish/v1/Chassis/caf\u00e9", "skipped", "outside"},
		{"/redfish/v1/Chassis/del\x7f", "skipped", "outside"},
		{"/redfish/v1/Chassis/A%20B", "fetched", ""},
		{"/redfish/v1/Chassis/back\\slash", "skipped", "outside"},
		{"/redfish/v1/Chassis/back%5Cslash", "skipped", "outside"},
		{"/redfish/v1/Chassis/back%5cslash", "skipped", "outside"},
		{"/redfish/v1/Chassis/a%2Fb", "skipped", "outside"},
		{"/redfish/v1/Chassis/a%2fb", "skipped", "outside"},
		{"/redfish/v1/Chassis/a%252Fb", "fetched", ""},
		{"/redfish/v1/Chassis?$filter=a%2Fb%5Cc", "fetched", ""},
		{"/redfish/v1//Chassis", "skipped", "outside"},
		{"/redfish/v1/Chassis/Z//", "fetched", ""},
		{"/redfish/v1/Managers/1/LogServices//Entries", "skipped", "outside"},
		{"/redfish/v1/Chassis/" + strings.Repeat("x", 2048-len("/redfish/v1/Chassis/")), "fetched", ""},
		{"/redfish/v1/Chassis/" + strings.Repeat("x", 2049-len("/redfish/v1/Chassis/")), "skipped", "outside"},
		{"/redfish/v1/Chassis?$filter=a b", "skipped", "outside"},
		{"/redfish/v1/Chassis?$filter=a\\b", "skipped", "outside"},
		{"/redfish/v1/Chassis?$filter=a%20b", "fetched", ""},
		{"/redfish/v1/Chassis/F#/a b\\c", "fragment", ""},
		{"/redfish/v1/Chassis/1/actions", "fetched", ""},
		{"/redfish/v1/Chassis/1/%41ctions/x", "skipped", "action"},
		{"/redfish/v1/Chassis/1/%61ctions/x", "fetched", ""},
		{"/notredfish/Actions/x", "skipped", "action"},
		{"/redfish/v1/Chassis?next=/Actions/x", "fetched", ""},
		{"/redfish/v1/Chassis?p=/../x", "fetched", ""},
		{"/redfish/v1/Chassis/a~b!c", "fetched", ""},
		{"https://bmc.example/redfish/v1/Chassis/1/Actions/x", "external", ""},
		{"/notredfish/x#/y", "skipped", "outside"},
		{"/redfish/v1/Chassis/1/Actions/x#/y", "skipped", "action"},
	}

	raws := make([]string, len(rules))
	want := []capdir.Link{{From: "/redfish/v1/", Pointer: "/@odata.id", Raw: "/redfish/v1/",
		Key: redfish.ParseRef("/redfish/v1/").Key, Action: capdir.ActionFetched}}
	for i, r := range rules {
		raws[i] = r.raw
		want = append(want, linkAt(i, r.raw, r.action, r.rule))
	}
	extra := `,"Media":{"Image":"https://images.example/x.iso"}`
	want = append(want, capdir.Link{From: "/redfish/v1/", Pointer: "/Media/Image", Raw: "https://images.example/x.iso",
		Key: redfish.ParseRef("https://images.example/x.iso").Key, Action: capdir.ActionExternal})
	got := linksOfRoot(t, linking(raws, extra))
	if len(got) != len(want) {
		t.Fatalf("%d links, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("link %d is %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestSessionRule(t *testing.T) {
	for _, c := range []struct {
		raw    string
		action capdir.Action
		rule   capdir.Rule
	}{
		{sessionsPath, "fetched", ""},
		{sessionsPath + "/1", "skipped", "session"},
		{sessionsPath + "/7", "skipped", "session"},
		{sessionsPath + "/1/Oem", "fetched", ""},
		{"/redfish/v1/SessionService/SessionsX/1", "fetched", ""},
		{sessionsPath + "/1#/Oem", "skipped", "session"},
		{sessionsPath + "/7?$select=Id", "skipped", "session"},
		{sessionsPath + "/%37", "skipped", "session"},
		{sessionsPath + "/1/Oem?$select=Id", "fetched", ""},
		{sessionsPath + "/%37/Oem", "fetched", ""},
		{"/redfish/v1/sessionservice/SESSIONS/7", "skipped", "session"},
		{"/redfish/v1/SessionService/%53essions/7", "skipped", "session"},
		{sessionsPath + "/a%2Fb", "skipped", "session"},
		{sessionsPath + "//7", "skipped", "outside"},
		{"/redfish/v1/sessionservice/sessions/7/Oem", "fetched", ""},
	} {
		t.Run(c.raw, func(t *testing.T) {
			got := linksOfRoot(t, linking([]string{c.raw}, ""))
			if want := linkAt(0, c.raw, c.action, c.rule); len(got) != 2 || got[1] != want {
				t.Errorf("links %+v, want the second to be %+v", got, want)
			}
		})
	}
}

func TestSlashAliases(t *testing.T) {
	raws := []string{"/redfish/v1", "/redfish/v1/Registries/", "/redfish/", "/redfish/v1/Registries"}
	actions := []capdir.Action{"alias", "alias", "alias", "fetched"}
	got := linksOfRoot(t, linking(raws, ""))
	for i, raw := range raws {
		if want := linkAt(i, raw, actions[i], ""); !slices.Equal(got[i+1:i+2], []capdir.Link{want}) {
			t.Errorf("link %d is %+v, want %+v", i, got[i+1], want)
		}
	}
}

func TestIntakeHoldsNoLinkPastTheBound(t *testing.T) {
	var b strings.Builder
	for i := range 2000 {
		fmt.Fprintf(&b, `,"L%04d":{"@odata.id":"/redfish/v1/x%d"}`, i, i)
	}
	body := []byte("{" + b.String()[1:] + "}")
	none := testing.AllocsPerRun(5, func() { _, _ = redfish.ReadResource(body, 0, 0) })
	for name, lim := range map[string]Limits{
		"links": {MaxLinks: 1, MaxLinkBytes: math.MaxInt64},
		"bytes": {MaxLinks: math.MaxInt, MaxLinkBytes: 1},
	} {
		got := testing.AllocsPerRun(5, func() {
			c := &crawler{byKey: map[string]*item{}, tainted: map[string]capdir.Rule{}, named: map[string]bool{}}
			if st := c.intake(lim, &item{url: serviceRoot}, body); st == nil {
				t.Fatal("intake did not stop at the bound")
			}
		})
		if got > none+40 {
			t.Errorf("bounded by %s, intake allocated %v times for 2000 links, a walk keeping none %v; want the links "+
				"past the bound never built", name, got, none)
		}
	}
}

func TestTaintHoldsNoKeyLongerThanALink(t *testing.T) {
	for key, held := range map[string]bool{
		"/redfish/v1/" + strings.Repeat("k", crawl.MaxLink-len("/redfish/v1/")):   true,
		"/redfish/v1/" + strings.Repeat("k", crawl.MaxLink-len("/redfish/v1/")+1): false,
	} {
		c := &crawler{byKey: map[string]*item{}, tainted: map[string]capdir.Rule{}, named: map[string]bool{}}
		lim := Limits{MaxLinks: math.MaxInt, MaxLinkBytes: math.MaxInt64}
		if st := c.intake(lim, &item{url: serviceRoot}, []byte(`{"Image":"`+key+`"}`)); st != nil {
			t.Fatalf("intake stopped: %+v", st)
		}
		if _, ok := c.tainted[key]; ok != held || c.named[key] != held {
			t.Errorf("a key of %d bytes tainted: %v, named %v, want %v", len(key), ok, c.named[key], held)
		}
	}
}

// redfish names the rules and actions of a link in words of its own, which capture converts to capdir's: every word it
// can give must be one of them, and every rule of capdir must be reachable.
func TestRedfishWordsAreCapdirs(t *testing.T) {
	const sessions = "/redfish/v1/SessionService/Sessions"
	body := `{"Actions":{"#A.B":{"target":"/redfish/v1/A/Actions/A.B"}},"ServerSentEventUri":"/redfish/v1/e",` +
		`"HttpPushUri":"/redfish/v1/p","MultipartHttpPushUri":"/redfish/v1/m","AdditionalDataURI":"/redfish/v1/d",` +
		`"Image":"/redfish/v1/i","SomeUri":"/redfish/v1/u","OtherURL":"/redfish/v1/u2","@odata.id":"/redfish/v1/x"}`
	links, err := redfish.Links([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	rules, actions := map[capdir.Rule]bool{}, map[capdir.Action]bool{}
	for _, l := range links {
		a, r := crawl.Skip(l, sessions)
		actions[capdir.Action(a)], rules[capdir.Rule(r)] = true, true
	}
	for _, raw := range []string{"https://pdu.example/x", sessions + "/1", "/redfish/v1/Systems/1/Actions/X",
		"/other", "/redfish/v1/ok"} {
		a, r := crawl.Skip(redfish.Link{Raw: raw}, sessions)
		actions[capdir.Action(a)], rules[capdir.Rule(r)] = true, true
	}
	wantRules := []capdir.Rule{capdir.RuleAction, capdir.RuleSSE, capdir.RuleUpload, capdir.RuleAttachment, capdir.RuleImage,
		capdir.RuleURI, capdir.RuleSession, capdir.RuleOutside}
	for r := range rules {
		if r != "" && !slices.Contains(wantRules, r) {
			t.Errorf("redfish gives the rule %q, which capdir does not list", r)
		}
	}
	for _, r := range wantRules {
		if !rules[r] {
			t.Errorf("no link reached the rule %q", r)
		}
	}
	for a := range actions {
		if !slices.Contains([]capdir.Action{"", capdir.ActionExternal, capdir.ActionSkipped}, a) {
			t.Errorf("redfish gives the action %q, which capdir does not list", a)
		}
	}
}
