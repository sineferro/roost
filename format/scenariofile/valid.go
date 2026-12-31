// SPDX-License-Identifier: BSD-3-Clause

package scenariofile

import (
	"cmp"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sineferro/libhootl/encoding/jsondoc"
	"github.com/sineferro/roost/format/machinefile"
	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/format/toolfile"
	"github.com/sineferro/roost/internal/fault"
	"github.com/sineferro/roost/platform"
)

// name is what a role, a parameter and a saved name are; stepName a step's name.
var (
	stepName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._-]{0,63}$`)
)

// braced is a whole name in braces, which a scenario puts a value for; a name saved earlier has a $ before it.
var braced = regexp.MustCompile(`\{(\$?[A-Za-z0-9][A-Za-z0-9._-]{0,63})\}`)

// The kinds of answer an expect judges.
type answer int

const (
	ofRedfish answer = iota // a Redfish answer
	ofClient                // a run of the client
	ofStatus                // the operator's status
	ofIPMI                  // the answer of a command over IPMI
)

// checker holds what a scenario has named so far, as its steps are read in order.
type checker struct {
	s     *Scenario
	roles map[string]bool
	saved map[string]bool // what an earlier step of the scope saved
	used  map[string]bool // every name saved anywhere
	// tokens are the names a session token was saved under, which a client is given only as its token, in a file.
	tokens map[string]bool
	// short are the sessions a step writes as one request, and named the expects it writes as the name of a check.
	short map[*Session]bool
	named map[*Expect]bool
}

var (
	methods  = []string{"GET", "POST", "PATCH", "PUT", "DELETE"}
	outcomes = []string{"ok", "refused", "not-found"}
	headers  = []string{"Location", "ETag", "X-Auth-Token"}
	// options are the whole options the client may be given: no other dash-led argument is read, so none can set what the
	// harness sets (the address, the login, the token, the authentication, the certificate check, the timeout and the
	// configuration) however it is clustered or attached.
	options = []string{"-I", "-l", "-L", "-M", "-m", "-i", "-P", "-F", "-1", "-a", "-E"}
)

// exitOK says whether s is an exit a client's run may be held to: nonzero, or a number from 0 to 255 written as decimal
// writes it.
func exitOK(s string) bool {
	n, err := strconv.Atoi(s)
	return s == "nonzero" || err == nil && n >= 0 && n <= maxExit && strconv.Itoa(n) == s
}

// maxExit is the greatest exit status a process has.
const maxExit = 255

func bad(at, why string) error { return &fault.Error{Kind: ErrInvalid, At: at, Why: why} }

// refuse is bad where is holds.
func refuse(is bool, at, why string) error {
	if is {
		return bad(at, why)
	}
	return nil
}

// valid checks what decoding cannot: the names it uses are declared and the closed lists hold them, its paths and
// pointers are well formed, its placeholders resolve, and every bound the reader does not already keep holds.
func (s *Scenario) valid() error {
	c := &checker{s: s, roles: map[string]bool{}, saved: map[string]bool{}, used: map[string]bool{}, tokens: map[string]bool{},
		short: map[*Session]bool{}, named: map[*Expect]bool{}}
	for _, check := range []func() error{c.header, c.expand, c.schedule, c.steps} {
		if err := check(); err != nil {
			return err
		}
	}
	return nil
}

func (c *checker) steps() error {
	s := c.s
	switch {
	case len(s.Steps) == 0 && (s.Steps != nil || len(s.Schedule) == 0):
		return bad("/steps", "no steps")
	case len(s.Require)+len(s.Steps) > maxSteps:
		return bad("/steps", "more than 1024 steps, those of require among them")
	}
	if err := fault.Each("require", s.Require, c.require); err != nil {
		return err
	}
	for i, st := range s.Steps {
		err := c.step(st)
		// A clock advance made again would move the clock past the day a wait's rounds are held to.
		if w := st.Wait; err == nil && w != nil && w.Retry > 0 {
			switch {
			case i == 0:
				err = bad("/wait/retry", "a retry with no step before it")
			case s.Steps[i-1].Wait != nil:
				err = bad("/wait/retry", "a retry of a wait")
			case s.Steps[i-1].Operator != nil && s.Steps[i-1].Operator.Act == ActClockAdvance:
				err = bad("/wait/retry", "a retry of a clock advance")
			}
		}
		if err != nil {
			return fault.Under(err, "steps", i)
		}
	}
	return nil
}

// require checks what is judged against the capture, with nothing sent: one read of a path, once.
func (c *checker) require(st Step) error {
	w := st.Wait
	if w == nil || w.Request == nil {
		return bad("", "a require that is not one read of a path")
	}
	if err := c.step(st); err != nil {
		return err
	}
	e := w.Expect
	return cmp.Or(refuse(w.Polls > 1, "/wait/polls", "a require that is not judged once"),
		refuse(w.Retry > 0, "/wait/retry", "a require that is not judged once"),
		fault.Under(c.within(e, cmp.Or(
			refuse(len(e.Headers) > 0, "/headers", "a check of a head, which nothing was sent to give"),
			refuse(e.Captured != nil && e.Captured.Head, "/captured/head", "a check of a head, which nothing was sent to give"))),
			"wait"))
}

// reservedRoles are the names a scenario's roles may not take: the response's root and a list's item.
var reservedRoles = []string{"root", "item"}

func (c *checker) header() error {
	s := c.s
	for i, n := range s.Needs {
		known := slices.Contains(machinefile.Features, n) || slices.Contains(platform.CapabilityNames(), n)
		if err := cmp.Or(refuse(!known, "", "a need this build does not know"),
			refuse(slices.Contains(s.Needs[:i], n), "", "a need named twice")); err != nil {
			return fault.Under(err, "needs", i)
		}
	}
	if len(s.Roles) > maxRoles {
		return bad("/roles", "more than 32 roles")
	}
	for i, r := range s.Roles {
		if err := cmp.Or(refuse(!naming.ValidShort(r), "", "a role that is not a name"),
			refuse(slices.Contains(reservedRoles, r), "", "a role named root or item"),
			refuse(c.roles[r], "", "a role named twice")); err != nil {
			return fault.Under(err, "roles", i)
		}
		c.roles[r] = true
	}
	if len(s.With) > maxWith {
		return bad("/with", "more than 64 parameters")
	}
	if err := fault.Values("with", s.With, func(n string, p Param) error {
		return cmp.Or(refuse(!naming.ValidShort(n), "", "a parameter that is not named by a name"),
			refuse(slices.Contains(reservedRoles, n) || c.roles[n], "", "a parameter named as a role, root or item"), p.fits())
	}); err != nil {
		return err
	}
	if len(s.Machines) > maxOverrides {
		return bad("/machines", "more than 256 machines")
	}
	return cmp.Or(s.Start.valid(), fault.Values("machines", s.Machines, func(n string, o Override) error {
		return cmp.Or(refuse(!naming.Valid(n), "", "a machine that is not named by an id"), o.Start.valid(),
			fault.Values("with", o.With, func(k string, p Param) error {
				base, ok := s.With[k]
				return cmp.Or(refuse(!ok, "", "a parameter the scenario does not declare"),
					refuse(base.IsList != p.IsList, "", "a parameter of another kind than the scenario's"), p.fits())
			}))
	}))
}

// fits refuses a parameter past the bytes and entries that one may hold.
func (p Param) fits() error {
	s, _ := p.Scalar.(string)
	long := func(s string) bool { return len(s) > maxWithText }
	return cmp.Or(refuse(len(p.List) > maxWithList, "", "a list of more than 64 texts"),
		refuse(long(s) || slices.ContainsFunc(p.List, long), "", "a text over 1 KiB"))
}

func (st *Start) valid() error {
	return refuse(st != nil && !naming.Valid(st.Bundle), "/start/bundle", "a start bundle that is not named by an id")
}

func (c *checker) step(st Step) error {
	kinds := given(st.Session != nil, st.Client != nil, st.Operator != nil, st.Wait != nil, st.Bundle != nil, st.IPMI != nil)
	switch {
	case st.Name != "" && !stepName.MatchString(st.Name):
		return bad("/name", "a step name that is not a name")
	case kinds == 0:
		return bad("", "a step of no kind")
	case kinds > 1:
		return bad("", "a step of more than one kind")
	case st.Session != nil:
		return c.session(st.Session)
	case st.Client != nil:
		return fault.Under(c.client(st.Client), "client")
	case st.Operator != nil:
		return fault.Under(c.act(st.Operator), "operator")
	case st.Wait != nil:
		return fault.Under(c.wait(st.Wait), "wait")
	case st.IPMI != nil:
		return fault.Under(c.ipmi(st.IPMI), "ipmi")
	}
	return fault.Under(c.bundle(st.Bundle), "bundle")
}

// under is where the session's step writes what a session has at key: a step of one request has it all beside its login.
func (c *checker) under(se *Session, key string) string {
	if c.short[se] {
		return "request"
	}
	return "session" + key
}

func (c *checker) session(se *Session) error {
	if err := cmp.Or(se.Login.whole(), c.login(se.Login)); err != nil {
		return fault.Under(err, c.under(se, "")+"/login")
	}
	switch n := len(se.Requests); {
	case n == 0:
		return bad("/session/requests", "no requests")
	case n > maxRequests:
		return bad("/session/requests", "more than 256 requests")
	}
	for i := range se.Requests {
		if err := c.request(&se.Requests[i]); err != nil {
			return fault.Under(err, c.under(se, "/requests/"+strconv.Itoa(i)))
		}
		c.keep(se.Requests[i].Save)
	}
	return nil
}

// whole refuses a login that has nothing of a user or of a password.
func (l Login) whole() error {
	return refuse(!l.Admin && (l.User == "" || l.Password == ""), "", "a login that is neither admin nor a user and a password")
}

func (c *checker) login(l Login) error {
	return cmp.Or(fault.Under(cmp.Or(long(l.User), c.tmpl(l.User, false, false)), "user"),
		fault.Under(cmp.Or(long(l.Password), c.tmpl(l.Password, false, false)), "password"))
}

func long(s string) error { return refuse(len(s) > maxText, "", "a text over 256 bytes") }

// keep makes what a request saved known to those after it.
func (c *checker) keep(saves []Save) {
	for _, sv := range saves {
		c.saved[sv.Name] = true
		if sv.Header == "X-Auth-Token" {
			c.tokens[sv.Name] = true
		}
	}
}

// controlled says whether s holds a control byte, which no program can be given as an argument.
func controlled(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return r < ' ' || r == 0x7f })
}

// token says whether a text names a saved session token.
func (c *checker) token(s string) bool {
	for _, m := range braced.FindAllStringSubmatch(s, -1) {
		if n, saved := strings.CutPrefix(m[1], "$"); saved && c.tokens[n] {
			return true
		}
	}
	return false
}

// request checks one request, of a session or a wait's poll.
func (c *checker) request(r *Request) error {
	item := r.Each != nil
	if !slices.Contains(methods, r.Method) {
		return bad("/method", "a method that is none of GET, POST, PATCH, PUT and DELETE")
	}
	if item {
		if err := cmp.Or(refuse(!c.saved[r.Each.In], "/each/in", "a list saved by no earlier request"),
			refuse(len(r.Save) > 0, "/save", "a save in a request that repeats")); err != nil {
			return err
		}
		if r.Each.Pick != "" {
			if err := pointer(r.Each.Pick); err != nil {
				return fault.Under(err, "each/pick")
			}
		}
	}
	bodiless := r.Method == "GET" || r.Method == "DELETE"
	return cmp.Or(refuse(r.Body.Set && bodiless, "/body", "a body on a request that takes none"),
		fault.Under(c.body(r.Body, item), "body"), fault.Under(c.path(r.Path, item), "path"),
		fault.Under(c.ref(r.Match, item), "match"), c.expect(r.Expect, ofRedfish, item), c.saves(r.Save, ofRedfish))
}

// body checks a JSON body, if one is given.
func (c *checker) body(d Doc, item bool) error {
	left := maxBodyJSON
	return cmp.Or(refuse(d.Bad, "", "a body that is not JSON as JSON writes it"), c.walk(d.V, &left, item))
}

// walk checks a JSON value: left bytes of it as it is encoded, its text a template, its member names no template.
func (c *checker) walk(v any, left *int, item bool) error {
	spend := func(n int) error {
		if left == nil {
			return nil
		}
		if *left -= n; *left < 0 {
			return bad("", "a body over 64 KiB as encoded")
		}
		return nil
	}
	quoted := func(s string) int {
		b, _ := json.Marshal(s)
		return len(b)
	}
	switch v := v.(type) {
	case nil:
		return spend(4)
	case bool:
		return spend(len(map[bool]string{true: "true", false: "false"}[v]))
	case machinefile.Number:
		return spend(len(v))
	case string:
		if err := spend(quoted(v)); err != nil {
			return err
		}
		return c.tmpl(v, true, item)
	case []any:
		if err := spend(2 + max(len(v)-1, 0)); err != nil {
			return err
		}
		for _, e := range v {
			if err := c.walk(e, left, item); err != nil {
				return err
			}
		}
	case machinefile.Object:
		if err := spend(2 + max(len(v)-1, 0)); err != nil {
			return err
		}
		for _, m := range v {
			if strings.ContainsAny(m.Name, "{}") {
				return bad("", "a brace in a member name")
			}
			if err := spend(quoted(m.Name) + 1); err != nil {
				return err
			}
			if err := c.walk(m.Value, left, item); err != nil {
				return err
			}
		}
	}
	return nil
}

// tmpl checks a text that holds placeholders: each is in the closed set, at most so many, and no brace is left that is
// not part of one. A list takes the place of a whole text only where whole says it may.
func (c *checker) tmpl(s string, whole, item bool) error {
	at := braced.FindAllStringSubmatchIndex(s, -1)
	switch {
	case len(at) > maxPlaceholders:
		return bad("", "more than 16 placeholders in one text")
	case strings.ContainsAny(braced.ReplaceAllString(s, ""), "{}"):
		return bad("", "a brace that is no placeholder")
	}
	for _, m := range at {
		name := s[m[2]:m[3]]
		switch list, ok := c.resolve(name, item); {
		case !ok && name[0] == '$':
			return bad("", "a placeholder of a name saved by no earlier step")
		case !ok && name == "item":
			return bad("", "an item outside a request that repeats")
		case !ok:
			return bad("", "a placeholder that is no parameter and no role of the scenario")
		case list && !whole:
			return bad("", "a list parameter where a text goes")
		case list && (m[0] != 0 || m[1] != len(s)):
			return bad("", "a list parameter in the middle of a text")
		}
	}
	return nil
}

// resolve says whether a placeholder's name is in the closed set, and whether it is a list.
func (c *checker) resolve(n string, item bool) (list, ok bool) {
	if saved, found := strings.CutPrefix(n, "$"); found {
		return false, c.saved[saved]
	}
	if p, found := c.s.With[n]; found {
		return p.IsList, true
	}
	return false, n == "root" || n == "item" && item || c.roles[n]
}

// path checks a request path as written: under /redfish, or leading with a placeholder, which stands for a whole path.
func (c *checker) path(p string, item bool) error {
	if err := cmp.Or(refuse(p == "", "", "no path"), c.tmpl(p, false, item)); err != nil {
		return err
	}
	stand := p
	if strings.HasPrefix(p, "{") {
		stand = "/redfish/x" + p[braced.FindStringIndex(p)[1]:]
	}
	why := pathFault(braced.ReplaceAllString(stand, "x"))
	if len(p) > maxPathText {
		why = longPath
	}
	if why != "" {
		return bad("", why)
	}
	return nil
}

// ref checks the path that a member may name in place of true, if it names one.
func (c *checker) ref(p PathRef, item bool) error {
	if p.Path == "" {
		return nil
	}
	return c.path(p.Path, item)
}

// arg checks an argument of the client as written: within its length, no control byte, no URL, and, where it leads with a
// dash, one of the options (a token never does). A tool's arguments are its roost's own, so a dash is no matter.
func (c *checker) arg(a string, token, tool bool) error {
	dash := strings.HasPrefix(a, "-")
	return cmp.Or(refuse(a == "", "", "an empty argument"), long(a),
		refuse(controlled(a), "", "an argument holding a control byte"),
		refuse(strings.Contains(a, "://"), "", "an argument holding a URL"),
		refuse(dash && token, "", "a token that leads with a dash"),
		refuse(dash && !tool && !slices.Contains(options, a), "", "an option outside the closed list"), c.tmpl(a, false, false))
}

// pointer checks a JSON Pointer: at most so many bytes and segments, with no control byte or brace.
func pointer(p string) error {
	tokens, ok := jsondoc.Tokens(p)
	return cmp.Or(refuse(!ok, "", "a pointer that is no JSON Pointer"), refuse(len(p) > maxPointer, "", "a pointer over 1 KiB"),
		refuse(len(tokens) > maxSegments, "", "a pointer of more than 32 segments"),
		refuse(controlled(p) || strings.ContainsAny(p, "{}"), "", "a pointer with a control byte or a brace"))
}

// checks is how many checks e makes.
func (e *Expect) checks() int {
	return len(e.At) + len(e.Excludes) + len(e.Headers) + given(e.Outcome != "", e.Status != nil, e.Exit != "",
		e.Captured != nil, len(e.Contains) > 0, e.Golden != "", e.Code != nil, e.Length != nil, e.Login != "")
}

// within is err, a refusal of e, below expect: at expect itself where that only names a check, which holds the rest.
func (c *checker) within(e *Expect, err error) error {
	if f, ok := err.(*fault.Error); ok && c.named[e] { //nolint:errorlint // as fault.Under takes one
		err = &fault.Error{Kind: f.Kind, Why: f.Why}
	}
	return fault.Under(err, "expect")
}

// expect checks what an answer of kind as must be.
func (c *checker) expect(e *Expect, as answer, item bool) error {
	if e == nil {
		return nil
	}
	err := cmp.Or(refuse(e.checks() == 0, "", "an expect of no checks"),
		refuse(len(e.At) > maxChecks || as != ofIPMI && e.checks() > maxChecks, "", "an expect of more than 64 checks"),
		e.meets(as))
	switch {
	case err != nil:
	case as == ofIPMI:
		err = c.bytesExpect(e)
	default:
		err = c.valueExpect(e, as, item)
	}
	return c.within(e, err)
}

// meets refuses a check that an answer of kind as has nothing for.
func (e *Expect) meets(as answer) error {
	for _, k := range []struct {
		key  string
		made bool
		of   []answer
	}{
		{"outcome", e.Outcome != "", []answer{ofRedfish}},
		{"status", e.Status != nil, []answer{ofRedfish, ofClient}},
		{"exit", e.Exit != "", []answer{ofClient}},
		{"headers", len(e.Headers) > 0, []answer{ofRedfish}},
		{"captured", e.Captured != nil, []answer{ofRedfish, ofClient}},
		{"captured/head", e.Captured != nil && e.Captured.Head, []answer{ofRedfish}},
		{"excludes", len(e.Excludes) > 0, []answer{ofRedfish, ofClient, ofStatus}},
		{"contains", len(e.Contains) > 0, []answer{ofClient}},
		{"golden", e.Golden != "", []answer{ofClient}},
		{"code", e.Code != nil, []answer{ofIPMI}},
		{"length", e.Length != nil, []answer{ofIPMI}},
		{"login", e.Login != "", nil}, // a step's own, which has no command that is answered
	} {
		if k.made && !slices.Contains(k.of, as) {
			return bad("/"+k.key, "a check that this answer has nothing for")
		}
	}
	return nil
}

// valueExpect checks what an answer but that of a command over IPMI must be.
func (c *checker) valueExpect(e *Expect, as answer, item bool) error {
	text := func(s string) error {
		return cmp.Or(refuse(s == "", "", "a text of no bytes"), long(s), c.tmpl(s, false, item))
	}
	return cmp.Or(
		refuse(e.Outcome != "" && e.Status != nil, "/outcome", "an outcome beside a status"),
		refuse(e.Outcome != "" && !slices.Contains(outcomes, e.Outcome), "/outcome",
			"an outcome that is none of ok, refused and not-found"),
		refuse(e.Status != nil && !statusOK(*e.Status), "/status", "a status outside 100 to 599"),
		refuse(e.Exit != "" && !exitOK(e.Exit), "/exit", "an exit that is neither nonzero nor 0 to 255"),
		c.headers(e.Headers, item),
		fault.Values("at", e.At, func(p string, t Test) error {
			if t.Op == "" {
				// YAML leaves a null as the zero Test without reading it; it is the JSON null, tested for equality.
				t = Test{Op: "equal"}
				e.At[p] = t
			}
			return cmp.Or(pointer(p), refuse(t.Mask != "", "/mask", "a mask of a value that is not bytes"), c.test(t, item))
		}),
		fault.Each("excludes", e.Excludes, text),
		refuse(len(e.Contains) > maxContains, "/contains", "more than 64 texts"),
		fault.Each("contains", e.Contains, text),
		refuse(e.Golden != "" && !naming.Valid(e.Golden), "/golden", "a golden that is not named by an id"),
		fault.Under(c.captured(e.Captured, as, item), "captured"))
}

func statusOK(s int) bool { return s >= 100 && s <= 599 }

// headerName is a header's name as a scenario writes one: a letter, then letters, digits and hyphens.
var headerName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]{0,63}$`)

