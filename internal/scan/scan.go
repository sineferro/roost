// SPDX-License-Identifier: BSD-3-Clause

package scan

import (
	"net/netip"
	"regexp"
	"slices"
	"strings"

	"github.com/sineferro/libhootl/hwid"
	"github.com/sineferro/libhootl/redact/textform"
	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/internal/facts"
)

// annotations are the domains an OData annotation reads as, in a name such as Members@odata.count.
var annotations = []string{"odata.", "redfish.", "message."}

// redfishRoot is how every path of a Redfish service starts.
const redfishRoot = "/redfish/v1/"

// Match is one text the scan reports, at its byte offset in the string.
type Match struct {
	At   int
	Text string
}

// Found is a Match and the matcher that found it.
type Found struct {
	Match
	Matcher string
}

// The matchers a Match names.
const (
	MAC    = facts.ShapeMAC
	IPv4   = facts.ShapeIPv4
	IPv6   = facts.ShapeIPv6
	UUID   = facts.ShapeUUID
	Hex    = facts.ShapeHex
	Host   = facts.ShapeHost // a private address written against the word before it, as in a host's name
	Base64 = "base64"
	Email  = "email"
	Crypt  = "crypt" // a crypt(5) password hash
	JWT    = "jwt"
)

// matchers are the words of a report for what textform finds.
var matchers = map[textform.Kind]string{textform.MAC: MAC, textform.GUID: Hex, textform.UUID: UUID, textform.HexRun: Hex,
	textform.IPv4: IPv4, textform.IPv6: IPv6, textform.HostAddress: Host, textform.Base64: Base64, textform.Email: Email,
	textform.CryptHash: Crypt, textform.JWT: JWT}

// AfterKernelName says whether the bare MAC at i of v is in the name that the kernel gave an interface by it.
func AfterKernelName(v string, i int) bool {
	before, ok := strings.CutSuffix(v[:i], hwid.InterfacePrefix)
	return ok && (before == "" || !alnum(before[len(before)-1]))
}

func alnum(c byte) bool { return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// Text is what the residual scan reports in one string, every occurrence, in order of offset; path marks a
// Redfish path, in which base64 runs end at a slash. A tree's own exemptions, its regenerated certificates,
// are not applied.
func Text(v string, path bool) []Match {
	all := Matched(v, path)
	out := make([]Match, 0, len(all))
	for _, f := range all {
		if len(out) == 0 || out[len(out)-1] != f.Match {
			out = append(out, f.Match)
		}
	}
	return out
}

// Matched is Text with each match's matcher; a text two matchers find is given once for each.
func Matched(v string, path bool) []Found { return Except(v, path, identity.Class.Drawn) }

// Raw is Matched for input no pseudonym was written into: a text in a marked pseudonym's form is reported, as an
// original that happens to carry the marker. Reserved addresses and .invalid names, which name no one, are not.
func Raw(v string, path bool) []Found {
	return Except(v, path, func(identity.Class, string) bool { return false })
}

// Except is Matched but for the texts drawn takes for pseudonyms, in place of those in the marked form of one. Drawn is asked of
// a number's digits.
func Except(v string, path bool, drawn func(identity.Class, string) bool) []Found {
	found := textform.In(v, textform.Options{Path: path, Root: redfishRoot, Invented: func(k textform.Kind, value string) bool {
		switch k {
		case textform.MAC:
			return drawn(identity.MAC, value)
		case textform.UUID:
			return drawn(identity.UUID, value)
		case textform.GUID, textform.HexRun:
			return drawn(identity.Serial, value)
		case textform.IPv4, textform.IPv6:
			a, err := netip.ParseAddr(value)
			return err == nil && (identity.Kept(a) || identity.DrawnAddr(a))
		case textform.Email:
			local, domain, _ := strings.Cut(value, "@")
			return drawnAddress(local, domain) ||
				slices.ContainsFunc(annotations, func(p string) bool { return strings.HasPrefix(domain, p) })
		}
		return false
	}})
	out := make([]Found, len(found))
	for i, f := range found {
		out[i] = Found{Match{f.Start, v[f.Start:f.End]}, matchers[f.Kind]}
	}
	return out
}

var drawnLabel = regexp.MustCompile(`^(host|dom|user)-[0-9a-f]{8}$`)

// drawnAddress says whether an e-mail address, in lower case, is a pseudonym's: its local part and every label but the final
// "invalid" drawn forms, so an original left beside a drawn domain is still reported.
func drawnAddress(local, domain string) bool {
	labels, ok := strings.CutSuffix(domain, ".invalid")
	if !ok || !drawnLabel.MatchString(local) {
		return false
	}
	for l := range strings.SplitSeq(labels, ".") {
		if !drawnLabel.MatchString(l) {
			return false
		}
	}
	return true
}
