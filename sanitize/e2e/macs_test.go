// SPDX-License-Identifier: BSD-3-Clause

package e2e_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/sineferro/libhootl/hwid"
	"github.com/sineferro/roost/format/capdir"
	"github.com/sineferro/roost/identity"
	"github.com/sineferro/roost/internal/record"
	"github.com/sineferro/roost/program/exit"
	"github.com/sineferro/roost/testing/testkit"
)

// An original whose fourth octet is a pseudonym's, and what finds a pseudonym that a run wrote for one of these tests.
const markedOriginal = "0e:11:22:5a:44:5f"

var writtenMAC = regexp.MustCompile(`(?i)0e:11:22:5a:[0-9a-f]{2}:[0-9a-f]{2}|00:00:5e:5a:[0-9a-f]{2}:[0-9a-f]{2}`)

// putBack writes the original over the first pseudonym in the file.
func putBack(t *testing.T, file string) {
	t.Helper()
	data := readFile(t, file)
	at := writtenMAC.FindIndex(data)
	if at == nil {
		t.Fatalf("%s holds no pseudonym: %s", file, data)
	}
	writtenFile(t, file, bytes.Join([][]byte{data[:at[0]], data[at[1]:]}, []byte(markedOriginal)))
}

// Verify tells an address that a run did not write from the run's pseudonyms by the report's list of them, whatever its fourth
// octet; with no list it says that it cannot, and finds nothing for that.
func TestVerifyKnowsThePseudonyms(t *testing.T) {
	t.Parallel()
	note := func(c *capdir.Capture) { c.Note = "nic 0e:11:22:a3:44:55" }
	const unlisted = "lists the MAC pseudonyms written, so nothing says"
	for name, c := range map[string]struct{ in, file string }{
		"a capture": {small(t, note, jsonAt(sys, `{"MACAddress": "0e:11:22:a3:44:55"}`)), "capture.json"},
		"IPMI dumps": {ipmiDir(t, map[string]string{"lan-print": "MAC Address             : 0e:11:22:a3:44:55\n"}),
			"lan-print"},
		"in-band output": {inbandDir(t), "lshw.json"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out, r := sanitized(t, c.in, testKey)
			if v := runVerify(t, "--in", out); r.code != 0 || v.code != 0 || v.stderr != "" {
				t.Fatalf("sanitize exited %d (%s), verify %d (%s); want both clean", r.code, r.stderr, v.code, v.stderr)
			}
			putBack(t, filepath.Join(out, c.file))
			if v := runVerify(t, "--in", out); v.code != 1 || strings.Count(v.stderr, "finding in") != 1 ||
				!strings.Contains(v.stderr, c.file) || strings.Contains(v.stderr, unlisted) {
				t.Errorf("an original put back: exit %d (%s); want 1 and it alone", v.code, v.stderr)
			}
			report := defaultReport(out)
			writtenFile(t, report, bytes.Replace(readFile(t, report), []byte(`"macs"`), []byte(`"older"`), 1))
			if v := runVerify(t, "--in", out); v.code != 0 || !strings.Contains(v.stderr, unlisted) {
				t.Errorf("a report with no list: exit %d (%s); want 0 and that nothing tells the two apart", v.code, v.stderr)
			}
			testkit.Must(t, os.Remove(report))
			if v := runVerify(t, "--in", out); v.code != 0 || !strings.Contains(v.stderr, unlisted) ||
				!strings.Contains(v.stderr, "cannot vouch") {
				t.Errorf("no report: exit %d (%s); want 0 and that nothing tells the two apart", v.code, v.stderr)
			}
		})
	}
}