// headers checks the headers an answer must carry: each by a name no other has in any case, with a value of printable ASCII
// within the length of a text and with no space at either end, whose placeholders resolve, or none, for a header it lacks.
func (c *checker) headers(hs map[string]*HeaderValue, item bool) error {
	seen := make(map[string]bool, len(hs))
	return fault.Values("headers", hs, func(n string, v *HeaderValue) error {
		lower := strings.ToLower(n)
		err := cmp.Or(refuse(!headerName.MatchString(n), "", "a header of a name that is no header's"),
			refuse(seen[lower], "", "a header named twice"))
		if seen[lower] = true; err != nil || v == nil {
			return err
		}
		s := string(*v)
		// HTTP trims a value's surrounding spaces, so a value written with them could never be met.
		return cmp.Or(long(s), refuse(strings.ContainsFunc(s, func(r rune) bool { return r < ' ' || r >= 0x7f }), "",
			"a header value that is not printable ASCII"),
			refuse(strings.TrimSpace(s) != s, "", "a header value with a space at either end"), c.tmpl(s, false, item))
	})
}

func (c *checker) captured(k *Captured, as answer, item bool) error {
	if k == nil {
		return nil
	}
	b, j := k.Bytes, k.JSON
	given := func(p PathRef) bool { return p.Own || p.Path != "" }
	return cmp.Or(refuse(given(b) && given(j), "", "a capture check of both bytes and JSON"),
		refuse(!given(b) && !given(j) && !k.Head, "", "a capture check of neither bytes, JSON nor a head"),
		refuse(!given(j) && len(k.Except) > 0, "/except", "an except with no JSON"),
		refuse(as == ofClient && b.Own, "/bytes", "the path of the request, which a client's run has none of"),
		refuse(as == ofClient && j.Own, "/json", "the path of the request, which a client's run has none of"),
		refuse(len(k.Except) > maxChecks, "/except", "more than 64 pointers"), fault.Each("except", k.Except, pointer),
		fault.Under(c.ref(b, item), "bytes"), fault.Under(c.ref(j, item), "json"))
}

