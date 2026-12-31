// SPDX-License-Identifier: BSD-3-Clause

package rules

import (
	"regexp"
	"strings"
	"sync"
	"unicode"

	"github.com/sineferro/libhootl/redfish/dmtf"
	"github.com/sineferro/roost/identity"
)

// Guess says how a hit was classed: by a rule of a file, or by the words of a name that no rule names.
type Guess int

const (
	// Ruled is a rule's.
	Ruled Guess = iota
	// Worded is by a name that says its value is an identifier.
	Worded
	// Placed is by a name that says its value is a place, which a component has as well as a machine.
	Placed
)

// kind is what the last words of a name say of its value.
type kind struct {
	class  identity.Class
	guess  Guess
	number bool // a number is one too
	key    bool // only a value in the form of a license key is one
}

var (
	serialKind  = kind{identity.Serial, Worded, true, false}
	nameKind    = kind{identity.Name, Worded, false, false}
	accountKind = kind{identity.Account, Worded, false, false}
	placeKind   = kind{identity.Name, Placed, false, false}
	pinKind     = kind{identity.Secret, Worded, true, false}
	licenseKind = kind{identity.Secret, Worded, false, true}
	uuidKind    = kind{identity.UUID, Worded, false, false}
	macKind     = kind{identity.MAC, Worded, false, false}
)

// kinds are the last words of the names that a vendor gives what identifies a machine, a place, a person or a site, each
// word singular.
var kinds = kindsOf(map[kind]string{
	serialKind: `serial, serial number, serial no, serial num, serial id, serial code, sn, asset tag, asset number, asset no,
		asset id, inventory tag, inventory number, property tag, service tag, service code, barcode, wwn, wwnn, wwpn, wwid,
		world wide name, world wide id, worldwide name, iqn, nqn, eui, eui64, ppin, initiator name, chassis id, engine id,
		phone, phone number, telephone, telephone number, pager, postal code, zip code, order number, contract number, latitude,
		longitude, rack id, rack number, site id, tenant id, customer id, customer number`,
	nameKind: `host, host name, node name, computer name, machine name, server name, system name, sys name, netbios name,
		dns name, fqdn, domain name, dns domain, search domain, login domain, ldap domain, ad domain, nis domain, mail domain,
		cluster name, site, site name, rack name, rack location, room name, building name, facility name, data center,
		data center name, datacenter, datacenter name, sys location, owner, owner name, contact, contact name, contact person,
		contact info, user label, asset label, tenant, tenant name, customer, customer name, company, company name, department,
		organization, organization name, email, e mail, mail address, email address, recipient, sender, dn, distinguished name,
		search base, server, server address, host address, name server, gateway, ip address, ip addr, ip, time zone name,
		timezone name, postal address, street, street address, city`,
	accountKind: `user, user name, login, login name, logon name, login user, account name, admin name, operator name`,
	placeKind:   `location, label`,
	pinKind:     `pin, pin code`,
	licenseKind: `license, licence, license code, licence code, activation code, product key, activation key, license key`,
	uuidKind:    `guid, uuid`,
	macKind:     `mac, mac address, mac addr, hw addr, hw address, hardware address`,
})

// minJoined is the fewest letters of words written as one, such as hostname, by which a longer word that ends in them is
// read as well.
const minJoined = 8

func kindsOf(tails map[kind]string) map[string]kind {
	out := map[string]kind{}
	for k, list := range tails {
		for tail := range strings.SplitSeq(list, ",") {
			words := strings.Fields(tail)
			out[strings.Join(words, " ")], out[strings.Join(words, "")] = k, k
		}
	}
	return out
}

// longest is the most words of a tail of kinds.
const longest = 3

// neutral are last words that say nothing of what the words before them name.
var neutral = map[string]bool{"value": true, "string": true, "str": true, "text": true, "list": true}

// guess is what the words of a member's name say of its value.
func guess(name string) (kind, bool) {
	if strings.ContainsAny(name, "@#") {
		return kind{}, false
	}
	words := Words(name[strings.LastIndexByte(name, '.')+1:])
	for len(words) > 1 && (neutral[words[len(words)-1]] || digitsOnly(words[len(words)-1])) {
		words = words[:len(words)-1]
	}
	if len(words) == 0 {
		return kind{}, false
	}
	last := len(words) - 1
	for _, w := range singular(words[last]) {
		words[last] = w
		for n := min(longest, len(words)); n > 0; n-- {
			if k, ok := kinds[strings.Join(words[len(words)-n:], " ")]; ok {
				return k, true
			}
		}
		for i := 1; len(w)-i >= minJoined; i++ {
			if k, ok := kinds[w[i:]]; ok {
				return k, true
			}
		}
	}
	return kind{}, false
}

