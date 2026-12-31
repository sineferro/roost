// SPDX-License-Identifier: BSD-3-Clause

package sanitize

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/internal/rules"
)

// textPlan is the plan of a few planted originals, one of each class a body that is not JSON is swept for.
// wordSecret is a secret of textPlan that is an ordinary word.
const wordSecret = "Operator"

func textPlan(t testing.TB) *plan {
	t.Helper()
	base, err := rules.Embedded("base")
	if err != nil {
		t.Fatal(err)
	}
	list := []identity.Original{{Class: identity.Serial, Value: "S-PLANTED-0001"},
		{Class: identity.MAC, Value: "02:00:00:A1:B2:C3"},
		{Class: identity.IP, Value: "203.0.113.17"}, {Class: identity.Name, Value: "plantedhost.example"},
		{Class: identity.Secret, Value: "planted-community"}, {Class: identity.Session, Value: "PLANTEDSESSION01"},
		{Class: identity.Serial, Value: "/planted?k=<redacted:9>"}, {Class: identity.Secret, Value: wordSecret}}
	word := func(o identity.Original) bool {
		return o == identity.Original{Class: identity.Secret, Value: wordSecret}
	}
	p, err := buildPlan(draft{key: []byte("0123456789abcdef0123456789abcdef"), list: list, set: baseSet(t, base),
		members: names{all: map[string]bool{}, word: word}, room: maxValueBytes})
	if err != nil {
		t.Fatal(err)
	}
	p.sw.logins = newLogins([]byte("0123456789abcdef0123456789abcdef"), nil)
	return p
}

// classSamples is a value of each class that draws.
var classSamples = map[identity.Class]string{
	identity.Serial: "S-PLANTED-0001", identity.UUID: "5f1a6c3e-9b2d-4e7f-8a01-c2d3e4f5a6b7",
	identity.MAC: "02:00:00:A1:B2:C3", identity.IP: "203.0.113.17", identity.Name: "plantedhost.example",
	identity.Account: "planted-operator", identity.Freetext: "planted words", identity.Timestamp: "2026-03-14T15:09:26Z",
	identity.Session: "PLANTEDSESSION01", identity.Secret: "planted-community",
	identity.Cert: "-----BEGIN CERTIFICATE-----\n" +
		"MIHoMIGboAMCAQICAQEwBQYDK2VwMB4xHDAaBgNVBAMTE2JtYy1wbGFudGVkLmV4\n" +
		"YW1wbGUwHhcNMjYwMTAxMDAwMDAwWhcNMzYwMTAxMDAwMDAwWjAeMRwwGgYDVQQD\n" +
		"ExNibWMtcGxhbnRlZC5leGFtcGxlMCowBQYDK2VwAyEAKQO0pG2frBeDtNvjvjRg\n" +
		"G/cGcbO1rshGtz9NvqKpergwBQYDK2VwA0EAUUpsrZSs/IemKnpiRSLR3pnVsRmJ\n" +
		"zqEyH60ZIvUlM0g42QLnUPqHC21MeFXVWsO+V0dADN6l0PYL2tHS2TKJAQ==\n" +
		"-----END CERTIFICATE-----\n",
}

// Each class the table lists has a sweep form and a printing rule, and the maps hold no class it does not list. Each
// is swept, but free text, which stands in other values, and the times, which are found by their form.
func TestPlanSweepsEveryClass(t *testing.T) {
	base, err := rules.Embedded("base")
	if err != nil {
		t.Fatal(err)
	}
	if n := len(identity.Classes()); len(sweeps) != n || len(printedKept) != n {
		t.Errorf("%d sweep forms and %d printing rules for %d classes", len(sweeps), len(printedKept), n)
	}
	for _, c := range identity.Classes() {
		v, ok := classSamples[c]
		if !ok {
			t.Fatalf("no sample of class %s", c)
		}
		p, err := buildPlan(draft{key: []byte("0123456789abcdef0123456789abcdef"),
			list: []identity.Original{{Class: c, Value: v}},
			opts: identity.Options{TimeShift: 36 * time.Hour}, set: baseSet(t, base), members: names{all: map[string]bool{}},
			room: maxValueBytes, times: newMoments(36 * time.Hour)})
		if err != nil {
			t.Fatalf("%s: %v", c, err)
		}
		if _, ok := sweeps[c]; !ok {
			t.Errorf("class %s has no sweep form", c)
		}
		if _, ok := printedKept[c]; !ok {
			t.Errorf("class %s is not decided on for printing", c)
		}
		swept := slices.ContainsFunc(p.sw.known, func(o sought) bool { return o.class == c })
		if swept == (c == identity.Freetext || c == identity.Timestamp) {
			t.Errorf("a plan of one %s original looks for its class: %v", c, swept)
		}
	}
}

