// SPDX-License-Identifier: BSD-3-Clause

package e2e_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/marker"
)

// A collected secret glued to other text in a string that holds JSON is reported however the document spells it, each where
// it stands in the string, so that a waiver of one is of that one alone.
func TestGluedInEmbeddedJSON(t *testing.T) {
	t.Parallel()
	const slash, amp, quote = "aB3/xY9kQ2", "cD5&wV8mR4", `eF7"uT6nS1`
	one := `{"Note":"q` + `aB3\/xY9kQ2` + `z"}`
	for name, c := range map[string]struct {
		text string
		held []string // each secret as the text spells it
	}{
		"a slash written escaped":        {one, []string{`aB3\/xY9kQ2`}},
		"a slash written plain":          {`{"Note":"q` + slash + `z"}`, []string{slash}},
		"a letter written by its number": {`{"Note":"qcD5\u0026wV8mR4z"}`, []string{`cD5\u0026wV8mR4`}},
		"in a member's name":             {`{"qaB3\/xY9kQ2z":1}`, []string{`aB3\/xY9kQ2`}},
		"two documents deep":             {`{"N":` + quoted(`{"Note":"qeF7\"uT6nS1z"}`) + `}`, []string{`eF7\\\"uT6nS1`}},
		"two at one place of two strings": {`{"A":"qaB3\/xY9kQ2z","B":"qcD5\u0026wV8mR4z"}`,
			[]string{`aB3\/xY9kQ2`, `cD5\u0026wV8mR4`}},
	} {
		t.Run(name, func(t *testing.T) {
			out, r := sanitized(t, small(t, nil,
				jsonAt(sys, `{"Password":`+quoted(slash)+`,"Description":`+quoted(c.text)+`}`),
				jsonAt(sys+"/b", `{"Password":`+quoted(amp)+`}`), jsonAt(sys+"/c", `{"Password":`+quoted(quote)+`}`)), testKey)
			var want, got []int
			for _, h := range c.held {
				want = append(want, strings.Index(c.text, h))
			}
			for _, f := range reportOf(t, out).Findings {
				if f.Pointer != "/Description" || f.Matcher != "kept-secret" {
					t.Errorf("finding %+v, want only kept secrets of the description", f)
				}
				got = append(got, f.Offset)
			}
			slices.Sort(got)
			if r.code != 1 || !slices.Equal(got, want) {
				t.Errorf("exit %d with findings at %v, want 1 and %v", r.code, got, want)
			}
			if _, err := os.Stat(filepath.Join(out, marker.Name)); err != nil {
				t.Errorf("the output is not marked: %v", err)
			}
		})
	}
}