// test checks a test of a value, below the word it is written under but for equal, which a value alone is too.
func (c *checker) test(t Test, item bool) error {
	operand := func(o Operand) error { return c.operand(o, item) }
	switch {
	case t.Op == "equal":
		return operand(t.Value)
	case t.Op == "same":
		return c.same(t.Name)
	case t.Op != "oneOf" || t.Value.Row != "" || t.Value.Err != "":
		return fault.Under(operand(t.Value), t.Op)
	}
	return cmp.Or(oneOf(t.Values), fault.Each("oneOf", t.Values, operand))
}

func (c *checker) same(name string) error {
	return refuse(!c.saved[name], "/same", "a name saved by no earlier step")
}

func oneOf(values []Operand) error {
	return cmp.Or(refuse(len(values) == 0, "/oneOf", "no values"),
		refuse(len(values) > maxOneOf, "/oneOf", "more than 64 values"))
}

// operand checks a value a test compares with: JSON, or the name of a row.
func (c *checker) operand(o Operand, item bool) error {
	switch {
	case o.Err != "":
		return &fault.Error{Kind: ErrInvalid, Why: o.Err}
	case o.Row != "":
		return nil
	}
	return c.walk(o.V, nil, item)
}

// saves checks what a request keeps of its answer: each under a name no other has, at a pointer, or a header, or the
// answer whole, and at most so many names in all.
func (c *checker) saves(list []Save, as answer) error {
	return fault.Each("save", list, func(sv Save) error {
		err := cmp.Or(refuse(!naming.ValidShort(sv.Name), "/name", "a saved name that is not a name"),
			refuse(c.used[sv.Name], "/name", "a saved name that is taken"),
			refuse(len(c.used) >= maxSaves, "", "more than 64 saved names"))
		c.used[sv.Name] = true
		if err != nil || as == ofIPMI {
			return cmp.Or(err, sv.ofBytes())
		}
		forms := given(sv.At != "", sv.Header != "", sv.Answer)
		err = cmp.Or(refuse(sv.Length != nil, "/length", "a length of a save that is not of bytes"),
			refuse(forms == 0, "", "a save of nothing"), refuse(forms > 1, "", "a save of more than one thing"),
			refuse(sv.Header != "" && as == ofClient, "/header", "a header of a client's run, which gives none"),
			refuse(sv.Header != "" && !slices.Contains(headers, sv.Header), "/header",
				"a header that is none of Location, ETag and X-Auth-Token"))
		if err == nil && sv.At != "" {
			err = fault.Under(pointer(sv.At), "at")
		}
		return err
	})
}