// A trace without its stamp is vouched for by nothing: its verify says so, and takes an address for a pseudonym only when the
// report beside it lists it.
func TestVerifyOfATraceWithoutItsStamp(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		stamped, reported, original bool
		guids                       string // the name of the report's list of them
		code                        int
	}{
		"as the run left it": {true, true, false, "guids", 0}, "its report elsewhere": {true, false, false, "guids", 0},
		"its stamp gone": {false, true, false, "guids", 0},
		"its stamp gone and an original put back":       {false, true, true, "guids", 1},
		"its stamp and its report gone":                 {false, false, false, "guids", 1},
		"a GUID that a run of before the list let pass": {true, true, false, "older", 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, out, _ := handled(t, []handLine{get("/redfish/v1", 200, jsonType,
				`{"MACAddress": "0e:11:22:a3:44:55", "NodeGUID": "0200:5e03:00a1:b2c3"}`, "X-Rv",
				"nic 0e:11:22:a3:44:55")})
			if r.code != 0 {
				t.Fatalf("exit %d (%s)", r.code, r.stderr)
			}
			file := filepath.Join(out, "trace.jsonl")
			if !c.stamped {
				stamp := regexp.MustCompile(`,"sanitized":\{[^\n]*\}\}\n`)
				writtenFile(t, file, stamp.ReplaceAll(readFile(t, file), []byte("}\n")))
			}
			if c.original {
				putBack(t, file)
			}
			if c.reported {
				report := readFile(t, filepath.Join(filepath.Dir(out), "report.json"))
				writtenFile(t, defaultReport(out), bytes.Replace(report, []byte(`"guids"`), []byte(strconv.Quote(c.guids)), 1))
			}
			var stderr bytes.Buffer
			code := exit.Code(record.Verify(t.Context(), record.Env{Stdout: &stderr, Stderr: &stderr}, nil, []string{out}))
			said := stderr.String()
			if code != c.code || strings.Contains(said, "cannot vouch") == c.stamped ||
				hasMarker(out) == (c.stamped && c.code == 0) {
				t.Errorf("exit %d (%s), marker %v; want %d", code, said, hasMarker(out), c.code)
			}
			if c.original && strings.Count(said, "mac finding in") != 1 {
				t.Errorf("said %q, want the one address that no run wrote", said)
			}
		})
	}
}

// A GUID's pseudonym has no form of its own, so verify tells it from an original by the report's list alone: with none, each in
// groups or in pairs is a finding.
func TestVerifyKnowsTheGUIDs(t *testing.T) {
	t.Parallel()
	const told = "a GUID, which the report would tell from an original"
	for name, spelling := range map[string]string{"in groups": "0200:5e03:00a1:b2c3", "in pairs": "02-00-5E-03-00-A1-B2-C3"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out, r := sanitized(t, small(t, func(c *capdir.Capture) { c.Note = "port " + spelling },
				jsonAt(sys, `{"NodeGUID": "`+spelling+`"}`)), testKey)
			if v := runVerify(t, "--in", out); r.code != 0 || v.code != 0 || v.stderr != "" {
				t.Fatalf("sanitize exited %d (%s), verify %d (%s); want both clean", r.code, r.stderr, v.code, v.stderr)
			}
			if got := reportOf(t, out).Report; got != 3 {
				t.Errorf("the report is of version %d, want 3, as a verify of before the list would find the pseudonym", got)
			}
			report := defaultReport(out)
			whole := readFile(t, report)
			testkit.Must(t, os.Remove(report))
			if v := runVerify(t, "--in", out); v.code != 1 || strings.Count(v.stderr, told) != 2 ||
				strings.Contains(v.stderr, "addresses in the form of one") {
				t.Errorf("no report: exit %d (%s); want 1, and of both places that the report would tell, as of no address",
					v.code, v.stderr)
			}
			note := filepath.Join(out, "capture.json")
			guid := stringAt(t, decoded(t, bodyFor(t, out, sys)), "/NodeGUID")
			writtenFile(t, note, []byte(replaceOnce(t, string(readFile(t, note)), "port "+guid,
				"port "+hwid.Digits("02005e0300d4e5f6").WriteAs(spelling))))
			// The report as the run left it, and then its list under a name that this build does not know.
			for list, want := range map[string]int{`"guids"`: 1, `"older"`: 2} {
				writtenFile(t, report, bytes.Replace(whole, []byte(`"guids"`), []byte(list), 1))
				if v := runVerify(t, "--in", out); v.code != 1 || strings.Count(v.stderr, "finding in") != want ||
					strings.Contains(v.stderr, told) {
					t.Errorf("an original under a report with %s: exit %d (%s); want 1 and %d found", list, v.code, v.stderr,
						want)
				}
			}
		})
	}
}