// A name that is a URL is swept whole and gives its host's pseudonym, and neither its scheme nor a www is a name.
func TestPlanReadsURLNames(t *testing.T) {
	base, err := rules.Embedded("base")
	if err != nil {
		t.Fatal(err)
	}
	name := func(v string) identity.Original { return identity.Original{Class: identity.Name, Value: v} }
	p, err := buildPlan(draft{key: []byte("0123456789abcdef0123456789abcdef"), set: baseSet(t, base), room: maxValueBytes,
		list: []identity.Original{name("http://www.rvcorp.example/sink"), name("www.rvcorp.example"),
			name("https://rvevents:81/x")},
		members: names{all: map[string]bool{}}})
	if err != nil {
		t.Fatal(err)
	}
	host := p.sw.str("www.rvcorp.example")
	if !identity.Name.Drawn(host) {
		t.Fatalf("the host became %q", host)
	}
	for in, want := range map[string]string{
		"http://www.rvcorp.example/sink":               host,
		"see http://www.rvcorp.example/other":          "see http://" + host + "/other",
		"Copyright 2026 DMTF. See http://www.dmtf.org": "Copyright 2026 DMTF. See http://www.dmtf.org",
		"at https://rvother.example":                   "at https://rvother.example",
	} {
		if got := p.sw.str(in); got != want {
			t.Errorf("%q became %q, want %q", in, got, want)
		}
	}
}

// A domain that is known is found in a distinguished name too, whichever of its labels are there, and any other stays.
func TestPlanReadsDomainsInNames(t *testing.T) {
	base, err := rules.Embedded("base")
	if err != nil {
		t.Fatal(err)
	}
	p, err := buildPlan(draft{key: []byte("0123456789abcdef0123456789abcdef"), set: baseSet(t, base), room: maxValueBytes,
		list: []identity.Original{{Class: identity.Name, Value: "bmc7.lab.rvcorp.test"}, {Class: identity.Name,
			Value: "rvsite.test"}, {Class: identity.Name, Value: "ntp.dmtf.org"}},
		members: names{all: map[string]bool{}}})
	if err != nil {
		t.Fatal(err)
	}
	inDN := func(domain, sep string) string { return "dc=" + strings.ReplaceAll(p.sw.str(domain), ".", sep+"dc=") }
	for in, want := range map[string]string{
		"login of CN=svc,OU=IT,dc=lab,dc=rvcorp,dc=test failed": "login of CN=svc,OU=IT," + inDN("lab.rvcorp.test", ",") +
			" failed",
		"ou=it,dc=rvcorp,dc=test":      "ou=it," + inDN("rvcorp.test", ","),
		"ou=it, dc=rvcorp, dc=test":    "ou=it, " + inDN("rvcorp.test", ", "),
		"dc=rvsite,dc=test":            inDN("rvsite.test", ","),
		"DC=RVCORP,DC=TEST":            strings.ToUpper(inDN("rvcorp.test", ",")),
		"cn=svc,dc=other,dc=test":      "cn=svc,dc=other,dc=test",
		"dc=dmtf,dc=org":               "dc=dmtf,dc=org",
		"dc=rvcorp of 12 V, dc=test 2": "dc=rvcorp of 12 V, dc=test 2",
	} {
		if got := p.sw.str(in); got != want {
			t.Errorf("%q became %q, want %q", in, got, want)
		}
	}
	if got := p.sw.str("OU=IT,DC=lab,DC=rvcorp,DC=test"); strings.Contains(got, "rvcorp") || !strings.HasPrefix(got, "OU=IT,") {
		t.Errorf("one with its types in upper case became %q", got)
	}
}