// singular is a word, and what it may be the plural of.
func singular(w string) []string {
	out := []string{w}
	if one, ok := strings.CutSuffix(w, "s"); ok && len(one) > 1 {
		out = append(out, one)
	}
	if one, ok := strings.CutSuffix(w, "es"); ok && len(one) > 1 {
		out = append(out, one)
	}
	return out
}

func digitsOnly(w string) bool { return strings.Trim(w, "0123456789") == "" }

var ipVersion = regexp.MustCompile(`(?i)ipv[46]`)

// Words are the words of a name, in lower case: runs of letters or of digits, a word starting at a capital too, and capitals
// in a run being one word with a plural's s after them.
func Words(name string) []string {
	if strings.ContainsAny(name, "46") { // few names do, and the expression is most of what a name costs
		name = ipVersion.ReplaceAllString(name, "IP ")
	}
	var out []string
	rs := []rune(name)
	start := 0
	end := func(i int) {
		if i > start {
			out = append(out, strings.ToLower(string(rs[start:i])))
		}
		start = i
	}
	lower := func(i int) bool { return i < len(rs) && unicode.IsLetter(rs[i]) && !unicode.IsUpper(rs[i]) }
	for i, r := range rs {
		switch {
		case !unicode.IsLetter(r) && !unicode.IsDigit(r):
			end(i)
			start = i + 1
		case i == start:
		case unicode.IsDigit(r) != unicode.IsDigit(rs[i-1]):
			end(i)
		case unicode.IsUpper(r) && (lower(i-1) || lower(i+1) && !plural(rs, i+1)):
			end(i)
		}
	}
	end(len(rs))
	return out
}

// plural says whether the letter at i, after capitals, is the s of their plural.
func plural(rs []rune, i int) bool {
	return rs[i] == 's' && (i+1 == len(rs) || !unicode.IsLetter(rs[i+1]) || unicode.IsUpper(rs[i+1])) &&
		i > 1 && unicode.IsUpper(rs[i-2])
}

// plain are the values that are settings, whatever holds them.
var plain = map[string]bool{"true": true, "false": true, "yes": true, "no": true, "on": true, "off": true, "enable": true,
	"disable": true, "enabled": true, "disabled": true, "auto": true, "default": true, "null": true, "ok": true, "good": true,
	"bad": true, "present": true, "absent": true, "local": true, "remote": true, "dhcp": true, "static": true}

