// SPDX-License-Identifier: BSD-3-Clause

package e2e_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/capdir"
)

const logPage = "/redfish/v1/Managers/1/LogServices/Log1/Entries"

// inline is a page of log entries with messages, none of which gives its type.
func inline(t *testing.T, messages ...string) served {
	t.Helper()
	return inlineAt(t, logPage, messages...)
}

func inlineAt(t *testing.T, url string, messages ...string) served {
	t.Helper()
	var members []map[string]string
	for _, m := range messages {
		members = append(members, map[string]string{"Message": m})
	}
	return jsonAt(url, jsonText(t, map[string]any{"Members": members}))
}

// A credential or a serial number that only the text beside it tells of goes, wherever a capture has the text, and the
// same serial number elsewhere with it.
func TestToldInCaptures(t *testing.T) {
	t.Parallel()
	in := small(t, func(c *capdir.Capture) { c.Note = "made with password=rv-Pass-4476" },
		inline(t, "login with password=rv-Pass-4471 failed", "X-Auth-Token: rvTok99aa77bb refused",
			"Drive S/N: RVB2K9Q7741 failed",
			`{"note": "pwd=rv-Pass-4472"}`, "Fan 3 went from 4100 to 4200 RPM"),
		// The password alone goes from other texts, though nothing says where it ends in the one that tells of it.
		inlineAt(t, logPage+"3", "set password=rv-Pass-4475, retry", "took rv-Pass-4475 again", "took rv-Pass-4476 again"),
		// Too plain to be looked for elsewhere, these go only where they stand.
		inlineAt(t, logPage+"2", "password=rvsesame", `{"note": "pwd=rvsesame"}`, "nested {\"a\": 1} token=rvsesame"),
		served{"/redfish/v1/Managers/1/Dump2", "secret=rvsesame\n", [][2]string{{"Content-Type", "text/plain"}}},
		jsonAt(sys, `{"Description": "holds RVB2K9Q7741"}`),
		served{"/redfish/v1/Managers/1/Dump", "secret=rv-Pass-4473\nserial=RVB2K9Q7742\n",
			[][2]string{{"Content-Type", "text/plain"}, {"X-Note", "password=rv-Pass-4474"},
				{"X-Other", "password=rvsesame"}}})
	out, r := sanitized(t, in, testKey)
	if left := remaining(t, out, r, "rv-Pass-447", "rvsesame", "rvTok99aa77bb", "RVB2K9Q774"); len(left) > 0 {
		t.Errorf("left in the output: %q", left)
	}
	// Each text body has a notice of its own: it is not JSON.
	if fs := reportOf(t, out).Findings; slices.ContainsFunc(fs, func(f reportFinding) bool { return f.Matcher != "not-json" }) {
		t.Errorf("findings %+v, want the text bodies' notices alone", fs)
	}
	body := string(bodyFor(t, out, logPage))
	for _, want := range []string{"login with password=" + redaction(19) + `"`, "Fan 3 went from 4100 to 4200 RPM"} {
		if !strings.Contains(body, want) {
			t.Errorf("the messages hold no %q: %s", want, body)
		}
	}
}

// A schema's text is public: what reads there as a password stands, though the same words of a resource go.
func TestToldInSchemas(t *testing.T) {
	t.Parallel()
	const metadata, text = "/redfish/v1/$metadata", "set password=rvsesame to log in"
	schema, page := `{"LongDescription": "`+text+`"}`, "<edmx>"+text+"</edmx>"
	out, r := sanitized(t, small(t, nil, jsonAt(shapeSchema, schema), inline(t, text),
		served{metadata, page, [][2]string{{"Content-Type", "application/xml"}}}), testKey)
	if got := string(bodyFor(t, out, shapeSchema)); got != schema {
		t.Errorf("the schema became %s", got)
	}
	if got := string(bodyFor(t, out, metadata)); got != page {
		t.Errorf("the metadata became %s", got)
	}
	if got := string(bodyFor(t, out, logPage)); strings.Contains(got, "rvsesame") {
		t.Errorf("exit %d, the log became %s", r.code, got)
	}
}

// What the run knows goes too where a vendor's log spells it by the numbers of its bytes, in a text or in an array.
func TestSpelledInBytes(t *testing.T) {
	const sn, pw = "RVB2K9Q7741", "rv-Pass-4471"
	in := small(t, nil, jsonAt(sys, `{"SerialNumber": "`+sn+`"}`),
		jsonAt("/redfish/v1/AccountService/Accounts/1", `{"Password": "`+pw+`"}`),
		jsonAt(logPage, jsonText(t, map[string]any{"Members": []any{
			map[string]any{"Message": fmt.Sprintf("FRU: % x (raw)", sn), "Data": []byte(pw)},
			map[string]any{"Raw": append([]int{0, 11}, ints(sn)...), "Other": []int{82, 86, 66, 50, 0}},
			map[string]any{"Args": strings.Fields(fmt.Sprintf("% #x", pw))},
		}})))
	out, _ := sanitized(t, in, testKey)
	want := `{"Members":[{"Data":"` + redaction(16) + `","Message":"FRU: ` + redaction(32) + ` (raw)"},` +
		`{"Other":[82,86,66,50,0],"Raw":[0` + strings.Repeat(",0", 12) + `]},` +
		`{"Args":["` + strings.TrimSuffix(strings.Repeat(redaction(4)+`","`, 12), `","`) + `"]}]}`
	if got := string(bodyFor(t, out, logPage)); got != want {
		t.Errorf("the log became %s, want %s", got, want)
	}
	if n := len(reportOf(t, out).Review); n != 2 {
		t.Errorf("%d places to review, want one for each array", n)
	}
}