func (c *checker) client(t *Client) error {
	key, named := "/name", t.Name
	if t.Tool != "" {
		key, named = "/tool", t.Tool
	}
	token := t.Auth == "token"
	if err := cmp.Or(refuse(t.Name != "" && t.Tool != "", "", "a client of both a name and a tool"),
		refuse(named == "", "", "a client of neither a name nor a tool"),
		refuse(!naming.ValidShort(named), key, "a name that is not one"),
		refuse(!slices.Contains(toolfile.Auths, t.Auth), "/auth", "an authentication that is none of basic, session and token"),
		refuse(token && t.Token == "", "/token", "no token for an authentication by token"),
		refuse(!token && t.Token != "", "/token", "a token for another authentication"),
		refuse(token && t.Login != nil, "/login", "a login beside a token"),
		refuse(len(t.Args) == 0, "/args", "no arguments"), refuse(len(t.Args) > maxArgs, "/args", "more than 32 arguments"),
	); err != nil {
		return err
	}
	if t.Login != nil {
		if err := c.login(*t.Login); err != nil {
			return fault.Under(err, "login")
		}
	}
	if token {
		if err := c.arg(t.Token, true, false); err != nil {
			return fault.Under(err, "token")
		}
	}
	if err := cmp.Or(fault.Each("args", t.Args, func(a string) error {
		return cmp.Or(c.arg(a, false, t.Tool != ""), refuse(c.token(a), "", "a saved session token, which goes in token"))
	}), fault.Under(c.body(t.Data, false), "data"), c.expect(t.Expect, ofClient, false), c.saves(t.Save, ofClient)); err != nil {
		return err
	}
	c.keep(t.Save)
	return nil
}

