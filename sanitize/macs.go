// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"cmp"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/sineferro/libhootl/hwid"
	"github.com/sineferro/roost/identity"
)

// drawnMAC is the digits of a MAC address's pseudonym.
var drawnMAC = regexp.MustCompile(`^[0-9a-f]{6}5a[0-9a-f]{4}$`)

// macs are the digits of the pseudonyms drawn for the MAC addresses of list, each once and in order; empty for none.
func (p *plan) macs(list []identity.Original) []string {
	out := []string{}
	for i, o := range list {
		if o.Class == identity.MAC && p.drawn[i] != o.Value {
			out = append(out, hwid.Hex(p.drawn[i]))
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// drawnGUID is the digits of a GUID's pseudonym, which has no form of its own.
var drawnGUID = regexp.MustCompile(`^[0-9a-f]{16}$`)

// guidsOf are the digits of the pseudonyms that are a GUID's, or look like one, each once and in order; empty for none.
func guidsOf(drawn []string) []string {
	out := []string{}
	for _, p := range drawn {
		if d := guidIn(p); d != "" {
			out = append(out, string(d))
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// guidIn is the digits of the GUID that text is, or empty.
func guidIn(text string) hwid.Digits {
	if d := hwid.Read(text); len(d) == hwid.GUIDDigits {
		return d
	}
	return ""
}

// guidSpellings are the ways to write a GUID that the sweep looks for, whatever the case of the digits.
var guidSpellings = []string{"0000000000000000", "0x0000000000000000", "0000:0000:0000:0000", "0000-0000-0000-0000",
	"00:00:00:00:00:00:00:00", "00-00-00-00-00-00-00-00", "0x0000:0000:0000:0000", "0x0000-0000-0000-0000",
	"0x00:00:00:00:00:00:00:00", "0x00-00-00-00-00-00-00-00"}

// respelled is the GUID that v is, in each way to write it, and nothing for any other value. One of decimal digits alone may be
// a serial number, which nobody writes in groups, so it is looked for as it was collected.
func respelled(v identity.Original) []identity.Original {
	digits := guidIn(v.Value)
	if v.Class != identity.Serial || strings.Trim(string(digits), "0123456789") == "" {
		return nil
	}
	prefix := v.Prefix
	if strings.HasPrefix(v.Value, prefix) { // a rule's is written as v is
		prefix = string(digits[:max(0, len(hwid.Hex(prefix))+len(digits)-len(hwid.Hex(v.Value)))])
	}
	var out []identity.Original
	for _, like := range guidSpellings {
		out = append(out, identity.Original{Class: v.Class, Value: digits.WriteAs(like), Prefix: prefix})
	}
	return out
}

// madeGUIDs are the GUIDs that may be made from the MAC addresses of list, by their digits.
func madeGUIDs(list []identity.Original) []identity.Original {
	var out []identity.Original
	for _, o := range list {
		if o.Class == identity.MAC {
			for _, digits := range hwid.Read(o.Value).GUIDs() {
				out = append(out, identity.Original{Class: identity.Serial, Value: string(digits)})
			}
		}
	}
	return out
}

// addMade has the sweep replace each of guids, by their digits, in every spelling, where no other original stands.
func (s *sweeper) addMade(guids []identity.Original, drawn []string) {
	s.made, s.met, s.madePat = make(map[hwid.Digits]hwid.Digits, len(guids)), map[string]bool{}, len(s.pats)
	for i, g := range guids {
		s.made[hwid.Digits(g.Value)] = hwid.Digits(drawn[i])
	}
	s.texts = append(s.texts, "") // the matcher finds none by it
	s.pats = append(s.pats, pattern{class: string(identity.Serial), repl: func(found string) string {
		r := s.made[hwid.Read(found)]
		s.met[string(r)] = true
		return r.WriteAs(found)
	}})
}

// madeIn are the GUIDs of made that stand in t; bounded, only those that no letter or digit touches.
func (s *sweeper) madeIn(t string, bounded bool) []hit {
	if len(s.made) == 0 {
		return nil
	}
	var out []hit
	var digits [hwid.GUIDDigits]byte
	for i := 0; i+len(digits) <= len(t); i++ {
		if bounded && i > 0 && alnum(t[i-1]) {
			continue
		}
		n := readGUID(t[i:], &digits)
		if n == 0 || bounded && (!freeBefore(t, i) || !freeAt(t, i+n)) {
			continue
		}
		// Asking the map at each digit of a long run would take most of the sweep's time.
		if guid := hwid.Digits(digits[:]); !guid.FromMAC() || s.made[guid] == "" {
			continue
		}
		out = append(out, hit{at: i, end: i + n, pat: s.madePat})
	}
	return out
}

// readGUID reads the GUID that t starts with, in any spelling, into digits, and says how long it is there; 0 for none.
func readGUID(t string, digits *[hwid.GUIDDigits]byte) int {
	i, width := 0, 0
	if len(t) > 1 && t[0] == '0' && t[1]|0x20 == 'x' {
		i = 2
	}
	for i+width < len(t) && width < len(digits) && isHexDigit(t[i+width]) {
		width++
	}
	if width != 2 && width != 4 && width != len(digits) {
		return 0
	}
	separator := i + width
	for n := range digits {
		if n > 0 && n%width == 0 {
			if i >= len(t) || t[i] != t[separator] || t[i] != ':' && t[i] != '-' {
				return 0
			}
			i++
		}
		if i >= len(t) || !isHexDigit(t[i]) {
			return 0
		}
		digits[n] = lower(t[i])
		i++
	}
	return i
}

// withMade is all, the matches in t from the last to the first, with those of madeIn, timesIn, secretsIn and bytesIn. Of
// two at one offset the longer comes last, and of two as long the one in all.
func (s *sweeper) withMade(all []hit, t string, bounded bool) []hit {
	made := slices.Concat(s.madeIn(t, bounded), s.timesIn(t), s.secretsIn(t), s.bytesIn(t))
	if len(made) == 0 {
		return all
	}
	all = append(made, all...)
	slices.SortStableFunc(all, func(a, b hit) int { return cmp.Or(b.at-a.at, a.end-b.end) })
	return all
}

// written are the digits of the pseudonyms of GUIDs that the output may hold, each once and in order.
func (p *plan) written() []string {
	out := slices.AppendSeq(slices.Clone(p.guids), maps.Keys(p.sw.met))
	slices.Sort(out)
	return slices.Compact(out)
}

// listedPseudonyms is a report's list of pseudonyms as a scan asks for them; nil for no list.
func listedPseudonyms(list []string) map[string]bool {
	if list == nil {
		return nil
	}
	set := make(map[string]bool, len(list))
	for _, m := range list {
		set[m] = true
	}
	return set
}