// A report has the version that an earlier release refuses only where that release would find a pseudonym by its form: any other
// output still verifies with it.
func TestReportVersionOfGUIDs(t *testing.T) {
	t.Parallel()
	const row, groups = `{"NodeGUID": "02005e0300a1b2c3"}`, `{"NodeGUID": "0200:5e03:00a1:b2c3"}`
	for name, c := range map[string]struct {
		captured, traced string // empty for a run without one
		want             int
	}{
		"a capture of it in a row":      {row, "", 2},
		"a trace of it in groups":       {"", groups, 3},
		"in a row in both":              {row, row, 2},
		"in groups in the trace alone":  {row, groups, 3},
		"in groups in the capture only": {groups, row, 3},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			report := filepath.Join(dir, "report.json")
			args := []string{"--key", keyFile(t, testKey), "--report", report}
			if c.captured != "" {
				args = append(args, "--in", small(t, nil, jsonAt(sys, c.captured)), "--out", filepath.Join(dir, "capture"))
			}
			if c.traced != "" {
				args = append(args, "--trace", handTrace(t, handHost, []handLine{get(sys, 200, jsonType, c.traced)}, "", nil),
					"--trace-out", filepath.Join(dir, "trace"))
			}
			if r := runTraced(t, args...); r.code != 0 {
				t.Fatalf("exit %d (%s)", r.code, r.stderr)
			}
			var got wantReport
			testkit.Must(t, json.Unmarshal(readFile(t, report), &got))
			if got.Report != c.want {
				t.Errorf("the report is of version %d, want %d", got.Report, c.want)
			}
		})
	}
}

// The pseudonym of a serial number that is no GUID may look like one. The number is replaced in another case all the same.
func TestSerialDrawnAsAGUID(t *testing.T) {
	t.Parallel()
	const serial, looks = "SYN4100000166299", "aec4822713499424"
	out, r := sanitized(t, small(t, nil, jsonAt(sys,
		`{"SerialNumber": "`+serial+`", "Description": "unit `+strings.ToLower(serial)+` up"}`)), testKey)
	body := decoded(t, bodyFor(t, out, sys))
	if own := stringAt(t, body, "/SerialNumber"); r.code != 0 || own != strings.ToUpper(looks) {
		t.Fatalf("exit %d (%s), and the number became %q; want %q, which the test needs", r.code, r.stderr, own, looks)
	}
	if got := stringAt(t, body, "/Description"); got != "unit "+looks+" up" {
		t.Errorf("in lower case it became %q, want %q in its place", got, looks)
	}
}