// Each secret glued in a metrics file is a finding of its own, at its line and its place in that line, so that a waiver of one
// leaves the output marked for the others.
func TestGluedInMetrics(t *testing.T) {
	t.Parallel()
	const first, second = "Rv7pw3secret", "Xk29plmvc77"
	lines := []string{"# HELP x of q" + first + "z", "# TYPE x gauge", "x{a=\"q" + first + "z\"} 1",
		"x{a=\"q" + second + "z\"} 1",
		"x{a=\"one\\\\two q" + first + "z\",b=\"q" + second + "z\"} 1"}
	prom := writeTemp(t, partMetrics, "# a comment, which is dropped\n"+strings.Join(lines, "\n")+"\n")
	run := func(t *testing.T, waived ...waiverLine) (ran, []reportFinding, string) {
		t.Helper()
		dir := t.TempDir()
		out, report := filepath.Join(dir, partMetrics), filepath.Join(dir, "report.json")
		args := []string{"--metrics", prom, "--metrics-out", out, "--key", keyFile(t, testKey), "--report", report,
			"--in", small(t, nil, jsonAt(sys, `{"Password":"`+first+`"}`), jsonAt(sys+"/b", `{"Password":"`+second+`"}`)),
			"--out", filepath.Join(dir, "capture")}
		if len(waived) > 0 {
			args = append(args, "--waivers", writeTemp(t, "waivers.txt", waivers(waived...)))
		}
		r := runCommand(t, args...)
		return r, reportAt(t, report).Findings, out
	}
	type place struct {
		pointer string
		offset  int
	}
	want := []place{{"/1", strings.Index(lines[0], first)}, {"/3", strings.Index(lines[2], first)},
		{"/4", strings.Index(lines[3], second)}, {"/5", strings.Index(lines[4], first)}, {"/5", strings.Index(lines[4], second)}}
	r, findings, out := run(t)
	var got []place
	var all []waiverLine
	for _, f := range findings {
		if f.File != partMetrics || f.Matcher != "kept-secret" {
			t.Errorf("finding %+v, want only kept secrets of the metrics", f)
		}
		got = append(got, place{f.Pointer, f.Offset})
		all = append(all, waiverLine{File: f.File, Pointer: f.Pointer, Offset: f.Offset, Matcher: f.Matcher, Reason: "read"})
	}
	if r.code != 1 || !slices.Equal(got, want) {
		t.Fatalf("exit %d with findings at %v, want 1 and %v", r.code, got, want)
	}
	if _, err := os.Stat(marker.Beside(out)); err != nil {
		t.Errorf("the output is not marked: %v", err)
	}
	if r, _, out := run(t, all[1:]...); r.code != 1 {
		t.Errorf("with one finding open: exit %d, want 1", r.code)
	} else if _, err := os.Stat(marker.Beside(out)); err != nil {
		t.Errorf("with one finding open the output is not marked: %v", err)
	}
	if r, _, _ := run(t, all...); r.code != 0 {
		t.Errorf("with each waived: exit %d (%s), want 0", r.code, r.stderr)
	}
}

// An original inside a longer number is reported as one glued in a string is, by the same rule, and the number is left as it
// was; a number that is an original whole is one finding.
func TestGluedInNumbers(t *testing.T) {
	t.Parallel()
	const serial, short, mac, digits = "4718205936471820", "48213579", "02:00:00:12:34:56", "8675309"
	for name, c := range map[string]struct {
		member, original string
		value            string // the JSON value that holds it
		matcher          string
		at               []int
	}{
		"a serial, a digit before it":       {"SerialNumber", serial, "9" + serial + ".5", "kept-serial", []int{1}},
		"a serial, a sign and a point":      {"SerialNumber", serial, "-" + serial + ".25", "kept-serial", []int{1}},
		"a serial, twice":                   {"SerialNumber", serial, serial + serial, "kept-serial", []int{0, 16}},
		"a serial that is the number":       {"SerialNumber", short, short, "kept-serial", []int{0}},
		"a serial, in a string's document":  {"SerialNumber", serial, quoted(`{"N":9` + serial + `}`), "kept-serial", []int{6}},
		"a MAC's digits":                    {"MACAddress", mac, "10200001234567", "kept-mac", []int{1}},
		"a secret of digits":                {"Password", digits, "1" + digits + "2", "kept-secret", []int{1}},
		"a secret too short to tell":        {"Password", "54321", "1543219", "", nil},
		"a serial too short to tell":        {"SerialNumber", short, "9" + short, "", nil},
		"a short serial, a point behind it": {"SerialNumber", short, short + ".5", "", nil},
	} {
		t.Run(name, func(t *testing.T) {
			body := `{"Reading":` + c.value + `}`
			out, r := sanitized(t, small(t, nil, jsonAt(sys, classify(c.member, c.original)), jsonAt(sys+"/b", body)), testKey)
			if got := string(bodyFor(t, out, sys+"/b")); got != body {
				t.Errorf("the body became %s, want it left as %s", got, body)
			}
			var at []int
			for _, f := range reportOf(t, out).Findings {
				if f.Pointer != "/Reading" || f.Matcher != c.matcher || strings.Contains(f.Context, c.original) {
					t.Errorf("finding %+v, want only %s of the reading, its context without the original", f, c.matcher)
				}
				if c.member == "Password" && !strings.HasSuffix(f.Context, " classed by base/Password suffix") {
					t.Errorf("the context %q does not name the rule that classed the secret", f.Context)
				}
				at = append(at, f.Offset)
			}
			slices.Sort(at)
			if marked := len(c.at) > 0; !slices.Equal(at, c.at) || (r.code == 1) != marked {
				t.Errorf("exit %d with findings at %v, want them at %v", r.code, at, c.at)
			}
		})
	}
}

