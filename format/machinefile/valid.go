// SPDX-License-Identifier: BSD-3-Clause

package machinefile

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/sineferro/libhootl/net/wire"
	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/internal/fault"
	"github.com/sineferro/roost/yamlfile"
)

// word is a switch name.
var word = regexp.MustCompile(`^[a-z][a-zA-Z0-9-]{0,31}$`)

func invalid(at, why string) error { return &fault.Error{Kind: ErrInvalid, At: at, Why: why} }

// valid checks what decoding cannot: the names it uses are declared, its paths are resource paths and no two hold
// in one variant, its short fields are short, and its bodies are JSON.
func (m *Machine) valid() error {
	switch {
	case !naming.Valid(m.Family):
		return invalid("/family", "a family that is no id")
	case m.Platform != "" && !naming.Valid(m.Platform):
		return invalid("/platform", "a platform tree that is no id")
	case len(m.Switches) > maxSwitches:
		return invalid("/switches", "more than 16 switches")
	}
	for i, s := range m.Switches {
		switch {
		case !word.MatchString(s):
			return fault.Under(invalid("", "a switch that is not a word"), "switches", i)
		case slices.Contains(m.Switches[:i], s):
			return fault.Under(invalid("", "a switch named twice"), "switches", i)
		}
	}
	if err := fault.Each("identity", m.Identity, func(i Identity) error {
		if !i.Class.Known() {
			return invalid("/class", "a class this build does not know")
		}
		if _, err := identity.Notations(i.Class, i.Value); err != nil {
			return invalid("/value", "a value that is not of its class")
		}
		return nil
	}); err != nil {
		return err
	}
	return cmp.Or(m.forms(), m.answers(), fault.Each("resources", m.Resources, m.resource),
		fault.Each("failures", m.Failures, m.failure), m.hostOff(), m.placed())
}

// short refuses the text at at where it is over maxShort bytes.
func short(at, s string) error {
	if len(s) > maxShort {
		return invalid(at, "a text over 256 bytes")
	}
	return nil
}

// The values a header is filled in with as an answer is written, by the place that writes it. A header value holding
// "${" that is not exactly one of its place's is refused, so that a fill added later, or one written in the wrong
// place, never changes what a header written now means.
var (
	errorFills = []string{"${type}", "${length}", "${date}"}
	styleFills = []string{"${type}", "${length}", "${etag}", "${allow}", "${link}", "${date}", "${skewed}"}
)

var fillIn = regexp.MustCompile(`\$\{[^{}]*\}`)

// fillsOf are the fills a style's headers take: the etag's only where the style has one.
func fillsOf(c AnswerStyle) []string {
	if c.ETag != nil {
		return styleFills
	}
	return slices.DeleteFunc(slices.Clone(styleFills), func(f string) bool { return f == "${etag}" })
}

// headers checks the headers at key: each a name and a value, which is one of the fills where it is a fill, and at most most
// texts in all, the third a mark.
func headers(key string, hs [][]string, most int, fills []string) error {
	return fault.Each(key, hs, func(h []string) error {
		switch {
		case len(h) < 2:
			return invalid("", "a header of no value")
		case len(h) > most:
			return invalid("", "a header of more texts than it has here")
		case h[0] == "":
			return invalid("/0", "a header of no name")
		case strings.Contains(h[1], "${") && !slices.Contains(fills, h[1]):
			return invalid("/1", "a fill that has no value here")
		case !wire.Writable(h[0], h[1]):
			return invalid("", "a header that is not a name and a value on one line")
		}
		return cmp.Or(short("/0", h[0]), short("/1", h[1]), short("/2", append(h, "")[2]))
	})
}

// sent refuses the text at at where it is over maxShort bytes or no header can hold it.
func sent(at, s string) error {
	if !wire.Writable("X", s) {
		return invalid(at, "a text that is no header's value on one line")
	}
	return short(at, s)
}

// forms checks the answer forms: how each style and each error kind writes an answer, and the error object's codes.
func (m *Machine) forms() error {
	codes := m.ErrorCodes
	return cmp.Or(
		fault.Values("styles", m.Styles, func(_ string, c AnswerStyle) error { return c.valid() }),
		fault.Values("errors", m.Errors, func(_ string, e ErrorForm) error {
			return cmp.Or(headers("headers", e.Headers, 3, errorFills), bodied(e.Body))
		}),
		fault.Under(cmp.Or(short("/code", codes.Code), short("/messageId", codes.MessageID), short("/message", codes.Message)),
			"errorCodes"))
}