// FuzzSweepText holds what the sweep of a body that is not JSON keeps: a text of which nothing is told comes back as it was, what
// is told lies in it, a word that is a secret stays and is listed, and once swept no original is left but in a pseudonym or told.
func FuzzSweepText(f *testing.F) {
	for _, s := range []string{"", "plain text", "serial S-PLANTED-0001 on plantedhost.example at 203.0.113.17",
		"/x/S-PLANTED-0001%2F02%3A00%3A00%3AA1%3AB2%3AC3?q=plantedhost.example+203.0.113.17",
		"0200.00a1.b2c3 020000A1B2C3 02-00-00-a1-b2-c3 xS-PLANTED-0001 203.0.113.17.5", "planted-community%20",
		"<html>PLANTEDSESSION01</html>", "%%%2", "S-PLANTED-00%301", "x /planted?k=RVSER0001 y", "/planted?k=<redacted:9>",
		"Operator", "OPERATOR", "%4Fperator", "set to operator now", "/redfish/v1/Operator/x?o=Operator",
		"T3BlcmF0b3I=", "pw T3BlcmF0b3I= set", "got https://h.example/fw.bin, password Operator", "/var/log: Operator in",
		"nfs://h/x/Operator/y.iso", "/a/Operator#Operator", "/a/x.Operator/b", "see /a/Operator then Operator",
		"/a/Operator<b", "/a/Operator.bin", "got https://h/a then x/Operator", "/a?o=/b/Operator", "/a?/b/Operator",
		"/a#?/b/Operator", "https://Operator/x", "https://h.example/a\tOperator/b",
		"/x/planted?k=RVSER0001", "//:0\"@"} {
		f.Add(s)
	}
	p := textPlan(f)
	f.Fuzz(func(t *testing.T, text string) {
		if len(text) > 4096 {
			return
		}
		r := p.sw.sweep(text, false)
		if len(r.found) == 0 && r.redacted == 0 && r.text != text {
			t.Fatalf("%q became %q, and nothing is told", text, r.text)
		}
		for _, sp := range append(r.spans(), [2]int{len(r.text), len(r.text)}) {
			if sp[0] < 0 || sp[1] < sp[0] || sp[1] > len(r.text) {
				t.Fatalf("%q became %q, with nothing at %v", text, r.text, sp)
			}
		}
		if strings.EqualFold(text, wordSecret) && (r.text != text || !r.word) {
			t.Fatalf("%q, the word whole, became %q, listed %v", text, r.text, r.word)
		}
		for _, l := range p.sw.found(r.text) {
			told := slices.ContainsFunc(r.places, func(k leftover) bool { return k.at == l.at })
			if !told && !overlaps(r.spans(), l.at, l.at+1) {
				t.Fatalf("%q became %q, which still holds %q, unreported", text, r.text, l.text)
			}
		}
	})
}

// A word that is a secret stays, and is listed for review, but where a name says that it is one.
func TestWordSecretStays(t *testing.T) {
	p := textPlan(t)
	for in, want := range map[string]string{
		"set to Operator now": "set to Operator now", "/x/Operator/y": "/x/Operator/y",
		"password=Operator":         "password=<redacted:8>",
		"see http://a:Operator@h/x": "see http://<redacted:1>:<redacted:8>@h/x",
	} {
		if got := p.sw.sweep(in, false); got.text != want || !got.word && want == in || len(got.places) != 0 {
			t.Errorf("%q became %q, listed %v, with %+v left; want %q", in, got.text, got.word, got.places, want)
		}
	}
}

// What a sweep tells of a place leads back to the original, and says how it was written there.
func TestSweptPlaces(t *testing.T) {
	p := textPlan(t)
	r := p.sw.sweep("on 0200.00a1.b2c3, x%20S-PLANTED-0001 "+in64("at 02:00:00:a1:b2:c3 now"), false)
	if len(r.found) != 3 {
		t.Fatalf("found %+v", r.found)
	}
	for i, want := range []struct {
		class    identity.Class
		notation string
		packed   bool
	}{{identity.MAC, "0000.0000.0000", false}, {identity.Serial, "", false}, {identity.MAC, "00:00:00:00:00:00", true}} {
		f := r.found[i]
		if o := p.sw.known[f.Value]; o.class != want.class || f.Form.Notation != want.notation || (f.In != nil) != want.packed {
			t.Errorf("place %d is of a %s, %+v, want %+v", i, o.class, f, want)
		}
	}
	if sp := r.spans(); len(sp) != 3 || !strings.HasPrefix(r.text[sp[1][0]:], p.drawn[0]) || sp[2][1] != len(r.text) {
		t.Errorf("of %q the places are %v", r.text, sp)
	}
}

