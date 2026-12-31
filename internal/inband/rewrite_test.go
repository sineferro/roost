// SPDX-License-Identifier: BSD-3-Clause

package inband

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/sineferro/libhootl/testing/update"
	"github.com/sineferro/roost/identity"
)

func TestWrite(t *testing.T) {
	out := sanitized(t, fixtures(t))
	for _, tool := range Tools {
		t.Run(string(tool), func(t *testing.T) {
			if left := survives(out[tool].Data); left != "" {
				t.Errorf("%q is left", left)
			}
			if update.Asked() {
				if err := os.WriteFile(filepath.Join("testdata", "want", string(tool)), out[tool].Data, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			got, want := strings.Split(string(out[tool].Data), "\n"), strings.Split(string(fixture(t, "want", tool)), "\n")
			for i := range min(len(got), len(want)) {
				if got[i] != want[i] {
					t.Errorf("line %d:\n got %q\nwant %q", i+1, got[i], want[i])
				}
			}
			if len(got) != len(want) {
				t.Errorf("%d lines, want %d", len(got), len(want))
			}
			left, err := Check(tool, out[tool].Data, listed)
			if err != nil || len(left) > 0 {
				t.Errorf("Check of the output: %v, %v", left, err)
			}
		})
	}
}

// The parts of the fixtures that no reader knows, one a file but where a form has several.
func TestUnread(t *testing.T) {
	out := sanitized(t, fixtures(t))
	for tool, want := range map[Tool][]string{
		LSPCI:        nil,
		LSPCIVerbose: {"detail Aaaaaaa: AAAAA99999999 x1", "register AaaAaa: aaaaaa x1", "register aaaa aa aa x1"},
		LSHW:         {"member aaaa.aaaa x1", "value aaa 9 x1", "member aaaaa x1", "value 9999 x1"},
		DMIDecode:    {"label Aaaaaaa Aaaa: aaaa aa AA9A9999999 x1", "structure Aaaaaaa Aaaaaa Aaaaaaaaa x1"},
		SysDevices: {"component aaaa-AAAAAAA9999999 x1", "component aaaa-AA99-99999-AA-9 x1",
			"line aaaa: '/aaa/aaaaaaa/a': Aaaaaaaaaa aaaaa x1"},
	} {
		var got []string
		for _, u := range out[tool].Unread {
			got = append(got, u.Place+" "+strings.TrimSpace(strings.ReplaceAll(u.Shape, "?", " "))+" x"+strconv.Itoa(u.Count))
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: unread\n%q, want\n%q", tool, got, want)
		}
	}
}

// A serial number of as many digits as a MAC address has one's pseudonym only where it is known to be one: that keeps the
// first six digits.
func TestSerialOfDigits(t *testing.T) {
	for in, want := range map[string]string{
		"\tSerial Number: 210235174409\n":                                        "serial-",
		"\tSerial Number: 1000235174409123\n":                                    "serial-",
		"\tSerial Number: 00005EA1B2C3\n\tMAC Address: 00:00:5e:a1:b2:c3\n":      "00005E5A",
		"\tSerial Number: 5001438012345678\n\tFamily: 50:01:43:80:12:34:56:78\n": "serial-",
	} {
		out := string(sanitized(t, map[Tool][]byte{DMIDecode: []byte("System Information\n" + in)})[DMIDecode].Data)
		if !strings.Contains(out, "Number: "+want) {
			t.Errorf("%q became %q, want %s", in, out, want)
		}
	}
}

// A serial number is taken out of other files and of longer words, in any case, a short one of its field alone; a host's
// name as itself and its first label, and not of a longer word. Another host's of its domain is redacted.
func TestSweep(t *testing.T) {
	out := sanitized(t, map[Tool][]byte{
		DMIDecode: []byte("System Information\n\tSerial Number: QB7Y2231904\n\tAsset Tag: A12\n" +
			"\tRedfish Service Hostname: marble.rack.example.net\n"),
		LSPCI: []byte("00:01.0 B\n\tDeviceName: xqb7y2231904x A12 MARBLE marbles nodes.rack.example.net" +
			" %20marble%20\n"),
	})
	line := string(out[LSPCI].Data)
	want := regexp.MustCompile(`^00:01\.0 B\n\tDeviceName: xserial-[0-9a-f]{6}-[0-9a-f]{6}x A12 ` +
		`host-[0-9a-f]{8} marbles <redacted:22> %20host-[0-9a-f]{8}%20\n$`)
	if !want.MatchString(line) {
		t.Errorf("%q", line)
	}
}

// A run may replace the first half of each MAC address too, which Check takes for a pseudonym in every form.
func TestReplacedOUI(t *testing.T) {
	for tool, r := range drawnWith(t, fixtures(t), identity.Options{ReplaceOUI: true}) {
		if left := survives(r.Data); left != "" {
			t.Errorf("%s: %q is left", tool, left)
		}
		if found, err := Check(tool, r.Data, listed); err != nil || len(found) > 0 {
			t.Errorf("%s: %v, %v", tool, found, err)
		}
	}
}

// A listing is read in pieces, each cut at a line's end, and comes out as one read at once would.
func TestPieces(t *testing.T) {
	t.Parallel()
	one := fixture(t, "in", SysDevices)
	n := 3*pieceSize/len(one) + 1
	got := sanitized(t, map[Tool][]byte{SysDevices: bytes.Repeat(one, n)})[SysDevices]
	want := sanitized(t, map[Tool][]byte{SysDevices: one})[SysDevices]
	if !bytes.Equal(got.Data, bytes.Repeat(want.Data, n)) {
		t.Error("the pieces differ from the whole")
	}
	if len(got.Unread) != len(want.Unread) || got.Unread[0].Count != n {
		t.Errorf("unread %v", got.Unread)
	}
}

// No two serial numbers have one pseudonym, though so many digits are few for this many.
func TestMarkIsDistinct(t *testing.T) {
	t.Parallel()
	list := make([]identity.Original, 300_000)
	for i := range list {
		list[i] = identity.Original{Class: identity.Serial, Value: "S" + strconv.Itoa(i)}
	}
	drawn := make([]string, len(list))
	Mark(testKey, list, drawn)
	slices.Sort(drawn)
	if n := len(slices.Compact(drawn)); n != len(list) {
		t.Errorf("%d pseudonyms of %d", n, len(list))
	}
}