func (c AnswerStyle) valid() error {
	switch {
	case !slices.Contains(encodings, c.Encoding):
		return invalid("/encoding", "an encoding this build does not know")
	case c.Indent != nil && (*c.Indent < 1 || *c.Indent > 8):
		return invalid("/indent", "an indent outside 1 to 8")
	}
	if sk := c.Skew; sk != nil {
		if err := cmp.Or(seconds("/skew/behind", sk.Behind), seconds("/skew/spread", sk.Spread)); err != nil {
			return err
		}
	}
	if e := c.ETag; e != nil {
		switch {
		case e.Digits < 1 || e.Digits > 64:
			return invalid("/etag/digits", "a number of digits outside 1 to 64")
		case e.Weak && !e.Quoted:
			return invalid("/etag/weak", "a weak ETag that is not quoted")
		}
	}
	return cmp.Or(sent("/contentType", c.ContentType), headers("headers", c.Headers, 3, fillsOf(c)))
}

func seconds(at string, d yamlfile.Duration) error {
	if d < 0 || time.Duration(d)%time.Second != 0 {
		return invalid(at, "a time that is not whole seconds from 0 up")
	}
	return nil
}

// bodied refuses a body that an answer repeats and that is over its bound.
func bodied(body string) error {
	if len(body) > maxBody {
		return invalid("/body", "a body over 4 KiB")
	}
	return nil
}

// answer checks what an answer is written with: its status, which is of least up to 599, since a node answers with whatever is
// written, and a status left out reads as none, which no client takes for an answer; its error form; and its body or error.
func (m *Machine) answer(status, least int, form, body string, e *ErrorObject) error {
	switch {
	case least == 100 && (status < least || status > 599):
		return invalid("/status", "a status outside 100 to 599")
	case status < least || status > 599:
		return invalid("/status", "a status outside 400 to 599, which an error has")
	}
	return cmp.Or(m.formed(form), bodied(body), fault.Under(e.valid(), "error"))
}

// formed refuses an error form the machine does not have.
func (m *Machine) formed(form string) error {
	if _, ok := m.Errors[form]; !ok {
		return invalid("/form", "an error form the machine does not have")
	}
	return nil
}

// answers checks the answers to what is not a resource as it stands.
func (m *Machine) answers() error {
	whole := func(key string, a *Answer) error {
		if a == nil {
			return nil
		}
		return fault.Under(cmp.Or(headers("first", a.First, 2, nil), m.answer(a.Status, 100, a.Form, a.Body, a.Error)), key)
	}
	var unmodified error
	if n := m.Answers.NotModified; n != nil {
		unmodified = fault.Under(m.formed(n.Form), "notModified")
	}
	err := cmp.Or(whole("unauthorized", m.Answers.Unauthorized), whole("top", m.Answers.Top), unmodified)
	for i, x := range m.Answers.Missing {
		err = cmp.Or(err, fault.Under(m.formed(x.Form), "missing", i))
	}
	return fault.Under(err, "answers")
}

// style refuses a style the machine does not have.
func (m *Machine) style(name string) error {
	if _, ok := m.Styles[name]; !ok {
		return invalid("", "a style the machine does not have")
	}
	return nil
}

func (m *Machine) resource(r Resource) error {
	if err := cmp.Or(m.when(r.When), fault.Under(m.style(r.Style), "style"),
		fault.Under(pathOK(r.Path), "path"), sent("/allow", r.Allow),
		sent("/contentType", r.ContentType)); err != nil {
		return err
	}
	switch {
	case held(&r) == 0:
		return invalid("", "a resource with no body")
	case held(&r) > 1:
		return invalid("", "a resource with more than one body")
	case len(r.HeaderTags) > maxMarks:
		return invalid("/marks", "more than 8 marks")
	case r.Build != "" && r.Body.Kind == 0:
		return invalid("/build", "a schema of a resource that is not a body")
	case r.Build != "" && !schema.MatchString(r.Build):
		return noSchema("/build")
	case r.Build != "" && !version.MatchString(r.Version):
		return invalid("/version", "a version that is not one a DMTF schema has")
	}
	if err := fault.Each("marks", r.HeaderTags, func(s string) error { return short("", s) }); err != nil {
		return err
	}
	if c := r.Collection; c != nil {
		if !schema.MatchString(c.Type) {
			return noSchema("/collection/type")
		}
		return fault.Under(fault.Each("members", c.Members, pathOK), "collection")
	}
	if r.Body.Kind == 0 {
		return nil
	}
	body, err := Value(&r.Body)
	if _, ok := body.(Object); err == nil && !ok {
		err = invalid("", "a body that is not an object")
	}
	return fault.Under(err, "body")
}

