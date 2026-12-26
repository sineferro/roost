// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"strings"

	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/internal/facts"
	"github.com/sineferro/roost/internal/rules"
)

// addMember gathers a body's member names, lower case, under the bounds of what is read.
func (c *collector) addMember(v string) error {
	low := strings.ToLower(v)
	if !c.names.all[low] {
		if len(c.names.all) >= maxMembers {
			return errTooMany
		}
		c.names.all[low] = true
	}
	return nil
}

// memberNames gathers the member names of a JSON body.
func (c *collector) memberNames(body []byte) error {
	return eachJSONString(body, func(s rules.Leaf) error {
		if s.Name {
			return c.addMember(rules.Unquote(body[s.Start:s.End]))
		}
		return nil
	})
}

// value adds a string a member of the vocabulary holds, which only bounds how much is read: it can make an
// original a word.
func (c *collector) value(v string) error { return c.note(c.values, v) }

// note adds a string, lower case, to one of the sets that make originals words, under the bounds of what is read.
func (c *collector) note(set map[string]bool, v string) error {
	v = strings.ToLower(v)
	if set[v] {
		return nil
	}
	if c.bytes += len(v); len(set) >= maxMembers || c.bytes > maxValueBytes {
		return errTooMany
	}
	set[v] = true
	return nil
}

// isWord says whether an original is an ordinary word: a name or an account equal, case aside, to a member name of
// the vocabulary, or to a string a member of the vocabulary holds alone that no rule, target or URL also gave as a
// name or an account, so only a certificate's; a serial equal to a member name of the vocabulary; or a secret equal,
// case aside, to a member name of the vocabulary or to such a string. So is a name or an account too short to sweep for, and
// what only a member's name says is an original, where the capture has it as a resource's Id or as a model, a part number or
// a version too.
func (c *collector) isWord(o identity.Original) bool {
	if c.carried[o] {
		return true
	}
	low := strings.ToLower(o.Value)
	switch {
	case c.short(o), c.guessed[o] && (c.protected[low] || c.vendors[low] || c.values[low] ||
		c.keptValues[strings.Trim(low, " ")]):
		return true
	case o.Class == identity.Serial:
		return !o.Number && !o.Shaped && c.vocab.HasFold(o.Value)
	case facts.Named(o.Class) || o.Class == identity.Secret:
		// A secret a rule classed is a word too: sweeping it where a string holds it alone would take every enum
		// value and Id that uses it.
		return c.vocab.HasFold(o.Value) || c.values[low] && !c.named[low]
	}
	return false
}

// isVendor says whether a lower-case name, no rule, target or URL gave, equals an OEM namespace or a Model value.
func (c *collector) isVendor(low string) bool { return c.vendors[low] && !c.named[low] }