// The addresses and the UUID of a capture go where a log gives them by their bytes, and become pseudonyms where it writes them.
func TestRawAddresses(t *testing.T) {
	const mac = "02:00:5e:5a:7e:91"
	in := small(t, nil, jsonAt(sys, `{"UUID": "6f1d2c3b-4a59-4687-9786-a5b4c3d2e1f0"}`),
		jsonAt(sys+"/EthernetInterfaces/1", `{"MACAddress": "`+mac+`", "IPv4Addresses": [{"Address": "10.44.17.93"}]}`),
		jsonAt(logPage, `{"Members": [{"Message": "rsp 11 02 00 5e 5a 7e 91"}, {"Data": [0, 10, 44, 17, 93]},
			{"Message": "id 3b2c1d6f 594a 8746 97 86 a5 b4 c3 d2 e1 f0"}, {"Message": "link of `+mac+` 10 up"}]}`))
	out, _ := sanitized(t, in, testKey)
	body := string(bodyFor(t, out, logPage))
	for _, want := range []string{`"rsp ` + redaction(20) + `"`, `[0, 0, 0, 0, 0]`, `"id ` + redaction(42) + `"`} {
		if !strings.Contains(body, want) {
			t.Errorf("the log holds no %s: %s", want, body)
		}
	}
	if strings.Contains(body, mac) || !strings.Contains(body, `"link of 02:00:5e:`) || !strings.Contains(body, ` 10 up"`) {
		t.Errorf("the address written out became no pseudonym: %s", body)
	}
}

func ints(s string) []int {
	var out []int
	for _, c := range []byte(s) {
		out = append(out, int(c))
	}
	return out
}

// A value that a firmware padded is known without its padding, so it goes where another text has it with none, or with other.
func TestPaddedValues(t *testing.T) {
	t.Parallel()
	const sn, pw = "RVB2K9Q7741", "rv-Pass-4471"
	for what, pad := range map[string]string{"NUL": `\u0000`, "0xFF as a character": `\u00ff`, "0xFF as no character": "\xff",
		"its replacement": `\ufffd`, "a control character": `\u0003`, "blanks and NUL": `  \u0000`} {
		pad = strings.Repeat(pad, 3)
		in := small(t, nil, jsonAt(sys, `{"SerialNumber": "`+sn+pad+`", "HostName": "`+pad+`rvhost7`+pad+`"}`),
			jsonAt("/redfish/v1/AccountService/Accounts/1", `{"Password": "`+pw+pad+`"}`),
			jsonAt(logPage, `{"Members": [{"Message": "unit `+sn+` of rvhost7 took `+pw+`."},
				{"Message": "`+pad+sn+pad+`|`+pad+pw+pad+`"}]}`))
		out, r := sanitized(t, in, testKey)
		if left := remaining(t, out, r, sn, pw, "rvhost7"); len(left) > 0 || r.code != 0 {
			t.Errorf("%s: exit %d, left: %q", what, r.code, left)
		}
		body := decoded(t, bodyFor(t, out, sys))
		g := stringAt(t, body, "/SerialNumber")
		if !strings.Contains(string(bodyFor(t, out, logPage)), "unit "+unpadded(g)+" of") {
			t.Errorf("%s: the serial number became %q, and another in the log", what, g)
		}
	}
}

// unpadded is v up to its padding.
func unpadded(v string) string {
	return strings.TrimRight(v, " \x00\x03\u00ff\ufffd")
}

// A license key in a vendor's own member is a secret, and goes from every text; the name of a license stays.
func TestLicenseKeys(t *testing.T) {
	const key = "RVKE1-RVKE2-RVKE3-RVKE4-RVKE5"
	in := small(t, nil, jsonAt(sys, `{"Oem": {"Rv": {"License": "`+key+`", "Other": {"License": "Rv Enterprise"}}}}`),
		inline(t, "feature on with "+key))
	out, r := sanitized(t, in, testKey)
	if left := remaining(t, out, r, key); len(left) > 0 || r.code != 0 {
		t.Errorf("exit %d, left: %q", r.code, left)
	}
	body := string(bodyFor(t, out, sys))
	if !strings.Contains(body, redaction(len(key))) || !strings.Contains(body, "Rv Enterprise") {
		t.Errorf("the resource became %s", body)
	}
}

