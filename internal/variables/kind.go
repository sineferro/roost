// SPDX-License-Identifier: BSD-3-Clause

package variables

import (
	"fmt"
	"net/netip"
	"regexp"
	"strings"

	"github.com/sineferro/libhootl/hwid"
)

// Kind is what sort of value a variable takes.
type Kind string

// The kinds.
const (
	MAC    Kind = "mac"    // twelve hex digits in any notation
	UUID   Kind = "uuid"   // 32 hex digits in any notation
	Hex    Kind = "hex"    // as many hex digits as the stand-in has, in any notation
	IP     Kind = "ip"     // an address of the stand-in's version
	Serial Kind = "serial" // a serial number, an asset tag or the like
	Number Kind = "number" // a serial number that stands somewhere as a number of JSON
	Host   Kind = "host"   // the first label of a name, without its domain
	Words  Kind = "words"  // the name of a city or of an organisation
	Domain Kind = "domain"
	User   Kind = "user"
	DN     Kind = "dn"    // a domain as a distinguished name has it, which follows from the domain and cannot be set
	Print  Kind = "print" // the hash of a certificate, which follows from that and cannot be set
)

// Rule is what a value must be, beyond its kind.
type Rule struct {
	Min     int    `json:"min,omitzero"`
	Max     int    `json:"max,omitzero"`
	Letters string `json:"letters,omitzero"` // as between the brackets of a regular expression
}

var rules = map[Kind]Rule{
	MAC:    {},
	UUID:   {},
	Hex:    {},
	IP:     {},
	Serial: {1, 128, `A-Za-z0-9_.-`},
	Number: {1, 18, `0-9`},
	Host:   {1, 63, `A-Za-z0-9_-`},
	Words:  {1, 64, `A-Za-z0-9 .&_-`},
	Domain: {1, 190, `A-Za-z0-9_.-`},
	User:   {1, 64, `A-Za-z0-9_.-`},
	DN:     {},
	Print:  {},
}

// settable says whether a caller may give a variable of the kind a value.
func (k Kind) settable() bool { return k != Print && k != DN }

// InDN is a domain as a distinguished name has it, with sep between its parts.
func InDN(domain, sep string) string { return "dc=" + strings.ReplaceAll(domain, ".", sep+"dc=") }

func (k Kind) known() bool { _, ok := rules[k]; return ok }

// RuleOf is the rule for the values of a variable of kind k whose stand-in is value. A sign that stands in that can stand in its
// places, which another may not.
func RuleOf(k Kind, value string) Rule {
	r := rules[k]
	if r.Max > 0 {
		r.Max = max(r.Max, len(value))
	}
	for _, c := range map[Kind]string{Serial: "/+:() ", Number: "eE.-"}[k] {
		if strings.ContainsRune(value, c) {
			r.Letters = string(c) + r.Letters
		}
	}
	return r
}

// Digits are those of a value of hex digits, and "" of any other.
func (v Variable) Digits() hwid.Digits {
	if v.Kind == MAC || v.Kind == UUID || v.Kind == Hex {
		return hwid.ReadAny(v.Value)
	}
	return ""
}

// Canon is what two values that are the same have in common.
func (v Variable) Canon() string {
	if d := v.Digits(); d != "" {
		return string(d)
	}
	if a, err := netip.ParseAddr(v.Value); v.Kind == IP && err == nil {
		return a.String()
	}
	return strings.ToLower(v.Value)
}

// group says whether a MAC address is that of many cards.
func group(d hwid.Digits) bool { return len(d) > 1 && strings.IndexByte("13579bdf", d[1]) >= 0 }

// Takes refuses a value that v cannot become, and says what it takes.
func (v Variable) Takes(value string) error {
	switch v.Kind {
	case MAC:
		d := hwid.ReadAny(value)
		if len(d) != hwid.MACDigits || d.Placeholder() || group(d) && !group(v.Digits()) {
			return fmt.Errorf("%s takes the MAC address of one card, such as 02:00:5e:10:00:01", v.Name)
		}
	case UUID, Hex:
		n := len(v.Digits())
		if d := hwid.ReadAny(value); len(d) != n || d.Placeholder() {
			return fmt.Errorf("%s takes %d hex digits, with or without marks between them", v.Name, n)
		}
	case IP:
		was, _ := netip.ParseAddr(v.Value)
		now, err := netip.ParseAddr(value)
		if err != nil || now.Zone() != "" || now.Is4() != was.Is4() || now.IsUnspecified() || now.IsLoopback() {
			version := "IPv6"
			if was.Is4() {
				version = "IPv4"
			}
			return fmt.Errorf("%s takes an %s address", v.Name, version)
		}
	default:
		letters, err := regexp.Compile("^[" + v.Letters + "]*$")
		if err != nil {
			return ErrMap
		}
		if len(value) < v.Min || len(value) > v.Max || !letters.MatchString(value) ||
			v.Kind == Number && len(value) > 1 && value[0] == '0' {
			return fmt.Errorf("%s takes %d to %d of the characters %s", v.Name, v.Min, v.Max, v.Letters)
		}
		if v.Kind == Words && strings.TrimSpace(value) != value {
			return fmt.Errorf("%s takes no blank at either end", v.Name)
		}
		if v.Kind == Domain && (strings.Trim(value, ".") != value || strings.Contains(value, "..")) {
			return fmt.Errorf("%s takes a domain, such as lab.example", v.Name)
		}
	}
	return nil
}
