// SPDX-License-Identifier: BSD-3-Clause

package scenariofile_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sineferro/roost/format/machinefile"
	"github.com/sineferro/roost/format/scenariofile"
	"github.com/sineferro/roost/testing/testkit"
	"github.com/sineferro/roost/yamlfile"
)

// scHead is the head of a scenario, and scSteps, scReqs and scWait a scenario of steps, of one session's requests, and
// of one wait's request, each a block of the lines the scenario holds under its key.
const scHead = "apiVersion: roost/v1\nkind: Scenario\n"

func scSteps(steps string) string { return scHead + "steps:\n" + steps }

func scReqs(reqs string) string {
	return scSteps("  - session:\n      login: admin\n      requests:\n" + reqs)
}

func scReq(r string) string { return scReqs("        - " + r + "\n") }

func scExpect(e string) string { return scReq("{method: GET, path: /redfish/v1, expect: " + e + "}") }

func scWait(w string) string { return scSteps("  - wait: " + w + "\n") }

// scClient is a step of the client redfishtool, given the rest of its members in braces.
func scClient(c string) string { return scNamed("redfishtool", c) }

// scNamed is a client step of the name given, and the rest of its members in braces.
func scNamed(name, c string) string {
	return scSteps("  - client: {name: " + name + ", " + strings.TrimPrefix(c, "{") + "\n")
}

// scTool is a client step of the tool given, and the rest of its members in braces.
func scTool(tool, c string) string {
	return scSteps("  - client: {tool: " + tool + ", " + strings.TrimPrefix(c, "{") + "\n")
}

// scTokened is the steps of a scenario after a session request that saves its token as tok.
func scTokened(steps string) string {
	return scReq("{method: GET, path: /redfish/v1, save: [{name: tok, header: X-Auth-Token}]}") +
		strings.TrimPrefix(steps, scHead+"steps:\n")
}

func scOp(o string) string { return scSteps("  - operator: " + o + "\n") }

const scRead = "{method: GET, path: /redfish/v1}"

// A full scenario: every form of every union, and a use of each placeholder.
const scFull = scHead + `needs: [reset, virtual-media, relay]
roles: [manager]
with: {image: "http://media.example.net/os/disk1.iso", order: [a, b], on: true, level: 3, nothing: null}
start: {bundle: b1}
machines:
  media: {start: {bundle: b2}, with: {image: other, order: [c]}}
schedule:
  - {after: 0s, act: machine-ac-restore, body: {feed: "{image}"}}
  - {after: 1h30m, act: machine-ac-loss, body: {feed: a}}
require:
  - {wait: {polls: 1, request: {method: GET, path: "{manager}"}, expect: {at: {/Id: m}}}}
steps:
  - session:
      login: admin
      requests:
        - {method: GET, path: "{manager}/VirtualMedia", save: [{name: slot, at: /Members/0/@odata.id}]}
        - {method: GET, path: "{$slot}", save: [{name: tag, header: ETag}, {name: whole, answer: true}]}
        - {method: GET, path: "{root}/Systems", save: [{name: list, at: /Members}]}
        - {method: POST, path: "{$slot}/Actions/VirtualMedia.InsertMedia", match: "{$slot}",
           body: {Image: "{image}", Order: "{order}", Mixed: "a {level}", N: 1.50, T: [true, null]},
           expect: {outcome: ok, at: {/a: {not: 1}, /b: {oneOf: [x, {source: "post codes"}]}, /c: {same: tag},
           /d: {equal: {not: [1, {a: null}]}}, /e: {equal: [x, 2]}}}}
        - {method: PATCH, path: "{$slot}", match: true, body: {Id: 1}, expect: {status: 204, excludes: ["{$tag}"]}}
        - {method: GET, path: "{item}", each: {in: list, pick: /@odata.id}, expect: {captured: {json: true, except: [/x]}}}
        - {method: GET, path: "{$slot}?$select=Id&$top=1",
           expect: {headers: {ETag: "{$tag}", Location: null}, captured: {head: true}}}
  - session:
      login: {user: root, password: "{image}"}
      requests: [{method: GET, path: /redfish/v1/Systems, expect: {at: {/Members: {has: {"@odata.id": "{$slot}"}}}}}]
  - name: client
    client:
      name: redfishtool
      auth: token
      token: "{$tag}"
      args: [Systems, -I, "1"]
      expect: {exit: nonzero, status: 401, captured: {bytes: "{root}"}}
      save: [{name: second, at: /X-Auth-Token}]
  - client: {name: other, auth: session, login: admin, args: [root], expect: {exit: 0}}
  - operator: {act: machine-firmware, body: {component: bmc, firmware: image, slot: pending, version: "{image}"},
    expect: {status: 409}}
  - operator: {act: machine-os, body: {computer: c, response: delays, delay: 3s}}
  - operator: {act: clock-advance, body: {by: 24h}}
  - wait: {operatorStatus: true, polls: 2, every: 12h, expect: {at: {/x: {same: whole}}}}
  - wait: {polls: 1024, every: 1s, request: {method: GET, path: "{manager}"}, expect: {outcome: ok}}
  - bundle: {bundle: b2}
  - bundle: {bundle: "{level}"}
  - wait: {polls: 2, every: 1s, retry: 16, request: {method: GET, path: "{manager}"}, expect: {outcome: ok}}
`

// isObject says whether v is an object of exactly these members, in this order.
func isObject(v any, names ...string) bool {
	o, ok := v.(machinefile.Object)
	return ok && slices.EqualFunc(o, names, func(m machinefile.Member, n string) bool { return m.Name == n })
}

func TestScenarioReads(t *testing.T) {
	s, err := scenariofile.Read([]byte(scFull))
	if err != nil {
		t.Fatalf("Read = %v", err)
	}
	if !slices.Equal(s.Needs, []string{"reset", "virtual-media", "relay"}) || !slices.Equal(s.Roles, []string{"manager"}) ||
		len(s.Steps) != 12 || len(s.Require) != 1 || s.Start == nil || s.Start.Bundle != "b1" {
		t.Errorf("the header read as %+v", s)
	}
	if p := s.With["order"]; !p.IsList || !slices.Equal(p.List, []string{"a", "b"}) {
		t.Errorf("a list parameter read as %+v", p)
	}
	if p := s.With["on"]; p.IsList || p.Scalar != true {
		t.Errorf("a boolean parameter read as %+v", p)
	}
	if p := s.With["level"]; p.Scalar != machinefile.Number("3") {
		t.Errorf("a number parameter read as %+v", p)
	}
	if p := s.With["nothing"]; p.IsList || p.Scalar != nil {
		t.Errorf("a null parameter read as %+v", p)
	}
	if o := s.Machines["media"]; o.Start.Bundle != "b2" || !o.With["order"].IsList {
		t.Errorf("a machine's own values read as %+v", o)
	}
	reqs := s.Steps[0].Session.Requests
	if l := s.Steps[0].Session.Login; !l.Admin || l.User != "" {
		t.Errorf("the administrator's login read as %+v", l)
	}
	if l := s.Steps[1].Session.Login; l.Admin || l.User != "root" || l.Password != "{image}" {
		t.Errorf("a user's login read as %+v", l)
	}
	if m := reqs[3].Match; m.Own || m.Path != "{$slot}" {
		t.Errorf("a match of a path read as %+v", m)
	}
	if m := reqs[4].Match; !m.Own || m.Path != "" {
		t.Errorf("a match of its own read as %+v", m)
	}
	if !reqs[3].Body.Set || reqs[5].Each.In != "list" || reqs[5].Each.Pick != "/@odata.id" {
		t.Errorf("a body or an each read wrong: %+v %+v", reqs[3].Body, reqs[5].Each)
	}
	at := reqs[3].Expect.At
	if at["/a"].Op != "not" || at["/b"].Op != "oneOf" || len(at["/b"].Values) != 2 || at["/c"].Op != "same" ||
		at["/c"].Name != "tag" {
		t.Errorf("the tests of an expect read as %+v", at)
	}
	if d := at["/d"]; d.Op != "equal" || !isObject(d.Value.V, "not") {
		t.Errorf("an equal of an object read as %+v", d)
	}
	if e, ok := at["/e"].Value.V.([]any); at["/e"].Op != "equal" || !ok || len(e) != 2 {
		t.Errorf("an equal of a list read as %+v", at["/e"])
	}
	if h := s.Steps[1].Session.Requests[0].Expect.At["/Members"]; h.Op != "has" || !isObject(h.Value.V, "@odata.id") {
		t.Errorf("a has read as %+v", h)
	}
	if b := reqs[3].Body; !isObject(b.V, "Image", "Order", "Mixed", "N", "T") || b.Bad {
		t.Errorf("a body read as %+v, want its members in the order written", b)
	}
	if o := at["/b"].Values[1]; o.Row != "post codes" || o.Err != "" {
		t.Errorf("a source read as %+v", o)
	}
	if c := reqs[5].Expect.Captured; !c.JSON.Own || c.Bytes.Own || !slices.Equal(c.Except, []string{"/x"}) {
		t.Errorf("a capture check read as %+v", c)
	}
	if h := reqs[6].Expect; reqs[6].Path != "{$slot}?$select=Id&$top=1" || len(h.Headers) != 2 ||
		h.Headers["ETag"] == nil || *h.Headers["ETag"] != "{$tag}" {
		t.Errorf("a query or a header check read as %q, %+v", reqs[6].Path, h.Headers)
	}
	if v, held := reqs[6].Expect.Headers["Location"]; !held || v != nil {
		t.Errorf("a header expected absent read as %v, held %v", v, held)
	}
	if c := reqs[6].Expect.Captured; !c.Head || c.Bytes != (scenariofile.PathRef{}) || c.JSON != (scenariofile.PathRef{}) {
		t.Errorf("a head check alone read as %+v", c)
	}
	c := s.Steps[2]
	if c.Name != "client" || c.Client.Name != "redfishtool" || c.Client.Auth != "token" || c.Client.Expect.Exit != "nonzero" ||
		c.Client.Expect.Captured.Bytes.Path != "{root}" || c.Client.Save[0].At != "/X-Auth-Token" {
		t.Errorf("a client step read as %+v", c)
	}
	if n := s.Steps[3].Client.Name; n != "other" {
		t.Errorf("a client step of another name read as %q", n)
	}
	if o := s.Steps[4].Operator; o.Act != "machine-firmware" || o.Expect == nil || o.Expect.Status != 409 ||
		!isObject(o.Body.V, "component", "firmware", "slot", "version") {
		t.Errorf("an act of an expected status read as %+v", o)
	}
	if o := s.Steps[5].Operator; o.Act != "machine-os" || o.Expect != nil ||
		!isObject(o.Body.V, "computer", "response", "delay") {
		t.Errorf("an act read as %+v", o)
	}
	if w := s.Steps[7].Wait; !w.OperatorStatus || w.Polls != 2 || w.Every != yamlfile.Duration(12*time.Hour) || w.Retry != 0 {
		t.Errorf("a wait read as %+v", w)
	}
	if w := s.Steps[11].Wait; w.Retry != 16 {
		t.Errorf("a wait that makes the step before it again read as %+v", w)
	}
	if b := s.Steps[9].Bundle; b.Bundle != "b2" {
		t.Errorf("a bundle step read as %+v", b)
	}
}

// scRow is a scenario and what reading it is refused with.
type scRow struct{ name, body, why string }

const bad = "is not a valid scenario: "