// A GUID made from a MAC address leaves no trace of either, and has one pseudonym in every spelling, made from the address's. So
// a capture that shows both, one that shows the GUID alone and a listing of the same machine agree on it.
func TestGUIDOfAMAC(t *testing.T) {
	t.Parallel()
	in := small(t, nil, jsonAt(sys, `{"PartNumber": "SYN-100-0001", `+
		`"MACAddress": "02:00:5e:a1:b2:c3", "Ethernet": `+
		`{"PermanentMACAddress": "02-00-5E-A1-B2-C3"}, "InfiniBand": {"PortGUID": "02005e0300a1b2c3", `+
		`"PermanentPortGUID": "0x02005e0300a1b2c3", "NodeGUID": "02005E0300A1B2C3", "SystemGUID": "0200:5e03:00a1:b2c3", `+
		`"PermanentNodeGUID": "02:00:5e:03:00:a1:b2:c3", "PermanentSystemGUID": "0200-5E03-00A1-B2C3"}, `+
		`"Description": "port 0200:5e03:00a1:b2c3 up"}`))
	out, r := sanitized(t, in, testKey)
	listed, l := sanitized(t, ipmiDir(t, map[string]string{
		"sys-devices": "/sys/devices/pci0000:00/0000:00:01.0/0000:01:00.0/net/enx02005ea1b2c3\n",
		"lspci-vvv": "01:00.0 Ethernet controller [0200]: Example Adapter [1234:7000]\n" +
			"\tCapabilities: [140 v1] Device Serial Number 02-00-5e-03-00-a1-b2-c3\n",
		"lshw.json": `{"id": "x", "children": [{"id": "network", "serial": "02:00:5e:a1:b2:c3"}]}`}), testKey)
	alone, a := sanitized(t, small(t, nil, jsonAt(sys, `{"NodeGUID": "0200:5e03:00a1:b2c3"}`)), testKey)
	if r.code != 0 || l.code != 0 || a.code != 0 {
		t.Fatalf("exits %d (%s), %d (%s) and %d (%s), want all 0", r.code, r.stderr, l.code, l.stderr, a.code, a.stderr)
	}
	digits := strings.NewReplacer(":", "", "-", "")
	left := func(name string, data []byte) {
		if s := digits.Replace(strings.ToLower(string(data))); strings.Contains(s, "a1b2") || strings.Contains(s, "b2c3") {
			t.Errorf("%s holds digits of the address: %s", name, data)
		}
	}
	body := bodyFor(t, out, sys)
	left("the capture", body)
	files := outputFiles(t, listed)
	for name, data := range files {
		left(name, data)
	}
	shown := func(pointer string) string { return stringAt(t, decoded(t, body), pointer) }

	mac, guid := hwid.Read(shown("/MACAddress")), hwid.Digits(shown("/InfiniBand/PortGUID"))
	if permanent := hwid.Read(shown("/Ethernet/PermanentMACAddress")); permanent != mac {
		t.Errorf("one address became %s and %s", mac, permanent)
	}
	if guid != mac[:6]+"0300"+mac[6:] {
		t.Errorf("the GUID became %s, want one made from %s, as the address became", guid, mac)
	}
	if got := stringAt(t, decoded(t, bodyFor(t, alone, sys)), "/NodeGUID"); hwid.Read(got) != guid {
		t.Errorf("in a capture that lacks the address the GUID became %s, want the digits %s", got, guid)
	}
	for _, dir := range []string{out, alone} {
		if v := runVerify(t, "--in", dir); v.code != 0 || v.stderr != "" {
			t.Errorf("verify exits %d (%s), want 0", v.code, v.stderr)
		}
	}
	for member, spelling := range map[string]string{"PermanentPortGUID": "0x02005e0300a1b2c3", "NodeGUID": "02005E0300A1B2C3",
		"SystemGUID": "0200:5e03:00a1:b2c3", "PermanentNodeGUID": "02:00:5e:03:00:a1:b2:c3",
		"PermanentSystemGUID": "0200-5E03-00A1-B2C3"} {
		if got, want := shown("/InfiniBand/"+member), guid.WriteAs(spelling); got != want {
			t.Errorf("%s became %s, want %s, as the GUID in a row is %s", spelling, got, want, guid)
		}
	}
	if got, want := shown("/Description"), "port "+guid.WriteAs("0200:5e03:00a1:b2c3")+" up"; got != want {
		t.Errorf("the GUID in a text became %q, want %q", got, want)
	}
	if got := stringAt(t, decoded(t, body), "/PartNumber"); got != "SYN-100-0001" {
		t.Errorf("the part number became %q", got)
	}
	for name, want := range map[string]hwid.Digits{"sys-devices": "enx" + mac, "lshw.json": mac,
		"lspci-vvv": guid} {
		if !strings.Contains(digits.Replace(string(files[name])), string(want)) {
			t.Errorf("%s lacks %s, the capture's address: %s", name, want, files[name])
		}
	}
}

// A map holds the GUID of an address that its run was not shown. A later run is shown another whose first draw is the same: the
// GUID keeps what it had, and the new address takes another.
func TestMapOfAGUIDAlone(t *testing.T) {
	t.Parallel()
	drawn, one, other := map[string]string{}, "", ""
	for i := 0; other == ""; i++ {
		mac := fmt.Sprintf("0200d0%06x", i)
		p, err := identity.Pseudonyms(testKey, []identity.Original{{Class: identity.MAC, Value: mac}}, identity.Options{})
		testkit.Must(t, err)
		if one = drawn[p[0]]; one != "" {
			other = mac
		}
		drawn[p[0]] = mac
	}
	guid := `"NodeGUID": "` + one[:6] + "0300" + one[6:] + `"`
	dir := filepath.Join(t.TempDir(), "map")
	first, _ := sanitized(t, small(t, nil, jsonAt(sys, "{"+guid+"}")), testKey, "--emit-map", dir)
	want := stringAt(t, decoded(t, bodyFor(t, first, sys)), "/NodeGUID")
	out, r := sanitized(t, small(t, nil, jsonAt(sys, `{"MACAddress": "`+other+`", `+guid+"}")), testKey, "--map-in", dir)
	if r.code != 0 {
		t.Fatalf("exit %d (%s)", r.code, r.stderr)
	}
	body := decoded(t, bodyFor(t, out, sys))
	if got, mac := stringAt(t, body, "/NodeGUID"), stringAt(t, body, "/MACAddress"); got != want || mac == want[:6]+want[10:] {
		t.Errorf("the GUID became %s and the address %s; want %s, and an address that is not in it", got, mac, want)
	}
}

