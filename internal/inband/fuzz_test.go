// SPDX-License-Identifier: BSD-3-Clause

package inband

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/libhootl/hwid"
	"github.com/sineferro/roost/identity"
)

// fuzzReader holds of any input of a tool's that the parts are all of it, in order, that a run writes the same twice, within a
// bound, and that an output in which Check finds nothing holds no planted serial number that a field gave. Check may find
// something: what garbled input runs together may look like a number, and that refuses a run.
func fuzzReader(f *testing.F, tool Tool, seeds ...string) {
	for _, s := range seeds {
		f.Add([]byte(s))
	}
	f.Add(fixture(f, "in", tool))
	f.Add(fixture(f, "want", tool))
	for line := range strings.Lines(string(fixture(f, "in", tool))) {
		f.Add([]byte(line))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		at := 0
		err := split(tool, data, func(p part) {
			if p.at != at || p.end <= p.at {
				t.Fatalf("a part from %d to %d after %d", p.at, p.end, at)
			}
			at = p.end
		})
		if errors.Is(err, ErrForm) || errors.Is(err, ErrEmpty) {
			return
		}
		if err != nil || at != len(data) {
			t.Fatalf("%v at %d of %d", err, at, len(data))
		}
		out := sanitized(t, map[Tool][]byte{tool: data})[tool].Data
		if again := sanitized(t, map[Tool][]byte{tool: data})[tool].Data; !bytes.Equal(out, again) {
			t.Fatalf("%q, and then %q", out, again)
		}
		if len(out) > 40*len(data) { // the pseudonym of a name of one letter is the longest for its original
			t.Fatalf("%d bytes became %d", len(data), len(out))
		}
		if found, err := Check(tool, out, listed); err != nil || len(found) > 0 {
			return
		}
		c := &Collector{Placeholder: listed}
		if err := c.Add(tool, data); err != nil {
			t.Fatal(err)
		}
		for _, o := range c.Originals() {
			if v := canon(o.Value); o.Class == identity.Serial && slices.Contains(plantedSerials, v) &&
				strings.Contains(lower(string(out)), v) {
				t.Fatalf("%q is left in %q", v, out)
			}
		}
	})
}

// plantedSerials are those of the fixtures' serial numbers that are looked for in longer words too.
var plantedSerials = []string{"exnic00001234", "zx81-00417-qk", "qb7y2231904", "expower0000077", "exdrive0000417"}

func FuzzLSPCI(f *testing.F)      { fuzzReader(f, LSPCIVerbose) }
func FuzzLSHW(f *testing.F)       { fuzzReader(f, LSHW) }
func FuzzDMIDecode(f *testing.F)  { fuzzReader(f, DMIDecode, "\tID:\n\t\tUUIDX0000-0000-00001") }
func FuzzSysDevices(f *testing.F) { fuzzReader(f, SysDevices) }

// notations are the ways a number is written, as widths of its groups and what stands between.
var notations = []struct {
	width int
	sep   string
}{{0, ""}, {2, ":"}, {2, "-"}, {4, ":"}, {4, "-"}, {4, "."}, {2, "_"}, {2, " "}}

func noted(digits string, n byte) string {
	style := notations[int(n>>1)%len(notations)]
	if style.width > 0 {
		var groups []string
		for i := 0; i < len(digits); i += style.width {
			groups = append(groups, digits[i:min(i+style.width, len(digits))])
		}
		digits = strings.Join(groups, style.sep)
	}
	if n&1 != 0 {
		digits = strings.ToUpper(digits)
	}
	return digits
}

// FuzzPlanted plants a serial number, a host's name, a MAC address, a UUID and a WWN each at its own field, and again in
// the texts that are kept, in every file, among what the fuzzer writes and in the notations it picks. None is left.
func FuzzPlanted(f *testing.F) {
	const serial, host, mac, uuid, wwn = "QB7Y2231904", "marble-n17", "00005ea1b2c3", "6f1d2c3b4a5946879786a5b4c3d2e1f0",
		"5001438012345678"
	f.Add([]byte{0, 2, 4, 6, 8}, "", "")
	f.Add([]byte{1, 3, 5, 7, 9}, "port-", "_x1")
	f.Add([]byte{10, 11, 12, 13, 14}, "0x", ".0")
	f.Add([]byte{0, 0, 0, 0, 0}, " (", ") rev 1.2.3.4")
	f.Fuzz(func(t *testing.T, how []byte, before, after string) {
		if len(how) < 5 || len(before)+len(after) > 200 || strings.ContainsAny(before+after, "\x00\n\r/") {
			return
		}
		// A letter or digit that touches a number makes another number of it, which is redacted whole or is none.
		texts := []string{before + serial + after, before + " " + host + " " + after}
		for i, n := range []string{mac, "00005efffea1b2c3", "02005efffea1b2c3", "10000000" + mac[4:], uuid, wwn} {
			texts = append(texts, before+" "+noted(n, how[i%len(how)])+" "+after)
		}
		quoted := func(s string) string {
			b, err := jsontext.AppendQuote(nil, strings.ToValidUTF8(s, "?"))
			if err != nil {
				t.Fatal(err)
			}
			return string(b)
		}
		var lspci, lshw, dmi, sys strings.Builder
		lspci.WriteString("00:01.0 Bridge: Example\n")
		dmi.WriteString("System Information\n\tSerial Number: " + serial + "\n\tUUID: 6f1d2c3b-4a59-4687-9786-a5b4c3d2e1f0\n" +
			"\tMAC Address: 00:00:5e:a1:b2:c3\n")
		lshw.WriteString(`{"id":"` + host + `","children":[{"id":"disk","serial":"50:01:43:80:12:34:56:78"}`)
		sys.WriteString("/sys/devices\n")
		for _, s := range texts {
			lspci.WriteString("\tDeviceName: " + s + "\n\tCapabilities: [48] " + s + "\n")
			dmi.WriteString("\tLocator: " + s + "\n\tVersion: " + s + "\n" + s + "\n")
			lshw.WriteString(`,{"product":` + quoted(s) + `,` + quoted(s) + `:1,"logicalname":` + quoted(s) + `}`)
			sys.WriteString("/sys/devices/virtual/" + s + "/net/" + s + "\n")
		}
		lshw.WriteString("]}")
		out := sanitized(t, map[Tool][]byte{LSPCI: []byte(lspci.String()), LSHW: []byte(lshw.String()),
			DMIDecode:  []byte(dmi.String()),
			SysDevices: []byte(sys.String())})
		for tool, r := range out {
			low := strings.ToLower(string(r.Data))
			bare := strings.NewReplacer(":", "", "-", "", ".", "", "_", "", " ", "").Replace(low)
			for _, id := range []string{strings.ToLower(serial), host} {
				if strings.Contains(low, id) && !strings.Contains(strings.ToLower(before+after), id) {
					t.Fatalf("%s: %q is left in %q", tool, id, r.Data)
				}
			}
			for _, id := range []string{mac, mac[4:], uuid, wwn} {
				if strings.Contains(bare, id) && !strings.Contains(hwid.Hex(before+after), id) {
					t.Fatalf("%s: %q is left in %q", tool, id, r.Data)
				}
			}
		}
	})
}