// The refusals of a scenario's own, one row for each way of each, each planting HUNTER2 where free text is read.
var scRefusals = []scRow{
	{"no steps", scHead + "needs: [HUNTER2]\nsteps: []\n", bad + "/needs/0: a need this build does not know"},
	{"a feature of a capability's name misspelt", scHead + "needs: [Reset]\nsteps: []\n",
		bad + "/needs/0: a need this build does not know"},
	{"a need twice", scHead + "needs: [reset, reset]\nsteps: []\n", bad + "/needs/1: a need named twice"},
	{"no step at all", scHead, bad + "/steps: no steps"},
	{"an arm of desync with no need of it", scHead + "steps:\n  - operator: {act: desync-arm, body: {controller: HUNTER2}}\n",
		bad + "/steps/0/operator/act: an act that needs a capability the scenario does not need"},
	{"a role that is no name", scHead + "roles: [HUNTER2 x]\nsteps: []\n", bad + "/roles/0: a role that is not a name"},
	{"a role twice", scHead + "roles: [a, a]\nsteps: []\n", bad + "/roles/1: a role named twice"},
	{"a role named as root", scHead + "roles: [root]\nsteps: []\n", bad + "/roles/0: a role named root or item"},
	{"a parameter that is no name", scHead + "with: {HUNTER2 x: 1}\nsteps: []\n",
		bad + "/with/HUNTER2 x: a parameter that is not named by a name"},
	{"a parameter named as a role", scHead + "roles: [a]\nwith: {a: HUNTER2}\nsteps: []\n",
		bad + "/with/a: a parameter named as a role, root or item"},
	{"a parameter named item", scHead + "with: {item: HUNTER2}\nsteps: []\n",
		bad + "/with/item: a parameter named as a role, root or item"},
	{"a parameter of a mapping", scHead + "with: {a: {b: HUNTER2}}\nsteps: []\n", "has a value of the wrong type"},
	{"a list parameter of numbers", scHead + "with: {a: [1]}\nsteps: []\n", "has a value of the wrong type"},
	{"a list parameter of a list", scHead + "with: {a: [[HUNTER2]]}\nsteps: []\n", "has a value of the wrong type"},
	{"a number parameter not as JSON writes it", scHead + "with: {a: 0x10}\nsteps: []\n", "has a value of the wrong type"},
	{"a start bundle that is no id", scHead + "start: {bundle: HUNTER2 x}\nsteps: []\n",
		bad + "/start/bundle: a start bundle that is not named by an id"},
	{"a start with switches", scSteps("  - bundle: {bundle: b}\n") + "start: {bundle: b1, on: [s1]}\n", "has an unknown field"},
	{"a machine that is no id", scHead + "machines: {HUNTER2 x: {}}\nsteps: []\n",
		bad + "/machines/HUNTER2 x: a machine that is not named by an id"},
	{"a machine's parameter not declared", scHead + "machines: {m: {with: {HUNTER2: a}}}\nsteps: []\n",
		bad + "/machines/m/with/HUNTER2: a parameter the scenario does not declare"},
	{"a machine's parameter of another kind", scHead + "with: {a: x}\nmachines: {m: {with: {a: [HUNTER2]}}}\nsteps: []\n",
		bad + "/machines/m/with/a: a parameter of another kind than the scenario's"},
	{"a step name that is no name", scSteps("  - {name: HUNTER2!, bundle: {bundle: b}}\n"),
		bad + "/steps/0/name: a step name that is not a name"},
	{"a step of no kind", scSteps("  - {name: HUNTER2}\n"), bad + "/steps/0: a step of no kind"},
	{"a step of two kinds", scSteps("  - {operator: {act: clock-advance, body: {by: 1s}}, bundle: {bundle: HUNTER2}}\n"),
		bad + "/steps/0: a step of more than one kind"},
	{"a step of a kind tyto does not have", scSteps("  - {HUNTER2: {}}\n"), "has an unknown field"},
	{"an operator before the steps",
		scHead + "require:\n  - operator: {act: clock-advance, body: {by: 1s}}\nsteps:\n  - bundle: {bundle: b}\n",
		bad + "/require/0: a require that is not one read of a path"},
	{"a write before the steps", scHead +
		"require:\n  - session: {login: admin, requests: [{method: POST, path: /redfish/v1}]}\n" +
		"steps:\n  - bundle: {bundle: b}\n", bad + "/require/0: a require that is not one read of a path"},
	{"a session of no login", scSteps("  - session: {requests: [" + scRead + "]}\n"),
		bad + "/steps/0/session/login: a login that is neither admin nor a user and a password"},
	{"a login of a user and no password", scSteps("  - session: {login: {user: HUNTER2, password: \"\"}, requests: [" + scRead +
		"]}\n"), bad + "/steps/0/session/login: a login that is neither admin nor a user and a password"},
	{"a login that is neither", scSteps("  - session: {login: HUNTER2, requests: [" + scRead + "]}\n"),
		"has a value of the wrong type"},
	{"a login with a member more", scSteps("  - session: {login: {user: a, password: b, HUNTER2: c}, requests: [" + scRead +
		"]}\n"),
		"has a value of the wrong type"},
	{"a login over its limit", scSteps("  - session: {login: {user: " + strings.Repeat("u", 257) + ", password: b}, requests: [" +
		scRead +
		"]}\n"), bad + "/steps/0/session/login/user: a text over 256 bytes"},
	{"a session of no requests", scSteps("  - session: {login: admin, requests: []}\n"),
		bad + "/steps/0/session/requests: no requests"},
	{"a method tyto does not use", scReq("{method: HUNTER2, path: /redfish/v1}"),
		bad + "/steps/0/session/requests/0/method: a method that is none of GET, POST, PATCH, PUT and DELETE"},
	{"an each over a name not saved", scReq("{method: GET, path: \"{item}\", each: {in: HUNTER2}}"),
		bad + "/steps/0/session/requests/0/each/in: a list saved by no earlier request"},
	{"an each by a pointer that is none", scReqs("        - {method: GET, path: /redfish/v1, save: [{name: l, at: /a}]}\n" +
		"        - {method: GET, path: \"{item}\", each: {in: l, pick: HUNTER2}}\n"),
		bad + "/steps/0/session/requests/1/each/pick: a pointer that is no JSON Pointer"},
	{"an each in an each", scReqs("        - {method: GET, path: /redfish/v1, save: [{name: l, at: /a}]}\n" +
		"        - {method: GET, path: \"{item}\", each: {in: l, each: {in: HUNTER2}}}\n"), "has an unknown field"},
	{"an each in a wait's request", scWait("{polls: 1, request: {method: GET, path: /redfish/v1, each: {in: HUNTER2}}, " +
		"expect: {outcome: ok}}"), bad + "/steps/0/wait/request: a wait's request with more than a method and a path"},
	{"a save in a request that repeats", scReqs("        - {method: GET, path: /redfish/v1, save: [{name: l, at: /a}]}\n" +
		"        - {method: GET, path: \"{item}\", each: {in: l}, save: [{name: HUNTER2, at: /b}]}\n"),
		bad + "/steps/0/session/requests/1/save: a save in a request that repeats"},
	{"an item outside an each", scReq("{method: GET, path: \"{item}\"}"),
		bad + "/steps/0/session/requests/0/path: an item outside a request that repeats"},
	{"a body on a read", scReq("{method: GET, path: /redfish/v1, body: {a: HUNTER2}}"),
		bad + "/steps/0/session/requests/0/body: a body on a request that takes none"},
	{"a body on a delete", scReq("{method: DELETE, path: /redfish/v1, body: {a: HUNTER2}}"),
		bad + "/steps/0/session/requests/0/body: a body on a request that takes none"},
	{"a body with a number not as JSON writes it", scReq("{method: POST, path: /redfish/v1, body: {a: 0x10}}"),
		bad + "/steps/0/session/requests/0/body: a body that is not JSON as JSON writes it"},
	{"a body with a member name that is no text", scReq("{method: POST, path: /redfish/v1, body: {[HUNTER2]: 1}}"),
		bad + "/steps/0/session/requests/0/body: a body that is not JSON as JSON writes it"},
	{"a brace in a member name", scReq("{method: POST, path: /redfish/v1, body: {\"{root}\": HUNTER2}}"),
		bad + "/steps/0/session/requests/0/body: a brace in a member name"},
	{"a brace that is no placeholder", scReq("{method: POST, path: /redfish/v1, body: {a: \"HUNTER2 {\"}}"),
		bad + "/steps/0/session/requests/0/body: a brace that is no placeholder"},
	{"a closing brace alone", scReq("{method: POST, path: /redfish/v1, body: {a: \"HUNTER2}\"}}"),
		bad + "/steps/0/session/requests/0/body: a brace that is no placeholder"},
	{"a placeholder in a placeholder", scReq("{method: POST, path: /redfish/v1, body: {a: \"{{root}}HUNTER2\"}}"),
		bad + "/steps/0/session/requests/0/body: a brace that is no placeholder"},
	{"a placeholder outside the closed set", scReq("{method: POST, path: /redfish/v1, body: {a: \"{HUNTER2}\"}}"),
		bad + "/steps/0/session/requests/0/body: a placeholder that is no parameter and no role of the scenario"},
	{"a placeholder of an expression", scReq("{method: POST, path: /redfish/v1, body: {a: \"{root+HUNTER2}\"}}"),
		bad + "/steps/0/session/requests/0/body: a brace that is no placeholder"},
	{"a saved name used before it is saved", scReq("{method: POST, path: /redfish/v1, body: {a: \"{$HUNTER2}\"}}"),
		bad + "/steps/0/session/requests/0/body: a placeholder of a name saved by no earlier step"},
	{"a request's own save used by itself", scReq("{method: GET, path: \"{$HUNTER2}\", save: [{name: HUNTER2, at: /a}]}"),
		bad + "/steps/0/session/requests/0/path: a placeholder of a name saved by no earlier step"},
	{"a role not named in roles", scReq("{method: GET, path: \"{manager}\"}"),
		bad + "/steps/0/session/requests/0/path: a placeholder that is no parameter and no role of the scenario"},
	{"a list parameter in the middle of a text", scHead + "with: {l: [a]}\nsteps:\n  - session:\n      login: admin\n" +
		"      requests: [{method: POST, path: /redfish/v1, body: {a: \"HUNTER2 {l}\"}}]\n",
		bad + "/steps/0/session/requests/0/body: a list parameter in the middle of a text"},
	{"a list parameter in a path", scHead + "with: {l: [HUNTER2]}\nsteps:\n  - session:\n      login: admin\n" +
		"      requests: [{method: GET, path: \"{l}\"}]\n",
		bad + "/steps/0/session/requests/0/path: a list parameter where a text goes"},
	{"a path outside the service", scReq("{method: GET, path: /HUNTER2}"),
		bad + "/steps/0/session/requests/0/path: a path outside /redfish"},
	{"a path of no bytes", scReq("{method: GET, path: \"\"}"), bad + "/steps/0/session/requests/0/path: no path"},
	{"a path with an empty query", scReq("{method: GET, path: \"/redfish/v1?\"}"),
		bad + "/steps/0/session/requests/0/path: a path with an empty query"},
	{"a query with a space", scReq("{method: GET, path: \"/redfish/v1?a=HUNTER2 b\"}"),
		bad + "/steps/0/session/requests/0/path: a query with a space, a ?, a # or a byte outside ASCII"},
	{"a query with a second question mark", scReq("{method: GET, path: \"/redfish/v1?a=HUNTER2?b\"}"),
		bad + "/steps/0/session/requests/0/path: a query with a space, a ?, a # or a byte outside ASCII"},
	{"a query with a fragment", scReq("{method: GET, path: \"/redfish/v1?a=HUNTER2#b\"}"),
		bad + "/steps/0/session/requests/0/path: a query with a space, a ?, a # or a byte outside ASCII"},
	{"a query with a byte outside ASCII", scReq("{method: GET, path: \"/redfish/v1?a=HUNTER2\\u00e9\"}"),
		bad + "/steps/0/session/requests/0/path: a query with a space, a ?, a # or a byte outside ASCII"},
	{"a query with a control byte", scReq("{method: GET, path: \"/redfish/v1?a=HUNTER2\\x7f\"}"),
		bad + "/steps/0/session/requests/0/path: a query with a space, a ?, a # or a byte outside ASCII"},
	{"a query after a path that is bad", scReq("{method: GET, path: \"/redfish/v1/../HUNTER2?a=1\"}"),
		bad + "/steps/0/session/requests/0/path: a path with a dot segment"},
	{"a query in a wait's path",
		scWait("{request: {method: GET, path: \"/redfish/v1?HUNTER2 x\"}, polls: 1, expect: {status: 200}}"),
		bad + "/steps/0/wait/request/path: a query with a space, a ?, a # or a byte outside ASCII"},
	{"a query over the length of a path", scReq("{method: GET, path: \"/redfish/v1?" + strings.Repeat("a", 2048) + "\"}"),
		bad + "/steps/0/session/requests/0/path: a path over 2 KiB"},
	{"a match path with a bad query", scReq("{method: PATCH, path: /redfish/v1, match: \"/redfish/v1?HUNTER2 x\", body: {a: 1}}"),
		bad + "/steps/0/session/requests/0/match: a query with a space, a ?, a # or a byte outside ASCII"},
	{"a header check of a client", scClient("{auth: basic, args: [root], expect: {headers: {ETag: HUNTER2}}}"),
		bad + "/steps/0/client/expect/headers: a check that this answer has nothing for"},
	{"a header check of the status", scWait("{operatorStatus: true, polls: 1, expect: {headers: {ETag: HUNTER2}}}"),
		bad + "/steps/0/wait/expect/headers: a check that this answer has nothing for"},
	{"a header name with a space", scExpect("{headers: {\"HUNTER2 x\": a}}"),
		bad + "/steps/0/session/requests/0/expect/headers/HUNTER2 x: a header of a name that is no header's"},
	{"a header name with a colon", scExpect("{headers: {\"HUNTER2:\": a}}"),
		bad + "/steps/0/session/requests/0/expect/headers/HUNTER2:: a header of a name that is no header's"},
	{"a header name of no letters first", scExpect("{headers: {\"-HUNTER2\": a}}"),
		bad + "/steps/0/session/requests/0/expect/headers/-HUNTER2: a header of a name that is no header's"},
	{"a header name over 64 bytes", scExpect("{headers: {" + strings.Repeat("H", 65) + ": a}}"),
		bad + "/steps/0/session/requests/0/expect/headers/" + strings.Repeat("H", 65) +
			": a header of a name that is no header's"},
	{"a header named twice in two cases", scExpect("{headers: {ETag: HUNTER2, etag: HUNTER2}}"),
		bad + "/steps/0/session/requests/0/expect/headers/etag: a header named twice"},
	{"a header value that is a number", scExpect("{headers: {Retry-After: 5}}"), "has a value of the wrong type"},
	{"a header value that is a list", scExpect("{headers: {Retry-After: [HUNTER2]}}"), "has a value of the wrong type"},
	{"a header value with a control byte", scExpect("{headers: {ETag: \"HUNTER2\\n\"}}"),
		bad + "/steps/0/session/requests/0/expect/headers/ETag: a header value that is not printable ASCII"},
	{"a header value outside ASCII", scExpect("{headers: {ETag: \"HUNTER2\\u00e9\"}}"),
		bad + "/steps/0/session/requests/0/expect/headers/ETag: a header value that is not printable ASCII"},
	{"a header value with a space before it", scExpect("{headers: {ETag: \" HUNTER2\"}}"),
		bad + "/steps/0/session/requests/0/expect/headers/ETag: a header value with a space at either end"},
	{"a header value with a space after it", scExpect("{headers: {ETag: \"HUNTER2 \"}}"),
		bad + "/steps/0/session/requests/0/expect/headers/ETag: a header value with a space at either end"},
	{"a header value over 256 bytes", scExpect("{headers: {ETag: " + strings.Repeat("x", 257) + "}}"),
		bad + "/steps/0/session/requests/0/expect/headers/ETag: a text over 256 bytes"},
	{"a header value that names a saved name not yet saved", scExpect("{headers: {ETag: \"{$HUNTER2}\"}}"),
		bad + "/steps/0/session/requests/0/expect/headers/ETag: a placeholder of a name saved by no earlier step"},
	{"a head capture check of a client",
		scClient("{auth: basic, args: [root], expect: {captured: {bytes: /redfish/v1, head: true}}}"),
		bad + "/steps/0/client/expect/captured/head: a check that this answer has nothing for"},
	{"a head capture check of the status", scWait("{operatorStatus: true, polls: 1, expect: {captured: {head: true}}}"),
		bad + "/steps/0/wait/expect/captured: a check that this answer has nothing for"},
	{"a head capture check with an except of no JSON", scExpect("{captured: {head: true, except: [/a]}}"),
		bad + "/steps/0/session/requests/0/expect/captured/except: an except with no JSON"},
	{"a head capture check of a path outside the service", scExpect("{captured: {json: HUNTER2, head: true}}"),
		bad + "/steps/0/session/requests/0/expect/captured/json: a path outside /redfish"},
	{"a require that checks a header", scHead + "require:\n  - wait: {request: {method: GET, path: /redfish/v1}, polls: 1, " +
		"expect: {headers: {ETag: HUNTER2}}}\nsteps:\n  - bundle: {bundle: HUNTER2}\n",
		bad + "/require/0/wait/expect/headers: a check of a head, which nothing was sent to give"},
	{"a require that checks the capture's head", scHead + "require:\n  - wait: {request: {method: GET, path: /redfish/v1}, " +
		"polls: 1, expect: {captured: {head: true}}}\nsteps:\n  - bundle: {bundle: HUNTER2}\n",
		bad + "/require/0/wait/expect/captured/head: a check of a head, which nothing was sent to give"},
	{"a path with a fragment", scReq("{method: GET, path: \"/redfish/v1#HUNTER2\"}"),
		bad + "/steps/0/session/requests/0/path: a path with a query or a fragment"},
	{"a path with a dot segment", scReq("{method: GET, path: /redfish/./HUNTER2}"),
		bad + "/steps/0/session/requests/0/path: a path with a dot segment"},
	{"a path with a dot-dot segment after a placeholder", scReq("{method: GET, path: \"{root}/../HUNTER2\"}"),
		bad + "/steps/0/session/requests/0/path: a path with a dot segment"},
	{"a path with an encoded dot segment", scReq("{method: GET, path: /redfish/%2e%2E/HUNTER2}"),
		bad + "/steps/0/session/requests/0/path: a path with a dot segment"},
	{"a path with a bad escape", scReq("{method: GET, path: /redfish/%zz}"),
		bad + "/steps/0/session/requests/0/path: a path with an escape that is none"},
	{"a path with an empty segment", scReq("{method: GET, path: \"/redfish//HUNTER2\"}"),
		bad + "/steps/0/session/requests/0/path: a path with an empty segment"},
	{"a path with a space", scReq("{method: GET, path: \"/redfish/HUNTER2 x\"}"),
		bad + "/steps/0/session/requests/0/path: a path with a space, a backslash or a byte outside printable ASCII"},
	{"a path past ASCII", scReq("{method: GET, path: \"/redfish/\\u00e9HUNTER2\"}"),
		bad + "/steps/0/session/requests/0/path: a path with a space, a backslash or a byte outside printable ASCII"},
	{"a match of a path outside the service", scReq("{method: POST, path: /redfish/v1, match: HUNTER2}"),
		bad + "/steps/0/session/requests/0/match: a path outside /redfish"},
	{"a match of false", scReq("{method: POST, path: /redfish/v1, match: false}"), "has a value of the wrong type"},
	{"an expect of no checks", scExpect("{}"), bad + "/steps/0/session/requests/0/expect: an expect of no checks"},
	{"an outcome tyto does not know", scExpect("{outcome: HUNTER2}"),
		bad + "/steps/0/session/requests/0/expect/outcome: an outcome that is none of ok, refused and not-found"},
	{"the old outcome read", scExpect("{outcome: read}"),
		bad + "/steps/0/session/requests/0/expect/outcome: an outcome that is none of ok, refused and not-found"},
	{"the old outcome effect", scExpect("{outcome: effect}"),
		bad + "/steps/0/session/requests/0/expect/outcome: an outcome that is none of ok, refused and not-found"},
	{"the old outcome notFound", scExpect("{outcome: notFound}"),
		bad + "/steps/0/session/requests/0/expect/outcome: an outcome that is none of ok, refused and not-found"},
	{"an outcome and a status", scExpect("{outcome: ok, status: 200}"),
		bad + "/steps/0/session/requests/0/expect/outcome: an outcome beside a status"},
	{"a status below 100", scExpect("{status: 99}"),
		bad + "/steps/0/session/requests/0/expect/status: a status outside 100 to 599"},
	{"a status above 599", scExpect("{status: 600}"),
		bad + "/steps/0/session/requests/0/expect/status: a status outside 100 to 599"},
	{"a status of zero written out", scExpect("{status: 0}"),
		bad + "/steps/0/session/requests/0/expect/status: a status outside 100 to 599"},
	{"a status of zero beside an exit", scClient("{auth: basic, args: [root], expect: {exit: 0, status: 0}}"),
		bad + "/steps/0/client/expect/status: a status outside 100 to 599"},
	{"a status of text", scExpect("{status: HUNTER2}"), "has a value of the wrong type"},
	{"an exit of a Redfish answer", scExpect("{exit: 0}"),
		bad + "/steps/0/session/requests/0/expect/exit: a check that this answer has nothing for"},
	{"a client of no name", scSteps("  - client: {auth: basic, args: [root]}\n"),
		bad + "/steps/0/client: a client of neither a name nor a tool"},
	{"a client of a name that is no name", scNamed("\"a b\"", "{auth: basic, args: [root]}"),
		bad + "/steps/0/client/name: a name that is not one"},
	{"a client of a name over its length", scNamed(strings.Repeat("c", 65), "{auth: basic, args: [root]}"),
		bad + "/steps/0/client/name: a name that is not one"},
	{"a client of both a name and a tool", scSteps("  - client: {name: redfishtool, tool: t, auth: basic, args: [root]}\n"),
		bad + "/steps/0/client: a client of both a name and a tool"},
	{"a tool of a name that is no name", scTool("\"a b\"", "{auth: basic, args: [root]}"),
		bad + "/steps/0/client/tool: a name that is not one"},
	{"a tool of a name over its length", scTool(strings.Repeat("c", 65), "{auth: basic, args: [root]}"),
		bad + "/steps/0/client/tool: a name that is not one"},
	{"a tool argument that holds a URL", scTool("t", "{auth: basic, args: [--url=http://HUNTER2]}"),
		bad + "/steps/0/client/args/0: an argument holding a URL"},
	{"a tool argument over 256 bytes", scTool("t", "{auth: basic, args: [-"+strings.Repeat("a", 256)+"]}"),
		bad + "/steps/0/client/args/0: a text over 256 bytes"},
	{"a tool token that leads with a dash", scTool("t", "{auth: token, token: -HUNTER2, args: [x]}"),
		bad + "/steps/0/client/token: a token that leads with a dash"},
	{"a tool of no arguments", scTool("t", "{auth: basic, args: []}"), bad + "/steps/0/client/args: no arguments"},
	{"a tool of an authentication this build does not know", scTool("t", "{auth: HUNTER2, args: [x]}"),
		bad + "/steps/0/client/auth: an authentication that is none of basic, session and token"},
	{"a tool of a placeholder outside the set", scTool("t", "{auth: basic, args: [\"{HUNTER2}\"]}"),
		bad + "/steps/0/client/args/0: a placeholder that is no parameter and no role of the scenario"},
	{"a contains check of a Redfish answer", scExpect("{contains: [a]}"),
		bad + "/steps/0/session/requests/0/expect/contains: a check that this answer has nothing for"},
	{"a golden check of a Redfish answer", scExpect("{golden: g}"),
		bad + "/steps/0/session/requests/0/expect/golden: a check that this answer has nothing for"},
	{"a golden check of a wait's Redfish answer", scWait("{request: " + scRead + ", polls: 1, expect: {golden: g}}"),
		bad + "/steps/0/wait/expect/golden: a check that this answer has nothing for"},
	{"a golden check of an operator status", scWait("{operatorStatus: true, polls: 1, expect: {golden: g}}"),
		bad + "/steps/0/wait/expect/golden: a check that this answer has nothing for"},
	{"a golden of a path", scTool("t", "{auth: basic, args: [x], expect: {golden: ../g}}"),
		bad + "/steps/0/client/expect/golden: a golden that is not named by an id"},
	{"a golden of a name over 128 bytes",
		scTool("t", "{auth: basic, args: [x], expect: {golden: "+strings.Repeat("g", 129)+"}}"),
		bad + "/steps/0/client/expect/golden: a golden that is not named by an id"},
	{"a golden of a placeholder", scTool("t", "{auth: basic, args: [x], expect: {golden: \"{root}\"}}"),
		bad + "/steps/0/client/expect/golden: a golden that is not named by an id"},
	{"a contains check of an operator status", scWait("{operatorStatus: true, polls: 1, expect: {contains: [a]}}"),
		bad + "/steps/0/wait/expect/contains: a check that this answer has nothing for"},
	{"a contains check of a wait's Redfish answer",
		scWait("{request: " + scRead + ", polls: 1, expect: {contains: [a]}}"),
		bad + "/steps/0/wait/expect/contains: a check that this answer has nothing for"},
	{"a contains text of no bytes", scClient("{auth: basic, args: [root], expect: {contains: [\"\"]}}"),
		bad + "/steps/0/client/expect/contains/0: a text of no bytes"},
	{"a contains text over 256 bytes",
		scTool("t", "{auth: basic, args: [x], expect: {contains: ["+strings.Repeat("c", 257)+"]}}"),
		bad + "/steps/0/client/expect/contains/0: a text over 256 bytes"},
	{"65 contains texts", scTool("t", "{auth: basic, args: [x], expect: {contains: ["+strings.Join(each(65, "c"), ", ")+"]}}"),
		bad + "/steps/0/client/expect/contains: more than 64 texts"},
	{"a contains text of a placeholder outside the set",
		scTool("t", "{auth: basic, args: [x], expect: {contains: [\"{HUNTER2}\"]}}"),
		bad + "/steps/0/client/expect/contains/0: a placeholder that is no parameter and no role of the scenario"},
	{"a contains of no text, alone", scTool("t", "{auth: basic, args: [x], expect: {contains: []}}"),
		bad + "/steps/0/client/expect: an expect of no checks"},
	{"a contains of text, not a list", scTool("t", "{auth: basic, args: [x], expect: {contains: HUNTER2}}"),
		"has a value of the wrong type"},
	{"the old client step", scSteps("  - redfishtool: {auth: basic, args: [root]}\n"), "has an unknown field"},
	{"the files check that once was", scTool("t", "{auth: basic, args: [x], expect: {files: [{path: a, is: file}]}}"),
		"has an unknown field"},
	{"an exit that is neither", scClient("{auth: basic, args: [root], expect: {exit: HUNTER2}}"),
		bad + "/steps/0/client/expect/exit: an exit that is neither nonzero nor 0 to 255"},
	{"an outcome of a client's answer", scClient("{auth: basic, args: [root], expect: {outcome: ok}}"),
		bad + "/steps/0/client/expect/outcome: a check that this answer has nothing for"},
	{"an outcome of the status", scWait("{operatorStatus: true, polls: 1, expect: {outcome: HUNTER2}}"),
		bad + "/steps/0/wait/expect/outcome: a check that this answer has nothing for"},
	{"a pointer that is none", scExpect("{at: {HUNTER2: 1}}"),
		bad + "/steps/0/session/requests/0/expect/at/HUNTER2: a pointer that is no JSON Pointer"},
	{"a pointer with a bad escape", scExpect("{at: {/a~2HUNTER2: 1}}"),
		bad + "/steps/0/session/requests/0/expect/at/~1a~02HUNTER2: a pointer that is no JSON Pointer"},
	{"a pointer with a brace", scExpect("{at: {\"/{root}\": 1}}"),
		bad + "/steps/0/session/requests/0/expect/at/~1{root}: a pointer with a control byte or a brace"},
	{"a test with two operators", scExpect("{at: {/a: {not: 1, has: HUNTER2}}}"), "has a value of the wrong type"},
	{"a test with an operator and a member", scExpect("{at: {/a: {not: 1, b: HUNTER2}}}"), "has a value of the wrong type"},
	{"a test of a literal object", scExpect("{at: {/a: {HUNTER2: 1}}}"), "has a value of the wrong type"},
	{"a test of a literal object that mentions a test word as a value", scExpect("{at: {/a: {note: not}}}"),
		"has a value of the wrong type"},
	{"a test of a bare list", scExpect("{at: {/a: [1, 2]}}"), "has a value of the wrong type"},
	{"a test of a bare list of words", scExpect("{at: {/a: [not, 1]}}"), "has a value of the wrong type"},
	{"a test of an empty mapping", scExpect("{at: {/a: {}}}"), "has a value of the wrong type"},
	{"an equal with a member more", scExpect("{at: {/a: {equal: 1, b: HUNTER2}}}"), "has a value of the wrong type"},
	{"an equal of a value not as JSON writes it", scExpect("{at: {/a: {equal: 0x10}}}"),
		bad + "/steps/0/session/requests/0/expect/at/~1a: a value that is not JSON as JSON writes it"},
	{"a oneOf of a scalar", scExpect("{at: {/a: {oneOf: HUNTER2}}}"), "has a value of the wrong type"},
	{"a oneOf of none", scExpect("{at: {/a: {oneOf: []}}}"), bad + "/steps/0/session/requests/0/expect/at/~1a/oneOf: no values"},
	{"a same of a name not saved", scExpect("{at: {/a: {same: HUNTER2}}}"),
		bad + "/steps/0/session/requests/0/expect/at/~1a/same: a name saved by no earlier step"},
	{"a same of a list", scExpect("{at: {/a: {same: [HUNTER2]}}}"), "has a value of the wrong type"},
	{"a oneOf of a mapping that is no source", scExpect("{at: {/a: {oneOf: {a: 1}}}}"), "has a value of the wrong type"},
	{"a oneOf of a source of a name with a brace", scExpect("{at: {/a: {oneOf: {source: \"HUNTER2 {\"}}}}"),
		bad + "/steps/0/session/requests/0/expect/at/~1a/oneOf: a source that is not the name of a row"},
	{"a oneOf of a source with a member more", scExpect("{at: {/a: {oneOf: {source: row, HUNTER2: 1}}}}"),
		bad + "/steps/0/session/requests/0/expect/at/~1a/oneOf: a source that is not the name of a row"},
	{"a source of a name with a brace", scExpect("{at: {/a: {source: \"HUNTER2 {\"}}}"),
		bad + "/steps/0/session/requests/0/expect/at/~1a: a source that is not the name of a row"},
	{"a source with a member more", scExpect("{at: {/a: {source: row, HUNTER2: 1}}}"),
		bad + "/steps/0/session/requests/0/expect/at/~1a: a source that is not the name of a row"},
	{"a source of a number", scExpect("{at: {/a: {source: 1}}}"),
		bad + "/steps/0/session/requests/0/expect/at/~1a: a source that is not the name of a row"},
	{"a value not as JSON writes it", scExpect("{at: {/a: 0x10}}"),
		bad + "/steps/0/session/requests/0/expect/at/~1a: a value that is not JSON as JSON writes it"},
	{"a value with a placeholder outside the set", scExpect("{at: {/a: {has: \"{HUNTER2}\"}}}"),
		bad + "/steps/0/session/requests/0/expect/at/~1a/has: a placeholder that is no parameter and no role of the scenario"},
	{"an excluded text of no bytes", scExpect("{excludes: [\"\"]}"),
		bad + "/steps/0/session/requests/0/expect/excludes/0: a text of no bytes"},
	{"an excluded text over 256 bytes", scExpect("{excludes: [" + strings.Repeat("x", 257) + "]}"),
		bad + "/steps/0/session/requests/0/expect/excludes/0: a text over 256 bytes"},
	{"a capture check of neither", scExpect("{captured: {}}"),
		bad + "/steps/0/session/requests/0/expect/captured: a capture check of neither bytes, JSON nor a head"},
	{"a capture check of both", scExpect("{captured: {bytes: true, json: true}}"),
		bad + "/steps/0/session/requests/0/expect/captured: a capture check of both bytes and JSON"},
	{"a capture check of bytes with an except", scExpect("{captured: {bytes: true, except: [/a]}}"),
		bad + "/steps/0/session/requests/0/expect/captured/except: an except with no JSON"},
	{"a capture check of the status", scWait("{operatorStatus: true, polls: 1, expect: {captured: {json: HUNTER2}}}"),
		bad + "/steps/0/wait/expect/captured: a check that this answer has nothing for"},
	{"a capture check of a client with no path", scClient("{auth: basic, args: [root], expect: {captured: {json: true}}}"),
		bad + "/steps/0/client/expect/captured/json: the path of the request, which a client's run has none of"},
	{"a capture check of a path outside the service", scExpect("{captured: {json: HUNTER2}}"),
		bad + "/steps/0/session/requests/0/expect/captured/json: a path outside /redfish"},
	{"a capture check except that is no pointer", scExpect("{captured: {json: true, except: [HUNTER2]}}"),
		bad + "/steps/0/session/requests/0/expect/captured/except/0: a pointer that is no JSON Pointer"},
	{"a capture check of a number", scExpect("{captured: {json: 1}}"), "has a value of the wrong type"},
	{"a save of a name that is none", scReq("{method: GET, path: /redfish/v1, save: [{name: HUNTER2 x, at: /a}]}"),
		bad + "/steps/0/session/requests/0/save/0/name: a saved name that is not a name"},
	{"a save of a name twice",
		scReqs("        - {method: GET, path: /redfish/v1, save: [{name: a, at: /a}, {name: HUNTER2, at: /b}]}\n" +
			"        - {method: GET, path: /redfish/v1, save: [{name: HUNTER2, at: /c}]}\n"),
		bad + "/steps/0/session/requests/1/save/0/name: a saved name that is taken"},
	{"a save of no form", scReq("{method: GET, path: /redfish/v1, save: [{name: HUNTER2}]}"),
		bad + "/steps/0/session/requests/0/save/0: a save of nothing"},
	{"a save of two forms", scReq("{method: GET, path: /redfish/v1, save: [{name: HUNTER2, at: /a, answer: true}]}"),
		bad + "/steps/0/session/requests/0/save/0: a save of more than one thing"},
	{"a save at a pointer that is none", scReq("{method: GET, path: /redfish/v1, save: [{name: a, at: HUNTER2}]}"),
		bad + "/steps/0/session/requests/0/save/0/at: a pointer that is no JSON Pointer"},
	{"a save of a header not kept", scReq("{method: GET, path: /redfish/v1, save: [{name: a, header: HUNTER2}]}"),
		bad + "/steps/0/session/requests/0/save/0/header: a header that is none of Location, ETag and X-Auth-Token"},
	{"a save of a header of a client", scClient("{auth: basic, args: [root], save: [{name: a, header: ETag}]}"),
		bad + "/steps/0/client/save/0/header: a header of a client's run, which gives none"},
	{"an authentication this build does not know", scClient("{auth: HUNTER2, args: [root]}"),
		bad + "/steps/0/client/auth: an authentication that is none of basic, session and token"},
	{"a token with basic", scClient("{auth: basic, token: HUNTER2, args: [root]}"),
		bad + "/steps/0/client/token: a token for another authentication"},
	{"a token authentication with no token", scClient("{auth: token, args: [root]}"),
		bad + "/steps/0/client/token: no token for an authentication by token"},
	{"a token authentication with a login", scClient("{auth: token, token: HUNTER2, login: admin, args: [root]}"),
		bad + "/steps/0/client/login: a login beside a token"},
	{"a client run of no arguments", scClient("{auth: basic, args: []}"), bad + "/steps/0/client/args: no arguments"},
	{"an empty argument", scClient("{auth: basic, args: [root, \"\"]}"), bad + "/steps/0/client/args/1: an empty argument"},
	{"an argument over 256 bytes", scClient("{auth: basic, args: [" + strings.Repeat("a", 257) + "]}"),
		bad + "/steps/0/client/args/0: a text over 256 bytes"},
	{"an argument that sets the address", scClient("{auth: basic, args: [-r, HUNTER2]}"),
		bad + "/steps/0/client/args/0: an option outside the closed list"},
	{"an argument that sets the address, attached", scClient("{auth: basic, args: [-rHUNTER2]}"),
		bad + "/steps/0/client/args/0: an option outside the closed list"},
	{"an argument that sets the login", scClient("{auth: basic, args: [-u, HUNTER2]}"),
		bad + "/steps/0/client/args/0: an option outside the closed list"},
	{"an argument that sets the password", scClient("{auth: basic, args: [-p, HUNTER2]}"),
		bad + "/steps/0/client/args/0: an option outside the closed list"},
	{"an argument that sets the authentication", scClient("{auth: basic, args: [-A, HUNTER2]}"),
		bad + "/steps/0/client/args/0: an option outside the closed list"},
	{"an argument that sets the token", scClient("{auth: basic, args: [-t, HUNTER2]}"),
		bad + "/steps/0/client/args/0: an option outside the closed list"},
	{"an argument that sets the certificate check", scClient("{auth: basic, args: [-S, HUNTER2]}"),
		bad + "/steps/0/client/args/0: an option outside the closed list"},
	{"an argument that sets the timeout", scClient("{auth: basic, args: [-T, HUNTER2]}"),
		bad + "/steps/0/client/args/0: an option outside the closed list"},
	{"an argument that sets the configuration", scClient("{auth: basic, args: [-c, HUNTER2]}"),
		bad + "/steps/0/client/args/0: an option outside the closed list"},
	{"a long option", scClient("{auth: basic, args: [--rhost=HUNTER2]}"),
		bad + "/steps/0/client/args/0: an option outside the closed list"},
	{"a token that sets an option", scClient("{auth: token, token: -rHUNTER2, args: [root]}"),
		bad + "/steps/0/client/token: a token that leads with a dash"},
	{"a login of a client over its limit", scClient("{auth: basic, login: {user: " + strings.Repeat("u", 257) +
		", password: b}, args: [root]}"), bad + "/steps/0/client/login/user: a text over 256 bytes"},
	{"a clustered option that sets the address", scClient("{auth: basic, args: [-vrHUNTER2]}"),
		bad + "/steps/0/client/args/0: an option outside the closed list"},
	{"a clustered option that sets the configuration", scClient("{auth: basic, args: [-vc/HUNTER2]}"),
		bad + "/steps/0/client/args/0: an option outside the closed list"},
	{"an option that takes a value, attached", scClient("{auth: basic, args: [-IHUNTER2]}"),
		bad + "/steps/0/client/args/0: an option outside the closed list"},
	{"an option outside the closed list", scClient("{auth: basic, args: [-W, HUNTER2]}"),
		bad + "/steps/0/client/args/0: an option outside the closed list"},
	{"a control byte in an argument", scClient("{auth: basic, args: [\"HUNTER2\\x01\"]}"),
		bad + "/steps/0/client/args/0: an argument holding a control byte"},
	{"a delete byte in a tool's argument", scTool("t", "{auth: basic, args: [\"HUNTER2\\x7f\"]}"),
		bad + "/steps/0/client/args/0: an argument holding a control byte"},
	{"a saved session token in a client's arguments", scTokened(scClient("{auth: basic, args: [\"{$tok}\"]}")),
		bad + "/steps/1/client/args/0: a saved session token, which goes in token"},
	{"a saved session token inside a tool's argument", scTokened(scTool("t", "{auth: basic, args: [\"--t={$tok}\"]}")),
		bad + "/steps/1/client/args/0: a saved session token, which goes in token"},
	{"an option of one dash", scClient("{auth: basic, args: [-]}"),
		bad + "/steps/0/client/args/0: an option outside the closed list"},
	{"a positional that is a URL", scClient("{auth: basic, args: [raw, GET, \"http://HUNTER2/x\"]}"),
		bad + "/steps/0/client/args/2: an argument holding a URL"},
	{"a positional that is a URL of another scheme", scClient("{auth: basic, args: [raw, GET, \"ftp://HUNTER2\"]}"),
		bad + "/steps/0/client/args/2: an argument holding a URL"},
	{"a path with an encoded slash", scReq("{method: GET, path: /redfish/v1/a%2Fb}"),
		bad + "/steps/0/session/requests/0/path: a path with an escaped slash, backslash or dot"},
	{"a path with an encoded backslash", scReq("{method: GET, path: /redfish/v1/a%5cb}"),
		bad + "/steps/0/session/requests/0/path: a path with an escaped slash, backslash or dot"},
	{"a path with an encoded dot", scReq("{method: GET, path: /redfish/v1/%2e%2E/x}"),
		bad + "/steps/0/session/requests/0/path: a path with a dot segment"},
	{"a path ending in a backslash", scReq("{method: GET, path: /redfish/\\}"),
		bad + "/steps/0/session/requests/0/path: a path with a space, a backslash or a byte outside printable ASCII"},
	{"a path with a backslash inside a segment", scReq("{method: GET, path: /redfish/a\\b}"),
		bad + "/steps/0/session/requests/0/path: a path with a space, a backslash or a byte outside printable ASCII"},
	{"a placeholder followed by a backslash", scHead + "roles: [m]\nsteps:\n  - session: {login: admin, requests: [" +
		"{method: GET, path: \"{m}\\\\\"}]}\n",
		bad + "/steps/0/session/requests/0/path: a path with a space, a backslash or a byte outside printable ASCII"},
	{"a path of two trailing slashes", scReq("{method: GET, path: /redfish/v1/Systems/1//}"),
		bad + "/steps/0/session/requests/0/path: a path with an empty segment"},
	{"a path of nothing but slashes after the root", scReq("{method: GET, path: /redfish//}"),
		bad + "/steps/0/session/requests/0/path: a path with an empty segment"},
	{"a path with an empty segment in the middle", scReq("{method: GET, path: /redfish//x}"),
		bad + "/steps/0/session/requests/0/path: a path with an empty segment"},
	{"a path of a dot segment and a trailing slash", scReq("{method: GET, path: /redfish/v1/./}"),
		bad + "/steps/0/session/requests/0/path: a path with a dot segment"},
	{"a path of an encoded dot segment and a trailing slash", scReq("{method: GET, path: /redfish/v1/%2e/}"),
		bad + "/steps/0/session/requests/0/path: a path with a dot segment"},
	{"a placeholder that could add a second slash", scHead + "roles: [m]\nsteps:\n  - session: {login: admin, requests: [" +
		"{method: GET, path: \"{m}//\"}]}\n", bad + "/steps/0/session/requests/0/path: a path with an empty segment"},
	{"a require that is a session", scHead + "require:\n  - session: {login: admin, requests: [" + scRead + "]}\nsteps:\n" +
		"  - bundle: {bundle: HUNTER2}\n", bad + "/require/0: a require that is not one read of a path"},
	{"a require that waits on the status", scHead +
		"require:\n  - wait: {operatorStatus: true, polls: 1, expect: {at: {/a: 1}}}\nsteps:\n" +
		"  - bundle: {bundle: HUNTER2}\n", bad + "/require/0: a require that is not one read of a path"},
	{"a require that polls twice", scHead + "require:\n  - wait: {polls: 2, every: 1s, request: " + scRead +
		", expect: {outcome: ok}}\n" +
		"steps:\n  - bundle: {bundle: HUNTER2}\n", bad + "/require/0/wait/polls: a require that is not judged once"},
	{"data that is null", scTool("t", "{auth: basic, args: [x], data: null}"),
		bad + "/steps/0/client/data: a null, which would read as left out"},
	{"data left empty", scTool("t", "{auth: basic, args: [x], data: }"),
		bad + "/steps/0/client/data: a null, which would read as left out"},
	{"data that is not JSON as JSON writes it", scClient("{auth: basic, args: [raw, POST, /redfish/v1], data: {a: 0x1F}}"),
		bad + "/steps/0/client/data: a body that is not JSON as JSON writes it"},
	{"data with a saved name used before it is saved",
		scClient("{auth: basic, args: [raw, PATCH, /redfish/v1/Plain], data: {Id: \"{$HUNTER2}\"}}"),
		bad + "/steps/0/client/data: a placeholder of a name saved by no earlier step"},
	{"data with a placeholder outside the closed set",
		scClient("{auth: basic, args: [raw, POST, /redfish/v1], data: {a: \"{HUNTER2}\"}}"),
		bad + "/steps/0/client/data: a placeholder that is no parameter and no role of the scenario"},
	{"an act that is no operation id", scOp("{act: HUNTER2, body: {}}"),
		bad + "/steps/0/operator/act: an act that is not an operation id"},
	{"an act of another case", scOp("{act: Clock-Advance, body: {}}"),
		bad + "/steps/0/operator/act: an act that is not an operation id"},
	{"an act of no body", scOp("{act: clock-advance}"), bad + "/steps/0/operator: an act of no body"},
	{"an act of a body that is a string", scOp("{act: clock-advance, body: HUNTER2}"),
		bad + "/steps/0/operator/body: an act's body that is not an object"},
	{"an act of a body that is a list", scOp("{act: clock-advance, body: [HUNTER2]}"),
		bad + "/steps/0/operator/body: an act's body that is not an object"},
	{"an act of a body that is null", scOp("{act: clock-advance, body: null}"), bad + "/steps/0/operator: an act of no body"},
	{"an act of a body that is not JSON", scOp("{act: clock-advance, body: {a: 0x1F}}"),
		bad + "/steps/0/operator/body: a body that is not JSON as JSON writes it"},
	{"an act of a placeholder outside the set", scOp("{act: machine-button, body: {computer: \"{HUNTER2}\"}}"),
		bad + "/steps/0/operator/body: a placeholder that is no parameter and no role of the scenario"},
	{"an act of a list parameter in the middle of a text", scHead + "with: {l: [a]}\nsteps:\n" +
		"  - operator: {act: machine-button, body: {computer: \"x{l}\"}}\n",
		bad + "/steps/0/operator/body: a list parameter in the middle of a text"},
	{"an act of a brace in a member name", scOp("{act: machine-button, body: {\"{HUNTER2\": a}}"),
		bad + "/steps/0/operator/body: a brace in a member name"},
	{"an act of a body over 64 KiB", scOp("{act: machine-button, body: {computer: " + strings.Repeat("a", 64<<10) + "}}"),
		bad + "/steps/0/operator/body: a body over 64 KiB as encoded"},
	{"an act of the old fields", scOp("{act: machine-button, computer: HUNTER2}"), "has an unknown field"},
	{"an act of an outcome", scOp("{act: machine-button, body: {}, expect: {outcome: refused}}"), "has an unknown field"},
	{"an act expected to answer under 100", scOp("{act: machine-button, body: {}, expect: {status: 99}}"),
		bad + "/steps/0/operator/expect/status: a status outside 100 to 599"},
	{"an act expected to answer over 599", scOp("{act: machine-button, body: {}, expect: {status: 600}}"),
		bad + "/steps/0/operator/expect/status: a status outside 100 to 599"},
	{"the old wait on the status", scWait("{polls: 1, status: true, expect: {at: {/a: 1}}}"), "has an unknown field"},
	{"a wait of a request and a status",
		scWait("{polls: 1, operatorStatus: true, request: " + scRead + ", expect: {outcome: ok}}"),
		bad + "/steps/0/wait: a wait for more than one thing"},
	{"a wait of neither", scWait("{polls: 1, expect: {at: {/a: HUNTER2}}}"), bad + "/steps/0/wait: a wait for nothing"},
	{"a wait with no expect", scWait("{polls: 1, request: " + scRead + "}"), bad + "/steps/0/wait: a wait of no expect"},
	{"a wait of no polls", scWait("{request: " + scRead + ", expect: {outcome: ok}}"),
		bad + "/steps/0/wait/polls: a number of polls outside 1 to 1024"},
	{"a wait of 1025 polls", scWait("{polls: 1025, every: 1s, request: " + scRead + ", expect: {outcome: ok}}"),
		bad + "/steps/0/wait/polls: a number of polls outside 1 to 1024"},
	{"a wait of two polls and no interval", scWait("{polls: 2, request: " + scRead + ", expect: {outcome: ok}}"),
		bad + "/steps/0/wait: more than one poll and no interval between them"},
	{"a wait of an interval over 24 hours", scWait("{polls: 1, every: 24h0m0.000000001s, request: " + scRead +
		", expect: {outcome: ok}}"), bad + "/steps/0/wait/every: an interval outside 0s to 24h"},
	{"a wait of a negative interval", scWait("{polls: 1, every: -1s, request: " + scRead + ", expect: {outcome: ok}}"),
		bad + "/steps/0/wait/every: an interval outside 0s to 24h"},
	{"a wait over 24 hours in all", scWait("{polls: 3, every: 8h0m0.000000001s, request: " + scRead +
		", expect: {outcome: ok}}"), bad + "/steps/0/wait: polls that take over 24h in all, those of each retry among them"},
	{"a wait on a write", scWait("{polls: 1, request: {method: POST, path: /redfish/v1}, expect: {outcome: ok}}"),
		bad + "/steps/0/wait/request/method: a wait on a request that is not a GET"},
	{"a wait on a request with an expect of its own", scWait("{polls: 1, request: {method: GET, path: /redfish/v1, expect: " +
		"{outcome: ok}}, expect: {outcome: ok}}"),
		bad + "/steps/0/wait/request: a wait's request with more than a method and a path"},
	{"a wait on a request that saves",
		scWait("{polls: 1, request: {method: GET, path: /redfish/v1, save: [{name: a, at: /a}]}, " +
			"expect: {outcome: ok}}"), bad + "/steps/0/wait/request: a wait's request with more than a method and a path"},
	{"a wait that retries 17 times", scSteps("  - bundle: {bundle: b}\n  - wait: {polls: 1, retry: 17, request: " + scRead +
		", expect: {outcome: ok}}\n"), bad + "/steps/1/wait/retry: a number of retries outside 0 to 16"},
	{"a wait that retries a negative number of times", scSteps("  - bundle: {bundle: b}\n  - wait: {polls: 1, retry: -1, " +
		"request: " + scRead + ", expect: {outcome: ok}}\n"), bad + "/steps/1/wait/retry: " + yamlfile.ErrNumber.Error()},
	{"a wait expecting a status in octal", scWait("{request: " + scRead + ", polls: 1, expect: {status: 0310}}"),
		bad + "/steps/0/wait/expect/status: " + yamlfile.ErrNumber.Error()},
	{"an operator act expecting a status in octal", scSteps("  - operator: {act: clock-advance, body: {by: 1h}, " +
		"expect: {status: 0620}}\n"), bad + "/steps/0/operator/expect/status: " + yamlfile.ErrNumber.Error()},
	{"a wait that polls in octal", scSteps("  - bundle: {bundle: b}\n  - wait: {polls: 010, request: " + scRead +
		", expect: {outcome: ok}}\n"), bad + "/steps/1/wait/polls: " + yamlfile.ErrNumber.Error()},
	{"a wait that retries over 24 hours in all", scSteps("  - bundle: {bundle: b}\n  - wait: {polls: 2, every: 6h, retry: 2, " +
		"request: " + scRead + ", expect: {outcome: ok}}\n"),
		bad + "/steps/1/wait: polls that take over 24h in all, those of each retry among them"},
	{"a wait that retries as the first step", scWait("{polls: 1, retry: 1, request: " + scRead + ", expect: {outcome: ok}}"),
		bad + "/steps/0/wait/retry: a retry with no step before it"},
	{"a wait that retries a wait", scSteps("  - wait: {polls: 1, request: " + scRead + ", expect: {outcome: ok}}\n" +
		"  - wait: {polls: 1, retry: 1, request: " + scRead + ", expect: {outcome: ok}}\n"),
		bad + "/steps/1/wait/retry: a retry of a wait"},
	{"a wait that retries a clock advance", scSteps("  - operator: {act: clock-advance, body: {by: 1s}}\n" +
		"  - wait: {polls: 1, retry: 1, request: " + scRead + ", expect: {outcome: ok}}\n"),
		bad + "/steps/1/wait/retry: a retry of a clock advance"},
	{"a require that retries", scHead + "require:\n  - wait: {polls: 1, retry: 1, request: " + scRead +
		", expect: {outcome: ok}}\nsteps:\n  - bundle: {bundle: HUNTER2}\n",
		bad + "/require/0/wait/retry: a require that is not judged once"},
	{"a wait on a request that matches", scWait("{polls: 1, request: {method: GET, path: /redfish/v1, match: true}, " +
		"expect: {outcome: ok}}"), bad + "/steps/0/wait/request: a wait's request with more than a method and a path"},
	{"a bundle that is no id", scSteps("  - bundle: {bundle: HUNTER2 x}\n"),
		bad + "/steps/0/bundle/bundle: a bundle that is no id"},
	{"a bundle of no name", scSteps("  - bundle: {bundle: \"\"}\n"), bad + "/steps/0/bundle/bundle: a bundle that is no id"},
	{"a bundle of a placeholder outside the set", scSteps("  - bundle: {bundle: \"{HUNTER2}\"}\n"),
		bad + "/steps/0/bundle/bundle: a placeholder that is no parameter and no role of the scenario"},
	{"a bundle step with switches", scSteps("  - bundle: {bundle: b, on: [s1]}\n"), "has an unknown field"},
	{"more parameters than allowed", scHead + "with: {" + strings.Join(each(65, "p%d: HUNTER2"), ", ") +
		"}\nsteps:\n  - bundle: {bundle: b}\n", bad + "/with: more than 64 parameters"},
	{"a parameter over its limits", scHead + "with: {p: " + strings.Repeat("HUNTER2", 150) +
		"}\nsteps:\n  - bundle: {bundle: b}\n", bad + "/with/p: a text over 1 KiB"},
	{"more machines than allowed", scHead + "machines: {" + strings.Join(each(257, "m%d: {}"), ", ") +
		"}\nsteps:\n  - bundle: {bundle: b}\n", bad + "/machines: more than 256 machines"},
	{"a body over 64 KiB as encoded", scReq("{method: POST, path: /redfish/v1, body: {a: " + strings.Repeat("HUNTER2", 10000) +
		"}}"), bad + "/steps/0/session/requests/0/body: a body over 64 KiB as encoded"},
	{"steps beyond the most", scSteps(strings.Repeat("  - bundle: {bundle: b}\n", 1025)),
		bad + "/steps: more than 1024 steps, those of require among them"},
	{"requests beyond the most", scReqs(strings.Repeat("        - "+scRead+"\n", 257)),
		bad + "/steps/0/session/requests: more than 256 requests"},
	{"roles beyond the most", scHead + "roles: [" + strings.Join(each(33, "r%d"), ", ") + "]\nsteps: []\n",
		bad + "/roles: more than 32 roles"},
	{"a list parameter beyond the most", scHead + "with: {p: [" + strings.Join(each(65, "s%d"), ", ") + "]}\nsteps: []\n",
		bad + "/with/p: a list of more than 64 texts"},
	{"a text of 17 placeholders", scReq("{method: GET, path: \"" + strings.Repeat("{root}", 17) + "\"}"),
		bad + "/steps/0/session/requests/0/path: more than 16 placeholders in one text"},
	{"a pointer beyond its length", scExpect("{at: {? \"/" + strings.Repeat("a", 1<<10) + "\" : 1}}"),
		bad + "/steps/0/session/requests/0/expect/at/~1" + strings.Repeat("a", 1024) + ": a pointer over 1 KiB"},
	{"a pointer beyond its segments", scExpect("{at: {" + strings.Repeat("/a", 33) + ": 1}}"),
		bad + "/steps/0/session/requests/0/expect/at/" + strings.Repeat("~1a", 33) + ": a pointer of more than 32 segments"},
	{"a oneOf beyond the most", scExpect("{at: {/a: {oneOf: [" + strings.Join(each(65, "x%d"), ", ") + "]}}}"),
		bad + "/steps/0/session/requests/0/expect/at/~1a/oneOf: more than 64 values"},
	{"pointers of an except beyond the most",
		scExpect("{captured: {json: true, except: [" + strings.Join(each(65, "/a%d"), ", ") + "]}}"),
		bad + "/steps/0/session/requests/0/expect/captured/except: more than 64 pointers"},
	{"saved names beyond the most", scReq("{method: GET, path: /redfish/v1, save: [" +
		strings.Join(each(65, "{name: n%d, at: /a}"), ", ") + "]}"),
		bad + "/steps/0/session/requests/0/save/64: more than 64 saved names"},
	{"arguments beyond the most", scClient("{auth: basic, args: [" + strings.Join(each(33, "a%d"), ", ") + "]}"),
		bad + "/steps/0/client/args: more than 32 arguments"},
	{"a fault past the first of each list", scReqs("        - " + scRead + "\n        - {method: GET, path: /redfish/v1, " +
		"expect: {excludes: [a, \"\"]}}\n"), bad + "/steps/0/session/requests/1/expect/excludes/1: a text of no bytes"},
	{"a second step of a faulty value in a list", scSteps("  - bundle: {bundle: b}\n  - {request: {login: admin, method: GET, " +
		"path: /redfish/v1, expect: {at: {/a: {oneOf: [x, 0x10]}}}}}\n"),
		bad + "/steps/1/request/expect/at/~1a/oneOf/1: a value that is not JSON as JSON writes it"},
	{"a document of another kind", strings.Replace(scReq(scRead), "Scenario", "Machine", 1), "is of another kind"},
	{"a field tyto does not know", scReq(scRead) + "HUNTER2: 1\n", "has an unknown field"},
	{"an anchor", scReq(scRead) + "with: &HUNTER2 {}\n", "has an anchor"},
	{"an alias", scHead + "with: {a: &x HUNTER2}\nsteps: *x\n", "has an alias"},
	{"a merge key", scReq("{<<: {method: GET}, path: /redfish/v1}"), "has a merge key"},
	{"a tag", scReq("{method: !HUNTER2 GET, path: /redfish/v1}"), "has a tag outside the core schema"},
	{"two documents", scReq(scRead) + "---\n" + scReq(scRead), "holds more than one document"},
	{"a key twice", scReq(scRead) + "steps: []\n", "has a key twice"},
	{"a key twice in a step", scReq("{method: GET, method: HUNTER2, path: /redfish/v1}"), "has a key twice"},
	{"no YAML", "{HUNTER2", "is not YAML"},
	{"no document", "", "holds no document"},
	{"version v1alpha1", strings.Replace(scReq(scRead), "roost/v1", "roost/v1alpha1", 1), "has an unknown version"},
	{"a wrong version", strings.Replace(scReq(scRead), "roost/v1", "HUNTER2", 1), "has an unknown version"},
}