// Different numbers that hold one original count as places of it, so past 64 the rest are one finding.
func TestGluedInManyNumbers(t *testing.T) {
	t.Parallel()
	const digits = "8675309"
	var list []string
	for i := range 80 {
		list = append(list, fmt.Sprintf("%d%s", i+1, digits))
	}
	out, r := sanitized(t, small(t, nil, jsonAt(sys, classify("Password", digits)),
		jsonAt(sys+"/b", `{"Reading":[`+strings.Join(list, ",")+`]}`)), testKey)
	if n := len(reportOf(t, out).Findings); r.code != 1 || n != 65 {
		t.Errorf("exit %d with %d findings, want 1 and 65", r.code, n)
	}
}

// A serial of digits, an e and digits reads as a number and is one of letters and digits all the same: glued, it is reported
// from eight characters on.
func TestGluedExponentSerial(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		serial, value string
		at            []int
	}{
		{"12345E67", `"x12345E67y"`, []int{1}},
		{"12345E67", `912345e678`, []int{1}},
		{"1234E56", `"x1234E56y"`, nil},
		{"1234E56", `91234e567`, nil},
	} {
		t.Run(c.serial+" in "+c.value, func(t *testing.T) {
			out, r := sanitized(t, small(t, nil, jsonAt(sys, classify("SerialNumber", c.serial)),
				jsonAt(sys+"/b", `{"Reading":`+c.value+`}`)), testKey)
			var at []int
			for _, f := range reportOf(t, out).Findings {
				if f.Pointer != "/Reading" || f.Matcher != "kept-serial" {
					t.Errorf("finding %+v, want only a kept serial of the reading", f)
				}
				at = append(at, f.Offset)
			}
			if !slices.Equal(at, c.at) || (r.code == 1) != (len(c.at) > 0) {
				t.Errorf("exit %d with findings at %v, want them at %v", r.code, at, c.at)
			}
		})
	}
}

// An identifier with a word joined to it goes from a free text as one that stands alone does, and what is left takes no
// finding of the run or of a verify.
func TestJoinedIdentifiers(t *testing.T) {
	t.Parallel()
	const uuid, mac, bare, wwn = "3f2a9c1e-7b4d-4e6f-9a10-2b3c4d5e6f70", "0e:11:22:a3:44:55", "0e1122a34455", "5000c500a1b2c3d4"
	for text, original := range map[string]string{
		"uuid:" + uuid: uuid, "urn:uuid:" + uuid: uuid, "GPU-" + uuid: uuid, "MDEV-" + uuid + " up": uuid, uuid + "-0": uuid,
		"nqn.2014-08.org.nvmexpress:uuid:" + uuid: uuid,
		"port enx" + bare + " up":                 bare, "vlan10-" + mac: mac, "NIC1-" + mac: mac, mac + "-eth0": mac,
		"disk naa." + wwn: wwn, "disk eui." + wwn: wwn, "disk wwn-0x" + wwn: wwn,
		"port 506b:4b03:00a1:b2c5": "506b:4b03:00a1:b2c5", "from node10.77.3.11": "10.77.3.11",
	} {
		for _, ruled := range []string{"", `,"MACAddress":"` + mac + `","UUID":"` + uuid + `","WWN":"` + wwn + `"`} {
			out, r := sanitized(t, small(t, nil, jsonAt(sys, `{"Description":`+quoted(text)+ruled+`}`)), testKey)
			body := string(bodyFor(t, out, sys))
			if r.code != 0 || strings.Contains(body, original) {
				t.Errorf("%q, ruled %q: exit %d, became %s", text, ruled, r.code, body)
			}
			if v := runCommand(t, "verify", "--in", out); v.code != 0 {
				t.Errorf("%q: verify exited %d: %s", text, v.code, v.stderr)
			}
		}
	}
}
