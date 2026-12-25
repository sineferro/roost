// SPDX-License-Identifier: BSD-3-Clause

package e2e_test

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/capdir"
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
		code                        int
	}{
		"as the run left it": {true, true, false, 0}, "its report elsewhere": {true, false, false, 0},
		"its stamp gone": {false, true, false, 0}, "its stamp gone and an original put back": {false, true, true, 1},
		"its stamp and its report gone": {false, false, false, 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, out, _ := handled(t, []handLine{get("/redfish/v1", 200, jsonType, `{"MACAddress": "0e:11:22:a3:44:55"}`, "X-Rv",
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
				testkit.Must(t, os.Rename(filepath.Join(filepath.Dir(out), "report.json"), defaultReport(out)))
			}
			var stderr bytes.Buffer
			code := exit.Code(record.Verify(t.Context(), record.Env{Stdout: &stderr, Stderr: &stderr}, nil, []string{out}))
			said := stderr.String()
			if code != c.code || strings.Contains(said, "cannot vouch") == c.stamped || hasMarker(out) == c.stamped {
				t.Errorf("exit %d (%s), marker %v; want %d", code, said, hasMarker(out), c.code)
			}
			if c.original && strings.Count(said, "mac finding in") != 1 {
				t.Errorf("said %q, want the one address that no run wrote", said)
			}
		})
	}
}

// A GUID made from a MAC address leaves no trace of either. What a capture and a listing of the same machine agree on is the
// address: a capture gives a GUID a pseudonym of its own, one for its digits in a row, which no longer holds the address's.
func TestGUIDOfAMAC(t *testing.T) {
	t.Parallel()
	out, r := sanitized(t, small(t, nil, jsonAt(sys, `{"PartNumber": "SYN-100-0001", `+
		`"MACAddress": "02:00:5e:a1:b2:c3", "Ethernet": `+
		`{"PermanentMACAddress": "02-00-5E-A1-B2-C3"}, "InfiniBand": {"PortGUID": "02005e0300a1b2c3", `+
		`"PermanentPortGUID": "0x02005e0300a1b2c3", "NodeGUID": "02005E0300A1B2C3", "SystemGUID": "0200:5e03:00a1:b2c3", `+
		`"PermanentNodeGUID": "02:00:5e:03:00:a1:b2:c3"}, "Description": "port 0200:5e03:00a1:b2c3 up"}`)), testKey)
	listed, l := sanitized(t, ipmiDir(t, map[string]string{
		"sys-devices": "/sys/devices/pci0000:00/0000:00:01.0/0000:01:00.0/net/enx02005ea1b2c3\n",
		"lspci-vvv": "01:00.0 Ethernet controller [0200]: Example Adapter [1234:7000]\n" +
			"\tCapabilities: [140 v1] Device Serial Number 02-00-5e-03-00-a1-b2-c3\n",
		"lshw.json": `{"id": "x", "children": [{"id": "network", "serial": "02:00:5e:a1:b2:c3"}]}`}), testKey)
	if r.code != 0 || l.code != 0 {
		t.Fatalf("exits %d (%s) and %d (%s), want both 0", r.code, r.stderr, l.code, l.stderr)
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
	shown := func(pointer string) string {
		return strings.ToLower(digits.Replace(stringAt(t, decoded(t, body), pointer)))
	}

	mac, guid := shown("/MACAddress"), shown("/InfiniBand/PortGUID")
	if shown("/Ethernet/PermanentMACAddress") != mac {
		t.Errorf("one address became %s and %s", mac, shown("/Ethernet/PermanentMACAddress"))
	}
	if shown("/InfiniBand/PermanentPortGUID") != "0x"+guid || shown("/InfiniBand/NodeGUID") != guid {
		t.Errorf("the digits of one GUID became %s, %s and %s", guid, shown("/InfiniBand/PermanentPortGUID"),
			shown("/InfiniBand/NodeGUID"))
	}
	grouped := stringAt(t, decoded(t, body), "/InfiniBand/SystemGUID")
	if got := stringAt(t, decoded(t, body), "/Description"); got != "port "+grouped+" up" {
		t.Errorf("the GUID in groups became %s in its field and %q in a text", grouped, got)
	}
	pairs := shown("/InfiniBand/PermanentNodeGUID")
	for name, g := range map[string]string{"in a row": guid, "in groups": strings.ToLower(digits.Replace(grouped)),
		"in pairs": pairs} {
		if len(g) != 16 || strings.Contains(g, mac[6:]) {
			t.Errorf("the GUID %s became %s, want 16 characters without the end of the address, %s", name, g, mac)
		}
	}
	if s := strings.ToLower(digits.Replace(grouped)); s == guid || pairs == guid || pairs == s {
		t.Errorf("a GUID in a row, in groups and in pairs became %s, %s and %s, want one for each spelling", guid, s, pairs)
	}
	if got := stringAt(t, decoded(t, body), "/PartNumber"); got != "SYN-100-0001" {
		t.Errorf("the part number became %q", got)
	}
	for name, want := range map[string]string{"sys-devices": "enx" + mac, "lshw.json": mac,
		"lspci-vvv": mac[:6] + "0300" + mac[6:]} {
		if !strings.Contains(digits.Replace(string(files[name])), want) {
			t.Errorf("%s lacks %s, the capture's address: %s", name, want, files[name])
		}
	}
}
