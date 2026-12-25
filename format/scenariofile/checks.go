// SPDX-License-Identifier: BSD-3-Clause

package scenariofile

import (
	"cmp"
	"strconv"

	"go.yaml.in/yaml/v3"

	"github.com/sineferro/roost/format/naming"
	"github.com/sineferro/roost/internal/fault"
	"github.com/sineferro/roost/yamlfile"
)

// UnmarshalYAML reads the name of a check of the scenario, or an expect written out. It takes the decoder's own
// unmarshal, not a node, because a node decodes without the reader's refusal of unknown keys.
func (e *Expect) UnmarshalYAML(unmarshal func(any) error) error {
	var v any
	if err := unmarshal(&v); err != nil {
		return err
	}
	if s, ok := v.(string); ok {
		*e = Expect{use: s}
		return nil
	}
	type plain Expect
	return unmarshal((*plain)(e))
}

// checksFit bounds the text of the scenario's checks before they are decoded.
func checksFit(doc *yaml.Node) error {
	if checks := yamlfile.Below(doc, "checks"); checks != nil && checkBytes(checks) > maxCheckBytes {
		return bad("/checks", "checks over 16 KiB")
	}
	return nil
}

// checkBytes is the bytes of the text of a tree.
func checkBytes(n *yaml.Node) int {
	total := len(n.Value)
	for _, c := range n.Content {
		total += checkBytes(c)
	}
	return total
}

// expand puts the checks and the shorthand of the scenario in place, so that what is read is the long form: each step
// of one request a session, each use of a check the check, and no check left.
func (c *checker) expand() error {
	s := c.s
	if err := cmp.Or(refuse(s.Checks != nil && len(s.Checks) == 0, "/checks", "checks of none"),
		refuse(len(s.Checks) > maxNamedChecks, "/checks", "more than 64 checks"),
		fault.Values("checks", s.Checks, func(n string, e Expect) error {
			return cmp.Or(refuse(!naming.ValidShort(n), "", "a check that is not named by a name"),
				refuse(e.use != "", "", "a check that names another check"))
		})); err != nil {
		return err
	}
	used := make(map[string]bool, len(s.Checks))
	for k, steps := range [][]Step{s.Require, s.Steps} {
		key := []string{"require", "steps"}[k]
		for i := range steps {
			st := &steps[i]
			if r := st.Request; r != nil {
				if st.Session != nil {
					return fault.Under(bad("", "a step of more than one kind"), key, i)
				}
				st.Session, st.Request = &Session{Login: r.Login, Requests: []Request{r.Request}}, nil
				c.short[st.Session] = true
			}
			for _, u := range c.uses(st) {
				if err := c.use(u.of, used); err != nil {
					return fault.Under(fault.Under(err, u.at), key, i)
				}
			}
		}
	}
	if len(used) != len(s.Checks) {
		return bad("/checks", "a check that no expect names")
	}
	s.Checks = nil
	return nil
}

// usage is a place a step holds an expect.
type usage struct {
	at string
	of **Expect
}

// uses are the places a step holds an expect, those of the kinds a step may not have beside its own among them, so
// that such a step is refused for its kinds and not for a check it seems to leave unused.
func (c *checker) uses(st *Step) []usage {
	var out []usage
	if se := st.Session; se != nil {
		for i := range se.Requests {
			out = append(out, usage{c.under(se, "/requests/"+strconv.Itoa(i)) + "/expect", &se.Requests[i].Expect})
		}
	}
	if st.Client != nil {
		out = append(out, usage{"client/expect", &st.Client.Expect})
	}
	if st.IPMI != nil {
		out = append(out, usage{"ipmi/expect", &st.IPMI.Expect})
	}
	if w := st.Wait; w != nil {
		out = append(out, usage{"wait/expect", &w.Expect})
		if w.Request != nil {
			out = append(out, usage{"wait/request/expect", &w.Request.Expect})
		}
		if w.IPMI != nil {
			out = append(out, usage{"wait/ipmi/expect", &w.IPMI.Expect})
		}
	}
	return out
}

// use puts the check an expect names in its place.
func (c *checker) use(p **Expect, used map[string]bool) error {
	e := *p
	if e == nil || e.use == "" {
		return nil
	}
	chk, ok := c.s.Checks[e.use]
	if !ok {
		return bad("", "an expect that names a check the scenario does not define")
	}
	used[e.use] = true
	*p, c.named[&chk] = &chk, true
	return nil
}
