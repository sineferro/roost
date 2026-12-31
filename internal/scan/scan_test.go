// SPDX-License-Identifier: BSD-3-Clause

package scan_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/internal/scan"
)

// The matchers are named in the sanitize report on disk, and each kind of text has its own.
func TestMatchers(t *testing.T) {
	const run = "0123456789abcdef0123456789abcdef"
	for _, c := range []struct{ text, matcher string }{
		{"0e:11:22:33:44:55", "mac"}, {"506b:4b03:00a1:b2c5", "hex"}, {"3f2a9c1e-7b4d-4e6f-9a10-2b3c4d5e6f70", "uuid"},
		{run, "hex"}, {"10.77.3.11", "ipv4"}, {"fd00::1", "ipv6"}, {"node10.77.3.11", "host"},
		{strings.Repeat("aB3xY7zQ", 5), "base64"}, {"ops@rv.example", "email"}, {"$6$rvsalt$" + run, "crypt"},
		{"eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJydiJ9." + run, "jwt"},
	} {
		if got, want := scan.Raw(c.text, false),
			(scan.Found{Match: scan.Match{Text: c.text}, Matcher: c.matcher}); len(got) == 0 ||
			got[0] != want {
			t.Errorf("%q: %+v, want %+v", c.text, got, want)
		}
	}
}

// The name of a member with an annotation is written as an e-mail address is, and is none.
func TestAnnotationsAreNoAddresses(t *testing.T) {
	for text, want := range map[string]int{"Members@odata.count": 0, "Actions@Redfish.ActionInfo": 0,
		"Rv@Message.ExtendedInfo": 0,
		"rv@odatas.example":       1} {
		if got := scan.Raw(text, false); len(got) != want {
			t.Errorf("%q: %+v, want %d", text, got, want)
		}
	}
}

// Of a word that holds a path of the service, base64 is looked for in each segment.
func TestPathsOfTheService(t *testing.T) {
	const names = "Rv1/Chassis/RvTray2/PCIeDevices/RvCard3/Functions/1"
	if got := scan.Raw("see /redfish/v1/Systems/"+names, false); len(got) != 0 {
		t.Errorf("a path: %+v", got)
	}
	if got := scan.Raw("see "+names, false); len(got) != 1 || got[0].Matcher != scan.Base64 {
		t.Errorf("no path of the service: %+v", got)
	}
}

// A text of a class's own pseudonym form is left alone, and the same text one digit off is reported.
func TestPseudonymsAreExempt(t *testing.T) {
	const hexRun = "0123456789abcdef0123456789abcdef"
	for _, c := range []struct {
		text, matcher string
		reported      bool
	}{
		{"02:00:00:5a:12:34", scan.MAC, false}, {"02:00:00:5b:12:34", scan.MAC, true},
		{"0200.005a.1234", scan.MAC, false}, {"0200.005b.1234", scan.MAC, true},
		{"5a5a5a5a-1b2c-4d3e-8f40-0123456789ab", scan.UUID, false}, {"5a5a5a5b-1b2c-4d3e-8f40-0123456789ab", scan.UUID, true},
		{"5A5A5A5A" + hexRun[8:], scan.Hex, false}, {"5A5A5A5B" + hexRun[8:], scan.Hex, true},
		{"192.0.2.77", scan.IPv4, false}, {"198.51.100.9", scan.IPv4, false}, {"198.51.101.9", scan.IPv4, true},
		{"192.0.3.77", scan.IPv4, true}, {"2001:db8:7fff::17", scan.IPv6, false}, {"2001:db8:8000::17", scan.IPv6, true},
		{"2001:db9::17", scan.IPv6, true},
	} {
		found := false
		for _, f := range scan.Matched(c.text, false) {
			found = found || f.Matcher == c.matcher && f.Text == c.text
		}
		if found != c.reported {
			t.Errorf("%q: reported by %s is %v, want %v", c.text, c.matcher, found, c.reported)
		}
	}
}

// Raw input holds no pseudonyms yet, so a text in a marked pseudonym's form is reported; a reserved address or an
// .invalid name, which no one is known by, is still not.
func TestRawReportsMarked(t *testing.T) {
	const hexRun = "5a5a5a5a0123456789abcdef0123456789abcdef"
	for _, c := range []struct{ text, matcher string }{
		{"0e:11:22:5a:44:55", scan.MAC}, {"0e-11-22-5a-44-55", scan.MAC}, {"0e11.225a.4455", scan.MAC},
		{"0E11225A4455", scan.MAC}, {"MAC: 0E11225A4455", scan.MAC},
		{"5a5a5a5a-1b2c-4d3e-8f40-0123456789ab", scan.UUID}, {hexRun, scan.Hex},
		{hexRun + "+Zz9", scan.Base64},
	} {
		if !slices.ContainsFunc(scan.Raw(c.text, false), func(f scan.Found) bool { return f.Matcher == c.matcher }) {
			t.Errorf("Raw(%q) does not report it by %s", c.text, c.matcher)
		}
		if slices.ContainsFunc(scan.Matched(c.text, false), func(f scan.Found) bool { return f.Matcher == c.matcher }) {
			t.Errorf("Matched(%q) reports it by %s, a pseudonym's form", c.text, c.matcher)
		}
	}
	for _, v := range []string{"192.0.2.77", "198.51.100.9", "2001:db8:7fff::17", "user-0a1b2c3d@dom-4e5f6a7b.invalid"} {
		if got := scan.Raw(v, false); len(got) > 0 {
			t.Errorf("Raw(%q) = %+v, want nothing", v, got)
		}
	}
}

// A GUID that a run wrote is one in every spelling, and says nothing of another.
func TestExceptAGUID(t *testing.T) {
	drawn := func(c identity.Class, d string) bool { return c == identity.Serial && d == "9c63c0fe014fab2b" }
	for _, v := range []string{"9C63:C0FE:014F:AB2B", "9c:63:c0:fe:01:4f:ab:2b", "9C-63-C0-FE-01-4F-AB-2B",
		"eui.9C63C0FE014FAB2B"} {
		if got := scan.Except("port "+v, false, drawn); len(got) != 0 {
			t.Errorf("%s, which the run wrote, is a finding: %+v", v, got)
		}
		other := strings.NewReplacer("2B", "2C", "2b", "2c").Replace(v)
		if got := scan.Except("port "+other, false, drawn); len(got) != 1 || got[0].Matcher != scan.Hex {
			t.Errorf("%s: findings %+v, want one", other, got)
		}
	}
}
