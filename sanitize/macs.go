// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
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

// digitsOf is v by its digits, if it is a GUID. One of decimal digits alone may be a serial number, which nobody writes in
// groups, so it is looked for as it was collected.
func digitsOf(v identity.Original) (identity.Original, bool) {
	digits := guidIn(v.Value)
	if v.Class != identity.Serial || strings.Trim(string(digits), "0123456789") == "" {
		return v, false
	}
	prefix := v.Prefix
	if strings.HasPrefix(v.Value, prefix) { // a rule's is written as v is
		prefix = string(digits[:max(0, len(hwid.Hex(prefix))+len(digits)-len(hwid.Hex(v.Value)))])
	}
	return identity.Original{Class: v.Class, Value: string(digits), Prefix: prefix}, true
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
