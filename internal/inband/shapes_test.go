// SPDX-License-Identifier: BSD-3-Clause

package inband

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/sineferro/roost/identity"
)

// A line of each layout, and what it becomes with the pseudonyms of the MAC address 00:00:5e:a1:b2:c3, of the UUID and of
// the number of 64 bits. A digit of theirs is d, u and i.
var shapeCases = []struct {
	layout, in, want string
}{
	{"mac of pairs", "00:00:5e:a1:b2:c3", "00:00:5e:dd:dd:dd"},
	{"mac of pairs", "x00-00-5E-A1-B2-C3y", "x00-00-5E-DD-DD-DDy"},
	{"mac of pairs", "00_00_5e_a1_b2_c3", "00_00_5e_dd_dd_dd"},
	{"mac of pairs", "00.00.5e.a1.b2.c3", "00.00.5e.dd.dd.dd"},
	{"mac of pairs", "face00:00:5e:a1:b2:c3", "face00:00:5e:dd:dd:dd"},
	{"mac of fours", "0000.5ea1.b2c3", "0000.5edd.dddd"},
	{"mac of fours", "0000-5ea1-b2c3", "0000-5edd-dddd"},
	{"mac of fours", "0000:5EA1:B2C3", "0000:5EDD:DDDD"},
	{"mac of halves", "00005e-a1b2c3", "00005e-dddddd"},
	{"id of halves", "50014380-1234567a", "iiiiiiii-iiiiiiii"},
	{"bare 12", "mlx00005ea1b2c3", "mlx00005edddddd"},
	{"id of pairs", "00-00-5e-ff-ff-a1-b2-c3", "00-00-5e-ff-ff-dd-dd-dd"},
	{"id of pairs", "02:00:5e:ff:fe:a1:b2:c3", "02:00:5e:ff:fe:dd:dd:dd"},
	{"id of pairs", "50:01:43:80:12:34:56:7a", "ii:ii:ii:ii:ii:ii:ii:ii"},
	{"id of fours", "0000:5e03:00a1:b2c3", "0000:5e03:00dd:dddd"},
	{"id of fours", "5001-4380-1234-567a", "iiii-iiii-iiii-iiii"},
	{"bare 16", "0x100000005ea1b2c3", "0x100000005edddddd"},
	{"bare 16", "0x500143801234567a", "0xiiiiiiiiiiiiiiii"},
	{"uuid", "6f1d2c3b-4a59-4687-9786-a5b4c3d2e1f0", "uuuuuuuu-uuuu-uuuu-uuuu-uuuuuuuuuuuu"},
	{"uuid", "6F1D2C3B_4A59_4687_9786_A5B4C3D2E1F0", "UUUUUUUU_UUUU_UUUU_UUUU_UUUUUUUUUUUU"},
	{"uuid of pairs", "6f:1d:2c:3b:4a:59:46:87:97:86:a5:b4:c3:d2:e1:f0", "uu:uu:uu:uu:uu:uu:uu:uu:uu:uu:uu:uu:uu:uu:uu:uu"},
	{"bare 32", "6f1d2c3b4a5946879786a5b4c3d2e1f0", "uuuuuuuuuuuuuuuuuuuuuuuuuuuuuuuu"},
	{"port of pairs", "80:00:02:08:fe:80:00:00:00:00:00:00:00:00:5e:03:00:a1:b2:c3",
		"00:00:00:00:fe:80:00:00:00:00:00:00:00:00:5e:03:00:dd:dd:dd"},
	{"bare 40", "80000208fe8000000000000000005e0300a1b2c3", "00000000fe8000000000000000005e0300dddddd"},
	{"bare 40", "80000208fec000000000abcd00005e0300a1b2c3", "000000005a5a5a5a5a5a5a5a00005e0300dddddd"},
	// Of no known layout, a number is redacted.
	{"", "6f 1d 2c 3b 4a 59", "<redacted:17>"},
	{"", "6f:1d:2c:3b:4a:59:46", "<redacted:20>"},
	{"", "6f1d2c3b4a594", "<redacted:13>"},
	{"", "6f1d2c3b4a59", "<redacted:12>"}, // no MAC address that is known
	{"", "6f1d2c-3b4a59", "<redacted:13>"},
	// Nor are the name of a HID device, two dates, a part's number and what a run wrote.
	{"", "0018:04F3:2FC0.0001 20250601-20250630 EX0000AB-000000AC serial-0a1b2c-3d4e5f",
		"0018:04F3:2FC0.0001 20250601-20250630 EX0000AB-000000AC serial-0a1b2c-3d4e5f"},
	// These are none: a slot, a date, a register, nothing, and what fills a field.
	{"", "0000:01:00.0 2025-06-01 04000001 00:00:00:00:00:00 ffffffffffff",
		"0000:01:00.0 2025-06-01 04000001 00:00:00:00:00:00 ffffffffffff"},
	{"", "a@example.org", "<redacted:13>"},
}

const shapeSeeds = "00:00:5e:a1:b2:c3 0x500143801234567a 6f1d2c3b-4a59-4687-9786-a5b4c3d2e1f0"

func TestShapes(t *testing.T) {
	line := func(in string) string { return "\tDeviceName: " + in + "\n" }
	write := func(in string) string {
		return string(sanitized(t, map[Tool][]byte{LSPCI: []byte("00:01.0 Bridge: " + shapeSeeds + "\n" + line(in))})[LSPCI].Data)
	}
	wrong := func(in, want string) string {
		out := write(in)
		first, second, _ := strings.Cut(out, "\n")
		seeds := strings.Fields(strings.TrimPrefix(first, "00:01.0 Bridge: "))
		draws := map[rune]string{'d': seeds[0][9:], 'i': strings.TrimPrefix(seeds[1], "0x"), 'u': seeds[2]}
		for r, d := range draws {
			digits := identity.Hex(d)
			if strings.ContainsRune(want, r-'a'+'A') {
				r, digits = r-'a'+'A', strings.ToUpper(digits)
			}
			n := len(digits)
			if strings.Count(want, string(r)) != n {
				continue
			}
			for i := range n {
				want = strings.Replace(want, string(r), string(rune(0x100+int(digits[i]))), 1)
			}
		}
		want = strings.Map(func(r rune) rune {
			if r >= 0x100 {
				return r - 0x100
			}
			return r
		}, want)
		if got := strings.TrimSuffix(strings.TrimPrefix(second, "\tDeviceName: "), "\n"); got != want {
			return got + ", want " + want
		}
		return ""
	}
	all := append([]layout(nil), layouts...)
	names := map[string]bool{}
	for _, c := range shapeCases {
		names[c.layout] = true
		t.Run(c.in, func(t *testing.T) {
			if w := wrong(c.in, c.want); w != "" {
				t.Error(w)
			}
			before := write(c.in)
			if c.layout == "" {
				return
			}
			var digits int
			if _, err := fmt.Sscanf(c.layout, "bare %d", &digits); err == nil {
				f := bare[digits]
				defer func() { bare[digits] = f }()
				delete(bare, digits)
			} else {
				defer func() { layouts = all }()
				layouts = slices.DeleteFunc(slices.Clone(all), func(l layout) bool { return l.name == c.layout })
			}
			if write(c.in) == before {
				t.Error("the outcome is the same without the layout: the case shows nothing")
			}
		})
	}
	for _, l := range all {
		if !names[l.name] {
			t.Errorf("%s has no case", l.name)
		}
	}
	for n := range bare {
		if !names["bare "+strconv.Itoa(n)] {
			t.Errorf("bare %d has no case", n)
		}
	}
}