// More texts than the report shows are a finding, which a waiver of its place waives; the report shows the suspicious ones first.
func TestTextsNotShown(t *testing.T) {
	t.Parallel()
	var messages []string
	for i := range 5200 {
		messages = append(messages, fmt.Sprintf("Rvfan %d went", i))
	}
	in := small(t, nil, inline(t, append(messages, "the password is rvsesame")...))
	out, r := sanitized(t, in, testKey)
	report := reportOf(t, out)
	if len(report.Findings) != 1 || r.code != 1 || !strings.Contains(r.stdout, "no rule knows what 5201 texts") {
		t.Fatalf("exit %d with %+v (%s), want one finding and the number of the texts", r.code, report.Findings, r.stdout)
	}
	f := report.Findings[0]
	if f.File != "bodies" || f.Matcher != "not-shown" || f.Kind != "notice" {
		t.Errorf("the finding is %+v", f)
	}
	if k := report.Kept; len(k) != 5001 || k[0].Text != "the password is rvsesame" || k[5000].Count != 201 {
		t.Errorf("kept has %d entries, want the password's first of 5001 and 201 counted", len(k))
	}
	w := writeTemp(t, "w.jsonl", waivers(waiverLine{File: "bodies", Matcher: "not-shown", Reason: "searched"}))
	out, r = sanitized(t, in, testKey, "--waivers", w)
	if report = reportOf(t, out); r.code != 0 || len(report.UnusedWaivers) > 0 || len(report.Kept) != 5001 {
		t.Errorf("with the waiver: exit %d, %d kept, unused %+v", r.code, len(report.Kept), report.UnusedWaivers)
	}
	if v := runVerify(t, "--in", out); v.code != 0 {
		t.Errorf("verify exits %d: %s", v.code, v.text())
	}
}

// A waiver of the texts that the report does not show covers as many suspicious ones as it says, and the finding says how many
// there are, of which field, and what to do.
func TestWaiverOfTextsNotShown(t *testing.T) {
	t.Parallel()
	var messages []string
	for i := range 5003 {
		messages = append(messages, fmt.Sprintf("Rvtest %d passed, key slot ok", i))
	}
	messages = append(messages, "password for rv changed to rvsesame") // it is shown, and takes the place of another
	in := small(t, nil, inline(t, messages...))
	for length, code := range map[int]int{0: 1, 3: 1, 4: 0} {
		w := writeTemp(t, "w.jsonl", waivers(waiverLine{File: "bodies", Matcher: "not-shown", Length: length,
			Reason: "searched"}))
		out, r := sanitized(t, in, testKey, "--waivers", w)
		f := reportOf(t, out).Findings[0]
		if r.code != code || !strings.Contains(f.Context, "4 of them of the field Message; 4 may hold a secret") ||
			!strings.Contains(f.Context, "rule file") {
			t.Errorf("a waiver of %d: exit %d, want %d, with %q", length, r.code, code, f.Context)
		}
	}
}

// A notice hides no text that the report has to tell of; an original that is still there does.
func TestNoticesHideNoTexts(t *testing.T) {
	text := served{"/redfish/v1/Managers/1/Dump", "plain\n", [][2]string{{"Content-Type", "text/plain"}}}
	const told = "password changed to rvsesame"
	shows := func(rs ...served) bool {
		out, r := sanitized(t, small(t, nil, append(rs, inline(t, told))...), testKey)
		if r.code != 1 {
			t.Errorf("exit %d, want 1", r.code)
		}
		return slices.ContainsFunc(reportOf(t, out).Kept, func(k keptEntry) bool { return k.Text == told })
	}
	if !shows(text) {
		t.Error("a text body's notice hides the message")
	}
	if shows(text, jsonAt(sys, `{"Oem": {"Rv": {"ProductKey": "rvAb99EfGh"}}}`)) {
		t.Error("the message is told beside a credential that is still there")
	}
}

// Verify finds a credential that the text beside it tells of in a tree that no sanitizer wrote, in a string of JSON too.
func TestVerifyTellsPairs(t *testing.T) {
	for _, m := range []string{"password=rv-Pass-4471", `{"note": "password=rv-Pass-4471"}`} {
		v := runVerify(t, "--in", small(t, nil, inline(t, m)))
		if v.code != 1 || !strings.Contains(v.text(), "/Members/0/Message") {
			t.Errorf("verify of %q exits %d, want 1 and the message's pointer: %s", m, v.code, v.text())
		}
	}
	text := func(body string) int {
		v := runVerify(t, "--in", small(t, nil, served{sys, body, [][2]string{{"Content-Type", "text/plain"}}}))
		return strings.Count(v.stderr, "finding in")
	}
	if with, without := text("password=rvsesame"), text("nothing of note"); with != without+1 {
		t.Errorf("a text body has %d findings with a password and %d with none", with, without)
	}
}