// actName is an operation id of the operator API.
var actName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)

// actNeeds are the acts that only a machine with a capability can take, and the capability each needs: a scenario that
// names one fails at check, never on a machine that lacks it.
var actNeeds = map[string]string{"desync-arm": "desync", "desync-clear": "desync", "update-expect": "firmware-update",
	"update-expect-clear": "firmware-update", "update-refuse": "firmware-update", "update-refuse-clear": "firmware-update",
	"update-stall": "firmware-update", "update-stall-clear": "firmware-update", "surface-set": "surface-life"}

// needs refuses the act that only a machine with a capability can take, where the scenario does not need it.
func (c *checker) needs(act string) error {
	need, ok := actNeeds[act]
	return refuse(ok && !slices.Contains(c.s.Needs, need), "/act", "an act that needs a capability the scenario does not need")
}

// schedule checks the entries of the schedule: as many as allowed, each a wait of no less than none and an act judged as
// a step's is, whose body can name nothing a run saves, since nothing has been saved when they are loaded. What the
// operator API holds of an act, its bounds and the acts an entry may not name is for the check of the whole roost.
func (c *checker) schedule() error {
	list := c.s.Schedule
	return cmp.Or(refuse(list != nil && len(list) == 0, "/schedule", "a schedule of no entries"),
		refuse(len(list) > maxSchedule, "/schedule", "a schedule of more than 256 entries"),
		fault.Each("schedule", list, func(e ScheduleEntry) error {
			return cmp.Or(refuse(e.After == nil, "", "a scheduled act with no wait"),
				refuse(e.After != nil && *e.After < 0, "/after", "a wait below none"), c.act(&Operator{Act: e.Act, Body: e.Body}))
		}))
}