var (
	date  = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}([T ][0-9]{2}:[0-9]{2}|$)`)
	spell = regexp.MustCompile(`^(P[0-9.YMWD]*(T[0-9.HMS]+)?|[+-][0-9]{2}:[0-9]{2})$`)
	small = regexp.MustCompile(`^[-+]?(0x[0-9A-Fa-f]{1,4}|[0-9]{1,3}(\.[0-9]{1,3})?) ?(%|[A-Za-z]{1,3})?$`)
	// places are the words that make a phrase tell where a machine stands, and not where a component does.
	places = map[string]bool{"aisle": true, "building": true, "cabinet": true, "center": true, "city": true, "customer": true,
		"facility": true, "floor": true, "rack": true, "room": true, "row": true, "site": true, "street": true, "zone": true}
	// machines are the words that a number after them makes the name of a machine.
	machines = map[string]bool{"cluster": true, "host": true, "machine": true, "node": true, "server": true, "user": true}
	joining  = map[string]bool{"a": true, "an": true, "and": true, "at": true, "by": true, "for": true, "from": true, "in": true,
		"is": true, "of": true, "on": true, "or": true, "s": true, "the": true, "this": true, "to": true, "with": true}
)

// vocabularyWords are the words that the names of the DMTF vocabulary are made of, and their plurals; a letter alone is
// none.
var vocabularyWords = sync.OnceValue(func() map[string]bool {
	out := map[string]bool{}
	for name := range dmtf.Words().All() {
		for _, w := range Words(name) {
			if len(w) > 1 {
				out[w], out[w+"s"] = true, true
			}
		}
	}
	return out
})

// Setting says whether a string is no free text: empty, one of the vocabulary's words, a word every setting has, a date
// or a time, a small number or a link of the tree.
func Setting(v string) bool {
	if v == "" || plain[strings.ToLower(v)] || date.MatchString(v) || spell.MatchString(v) || small.MatchString(v) ||
		strings.HasPrefix(v, "/redfish/") {
		return true
	}
	return dmtf.Words().HasFold(v)
}

// Phrase says whether a string is made of the vocabulary's words, of those that join them and of numbers of up to three
// digits, and so tells of a component and not of a machine, a place or a person.
func Phrase(v string) bool { return phrase(v, 0) }

// Ordinary is Phrase that takes any word of up to three letters for the short name of a component's kind.
func Ordinary(v string) bool { return phrase(v, 3) }

// phrase is Phrase, with the most letters of a word that is not known.
func phrase(v string, most int) bool {
	number := strings.ContainsAny(v, "0123456789")
	if strings.ContainsFunc(v, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune(" _-/:.,'#()", r)
	}) {
		return false
	}
	known := vocabularyWords()
	for _, w := range Words(v) {
		switch {
		case digitsOnly(w):
			if len(w) > 3 {
				return false
			}
		case places[w], number && machines[w], len(w) > most && !known[w] && !joining[w]:
			return false
		}
	}
	return true
}

// spoken says whether the last of names is a property of the schemas that holds what its words say: a label of a user's,
// or the chassis of a neighbour, whose name the schemas have for a chassis of the tree too.
func spoken(names []string) bool {
	n := len(names)
	return strings.EqualFold(names[n-1], "UserLabel") ||
		n > 1 && strings.EqualFold(names[n-1], "ChassisId") && strings.HasPrefix(names[n-2], "LLDP")
}

// worded is the rule that the words of a member's name, the last of names, make for it, nil for none. A property of the
// schemas has none, but for one spoken and the label of a component: base rules it by what its schema says it holds, or it
// holds no identifier.
func worded(names ...string) *entry {
	name := names[len(names)-1]
	k, ok := guess(name)
	if !ok {
		return nil
	}
	if k.guess != Placed && dmtf.Properties().Has(name) && !spoken(names) {
		return nil
	}
	return &entry{Rule: Rule{Property: name, Action: ActionReplace, Class: string(k.class)}, name: name, kind: k}
}

// leaves says whether the rule leaves a string or number as it is: what its name's words say of it does not hold.
func (e *entry) leaves(v string, number bool) bool {
	switch {
	case e.kind.guess == Ruled:
		return false
	case number:
		return !e.kind.number || len(strings.Trim(v, "-0123456789")) > 1 || small.MatchString(v) && !strings.Contains(v, ".")
	case Setting(v):
		return true
	case e.kind.key:
		return !licenseKey.MatchString(Unpadded(v)) || !strings.ContainsAny(v, "0123456789")
	case e.kind.class == identity.Secret:
		return !digitsOnly(v)
	}
	return e.kind.guess == Placed && (strings.Contains(v, "/") || Phrase(v) ||
		e.name == "ServiceLabel" && plainPlaces(v))
}

// licenseKey is a license key as vendors write one: five groups of as many letters and digits.
var licenseKey = regexp.MustCompile(`^(?:[A-Za-z0-9]{4}(?:-[A-Za-z0-9]{4}){4}|[A-Za-z0-9]{5}(?:-[A-Za-z0-9]{5}){4}|` +
	`[A-Za-z0-9]{6}(?:-[A-Za-z0-9]{6}){4})$`)

// maxPlaces is the most places one service label names.
const maxPlaces = 4

// plainPlaces says whether a service label is a plain place, or a few with commas between.
func plainPlaces(v string) bool {
	places := strings.Split(v, ",")
	for i, p := range places {
		if i > 0 {
			p = strings.TrimPrefix(p, " ")
		}
		if !plainPlace.MatchString(p) {
			return false
		}
	}
	return len(places) <= maxPlaces
}

// plainPlace is a service label that says no more than which part of a machine it is on: one of a closed list of words for one,
// by itself or with an index, which is a number of up to two digits, or a letter and such a number set apart from the word; a
// memory slot, whose letter joins the word, and which may have its processor before it; or a slot of a riser, both numbered, and
// a number of the whole machine's after them. A longer number may be a serial's or an asset's.
var plainPlace = regexp.MustCompile(`(?i)^(?:(?:backplane|bay|board|connector|cpld|cpu|dimm|disk|drive|drive bay|drive slot|` +
	`fan|gpu|hdd|m\.2|m\.2 drive slot|m\.2 nvme drive slot|m\.2 slot|memory|mezzanine|midplane|module|nic|nvme|nvme bay|` +
	`nvme drive bay|nvme drive slot|nvme slot|ocp|ocp slot|osfp|pcie|pcie riser|pcie slot|port|power supply|psu|qsfp|riser|` +
	`riser slot|sfp|slot|socket|ssd|sxm|usb)(?:[ _-]?[0-9]{1,2}|[ _-][a-z][0-9]{1,2})?|` +
	`(?:(?:p|cpu)[0-9][ _-])?dimm[ _-]?[a-z][0-9]{1,2}|riser [0-9]{1,2} slot [0-9]{1,2}(?: \([0-9]{1,2}\))?)$`)
