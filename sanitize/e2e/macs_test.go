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