// act checks what an operator step can be checked of alone: the name is shaped as an operation id and the body is a
// closed object. Whether the operator API has the act and takes the body is for the check of the whole roost.
func (c *checker) act(o *Operator) error {
	body, object := o.Body.V.(machinefile.Object)
	if err := cmp.Or(refuse(!actName.MatchString(o.Act), "/act", "an act that is not an operation id"), c.needs(o.Act),
		refuse(!o.Body.Set, "", "an act of no body"), fault.Under(c.body(o.Body, false), "body"),
		refuse(!object, "/body", "an act's body that is not an object")); err != nil {
		return err
	}
	if o.Act == ActScheduleAdd {
		// The act an entry holds is judged as a step's is: a name no placeholder stands for, so that its need is known.
		for _, m := range body {
			if inner, ok := m.Value.(string); ok && m.Name == "act" {
				if err := cmp.Or(refuse(braced.MatchString(inner), "/act", "a scheduled act that is named by a placeholder"),
					c.needs(inner)); err != nil {
					return fault.Under(err, "body")
				}
			}
		}
	}
	return refuse(o.Expect != nil && !statusOK(o.Expect.Status), "/expect/status", "a status outside 100 to 599")
}

func (c *checker) wait(w *Wait) error {
	r, i := w.Request, w.IPMI
	every, polls := time.Duration(w.Every), w.Polls
	of := given(r != nil, w.OperatorStatus, i != nil)
	switch {
	case of == 0:
		return bad("", "a wait for nothing")
	case of > 1:
		return bad("", "a wait for more than one thing")
	case w.Expect == nil:
		return bad("", "a wait of no expect")
	case polls < 1 || polls > maxPolls:
		return bad("/polls", "a number of polls outside 1 to 1024")
	case every < 0 || every > maxSpan:
		return bad("/every", "an interval outside 0s to 24h")
	case polls > 1 && every == 0:
		return bad("", "more than one poll and no interval between them")
	case w.Retry < 0 || w.Retry > maxRetries:
		return bad("/retry", "a number of retries outside 0 to 16")
	case every*time.Duration(polls) > maxSpan/time.Duration(w.Retry+1):
		return bad("", "polls that take over 24h in all, those of each retry among them")
	case i != nil:
		return cmp.Or(refuse(i.Expect != nil || len(i.Save) > 0, "/ipmi", "a wait's command with an expect or a save of its own"),
			fault.Under(c.ipmi(i), "ipmi"), c.expect(w.Expect, ofIPMI, false))
	case r == nil:
		return c.expect(w.Expect, ofStatus, false)
	}
	return cmp.Or(refuse(r.Method != "GET", "/request/method", "a wait on a request that is not a GET"),
		refuse(r.Each != nil || len(r.Save) > 0 || r.Expect != nil || r.Body.Set || r.Match != (PathRef{}), "/request",
			"a wait's request with more than a method and a path"),
		fault.Under(c.path(r.Path, false), "request/path"), c.expect(w.Expect, ofRedfish, false))
}

func (c *checker) bundle(b *BundleStep) error {
	return fault.Under(cmp.Or(long(b.Bundle), c.tmpl(b.Bundle, false, false),
		refuse(!strings.Contains(b.Bundle, "{") && !naming.Valid(b.Bundle), "", "a bundle that is no id")), "bundle")
}

// given is how many of what a file may state are stated.
func given(stated ...bool) int {
	return len(slices.DeleteFunc(stated, func(on bool) bool { return !on }))
}