func TestScenarioRefusals(t *testing.T) {
	hit := map[string]bool{}
	for _, c := range slices.Concat(scRefusals, scScheduleRefusals) {
		t.Run(c.name, func(t *testing.T) {
			s, err := scenariofile.Read([]byte(c.body))
			if err == nil || !testkit.Says(err.Error(), c.why) {
				t.Errorf("Read = %v, %v; want %q", s != nil, err, c.why)
			}
			if err != nil && strings.Contains(testkit.Unplaced(err.Error()), "HUNTER2") {
				t.Errorf("the error quotes what it read: %v", err)
			}
			hit[testkit.Unplaced(c.why)] = true
		})
	}
	// Every cause the checks give is one a row above meets.
	for _, cause := range testkit.Causes(t, "valid.go", "checks.go", "ipmi.go") {
		if !hit[bad+cause] {
			t.Errorf("no row refuses a scenario with %q", cause)
		}
	}
}

// what a scenario that reads is: each form of what the refusals above are the near misses of.
var scAccepted = []scRow{
	{"a need of a feature and of a capability", scHead + "needs: [relay, reset]\nsteps:\n  - bundle: {bundle: b}\n", ""},
	{"a role", scHead + "roles: [manager]\nsteps:\n  - session: {login: admin, requests: [{method: GET, path: \"{manager}\"}]}\n",
		""},
	{"a client of another name", scNamed("other-1.x", "{auth: basic, args: [root]}"), ""},
	{"a dash argument that is not the harness's", scClient("{auth: basic, args: [Systems, -I, \"1\", -l, x]}"), ""},
	{"a tool, with and without a name step beside it", scSteps("  - client: {tool: t, auth: basic, args: [x]}\n" +
		"  - client: {name: redfishtool, auth: basic, args: [x]}\n"), ""},
	{"a saved session token as a tool's token, and a saved ETag in its arguments",
		scReq("{method: GET, path: /redfish/v1, save: [{name: tok, header: X-Auth-Token}, {name: tag, header: ETag}]}") +
			strings.TrimPrefix(scTool("t", "{auth: token, token: \"{$tok}\", args: [\"{$tag}\"]}"), scHead+"steps:\n"), ""},
	{"a tool of a dash argument outside the closed list", scTool("t", "{auth: basic, args: [--verbose, -x, -vrHUNTER2]}"), ""},
	{"data that holds a null", scTool("t", "{auth: basic, args: [x], data: {a: ~}}"), ""},
	{"a tool of a data body", scTool("t", "{auth: basic, args: [x], data: {a: 1}}"), ""},
	{"a contains check of a client and of a tool", scClient("{auth: basic, args: [root], expect: {contains: [a, b]}}") +
		strings.TrimPrefix(scTool("t", "{auth: basic, args: [x], expect: {contains: [\"{root}\"], exit: 0}}"), scHead+"steps:\n"),
		""},
	{"a golden check of a client and of a tool, of a name of 128 bytes",
		scClient("{auth: basic, args: [root], expect: {golden: g.1}}") + strings.TrimPrefix(
			scTool("t", "{auth: basic, args: [x], expect: {golden: "+strings.Repeat("g", 128)+"}}"), scHead+"steps:\n"), ""},
	{"64 contains texts of 256 bytes", scTool("t", "{auth: basic, args: [x], expect: {contains: ["+
		strings.Join(each(64, strings.Repeat("c", 256)), ", ")+"]}}"), ""},
	{"a body for the client",
		scClient("{auth: basic, args: [raw, PATCH, /redfish/v1/Systems/1], data: {Boot: {Target: Pxe}}}"), ""},
	{"each option of the closed list",
		scClient("{auth: basic, args: [-I, \"1\", -l, x, -L, -M, -m, -i, -P, -F, -1, -a, -E]}"), ""},
	{"an argument that holds the harness's flag letters inside", scClient("{auth: basic, args: [a-r, b-u]}"), ""},
	{"an act of each kind", scSteps("  - operator: {act: machine-button, body: {computer: c}}\n" +
		"  - operator: {act: clock-advance, body: {by: 31s}}\n" +
		"  - operator: {act: machine-firmware, body: {component: c, firmware: f, slot: s, version: \"{root}\"}}\n" +
		"  - operator: {act: no-such-act, body: {}, expect: {status: 409}}\n"), ""},
	{"a placeholder at the start of a path", scHead + "roles: [m]\nsteps:\n  - session: {login: admin, requests: [" +
		"{method: GET, path: \"{m}/x\"}, {method: GET, path: \"{root}/y\"}]}\n", ""},
	{"a path with a percent that is no dot", scReq("{method: GET, path: /redfish/v1/a%20b}"), ""},
	{"a path of one trailing slash", scReq("{method: GET, path: /redfish/v1/Systems/1/}"), ""},
	{"a placeholder and one trailing slash", scHead + "roles: [m]\nsteps:\n  - session: {login: admin, requests: [" +
		"{method: GET, path: \"{m}/\"}]}\n", ""},
	{"a path with a query", scReq("{method: GET, path: \"/redfish/v1/Systems/1?$select=Id,Name&$top=2&only\"}"), ""},
	{"a query after a trailing slash", scReq("{method: GET, path: \"/redfish/v1/Systems/1/?x=1\"}"), ""},
	{"a query with placeholders", scHead + "roles: [m]\nwith: {n: 2}\nsteps:\n  - session: {login: admin, requests: [" +
		"{method: GET, path: \"{m}?$top={n}&$select={root}\"}]}\n", ""},
	{"a query in a wait and in a capture path", scHead + "steps:\n  - wait: " +
		"{request: {method: GET, path: \"/redfish/v1?a=1\"}, polls: 1, expect: {captured: {json: \"/redfish/v1?a=1\"}}}\n", ""},
	{"a header check, of a value, of a placeholder and of an absence", scHead + "steps:\n  - session:\n      login: admin\n" +
		"      requests:\n        - {method: GET, path: /redfish/v1, save: [{name: tag, header: ETag}]}\n" +
		"        - {method: GET, path: /redfish/v1, expect: {headers: {ETag: \"{$tag}\", Retry-After: \"5\", Location: null, " +
		"x-note: \"\", X-Multi: \"a, b\"}}}\n", ""},
	{"a head capture check alone, and beside bytes and JSON", scHead + "steps:\n  - session:\n      login: admin\n" +
		"      requests:\n        - {method: GET, path: /redfish/v1, expect: {captured: {head: true}}}\n" +
		"        - {method: GET, path: /redfish/v1, expect: {captured: {json: true, head: true}}}\n" +
		"        - {method: GET, path: /redfish/v1, expect: {captured: {bytes: \"/redfish/v1?a=1\", head: true}}}\n", ""},
	{"a read with a match", scReq("{method: GET, path: /redfish/v1, match: true}"), ""},
	{"a source as the whole test", scExpect("{at: {/a: {source: \"post codes\"}}}"), ""},
	{"a oneOf of a source", scExpect("{at: {/a: {oneOf: {source: \"post codes\"}}}}"), ""},
	{"an equal of an object that mentions a test word", scExpect("{at: {/a: {equal: {note: not, oneOf: 1}}}}"), ""},
	{"an equal of a list, of a source and of a null", scExpect("{at: {/a: {equal: [1, {b: 2}]}, /b: {equal: {source: row}}, " +
		"/c: {equal: null}, /d: null}}"), ""},
	{"a bundle of a placeholder", scHead + "with: {b: b1}\nsteps:\n  - bundle: {bundle: \"{b}\"}\n", ""},
}

