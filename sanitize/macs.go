// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"regexp"
	"slices"
	"strings"

	"github.com/sineferro/roost/identity"
)

// drawnMAC is the digits of a MAC address's pseudonym.
var drawnMAC = regexp.MustCompile(`^[0-9a-f]{6}5a[0-9a-f]{4}$`)

// macs are the digits of the pseudonyms drawn for the MAC addresses of list, each once and in order; empty for none.
func (p *plan) macs(list []identity.Original) []string {
	out := []string{}
	for i, o := range list {
		if o.Class == identity.MAC && p.drawn[i] != o.Value {
			out = append(out, identity.Hex(p.drawn[i]))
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
			out = append(out, d)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// guidIn is the digits of the GUID that text is, or empty.
func guidIn(text string) string {
	if d := identity.Digits(text); len(d) == identity.GUIDDigits {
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
	if v.Class != identity.Serial || strings.Trim(digits, "0123456789") == "" {
		return nil
	}
	prefix := v.Prefix
	if strings.HasPrefix(v.Value, prefix) { // a rule's is written as v is
		prefix = digits[:max(0, len(identity.Hex(prefix))+len(digits)-len(identity.Hex(v.Value)))]
	}
	var out []identity.Original
	for _, like := range guidSpellings {
		out = append(out, identity.Original{Class: v.Class, Value: identity.WriteAs(like, digits), Prefix: prefix})
	}
	return out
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