// held is how many bodies r holds: a body, a text and a collection are one each.
func held(r *Resource) int {
	n := 0
	for _, has := range []bool{r.Body.Kind != 0, r.Text != "", r.Collection != nil} {
		if has {
			n++
		}
	}
	return n
}

func (m *Machine) failure(f Failure) error {
	return cmp.Or(m.when(f.When), fault.Under(pathOK(f.Path), "path"), m.answer(f.Status, 400, f.Form, f.Body, f.Error))
}

func (m *Machine) hostOff() error {
	h := m.HostOff
	if h == nil {
		return nil
	}
	err := cmp.Or(m.answer(h.Status, 400, h.Form, "", nil), fault.Each("dark", h.Dark, m.style))
	for i := range h.Edits {
		e := &h.Edits[i]
		_, bad := Value(&e.Value)
		err = cmp.Or(err, fault.Under(cmp.Or(m.when(e.When), fault.Under(pathOK(e.Path), "path"), fault.Under(bad, "value")),
			"edits", i))
	}
	return fault.Under(err, "hostOff")
}

// valid checks an error object, if one is given: it names a code, and a message, which the builder finds in the Base
// registry.
func (e *ErrorObject) valid() error {
	switch {
	case e == nil:
		return nil
	case e.Code == "":
		return invalid("/code", "an error of no code")
	case e.MessageID == "":
		return invalid("/messageId", "an error of no message")
	}
	return cmp.Or(short("/code", e.Code), short("/messageId", e.MessageID), fault.Each("args", e.Args, func(a string) error {
		if slices.ContainsFunc(fillIn.FindAllString(a, -1), func(f string) bool { return f != "${path}" }) {
			return invalid("", "a fill that has no value here")
		}
		return short("", a)
	}))
}

// schema and version are a DMTF schema's name and a version of it, as a type names them.
var (
	schema  = regexp.MustCompile(`^[A-Z][A-Za-z0-9]{0,63}$`)
	version = regexp.MustCompile(`^v[0-9]{1,3}_[0-9]{1,3}_[0-9]{1,3}$`)
)

func noSchema(at string) error { return invalid(at, "a name that no DMTF schema has") }

func pathOK(p string) error {
	if why := PathFault(p); why != "" {
		return &fault.Error{Kind: ErrInvalid, Why: why}
	}
	return nil
}

// when checks a condition: switches the machine has, each turned on or, after a !, off.
func (m *Machine) when(conds []string) error {
	return fault.Each("when", conds, func(c string) error {
		if !slices.Contains(m.Switches, strings.TrimPrefix(c, "!")) {
			return invalid("", "a condition on a switch the machine does not have")
		}
		return nil
	})
}

// placed refuses a path that two resources or failures take in a variant both are in, at the second.
func (m *Machine) placed() error {
	at := map[string][][]string{}
	add := func(p string, conds []string) error {
		for _, other := range at[p] {
			if together(conds, other) {
				return invalid("/path", "a path written twice")
			}
		}
		at[p] = append(at[p], conds)
		return nil
	}
	return cmp.Or(fault.Each("resources", m.Resources, func(r Resource) error { return add(r.Path, r.When) }),
		fault.Each("failures", m.Failures, func(f Failure) error { return add(f.Path, f.When) }))
}

// together reports whether some variant meets both conditions: neither turns on a switch the other turns off.
func together(a, b []string) bool {
	for _, c := range a {
		if name, off := strings.CutPrefix(c, "!"); slices.Contains(b, name) && off || !off && slices.Contains(b, "!"+name) {
			return false
		}
	}
	return true
}