// FuzzCoding fuzzes the bytes of a coded body: whatever they are, reading never panics, a body that is read and
// left as it is writes back unchanged, and a content written again reads back as itself.
func FuzzCoding(f *testing.F) {
	doc := []byte(`{"Oem": {"Rv": {"Note": "unit RVSER24201"}}}`)
	coded := func(w io.WriteCloser, b *bytes.Buffer) []byte {
		_, _ = w.Write(doc)
		_ = w.Close()
		return b.Bytes()
	}
	var g, z, d, m bytes.Buffer
	gz := coded(gzip.NewWriter(&g), &g)
	marked := append([]byte(bom), doc...)
	mz := gzip.NewWriter(&m)
	_, _ = mz.Write(marked)
	_ = mz.Close()
	seeds := [][]byte{gz, coded(zlib.NewWriter(&z), &z), coded(must(flate.NewWriter(&d, flate.BestSpeed)), &d), doc, nil,
		gz[:len(gz)-6], append(bytes.Clone(gz), 0), m.Bytes(), marked}
	for _, s := range seeds {
		f.Add(s, true)
		f.Add(s, false)
	}
	f.Fuzz(func(t *testing.T, data []byte, isGzip bool) {
		coding := "deflate"
		if isGzip {
			coding = "gzip"
		}
		headers := [][2]string{{"Content-Encoding", coding}}
		open := func(data []byte) opened {
			b := newBudget()
			first := b.first(0, headers, data)
			if again := b.open(0, headers, data); again.opaque != first.opaque || !bytes.Equal(again.plain, first.plain) {
				t.Fatal("a body reads otherwise after the first pass")
			}
			return b.open(0, headers, data)
		}
		o := open(data)
		if o.opaque {
			if !bytes.Equal(o.plain, data) {
				t.Fatal("a body that is not read changed")
			}
			return
		}
		if !o.dirty && !bytes.Equal(o.out(data, o.plain), data) {
			t.Fatal("a body read and left as it was changed")
		}
		if o.coding == "" {
			return // an empty body holds no stream
		}
		content := append(bytes.Clone(o.plain), ' ')
		if again := open(o.out(data, content)); again.opaque || !bytes.Equal(again.plain, content) {
			t.Fatal("a body written again does not read back as its content")
		} else if again.bom != o.bom {
			t.Fatal("a body written again lost or gained its mark")
		}
	})
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// baseSet is the set of the one rule file.
func baseSet(t testing.TB, base rules.File) *rules.Set {
	t.Helper()
	s, err := rules.New(base)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// A word that the capture has stays where it is all of a string or a segment of a path, and is told of elsewhere in a text that
// is not rewritten.
func TestFoundWords(t *testing.T) {
	s := &sweeper{}
	s.secret("Rvmode", true, nil)
	if err := s.build(); err != nil {
		t.Fatal(err)
	}
	for text, want := range map[string]int{"Rvmode": 0, "%52vmode": 0, "/x/Rvmode/y": 0, "X-Rvmode": 1} {
		if got := s.found(text); len(got) != want {
			t.Errorf("%q: found %+v, want %d", text, got, want)
		}
		if got := s.kept(text); len(got) != 0 {
			t.Errorf("%q, which is kept: found %+v", text, got)
		}
	}
	for text, want := range map[string]string{"Rvmode": "Rvmode", "/x/Rvmode/y": "/x/Rvmode/y",
		"in Rvmode now": "in <redacted:6> now", in64("is Rvmode set"): in64("is <redacted:6> set")} {
		if got := s.sweep(text, false); got.text != want || len(got.places) != 0 || got.word != (text == want) {
			t.Errorf("%q became %q, listed %v, with %+v left; want %q", text, got.text, got.word, got.places, want)
		}
	}
}