func TestScenarioAccepts(t *testing.T) {
	for _, c := range scAccepted {
		t.Run(c.name, func(t *testing.T) {
			if _, err := scenariofile.Read([]byte(c.body)); err != nil {
				t.Errorf("Read = %v", err)
			}
		})
	}
}

func scAt(t *testing.T, at, past, said string) {
	t.Helper()
	if _, err := scenariofile.Read([]byte(at)); err != nil {
		t.Errorf("at the bound: %v", err)
	}
	if _, err := scenariofile.Read([]byte(past)); !testkit.Says(fmt.Sprint(err), said) {
		t.Errorf("one past: %v, want %q", err, said)
	}
}

// each is n of item, each with its number where it has a %d.
func each(n int, item string) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = item
		if strings.Contains(item, "%d") {
			out[i] = fmt.Sprintf(item, i)
		}
	}
	return out
}

func TestScenarioBounds(t *testing.T) {
	const tooMany = "/steps: more than 1024 steps, those of require among them"
	read := scReq(scRead)
	t.Run("a file of 384 KiB reads; one a byte longer is refused", func(t *testing.T) {
		scAt(t, testkit.Pad(read, 384<<10), testkit.Pad(read, 384<<10+1), "is over the byte limit")
	})
	t.Run("64 Ki nodes read; one more is refused", func(t *testing.T) {
		// Room for the nodes written one to a line, where their structure counts as many as they are.
		defer scenariofile.SetFile(2 << 20)()
		scAt(t, testkit.ScenarioOfNodes(t, 64<<10), testkit.ScenarioOfNodes(t, 64<<10+1), "takes the nodes over their limit")
	})
	t.Run("a mapping of 4096 entries reads; one of 4097 is refused", func(t *testing.T) {
		wide := func(n int) string {
			return scReq("{method: POST, path: /redfish/v1, body: {" + strings.Join(each(n, "k%d: 1"), ", ") + "}}")
		}
		scAt(t, wide(4096), wide(4097), "has a mapping or sequence too wide")
	})
	t.Run("a oneOf of 64 values reads; one of 65 is refused", func(t *testing.T) {
		oneOf := func(n int) string {
			return scExpect("{at: {/a: {oneOf: [" + strings.Join(each(n, "x%d"), ", ") + "]}}}")
		}
		scAt(t, oneOf(64), oneOf(65), bad+"/steps/0/session/requests/0/expect/at/~1a/oneOf: more than 64 values")
	})
	t.Run("a body 32 deep reads; one 33 deep is refused", func(t *testing.T) {
		nested := func(depth int) string {
			// The document, its mapping, the steps, the step, the session, the requests and the request are levels 0 to 6.
			body := "{}"
			for range depth - 7 {
				body = "{a: " + body + "}"
			}
			return scReq("{method: POST, path: /redfish/v1, body: " + body + "}")
		}
		scAt(t, nested(32), nested(33), "is nested too deep")
	})
	t.Run("1024 steps read; 1025 are refused", func(t *testing.T) {
		steps := func(n int) string { return scSteps(strings.Join(each(n, "  - bundle: {bundle: b}\n"), "")) }
		scAt(t, steps(1024), steps(1025), bad+tooMany)
	})
	t.Run("steps and checks before them, 1024 in all, read; 1025 are refused", func(t *testing.T) {
		both := func(n int) string {
			return scHead + "require:\n" + strings.Join(each(24,
				"  - wait: {polls: 1, request: "+scRead+", expect: {outcome: ok}}\n"), "") +
				"steps:\n" + strings.Join(each(n, "  - bundle: {bundle: b}\n"), "")
		}
		scAt(t, both(1000), both(1001), bad+tooMany)
	})
	t.Run("256 requests of a session read; 257 are refused", func(t *testing.T) {
		reqs := func(n int) string { return scReqs(strings.Join(each(n, "        - "+scRead+"\n"), "")) }
		scAt(t, reqs(256), reqs(257), bad+"/steps/0/session/requests: more than 256 requests")
	})
	t.Run("64 checks of an expect read; 65 are refused", func(t *testing.T) {
		checks := func(n int) string { return scExpect("{at: {" + strings.Join(each(n, "/a%d: 1"), ", ") + "}}") }
		scAt(t, checks(64), checks(65), bad+"/steps/0/session/requests/0/expect: an expect of more than 64 checks")
	})
	t.Run("an outcome, an exit's checks and the rest count together, 64 in all", func(t *testing.T) {
		checks := func(n int) string {
			return scExpect("{outcome: ok, captured: {json: true}, excludes: [x], at: {" + strings.Join(each(n, "/a%d: 1"),
				", ") + "}}")
		}
		scAt(t, checks(61), checks(62), bad+"/steps/0/session/requests/0/expect: an expect of more than 64 checks")
	})
	t.Run("a body of 64 KiB as encoded reads; one a byte longer is refused", func(t *testing.T) {
		// {"a":"..."} is eight bytes and the text.
		body := func(n int) string {
			return scReq("{method: POST, path: /redfish/v1, body: {a: " + strings.Repeat("x", n) + "}}")
		}
		scAt(t, body(64<<10-8), body(64<<10-7), bad+"/steps/0/session/requests/0/body: a body over 64 KiB as encoded")
	})
	t.Run("a path of 2 KiB reads; one a byte longer is refused", func(t *testing.T) {
		path := func(n int) string {
			return scReq("{method: GET, path: /redfish/" + strings.Repeat("x", n-len("/redfish/")) + "}")
		}
		scAt(t, path(2<<10), path(2<<10+1), bad+"/steps/0/session/requests/0/path: a path over 2 KiB")
	})
	t.Run("a pointer of 1 KiB reads; one a byte longer is refused", func(t *testing.T) {
		pointer := func(n int) string { return scExpect("{at: {? \"/" + strings.Repeat("a", n-1) + "\" : 1}}") }
		scAt(t, pointer(1<<10), pointer(1<<10+1),
			bad+"/steps/0/session/requests/0/expect/at/~1"+strings.Repeat("a", 1024)+": a pointer over 1 KiB")
	})
	t.Run("a pointer of 32 segments reads; one of 33 is refused", func(t *testing.T) {
		pointer := func(n int) string { return scExpect("{at: {" + strings.Repeat("/a", n) + ": 1}}") }
		scAt(t, pointer(32), pointer(33),
			bad+"/steps/0/session/requests/0/expect/at/"+strings.Repeat("~1a", 33)+": a pointer of more than 32 segments")
	})
	t.Run("16 placeholders in a text read; 17 are refused", func(t *testing.T) {
		path := func(n int) string {
			return scReq("{method: GET, path: \"{root}" + strings.Repeat("/{root}", n-1) + "\"}")
		}
		scAt(t, path(16), path(17), bad+"/steps/0/session/requests/0/path: more than 16 placeholders in one text")
	})
	t.Run("64 parameters read; 65 are refused", func(t *testing.T) {
		with := func(n int) string {
			return scHead + "with: {" + strings.Join(each(n, "p%d: 1"), ", ") + "}\nsteps:\n  - bundle: {bundle: b}\n"
		}
		scAt(t, with(64), with(65), bad+"/with: more than 64 parameters")
	})
	t.Run("a parameter of 1 KiB reads; one a byte longer is refused", func(t *testing.T) {
		with := func(n int) string {
			return scHead + "with: {p: " + strings.Repeat("x", n) + "}\nsteps:\n  - bundle: {bundle: b}\n"
		}
		scAt(t, with(1<<10), with(1<<10+1), bad+"/with/p: a text over 1 KiB")
	})
	t.Run("a list parameter of 64 strings reads; 65 are refused", func(t *testing.T) {
		with := func(n int) string {
			return scHead + "with: {p: [" + strings.Join(each(n, "s%d"), ", ") + "]}\nsteps:\n  - bundle: {bundle: b}\n"
		}
		scAt(t, with(64), with(65), bad+"/with/p: a list of more than 64 texts")
	})
	t.Run("a machine's parameter of 1 KiB reads; one a byte longer is refused", func(t *testing.T) {
		with := func(n int) string {
			return scHead + "with: {p: a}\nmachines: {m: {with: {p: " + strings.Repeat("x", n) +
				"}}}\nsteps:\n  - bundle: {bundle: b}\n"
		}
		scAt(t, with(1<<10), with(1<<10+1), bad+"/machines/m/with/p: a text over 1 KiB")
	})
	t.Run("32 roles read; 33 are refused", func(t *testing.T) {
		roles := func(n int) string {
			return scHead + "roles: [" + strings.Join(each(n, "r%d"), ", ") + "]\nsteps:\n  - bundle: {bundle: b}\n"
		}
		scAt(t, roles(32), roles(33), bad+"/roles: more than 32 roles")
	})
	t.Run("256 machines of their own read; 257 are refused", func(t *testing.T) {
		ms := func(n int) string {
			return scHead + "machines: {" + strings.Join(each(n, "m%d: {}"), ", ") + "}\nsteps:\n  - bundle: {bundle: b}\n"
		}
		scAt(t, ms(256), ms(257), bad+"/machines: more than 256 machines")
	})
	t.Run("64 saved names read; 65 are refused", func(t *testing.T) {
		saves := func(n int) string {
			return scReqs(strings.Join(each(n, "        - {method: GET, path: /redfish/v1, save: [{name: n%d, at: /a}]}\n"), ""))
		}
		scAt(t, saves(64), saves(65), bad+"/steps/0/session/requests/64/save/0: more than 64 saved names")
	})
	t.Run("a step name of 64 bytes reads; one of 65 is refused", func(t *testing.T) {
		step := func(n int) string {
			return scSteps("  - {name: " + strings.Repeat("n", n) + ", bundle: {bundle: b}}\n")
		}
		scAt(t, step(64), step(65), bad+"/steps/0/name: a step name that is not a name")
	})
	t.Run("a status of 100 and of 599 read; 99 and 600 are refused", func(t *testing.T) {
		scAt(t, scExpect("{status: 100}"), scExpect("{status: 99}"),
			bad+"/steps/0/session/requests/0/expect/status: a status outside 100 to 599")
		scAt(t, scExpect("{status: 599}"), scExpect("{status: 600}"),
			bad+"/steps/0/session/requests/0/expect/status: a status outside 100 to 599")
	})
	t.Run("a wait of 1024 polls reads; one of 1025 is refused", func(t *testing.T) {
		polls := func(n int) string {
			return scWait(fmt.Sprintf("{polls: %d, every: 1s, request: %s, expect: {outcome: ok}}", n, scRead))
		}
		scAt(t, polls(1024), polls(1025), bad+"/steps/0/wait/polls: a number of polls outside 1 to 1024")
	})
	t.Run("a wait of one poll reads; one of none is refused", func(t *testing.T) {
		scAt(t, scWait("{polls: 1, request: "+scRead+", expect: {outcome: ok}}"),
			scWait("{polls: 0, request: "+scRead+", expect: {outcome: ok}}"),
			bad+"/steps/0/wait/polls: a number of polls outside 1 to 1024")
	})
	t.Run("a wait of an interval of 24 hours reads; one a nanosecond longer is refused", func(t *testing.T) {
		every := func(d string) string {
			return scWait("{polls: 1, every: " + d + ", request: " + scRead + ", expect: {outcome: ok}}")
		}
		scAt(t, every("24h"), every("24h0m0.000000001s"), bad+"/steps/0/wait/every: an interval outside 0s to 24h")
	})
	t.Run("a wait of 24 hours in all reads; a nanosecond more is refused", func(t *testing.T) {
		in := func(d string) string {
			return scWait("{polls: 3, every: " + d + ", request: " + scRead + ", expect: {outcome: ok}}")
		}
		scAt(t, in("8h"), in("8h0m0.000000001s"),
			bad+"/steps/0/wait: polls that take over 24h in all, those of each retry among them")
	})
	t.Run("32 arguments read; 33 are refused", func(t *testing.T) {
		args := func(n int) string {
			return scClient("{auth: basic, args: [" + strings.Join(each(n, "a%d"), ", ") + "]}")
		}
		scAt(t, args(32), args(33), bad+"/steps/0/client/args: more than 32 arguments")
	})
	t.Run("an argument of 256 bytes reads; one of 257 is refused", func(t *testing.T) {
		arg := func(n int) string { return scClient("{auth: basic, args: [" + strings.Repeat("a", n) + "]}") }
		scAt(t, arg(256), arg(257), bad+"/steps/0/client/args/0: a text over 256 bytes")
	})
	t.Run("an excluded text of 256 bytes reads; one of 257 is refused", func(t *testing.T) {
		x := func(n int) string { return scExpect("{excludes: [" + strings.Repeat("x", n) + "]}") }
		scAt(t, x(256), x(257), bad+"/steps/0/session/requests/0/expect/excludes/0: a text over 256 bytes")
	})
	t.Run("a login of 256 bytes reads; one of 257 is refused", func(t *testing.T) {
		login := func(n int) string {
			return scSteps("  - session: {login: {user: " + strings.Repeat("u", n) + ", password: b}, requests: [" + scRead +
				"]}\n")
		}
		scAt(t, login(256), login(257), bad+"/steps/0/session/login/user: a text over 256 bytes")
	})
	t.Run("a source row of 256 bytes reads; one of 257 is refused", func(t *testing.T) {
		row := func(n int) string { return scExpect("{at: {/a: {source: " + strings.Repeat("r", n) + "}}}") }
		scAt(t, row(256), row(257), bad+"/steps/0/session/requests/0/expect/at/~1a: a source that is not the name of a row")
	})
}

func TestScenarioReadsGolden(t *testing.T) {
	s, err := scenariofile.Read([]byte(scTool("t", "{auth: basic, args: [x], expect: {exit: 0, golden: g.1}}")))
	if err != nil {
		t.Fatalf("Read = %v", err)
	}
	if e := s.Steps[0].Client.Expect; e == nil || e.Golden != "g.1" || e.Exit != "0" {
		t.Errorf("the expect read as %+v, want exit 0 and the golden g.1", e)
	}
}