// A MAC address that a member tells is gone from the GUIDs made from it too, wherever they stand and though none tells them: each
// is made from the address's pseudonym, and a link still finds its resource.
func TestGUIDsOfAToldMAC(t *testing.T) {
	t.Parallel()
	const turned, row, upper = "02005efffea1b2c3", "0x00005efffea1b2c3", "00005E0300A1B2C3"
	port := sys + "/Ports/" + turned
	const told = `{"AssociatedMACAddresses": ["00:00:5E:A1:B2:C3"], "Oem": {"Rv": {"Word": "` + row + `", "Other": "` + upper +
		`"}}, "Port": {"@odata.id": "` + sys + "/Ports/" + turned + `"}}`
	located := [][2]string{{"Content-Type", "application/json"}, {"Location", port}}
	in := small(t, nil, jsonAt(sys, told), served{port, `{"@odata.id": "` + port + `", "Id": "` + turned + `"}`, located})
	mapped := filepath.Join(t.TempDir(), "map")
	out, r := sanitized(t, in, testKey, "--emit-map", mapped)
	if v := runVerify(t, "--in", out); r.code != 0 || v.code != 0 || v.stderr != "" {
		t.Fatalf("sanitize exited %d (%s), verify %d (%s); want both clean", r.code, r.stderr, v.code, v.stderr)
	}
	if left := remaining(t, out, r, "a1b2c3", "a1:b2:c3"); len(left) != 0 {
		t.Errorf("the output holds %q", left)
	}
	d := openCapture(t, out)
	body := decoded(t, bodyFor(t, out, sys))
	mac := string(hwid.Read(stringAt(t, body, "/AssociatedMACAddresses/0")))
	want := "0200" + mac[4:6] + "fffe" + mac[6:]
	at := sys + "/Ports/" + want
	other := decoded(t, bodyOf(t, d, lineOf(t, d, at)))
	for what, got := range map[string][2]string{
		"in a member":      {stringAt(t, body, "/Oem/Rv/Word"), "0x" + mac[:6] + "fffe" + mac[6:]},
		"in upper case":    {stringAt(t, body, "/Oem/Rv/Other"), strings.ToUpper(mac[:6] + "0300" + mac[6:])},
		"in a link":        {stringAt(t, body, "/Port/@odata.id"), at},
		"in its @odata.id": {stringAt(t, other, "/@odata.id"), at}, "as an Id": {stringAt(t, other, "/Id"), want},
		"in a header": {d.Requests[lineOf(t, d, at)].RespHeaders[1][1], at},
	} {
		if got[0] != got[1] {
			t.Errorf("%s the GUID became %q, want %q", what, got[0], got[1])
		}
	}
	if got := reportOf(t, out); got.Report != 2 {
		t.Errorf("the report is of version %d, want 2, as no GUID is in groups", got.Report)
	}
	again, a := sanitized(t, in, testKey, "--map-in", mapped)
	if a.code != 0 || !bytes.Equal(bodyFor(t, again, sys), bodyFor(t, out, sys)) {
		t.Errorf("with the map of the first run: exit %d (%s), or another output", a.code, a.stderr)
	}

	tr, traced, _ := handled(t, []handLine{get(port, 200, jsonType, told, "Location", port)})
	if tr.code != 0 {
		t.Fatalf("a trace: exit %d (%s)", tr.code, tr.stderr)
	}
	nowhere(t, traced, []string{"a1b2c3", "A1B2C3", "A1:B2:C3"})
}

// A GUID made from a told address in groups is written so, and only the report tells it from an original: verify passes it by its
// list. One where no sweep may write, as in a member's name, is a finding.
func TestGUIDsOfAToldMACInTheReport(t *testing.T) {
	t.Parallel()
	const mac = `"MACAddress": "00:00:5e:a1:b2:c3", `
	out, r := sanitized(t, small(t, nil, jsonAt(sys, `{`+mac+`"Description": "port 0200:5eff:fea1:b2c3 up"}`)), testKey)
	v := runVerify(t, "--in", out)
	if got := reportOf(t, out).Report; r.code != 0 || v.code != 0 || v.stderr != "" || got != 3 {
		t.Errorf("sanitize exited %d (%s), verify %d (%s), and the report is of version %d; want both clean, and 3", r.code,
			r.stderr, v.code, v.stderr, got)
	}
	if _, r := sanitized(t, small(t, nil, jsonAt(sys, `{`+mac+`"Oem": {"02005efffea1b2c3": 1}}`)), testKey); r.code != 1 {
		t.Errorf("the GUID as a member's name: exit %d (%s), want 1", r.code, r.stderr)
	}
}
